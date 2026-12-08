package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

func TestProjectFolderDialogSwitchSaveAndStartup(t *testing.T) {
	a, tt := openTestLab(t, ": standalone", 1120)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	folder := t.TempDir()
	writeOverviewFile(t, folder, "opening.ktr", ": first")
	writeOverviewFile(t, folder, "scenes/chapter.ktr", ": second")
	dialogs := &testFileDialogs{openPath: folder}
	a.files.dialogs = dialogs

	tt.Key(ui.Ctrl|ui.Shift, ui.KeyO)
	if len(dialogs.openCalls) != 1 || !dialogs.openCalls[0].Directory || a.project.workspace == nil {
		t.Fatalf("Open Project did not use a folder dialog: %+v", dialogs.openCalls)
	}
	root := a.project.workspace.Root()
	first, second := filepath.Join(root, "opening.ktr"), filepath.Join(root, "scenes", "chapter.ktr")
	if a.doc.Path != first || !a.splitShown || a.projectSidebarWidth() == 0 {
		t.Fatalf("workspace did not show its first manuscript, sidebar and preview: %q", a.doc.Path)
	}
	place(t, a, tt, 0, ktory.BodyField, -1)
	tt.Type("!")
	if err := tt.Click("scenes/chapter.ktr"); err != nil {
		t.Fatal(err)
	}
	if a.files.confirm == nil || a.doc.Path != first {
		t.Fatal("switching away from a dirty manuscript skipped the confirmation")
	}
	tt.Key(0, ui.KeyEscape)
	if a.doc.Path != first || !a.doc.Dirty() {
		t.Fatal("canceling the switch lost the draft")
	}
	if err := tt.Click("scenes/chapter.ktr"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	if text, err := os.ReadFile(first); err != nil || string(text) != ": first!" || a.doc.Path != second {
		t.Fatalf("switch did not save the old manuscript: path %q, saved %q, error %v", a.doc.Path, text, err)
	}
	if context := a.projectContext(); context.root() != root || context.tagManifestPath() != filepath.Join(root, tagCatalogName) {
		t.Fatalf("nested manuscript changed project resource paths: %+v", context)
	}
	doc, session, err := startupWorkspace("", a.files.state, "")
	if err != nil || session.workspace == nil || doc.Path != second || session.workspace.Root() != root {
		t.Fatalf("startup did not reopen the project and its last manuscript: %q, %+v, %v", doc.Path, session.workspace, err)
	}
	a.closeProject()
	if a.doc.Path != second || a.project.workspace != nil || a.files.state.ProjectRoot != "" ||
		a.projectContext().root() != filepath.Dir(second) {
		t.Fatal("closing the project did not leave the active manuscript open as a standalone file")
	}
}

func TestProjectSharedSymbolsDiagnosticsAndNavigation(t *testing.T) {
	const source = "yue: 风来了\n-> Ending\n=> Missing"
	folder := t.TempDir()
	writeOverviewFile(t, folder, "opening.ktr", source)
	writeOverviewFile(t, folder, "cast.ktr", "@speaker yue: zh=月岛")
	writeOverviewFile(t, folder, "scenes/final.ktr", "// here\n=== Ending ===\n  : 终")
	a, tt := openTestLab(t, ": standalone", 940)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.requestProjectPath(folder)
	a.requestProjectFile(filepath.Join(a.project.workspace.Root(), "opening.ktr"))
	tt.Frame()
	if a.doc.Editor.SpeakerDisplayName("yue") != "月岛" || len(a.doc.Editor.UndeclaredSpeakers()) != 0 || a.doc.Dirty() {
		t.Fatal("project speaker did not resolve without changing the active manuscript")
	}
	a.preview.errorSource = source
	a.preview.errorBar.set(coreError{Line: 2, Column: 1, Message: "Target section '=== Ending ===' not found in file (referenced by jump at line 2). (Line: 2, Column: 1)"})
	tt.Frame()
	if errors, _, _ := a.problems.counts(); errors != 1 ||
		!slices.ContainsFunc(a.problems.visible, func(p scriptProblem) bool { return p.reason == messages().ProblemMissingCall("Missing") }) ||
		a.preview.errorBar.displayMessage != messages().ProjectPreviewExternalSection("scenes/final.ktr") {
		t.Fatalf("workspace validation did not distinguish the foreign destination from a missing one: %+v", a.problems.visible)
	}
	row := a.paper.byID[a.doc.Editor.SourceLineID(1)]
	if row == nil || len(row.transfer.fragments) == 0 {
		t.Fatal("foreign section did not produce a manuscript link")
	}
	hit := row.transfer.fragments[0].hit
	tt.ClickAt(a.projectSidebarWidth()+row.shiftX()+hit.X+hit.W/2,
		a.paper.viewportTop+row.y-a.paper.scrollY()+hit.Y+hit.H/2)
	if filepath.Base(a.doc.Path) != "final.ktr" || fileCursorLine(a.doc.Editor) != 2 {
		t.Fatalf("foreign link did not open its destination section: %q line %d", a.doc.Path, fileCursorLine(a.doc.Editor))
	}
	a.requestProjectFile(filepath.Join(a.project.workspace.Root(), "opening.ktr"))
	writeOverviewFile(t, folder, "scenes/other.ktr", "=== ENDING ===\n  : 另一处")
	a.refreshProjectFiles(true)
	tt.Frame()
	if !slices.ContainsFunc(a.problems.visible, func(p scriptProblem) bool { return p.reason == messages().ProjectAmbiguousSection("Ending") }) {
		t.Fatalf("duplicate external targets were not reported as ambiguous: %+v", a.problems.visible)
	}
}

func TestEmptyProjectSaveAndSaveAsOutside(t *testing.T) {
	a, tt := openTestLab(t, ": standalone", 900)
	folder := t.TempDir()
	a.requestFileDrop([]string{folder})
	tt.Frame()
	if a.project.workspace == nil || a.doc.Path != "" || !tt.HasText(messages().ProjectNoScripts()) {
		t.Fatal("an empty project should open with an untitled document")
	}
	root := a.project.workspace.Root()
	dialogs := &testFileDialogs{savePath: filepath.Join(root, "intro.ktr")}
	a.files.dialogs = dialogs
	a.saveFile()
	tt.Frame()
	if len(dialogs.saveCalls) != 1 || filepath.Dir(dialogs.saveCalls[0].DefaultPath) != root ||
		a.doc.Path != dialogs.savePath || len(a.project.scripts) != 1 || !tt.HasText("intro.ktr") {
		t.Fatalf("saving in the project did not update its sidebar: %+v, %+v", dialogs.saveCalls, a.project.scripts)
	}
	outside := filepath.Join(t.TempDir(), "copy.ktr")
	if !a.writeSaveAs(outside, nil) || a.project.workspace != nil || a.doc.Path != outside ||
		a.projectContext().root() != filepath.Dir(outside) {
		t.Fatal("Save As outside the project kept the old workspace resources")
	}
}
