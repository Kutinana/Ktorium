package main

import (
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"ktorium/internal/project"
	"ktorium/locales"
)

func waitNewProject(t *testing.T, a *lab, tt *ui.Tester) {
	t.Helper()
	tt.Frame()
	for deadline := time.Now().Add(5 * time.Second); a.files.newProject.pending != nil; tt.Frame() {
		if time.Now().After(deadline) {
			t.Fatal("new project scaffold timed out", tt.Texts())
		}
		time.Sleep(time.Millisecond)
	}
	tt.Frame()
}

func TestNewProjectMenuShortcutAndGuards(t *testing.T) {
	a, tt := openTestLab(t, ": hello", 1120)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})

	// 1. Registered in File menu, Command Palette, Shortcut Catalog, and macOS native menu.
	menu := a.updateMacMenu()
	native := menu.ItemByID("file.newProject")
	if native == nil || native.Click == nil || !native.IsEnabled() {
		t.Fatalf("missing or disabled macOS menu item for file.newProject: %+v", native)
	}
	if !slices.ContainsFunc(a.paletteCommands(), func(p paletteCommand) bool { return p.id == "file.newProject" }) {
		t.Fatal("file.newProject missing from command palette")
	}
	cmd, ok := shortcutByID("file.newProject")
	if !ok || len(cmd.Defaults) != 1 || cmd.Defaults[0] != (shortcutChord{ui.Ctrl | ui.Shift, ui.KeyN}) {
		t.Fatalf("unexpected shortcut registration: %+v, ok=%v", cmd, ok)
	}

	// 2. Ctrl+N still creates a quick untitled single script without opening the wizard.
	tt.Key(ui.Ctrl, ui.KeyN)
	if a.files.newProject.open || a.doc.Path != "" || a.project.workspace != nil {
		t.Fatalf("Ctrl+N regressed: open=%v path=%q workspace=%v", a.files.newProject.open, a.doc.Path, a.project.workspace)
	}

	// 3. Dirty document triggers confirmFileChange before opening the wizard.
	tt.Type("draft")
	if !a.doc.Dirty() {
		t.Fatal("expected dirty document")
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyN)
	if a.files.confirm == nil || a.files.newProject.open {
		t.Fatalf("expected save confirmation before opening wizard: confirm=%v open=%v", a.files.confirm != nil, a.files.newProject.open)
	}
	// Cancel confirmation keeps current document intact.
	tt.Key(0, ui.KeyEscape)
	if a.files.confirm != nil || a.files.newProject.open || !a.doc.Dirty() {
		t.Fatal("canceling confirmation did not preserve dirty draft")
	}

	// Discard confirmation opens the wizard.
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyN)
	a.answerFileConfirmation(fileDiscard)
	tt.Frame()
	if !a.files.newProject.open {
		t.Fatal("discarding changes did not open New Project wizard")
	}

	// 4. While wizard is open, macOS menu and auto-save are blocked.
	a.doc.Path = filepath.Join(t.TempDir(), "existing.ktr")
	if !a.macMenuBlocked() {
		t.Fatal("macMenuBlocked must be true while New Project wizard is open")
	}
	if a.canAutoSave() {
		t.Fatal("canAutoSave must be false while New Project wizard is open")
	}
	a.updateMacMenu()
	if menu.ItemByID("file.save").IsEnabled() {
		t.Fatal("macOS menu items must be disabled while New Project wizard is open")
	}

	// 5. Escape dismisses the wizard.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.files.newProject.open {
		t.Fatal("Escape did not dismiss New Project wizard")
	}
}

func TestNewProjectWizardValidationAndTemplates(t *testing.T) {
	prevLang := locales.InterfaceChoice()
	t.Cleanup(func() { locales.SetInterfaceChoice(prevLang) })
	locales.SetInterfaceChoice("en")

	a, tt := openTestLab(t, ": start", 1120)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	stateFile := filepath.Join(t.TempDir(), "state.json")
	a.files.location = stateFile

	parent := t.TempDir()
	dialogs := &testFileDialogs{openPath: parent}
	a.files.dialogs = dialogs

	// Open wizard via Ctrl+Shift+N
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyN)
	tt.Frame()
	if !a.files.newProject.open {
		t.Fatal("Ctrl+Shift+N did not open New Project wizard")
	}

	// Validation: invalid / empty name writes no files
	a.files.newProject.parent = parent
	a.files.newProject.projectName = "CON"
	a.createNewProject()
	tt.Frame()
	if a.files.newProject.problem != tr("newProjectInvalidName") {
		t.Fatalf("expected invalid name error, got %q", a.files.newProject.problem)
	}
	if entries, _ := os.ReadDir(parent); len(entries) != 0 {
		t.Fatalf("invalid name wrote files: %+v", entries)
	}

	// Validation: empty parent path writes no files
	a.files.newProject.projectName = "valid-story"
	a.files.newProject.parent = ""
	a.createNewProject()
	tt.Frame()
	if a.files.newProject.problem != tr("newProjectParentMissing") {
		t.Fatalf("expected missing parent error, got %q", a.files.newProject.problem)
	}

	// Validation: existing target directory shows conflict and does not overwrite
	existing := filepath.Join(parent, "taken")
	if err := os.Mkdir(existing, 0755); err != nil {
		t.Fatal(err)
	}
	a.files.newProject.parent = parent
	a.files.newProject.projectName = "taken"
	a.createNewProject()
	tt.Frame()
	if !strings.Contains(a.files.newProject.problem, "taken") {
		t.Fatalf("expected conflict error mentioning taken, got %q", a.files.newProject.problem)
	}

	// Visual Novel Starter template creation
	a.files.newProject.projectName = "Starlight"
	a.files.newProject.clearProblem()
	tt.Frame()

	// Capture screenshot of the Visual Novel Starter wizard state if requested
	if os.Getenv("CAPTURE_NEW_PROJECT_SCREENSHOT") == "1" {
		if f, err := os.Create("/tmp/new-project-wizard-vn.png"); err == nil {
			_ = png.Encode(f, tt.Image())
			_ = f.Close()
		}
	}

	a.createNewProject()
	waitNewProject(t, a, tt)

	if a.files.newProject.open {
		t.Fatalf("wizard stayed open after creation: problem=%q", a.files.newProject.problem)
	}
	if a.project.workspace == nil || !a.project.sidebar {
		t.Fatalf("workspace not attached or sidebar hidden: workspace=%v sidebar=%v", a.project.workspace, a.project.sidebar)
	}
	root := a.project.workspace.Root()
	if filepath.Base(root) != "Starlight" || filepath.Base(a.doc.Path) != "Starlight.ktr" {
		t.Fatalf("unexpected project root %q or entry doc %q", root, a.doc.Path)
	}
	for _, rel := range []string{"_project.ktr", "Starlight.ktr", "backgrounds", "portraits", "audio"} {
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			t.Fatalf("missing expected starter path %q: %v", rel, err)
		}
	}
	// Project-only commands (Export ZIP, Project Files) are now enabled.
	menu := a.updateMacMenu()
	if !menu.ItemByID("file.exportZip").IsEnabled() || !menu.ItemByID("file.projectFiles").IsEnabled() {
		t.Fatal("project-only commands were not enabled after creating project")
	}
	// ProjectRoot and LastDirectory persisted in fileState.
	savedState, err := loadFileState(stateFile)
	if err != nil || savedState.ProjectRoot != root || savedState.LastDirectory == "" {
		t.Fatalf("fileState did not persist ProjectRoot/LastDirectory: %+v, err=%v", savedState, err)
	}

	// Blank Project template creation
	a.openNewProjectWizard()
	a.selectNewProjectTemplate(project.TemplateBlank)
	a.files.newProject.parent = parent
	a.files.newProject.projectName = "BlankTale"
	tt.Frame()
	a.createNewProject()
	waitNewProject(t, a, tt)
	if a.project.workspace == nil || filepath.Base(a.doc.Path) != "BlankTale.ktr" {
		t.Fatalf("blank project failed to open: workspace=%v path=%q", a.project.workspace, a.doc.Path)
	}
	if _, err := os.Stat(filepath.Join(a.project.workspace.Root(), "_project.ktr")); !os.IsNotExist(err) {
		t.Fatalf("blank project should not create _project.ktr: %v", err)
	}

	// Copy Bundled Sample (phosphorescence)
	a.openNewProjectWizard()
	a.selectNewProjectTemplate(project.TemplateSample)
	a.files.newProject.parent = parent
	tt.Frame()
	if len(a.files.newProject.samples) == 0 {
		t.Fatal("expected bundled samples to be discovered")
	}
	if os.Getenv("CAPTURE_NEW_PROJECT_SCREENSHOT") == "1" {
		if f, err := os.Create("/tmp/new-project-wizard-sample.png"); err == nil {
			_ = png.Encode(f, tt.Image())
			_ = f.Close()
		}
	}
	a.files.newProject.projectName = "PhosCopy"
	a.createNewProject()
	waitNewProject(t, a, tt)
	if a.project.workspace == nil || filepath.Base(a.project.workspace.Root()) != "PhosCopy" {
		t.Fatalf("sample copy project did not open: workspace=%v problem=%q", a.project.workspace, a.files.newProject.problem)
	}
	if filepath.Base(a.doc.Path) != "phosphorescence.ktr" {
		t.Fatalf("expected phosphorescence.ktr entry, got %q", a.doc.Path)
	}
}

func TestFirstRunNewProjectTriggerConditions(t *testing.T) {
	fresh := defaultFileState()
	if !shouldOfferNewProjectOnStartup("", nil, fresh, false) {
		t.Fatal("first launch with empty history should offer New Project wizard")
	}
	if shouldOfferNewProjectOnStartup("story.ktr", nil, fresh, false) {
		t.Fatal("CLI path invocation should not offer New Project wizard")
	}
	if shouldOfferNewProjectOnStartup("", []string{"bg.png"}, fresh, false) {
		t.Fatal("pending open files should not offer New Project wizard")
	}
	if shouldOfferNewProjectOnStartup("", nil, fresh, true) {
		t.Fatal("snapshot mode should not offer New Project wizard")
	}

	withLastPath := fresh
	withLastPath.LastPath = "/tmp/story.ktr"
	if shouldOfferNewProjectOnStartup("", nil, withLastPath, false) {
		t.Fatal("returning user with LastPath should not see New Project wizard")
	}

	withProjectRoot := fresh
	withProjectRoot.ProjectRoot = "/tmp/my-project"
	if shouldOfferNewProjectOnStartup("", nil, withProjectRoot, false) {
		t.Fatal("returning user with ProjectRoot should not see New Project wizard")
	}

	blankPref := fresh
	blankPref.Settings.Startup = "blank"
	if shouldOfferNewProjectOnStartup("", nil, blankPref, false) {
		t.Fatal("user configured for blank startup should not see New Project wizard")
	}
}
