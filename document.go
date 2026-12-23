package ktory

import (
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrNotText = errors.New("script is not UTF-8 text")

// Document owns an editor and the last known on-disk version.
// The window thread owns edits and saves.
type Document struct {
	Path               string
	Editor             *Editor
	disk               diskVersion
	savedRestoreSerial uint64
	Missing            bool
}

type diskVersion struct {
	text    string
	size    int64
	modTime time.Time
}

func NewDocument() *Document { return &Document{Editor: NewEditor("")} }

// NewRecoveredDocument opens an untitled draft that still needs saving,
// including an intentionally empty draft.
func NewRecoveredDocument(text string) *Document {
	e := NewEditor(text)
	e.restoreSerial, e.restoreAt = 1, 1
	return &Document{Editor: e}
}

func OpenDocument(path string) (*Document, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	disk, err := readScript(path)
	if err != nil {
		return nil, err
	}
	if !disk.isText() {
		return nil, ErrNotText
	}
	return &Document{Path: path, Editor: NewEditor(disk.text), disk: disk}, nil
}

func readScript(path string) (diskVersion, error) {
	info, err := os.Stat(path)
	if err != nil {
		return diskVersion{}, err
	}
	if !info.Mode().IsRegular() {
		return diskVersion{}, ErrNotText
	}
	file, err := os.Open(path)
	if err != nil {
		return diskVersion{}, err
	}
	defer file.Close()
	info, err = file.Stat()
	if err != nil {
		return diskVersion{}, err
	}
	if !info.Mode().IsRegular() {
		return diskVersion{}, ErrNotText
	}
	bytes, err := io.ReadAll(file)
	if err != nil {
		return diskVersion{}, err
	}
	return diskVersion{string(bytes), info.Size(), info.ModTime()}, nil
}

func (d diskVersion) isText() bool {
	return utf8.ValidString(d.text) && !strings.ContainsRune(d.text, 0)
}

func (d *Document) Dirty() bool {
	return d.Missing || !d.Editor.TextEquals(d.disk.text) || d.Editor.restoreAt > d.savedRestoreSerial
}

// SavedTextDigest identifies the on-disk revision against which edits were made.
func (d *Document) SavedTextDigest() [sha256.Size]byte {
	return sha256.Sum256([]byte(d.disk.text))
}

// RestoreSnapshot replaces the manuscript as one undoable edit and leaves it
// pending a save, even if those bytes are already in the on-disk version.
func (d *Document) RestoreSnapshot(snapshot string) bool {
	e := d.Editor
	source := e.SourceText()
	if source == snapshot {
		return false
	}
	start, sourceEnd, snapshotEnd := 0, len(source), len(snapshot)
	for start < min(sourceEnd, snapshotEnd) && source[start] == snapshot[start] {
		start++
	}
	// A shared prefix or suffix can stop in the middle of a UTF-8 rune.
	for start < len(source) && !utf8.RuneStart(source[start]) {
		start--
	}
	for sourceEnd > start && snapshotEnd > start && source[sourceEnd-1] == snapshot[snapshotEnd-1] {
		sourceEnd, snapshotEnd = sourceEnd-1, snapshotEnd-1
	}
	for sourceEnd < len(source) && !utf8.RuneStart(source[sourceEnd]) {
		sourceEnd, snapshotEnd = sourceEnd+1, snapshotEnd+1
	}
	return e.applyScriptSettingsChange(true, sourceEdit{start: start, end: sourceEnd, text: snapshot[start:snapshotEnd]})
}

// ReadExternal compares the bytes even when metadata matches. If they
// differ, the returned document keeps a single coherent read for reload
// or for updating the baseline when the author keeps their edits.
// On ErrNotText it can only serve as a baseline, since it has no editor.
func (d *Document) ReadExternal() (*Document, error) {
	if d.Path == "" {
		return nil, nil
	}
	disk, err := readScript(d.Path)
	if err != nil {
		return nil, err
	}
	if disk.text == d.disk.text {
		d.disk, d.Missing = disk, false
		return nil, nil
	}
	external := &Document{Path: d.Path, disk: disk}
	if !disk.isText() {
		return external, ErrNotText
	}
	external.Editor = NewEditor(disk.text)
	return external, nil
}

func (d *Document) KeepEditsAgainst(disk *Document) {
	d.disk, d.Missing = disk.disk, false
}

// AdoptSavedCopy switches to a copy written by a project import without
// replacing the editor or its history. The snapshot is the exact text written.
func (d *Document) AdoptSavedCopy(path, snapshot string) {
	d.Path, d.Missing = path, false
	d.disk = diskVersion{text: snapshot, size: int64(len(snapshot))}
	d.savedRestoreSerial = d.Editor.restoreSerial
}

func (d *Document) Save() error {
	d.Editor.FinishWritingInput()
	if !d.Dirty() {
		return nil
	}
	if d.Path == "" {
		return os.ErrInvalid
	}
	return d.SaveAs(d.Path)
}

func (d *Document) SaveAs(path string) error {
	d.Editor.FinishWritingInput()
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	disk, err := saveTextFile(path, d.Editor.Text)
	if err != nil {
		return err
	}
	d.Path, d.disk, d.Missing = path, disk, false
	d.savedRestoreSerial = d.Editor.restoreSerial
	return nil
}

func WriteTranslationTable(path, csv string) error {
	return WriteTextFile(path, csv)
}

// WriteTextFile atomically replaces a text file, preserving its permissions.
func WriteTextFile(path, text string) error {
	_, err := saveTextFile(path, text)
	return err
}

func saveTextFile(path, text string) (diskVersion, error) {
	// Keep symbolic links intact and stage writes beside the actual file.
	target, err := scriptSavePath(path)
	if err != nil {
		return diskVersion{}, err
	}
	info, err := os.Stat(target)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return diskVersion{}, err
	}
	mode := os.FileMode(0o600)
	if info != nil {
		if !info.Mode().IsRegular() {
			return diskVersion{}, ErrNotText
		}
		mode = info.Mode().Perm()
	}
	return writeScript(target, text, mode)
}

func scriptSavePath(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil || !errors.Is(err, os.ErrNotExist) {
		return resolved, err
	}
	// A link whose target was removed must survive recreating the target.
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) || err == nil && info.Mode()&os.ModeSymlink == 0 {
		return path, nil
	}
	if err != nil {
		return "", err
	}
	next, err := os.Readlink(path)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(next) {
		next = filepath.Join(filepath.Dir(path), next)
	}
	return scriptSavePath(next)
}

func writeScript(path, raw string, mode os.FileMode) (diskVersion, error) {
	file, err := os.CreateTemp(filepath.Dir(path), ".ktory-*")
	if err != nil {
		return diskVersion{}, err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if _, err := file.WriteString(raw); err != nil {
		return diskVersion{}, err
	}
	if err := file.Chmod(mode); err != nil {
		return diskVersion{}, err
	}
	if err := file.Sync(); err != nil {
		return diskVersion{}, err
	}
	info, err := file.Stat()
	if err != nil {
		return diskVersion{}, err
	}
	if err := file.Close(); err != nil {
		return diskVersion{}, err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return diskVersion{}, err
	}
	return diskVersion{raw, info.Size(), info.ModTime()}, nil
}
