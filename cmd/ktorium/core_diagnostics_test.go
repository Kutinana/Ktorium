package main

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/preview"
	"ktorium/locales"
)

func TestCoreDiagnosticsRunsWithoutStage(t *testing.T) {
	const source = misplacedParagraphLanguage + "\n-> Missing\n#.wait(seconds=bad)\n=> Elsewhere\n: tail"
	doc := ktory.NewDocument()
	doc.Editor = ktory.NewEditor(source)
	a := newLab(doc)
	a.diagnostics.open = coreWASM
	t.Cleanup(a.closePreview)
	tt := ui.NewTesterWith(a.view, 940, 640, ui.TesterOptions{
		Now: time.Unix(1, 0), Preferences: ui.Preferences{ReduceMotion: true},
	})
	tt.Advance(coreDiagnosticDelay - time.Millisecond)
	if a.diagnostics.client != nil {
		t.Fatal("Core started before the debounce expired")
	}
	tt.Advance(time.Millisecond)
	timeout := time.Now().Add(5 * time.Second)
	for !a.problemCoreAvailable() && time.Now().Before(timeout) {
		time.Sleep(time.Millisecond)
		tt.Frame()
	}
	if a.splitShown || a.previewSession.client != nil || a.preview.errorBar.active {
		t.Fatal("diagnostics opened or ran stage preview")
	}
	var errorLines []int
	for _, problem := range a.problems.visible {
		if problem.level == problemError {
			if !problem.core {
				t.Fatalf("semantic problem did not come from Core: %+v", problem)
			}
			errorLines = append(errorLines, problem.line+1)
		}
	}
	if !a.problemCoreAvailable() || !a.diagnostics.complete || !slices.Equal(errorLines, []int{4, 5, 6, 7}) {
		t.Fatalf("expected complete analysis with independent errors on lines 4–7: %+v", a.problems.visible)
	}
	a.openProblems()
	tt.Frame()
	if a.previewSession.client != nil {
		t.Fatal("opening Problems started stage preview")
	}
	if tt.HasText(messages().ProblemCoreIncomplete()) {
		t.Fatal("complete analysis displayed a partial-analysis warning")
	}
}

func TestCoreDiagnosticsIgnoresSupersededSource(t *testing.T) {
	doc := ktory.NewDocument()
	doc.Editor = ktory.NewEditor(misplacedParagraphLanguage)
	a := newLab(doc)
	client := newPreviewTestClient()
	a.diagnostics.client = client
	tt := ui.NewTesterWith(a.view, 940, 640, ui.TesterOptions{
		Now: time.Unix(1, 0), Preferences: ui.Preferences{ReduceMotion: true},
	})
	tt.Advance(coreDiagnosticDelay)
	first := client.latest()
	if first == nil || first.Mode != preview.AnalyzeMode || first.Text != misplacedParagraphLanguage {
		t.Fatalf("unexpected diagnostic request: %+v", first)
	}
	stale := coreReply{ID: &first.ID, OK: true, Complete: new(false), Diagnostics: []coreError{
		{Line: 4, Code: preview.SyntaxError, Params: preview.ErrorParams{Line: 4}},
	}}
	if !client.Accept(stale) {
		t.Fatal("initial reply was not queued")
	}
	doc.Editor.SetMode(ktory.ScriptMode)
	doc.Editor.SelectAll()
	doc.Editor.Paste(": valid text")
	tt.Frame()
	if client.latest() != nil || client.Accept(stale) || a.diagnostics.issues != nil {
		t.Fatal("editing retained an outdated diagnostic")
	}
	tt.Advance(coreDiagnosticDelay)
	second := client.latest()
	if second == nil || second.ID == first.ID || second.Text != ": valid text" || client.Accept(stale) {
		t.Fatalf("stale reply accepted or latest source not analyzed: %+v", second)
	}
	deliverStage(t, tt, client, coreReply{OK: true, Complete: new(true), Diagnostics: []coreError{}})
	tt.Advance(problemEditDelay)
	if !a.problemCoreAvailable() || !a.diagnostics.complete || len(a.problems.visible) != 0 {
		t.Fatalf("diagnostics for the corrected source: %+v", a.problems.visible)
	}
}

func TestProblemsRelocalizeWhileLocalScanIsDebounced(t *testing.T) {
	previous := locales.InterfaceChoice()
	t.Cleanup(func() { locales.SetInterfaceChoice(previous) })
	a, tt := openTestLab(t, ": opening", 940)
	a.files.state.Settings.Language = "en"
	a.refreshLanguage()
	a.doc.Editor.SetMode(ktory.ScriptMode)
	a.doc.Editor.SelectAll()
	a.doc.Editor.Paste(": edited\n-> Missing")
	tt.Frame()
	a.openProblems()
	showTestAnalysis(t, a, tt, true, []coreError{
		{Line: 2, Code: preview.MissingSection, Params: preview.ErrorParams{Action: "jump", Target: "Missing"}},
	})
	english := messages().ProblemMissingJump("Missing")
	if !tt.HasText(english) || !a.problems.scanPending || tt.Now().Sub(a.problems.editedAt) >= problemEditDelay {
		t.Fatalf("expected an English diagnostic during the local scan debounce, got %v", tt.Texts())
	}

	revision := a.diagnostics.revision
	a.files.state.Settings.Language = "ja"
	a.refreshLanguage()
	tt.Frame()
	if !tt.HasText(messages().ProblemMissingJump("Missing")) || tt.HasText(english) {
		t.Fatalf("the visible diagnostic did not switch to Japanese immediately: %v", tt.Texts())
	}
	if !a.problems.scanPending || a.diagnostics.revision != revision {
		t.Fatal("changing the interface language should keep the local scan pending and reuse the existing analysis")
	}
}

func TestProblemsKeepDistinctCoreDiagnosticsOnOneLine(t *testing.T) {
	a, tt := openTestLab(t, "#.wait(bad).next(bad)", 940)
	showTestAnalysis(t, a, tt, true, []coreError{
		{Line: 1, Column: 3, Code: preview.SyntaxError, Message: "Invalid wait"},
		{Line: 1, Column: 13, Code: preview.SyntaxError, Message: "Invalid next"},
	})
	problems := a.problems.visible
	if len(problems) != 2 || problems[0].detail != "Invalid wait" || problems[1].detail != "Invalid next" {
		t.Fatalf("Core diagnostics on the same line lost their individual details: %+v", problems)
	}
}

func TestProblemsShowPartialAnalysisOnlyForIncompleteResult(t *testing.T) {
	a, tt := openTestLab(t, ": unfinished", 940)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	issues := []coreError{{Line: 1, Code: preview.SyntaxError}}
	a.openProblems()
	showTestAnalysis(t, a, tt, false, issues)
	if !tt.HasText(messages().ProblemCoreIncomplete()) || tt.HasText(messages().ProblemCoreOffline()) {
		t.Fatalf("incomplete result displayed the wrong status: %v", tt.Texts())
	}
	showTestAnalysis(t, a, tt, true, issues)
	if tt.HasText(messages().ProblemCoreIncomplete()) || !tt.HasText(messages().ProblemSyntaxError()) {
		t.Fatalf("complete result displayed the wrong status: %v", tt.Texts())
	}
}

func showTestAnalysis(t *testing.T, a *lab, tt *ui.Tester, complete bool, issues []coreError, sections ...preview.AnalysisSection) {
	t.Helper()
	client := newPreviewTestClient()
	a.diagnostics.client = client
	a.diagnostics.schedule(a.now)
	tt.Frame()
	tt.Advance(coreDiagnosticDelay + time.Millisecond)
	deliverStage(t, tt, client, coreReply{OK: true, Complete: new(complete), Diagnostics: issues, Sections: sections})
}
