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
	ktory "ktorium"
	"ktorium/internal/project"
	"ktorium/internal/recovery"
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

func TestFirstRunWizardWithoutSamplesDirectory(t *testing.T) {
	prevLang := locales.InterfaceChoice()
	t.Cleanup(func() { locales.SetInterfaceChoice(prevLang) })
	locales.SetInterfaceChoice("en")

	fresh := defaultFileState()
	// First launch with no saved history returns a clean untitled doc and no workspace.
	doc, workspace, err := startupWorkspace("", fresh)
	if err != nil {
		t.Fatalf("startupWorkspace failed: %v", err)
	}
	if doc == nil || doc.Path != "" || doc.Editor.SourceText() != "" || workspace.workspace != nil {
		t.Fatalf("unexpected first-launch workspace: path=%q text=%q workspace=%v", doc.Path, doc.Editor.SourceText(), workspace.workspace)
	}
	if !shouldOfferNewProjectOnStartup("", nil, fresh, false) {
		t.Fatal("first launch with empty history should offer first-run wizard")
	}

	sandboxDir := t.TempDir()
	a := newLab(doc)
	a.previewSession = previewSession{started: true}
	t.Cleanup(a.closePreview)
	stateFile := filepath.Join(sandboxDir, "state.json")
	a.files.location = stateFile

	tt := ui.NewTesterWith(a.view, 1120, 680, ui.TesterOptions{Now: time.Unix(1, 0)})
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})

	a.finishStartup(true)
	tt.Frame()

	// First-run wizard opens in start mode, NOT preselecting Visual Novel or requiring project details.
	if !a.files.newProject.open || a.files.newProject.mode != wizardModeStart {
		t.Fatalf("expected first-run wizard in start mode: open=%v mode=%v", a.files.newProject.open, a.files.newProject.mode)
	}
	if a.files.newProject.template == project.TemplateVisualNovel {
		t.Fatal("first-run wizard must not preselect Visual Novel template")
	}

	if os.Getenv("CAPTURE_NEW_PROJECT_SCREENSHOT") == "1" {
		if f, err := os.Create("/tmp/first-run-wizard.png"); err == nil {
			_ = png.Encode(f, tt.Image())
			_ = f.Close()
		}
	}

	// Dismissing via Escape closes the wizard without writing any files.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.files.newProject.open {
		t.Fatal("Escape did not dismiss first-run wizard")
	}
	if entries, _ := os.ReadDir(sandboxDir); len(entries) != 0 {
		t.Fatalf("dismissing first-run wizard wrote files: %+v", entries)
	}

	// Starting an untitled single script from the first-run wizard writes no files.
	a.openFirstRunWizard()
	tt.Frame()
	a.startUntitledScript()
	tt.Frame()
	if a.files.newProject.open || a.doc.Path != "" || a.project.workspace != nil {
		t.Fatalf("starting untitled script failed: open=%v path=%q workspace=%v", a.files.newProject.open, a.doc.Path, a.project.workspace)
	}
	if entries, _ := os.ReadDir(sandboxDir); len(entries) != 0 {
		t.Fatalf("starting untitled script wrote files: %+v", entries)
	}

	// Ctrl+N works even while the first-run wizard is open.
	a.openFirstRunWizard()
	tt.Frame()
	tt.Key(ui.Ctrl, ui.KeyN)
	tt.Frame()
	if a.files.newProject.open || a.doc.Path != "" || a.project.workspace != nil {
		t.Fatalf("Ctrl+N from first-run wizard failed: open=%v path=%q workspace=%v", a.files.newProject.open, a.doc.Path, a.project.workspace)
	}
}

func TestFirstRunWizardIgnoresSampleOnDisk(t *testing.T) {
	prevLang := locales.InterfaceChoice()
	t.Cleanup(func() { locales.SetInterfaceChoice(prevLang) })
	locales.SetInterfaceChoice("en")

	// Place samples/lab.ktr in the working directory to verify fresh launch never loads it implicitly.
	workDir := t.TempDir()
	sampleDir := filepath.Join(workDir, "samples")
	if err := os.MkdirAll(sampleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	samplePath := filepath.Join(sampleDir, "lab.ktr")
	const sampleContent = ": sample lighthouse script\n"
	if err := os.WriteFile(samplePath, []byte(sampleContent), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(workDir)

	fresh := defaultFileState()
	offerFirstRun := shouldOfferNewProjectOnStartup("", nil, fresh, false)
	if !offerFirstRun {
		t.Fatal("fresh launch with sample on disk should still offer first-run wizard")
	}
	doc, workspace, err := startupWorkspace("", fresh)
	if err != nil {
		t.Fatalf("startupWorkspace with sample on disk failed: %v", err)
	}
	if doc == nil || doc.Path != "" || doc.Editor.SourceText() != "" || workspace.workspace != nil {
		t.Fatalf("fresh launch loaded sample instead of clean untitled document: path=%q text=%q workspace=%v", doc.Path, doc.Editor.SourceText(), workspace.workspace)
	}

	sandboxDir := t.TempDir()
	a := newLab(doc)
	a.previewSession = previewSession{started: true}
	t.Cleanup(a.closePreview)
	a.files.location = filepath.Join(sandboxDir, "state.json")

	tt := ui.NewTesterWith(a.view, 1120, 680, ui.TesterOptions{Now: time.Unix(1, 0)})
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})

	a.finishStartup(offerFirstRun)
	tt.Frame()

	if !a.files.newProject.open || a.files.newProject.mode != wizardModeStart {
		t.Fatalf("expected first-run wizard in start mode: open=%v mode=%v", a.files.newProject.open, a.files.newProject.mode)
	}
	if a.doc.Path != "" || a.doc.Editor.SourceText() != "" {
		t.Fatalf("document behind wizard is not blank: path=%q text=%q", a.doc.Path, a.doc.Editor.SourceText())
	}

	// Dismissing the wizard leaves a blank untitled document and creates no files.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.files.newProject.open {
		t.Fatal("Escape did not dismiss first-run wizard")
	}
	if a.doc.Path != "" || a.doc.Editor.SourceText() != "" || a.doc.Dirty() || a.project.workspace != nil {
		t.Fatalf("dismissing wizard did not leave a clean blank document: path=%q text=%q dirty=%v workspace=%v",
			a.doc.Path, a.doc.Editor.SourceText(), a.doc.Dirty(), a.project.workspace)
	}
	if entries, err := os.ReadDir(sandboxDir); err != nil || len(entries) != 0 {
		t.Fatalf("dismissing wizard created files in state dir: %+v (err=%v)", entries, err)
	}
	if entries, err := os.ReadDir(workDir); err != nil || len(entries) != 1 || entries[0].Name() != "samples" {
		t.Fatalf("dismissing wizard created unexpected entries in work dir: %+v (err=%v)", entries, err)
	}
	if entries, err := os.ReadDir(sampleDir); err != nil || len(entries) != 1 || entries[0].Name() != "lab.ktr" {
		t.Fatalf("dismissing wizard modified samples dir: %+v (err=%v)", entries, err)
	}
	if got, err := os.ReadFile(samplePath); err != nil || string(got) != sampleContent {
		t.Fatalf("sample on disk was modified: %q (err=%v)", string(got), err)
	}
}

func TestFirstRunWizardOpenExistingScriptAndFolder(t *testing.T) {
	a, tt := openTestLab(t, "", 1120)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})

	// 1. Open existing script file from first-run wizard.
	scriptDir := t.TempDir()
	scriptPath := filepath.Join(scriptDir, "chapter1.ktr")
	if err := os.WriteFile(scriptPath, []byte(": existing script\n"), 0644); err != nil {
		t.Fatal(err)
	}
	a.files.dialogs = &testFileDialogs{openPath: scriptPath}
	a.openFirstRunWizard()
	tt.Frame()
	a.openScriptFromWizard()
	tt.Frame()
	if a.files.newProject.open {
		t.Fatal("wizard stayed open after choosing Open Script")
	}
	if !sameFilePath(a.doc.Path, scriptPath) || !strings.Contains(a.doc.Editor.SourceText(), "existing script") {
		t.Fatalf("Open Script did not load file: path=%q text=%q", a.doc.Path, a.doc.Editor.SourceText())
	}

	// 2. Open existing folder from first-run wizard.
	folderPath := filepath.Join(t.TempDir(), "existing-folder")
	if err := os.MkdirAll(folderPath, 0755); err != nil {
		t.Fatal(err)
	}
	folderScript := filepath.Join(folderPath, "main.ktr")
	if err := os.WriteFile(folderScript, []byte(": folder story\n"), 0644); err != nil {
		t.Fatal(err)
	}
	a.files.dialogs = &testFileDialogs{openPath: folderPath}
	a.openFirstRunWizard()
	tt.Frame()
	a.openFolderFromWizard()
	tt.Frame()
	if a.files.newProject.open {
		t.Fatal("wizard stayed open after choosing Open Folder")
	}
	if a.project.workspace == nil || !a.project.sidebar {
		t.Fatalf("Open Folder did not attach workspace: workspace=%v sidebar=%v", a.project.workspace, a.project.sidebar)
	}
	if !sameFilePath(a.doc.Path, folderScript) {
		t.Fatalf("Open Folder opened %q, want %q", a.doc.Path, folderScript)
	}
}

func TestFirstRunWizardSessionRecoveryAndExplicitStartupPaths(t *testing.T) {
	// 1. Session recovery takes precedence over first-run wizard.
	recDir := filepath.Join(t.TempDir(), "recovery")
	prevDoc := ktory.NewRecoveredDocument(": recovered line\n")
	prevRec := &draftRecovery{store: recovery.Store{Dir: recDir}}
	prevRec.watch(prevDoc)
	prevRec.capture(prevDoc)
	if err := prevRec.store.Checkpoint(); err != nil {
		t.Fatalf("checkpoint abandoned draft: %v", err)
	}
	prevRec.store.Finish(true)

	a, tt := openTestLab(t, "", 1120)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.recovery = &draftRecovery{store: recovery.Store{Dir: recDir}}
	a.finishStartup(true)
	tt.Frame()

	if a.files.confirm == nil || a.files.confirm.Primary != messages().RecoveryRestore() {
		t.Fatalf("expected recovery confirmation on startup, got %+v", a.files.confirm)
	}
	if a.files.newProject.open {
		t.Fatal("first-run wizard must not open while recovery confirmation is active")
	}
	// Accept recovery and verify draft is restored.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.files.confirm != nil || !strings.Contains(a.doc.Editor.SourceText(), "recovered line") {
		t.Fatalf("recovery restore failed: confirm=%v text=%q", a.files.confirm != nil, a.doc.Editor.SourceText())
	}
	a.finishRecovery(false)

	// 2. Explicit startup paths (script file and project folder) bypass first-run wizard.
	fresh := defaultFileState()
	explicitDir := t.TempDir()
	explicitFile := filepath.Join(explicitDir, "explicit.ktr")
	if err := os.WriteFile(explicitFile, []byte(": explicit file\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if shouldOfferNewProjectOnStartup(explicitFile, nil, fresh, false) {
		t.Fatal("explicit file path should not offer first-run wizard")
	}
	doc, ws, err := startupWorkspace(explicitFile, fresh)
	if err != nil || !sameFilePath(doc.Path, explicitFile) || ws.workspace != nil {
		t.Fatalf("explicit file startup failed: path=%q ws=%v err=%v", doc.Path, ws.workspace, err)
	}

	if shouldOfferNewProjectOnStartup(explicitDir, nil, fresh, false) {
		t.Fatal("explicit folder path should not offer first-run wizard")
	}
	doc2, ws2, err := startupWorkspace(explicitDir, fresh)
	if err != nil || ws2.workspace == nil || !sameFilePath(doc2.Path, explicitFile) {
		t.Fatalf("explicit folder startup failed: path=%q ws=%v err=%v", doc2.Path, ws2.workspace, err)
	}

	if shouldOfferNewProjectOnStartup("", []string{explicitFile}, fresh, false) {
		t.Fatal("pending open files should not offer first-run wizard")
	}
	if shouldOfferNewProjectOnStartup("", nil, fresh, true) {
		t.Fatal("snapshot mode should not offer first-run wizard")
	}

	withLastPath := fresh
	withLastPath.LastPath = explicitFile
	if shouldOfferNewProjectOnStartup("", nil, withLastPath, false) {
		t.Fatal("returning user with LastPath should not see first-run wizard")
	}

	withProjectRoot := fresh
	withProjectRoot.ProjectRoot = explicitDir
	if shouldOfferNewProjectOnStartup("", nil, withProjectRoot, false) {
		t.Fatal("returning user with ProjectRoot should not see first-run wizard")
	}

	blankPref := fresh
	blankPref.Settings.Startup = "blank"
	if shouldOfferNewProjectOnStartup("", nil, blankPref, false) {
		t.Fatal("user configured for blank startup should not see first-run wizard")
	}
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

	// Discard confirmation opens the project creation wizard directly.
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyN)
	a.answerFileConfirmation(fileDiscard)
	tt.Frame()
	if !a.files.newProject.open || a.files.newProject.mode != wizardModeProject {
		t.Fatalf("discarding changes did not open New Project wizard: open=%v mode=%v", a.files.newProject.open, a.files.newProject.mode)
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

func expandProjectOptions(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if _, ok := tt.AccessByRole(ui.RolePopUpButton, tr("newProjectSourceLangLabel")); !ok {
		if err := tt.Click(tr("newProjectAdvanced")); err != nil {
			t.Fatal(err, tt.Texts())
		}
	}
}

func openProjectLanguagePicker(t *testing.T, tt *ui.Tester) {
	t.Helper()
	expandProjectOptions(t, tt)
	button, ok := tt.AccessByRole(ui.RolePopUpButton, tr("newProjectSourceLangLabel"))
	if !ok {
		t.Fatal("missing project language dropdown", tt.Texts())
	}
	tt.ClickAt(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
}

func chooseProjectLanguage(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	openProjectLanguagePicker(t, tt)
	item, ok := tt.AccessByRole(ui.RoleMenuItemRadio, name)
	if !ok {
		t.Fatalf("missing language option %q: %v", name, tt.Texts())
	}
	tt.ClickAt(item.Bounds.X+item.Bounds.W/2, item.Bounds.Y+item.Bounds.H/2)
	button, ok := tt.AccessByRole(ui.RolePopUpButton, tr("newProjectSourceLangLabel"))
	if !ok || button.Expanded || button.Value != name {
		t.Fatalf("selecting %q left value %q, expanded=%t", name, button.Value, button.Expanded)
	}
}

func TestNewProjectLanguagePicker(t *testing.T) {
	prevLang := locales.InterfaceChoice()
	t.Cleanup(func() { locales.SetInterfaceChoice(prevLang) })
	locales.SetInterfaceChoice("zh-Hans")
	a, tt := openTestLab(t, "", 800)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openNewProjectWizard()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleRadio, "视觉小说"); !ok {
		t.Fatal("missing visual novel template", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RolePopUpButton, "剧本原语言"); ok {
		t.Fatal("source language should be hidden until advanced options expand")
	}
	expandProjectOptions(t, tt)
	if button, ok := tt.AccessByRole(ui.RolePopUpButton, "剧本原语言"); !ok || button.Value != "简体中文" {
		t.Fatalf("initial language = %q", button.Value)
	}
	if _, ok := tt.AccessByRole(ui.RoleComboBox, tr("newProjectSourceLangHint")); ok {
		t.Fatal("custom code field should be hidden")
	}
	openProjectLanguagePicker(t, tt)
	if _, ok := tt.AccessByRole(ui.RoleMenuItemRadio, tr("scriptLanguageChinese")); ok {
		t.Fatal("generic Chinese is not a new project option")
	}
	for _, code := range commonScriptLanguages {
		if _, ok := tt.AccessByRole(ui.RoleMenuItemRadio, scriptLanguageName(code)); !ok || slices.Contains(tt.Texts(), code) {
			t.Fatalf("expected a name instead of %q: %v", code, tt.Texts())
		}
	}
	tt.Key(0, ui.KeyEscape)
	if button, ok := tt.AccessByRole(ui.RolePopUpButton, "剧本原语言"); !ok || button.Expanded || !a.files.newProject.open {
		t.Fatal("Escape should close only the language menu")
	}
	chooseProjectLanguage(t, tt, "繁體中文")
	if a.files.newProject.sourceLang != "zh-Hant" || currentInterfaceLanguage() != "zh-Hans" {
		t.Fatal("source language and interface language should be independent")
	}

	openProjectLanguagePicker(t, tt)
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	if _, ok := tt.AccessByRole(ui.RoleComboBox, tr("newProjectSourceLangHint")); !ok {
		t.Fatal("missing custom code field", tt.Texts())
	}
	tt.Type("pt_br")
	a.files.location = filepath.Join(t.TempDir(), "state.json")
	a.files.newProject.parent = t.TempDir()
	a.files.newProject.projectName = "Custom"
	a.createNewProject()
	waitNewProject(t, a, tt)
	if a.files.newProject.open || a.doc.Editor.SourceText() != "@defaultLang: pt-BR\n\n" {
		t.Fatalf("custom source language: %q, problem %q", a.doc.Editor.SourceText(), a.files.newProject.problem)
	}
}

func TestNewProjectWizardValidationTemplatesAndSourceLanguage(t *testing.T) {
	prevLang := locales.InterfaceChoice()
	t.Cleanup(func() { locales.SetInterfaceChoice(prevLang) })
	locales.SetInterfaceChoice("en")

	a, tt := openTestLab(t, ": start", 1120)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	stateFile := filepath.Join(t.TempDir(), "state.json")
	a.files.location = stateFile

	parent := t.TempDir()
	a.files.dialogs = &testFileDialogs{openPath: parent}

	// Entering project creation from first-run wizard supports Back navigation.
	a.openFirstRunWizard()
	tt.Frame()
	a.enterNewProjectMode()
	tt.Frame()
	if a.files.newProject.mode != wizardModeProject || !a.files.newProject.fromStart {
		t.Fatal("enterNewProjectMode did not switch to project mode with fromStart")
	}
	a.returnToFirstRunWizard()
	tt.Frame()
	if a.files.newProject.mode != wizardModeStart {
		t.Fatal("returnToFirstRunWizard did not return to start mode")
	}
	a.enterNewProjectMode()
	tt.Frame()

	// Validation: invalid name writes no files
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

	// Validation: invalid source language writes no files
	a.files.newProject.projectName = "valid-story"
	a.files.newProject.sourceLang = "bad lang"
	a.createNewProject()
	tt.Frame()
	if a.files.newProject.problem != tr("newProjectInvalidSourceLang") {
		t.Fatalf("expected invalid source language error, got %q", a.files.newProject.problem)
	}

	// Validation: empty parent path writes no files
	a.files.newProject.sourceLang = "ja"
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
	sentinel := filepath.Join(existing, "keep.txt")
	if err := os.WriteFile(sentinel, []byte("keep"), 0644); err != nil {
		t.Fatal(err)
	}
	a.files.newProject.parent = parent
	a.files.newProject.projectName = "taken"
	a.createNewProject()
	tt.Frame()
	if !strings.Contains(a.files.newProject.problem, "taken") {
		t.Fatalf("expected conflict error mentioning taken, got %q", a.files.newProject.problem)
	}
	if data, err := os.ReadFile(sentinel); err != nil || string(data) != "keep" {
		t.Fatalf("existing folder was modified: %q, err=%v", string(data), err)
	}

	// Visual Novel with non-English source language ("ja") while UI locale is "en"
	a.selectNewProjectTemplate(project.TemplateVisualNovel)
	tt.Frame()
	chooseProjectLanguage(t, tt, "Japanese")
	a.files.newProject.projectName = "星明かり"
	a.files.newProject.clearProblem()
	tt.Frame()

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
	if filepath.Base(root) != "星明かり" || filepath.Base(a.doc.Path) != "星明かり.ktr" {
		t.Fatalf("unexpected project root %q or entry doc %q", root, a.doc.Path)
	}
	headerBytes, err := os.ReadFile(filepath.Join(root, "_project.ktr"))
	if err != nil {
		t.Fatalf("missing _project.ktr: %v", err)
	}
	wantHeader := "@entry: 星明かり.ktr\n@title: ja=\"星明かり\"\n@defaultLang: ja\n"
	if string(headerBytes) != wantHeader {
		t.Fatalf("_project.ktr = %q, want %q", string(headerBytes), wantHeader)
	}
	entryBytes, err := os.ReadFile(a.doc.Path)
	if err != nil || len(entryBytes) != 0 {
		t.Fatalf("expected empty starter prose, got %q (err=%v)", string(entryBytes), err)
	}
	for _, rel := range []string{"backgrounds", "portraits", "audio"} {
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			t.Fatalf("missing expected starter folder %q: %v", rel, err)
		}
	}
	menu := a.updateMacMenu()
	if !menu.ItemByID("file.exportZip").IsEnabled() || !menu.ItemByID("file.projectFiles").IsEnabled() {
		t.Fatal("project-only commands were not enabled after creating project")
	}
	savedState, err := loadFileState(stateFile)
	if err != nil || savedState.ProjectRoot != root || savedState.LastDirectory == "" {
		t.Fatalf("fileState did not persist ProjectRoot/LastDirectory: %+v, err=%v", savedState, err)
	}

	// Blank Project with non-English source language ("zh-Hans") while UI locale is "en"
	a.openNewProjectWizard()
	a.selectNewProjectTemplate(project.TemplateBlank)
	tt.Frame()
	chooseProjectLanguage(t, tt, "Simplified Chinese")
	a.files.newProject.parent = parent
	a.files.newProject.projectName = "BlankTale"
	tt.Frame()
	a.createNewProject()
	waitNewProject(t, a, tt)
	if a.project.workspace == nil || filepath.Base(a.doc.Path) != "BlankTale.ktr" {
		t.Fatalf("blank project failed to open: workspace=%v path=%q", a.project.workspace, a.doc.Path)
	}
	blankBytes, err := os.ReadFile(a.doc.Path)
	if err != nil || string(blankBytes) != "@defaultLang: zh-Hans\n\n" {
		t.Fatalf("unexpected blank project content: %q (err=%v)", string(blankBytes), err)
	}
	if _, err := os.Stat(filepath.Join(a.project.workspace.Root(), "_project.ktr")); !os.IsNotExist(err) {
		t.Fatalf("blank project should not create _project.ktr: %v", err)
	}
}

func TestNewProjectSearchLanguageByName(t *testing.T) {
	prev := locales.InterfaceChoice()
	t.Cleanup(func() { locales.SetInterfaceChoice(prev) })
	locales.SetInterfaceChoice("zh-Hans")
	a, tt := openTestLab(t, "", 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openNewProjectWizard()
	tt.Frame()
	chooseProjectLanguage(t, tt, tr("scriptLanguageOther"))
	tt.Type("巴西葡萄牙语")
	tt.Key(0, ui.KeyEnter)
	button, ok := tt.AccessByRole(ui.RolePopUpButton, tr("newProjectSourceLangLabel"))
	if !ok || button.Value != "巴西葡萄牙语" || a.files.newProject.sourceLang != "pt-BR" || !a.files.newProject.open {
		t.Fatalf("search did not select Brazilian Portuguese: %q %q %v", button.Value, a.files.newProject.sourceLang, tt.Texts())
	}
}

func TestNewProjectRejectsLegacyChinese(t *testing.T) {
	a, tt := openTestLab(t, "", 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openNewProjectWizard()
	d := &a.files.newProject
	d.parent, d.projectName = t.TempDir(), "Story"
	tt.Frame()
	chooseProjectLanguage(t, tt, tr("scriptLanguageOther"))
	tt.Type("ZH")
	tt.Key(0, ui.KeyEnter)
	if !d.open || d.pending != nil || d.sourceLang != "" || d.problem != tr("problemLegacyChinese") {
		t.Fatalf("legacy Chinese should prompt for a writing system, got %q, %q", d.sourceLang, d.problem)
	}
}

func TestNewProjectPathAndDisclosure(t *testing.T) {
	a, tt := openTestLab(t, "", 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	parent := t.TempDir()
	dialogs := &testFileDialogs{openPath: parent}
	a.files.dialogs = dialogs
	a.files.location = filepath.Join(t.TempDir(), "state.json")
	a.openNewProjectWizard()
	d := &a.files.newProject
	initial := d.parent
	tt.Frame()
	if !tt.Focused(tr("newProjectNameLabel")) || projectPathPrefix("/") != "/" {
		t.Fatal("the name field should be ready to type without editing the parent path")
	}
	tt.Type("Station")
	if err := tt.Click(tr("newProjectChangePath")); err != nil {
		t.Fatal(err)
	}
	if len(dialogs.openCalls) != 1 || dialogs.openCalls[0].DefaultPath != initial || d.projectName != "Station" || d.parent != parent {
		t.Fatal("changing the parent directory should keep the project name")
	}
	prefix := filepath.ToSlash(parent) + "/"
	if !tt.HasText(prefix) || projectPathPrefix(prefix) != prefix {
		t.Fatal("the read-only path should end in a single slash", tt.Texts())
	}
	field, ok := tt.AccessByRole(ui.RoleTextField, tr("newProjectNameLabel"))
	path, found := tt.Find(prefix)
	if !ok || !found || field.Bounds.W < 150 || path.X+path.W > field.Bounds.X ||
		path.Y+path.H < field.Bounds.Y || path.Y > field.Bounds.Y+field.Bounds.H {
		t.Fatalf("path and editable name must share one row: %+v, %+v", path, field.Bounds)
	}
	chooseProjectLanguage(t, tt, scriptLanguageName("ja"))
	if err := tt.Click(tr("newProjectAdvanced")); err != nil {
		t.Fatal(err)
	}
	if d.advanced || tt.HasText(tr("newProjectSourceLangLabel")) || d.sourceLang != "ja" {
		t.Fatal("collapsing advanced options should retain the selected language")
	}
	if err := tt.Click(tr("newProjectCreate")); err != nil {
		t.Fatal(err)
	}
	waitNewProject(t, a, tt)
	if readOverviewFile(t, filepath.Join(parent, "Station", "Station.ktr")) != "@defaultLang: ja\n\n" || a.doc.Editor.Script.Language != "ja" {
		t.Fatalf("unexpected project path or language: %q, %q", a.doc.Path, a.doc.Editor.Script.Language)
	}
}

func TestNewProjectLanguageMenuMotionAndDismissal(t *testing.T) {
	a, tt := openTestLab(t, "", 800)
	a.openNewProjectWizard()
	tt.Frame()
	tt.Advance(time.Second)
	expandProjectOptions(t, tt)
	tt.Advance(50 * time.Millisecond)
	if v := a.files.newProject.advancedMotion.Value; v <= 0 || v >= 1 {
		t.Fatalf("advanced options did not animate: %v", v)
	}
	tt.Advance(time.Second)
	openProjectLanguagePicker(t, tt)
	tt.Advance(30 * time.Millisecond)
	if !a.menu.open || a.menu.id != newProjectLanguageMenu || a.menu.fade.Value <= 0 || a.menu.fade.Value >= 1 {
		t.Fatalf("language menu did not fade in: %v", a.menu.fade.Value)
	}
	tt.Advance(time.Second)
	tt.ClickAt(12, 12)
	if a.menu.open || !a.files.newProject.open || a.menu.fade.Value == 0 {
		t.Fatal("an outside click should fade out just the menu")
	}
	tt.Advance(time.Second)
	if !tt.Focused(tr("newProjectSourceLangLabel")) {
		t.Fatal("the menu did not return focus to its trigger")
	}
	tt.Key(0, ui.KeyDown)
	if !a.menu.open || a.menu.selected < 0 || !a.menu.entries[a.menu.selected].checked {
		t.Fatal("keyboard navigation should start on the selected language")
	}
}
