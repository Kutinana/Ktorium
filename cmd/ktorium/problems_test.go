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
	"ktorium/locales"
)

func TestProblemSourcesCountsAndFilters(t *testing.T) {
	const source = "=== Here ===\n  -> gone // comment\n  => missing\n  #.bg(sea, slow)\n  #.bg(sea)\n  shop: Hello\n  shop: Again\n  : ok"
	a, tt := openTestLab(t, source, 1200)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.doc.Path = filepath.Join(t.TempDir(), "script.ktr")
	a.setStageMode(true)
	a.preview.errorSource = source
	a.preview.errorBar.set(coreError{Line: 8, Code: preview.RuntimeError, Message: "Runtime problem"})
	showTestAnalysis(t, a, tt, true, []coreError{
		{Line: 2, Code: preview.MissingSection, Params: preview.ErrorParams{Target: "gone", Action: "jump"}},
		{Line: 3, Code: preview.MissingSection, Params: preview.ErrorParams{Target: "missing", Action: "call"}},
		{Line: 6, Code: preview.UndeclaredSpeaker, Severity: preview.SeverityHint, Params: preview.ErrorParams{Target: "shop", Count: 2}},
	}, preview.AnalysisSection{Name: "Here", StartLine: 1, EndLine: 8})
	waitAssetScan(t, a, tt)
	errors, warnings, hints := a.problems.counts()
	if errors != 4 || warnings != 1 || hints != 1 {
		t.Fatalf("errors=%d warnings=%d hints=%d, issues=%+v", errors, warnings, hints, a.problems.visible)
	}
	want := []string{
		messages().ProblemMissingJump("gone"),
		messages().ProblemMissingCall("missing"),
		messages().ProblemTag("bg", messages().StageArgumentNumber("seconds")),
		"Runtime problem",
		messages().ProblemOccurrences(messages().ProblemMissingBackground("sea"), 2),
		messages().ProblemSpeaker("shop", 2),
	}
	for i, p := range a.problems.visible {
		if p.reason != want[i] {
			t.Fatalf("problem %d: %+v instead of %q", i, p, want[i])
		}
	}
	if got := a.preview.stage.summary; !strings.Contains(got, messages().StageMissingAssets(1)) || !strings.Contains(got, messages().StageInvalidTags(1)) {
		t.Fatal(got)
	}
	if a.settingsCategorySummary("problems") != "5 个" {
		t.Fatal("setting summary counted hints")
	}
	if err := tt.Click("5 个问题"); err != nil {
		t.Fatal(err)
	}
	if a.settingsPage.category != "problems" || a.settingsPage.width.Value != 520 ||
		!tt.Focused(want[0]) || !tt.HasText("全部 6") || !tt.HasText(messages().ProblemLine("8")+" · Here") {
		t.Fatalf("problem page opened with wrong focus or totals: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyTab)
	if !tt.Focused("全部 6") {
		t.Fatal("Tab did not focus the filters")
	}
	tt.Key(0, ui.KeyRight)
	if a.problems.filter != errorProblems || len(a.problems.filtered()) != 4 {
		t.Fatal("error filter did not take effect")
	}
	if err := tt.Click("提醒 2"); err != nil {
		t.Fatal(err)
	}
	if len(a.problems.filtered()) != 2 || !tt.HasText(want[5]) {
		t.Fatal("reminder filter lost warnings or hints")
	}
}

func TestProblemDebounceAndLeavingTheEditedLine(t *testing.T) {
	a, tt := openTestLab(t, ": text", 900)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	set := func(source string, line int) {
		e := a.doc.Editor
		e.SetMode(ktory.Performance)
		e.SetCursor(ktory.Position{Block: e.SourceLineID(0), Field: ktory.BodyField}, false)
		e.SelectAll()
		e.Paste(source)
		e.FinishWritingInput()
		a.goToSourceLine(line)
		tt.Frame()
	}
	set("#.flash(slow)\n#.flash(slower)\n: Text", 0)
	tt.Advance(problemEditDelay - time.Millisecond)
	if len(a.problems.visible) != 0 {
		t.Fatal("scan ran before the debounce")
	}
	tt.Advance(2 * time.Millisecond)
	if e, w, h := a.problems.counts(); e != 1 || w != 0 || h != 0 || a.problems.visible[0].line != 1 {
		t.Fatalf("the edited line was not delayed: %+v", a.problems.visible)
	}
	a.goToSourceLine(1)
	tt.Frame()
	if e, _, _ := a.problems.counts(); e != 2 {
		t.Fatalf("leaving the edited line did not show its error: %+v", a.problems.visible)
	}
	set("#.flash(slower)\n#.flash(slow)", 1)
	tt.Advance(problemLineDelay - time.Millisecond)
	if e, _, _ := a.problems.counts(); e != 1 {
		t.Fatalf("current-line error reported before 1.5 s: %+v", a.problems.visible)
	}
	tt.Advance(2 * time.Millisecond)
	if e, _, _ := a.problems.counts(); e != 2 {
		t.Fatalf("current-line error never appeared: %+v", a.problems.visible)
	}
}

func TestProblemJumpCycleAndDeclareReturn(t *testing.T) {
	const source = ": Hello\n  .flash(slow)\nshop: Hi\nshop: Again"
	a, tt := openTestLab(t, source, 940)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	showTestAnalysis(t, a, tt, true, []coreError{
		{Line: 3, Code: preview.UndeclaredSpeaker, Severity: preview.SeverityHint, Params: preview.ErrorParams{Target: "shop", Count: 2}},
	})
	a.openProblems()
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	if a.settingsPage.open || a.doc.Editor.Mode != ktory.Performance || a.doc.Editor.Cursor.Block != a.doc.Editor.SourceLineID(1) ||
		a.paper.problemLine != a.doc.Editor.SourceLineID(1) || a.paper.problemAlpha.Value != 1 ||
		!strings.Contains(a.files.toast.Text, messages().ProblemSwitched(messages().ViewPerformance())) || !strings.Contains(a.files.toast.Text, "问题 1 / 2") {
		t.Fatalf("invalid jump result: %+v, %+v", a.doc.Editor.Cursor, a.files.toast)
	}
	if err := tt.Click(messages().ProblemSwitchBack(messages().ViewWriting())); err != nil {
		t.Fatal(err)
	}
	if a.doc.Editor.Mode != ktory.Writing {
		t.Fatal("switch-back action did not restore writing")
	}
	if err := tt.Click("下一个"); err != nil {
		t.Fatal(err)
	}
	if a.doc.Editor.Mode != ktory.Writing || a.doc.Editor.Cursor.Block != a.doc.Editor.SourceLineID(2) ||
		a.files.toast.Text != "问题 2 / 2" {
		t.Fatalf("next issue did not jump to the first occurrence of the speaker: %+v", a.doc.Editor.Cursor)
	}
	a.cycleProblem(1)
	if a.doc.Editor.Cursor.Block != a.doc.Editor.SourceLineID(1) {
		t.Fatal("next did not wrap")
	}
	a.cycleProblem(-1)
	if a.doc.Editor.Cursor.Block != a.doc.Editor.SourceLineID(2) {
		t.Fatal("previous did not wrap")
	}
	a.openProblems()
	tt.Frame()
	if err := tt.Click("前往声明"); err != nil {
		t.Fatal(err)
	}
	if a.settingsPage.category != "speakers" || a.settingsPage.highlighted != speakerUseKey("shop") {
		t.Fatalf("speaker page did not reveal the undeclared name: %+v", a.settingsPage)
	}
	tt.Key(ui.Alt, ui.KeyLeft)
	if a.settingsPage.category != "problems" || a.settingsPage.width.Value != 520 {
		t.Fatal("Back did not return to Problems")
	}
}

func TestProblemManifestAndUnsavedScript(t *testing.T) {
	path := filepath.Join(t.TempDir(), "script.ktr")
	manifest := `{"tags":{"custom":{"params":[{"name":"seconds","type":"number","required":true,"positional":true}]}}}`
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "ktory.tags.json"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	const source = "#.custom(\"1\")\n#.custom()\n#.custom(1, 2)\n#.bg(sea)"
	cfg := defaultStageConfig()
	hits := scanScriptProblems(ktory.NewEditor(source), path, cfg)
	if len(hits) != 4 || hits[0].reason != messages().ProblemTag("custom", messages().StageArgumentNumber("seconds")) || hits[1].reason != messages().ProblemTag("custom", messages().StageMissingArgument("seconds")) ||
		hits[2].reason != messages().ProblemTag("custom", messages().StageExtraArguments()) || hits[3].level != problemWarning {
		t.Fatalf("unexpected manifest diagnostics: %+v", hits)
	}
	hits = scanScriptProblems(ktory.NewEditor("@tagCheck: off\n"+source), path, cfg)
	if len(hits) != 1 || hits[0].level != problemWarning {
		t.Fatalf("tag checks were not disabled: %+v", hits)
	}
	if hits = scanScriptProblems(ktory.NewEditor(source), "", cfg); len(hits) != 0 {
		t.Fatalf("unsaved script checked nearby files: %+v", hits)
	}
}

func TestProblemHintsAloneDoNotCountAndEmptyNotes(t *testing.T) {
	a, tt := openTestLab(t, "-> Missing\nshop: Hello", 940)
	a.doc.Path = ""
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if tt.HasText("1 个问题") || a.settingsCategorySummary("problems") != "无问题" {
		t.Fatal("a speaker hint appeared in the status or card summary")
	}
	a.openProblems()
	tt.Frame()
	for _, label := range []string{"全部 0", "提醒 0", messages().ProblemCoreOffline(), messages().ProblemSaveFirst()} {
		if !tt.HasText(label) {
			t.Errorf("missing %q", label)
		}
	}
	if err := tt.Click("错误 0"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText(messages().ProblemNoneOffline()) {
		t.Fatal("offline empty state was not shown")
	}
	showTestAnalysis(t, a, tt, true, []coreError{
		{Line: 2, Code: preview.UndeclaredSpeaker, Severity: preview.SeverityHint, Params: preview.ErrorParams{Target: "shop", Count: 1}},
	})
	if tt.HasText(messages().ProblemCoreOffline()) || !tt.HasText("全部 1") || !tt.HasText("提醒 1") ||
		a.settingsCategorySummary("problems") != messages().ProblemNone() {
		t.Fatalf("Core hint changed the count or offline state: %v", tt.Texts())
	}
}

func TestCoreDiagnosticDedupContract(t *testing.T) {
	client := realCoreClient(t)
	for _, test := range []struct {
		name, source string
		code         preview.DiagnosticCode
		params       preview.ErrorParams
		column       int
		localized    [3]string
		structure    bool
	}{
		{
			name:      "missing jump",
			source:    "-> missing\n=> There\n=== There === // valid section\n  : Hello",
			code:      preview.MissingSection,
			params:    preview.ErrorParams{Target: "missing", Action: "jump", Line: 1},
			column:    1,
			localized: [3]string{"未找到目标跳转节“missing”", "Jump target “missing” not found", "ジャンプ先のセクション「missing」が見つかりません"},
		},
		{
			name:      "missing call",
			source:    ": Opening\n=> missing",
			code:      preview.MissingSection,
			params:    preview.ErrorParams{Target: "missing", Action: "call", Line: 2},
			column:    1,
			localized: [3]string{"未找到目标调用节“missing”", "Called section “missing” not found", "呼び出し先のセクション「missing」が見つかりません"},
		},
		{
			name:      "duplicate section",
			source:    "=== Repeat ===\n  : First\n=== repeat ===\n  : Second",
			code:      preview.DuplicateSection,
			params:    preview.ErrorParams{Target: "repeat", Line: 3, RelatedLine: 1},
			column:    1,
			structure: true,
			localized: [3]string{"存在重名节“repeat”", "Duplicate section name “repeat”", "「repeat」というセクション名が重複しています"},
		},
		{
			name:      "invalid section name",
			source:    "=== Bad name ===\n  : First",
			code:      preview.InvalidSectionName,
			params:    preview.ErrorParams{Target: "Bad name", Line: 1},
			column:    1,
			localized: [3]string{"节名“Bad name”无效：只能包含文字、数字、_ 和 -", "Invalid section name “Bad name”. Use letters, numbers, underscores, or hyphens.", "「Bad name」は無効なセクション名です。文字、数字、_、- のみ使用できます"},
		},
		{
			name:      "syntax error",
			source:    misplacedParagraphLanguage,
			code:      preview.SyntaxError,
			params:    preview.ErrorParams{Line: 4},
			column:    3,
			localized: [3]string{"剧本语法错误", "Script syntax error", "脚本の構文エラー"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := coreRequest{Text: test.source, TargetLine: test.params.Line}
			client.submit(request)
			reply := waitCoreReply(t, client)
			if reply.OK || reply.Error == nil || reply.Error.Code != test.code || reply.Error.Params != test.params ||
				reply.Error.Line != test.params.Line || reply.Error.Column != test.column || reply.Error.Message == "" {
				t.Fatalf("Core diagnostic contract changed: got %+v, want %q, %+v, column %d", reply.Error, test.code, test.params, test.column)
			}
			analysis := analyzeTestSource(t, client, test.source)
			index := slices.IndexFunc(analysis.Diagnostics, func(issue coreError) bool {
				return issue.Code == test.code && issue.Params == test.params && issue.Line == test.params.Line && issue.Column == test.column
			})
			if index < 0 {
				t.Fatalf("analysis lost the structured diagnostic: %+v", analysis.Diagnostics)
			}

			a, tt := openTestLab(t, test.source, 940)
			a.preview.request = request
			reply.Error.Message = "Unrelated fallback text"
			a.preview.apply(reply)
			tt.Frame()
			if errors, _, _ := a.problems.counts(); errors != 0 {
				t.Fatalf("stage parsing inserted a semantic problem into the list: %+v", a.problems.visible)
			}
			analysis.Diagnostics[index].Message = "Unrelated fallback text"
			showTestAnalysis(t, a, tt, *analysis.Complete, analysis.Diagnostics)
			a.openProblems()
			previous := locales.InterfaceChoice()
			t.Cleanup(func() { locales.SetInterfaceChoice(previous) })
			for i, language := range []string{"zh-Hans", "en", "ja"} {
				a.files.state.Settings.Language = language
				a.refreshLanguage()
				tt.Frame()
				errors, _, _ := a.problems.counts()
				if errors != 1 {
					t.Fatalf("%s: expected one error, got %+v", language, a.problems.visible)
				}
				problem := a.problems.visible[0]
				if problem.line != test.params.Line-1 || problem.reason != test.localized[i] || !problem.core || problem.structure != test.structure ||
					!tt.HasText(test.localized[i]) || a.preview.errorBar.message() != test.localized[i] {
					t.Fatalf("%s: unexpected localized problem: %+v", language, problem)
				}
			}
		})
	}
}

func TestSectionNameProblems(t *testing.T) {
	const source = "=== 第一章 ===\n=== ストーリー ===\n=== 프롤로그 ===\n=== Café ===\n=== Cafe\u0301_Ⅳ-２ ===\n" +
		"=== 第 二 章 ===\n=== 序章！ ===\n=== chapter.2 ===\n===   ==="
	e := ktory.NewEditor(source)
	analysis := analyzeTestSource(t, realCoreClient(t), source)
	var problems []coreError
	for _, issue := range analysis.Diagnostics {
		if issue.Code == preview.InvalidSectionName {
			problems = append(problems, issue)
		}
	}
	want := []string{"第 二 章", "序章！", "chapter.2", ""}
	if !*analysis.Complete || len(problems) != len(want) {
		t.Fatalf("incomplete or incorrect section name diagnostics: %+v", analysis.Diagnostics)
	}
	for i, name := range want {
		p := problems[i]
		line := e.Script.Lines[i+5]
		if line.Kind != ktory.Section || source[line.BodyStart:line.BodyEnd] != name ||
			p.Line != i+6 || p.Params.Target != name || p.Severity != preview.SeverityError {
			t.Errorf("name %q: section %+v, problem %+v", name, line, p)
		}
	}
}

func TestInvalidSectionTargetHasOnlyNameProblem(t *testing.T) {
	client := realCoreClient(t)
	for _, prefix := range []string{"->", "=>"} {
		t.Run(prefix, func(t *testing.T) {
			const name = "序 章！"
			const reason = "节名“序 章！”无效：只能包含文字、数字、_ 和 -"
			source := prefix + " " + name + "\n=== " + name + " ===\n  : 正文"
			client.submit(coreRequest{Text: source, TargetLine: 1, ChoicePath: []int{}})
			stage := waitCoreReply(t, client)
			if stage.Error == nil {
				t.Fatalf("expected stage preview to reject invalid source: %+v", stage)
			}
			a, tt := openTestLab(t, source, 940)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			e := a.doc.Editor
			a.preview.errorSource = source
			a.preview.errorBar.set(*stage.Error)
			tt.Frame()
			if len(a.problems.visible) != 0 {
				t.Fatalf("offline list inferred a problem before analysis: %+v", a.problems.visible)
			}
			analysis := analyzeTestSource(t, client, source)
			showTestAnalysis(t, a, tt, *analysis.Complete, analysis.Diagnostics)
			a.problems.filter = errorProblems
			problems := a.problems.filtered()
			if len(problems) != 1 || problems[0].code != preview.InvalidSectionName || problems[0].reason != reason || problems[0].lineID != e.SourceLineID(1) || !problems[0].core {
				t.Fatalf("problems after Core diagnostics: %+v", problems)
			}
			row := a.paper.byID[e.SourceLineID(1)]
			if row == nil || !row.section || row.texts[0].value != name {
				t.Fatalf("invalid section heading was not marked: %+v", row)
			}
			label := row.texts[0]
			box := label.selectionRects(0, len(name))[0]
			x := int(row.shiftX() + label.x + box.X + box.W/2)
			y := int(a.paper.viewportTop + row.y - a.paper.scrollY() + label.y + box.Y + box.H - 1.5)
			pixel := tt.Image().RGBAAt(x, y)
			if pixel.R <= pixel.G || pixel.R <= pixel.B {
				t.Fatalf("section name underline is missing at (%d, %d): %v", x, y, pixel)
			}
			a.jumpToProblem(problems[0])
			if e.Cursor != (ktory.Position{Block: e.SourceLineID(1), Field: ktory.StopField}) {
				t.Fatalf("problem moved to %+v", e.Cursor)
			}
			a.setMode(ktory.ScriptMode)
			a.jumpToProblem(problems[0])
			line := e.Script.Lines[1]
			if e.Cursor != (ktory.Position{Block: e.SourceLineID(1), Field: ktory.RawField, Offset: line.BodyStart - line.Start}) {
				t.Fatalf("problem in script view moved to %+v", e.Cursor)
			}
		})
	}
}

func analyzeTestSource(t *testing.T, client *coreClient, source string) coreReply {
	t.Helper()
	if !client.submit(coreRequest{Mode: preview.AnalyzeMode, Text: source}) {
		t.Fatal("analysis request was not queued")
	}
	reply := waitCoreReply(t, client)
	if !reply.OK || reply.Complete == nil || reply.Diagnostics == nil {
		t.Fatalf("missing analysis reply: %+v", reply)
	}
	return reply
}

func TestProblemParameterizedManifestValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "script.ktr")
	manifest := `{"tags":{"cue":{"params":[{"name":"animation","type":"parameterized","positional":true},{"name":"p","type":"any"},{"name":"text","type":"string"}]}}}`
	writeOverviewFile(t, filepath.Dir(path), tagCatalogName, manifest)
	src := `#.cue(fade(), p=point(2,3),text="fade()")
#.cue(animation=fade(from=0.5, to=1),p=2)
#.cue("fade()")
#.cue(fade(from=1, From=1))
#.cue(fade(point()))
#.cue(text=fade())`
	hits := scanScriptProblems(ktory.NewEditor(src), path, defaultStageConfig())
	want := []string{messages().ProblemArgumentParameterized("animation"), messages().StageDuplicateArgument("fade.from"), messages().ProblemArgumentDepth(), messages().ProblemArgumentText("text")}
	if len(hits) != len(want) {
		t.Fatalf("diagnostics = %+v", hits)
	}
	for i, reason := range want {
		if hits[i].line != i+2 || hits[i].reason != messages().ProblemTag("cue", reason) {
			t.Fatalf("diagnostics = %+v", hits)
		}
	}
}

func TestProblemStageParameterTypesWithDefaultManifest(t *testing.T) {
	const source = `#.portraitEnter(saki, animation=fade(from=left))
#.portraitEnter(saki, animation=slide(from=left))
#.portraitExit(saki, animation=slide(from=left))
#.hideUi(0.2, animation=fade())
#.showUi(animation=scale(to=1.2))
#.portraitEnter(saki, id=explicit)`
	for _, manifest := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "script.ktr")
		if manifest {
			writeOverviewFile(t, filepath.Dir(path), tagCatalogName, string(defaultTagCatalog().encode()))
		}
		hits := scanScriptProblems(ktory.NewEditor(source), path, defaultStageConfig())
		if len(hits) != 4 || hits[0].line != 0 || hits[1].line != 2 || hits[2].line != 3 ||
			hits[3].line != 5 || hits[3].reason != messages().ProblemMissingPortrait("explicit") {
			t.Fatalf("with manifest %v: diagnostics=%+v", manifest, hits)
		}
	}
}

func TestD26AuditMalformedValuesReachProblems(t *testing.T) {
	for _, source := range []string{
		`#.portraitEnter(hana, animation=fade(from=0)tail)`,
		`#.portraitEnter(hana, animation=fade(from=0)`,
		`#.portraitEnter(animation=fade(from=0, hana)`,
		`#.portraitEnter(animation=fade(from=0) hana)`,
		`#.showUi(animation=fade(from=0))tail`,
		`#.showUi(animation=fade(from=0`,
		`#.hideUi(animation=slide(to='left)`,
		`#.hideUi(animation=fade(from=0,,to=1))`,
		`#.showUi(animation=fade(from=))`,
		`#.showUi(animation=fade(from==0))`,
		`#.showUi(animation=fade (from=0))`,
		`#.portraitEnter(hana,,animation=fade())`,
		`#.portraitExit(animation=fade(),)`,
		`#.showUi(animation=custom(x=1)tail)`,
		`#.showUi(animation=custom(x=1e9999))`,
		`#.showUi(animation=custom(x=+NaN))`,
		`#.cue(animation=p(NaN))`,
		`#.cue(p(first=+Infinity))`,
		`#.cue(p(a=1,-Infinity))`,
		`#.cue(p(bad-key=1))`,
		`#.cue(p("x"tail))`,
		`#.cue(p(x=1)tail, label="ok")`,
		`#.cue(bad=, p())`,
		`#.cue(p(), bad=)`,
		`#.cue(x==0, p())`,
		`#.cue(p(), x==0)`,
		`#.cue(p()).cue(x,)`,
		`#.cue(p()).cue(from=)`,
		`#.cue(p(),q()) .cue(p(`,
		`: hi .cue(p(1)`,
	} {
		t.Run(source, func(t *testing.T) {
			for _, catalog := range []string{"", string(defaultTagCatalog().encode()), `{"tags":{"cue":{"openArgs":true}}}`} {
				path := filepath.Join(t.TempDir(), "a.ktr")
				if catalog != "" {
					writeOverviewFile(t, filepath.Dir(path), tagCatalogName, catalog)
				}
				hits := scanScriptProblems(ktory.NewEditor(": First\n"+source), path, defaultStageConfig())
				if len(hits) != 1 || hits[0].level != problemError || hits[0].line != 1 || hits[0].stageCategory != "invalid" || hits[0].reason == "" {
					t.Errorf("catalog bytes %d: diagnostics %+v", len(catalog), hits)
				}
			}
		})
	}
}

func TestD26AuditPreserveValidScalarsAndQuotedValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.ktr")
	writeOverviewFile(t, filepath.Dir(path), tagCatalogName, `{"tags":{"cue":{"params":[{"name":"arg","type":"string","positional":true},{"name":"config","type":"parameterized"}]}}}`)
	const source = `#.cue(Infinity)
#.cue(-Infinity)
#.cue(NaN)
#.cue(Inf)
#.cue(config=p(1, x=3, "a),(", Inf), "literal()")
#.cue(config=project(word='x=(', escaped="a,\\b", from='NaN', to="Infinity"))
#.cue("fade(from=0)tail",config=p("https://x/a,b", x='// right)')) // comment
#.cue("fade(from=0")
#.cue('fade(from=0)tail')
#.cue(config=p()) // .cue(p(
: Plain text (word). // .cue(p(
: Quoted "two .cue(p(a)"
: '''.cue(p(1)'''
#.showUi(animation=MyProject)
#.showUi(animation=MyProject(color='red',mode="fade("))
#.portraitEnter(animation=fade(from=.5), hana)
#.portraitExit(animation='instant')`
	if got := scanScriptProblems(ktory.NewEditor(source), path, defaultStageConfig()); len(got) > 0 {
		t.Fatalf("legal sources: %+v", got)
	}
	if got := scanScriptProblems(ktory.NewEditor(source), "", defaultStageConfig()); len(got) > 0 {
		t.Fatalf("no manifest: %+v", got)
	}
}

func TestD26AuditVisibleProblemList(t *testing.T) {
	const src = `#.portraitEnter(hana, animation=fade(from=0)tail)
#.portraitEnter(animation=fade(from=0), hana)
#.showUi(animation=custom(x=Infinity))
#.showUi(animation=fade(from=0)`
	a, tt := openTestLab(t, src, 1200)
	a.doc.Path = filepath.Join(t.TempDir(), "test.ktr")
	a.setStageMode(true)
	showTestAnalysis(t, a, tt, true, nil)
	waitAssetScan(t, a, tt)
	var found []int
	for _, p := range a.problems.visible {
		if p.level == problemError {
			found = append(found, p.line)
		}
	}
	if !slices.Equal(found, []int{0, 2, 3}) {
		t.Fatalf("problem list = %+v", a.problems.visible)
	}
}
