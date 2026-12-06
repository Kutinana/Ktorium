package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func timingClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

func TestPreviewDirectiveTiming(t *testing.T) {
	for _, stage := range []bool{false, true} {
		name := "text"
		if stage {
			name = "stage"
		}
		t.Run(name, func(t *testing.T) {
			a, tt, client := stageLab(t)
			a.setStageMode(stage)
			tt.Frame()
			zero := coreReply{OK: true, CurrentIndex: -1, StopLine: new(1), Timing: &coreTiming{Kind: "directive", AutoAdvance: new(0.0)}}
			deliverStage(t, tt, client, zero)
			start := client.latest()
			tt.Advance(3 * time.Second)
			if client.latest() != start {
				t.Fatal("frozen advanced")
			}
			timingClick(t, tt, "播放")
			if client.latest().ExtraSteps != 1 {
				t.Fatal("zero hold did not advance", client.latest())
			}
			tt.Advance(time.Second)
			if client.latest().ExtraSteps != 1 {
				t.Fatal("duplicate in-flight advance")
			}
			wait := zero
			wait.StopLine = new(2)
			wait.Timing = &coreTiming{Kind: "directive", MinimumHold: 2, AutoAdvance: new(2.0)}
			deliverStage(t, tt, client, wait)
			tt.Advance(time.Second)
			timingClick(t, tt, "暂停")
			tt.Advance(5 * time.Second)
			if client.latest().ExtraSteps != 1 {
				t.Fatal("paused hold advanced")
			}
			timingClick(t, tt, "播放")
			tt.Advance(1999 * time.Millisecond)
			if client.latest().ExtraSteps != 1 {
				t.Fatal("hold finished too early")
			}
			tt.Advance(2 * time.Millisecond)
			if client.latest().ExtraSteps != 2 {
				t.Fatal("hold did not advance", client.latest(), tt.Now(), a.previewSession.holdSince, a.now, a.preview.active, a.preview.waiting)
			}
			line := coreReply{OK: true, CurrentIndex: 0, Items: []coreItem{{Kind: "line", Text: "First", LineNumber: 3}}, Timing: &coreTiming{Kind: "line", Reading: 1, MinimumHold: 2}}
			deliverStage(t, tt, client, line)
			tt.Advance(5 * time.Second)
			if client.latest().ExtraSteps != 2 {
				t.Fatal("ordinary line advanced with AUTO off")
			}
			timingClick(t, tt, "自动播放：关")
			// The current sentence has already been held long enough.
			if client.latest().ExtraSteps != 3 {
				t.Fatal("AUTO did not advance readable line")
			}
			line.Items = append(line.Items, coreItem{Kind: "line", Text: "Second", LineNumber: 4})
			line.CurrentIndex = 1
			deliverStage(t, tt, client, line)
			tt.Advance(1999 * time.Millisecond)
			if client.latest().ExtraSteps != 3 {
				t.Fatal("AUTO ignored minimum hold")
			}
			tt.Advance(2 * time.Millisecond)
			if client.latest().ExtraSteps != 4 {
				t.Fatal("AUTO did not advance")
			}
			choice := coreReply{OK: true, CurrentIndex: 0, Items: []coreItem{{Kind: "choice", Pending: true}}, Timing: nil}
			deliverStage(t, tt, client, choice)
			tt.Advance(5 * time.Second)
			if client.latest().ExtraSteps != 4 {
				t.Fatal("AUTO advanced pending choice")
			}
		})
	}
}

func TestPreviewAutoPlayTypingAndManualAdvance(t *testing.T) {
	a, tt, client := stageLab(t)
	a.setStageMode(true)
	tt.SetPreferences(ui.Preferences{})
	tt.Frame()
	directive := coreReply{OK: true, CurrentIndex: -1, StopLine: new(1), Timing: &coreTiming{Kind: "directive", AutoAdvance: new(0.0)}}
	deliverStage(t, tt, client, directive)
	timingClick(t, tt, "自动播放：关")
	if !a.preview.active || !a.previewAutoPlay || client.latest().ExtraSteps != 1 {
		t.Fatal("AUTO did not unfreeze")
	}
	line := coreReply{OK: true, CurrentIndex: 0, Items: []coreItem{{Kind: "line", Text: "123456789012345678901234567890123456789012345", LineNumber: 2}}, Timing: &coreTiming{Kind: "line", Reading: 2, MinimumHold: 1}}
	deliverStage(t, tt, client, line)
	if !a.preview.stage.typing {
		t.Fatal("line not typing")
	}
	tt.Advance(1020 * time.Millisecond)
	if a.preview.stage.typing || client.latest().ExtraSteps != 1 {
		t.Fatal("typing completed incorrectly", tt.Now(), a.preview.stage.now, a.preview.stage.typedAt, a.preview.stage.visible, len(a.preview.stage.runes), a.preview.stage.typing, client.latest())
	}
	tt.Advance(a.previewSession.holdSince.Add(1999 * time.Millisecond).Sub(tt.Now()))
	if client.latest().ExtraSteps != 1 {
		t.Fatal("reading hold started before typing finished")
	}
	tt.Advance(2 * time.Millisecond)
	if client.latest().ExtraSteps != 2 {
		t.Fatal("reading hold did not advance")
	}
	line.Items = append(line.Items, coreItem{Kind: "line", Text: "", LineNumber: 3})
	line.CurrentIndex = 1
	line.Timing = &coreTiming{Kind: "line", MinimumHold: 1, Reading: 10, AutoAdvance: new(2.0)}
	deliverStage(t, tt, client, line)
	tt.Advance(time.Second)
	stageClick(tt, a, a.preview.stage.frame)
	if client.latest().ExtraSteps != 3 {
		t.Fatal("manual advance did not interrupt hold")
	}
	tt.Advance(3 * time.Second)
	if client.latest().ExtraSteps != 3 {
		t.Fatal("stale timer submitted after manual advance")
	}
}

func TestPreviewAutoPlayButtonBothModes(t *testing.T) {
	a, tt, _ := stageLab(t)
	for _, stage := range []bool{false, true} {
		a.setStageMode(stage)
		tt.Frame()
		play, ok := tt.Find("播放")
		auto, ok2 := tt.Find("自动播放：关")
		if !ok || !ok2 || auto.Y-play.Y != 40 {
			t.Fatal("AUTO button position", play, auto)
		}
		timingClick(t, tt, "自动播放：关")
		if !a.preview.active || !a.previewAutoPlay || a.chrome.previewButtons[1].active.Target != 1 {
			t.Fatal("AUTO not selected or active")
		}
		timingClick(t, tt, "自动播放：开")
		if !a.preview.active || a.previewAutoPlay || a.chrome.previewButtons[1].active.Target != 0 {
			t.Fatal("disabling AUTO changed activity or selection")
		}
		timingClick(t, tt, "暂停")
	}
}

func TestPreviewLineNextOverridesAutoReading(t *testing.T) {
	for _, auto := range []bool{false, true} {
		a, tt, client := stageLab(t)
		a.previewAutoPlay = auto
		reply := coreReply{OK: true, CurrentIndex: 0, Items: []coreItem{{Kind: "line", Text: "First"}}, Timing: &coreTiming{Kind: "line", MinimumHold: 0.5, AutoAdvance: new(0.5), Reading: 10}}
		deliverStage(t, tt, client, reply)
		timingClick(t, tt, "播放")
		tt.Advance(499 * time.Millisecond)
		if client.latest().ExtraSteps != 0 {
			t.Fatal(".next advanced early")
		}
		tt.Advance(2 * time.Millisecond)
		if client.latest().ExtraSteps != 1 {
			t.Fatal(".next did not advance")
		}
		reply.Ended = true
		reply.Timing = nil
		deliverStage(t, tt, client, reply)
		tt.Advance(time.Second)
		if client.latest().ExtraSteps != 1 {
			t.Fatal("ended advanced")
		}
	}
}

func TestPreviewErrorCancelsTiming(t *testing.T) {
	a, tt, client := stageLab(t)
	reply := coreReply{OK: true, CurrentIndex: -1, StopLine: new(1), Timing: &coreTiming{Kind: "directive", AutoAdvance: new(2.0)}}
	deliverStage(t, tt, client, reply)
	timingClick(t, tt, "播放")
	tt.Advance(time.Second)
	a.preview.apply(coreReply{OK: false, Error: &coreError{Message: "error"}})
	tt.Frame()
	tt.Advance(2 * time.Second)
	if client.latest().ExtraSteps != 0 {
		t.Fatal("error advanced")
	}
}
