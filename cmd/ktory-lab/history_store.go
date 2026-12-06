package main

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

	ktory "ktory-lab"
)

const (
	scriptBackupLimit     = 20
	scriptBackupTimestamp = "20060102-150405"
	scriptHistoryIndex    = "index.json"
	autoBackupInterval    = 5 * time.Minute
)

type scriptBackupError struct{ error }

type snapshotSource string

const (
	snapshotSave          snapshotSource = "save"
	snapshotManual        snapshotSource = "manual"
	snapshotBeforeRestore snapshotSource = "beforeRestore"
)

type scriptSnapshot struct {
	File   string         `json:"file"`
	At     time.Time      `json:"time"`
	Source snapshotSource `json:"source"`
	Name   string         `json:"name"`
	Pinned bool           `json:"pinned"`
	Words  int            `json:"words"`
}

type scriptHistoryIndexData struct {
	Snapshots []scriptSnapshot `json:"snapshots"`
}

// Each transaction uses a stable sidecar for locking across windows and
// processes. The index itself is atomically replaced, so its lock would not
// cover readers opening the new file.
func lockScriptHistory(dir string) (func(), error) {
	file, err := os.OpenFile(filepath.Join(dir, ".history.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	unlock, err := lockScriptHistoryFile(file)
	if err != nil {
		file.Close()
	}
	return unlock, err
}

func scriptBackupFolder(root, path string) (string, error) {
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

func writeScriptBackup(root, path string, now time.Time, automatic ...bool) error {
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
	_, err = saveScriptSnapshot(root, path, string(old), "", snapshotSave, now, len(automatic) > 0 && automatic[0])
	return err
}

func createScriptSnapshot(root, path, content, name string, source snapshotSource, now time.Time) (bool, error) {
	return saveScriptSnapshot(root, path, content, name, source, now, false)
}

func saveScriptSnapshot(root, path, content, name string, source snapshotSource, now time.Time, automatic bool) (bool, error) {
	dir, err := scriptBackupFolder(root, path)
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
		if source == snapshotBeforeRestore {
			break
		}
		if source == snapshotSave && previous.Source != snapshotSave {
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
	entry := scriptSnapshot{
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
	if source == snapshotBeforeRestore {
		protect = file
	}
	return true, pruneScriptHistory(dir, snapshots, protect)
}

func nextScriptSnapshotName(dir string, snapshots []scriptSnapshot, now time.Time) (string, error) {
	timestamp := now.Format(scriptBackupTimestamp)
	name := timestamp + ".ktr"
	_, err := os.Lstat(filepath.Join(dir, name))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	// Retention may have freed the original name while later captures still
	// share its instant. Their filename tiebreaker must remain increasing.
	tiedTime := slices.ContainsFunc(snapshots, func(snapshot scriptSnapshot) bool {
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

func compareScriptSnapshots(a, b scriptSnapshot) int {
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

func loadScriptHistory(root, path string) ([]scriptSnapshot, error) {
	if path == "" {
		return nil, nil
	}
	dir, err := scriptBackupFolder(root, path)
	if err != nil {
		return nil, err
	}
	unlock, err := lockScriptHistory(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer unlock()
	return loadScriptHistoryDir(dir)
}

func loadScriptHistoryDir(dir string) ([]scriptSnapshot, error) {
	files, err := listScriptBackups(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	stored := make(map[string]scriptSnapshot)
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
				(source != snapshotSave && source != snapshotManual && source != snapshotBeforeRestore) {
				valid = false
				clear(stored)
				break
			}
			stored[snapshot.File] = snapshot
		}
	}

	snapshots := make([]scriptSnapshot, 0, len(files))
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
			snapshot = scriptSnapshot{
				File: file, At: historyFileTime(file, info.ModTime()), Source: snapshotSave,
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

func writeScriptHistoryIndex(dir string, snapshots []scriptSnapshot) error {
	if snapshots == nil {
		snapshots = []scriptSnapshot{}
	}
	raw, err := json.MarshalIndent(scriptHistoryIndexData{Snapshots: snapshots}, "", "  ")
	if err != nil {
		return err
	}
	return ktory.WriteTextFile(filepath.Join(dir, scriptHistoryIndex), string(raw)+"\n")
}

func pruneScriptHistory(dir string, snapshots []scriptSnapshot, protect string) error {
	kept := make([]scriptSnapshot, 0, len(snapshots))
	var pruneErr error
	automatic := 0
	if protect != "" {
		automatic++
	}
	for _, snapshot := range snapshots {
		if snapshot.Source != snapshotManual && !snapshot.Pinned && snapshot.File != protect {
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

func readScriptSnapshot(root, path, file string) (string, error) {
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
	dir, err := scriptBackupFolder(root, path)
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

func editScriptSnapshot(root, path, file, name string, pinned bool) error {
	dir, err := scriptBackupFolder(root, path)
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
		snapshots[i].Name, snapshots[i].Pinned = strings.TrimSpace(name), pinned
		if err := writeScriptHistoryIndex(dir, snapshots); err != nil {
			return err
		}
		return pruneScriptHistory(dir, snapshots, "")
	}
	return os.ErrNotExist
}

func deleteScriptSnapshot(root, path, file string) error {
	dir, err := scriptBackupFolder(root, path)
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

func hasOtherScriptHistory(root, path string) (bool, error) {
	dir, err := scriptBackupFolder(root, path)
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
