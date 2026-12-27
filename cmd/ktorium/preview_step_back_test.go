package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

func TestPreviewStepBackAcrossLinesAndChoices(t *testing.T) {
	for _, stage := range []bool{false, true} {
		mode := "text"
		if stage {
			mode = "stage"
		}
		t.Run(mode, func(t *testing.T) {
			a, tt, client := stageLab(t)
			a.setStageMode(stage)
			tt.SetPreferences(ui.Preferences{})
			tt.Frame()

			line1 := stageJSON(t, `{"ok":true,"locale":"zh","currentIndex":0,"items":[
				{"kind":"line","lineNumber":1,"speakerName":"白夜","text":"第一句。"}
			],"stage":{"events":[]}}`)
			deliverStage(t, tt, client, line1)

			// Neither shortcut can move past the preview's starting point.
			a.previewRef.Focus()
			tt.Frame()
			before := client.latest()
			tt.Key(0, ui.KeyLeft)
			tt.Key(0, ui.KeyBackspace)
			if client.latest() != before || a.previewSession.extraSteps != 0 {
				t.Fatalf("step-back at the starting point triggered a request: %+v", client.latest())
			}

			// Step 1: advance to pending choice.
			a.applyPreviewAction(previewAction{advance: true}, tt.Now())
			if req := client.latest(); req.ExtraSteps != 1 || len(req.ChoicePath) != 0 {
				t.Fatalf("advance request = %+v", req)
			}
			choiceReply := stageJSON(t, `{"ok":true,"locale":"zh","currentIndex":1,"items":[
				{"kind":"line","lineNumber":1,"speakerName":"白夜","text":"第一句。"},
				{"kind":"choice","lineNumber":2,"pending":true,"options":[
					{"lineNumber":3,"text":"去海边","canSelect":true},
					{"lineNumber":5,"text":"看灯塔","canSelect":true}
				]}
			],"stage":{"events":[]}}`)
			deliverStage(t, tt, client, choiceReply)

			// Step 2: select first choice option (line 3).
			a.applyPreviewAction(previewAction{choiceLine: 3}, tt.Now())
			if req := client.latest(); req.ExtraSteps != 2 || !slices.Equal(req.ChoicePath, []int{3}) {
				t.Fatalf("choice request = %+v", req)
			}
			branchA := stageJSON(t, `{"ok":true,"locale":"zh","currentIndex":2,"items":[
				{"kind":"line","lineNumber":1,"speakerName":"白夜","text":"第一句。"},
				{"kind":"choice","lineNumber":2,"pending":false,"options":[
					{"lineNumber":3,"text":"去海边","chosen":true,"canSelect":true},
					{"lineNumber":5,"text":"看灯塔","canSelect":true}
				]},
				{"kind":"line","lineNumber":4,"speakerName":"白夜","text":"海风很冷。"}
			],"stage":{"events":[
				{"beat":2,"kind":"line","name":"shake","positionalArgs":[0.4,1],"itemIndex":2,"afterItem":1,"reached":true,"atCurrent":true}
			]}}`)
			deliverStage(t, tt, client, branchA)

			// Step 3: advance one more line with auto-play enabled.
			a.previewAutoPlay = true
			a.applyPreviewAction(previewAction{advance: true}, tt.Now())
			if req := client.latest(); req.ExtraSteps != 3 || !slices.Equal(req.ChoicePath, []int{3}) {
				t.Fatalf("second advance request = %+v", req)
			}
			branchA2 := stageJSON(t, `{"ok":true,"locale":"zh","currentIndex":3,"items":[
				{"kind":"line","lineNumber":1,"speakerName":"白夜","text":"第一句。"},
				{"kind":"choice","lineNumber":2,"pending":false,"options":[
					{"lineNumber":3,"text":"去海边","chosen":true,"canSelect":true},
					{"lineNumber":5,"text":"看灯塔","canSelect":true}
				]},
				{"kind":"line","lineNumber":4,"speakerName":"白夜","text":"海风很冷。"},
				{"kind":"line","lineNumber":6,"speakerName":"白夜","text":"潮水涨起来了。"}
			],"stage":{"events":[]}}`)
			deliverStage(t, tt, client, branchA2)

			// Step back over a line without replaying its effects.
			tt.Key(0, ui.KeyLeft)
			if req := client.latest(); req.ExtraSteps != 2 || !slices.Equal(req.ChoicePath, []int{3}) || a.previewAutoPlay || a.preview.active {
				t.Fatalf("step-back from line: req=%+v auto=%v active=%v", req, a.previewAutoPlay, a.preview.active)
			}
			deliverStage(t, tt, client, branchA)
			if stage {
				s := a.preview.stage
				if s.typing || len(s.pulses) != 0 || len(s.pending) != 0 || s.line == nil || s.line.Text != "海风很冷。" {
					t.Fatalf("step-back triggered typing or effects: typing=%v pulses=%d pending=%d line=%+v", s.typing, len(s.pulses), len(s.pending), s.line)
				}
			} else if got := a.preview.rows[a.preview.current].item.Text; got != "海风很冷。" {
				t.Fatalf("text mode step-back line = %q", got)
			}

			// Step back over the choice to select a different option.
			tt.Key(0, ui.KeyBackspace)
			if req := client.latest(); req.ExtraSteps != 1 || len(req.ChoicePath) != 0 {
				t.Fatalf("step-back from choice did not pop choicePath: %+v", req)
			}
			deliverStage(t, tt, client, choiceReply)
			if a.preview.pending == nil || len(a.preview.pending.item.Options) != 2 {
				t.Fatalf("pending choice options were not restored: %+v", a.preview.pending)
			}

			// Pick the alternate branch (line 5).
			a.applyPreviewAction(previewAction{choiceLine: 5}, tt.Now())
			if req := client.latest(); req.ExtraSteps != 2 || !slices.Equal(req.ChoicePath, []int{5}) {
				t.Fatalf("alternate branch request = %+v", req)
			}
			deliverStage(t, tt, client, branchA)

			// Step back all the way to extraSteps == 0.
			tt.Key(0, ui.KeyLeft)
			deliverStage(t, tt, client, choiceReply)
			tt.Key(0, ui.KeyLeft)
			deliverStage(t, tt, client, line1)
			if a.previewSession.extraSteps != 0 || len(a.previewSession.choicePath) != 0 || len(a.previewSession.stepWasChoice) != 0 {
				t.Fatalf("step-back to start left residual state: extraSteps=%d choicePath=%v stepWasChoice=%v",
					a.previewSession.extraSteps, a.previewSession.choicePath, a.previewSession.stepWasChoice)
			}
		})
	}
}

func TestPreviewStepBackWithRealCore(t *testing.T) {
	source := strings.Join([]string{
		"@defaultLang: zh",
		"白夜: 今晚要去哪里？",
		"#choice",
		"  * [去海边]",
		"    白夜: 海风很冷。",
		"  * [看灯塔]",
		"    白夜: 灯光还亮着。",
	}, "\n")
	core := realCoreClient(t)
	a, tt := openTestLab(t, source, 1200)
	t.Cleanup(a.closeStage)
	a.previewSession = previewSession{started: true, client: core}
	a.setStageMode(true)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	waitReply := func(check func() bool) {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for !check() {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for core reply; current=%d rows=%d lastReply=%+v", a.preview.current, len(a.preview.rows), a.preview.lastReply)
			}
			time.Sleep(time.Millisecond)
			tt.Advance(time.Second / 60)
		}
	}

	waitReply(func() bool {
		return a.preview.stage != nil && a.preview.stage.line != nil && a.preview.stage.line.Text == "今晚要去哪里？"
	})

	// Advance to choice menu.
	a.applyPreviewAction(previewAction{advance: true}, tt.Now())
	waitReply(func() bool {
		return a.preview.pending != nil && len(a.preview.pending.item.Options) == 2
	})

	// Pick first option ("去海边").
	firstOpt := a.preview.pending.item.Options[0].LineNumber
	secondOpt := a.preview.pending.item.Options[1].LineNumber
	a.applyPreviewAction(previewAction{choiceLine: firstOpt}, tt.Now())
	waitReply(func() bool {
		return a.preview.stage.line != nil && a.preview.stage.line.Text == "海风很冷。"
	})

	// Step back to choice menu.
	a.previewRef.Focus()
	tt.Frame()
	tt.Key(0, ui.KeyBackspace)
	waitReply(func() bool {
		return a.preview.pending != nil && a.preview.stage.choice != nil && a.preview.stage.choice.Pending
	})

	// Pick second option ("看灯塔").
	a.applyPreviewAction(previewAction{choiceLine: secondOpt}, tt.Now())
	waitReply(func() bool {
		return a.preview.stage.line != nil && a.preview.stage.line.Text == "灯光还亮着。"
	})
}

func TestPreviewStepHistoryClearsOnEditAndRestart(t *testing.T) {
	a, tt, client := stageLab(t)
	a.setStageMode(true)
	tt.Frame()
	reply := coreReply{OK: true, Items: []coreItem{{Kind: "line", LineNumber: 1, Text: "海。"}}, Stage: &coreStage{}}
	deliverStage(t, tt, client, reply)

	s := &a.previewSession
	a.applyPreviewAction(previewAction{advance: true}, tt.Now())
	deliverStage(t, tt, client, reply)
	if len(s.stepWasChoice) != 1 {
		t.Fatal("missing step before editing")
	}
	place(t, a, tt, 1, ktory.BodyField, -1)
	tt.Type("！")
	tt.Frame()
	if len(s.stepWasChoice) != 0 || s.extraSteps != 0 {
		t.Fatal("editing left stale preview steps")
	}

	tt.Advance(previewEditDelay + time.Millisecond)
	deliverStage(t, tt, client, reply)
	a.applyPreviewAction(previewAction{choiceLine: 2}, tt.Now())
	deliverStage(t, tt, client, reply)
	if len(s.stepWasChoice) != 1 || len(s.choicePath) != 1 {
		t.Fatal("missing choice before restart")
	}
	timingClick(t, tt, "从头播放")
	if len(s.stepWasChoice) != 0 || s.extraSteps != 0 || len(s.choicePath) != 0 {
		t.Fatal("restart left stale preview steps or choices")
	}
}

func TestPreviewStepBackAnchorAndEditorUndoUntouched(t *testing.T) {
	source := strings.Join([]string{
		": Prologue",
		": Opening",
		"#choice",
		"  * [A]",
		"    : Branch A",
		"  * [B]",
		"    : Branch B",
	}, "\n")
	for _, stage := range []bool{false, true} {
		mode := "text"
		if stage {
			mode = "stage"
		}
		t.Run(mode, func(t *testing.T) {
			core := realCoreClient(t)
			a, tt := openTestLab(t, source, 1200)
			t.Cleanup(a.closeStage)
			a.previewSession = previewSession{started: true, client: core}
			a.setStageMode(stage)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Frame()

			// Place cursor on line 2 ("Opening") so the current preview anchor is mid-script.
			place(t, a, tt, 1, ktory.BodyField, 0)
			tt.Frame()

			waitReply := func(check func() bool) {
				t.Helper()
				deadline := time.Now().Add(4 * time.Second)
				for !check() {
					if time.Now().After(deadline) {
						t.Fatalf("timed out waiting for core reply; current=%d rows=%d lastReply=%+v", a.preview.current, len(a.preview.rows), a.preview.lastReply)
					}
					time.Sleep(time.Millisecond)
					tt.Frame()
				}
			}

			currentLine := func() string {
				if stage {
					if a.preview.stage != nil && a.preview.stage.line != nil {
						return a.preview.stage.line.Text
					}
					return ""
				}
				if a.preview.current >= 0 && a.preview.current < len(a.preview.rows) {
					return a.preview.rows[a.preview.current].item.Text
				}
				return ""
			}

			waitReply(func() bool { return currentLine() == "Opening" })
			beforeText := a.doc.Editor.SourceText()
			if a.doc.Editor.CanUndo() || a.doc.Dirty() {
				t.Fatalf("unexpected initial undo/dirty state: canUndo=%v dirty=%v", a.doc.Editor.CanUndo(), a.doc.Dirty())
			}

			// Stepping back at the anchor must be a no-op and stay on "Opening".
			a.applyPreviewAction(previewAction{stepBack: true}, tt.Now())
			tt.Frame()
			if a.previewSession.extraSteps != 0 || currentLine() != "Opening" {
				t.Fatalf("step-back moved past anchor: extraSteps=%d line=%q", a.previewSession.extraSteps, currentLine())
			}

			// Advance to choice, pick A, then step back and pick B.
			a.applyPreviewAction(previewAction{advance: true}, tt.Now())
			waitReply(func() bool { return a.preview.pending != nil && len(a.preview.pending.item.Options) == 2 })
			optA := a.preview.pending.item.Options[0].LineNumber
			optB := a.preview.pending.item.Options[1].LineNumber

			a.applyPreviewAction(previewAction{choiceLine: optA}, tt.Now())
			waitReply(func() bool { return currentLine() == "Branch A" })

			a.previewAutoPlay = true
			a.applyPreviewAction(previewAction{stepBack: true}, tt.Now())
			waitReply(func() bool { return a.preview.pending != nil && len(a.preview.pending.item.Options) == 2 })
			if a.previewAutoPlay || a.preview.active {
				t.Fatalf("step-back did not pause playback: auto=%v active=%v", a.previewAutoPlay, a.preview.active)
			}

			a.applyPreviewAction(previewAction{choiceLine: optB}, tt.Now())
			waitReply(func() bool { return currentLine() == "Branch B" })

			// Step back twice to return to the mid-script anchor ("Opening"), then once more to verify it stops.
			a.applyPreviewAction(previewAction{stepBack: true}, tt.Now())
			waitReply(func() bool { return a.preview.pending != nil })
			a.applyPreviewAction(previewAction{stepBack: true}, tt.Now())
			waitReply(func() bool { return a.preview.pending == nil && currentLine() == "Opening" })
			a.applyPreviewAction(previewAction{stepBack: true}, tt.Now())
			tt.Frame()
			if a.previewSession.extraSteps != 0 || currentLine() != "Opening" {
				t.Fatalf("step-back did not stop at mid-script anchor: extraSteps=%d line=%q", a.previewSession.extraSteps, currentLine())
			}

			// Script text and editor undo history must remain completely untouched.
			if a.doc.Editor.SourceText() != beforeText || a.doc.Editor.CanUndo() || a.doc.Editor.CanRedo() || a.doc.Dirty() {
				t.Fatalf("preview steps modified script or undo history: textEqual=%v canUndo=%v canRedo=%v dirty=%v",
					a.doc.Editor.SourceText() == beforeText, a.doc.Editor.CanUndo(), a.doc.Editor.CanRedo(), a.doc.Dirty())
			}
		})
	}
}

func TestPreviewRouteRestartClearsStepsAndPendingChoice(t *testing.T) {
	for _, stage := range []bool{false, true} {
		mode := "text"
		if stage {
			mode = "stage"
		}
		t.Run(mode, func(t *testing.T) {
			a, tt, client := stageLab(t)
			a.setStageMode(stage)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Frame()

			opening := stageJSON(t, `{"ok":true,"locale":"zh","currentIndex":0,"items":[
				{"kind":"line","lineNumber":1,"text":"Opening"}
			],"stage":{"events":[]}}`)
			choicePending := stageJSON(t, `{"ok":true,"locale":"zh","currentIndex":1,"items":[
				{"kind":"line","lineNumber":1,"text":"Opening"},
				{"kind":"choice","lineNumber":2,"pending":true,"options":[
					{"lineNumber":3,"text":"A","canSelect":true},
					{"lineNumber":5,"text":"B","canSelect":true}
				]}
			],"stage":{"events":[]}}`)
			branchA := stageJSON(t, `{"ok":true,"locale":"zh","currentIndex":2,"items":[
				{"kind":"line","lineNumber":1,"text":"Opening"},
				{"kind":"choice","lineNumber":2,"pending":false,"options":[
					{"lineNumber":3,"text":"A","chosen":true,"canSelect":true},
					{"lineNumber":5,"text":"B","canSelect":true}
				]},
				{"kind":"line","lineNumber":4,"text":"Branch A"}
			],"stage":{"events":[]}}`)

			deliverStage(t, tt, client, opening)
			a.applyPreviewAction(previewAction{advance: true}, tt.Now())
			deliverStage(t, tt, client, choicePending)
			a.applyPreviewAction(previewAction{choiceLine: 3}, tt.Now())
			deliverStage(t, tt, client, branchA)

			a.restartPreviewFromAnchor(tt.Now())
			if req := client.latest(); req.ExtraSteps != 0 || len(req.ChoicePath) != 0 {
				t.Fatalf("restartPreviewFromAnchor request = %+v", req)
			}
			if a.previewSession.extraSteps != 0 || len(a.previewSession.choicePath) != 0 || len(a.previewSession.stepWasChoice) != 0 {
				t.Fatalf("restartPreviewFromAnchor left step state: extra=%d choice=%v stack=%v",
					a.previewSession.extraSteps, a.previewSession.choicePath, a.previewSession.stepWasChoice)
			}
			if a.preview.pending != nil {
				t.Fatal("stale pending choice survived restartPreviewFromAnchor")
			}
			deliverStage(t, tt, client, opening)

			// Also reconcile a route reset directly before submitPreview.
			a.applyPreviewAction(previewAction{advance: true}, tt.Now())
			deliverStage(t, tt, client, choicePending)
			a.previewSession.choicePath = nil
			a.previewSession.extraSteps = 0
			a.submitPreview()
			if len(a.previewSession.stepWasChoice) != 0 || a.preview.pending != nil {
				t.Fatalf("submitPreview did not reconcile reset route: stack=%v pending=%v",
					a.previewSession.stepWasChoice, a.preview.pending)
			}
			deliverStage(t, tt, client, opening)
		})
	}
}
