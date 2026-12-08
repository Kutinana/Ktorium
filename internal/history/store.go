// Package history stores and compares revisions of an individual script.
package history

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	ktory "ktorium"
	"ktorium/internal/filelock"
)

const (
	scriptBackupLimit     = 20
	scriptBackupTimestamp = "20060102-150405"
	scriptHistoryIndex    = "index.json"
	autoBackupInterval    = 5 * time.Minute
)

// Source identifies the operation that captured a snapshot.
type Source string

const (
	Save          Source = "save"
	Manual        Source = "manual"
	BeforeRestore Source = "beforeRestore"
)

// Snapshot describes a revision stored in its script's backup folder.
type Snapshot struct {
	File   string    `json:"file"`
	At     time.Time `json:"time"`
	Source Source    `json:"source"`
	Name   string    `json:"name"`
	Pinned bool      `json:"pinned"`
	Words  int       `json:"words"`
}

type scriptHistoryIndexData struct {
	Snapshots []Snapshot `json:"snapshots"`
}

// Each transaction uses a stable sidecar for locking across windows and
// processes. The index itself is atomically replaced, so its lock would not
// cover readers opening the new file.
func lockScriptHistory(dir string) (func(), error) {
	file, err := os.OpenFile(filepath.Join(dir, ".history.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	unlock, err := filelock.Lock(file)
	if err != nil {
		file.Close()
	}
	return unlock, err
}

// BackupFolder returns a per-script path under the settings root.
func BackupFolder(root, path string) (string, error) {
	if path == "" {
		return "", os.ErrInvalid
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	name := filepath.Base(absolute)
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	if runtime.GOOS == "windows" {
		absolute = strings.ToLower(absolute)
	}
	hash := sha256.Sum256([]byte(absolute))
	return filepath.Join(root, "backups", fmt.Sprintf("%s-%x", stem, hash[:4])), nil
}

// WriteBackup captures the current disk contents before an overwrite.
func WriteBackup(root, path string, now time.Time, automatic ...bool) error {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return ktory.ErrNotText
	}
	old, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	_, err = saveScriptSnapshot(root, path, string(old), "", Save, now, len(automatic) > 0 && automatic[0])
	return err
}

// Create captures a snapshot and reports whether it published a new revision.
func Create(root, path, content, name string, source Source, now time.Time) (bool, error) {
	return saveScriptSnapshot(root, path, content, name, source, now, false)
}

func saveScriptSnapshot(root, path, content, name string, source Source, now time.Time, automatic bool) (bool, error) {
	dir, err := BackupFolder(root, path)
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, err
	}
	unlock, err := lockScriptHistory(dir)
	if err != nil {
		return false, err
	}
	defer unlock()

	snapshots, err := loadScriptHistoryDir(dir)
	if err != nil {
		return false, err
	}
	for _, previous := range snapshots {
		if source == BeforeRestore {
			break
		}
		if source == Save && previous.Source != Save {
			continue
		}
		if automatic {
			elapsed := now.Sub(previous.At)
			if elapsed >= 0 && elapsed < autoBackupInterval {
				return false, nil
			}
		}
		latest, err := readScriptSnapshotFile(dir, previous.File)
		if err != nil {
			return false, err
		}
		if latest == content {
			return false, pruneScriptHistory(dir, snapshots, "")
		}
		break
	}
	file, err := nextScriptSnapshotName(dir, snapshots, now)
	if err != nil {
		return false, err
	}
	entry := Snapshot{
		File: file, At: now, Source: source, Name: strings.TrimSpace(name),
		Words: scriptSnapshotWords(content),
	}
	// Stage the metadata first. A failed publication leaves only an index
	// entry without a matching file, which reconciliation removes on retry.
	snapshots = append(snapshots, entry)
	slices.SortFunc(snapshots, compareScriptSnapshots)
	if err := writeScriptHistoryIndex(dir, snapshots); err != nil {
		return false, err
	}
	if err := ktory.WriteTextFile(filepath.Join(dir, file), content); err != nil {
		return false, err
	}
	// A successfully published snapshot can still be used if pruning fails.
	// Surface that error to the caller and reconcile the index on the next read.
	// A recovery point must survive its own capture even if a clock change
	// gives it an earlier date than every retained backup.
	protect := ""
	if source == BeforeRestore {
		protect = file
	}
	return true, pruneScriptHistory(dir, snapshots, protect)
}

func nextScriptSnapshotName(dir string, snapshots []Snapshot, now time.Time) (string, error) {
	timestamp := now.Format(scriptBackupTimestamp)
	name := timestamp + ".ktr"
	_, err := os.Lstat(filepath.Join(dir, name))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	// Retention may have freed the original name while later captures still
	// share its instant. Their filename tiebreaker must remain increasing.
	tiedTime := slices.ContainsFunc(snapshots, func(snapshot Snapshot) bool {
		return snapshot.At.Equal(now)
	})
	if errors.Is(err, os.ErrNotExist) && !tiedTime {
		return name, nil
	}
	// Preserve the legacy filename shape without overwriting a revision.
	for _, snapshot := range snapshots {
		existing := strings.TrimSuffix(snapshot.File, ".ktr")
		if existing < timestamp {
			continue
		}
		if parsed, err := time.Parse(scriptBackupTimestamp, existing); err == nil {
			timestamp = parsed.Format(scriptBackupTimestamp)
		}
	}
	at, err := time.Parse(scriptBackupTimestamp, timestamp)
	if err != nil {
		return "", err
	}
	for {
		at = at.Add(time.Second)
		name = at.Format(scriptBackupTimestamp) + ".ktr"
		if _, err := os.Lstat(filepath.Join(dir, name)); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return name, nil
			}
			return "", err
		}
	}
}

func compareScriptSnapshots(a, b Snapshot) int {
	if order := b.At.Compare(a.At); order != 0 {
		return order
	}
	return strings.Compare(b.File, a.File)
}

func validScriptSnapshotFile(name string) bool {
	return filepath.IsLocal(name) && !strings.ContainsAny(name, "/\\") && filepath.Ext(name) == ".ktr"
}

func historyFileTime(name string, fallback time.Time) time.Time {
	if timestamp, err := time.ParseInLocation(scriptBackupTimestamp, strings.TrimSuffix(name, ".ktr"), time.Local); err == nil {
		return timestamp
	}
	return fallback
}

func listScriptBackups(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if entry.Type().IsRegular() && validScriptSnapshotFile(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	// os.ReadDir already returns filename order.
	return names, nil
}

// Load lists the script's snapshots newest first, reconciling its index with disk.
func Load(root, path string) ([]Snapshot, error) {
	if path == "" {
		return nil, nil
	}
	dir, err := BackupFolder(root, path)
	if err != nil {
		return nil, err
	}
	unlock, err := lockScriptHistory(dir)
	if errors.Is(err, os.ErrNotExist) {
		// Windows also reports a missing lock path when a file occupies
		// either of the two directories managed by the history store.
		for _, folder := range []string{filepath.Dir(dir), dir} {
			info, statErr := os.Stat(folder)
			if statErr == nil && !info.IsDir() {
				return nil, fmt.Errorf("history backup path %q is not a directory", folder)
			}
			if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
				return nil, statErr
			}
		}
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer unlock()
	return loadScriptHistoryDir(dir)
}

func loadScriptHistoryDir(dir string) ([]Snapshot, error) {
	files, err := listScriptBackups(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	stored := make(map[string]Snapshot)
	raw, err := os.ReadFile(filepath.Join(dir, scriptHistoryIndex))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var index scriptHistoryIndexData
	valid := err == nil && json.Unmarshal(raw, &index) == nil && index.Snapshots != nil
	if valid {
		for _, snapshot := range index.Snapshots {
			source := snapshot.Source
			_, duplicate := stored[snapshot.File]
			if duplicate || !validScriptSnapshotFile(snapshot.File) || snapshot.At.IsZero() || snapshot.Words < 0 ||
				(source != Save && source != Manual && source != BeforeRestore) {
				valid = false
				clear(stored)
				break
			}
			stored[snapshot.File] = snapshot
		}
	}

	snapshots := make([]Snapshot, 0, len(files))
	dirty := !valid || len(stored) != len(files)
	for _, file := range files {
		snapshot, found := stored[file]
		if !found {
			dirty = true
			path := filepath.Join(dir, file)
			content, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			info, err := os.Stat(path)
			if err != nil {
				return nil, err
			}
			snapshot = Snapshot{
				File: file, At: historyFileTime(file, info.ModTime()), Source: Save,
				Words: scriptSnapshotWords(string(content)),
			}
		}
		snapshots = append(snapshots, snapshot)
	}
	slices.SortFunc(snapshots, compareScriptSnapshots)
	if dirty {
		return snapshots, writeScriptHistoryIndex(dir, snapshots)
	}
	return snapshots, nil
}

func writeScriptHistoryIndex(dir string, snapshots []Snapshot) error {
	if snapshots == nil {
		snapshots = []Snapshot{}
	}
	raw, err := json.MarshalIndent(scriptHistoryIndexData{Snapshots: snapshots}, "", "  ")
	if err != nil {
		return err
	}
	return ktory.WriteTextFile(filepath.Join(dir, scriptHistoryIndex), string(raw)+"\n")
}

func pruneScriptHistory(dir string, snapshots []Snapshot, protect string) error {
	kept := make([]Snapshot, 0, len(snapshots))
	var pruneErr error
	automatic := 0
	if protect != "" {
		automatic++
	}
	for _, snapshot := range snapshots {
		if snapshot.Source != Manual && !snapshot.Pinned && snapshot.File != protect {
			automatic++
			if automatic > scriptBackupLimit {
				err := os.Remove(filepath.Join(dir, snapshot.File))
				if err == nil || errors.Is(err, os.ErrNotExist) {
					continue
				}
				pruneErr = errors.Join(pruneErr, err)
			}
		}
		kept = append(kept, snapshot)
	}
	if len(kept) == len(snapshots) {
		return pruneErr
	}
	return errors.Join(pruneErr, writeScriptHistoryIndex(dir, kept))
}

// Read returns snapshot text suitable for opening in the editor.
func Read(root, path, file string) (string, error) {
	content, err := readRawScriptSnapshot(root, path, file)
	if err == nil && !validScriptSnapshotText(content) {
		return "", ktory.ErrNotText
	}
	return content, err
}

// A save may have to copy a damaged external file byte for byte. Preserve
// those bytes as a backup, but prohibit opening them as a manuscript snapshot.
func validScriptSnapshotText(content string) bool {
	return utf8.ValidString(content) && !strings.ContainsRune(content, 0)
}

func scriptSnapshotWords(content string) int {
	if !validScriptSnapshotText(content) {
		return 0
	}
	return ktory.NewEditor(content).WordCount()
}

func readRawScriptSnapshot(root, path, file string) (string, error) {
	dir, err := BackupFolder(root, path)
	if err != nil {
		return "", err
	}
	unlock, err := lockScriptHistory(dir)
	if err != nil {
		return "", err
	}
	defer unlock()
	return readScriptSnapshotFile(dir, file)
}

func readScriptSnapshotFile(dir, file string) (string, error) {
	if !validScriptSnapshotFile(file) {
		return "", os.ErrInvalid
	}
	path := filepath.Join(dir, file)
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", ktory.ErrNotText
	}
	content, err := os.ReadFile(path)
	return string(content), err
}

// Edit applies only the metadata fields changed from the caller's view. A
// rename and a pin from different windows can therefore coexist.
func Edit(root, path string, before Snapshot, name string, pinned bool) error {
	dir, err := BackupFolder(root, path)
	if err != nil {
		return err
	}
	unlock, err := lockScriptHistory(dir)
	if err != nil {
		return err
	}
	defer unlock()
	snapshots, err := loadScriptHistoryDir(dir)
	if err != nil {
		return err
	}
	for i, snapshot := range snapshots {
		if snapshot.File != before.File {
			continue
		}
		if name != before.Name {
			snapshots[i].Name = strings.TrimSpace(name)
		}
		if pinned != before.Pinned {
			snapshots[i].Pinned = pinned
		}
		if err := writeScriptHistoryIndex(dir, snapshots); err != nil {
			return err
		}
		return pruneScriptHistory(dir, snapshots, "")
	}
	return os.ErrNotExist
}

func Delete(root, path, file string) error {
	dir, err := BackupFolder(root, path)
	if err != nil {
		return err
	}
	unlock, err := lockScriptHistory(dir)
	if err != nil {
		return err
	}
	defer unlock()
	snapshots, err := loadScriptHistoryDir(dir)
	if err != nil {
		return err
	}
	for i, snapshot := range snapshots {
		if snapshot.File != file {
			continue
		}
		if err := os.Remove(filepath.Join(dir, file)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return writeScriptHistoryIndex(dir, slices.Delete(snapshots, i, i+1))
	}
	return os.ErrNotExist
}

func HasOther(root, path string) (bool, error) {
	dir, err := BackupFolder(root, path)
	if err != nil {
		return false, err
	}
	parent, current := filepath.Dir(dir), filepath.Base(dir)
	prefix := current[:len(current)-8]
	if runtime.GOOS == "windows" {
		prefix = strings.ToLower(prefix)
	}
	entries, err := os.ReadDir(parent)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		name := e.Name()
		if runtime.GOOS == "windows" {
			name = strings.ToLower(name)
		}
		hash, sameStem := strings.CutPrefix(name, prefix)
		if !e.IsDir() || e.Name() == current || !sameStem || len(hash) != 8 || strings.ContainsFunc(hash, func(r rune) bool {
			return !strings.ContainsRune("0123456789abcdef", r)
		}) {
			continue
		}
		files, err := listScriptBackups(filepath.Join(parent, e.Name()))
		if err != nil {
			return false, err
		}
		if len(files) > 0 {
			return true, nil
		}
	}
	return false, nil
}
