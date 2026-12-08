package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/filelock"
	"ktorium/internal/history"
)

func setupHistoryLab(t *testing.T, source string) (*lab, *ui.Tester, string) {
	t.Helper()
	a, tt := openTestLab(t, source, 1060)
	root := t.TempDir()
	a.files.location = filepath.Join(root, "settings.json")
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	return a, tt, root
}

func waitHistory(t *testing.T, tt *ui.Tester, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for {
		tt.Frame()
		if done() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("history worker did not finish: %v", tt.Texts())
		}
		time.Sleep(time.Millisecond)
	}
}

func clickHistory(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("cannot click %q: %v (%v)", label, err, tt.Texts())
	}
}

func createHistoryFixture(t *testing.T, a *lab, root, text, name string, at time.Time) {
	t.Helper()
	if created, err := history.Create(root, a.doc.Path, text, name, history.Manual, at); !created || err != nil {
		t.Fatalf("snapshot fixture was not created: %v, %v", created, err)
	}
}

func replaceHistoryFixture(t *testing.T, a *lab, text string) {
	t.Helper()
	e := a.doc.Editor
	if !e.ApplyScriptSettingsEdits(ktory.ScriptSettingsEdit{End: len(e.Text), Text: text}) {
		t.Fatal("test fixture edit was not applied")
	}
}

func openHistoryDetailFixture(t *testing.T, a *lab, tt *ui.Tester, name string) {
	t.Helper()
	a.openSettingsPage("history", "")
	waitHistory(t, tt, func() bool { return a.settingsPage.history.ready })
	clickHistory(t, tt, name)
	waitHistory(t, tt, func() bool {
		return a.settingsPage.history.detail.comparison(a.doc.Editor.Text) != nil
	})
	if !a.historyDetailOpen() || a.settingsPage.width.Value != 880 {
		t.Fatal("snapshot detail did not open at the wide settings card size")
	}
}

func TestHistoryUntitledStateSavesWithSaveAs(t *testing.T) {
	a, tt, _ := setupHistoryLab(t, "")
	a.requestNew()
	dialog := &testFileDialogs{savePath: filepath.Join(t.TempDir(), "first")}
	a.files.dialogs = dialog
	a.openManualSnapshot()
	tt.Frame()
	if !tt.HasText(tr("historyUntitled")) || a.settingsPage.history.dialog.open {
		t.Fatal("history must require a path before offering a name field")
	}
	clickHistory(t, tt, tr("historySaveAs"))
	waitHistory(t, tt, func() bool { return a.doc.Path != "" && a.settingsPage.history.ready })
	if a.doc.Path != dialog.savePath+".ktr" || len(dialog.saveCalls) != 1 ||
		!tt.HasText(tr("historyCurrent")) || !tt.HasText(tr("historyNone")) {
		t.Fatalf("saving the draft did not unlock its empty history: %q %v", a.doc.Path, tt.Texts())
	}
}

func TestHistoryManualSnapshotUsesUnsavedContentAndDeduplicates(t *testing.T) {
	a, tt, root := setupHistoryLab(t, ": disk")
	replaceHistoryFixture(t, a, ": current")
	a.files.state.Settings.Backup = false
	entry, ok := a.chromeCommand("file.snapshot")
	if !ok || entry.shortcut != "" {
		t.Fatal("missing unbound snapshot command")
	}
	entry.action()
	tt.Frame()
	if !tt.Focused(tr("historyName")) {
		t.Fatal("snapshot command did not focus the optional name field")
	}
	tt.Type("Checkpoint")
	tt.Key(0, ui.KeyEnter)
	waitHistory(t, tt, func() bool { return a.settingsPage.history.ready && tt.HasText("Checkpoint") })
	got, err := history.Load(root, a.doc.Path)
	if err != nil || len(got) != 1 || got[0].Name != "Checkpoint" || got[0].Source != history.Manual ||
		!tt.HasText(tr("historyUnsaved")) || !tt.HasText(tr("historyBackupOff")) {
		t.Fatalf("incorrect manual history: %+v, %v, %v", got, err, tt.Texts())
	}
	if content, err := history.Read(root, a.doc.Path, got[0].File); err != nil || content != ": current" {
		t.Fatalf("manual snapshot has %q, %v", content, err)
	}
	assertScriptOnDisk(t, a.doc.Path, ": disk")
	clickHistory(t, tt, tr("commandFileSnapshot"))
	tt.Key(0, ui.KeyEnter)
	if a.files.toast.Text != tr("historyUnchanged") {
		t.Fatalf("unmodified content was not reported: %v", a.files.toast.Text)
	}
	if got, err := history.Load(root, a.doc.Path); err != nil || len(got) != 1 {
		t.Fatalf("duplicate was stored: %+v, %v", got, err)
	}
}

func TestHistoryCompareAndRestoreKeepTheNormalUndoStack(t *testing.T) {
	const older = "=== First ===\n  : 海 first\n  : near context\n  : 河 extra\n  : same 1\n  : same 2\n  : same 3\n  : same 4\n  : same 5\n=== Second ===\n  : 港 second"
	current := strings.NewReplacer("海", "深", "河", "湖", "港", "漯").Replace(older)
	a, tt, root := setupHistoryLab(t, older)
	a.files.state.Settings.Backup = false
	createHistoryFixture(t, a, root, older, "Earlier draft", a.fileNow())
	replaceHistoryFixture(t, a, current)
	openHistoryDetailFixture(t, a, tt, "Earlier draft")

	result := a.settingsPage.history.detail.result
	if result.err != nil || len(result.diff.Hunks) != 2 || !tt.HasText(counted("historyOmitted", 2)) ||
		len(result.diff.Hunks[0].Edits) != 2 || result.diff.Hunks[0].Section != "First" || result.diff.Hunks[1].Section != "Second" {
		t.Fatalf("diff did not render two hunks and a fold: %+v, %v", result.diff, tt.Texts())
	}
	clickHistory(t, tt, counted("historyOmitted", 2))
	if tt.HasText(counted("historyOmitted", 2)) {
		t.Fatal("unchanged rows did not expand")
	}
	clickHistory(t, tt, tr("historyNext"))
	if a.settingsPage.history.detail.hunk != 1 {
		t.Fatal("Next did not navigate to the second change")
	}
	clickHistory(t, tt, tr("historyFull"))
	if a.settingsPage.history.detail.fullView == nil || !a.settingsPage.history.detail.fullView.ReadOnly {
		t.Fatal("full source was not displayed selectably in the read-only source editor")
	}
	sourceView, ok := tt.AccessByRole(ui.RoleTextField, tr("historyFull"))
	if !ok {
		t.Fatal("full source has no accessible text")
	}
	tt.ClickAt(sourceView.Bounds.X+90, sourceView.Bounds.Y+12)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != older {
		t.Fatalf("full source copied %q, want %q", tt.Clipboard(), older)
	}
	clickHistory(t, tt, tr("historyChanges"))

	part := strings.Replace(older, "港 second", "漯 second", 1)
	a.restoreHistoryPart(result, 0)
	requireSource(t, a, part)
	if !a.settingsPage.open || a.files.toast.Text != tr("historyPartRestored") {
		t.Fatal("segment restore closed history or failed to show the undo toast")
	}
	recoveries, err := history.Load(root, a.doc.Path)
	if err != nil || len(recoveries) != 2 || recoveries[0].Source != history.BeforeRestore {
		t.Fatalf("segment restore did not save the preceding text: %+v, %v", recoveries, err)
	}
	if backup, err := history.Read(root, a.doc.Path, recoveries[0].File); err != nil || backup != current {
		t.Fatalf("before-segment snapshot = %q, %v", backup, err)
	}
	a.files.toast.Actions[0].Run()
	requireSource(t, a, current)

	waitHistory(t, tt, func() bool { return a.settingsPage.history.detail.comparison(current) != nil })
	clickHistory(t, tt, tr("historyRestoreAll"))
	if a.files.confirm != nil {
		t.Fatal("an undoable restore interrupted the author with a confirmation")
	}
	requireSource(t, a, older)
	if a.settingsPage.open || !a.doc.Dirty() || len(a.files.toast.Actions) != 1 {
		t.Fatal("whole restore must close history, mark the manuscript dirty, and offer undo")
	}
	recoveries, err = history.Load(root, a.doc.Path)
	n := 0
	for _, snapshot := range recoveries {
		if snapshot.Source != history.BeforeRestore {
			continue
		}
		n++
		if backup, err := history.Read(root, a.doc.Path, snapshot.File); err != nil || backup != current {
			t.Fatalf("before-restore snapshot = %q, %v", backup, err)
		}
	}
	if err != nil || n != 2 {
		t.Fatalf("each restore must create its own recovery snapshot: %+v, %v", recoveries, err)
	}
	assertScriptOnDisk(t, a.doc.Path, older)
	a.files.toast.Actions[0].Run()
	requireSource(t, a, current)
	if !a.doc.Editor.Undo() || a.doc.Editor.Text != older || a.doc.Dirty() {
		t.Fatal("restores added more than one undo step or left the dirty flag after undo")
	}
}

func TestHistoryDetailPausesIdleAndBlurAutosave(t *testing.T) {
	a, tt, root := setupHistoryLab(t, ": saved")
	createHistoryFixture(t, a, root, ": saved", "Baseline", a.fileNow())
	a.files.state.Settings.AutoSave = "idle"
	replaceHistoryFixture(t, a, ": unsaved")
	tt.Frame()
	tt.Advance(time.Second)
	openHistoryDetailFixture(t, a, tt, "Baseline")
	if !a.files.autoSavePaused {
		t.Fatal("opening history details did not pause the idle timer")
	}
	tt.Advance(3 * time.Second)
	assertScriptOnDisk(t, a.doc.Path, ": saved")
	a.files.state.Settings.AutoSave = "blur"
	a.autoSaveOnBlur()
	assertScriptOnDisk(t, a.doc.Path, ": saved")
	a.files.state.Settings.AutoSave = "idle"
	a.backSettingsPage()
	tt.Frame()
	tt.Advance(999 * time.Millisecond)
	assertScriptOnDisk(t, a.doc.Path, ": saved")
	tt.Advance(time.Millisecond)
	assertScriptOnDisk(t, a.doc.Path, ": unsaved")
}

func TestHistoryInspectorAndPaletteEntries(t *testing.T) {
	a, tt, _ := setupHistoryLab(t, ": source")
	tt.Key(ui.Ctrl, ui.KeyComma)
	tt.Type(tr("commandFileHistory"))
	if slices.ContainsFunc(a.settingsPage.targets, func(target settingsTarget) bool { return target.category == "history" }) {
		t.Fatal("program settings included document history")
	}
	tt.Key(ui.Alt, ui.Key4)
	tt.Type(tr("commandFileHistory"))
	if !slices.ContainsFunc(a.settingsPage.targets, func(target settingsTarget) bool { return target.category == "history" }) {
		t.Fatal("inspector search did not find document history")
	}
	menu := a.fileMenu()
	if slices.ContainsFunc(menu, func(item menuItem) bool { return item.id == "file.history" || item.id == "file.snapshot" }) {
		t.Fatal("File menu duplicated the inspector's history entry")
	}
	for _, id := range []string{"file.history", "file.snapshot"} {
		if !slices.ContainsFunc(a.paletteCommands(), func(item paletteCommand) bool { return item.id == id && item.group == tr("chromeScript") }) {
			t.Fatalf("%s is missing from the script commands", id)
		}
	}
}

func TestHistoryMetadataAndSaveAsUseCurrentPath(t *testing.T) {
	a, tt, root := setupHistoryLab(t, ": original")
	originalPath := a.doc.Path
	createHistoryFixture(t, a, root, ": original", "Original", a.fileNow())
	a.openSettingsPage("history", "")
	waitHistory(t, tt, func() bool { return a.settingsPage.history.ready })

	openOptions := func() {
		t.Helper()
		box := settingsButtonBounds(t, tt, tr("historyOptions"))
		tt.Move(box.X+box.W/2, box.Y+box.H/2)
		clickHistory(t, tt, tr("historyOptions"))
	}
	openOptions()
	clickHistory(t, tt, tr("historyRename"))
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Renamed")
	tt.Key(0, ui.KeyEnter)
	waitHistory(t, tt, func() bool { return a.settingsPage.history.ready && tt.HasText("Renamed") })
	openOptions()
	clickHistory(t, tt, tr("historyPin"))
	waitHistory(t, tt, func() bool {
		return a.settingsPage.history.ready && a.settingsPage.history.list.snapshots[0].Pinned
	})
	openOptions()
	clickHistory(t, tt, tr("historyDelete"))
	if a.files.confirm == nil || a.files.confirm.Title != tr("historyDeleteQuestion") {
		t.Fatal("deletion did not ask for confirmation")
	}
	a.answerFileConfirmation(fileCancel)
	if entries, err := history.Load(root, originalPath); err != nil || len(entries) != 1 {
		t.Fatalf("cancel deleted the snapshot: %v, %v", entries, err)
	}

	dialog := &testFileDialogs{savePath: filepath.Join(t.TempDir(), filepath.Base(originalPath))}
	a.files.dialogs = dialog
	a.saveAs()
	waitHistory(t, tt, func() bool { return a.doc.Path == dialog.savePath && a.settingsPage.history.ready })
	if !tt.HasText(tr("historyOtherPath")) || len(a.settingsPage.history.list.snapshots) != 0 {
		t.Fatal("Save As must open the empty history for the new path and mention the old folder")
	}
	if entries, err := history.Load(root, originalPath); err != nil || len(entries) != 1 || !entries[0].Pinned {
		t.Fatalf("Save As changed the original path's history: %v, %v", entries, err)
	}
}

func TestHistoryReadRetryKeepsTheInspectorOpen(t *testing.T) {
	a, tt, root := setupHistoryLab(t, ": saved")
	dir, err := history.BackupFolder(root, a.doc.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Dir(dir), []byte("obstruct backup folder"), 0600); err != nil {
		t.Fatal(err)
	}
	a.openSettingsPage("history", "")
	waitHistory(t, tt, func() bool { return tt.HasText(tr("historyReadError")) })
	if err := os.Remove(filepath.Dir(dir)); err != nil {
		t.Fatal(err)
	}
	createHistoryFixture(t, a, root, ": captured", "Recovered", a.fileNow())
	clickHistory(t, tt, messages().FileRetry())
	waitHistory(t, tt, func() bool { return tt.HasText("Recovered") })
	if !a.settingsPage.open || a.settingsPage.category != "history" {
		t.Fatal("retry navigated away from history")
	}
}

func TestHistoryShowsPendingEditsInOrderAndRollsBackFailedWrite(t *testing.T) {
	a, tt, root := setupHistoryLab(t, ": draft")
	createHistoryFixture(t, a, root, ": saved", "Before", a.fileNow())
	a.openSettingsPage("history", "")
	s := &a.settingsPage.history
	waitHistory(t, tt, func() bool { return s.ready })
	snapshot := s.list.snapshots[0]
	dir, err := history.BackupFolder(root, a.doc.Path)
	if err != nil {
		t.Fatal(err)
	}
	lock, err := os.OpenFile(filepath.Join(dir, ".history.lock"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := filelock.Lock(lock)
	if err != nil {
		lock.Close()
		t.Fatal(err)
	}
	release := sync.OnceFunc(unlock)
	defer release()
	a.editHistorySnapshot(a.doc.Path, snapshot, "After", false)
	tt.Frame()
	if !tt.HasText("After") || s.list.snapshots[0].Name != "Before" {
		t.Fatal("the row did not show the new name while the index was locked")
	}
	visible := snapshot
	visible.Name = "After"
	a.editHistorySnapshot(a.doc.Path, visible, visible.Name, true)
	release()
	waitHistory(t, tt, func() bool { return len(s.edits) == 0 && s.ready })
	snapshot = s.list.snapshots[0]
	if snapshot.Name != "After" || !snapshot.Pinned {
		t.Fatalf("ordered metadata writes lost an edit: %+v", snapshot)
	}

	location := a.files.location
	a.files.location = filepath.Join(t.TempDir(), "missing", "settings.json")
	a.editHistorySnapshot(a.doc.Path, snapshot, "Unwritable", true)
	a.files.location = location
	waitHistory(t, tt, func() bool { return len(s.edits) == 0 && s.ready })
	if !tt.HasText("After") || tt.HasText("Unwritable") || !strings.Contains(a.files.toast.Text, tr("historyUpdateError")) {
		t.Fatal("failed rename did not restore the saved row and explain the failure")
	}
}
