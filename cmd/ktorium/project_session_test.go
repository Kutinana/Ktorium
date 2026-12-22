package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/preview"
	"ktorium/internal/project"
	"ktorium/locales"
	"ktorium/motion"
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
	clickOverview(t, tt, "scenes")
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
	tt.Frame()
	if a.doc.Path != second || a.project.workspace != nil || a.files.state.ProjectRoot != "" ||
		a.projectContext().root() != filepath.Dir(second) || a.projectSidebarWidth() != 0 || a.closingProjectSidebar != nil {
		t.Fatal("closing the project did not leave the active manuscript open as a standalone file")
	}
}

func TestProjectHeaderLanguageRefreshAndClose(t *testing.T) {
	root := t.TempDir()
	const cast = "@speaker guide: ja=案内人 | zh-Hant=嚮導 | en=Guide"
	header := writeOverviewFile(t, root, "_project.ktr", "@defaultLang: zh_tw\n@primaryLang: ja\n@secondaryLang: off\n"+cast)
	chapter := writeOverviewFile(t, root, "chapter.ktr", "guide: hello")
	override := writeOverviewFile(t, root, "override.ktr", "@defaultLang: en\nguide: hello")
	session, doc, err := loadProject(root, chapter)
	if err != nil {
		t.Fatal(err)
	}
	a := &lab{project: session, doc: doc}
	check := func(language, name string, explicit bool) {
		t.Helper()
		a.syncProjectSymbols()
		e := a.doc.Editor
		if e.Script.Language != language || e.Script.HasDefaultLanguage != explicit || e.SpeakerDisplayName("guide") != name ||
			a.doc.Dirty() || e.CanUndo() {
			t.Fatalf("%q: language %q, speaker %q, explicit %v, dirty %v", a.doc.Path, e.Script.Language, e.SpeakerDisplayName("guide"), e.Script.HasDefaultLanguage, a.doc.Dirty())
		}
	}
	check("zh-TW", "嚮導", false)
	if original, primary, secondary := a.project.headerLanguages(); original != "zh-TW" || primary != "ja" || secondary != "off" {
		t.Fatalf("wrong inherited header %q, %q, %q", original, primary, secondary)
	}
	switchTo := func(path string) {
		t.Helper()
		doc, err := ktory.OpenDocument(path)
		if err != nil {
			t.Fatal(err)
		}
		a.selectProjectDocument(doc)
		a.doc = doc
	}
	switchTo(override)
	check("en", "Guide", true)
	switchTo(header)
	check("zh-TW", "嚮導", true)
	if original, primary, secondary := a.project.headerLanguages(); original != "" || primary != "" || secondary != "" {
		t.Fatal("the project header inherited its own declarations")
	}
	switchTo(chapter)
	check("zh-TW", "嚮導", false)
	writeOverviewFile(t, root, "_project.ktr", cast)
	listing, err := a.project.workspace.Explore()
	if err != nil {
		t.Fatal(err)
	}
	a.applyProjectScan(listing, a.project.workspace.ReadFileSymbols(listing.Scripts))
	check("", "案内人", false)
	a.resetProject(a.doc.Editor)
	check("", "guide", false)
}

func TestProjectLanguageUpdatesAutomaticTranslationPreview(t *testing.T) {
	root := t.TempDir()
	writeOverviewFile(t, root, "_project.ktr", "@defaultLang: ja")
	chapter := writeOverviewFile(t, root, "chapter.ktr", ": hello\n  @ja: こんにちは\n  @en: Hello")
	session, doc, err := loadProject(root, chapter)
	if err != nil {
		t.Fatal(err)
	}
	a := &lab{project: session, doc: doc}
	doc.Editor.SetMode(ktory.TranslationMode)
	check := func(want string) {
		t.Helper()
		from, to := doc.Editor.TranslationLanguages()
		if from != "" || to != want || a.previewSession.locale != want || a.previewSession.secondaryLocale != "" {
			t.Fatalf("editor %q/%q, preview %q/%q, want original and %q", from, to, a.previewSession.locale, a.previewSession.secondaryLocale, want)
		}
	}
	a.syncProjectSymbols()
	check("en")
	a.resetProject(doc.Editor)
	check("ja")
}

func TestProjectExplorerTracksExternalChanges(t *testing.T) {
	root := t.TempDir()
	writeOverviewFile(t, root, "opening.ktr", "moon: Intro")
	writeOverviewFile(t, root, "assets/backgrounds/cliff.webp", "")
	alternate := writeOverviewFile(t, root, "assets/backgrounds/longer-name.png", "")
	writeOverviewFile(t, root, "assets/audio/theme.ogg", "")
	writeOverviewFile(t, root, "notes.txt", "")
	cast := writeOverviewFile(t, root, "_project.ktr", "@speaker moon: zh=初月")

	a, tt := openTestLab(t, "", 1120)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.requestProjectPath(root)
	a.requestProjectFile(filepath.Join(a.project.workspace.Root(), "opening.ktr"))
	tt.Frame()
	if !tt.HasText("opening.ktr") || tt.HasText("assets") || tt.HasText("notes.txt") {
		t.Fatal("only manuscripts and their parent folders should appear by default")
	}
	a.files.location = filepath.Join(t.TempDir(), "project-settings.json")
	toggleFiles := func() {
		t.Helper()
		a.openSettingsPage("appearance", "ShowAllProjectFiles")
		tt.Frame()
		control, ok := tt.AccessByRole(ui.RoleSwitch, messages().SettingsShowAllProjectFiles())
		if !ok {
			t.Fatal("show all project files switch is missing")
		}
		box := control.Bounds
		tt.ClickAt(box.X+box.W/2, box.Y+box.H/2)
		a.closeSettingsPage()
		tt.Frame()
	}
	toggleFiles()
	state, err := loadFileState(a.files.location)
	if err != nil || !state.Settings.ShowAllProjectFiles {
		t.Fatalf("show all files preference was not saved: %v", err)
	}
	if !tt.HasText("assets") || !tt.HasText("notes.txt") || tt.HasText("cliff.webp") {
		t.Fatal("the explorer did not show root files and collapsed directories")
	}
	refresh, ok := tt.Find(messages().ProjectRefresh())
	if !ok || refresh.W != 24 || refresh.H != 24 {
		t.Fatalf("refresh is not an icon-size button: %+v", refresh)
	}
	clickOverview(t, tt, "assets")
	clickOverview(t, tt, "assets/backgrounds")
	short, foundShort := tt.Find("cliff.webp")
	long, foundLong := tt.Find("longer-name.png")
	if !foundShort || !foundLong || short.X != long.X {
		t.Fatalf("asset names are not left aligned: %+v, %+v", short, long)
	}
	clickOverview(t, tt, "assets/backgrounds/cliff.webp")
	if a.project.selectedFile != "assets/backgrounds/cliff.webp" || filepath.Base(a.doc.Path) != "opening.ktr" {
		t.Fatal("selecting a resource should leave the active manuscript open")
	}

	writeOverviewFile(t, root, "assets/backgrounds/fresh.png", "")
	writeOverviewFile(t, root, "new.KTR", ": another script")
	writeOverviewFile(t, root, "_project.ktr", "@speaker moon: zh=满月改名")
	if err := os.Rename(alternate, filepath.Join(filepath.Dir(alternate), "renamed.png")); err != nil {
		t.Fatal(err)
	}
	tt.Advance(projectScanInterval + time.Millisecond)
	waitForProjectScan(t, tt, func() bool {
		return tt.HasText("fresh.png") && tt.HasText("renamed.png") && tt.HasText("new.KTR") &&
			!tt.HasText("longer-name.png") && a.doc.Editor.SpeakerDisplayName("moon") == "满月改名"
	})
	if err := os.Remove(cast); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "assets/backgrounds/fresh.png")); err != nil {
		t.Fatal(err)
	}
	tt.Advance(projectScanInterval + time.Millisecond)
	waitForProjectScan(t, tt, func() bool {
		return !tt.HasText("_project.ktr") && !tt.HasText("fresh.png") && len(a.doc.Editor.UndeclaredSpeakers()) == 1
	})
	toggleFiles()
	if !tt.HasText("new.KTR") || tt.HasText("assets") || tt.HasText("notes.txt") {
		t.Fatal("turning off the setting did not restore manuscript-only mode")
	}
}

func waitForProjectScan(t *testing.T, tt *ui.Tester, done func() bool) {
	t.Helper()
	until := time.Now().Add(2 * time.Second)
	for !done() {
		if time.Now().After(until) {
			t.Fatalf("project scan did not reflect external changes: %v", tt.Texts())
		}
		time.Sleep(time.Millisecond)
		tt.Frame()
	}
}

func TestProjectRefreshPressAndSpinTrackTheScan(t *testing.T) {
	a, tt := openTestLab(t, ": original", 1120)
	t.Cleanup(a.closePreview)
	root := filepath.Dir(a.doc.Path)
	a.requestProjectPath(root)
	tt.Frame()
	button, ok := tt.Find(messages().ProjectRefresh())
	if !ok {
		t.Fatal("refresh button not available")
	}
	x, y := button.X+button.W/2, button.Y+button.H/2
	writeOverviewFile(t, root, "added.ktr", ": new")
	tt.Press(x, y)
	tt.Advance(motion.Press / 2)
	if a.project.refreshPress.Value <= 0 {
		t.Fatal("the refresh button does not respond to pointer down")
	}
	tt.Release(x, y)
	waitForProjectScan(t, tt, func() bool { return tt.HasText("added.ktr") && !a.project.refreshing })
	tt.Advance(projectRefreshTurn / 2)
	if angle, turning := a.project.refreshAngle(tt.Now()); angle <= 0 || !turning {
		t.Fatal("a fast refresh skipped its first rotation")
	}
	tt.Advance(projectRefreshTurn)
	if angle, turning := a.project.refreshAngle(tt.Now()); angle != 0 || turning || a.project.refreshPress.Value != 0 {
		t.Fatal("refresh feedback did not settle once the scan finished")
	}
}

func TestProjectSharedSymbolsDiagnosticsAndNavigation(t *testing.T) {
	const source = "yue: 风来了\n-> scenes/final.ktr#Ending\n=> scenes/missing.ktr#Missing"
	folder := t.TempDir()
	writeOverviewFile(t, folder, "opening.ktr", source)
	writeOverviewFile(t, folder, "_project.ktr", "@speaker yue: zh=月岛")
	writeOverviewFile(t, folder, "scenes/final.ktr", "// here\n=== Ending ===\n  : 终")
	a, tt := openTestLab(t, ": standalone", 940)
	t.Cleanup(a.closePreview)
	a.previewSession = previewSession{started: true, client: newPreviewTestClient()}
	diagnostics := newPreviewTestClient()
	a.diagnostics.client = diagnostics
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.requestProjectPath(folder)
	a.requestProjectFile(filepath.Join(a.project.workspace.Root(), "opening.ktr"))
	tt.Frame()
	if a.doc.Editor.SpeakerDisplayName("yue") != "月岛" || len(a.doc.Editor.UndeclaredSpeakers()) != 0 || a.doc.Dirty() {
		t.Fatal("project speaker did not resolve without changing the active manuscript")
	}
	engine := realCoreClient(t)
	analyze := func() {
		t.Helper()
		tt.Advance(coreDiagnosticDelay + time.Millisecond)
		request := diagnostics.latest()
		if request == nil || request.Mode != preview.AnalyzeMode || !request.Project || request.Text != a.doc.Editor.Text || !engine.submit(*request) {
			t.Fatalf("project analysis did not send the current source and context: %+v", request)
		}
		deliverStage(t, tt, diagnostics, waitCoreReply(t, engine))
	}
	analyze()
	if errors, _, _ := a.problems.counts(); errors != 1 ||
		!slices.ContainsFunc(a.problems.visible, func(p scriptProblem) bool {
			return p.code == preview.MissingSection && p.line == 2 && strings.Contains(p.reason, "scenes/missing.ktr")
		}) {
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
	analyze()
	if errors, _, _ := a.problems.counts(); errors != 1 || a.diagnostics.projectLinks[1].Path != filepath.Join(a.project.workspace.Root(), "scenes/final.ktr") {
		t.Fatalf("a same-named section in another file changed an explicit reference: %+v", a.problems.visible)
	}
}

func TestProjectPreviewUsesTheExactEditorText(t *testing.T) {
	const source = "\ufeff@defaultLang: zh\r\nyue: 原文\r\n=> scenes/final.ktr#Ending"
	folder := t.TempDir()
	writeOverviewFile(t, folder, "opening.ktr", source)
	const chapter = "// here\r\n=== Ending ===\r\n  : 终"
	const header = "@speaker yue: zh=月岛\r\n  .portrait(yue)"
	writeOverviewFile(t, folder, "scenes/final.ktr", chapter)
	writeOverviewFile(t, folder, "_project.ktr", header)

	a, tt := openTestLab(t, "", 1200)
	client := newPreviewTestClient()
	a.previewSession = previewSession{started: true, client: client}
	t.Cleanup(a.closePreview)
	a.requestProjectPath(folder)
	a.requestProjectFile(filepath.Join(a.project.workspace.Root(), "opening.ktr"))
	tt.Frame()
	check := func(want string) {
		t.Helper()
		req := client.latest()
		if req == nil || !req.Project || req.Text != want || req.Text != a.doc.Editor.Text || req.TargetLine != 2 {
			t.Fatalf("preview did not preserve the exact buffer and source line: %+v", req)
		}
		if req.EntryPath != "opening.ktr" || req.ProjectFiles["opening.ktr"] != want ||
			req.ProjectFiles["scenes/final.ktr"] != chapter || req.ProjectFiles["_project.ktr"] != header ||
			len(req.ExternalSections) != 0 {
			t.Fatalf("project snapshot was missing from the preview request: %+v", req)
		}
	}
	check(source)
	place(t, a, tt, 1, ktory.BodyField, -1)
	tt.Type("!")
	tt.Advance(previewEditDelay + time.Millisecond)
	check("\ufeff@defaultLang: zh\r\nyue: 原文!\r\n=> scenes/final.ktr#Ending")
}

func TestProjectCoreDiagnosticsRenderInAllInterfaceLanguages(t *testing.T) {
	engine := realCoreClient(t)
	for _, test := range []struct {
		name    string
		request coreRequest
		code    preview.DiagnosticCode
		labels  [3]string
	}{
		{
			name: "external section",
			request: coreRequest{Text: "-> Ending\n: After", TargetLine: 2, Project: true,
				ExternalSections: []project.ExternalSection{{Name: "Ending", Path: "scenes/final.ktr", Line: 3}}},
			code: preview.ExternalSection,
			labels: [3]string{
				"目标节位于 scenes/final.ktr。可在项目中打开该剧本试读。",
				"The target section is in scenes/final.ktr. Open that script in the project to preview it.",
				"対象のセクションは scenes/final.ktr にあります。プロジェクトでその脚本を開くとプレビューできます。",
			},
		},
		{
			name: "ambiguous section",
			request: coreRequest{Text: "=> Ending\n: After", TargetLine: 2, Project: true,
				ExternalSections: []project.ExternalSection{{Name: "Ending", Path: "a.ktr", Line: 2}, {Name: "ENDING", Path: "b.ktr", Line: 3}}},
			code: preview.AmbiguousSection,
			labels: [3]string{
				"有多个名为“Ending”的目标节，请使用唯一的节名。",
				"More than one target section is named “Ending”. Use a unique section name.",
				"「Ending」という名前のセクションが複数あります。一意のセクション名を指定してください。",
			},
		},
		{
			name: "ambiguous speaker",
			request: coreRequest{Text: "Moon: Hello", TargetLine: 1, Project: true,
				SharedSpeakers: []project.SharedSpeakerSource{
					{Source: "@speaker a: en=Moon", Path: "a.ktr", Line: 1},
					{Source: "@speaker b: en=Moon", Path: "b.ktr", Line: 1},
				}},
			code: preview.AmbiguousSpeaker,
			labels: [3]string{
				"项目中有多个说话人声明与“Moon”冲突。",
				"Multiple speaker declarations in the project match “Moon”.",
				"プロジェクト内の複数の話者宣言が「Moon」に一致します。",
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			if !engine.submit(test.request) {
				t.Fatal("preview request did not start")
			}
			stage := waitCoreReply(t, engine)
			if stage.Error == nil || stage.Error.Code != test.code {
				t.Fatalf("wrong preview project diagnostic: %+v", stage)
			}
			request := test.request
			request.Mode = preview.AnalyzeMode
			if !engine.submit(request) {
				t.Fatal("analysis request did not start")
			}
			analysis := waitCoreReply(t, engine)
			if !analysis.OK || analysis.Complete == nil || !*analysis.Complete {
				t.Fatalf("incomplete project analysis: %+v", analysis)
			}
			a, tt := openTestLab(t, request.Text, 940)
			a.preview.request = test.request
			a.preview.apply(stage)
			showTestAnalysis(t, a, tt, *analysis.Complete, analysis.Diagnostics)
			a.openProblems()
			before := locales.InterfaceChoice()
			t.Cleanup(func() { locales.SetInterfaceChoice(before) })
			for i, language := range []string{"zh-Hans", "en", "ja"} {
				a.files.state.Settings.Language = language
				a.refreshLanguage()
				tt.Frame()
				label := test.labels[i]
				if !tt.HasText(label) || a.preview.errorBar.message() != label {
					t.Fatalf("%s: project diagnostic not localized in Problems and stage: %+v", language, a.problems.visible)
				}
			}
		})
	}
}

func TestEmptyProjectSaveAndSaveAsOutside(t *testing.T) {
	a, tt := openTestLab(t, ": standalone", 900)
	folder := t.TempDir()
	a.requestFileDrop([]string{folder})
	waitTransfer(t, a, tt)
	if a.project.workspace == nil || a.doc.Path != "" || !tt.HasText(messages().ProjectNoScripts()) {
		t.Fatal("an empty project should open with an untitled document")
	}
	root := a.project.workspace.Root()
	dialogs := &testFileDialogs{savePath: filepath.Join(root, "intro.ktr")}
	a.files.dialogs = dialogs
	if err := tt.Click(messages().ProjectSaveFirstScript()); err != nil {
		t.Fatal(err)
	}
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
