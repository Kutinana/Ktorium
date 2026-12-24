package main

import (
	"fmt"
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

			// Step-back button is disabled and ignores clicks at extraSteps == 0.
			before := client.latest()
			stepBackRect, ok := tt.Find("回退一步")
			if !ok {
				t.Fatal("missing step-back button")
			}
			tt.ClickAt(stepBackRect.X+stepBackRect.W/2, stepBackRect.Y+stepBackRect.H/2)
			tt.Frame()
			if client.latest() != before || a.previewSession.extraSteps != 0 {
				t.Fatalf("disabled step-back button triggered a request: %+v", client.latest())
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

			// Step back over the dialogue line via toolbar button.
			timingClick(t, tt, "回退一步")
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

			// Step back over the choice via keyboard shortcut (Backspace).
			a.previewRef.Focus()
			tt.Frame()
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
			timingClick(t, tt, "回退一步")
			deliverStage(t, tt, client, choiceReply)
			timingClick(t, tt, "回退一步")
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
	timingClick(t, tt, "回退一步")
	waitReply(func() bool {
		return a.preview.pending != nil && a.preview.stage.choice != nil && a.preview.stage.choice.Pending
	})

	// Pick second option ("看灯塔").
	a.applyPreviewAction(previewAction{choiceLine: secondOpt}, tt.Now())
	waitReply(func() bool {
		return a.preview.stage.line != nil && a.preview.stage.line.Text == "灯光还亮着。"
	})
}

func TestStageBacklogOverlayContentScrollAndClose(t *testing.T) {
	a, tt, client := stageLab(t)
	a.doc.Editor = ktory.NewEditor("@speaker byakuya: zh=\"白夜\" | en=\"Byakuya\"\nbyakuya: 海。\nbyakuya: 船靠岸了。")
	a.setStageMode(true)
	tt.Frame()
	tt.Advance(previewEditDelay + time.Millisecond)

	items := make([]coreItem, 0, 14)
	for i := 1; i <= 10; i++ {
		speakerID := "byakuya"
		speakerName := "白夜"
		sec := fmt.Sprintf("Line %d in English.", i)
		items = append(items, coreItem{
			Kind:            "line",
			LineNumber:      i,
			SpeakerID:       &speakerID,
			SpeakerName:     &speakerName,
			SpeakerLocale:   "zh",
			Text:            fmt.Sprintf("第 %d 句对白，海浪拍打着防波堤。", i),
			ActualLocale:    "zh",
			RequestedLocale: "zh",
			SecondaryText:   &sec,
			SecondaryLocale: "en",
		})
	}
	optSec := "Head to the lighthouse"
	items = append(items, coreItem{
		Kind:       "choice",
		LineNumber: 11,
		Pending:    false,
		Options: []coreOption{
			{LineNumber: 12, Text: "走向灯塔", SecondaryText: &optSec, SecondaryLocale: "en", Chosen: true, CanSelect: true},
			{LineNumber: 13, Text: "留在原地", Chosen: false, CanSelect: true},
		},
	})
	items = append(items, coreItem{
		Kind:       "choice",
		LineNumber: 14,
		Pending:    true,
		Options: []coreOption{
			{LineNumber: 15, Text: "尚未选择的选项", Chosen: false, CanSelect: true},
		},
	})
	reply := coreReply{
		OK:              true,
		Locale:          "zh",
		SecondaryLocale: new("en"),
		CurrentIndex:    len(items) - 1,
		Items:           items,
		Stage:           &coreStage{},
	}
	deliverStage(t, tt, client, reply)
	s := a.preview.stage

	// Start active playback, then open the Backlog overlay.
	a.playPreviewBeat(tt.Now())
	tt.Frame()
	if !a.preview.active {
		t.Fatal("preview should be active before opening backlog")
	}

	timingClick(t, tt, "对话记录")
	if !s.backlogOpen || a.preview.active {
		t.Fatalf("backlog open=%v active=%v", s.backlogOpen, a.preview.active)
	}
	// 10 lines + 1 chosen option (unchosen and pending options excluded).
	if len(s.backlog.entries) != 11 {
		t.Fatalf("backlog entries = %d, want 11", len(s.backlog.entries))
	}
	if first := s.backlog.entries[0]; first.speaker != "白夜" || first.text != "第 1 句对白，海浪拍打着防波堤。" || first.secondaryText != "Line 1 in English." {
		t.Fatalf("first backlog entry = %+v", first)
	}
	if chosen := s.backlog.entries[10]; !chosen.choice || chosen.text != "走向灯塔" || chosen.secondaryText != "Head to the lighthouse" {
		t.Fatalf("chosen backlog entry = %+v", chosen)
	}
	if s.backlog.limit <= 0 || s.backlogScrollY != s.backlog.limit {
		t.Fatalf("backlog should be scrollable and start at bottom: scrollY=%v limit=%v", s.backlogScrollY, s.backlog.limit)
	}

	// Scroll up inside the backlog overlay; scroll events route to backlogScroll only.
	beforeScrollY := s.backlogScrollY
	panelCenterX := a.editorWidth + dividerWidth + s.frame.X + s.backlog.panel.X + s.backlog.panel.W/2
	panelCenterY := s.frame.Y + s.backlog.panel.Y + s.backlog.panel.H/2
	tt.Scroll(panelCenterX, panelCenterY, 0, -120)
	tt.Frame()
	if s.backlogScrollY >= beforeScrollY || s.scroll != 0 || s.optionScroll != 0 {
		t.Fatalf("backlog scroll did not move: before=%v after=%v stageScroll=%v optionScroll=%v",
			beforeScrollY, s.backlogScrollY, s.scroll, s.optionScroll)
	}

	// Clicking inside the backlog panel keeps it open and does not advance.
	beforeReq := client.latest()
	tt.ClickAt(panelCenterX, panelCenterY)
	tt.Frame()
	if !s.backlogOpen || client.latest() != beforeReq {
		t.Fatal("clicking inside backlog panel closed it or advanced playback")
	}

	// Clicking outside the backlog panel (in the dimmed stage margin) closes it.
	outsideX := a.editorWidth + dividerWidth + s.frame.X + 4
	outsideY := s.frame.Y + 4
	tt.ClickAt(outsideX, outsideY)
	tt.Frame()
	if s.backlogOpen {
		t.Fatal("clicking outside backlog panel did not close it")
	}

	// Escape closes the backlog overlay without losing preview state.
	timingClick(t, tt, "对话记录")
	if !s.backlogOpen {
		t.Fatal("failed to reopen backlog")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if s.backlogOpen {
		t.Fatal("Escape did not close backlog overlay")
	}

	// Toolbar toggle closes the backlog overlay.
	timingClick(t, tt, "对话记录")
	if !s.backlogOpen {
		t.Fatal("failed to reopen backlog for toggle test")
	}
	timingClick(t, tt, "对话记录")
	if s.backlogOpen {
		t.Fatal("toolbar toggle did not close backlog overlay")
	}

	// Editing the script resets step-kind stack and closes backlog overlay.
	a.applyPreviewAction(previewAction{advance: true}, tt.Now())
	deliverStage(t, tt, client, reply)
	timingClick(t, tt, "对话记录")
	if !s.backlogOpen || len(a.previewSession.stepWasChoice) != 1 {
		t.Fatalf("expected open backlog and non-empty step stack: open=%v stack=%v", s.backlogOpen, a.previewSession.stepWasChoice)
	}
	place(t, a, tt, 1, ktory.BodyField, -1)
	tt.Type("！")
	tt.Frame()
	if s.backlogOpen || len(a.previewSession.stepWasChoice) != 0 || a.previewSession.extraSteps != 0 {
		t.Fatalf("editing script did not reset step stack and close backlog: open=%v stack=%v extraSteps=%d",
			s.backlogOpen, a.previewSession.stepWasChoice, a.previewSession.extraSteps)
	}

	// Restart resets step-kind stack and closes backlog overlay.
	tt.Advance(previewEditDelay + time.Millisecond)
	deliverStage(t, tt, client, reply)
	a.applyPreviewAction(previewAction{choiceLine: 12}, tt.Now())
	deliverStage(t, tt, client, reply)
	timingClick(t, tt, "对话记录")
	if !s.backlogOpen || len(a.previewSession.stepWasChoice) != 1 {
		t.Fatalf("expected open backlog before restart: open=%v stack=%v", s.backlogOpen, a.previewSession.stepWasChoice)
	}
	timingClick(t, tt, "从头播放")
	if s.backlogOpen || len(s.backlog.entries) != 0 || len(a.previewSession.stepWasChoice) != 0 || a.previewSession.extraSteps != 0 || len(a.previewSession.choicePath) != 0 {
		t.Fatalf("restart did not reset step stack and close backlog: open=%v entries=%d stack=%v extraSteps=%d choicePath=%v",
			s.backlogOpen, len(s.backlog.entries), a.previewSession.stepWasChoice, a.previewSession.extraSteps, a.previewSession.choicePath)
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

func TestPreviewRouteRestartSyncsStepHistoryPendingAndBacklog(t *testing.T) {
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
			other1 := stageJSON(t, `{"ok":true,"locale":"zh","currentIndex":1,"items":[
				{"kind":"line","lineNumber":1,"text":"Opening"},
				{"kind":"line","lineNumber":8,"text":"Other 1"}
			],"stage":{"events":[]}}`)

			deliverStage(t, tt, client, opening)
			a.applyPreviewAction(previewAction{advance: true}, tt.Now())
			deliverStage(t, tt, client, choicePending)
			a.applyPreviewAction(previewAction{choiceLine: 3}, tt.Now())
			deliverStage(t, tt, client, branchA)

			if stage {
				timingClick(t, tt, "对话记录")
				if !a.preview.stage.backlogOpen || len(a.preview.stage.backlog.entries) != 3 {
					t.Fatalf("expected 3 backlog entries on branch A, got open=%v len=%d", a.preview.stage.backlogOpen, len(a.preview.stage.backlog.entries))
				}
			}

			// Route restart via restartPreviewFromAnchor clears step history, pending choices, and backlog.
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

			// Advance onto the new branch ("Other 1") and verify backlog only shows the new route.
			a.applyPreviewAction(previewAction{advance: true}, tt.Now())
			deliverStage(t, tt, client, other1)
			if stage {
				timingClick(t, tt, "对话记录")
				got := make([]string, 0, len(a.preview.stage.backlog.entries))
				for _, e := range a.preview.stage.backlog.entries {
					got = append(got, e.text)
				}
				if !slices.Equal(got, []string{"Opening", "Other 1"}) {
					t.Fatalf("backlog after route restart = %v, want [Opening Other 1]", got)
				}
			}

			// Defensive sync: even if another caller resets choicePath/extraSteps directly before submitPreview,
			// stepWasChoice, pending choices, and backlog stay in sync.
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
			if stage && a.preview.stage.backlogOpen {
				got := make([]string, 0, len(a.preview.stage.backlog.entries))
				for _, e := range a.preview.stage.backlog.entries {
					got = append(got, e.text)
				}
				if !slices.Equal(got, []string{"Opening"}) {
					t.Fatalf("rebuilt open backlog = %v, want [Opening]", got)
				}
			}
		})
	}
}
