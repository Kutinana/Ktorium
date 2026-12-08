package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ktorium/internal/history"
)

func TestStartupBlankStillPrefersRequestedScript(t *testing.T) {
	dir := t.TempDir()
	name := "我的 剧本.ktr"
	path := filepath.Join(dir, name)
	writeTestScript(t, path, ": previous")
	state := defaultFileState()
	state.LastPath = path
	state.Settings.Startup = "blank"
	doc, err := startupDocumentWithSettings("", state, path)
	if err != nil || doc.Path != "" || doc.Editor.Text != "" {
		t.Fatalf("blank startup = %q, %q, %v", doc.Path, doc.Editor.Text, err)
	}
	t.Chdir(dir)
	for _, arg := range []string{path, name} {
		options, err := parseLaunchOptions([]string{arg})
		if err != nil {
			t.Fatalf("launch argument %q: %v", arg, err)
		}
		doc, err = startupDocumentWithSettings(options.path, state, "")
		if err != nil || doc.Path != path || doc.Editor.Text != ": previous" {
			t.Fatalf("explicit startup with %q = %q, %q, %v", arg, doc.Path, doc.Editor.Text, err)
		}
	}
	doc, err = startupDocumentWithSettings(filepath.Join(dir, "missing.ktr"), state, path)
	if !errors.Is(err, os.ErrNotExist) || doc.Path != "" {
		t.Fatalf("failed explicit startup = %q, %v", doc.Path, err)
	}
}

func TestAutoSaveAfterLastEditUsesWindowClock(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1000)
	a.files.state.Settings.AutoSave = "idle"
	tt.Type("a")
	tt.Advance(1500 * time.Millisecond)
	assertScriptOnDisk(t, a.doc.Path, ": text")
	tt.Type("b")
	tt.Advance(1999 * time.Millisecond)
	assertScriptOnDisk(t, a.doc.Path, ": text")
	tt.Advance(time.Millisecond)
	assertScriptOnDisk(t, a.doc.Path, a.doc.Editor.Text)
	if a.doc.Dirty() {
		t.Fatal("idle autosave did not clear the dirty state")
	}
}

func TestAutoSaveBackupIntervalDoesNotThrottleManualSave(t *testing.T) {
	a, tt := openTestLab(t, ": original", 1000)
	root := t.TempDir()
	a.files.location = filepath.Join(root, "settings.json")
	a.files.state.Settings.AutoSave = "idle"

	tt.Type("a")
	tt.Frame()
	tt.Advance(idleAutoSaveDelay + time.Second)
	requireScriptHistory(t, root, a.doc.Path, 1)
	tt.Type("b")
	tt.Frame()
	tt.Advance(idleAutoSaveDelay + time.Second)
	requireScriptHistory(t, root, a.doc.Path, 1)
	second := a.doc.Editor.Text
	assertScriptOnDisk(t, a.doc.Path, second)

	tt.Type("c")
	tt.Key(ui.Ctrl, ui.KeyS)
	snapshots := requireScriptHistory(t, root, a.doc.Path, 2)
	latest, err := history.Read(root, a.doc.Path, snapshots[0].File)
	if err != nil || latest != second {
		t.Fatalf("manual backup at less than five minutes = %q, %v, want %q", latest, err, second)
	}

	tt.Advance(5 * time.Minute)
	tt.Type("d")
	tt.Frame()
	tt.Advance(idleAutoSaveDelay + time.Second)
	if a.doc.Dirty() {
		t.Fatalf("the idle write did not complete, notice = %+v", a.files.notice)
	}
	requireScriptHistory(t, root, a.doc.Path, 3)
}

func TestAutoSaveOnBlurOnlySavesFilesWithPaths(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1000)
	a.files.state.Settings.AutoSave = "blur"
	tt.Type("a")
	tt.Advance(time.Minute)
	assertScriptOnDisk(t, a.doc.Path, ": text")
	a.autoSaveOnBlur()
	assertScriptOnDisk(t, a.doc.Path, a.doc.Editor.Text)
	if a.doc.Dirty() {
		t.Fatal("blur autosave did not clear the dirty state")
	}

	a.requestNew()
	dialogs := &testFileDialogs{savePath: filepath.Join(t.TempDir(), "unexpected.ktr")}
	a.files.dialogs = dialogs
	tt.Type("draft")
	a.autoSaveOnBlur()
	a.files.state.Settings.AutoSave = "idle"
	tt.Frame()
	tt.Advance(idleAutoSaveDelay)
	if !a.doc.Dirty() || a.doc.Path != "" || len(dialogs.saveCalls) != 0 {
		t.Fatal("autosave tried to give an untitled draft a filename")
	}
}

func TestScriptBackupNamesDeduplicationAndRetention(t *testing.T) {
	const (
		retention = 20
		timestamp = "20060102-150405"
	)
	root, source := t.TempDir(), t.TempDir()
	path := filepath.Join(source, "draft.ktr")
	now := time.Date(2026, 12, 6, 14, 30, 0, 0, time.UTC)
	fullPath := path
	if runtime.GOOS == "windows" {
		fullPath = strings.ToLower(fullPath)
	}
	hash := sha256.Sum256([]byte(fullPath))
	folder := filepath.Join(root, "backups", fmt.Sprintf("draft-%x", hash[:4]))

	if got, err := backupsDirectory(root, path); err != nil || got != filepath.Join(root, "backups") {
		t.Fatalf("backup folder before first save = %q, %v", got, err)
	}
	for i := range retention + 3 {
		writeTestScript(t, path, fmt.Sprintf(": version %d", i))
		if err := history.WriteBackup(root, path, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := history.WriteBackup(root, path, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, err := backupsDirectory(root, path); err != nil || got != folder {
		t.Fatalf("backup folder after save = %q, %v, want %q", got, err, folder)
	}
	got := backupNames(t, root, path)
	want := make([]string, retention)
	for i := range want {
		want[i] = now.Add(time.Duration(i+3)*time.Second).Format(timestamp) + ".ktr"
	}
	if !slices.Equal(got, want) {
		t.Fatalf("backup names = %q, want %q", got, want)
	}
	assertScriptOnDisk(t, filepath.Join(folder, want[0]), ": version 3")
	assertScriptOnDisk(t, filepath.Join(folder, want[len(want)-1]), ": version 22")
}

func TestSaveBacksUpOverwrittenBytesAndHonorsBackupSwitch(t *testing.T) {
	a, tt := openTestLab(t, ": old text", 1000)
	root := t.TempDir()
	a.files.location = filepath.Join(root, "state-mygo.json")
	folder, err := history.BackupFolder(root, a.doc.Path)
	if err != nil {
		t.Fatal(err)
	}
	tt.Type("first edit")
	a.saveFile()
	names := backupNames(t, root, a.doc.Path)
	if len(names) != 1 {
		t.Fatalf("first backup = %q", names)
	}
	assertScriptOnDisk(t, filepath.Join(folder, names[0]), ": old text")
	a.files.state.Settings.Backup = false
	tt.Type("second edit")
	a.saveFile()
	after := backupNames(t, root, a.doc.Path)
	if !slices.Equal(after, names) {
		t.Fatalf("disabled backups changed the folder = %q", after)
	}
	assertScriptOnDisk(t, a.doc.Path, a.doc.Editor.Text)
}

func TestSaveAsBacksUpItsDestination(t *testing.T) {
	a, tt := openTestLab(t, ": working copy", 1000)
	source := a.doc.Path
	root := t.TempDir()
	path := filepath.Join(t.TempDir(), "target.ktr")
	writeTestScript(t, path, ": former destination")
	a.files.location = filepath.Join(root, "state-mygo.json")

	tt.Type("edited")
	a.retrySavePath(path)
	folder, err := history.BackupFolder(root, path)
	if err != nil {
		t.Fatal(err)
	}
	names := backupNames(t, root, path)
	if len(names) != 1 {
		t.Fatalf("Save As backup = %q", names)
	}
	assertScriptOnDisk(t, filepath.Join(folder, names[0]), ": former destination")
	assertScriptOnDisk(t, source, ": working copy")
	assertScriptOnDisk(t, path, a.doc.Editor.Text)
}

func TestBackupFailureLeavesOriginalScriptAndShowsSaveNotice(t *testing.T) {
	a, tt := openTestLab(t, ": original", 1000)
	root := t.TempDir()
	a.files.location = filepath.Join(root, "state-mygo.json")
	writeTestScript(t, filepath.Join(root, "backups"), "not a directory")
	a.files.state.Settings.AutoSave = "idle"
	tt.Type("edit")
	tt.Advance(idleAutoSaveDelay)
	assertScriptOnDisk(t, a.doc.Path, ": original")
	if !a.doc.Dirty() || a.files.notice == nil || !a.files.notice.Error ||
		a.files.notice.Text != tr("backupWriteError") || len(a.files.notice.Actions) == 0 {
		t.Fatalf("backup failure notice = %+v, dirty = %v", a.files.notice, a.doc.Dirty())
	}
}

func assertScriptOnDisk(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("disk contents at %q = %q, %v, want %q", path, got, err, want)
	}
}

func requireScriptHistory(t *testing.T, root, path string, count int) []history.Snapshot {
	t.Helper()
	snapshots, err := history.Load(root, path)
	if err != nil || len(snapshots) != count {
		t.Fatalf("history count = %d, err = %v, want %d", len(snapshots), err, count)
	}
	return snapshots
}

func backupNames(t *testing.T, root, path string) []string {
	t.Helper()
	snapshots, err := history.Load(root, path)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(snapshots))
	for _, snapshot := range snapshots {
		names = append(names, snapshot.File)
	}
	slices.Sort(names)
	return names
}
