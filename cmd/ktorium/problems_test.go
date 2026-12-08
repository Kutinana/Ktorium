package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

func TestProblemSourcesCountsAndFilters(t *testing.T) {
	const source = "=== Here ===\n  -> gone // comment\n  => missing\n  #.bg(sea, slow)\n  #.bg(sea)\n  shop: Hello\n  shop: Again\n  : ok"
	a, tt := openTestLab(t, source, 1200)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.doc.Path = filepath.Join(t.TempDir(), "script.ktr")
	a.setStageMode(true)
	a.preview.errorSource = source
	a.preview.errorBar.set(coreError{Line: 8, Message: "Core diagnostic"})
	tt.Frame()
	errors, warnings, hints := a.problems.counts()
	if errors != 4 || warnings != 1 || hints != 1 {
		t.Fatalf("errors=%d warnings=%d hints=%d, issues=%+v", errors, warnings, hints, a.problems.visible)
	}
	want := []string{
		messages().ProblemMissingJump("gone"),
		messages().ProblemMissingCall("missing"),
		messages().ProblemTag("bg", messages().StageArgumentNumber("seconds")),
		"Core diagnostic",
		messages().ProblemOccurrences(messages().ProblemMissingBackground("sea"), "2"),
		messages().ProblemSpeaker("shop", "2"),
	}
	for i, p := range a.problems.visible {
		if p.reason != want[i] {
			t.Fatalf("problem %d: %+v instead of %q", i, p, want[i])
		}
	}
	if got := a.preview.stage.summary; !strings.Contains(got, messages().StageMissingAssets("1")) || !strings.Contains(got, messages().StageInvalidTags("1")) {
		t.Fatal(got)
	}
	if a.settingsCategorySummary("problems") != "5 个" {
		t.Fatal("setting summary counted hints")
	}
	if err := tt.Click("5 个问题"); err != nil {
		t.Fatal(err)
	}
	if a.settingsPage.category != "problems" || a.settingsPage.width.Value != 520 ||
		!tt.Focused(want[0]) || !tt.HasText("全部 6") || !tt.HasText(messages().ProblemLine("8")+" · Here · "+messages().ProblemCoreNext()) {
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
	set("-> absent\n#.flash(slow)\nshop: Hello", 0)
	tt.Advance(problemEditDelay - time.Millisecond)
	if len(a.problems.visible) != 0 {
		t.Fatal("scan ran before the debounce")
	}
	tt.Advance(2 * time.Millisecond)
	if e, w, h := a.problems.counts(); e != 1 || w != 0 || h != 1 || a.problems.visible[0].line != 1 {
		t.Fatalf("the edited line was not delayed: %+v", a.problems.visible)
	}
	a.goToSourceLine(1)
	tt.Frame()
	if e, _, _ := a.problems.counts(); e != 2 {
		t.Fatalf("leaving the edited line did not show its error: %+v", a.problems.visible)
	}
	set("-> absent\n#.flash(slow)", 1)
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
	a, tt := openTestLab(t, "shop: Hello", 940)
	a.doc.Path = ""
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if tt.HasText("1 个问题") || a.settingsCategorySummary("problems") != "无问题" {
		t.Fatal("a speaker hint appeared in the status or card summary")
	}
	a.openProblems()
	tt.Frame()
	for _, label := range []string{"全部 1", "提醒 1", "试读程序未运行，暂无法检查剧本语法错误。", "保存剧本后方可检查素材文件。"} {
		if !tt.HasText(label) {
			t.Errorf("missing %q", label)
		}
	}
	if err := tt.Click("错误 0"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("暂未发现其他问题") {
		t.Fatal("offline empty state was not shown")
	}
}

func TestCoreDiagnosticDedupContract(t *testing.T) {
	client := realCoreClient(t)
	for _, test := range []struct {
		name, source, message string
		line                  int
		localReason           func() string
		structure             bool
	}{
		{
			name:        "missing jump",
			source:      "-> missing\n=> There\n=== There === // valid section\n  : Hello",
			message:     "Target section '=== missing ===' not found in file (referenced by jump at line 1). (Line: 1, Column: 1)",
			line:        1,
			localReason: func() string { return messages().ProblemMissingJump("missing") },
		},
		{
			name:        "missing call",
			source:      ": Opening\n=> missing",
			message:     "Target section '=== missing ===' not found in file (referenced by call at line 2). (Line: 2, Column: 1)",
			line:        2,
			localReason: func() string { return messages().ProblemMissingCall("missing") },
		},
		{
			name:        "duplicate section",
			source:      "=== Repeat ===\n  : First\n=== repeat ===\n  : Second",
			message:     "Duplicate section '=== repeat ===' at line 3. A section with this name is already defined at line 1. (Line: 3, Column: 1)",
			line:        3,
			localReason: func() string { return messages().StructureDuplicateProblem("repeat") },
			structure:   true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := coreRequest{Text: test.source, TargetLine: test.line}
			client.submit(request)
			reply := waitCoreReply(t, client)
			if reply.OK || reply.Error == nil || reply.Error.Message != test.message || reply.Error.Line != test.line || reply.Error.Column != 1 {
				t.Fatalf("Core diagnostic contract changed: got %+v, want %q at line %d, column 1. Review Problems deduplication when upgrading ktory-core.", reply.Error, test.message, test.line)
			}

			a, tt := openTestLab(t, test.source, 940)
			a.preview.request = request
			a.preview.apply(reply)
			tt.Frame()
			errors, _, _ := a.problems.counts()
			if errors != 1 {
				t.Fatalf("Core and the local scan must produce one error, got %+v", a.problems.visible)
			}
			problem := a.problems.visible[0]
			if problem.line != test.line-1 || problem.reason != test.localReason() || !problem.core || problem.structure != test.structure {
				t.Fatalf("unexpected deduplicated problem: %+v", problem)
			}
		})
	}
}

func TestSectionNameProblems(t *testing.T) {
	const source = "=== 第一章 ===\n=== ストーリー ===\n=== 프롤로그 ===\n=== Café ===\n=== Cafe\u0301_Ⅳ-２ ===\n" +
		"=== 第 二 章 ===\n=== 序章！ ===\n=== chapter.2 ===\n===   ==="
	e := ktory.NewEditor(source)
	problems := scanScriptProblemsWithAssets(e, projectContext{}, nil, nil)
	want := []string{"第 二 章", "序章！", "chapter.2", ""}
	if len(problems) != len(want) {
		t.Fatalf("section name problems: %+v", problems)
	}
	for i, name := range want {
		p := problems[i]
		line := e.Script.Lines[i+5]
		if line.Kind != ktory.Section || source[line.BodyStart:line.BodyEnd] != name ||
			p.line != i+5 || p.level != problemError || p.reason != messages().ProblemInvalidSectionName(name) {
			t.Errorf("name %q: section %+v, problem %+v", name, line, p)
		}
	}
}

func TestInvalidSectionTargetHasOnlyNameProblem(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	transport, err := coreWASM(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer transport.Close()
	for i, prefix := range []string{"->", "=>"} {
		t.Run(prefix, func(t *testing.T) {
			const name = "序 章！"
			const reason = "节名“序 章！”无效：只能包含文字、数字、_ 和 -"
			source := prefix + " " + name + "\n=== " + name + " ===\n  : 正文"
			if err := transport.Send(coreRequest{ID: uint64(i + 1), Text: source, TargetLine: 1, ChoicePath: []int{}}); err != nil {
				t.Fatal(err)
			}
			var issue coreError
			select {
			case response := <-transport.Replies():
				if response.Err != nil || response.Reply.Error == nil {
					t.Fatalf("expected Core to reject target: reply %+v, error %v", response.Reply, response.Err)
				}
				issue = *response.Reply.Error
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			a, tt := openTestLab(t, source, 940)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			e := a.doc.Editor
			a.preview.errorSource = source
			a.preview.errorBar.set(issue)
			tt.Frame()
			problems := a.problems.visible
			if len(problems) != 1 || problems[0].reason != reason || problems[0].lineID != e.SourceLineID(1) {
				t.Fatalf("problems: %+v", problems)
			}
			row := a.paper.byID[e.SourceLineID(1)]
			if row == nil || !row.section || row.invalidSectionName == nil || row.texts[0].value != name {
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
