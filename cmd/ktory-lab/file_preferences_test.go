package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestStartupBlankStillPrefersRequestedScript(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "last.ktr")
	writeTestScript(t, path, ": previous")
	state := defaultFileState()
	state.LastPath = path
	state.Settings.Startup = "blank"
	doc, err := startupDocumentWithSettings("", state, path)
	if err != nil || doc.Path != "" || doc.Editor.Text != "" {
		t.Fatalf("blank startup = %q, %q, %v", doc.Path, doc.Editor.Text, err)
	}
	doc, err = startupDocumentWithSettings(path, state, "")
	if err != nil || doc.Path != path || doc.Editor.Text != ": previous" {
		t.Fatalf("explicit startup = %q, %q, %v", doc.Path, doc.Editor.Text, err)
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
	for i := range scriptBackupLimit + 3 {
		writeTestScript(t, path, fmt.Sprintf(": version %d", i))
		if err := writeScriptBackup(root, path, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeScriptBackup(root, path, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, err := backupsDirectory(root, path); err != nil || got != folder {
		t.Fatalf("backup folder after save = %q, %v, want %q", got, err, folder)
	}
	got, err := listScriptBackups(folder)
	if err != nil {
		t.Fatal(err)
	}
	want := make([]string, scriptBackupLimit)
	for i := range want {
		want[i] = now.Add(time.Duration(i+3)*time.Second).Format(scriptBackupTimestamp) + ".ktr"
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
	folder, err := scriptBackupFolder(root, a.doc.Path)
	if err != nil {
		t.Fatal(err)
	}
	tt.Type("first edit")
	a.saveFile()
	names, err := listScriptBackups(folder)
	if err != nil || len(names) != 1 {
		t.Fatalf("first backup = %q, %v", names, err)
	}
	assertScriptOnDisk(t, filepath.Join(folder, names[0]), ": old text")
	a.files.state.Settings.Backup = false
	tt.Type("second edit")
	a.saveFile()
	after, err := listScriptBackups(folder)
	if err != nil || !slices.Equal(after, names) {
		t.Fatalf("disabled backups changed the folder = %q, %v", after, err)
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
	folder, err := scriptBackupFolder(root, path)
	if err != nil {
		t.Fatal(err)
	}
	names, err := listScriptBackups(folder)
	if err != nil || len(names) != 1 {
		t.Fatalf("Save As backup = %q, %v", names, err)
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

type testAssociationRegistry struct {
	values       map[[2]string]string
	failKey      string
	changeEvents int
}

func (r *testAssociationRegistry) readString(key, name string) (string, error) {
	if value, ok := r.values[[2]string{key, name}]; ok {
		return value, nil
	}
	return "", os.ErrNotExist
}

func (r *testAssociationRegistry) hasValue(key, name string) bool {
	_, ok := r.values[[2]string{key, name}]
	return ok
}

func (r *testAssociationRegistry) writeString(key, name, value string) error {
	if key == r.failKey {
		return os.ErrPermission
	}
	r.values[[2]string{key, name}] = value
	return nil
}

func (r *testAssociationRegistry) notifyChanged() { r.changeEvents++ }

func TestFileAssociationRegistersOnlyTheCurrentUsersHandler(t *testing.T) {
	const executable = `C:\Some Folder\Ktory.exe`
	registry := &testAssociationRegistry{values: make(map[[2]string]string)}
	if got := readFileAssociation(registry, executable); got != associationUnregistered {
		t.Fatalf("registration status before registering = %v", got)
	}
	if err := writeFileAssociation(registry, executable, tr("fileAssociationName")); err != nil {
		t.Fatal(err)
	}
	want := map[[2]string]string{
		{`Software\Classes\Ktory.Script`, ""}:                     "Ktory 剧本",
		{`Software\Classes\Ktory.Script\DefaultIcon`, ""}:         `"C:\Some Folder\Ktory.exe",0`,
		{`Software\Classes\Ktory.Script\shell\open\command`, ""}:  `"C:\Some Folder\Ktory.exe" "%1"`,
		{`Software\Classes\.ktr\OpenWithProgids`, "Ktory.Script"}: "",
	}
	if !maps.Equal(registry.values, want) || registry.changeEvents != 1 {
		t.Fatalf("registry values = %v, notifications = %d", registry.values, registry.changeEvents)
	}
	if got := readFileAssociation(registry, strings.ToLower(executable)); got != associationRegistered {
		t.Fatalf("registration status for same Windows path = %v", got)
	}
	if got := readFileAssociation(registry, `D:\Ktory.exe`); got != associationElsewhere {
		t.Fatalf("registration status for other Windows path = %v", got)
	}
	registry.failKey = scriptIconKey
	if err := writeFileAssociation(registry, `D:\Ktory.exe`, tr("fileAssociationName")); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("failed registration = %v", err)
	}
	if registry.changeEvents != 1 {
		t.Fatalf("notified the shell of a failed registration: %d", registry.changeEvents)
	}
	registry.failKey = ""
	if err := writeFileAssociation(registry, `D:\Ktory.exe`, tr("fileAssociationName")); err != nil {
		t.Fatal(err)
	}
	if got := readFileAssociation(registry, `D:\Ktory.exe`); got != associationRegistered || registry.changeEvents != 2 {
		t.Fatalf("status after registering another copy = %v, notifications = %d", got, registry.changeEvents)
	}
}
