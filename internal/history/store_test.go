package history

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	ktory "ktorium"
)

func putHistoryTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func saveHistoryTestSnapshot(t *testing.T, root, path, content, name string, source Source, at time.Time) bool {
	t.Helper()
	saved, err := Create(root, path, content, name, source, at)
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

func requireScriptHistory(t *testing.T, root, path string, count int) []Snapshot {
	t.Helper()
	got, err := Load(root, path)
	if err != nil || len(got) != count {
		t.Fatalf("history count = %d, err = %v, want %d", len(got), err, count)
	}
	return got
}

func TestLoadRejectsFilesInPlaceOfBackupDirectories(t *testing.T) {
	for _, scope := range []string{"backups", "script"} {
		t.Run(scope, func(t *testing.T) {
			root := t.TempDir()
			script := filepath.Join(root, "draft.ktr")
			dir, err := BackupFolder(root, script)
			if err != nil {
				t.Fatal(err)
			}
			requireScriptHistory(t, root, script, 0)
			blocked := dir
			if scope == "backups" {
				blocked = filepath.Dir(dir)
			}
			if err := os.MkdirAll(filepath.Dir(blocked), 0o700); err != nil {
				t.Fatal(err)
			}
			putHistoryTestFile(t, blocked, "blocks the history directory")
			if _, err := Load(root, script); err == nil {
				t.Fatalf("loading history silently ignored the file at %q", blocked)
			}
		})
	}
}

func TestScriptHistorySourcesAndAutomaticSaveInterval(t *testing.T) {
	root, path := t.TempDir(), filepath.Join(t.TempDir(), "draft.ktr")
	now := time.Date(2026, 12, 6, 14, 30, 0, 0, time.Local)
	backup := func(content string, at time.Duration, automatic bool) {
		t.Helper()
		putHistoryTestFile(t, path, content)
		if err := WriteBackup(root, path, now.Add(at), automatic); err != nil {
			t.Fatal(err)
		}
	}
	backup(": disk one", 0, true)
	backup(": recent automatic", 2*time.Minute, true)
	requireScriptHistory(t, root, path, 1)

	if saveHistoryTestSnapshot(t, root, path, ": disk one", "duplicate", Manual, now) {
		t.Fatal("a manual snapshot duplicated the latest saved contents")
	}
	working := ": 当前稿纸"
	if !saveHistoryTestSnapshot(t, root, path, working, "  milestone  ", Manual, now.Add(4*time.Minute)) {
		t.Fatal("manual snapshot was skipped")
	}
	if !saveHistoryTestSnapshot(t, root, path, working, "", BeforeRestore, now.Add(4*time.Minute)) {
		t.Fatal("identical pre-restore snapshot was skipped")
	}
	backup(": disk at five", 5*time.Minute, true)
	backup(": recent automatic", 6*time.Minute, true)
	backup(": disk at six manual", 6*time.Minute, false)
	backup(": disk at six manual", 7*time.Minute, false)
	got := requireScriptHistory(t, root, path, 5)
	want := []Source{Save, Save, BeforeRestore, Manual, Save}
	for i, source := range want {
		if got[i].Source != source {
			t.Fatalf("history entry %d = %s, want %s", i, got[i].Source, source)
		}
	}
	if got[3].Name != "milestone" || got[3].Words != 4 || !got[3].At.Equal(now.Add(4*time.Minute)) {
		t.Fatalf("manual metadata = %+v", got[3])
	}
	content, err := Read(root, path, got[3].File)
	if err != nil || content != working {
		t.Fatalf("manual contents = %q, %v", content, err)
	}
}

func TestScriptHistoryRetentionAndMetadataEdits(t *testing.T) {
	root, path := t.TempDir(), filepath.Join(t.TempDir(), "draft.ktr")
	now := time.Date(2026, 12, 6, 14, 30, 0, 0, time.Local)
	saveHistoryTestSnapshot(t, root, path, ": pinned backup", "", Save, now)
	pinned := requireScriptHistory(t, root, path, 1)[0]
	if err := Edit(root, path, pinned, "named and pinned", false); err != nil {
		t.Fatal(err)
	}
	// Another window pinned the entry from its original view.
	if err := Edit(root, path, pinned, pinned.Name, true); err != nil {
		t.Fatal(err)
	}
	saveHistoryTestSnapshot(t, root, path, ": manual", "", Manual, now)
	for i := range scriptBackupLimit + 5 {
		source := Save
		if i%2 == 0 {
			source = BeforeRestore
		}
		saveHistoryTestSnapshot(t, root, path, fmt.Sprintf(": auto %d", i), "", source, now)
	}
	got := requireScriptHistory(t, root, path, scriptBackupLimit+2)
	if oldest := got[len(got)-1]; oldest.File != pinned.File || oldest.Name != "named and pinned" || !oldest.Pinned {
		t.Fatalf("pinned entry was lost or edited: %+v", oldest)
	}
	manual := got[len(got)-2]
	if manual.Source != Manual {
		t.Fatalf("manual entry was pruned: %+v", manual)
	}
	if err := Edit(root, path, got[len(got)-1], "", false); err != nil {
		t.Fatal(err)
	}
	requireScriptHistory(t, root, path, scriptBackupLimit+1)
	if _, err := Read(root, path, pinned.File); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unpinned old save remains: %v", err)
	}
	if err := Delete(root, path, manual.File); err != nil {
		t.Fatal(err)
	}
	requireScriptHistory(t, root, path, scriptBackupLimit)
}

func TestScriptHistoryRebuildAndPathIsolation(t *testing.T) {
	root := t.TempDir()
	oldPath, newPath := filepath.Join(t.TempDir(), "draft.ktr"), filepath.Join(t.TempDir(), "draft.ktr")
	now := time.Date(2026, 12, 6, 14, 30, 0, 0, time.Local)
	saveHistoryTestSnapshot(t, root, oldPath, ": first", "manual title", Manual, now)
	dir, err := BackupFolder(root, oldPath)
	if err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(dir, scriptHistoryIndex)
	untracked := now.Add(time.Second).Format(scriptBackupTimestamp) + ".ktr"
	putHistoryTestFile(t, filepath.Join(dir, untracked), ": second")
	got := requireScriptHistory(t, root, oldPath, 2)
	if got[0].File != untracked || got[0].Source != Save || got[0].Words != 6 ||
		got[1].Source != Manual || got[1].Name != "manual title" {
		t.Fatalf("unregistered file recovery = %+v", got)
	}

	putHistoryTestFile(t, index, "{bad json")
	rebuilt := requireScriptHistory(t, root, oldPath, 2)
	if rebuilt[1].Source != Save || rebuilt[1].Name != "" || rebuilt[1].Words != 5 {
		t.Fatalf("corrupt index recovery = %+v", rebuilt)
	}
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	requireScriptHistory(t, root, oldPath, 2)
	if _, err := os.Stat(index); err != nil {
		t.Fatal(err)
	}

	requireScriptHistory(t, root, newPath, 0)
	if found, err := HasOther(root, newPath); err != nil || !found {
		t.Fatalf("old same-name folder was not found: %v, %v", found, err)
	}
	requireScriptHistory(t, root, "", 0)
	if _, err := Create(root, "", ": no path", "", Manual, now); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("created snapshot with no path: %v", err)
	}
}

func TestScriptHistoryCaptureTimeOrdersMixedFilenamesAndRecoverySurvivesClockChange(t *testing.T) {
	root, path := t.TempDir(), filepath.Join(t.TempDir(), "draft.ktr")
	now := time.Date(2026, 12, 6, 14, 30, 0, 0, time.Local)
	saveHistoryTestSnapshot(t, root, path, ": captured", "", Manual, now)
	dir, err := BackupFolder(root, path)
	if err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(dir, "legacy.ktr")
	putHistoryTestFile(t, legacy, ": legacy")
	if err := os.Chtimes(legacy, now.Add(time.Second), now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	saveHistoryTestSnapshot(t, root, path, ": clock set back", "", Manual, now.Add(-time.Hour))
	got := requireScriptHistory(t, root, path, 3)
	if got[0].File != "legacy.ktr" || got[2].File != now.Add(-time.Hour).Format(scriptBackupTimestamp)+".ktr" {
		t.Fatalf("capture order or collision-free name = %+v", got)
	}

	for i := range scriptBackupLimit {
		saveHistoryTestSnapshot(t, root, path, fmt.Sprintf(": version %d", i), "", Save, now.Add(time.Second*time.Duration(i+2)))
	}
	saveHistoryTestSnapshot(t, root, path, ": before restore", "", BeforeRestore, now.Add(-2*time.Hour))
	got = requireScriptHistory(t, root, path, scriptBackupLimit+2)
	recovery := got[len(got)-1]
	content, err := Read(root, path, recovery.File)
	if err != nil || recovery.Source != BeforeRestore || content != ": before restore" {
		t.Fatalf("recovery snapshot after clock change = %+v, %q, %v", recovery, content, err)
	}
}

func TestScriptHistoryConcurrentCapturePreservesMetadata(t *testing.T) {
	root, path := t.TempDir(), filepath.Join(t.TempDir(), "draft.ktr")
	now := time.Date(2026, 12, 6, 14, 30, 0, 0, time.Local)
	const count = 12
	var writers sync.WaitGroup
	for i := range count {
		writers.Go(func() {
			name := fmt.Sprintf("version %d", i)
			content := ": " + name
			saved, err := Create(root, path, content, name, Manual, now)
			if err != nil || !saved {
				t.Errorf("capture %d failed: %v", i, err)
			}
			if _, err := Load(root, path); err != nil {
				t.Errorf("concurrent list %d failed: %v", i, err)
			}
		})
	}
	writers.Wait()
	got := requireScriptHistory(t, root, path, count)
	for _, snapshot := range got {
		content, err := Read(root, path, snapshot.File)
		if err != nil || content != ": "+snapshot.Name || snapshot.Source != Manual {
			t.Fatalf("concurrent snapshot = %+v / %q, %v", snapshot, content, err)
		}
	}
}

func TestScriptHistoryConcurrentProcessesPreserveIndex(t *testing.T) {
	root, path := t.TempDir(), filepath.Join(t.TempDir(), "draft.ktr")
	const count = 8
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	var writers sync.WaitGroup
	for i := range count {
		writers.Go(func() {
			name := fmt.Sprintf("process %d", i)
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestScriptHistoryCaptureProcess$")
			cmd.Env = append(os.Environ(), "KTORY_HISTORY_TEST_ROOT="+root, "KTORY_HISTORY_TEST_PATH="+path, "KTORY_HISTORY_TEST_NAME="+name)
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("capture %d: %v: %s", i, err, output)
			}
		})
	}
	writers.Wait()
	got := requireScriptHistory(t, root, path, count)
	for _, snapshot := range got {
		content, err := Read(root, path, snapshot.File)
		if err != nil || content != ": "+snapshot.Name || snapshot.Source != Manual {
			t.Fatalf("concurrent process snapshot = %+v / %q, %v", snapshot, content, err)
		}
	}
}

func TestScriptHistoryCaptureProcess(t *testing.T) {
	root := os.Getenv("KTORY_HISTORY_TEST_ROOT")
	if root == "" {
		return
	}
	path, name := os.Getenv("KTORY_HISTORY_TEST_PATH"), os.Getenv("KTORY_HISTORY_TEST_NAME")
	now := time.Date(2026, 12, 6, 14, 30, 0, 0, time.Local)
	if !saveHistoryTestSnapshot(t, root, path, ": "+name, name, Manual, now) {
		t.Fatal("subprocess capture was skipped")
	}
}

func TestScriptHistoryPreservesInvalidDiskBytesButRejectsTheirRestoration(t *testing.T) {
	root, path := t.TempDir(), filepath.Join(t.TempDir(), "draft.ktr")
	now := time.Date(2026, 12, 6, 14, 30, 0, 0, time.Local)
	for i, damaged := range []string{"invalid \xff", "has a \x00"} {
		putHistoryTestFile(t, path, damaged)
		if err := WriteBackup(root, path, now.Add(time.Duration(i)*time.Minute), false); err != nil {
			t.Fatal(err)
		}
		latest := requireScriptHistory(t, root, path, i+1)[0]
		raw, err := readRawScriptSnapshot(root, path, latest.File)
		if err != nil || raw != damaged || latest.Words != 0 {
			t.Fatalf("damaged disk bytes were not preserved: %q, %+v, %v", raw, latest, err)
		}
		if _, err := Read(root, path, latest.File); !errors.Is(err, ktory.ErrNotText) {
			t.Fatalf("damaged snapshot could be opened: %v", err)
		}
	}
	snapshots := requireScriptHistory(t, root, path, 2)
	if _, err := Summarize(root, path, snapshots); err != nil {
		t.Fatalf("damaged snapshot blocked listing history: %v", err)
	}
}
