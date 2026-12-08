package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/preview"
	"ktorium/internal/project"
	"ktorium/locales"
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
		!slices.ContainsFunc(a.problems.visible, func(p scriptProblem) bool { return p.reason == messages().ProblemMissingCall("Missing") }) ||
		!slices.ContainsFunc(a.problems.visible, func(p scriptProblem) bool {
			return p.reason == messages().ProjectPreviewExternalSection("scenes/final.ktr")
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
	if !slices.ContainsFunc(a.problems.visible, func(p scriptProblem) bool { return p.reason == messages().ProjectAmbiguousSection("Ending") }) {
		t.Fatalf("duplicate external targets were not reported as ambiguous: %+v", a.problems.visible)
	}
}

func TestProjectPreviewUsesTheExactEditorText(t *testing.T) {
	const source = "\ufeff@defaultLang: zh\r\nyue: 原文\r\n=> Ending"
	folder := t.TempDir()
	writeOverviewFile(t, folder, "opening.ktr", source)
	writeOverviewFile(t, folder, "scenes/final.ktr", "// here\r\n=== Ending ===\r\n  : 终")
	writeOverviewFile(t, folder, "scenes/cast.ktr", "@speaker yue: zh=月岛\r\n  .portrait(yue)")

	a, tt := openTestLab(t, "", 1200)
	client := newPreviewTestClient()
	a.previewSession = previewSession{started: true, client: client}
	t.Cleanup(a.closePreview)
	a.requestProjectPath(folder)
	tt.Frame()
	check := func(want string) {
		t.Helper()
		req := client.latest()
		if req == nil || !req.Project || req.Text != want || req.Text != a.doc.Editor.Text || req.TargetLine != 2 {
			t.Fatalf("preview did not preserve the exact buffer and source line: %+v", req)
		}
		if !slices.Equal(req.ExternalSections, []project.ExternalSection{{Name: "Ending", Path: "scenes/final.ktr", Line: 2}}) ||
			!slices.Equal(req.SharedSpeakers, []project.SharedSpeakerSource{{Source: "@speaker yue: zh=月岛\r\n  .portrait(yue)", Path: "scenes/cast.ktr", Line: 1}}) {
			t.Fatalf("project context was missing from the preview request: %+v", req)
		}
	}
	check(source)
	place(t, a, tt, 1, ktory.BodyField, -1)
	tt.Type("!")
	tt.Advance(previewEditDelay + time.Millisecond)
	check("\ufeff@defaultLang: zh\r\nyue: 原文!\r\n=> Ending")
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
	tt.Frame()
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
