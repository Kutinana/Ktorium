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
		stepBack, ok1 := tt.Find("回退一步")
		restart, ok2 := tt.Find("从头播放")
		auto, ok3 := tt.Find("自动播放：关")
		if !ok || !ok1 || !ok2 || !ok3 || stepBack.Y-play.Y != 40 || restart.Y-stepBack.Y != 40 || auto.Y-restart.Y != 40 {
			t.Fatal("preview button positions", play, stepBack, restart, auto)
		}
		timingClick(t, tt, "自动播放：关")
		if !a.preview.active || !a.previewAutoPlay || a.chrome.previewButtons[3].active.Target != 1 {
			t.Fatal("AUTO not selected or active")
		}
		timingClick(t, tt, "自动播放：开")
		if !a.preview.active || a.previewAutoPlay || a.chrome.previewButtons[3].active.Target != 0 {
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

func TestPreviewBackgroundDirectiveTiming(t *testing.T) {
	for _, stage := range []bool{false, true} {
		for _, tc := range []struct {
			name            string
			auto            float64
			wait            time.Duration
			replay, reduced bool
		}{
			{"arrival", 0, 1200 * time.Millisecond, false, false},
			{"longer wait", 2, 2 * time.Second, false, false},
			{"play from frozen", 0, 1200 * time.Millisecond, true, false},
			{"reduced motion", 0, 0, true, true},
		} {
			mode := "text"
			if stage {
				mode = "stage"
			}
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				a, tt, client := stageLab(t)
				a.setStageMode(stage)
				tt.SetPreferences(ui.Preferences{ReduceMotion: tc.reduced})
				tt.Frame()
				base := client.latest()
				if !tc.replay {
					timingClick(t, tt, "播放")
					a.applyPreviewAction(previewAction{advance: true}, tt.Now())
					base = client.latest()
				}
				r := stageJSON(t, `{"ok":true,"currentIndex":-1,"stopLine":2,"stage":{"events":[
					{"beat":0,"kind":"directive","name":"bg","positionalArgs":["old"],"afterItem":-1,"reached":true},
					{"beat":1,"kind":"directive","name":"bg","positionalArgs":["x"],"namedArgs":{"transition":"black","seconds":1.2},"afterItem":-1,"reached":true,"atCurrent":true}]}}`)
				r.Timing = &coreTiming{Kind: "directive", MinimumHold: tc.auto, AutoAdvance: &tc.auto}
				deliverStage(t, tt, client, r)
				if tc.replay {
					tt.Advance(3 * time.Second)
					if client.latest() != base {
						t.Fatal("frozen beat advanced")
					}
					timingClick(t, tt, "播放")
				}
				if tc.wait > 0 {
					start := a.preview.backgroundAt
					if stage && a.preview.stage.layers[0].target.id != "old" {
						t.Fatal("the previous background did not appear at the start of the transition")
					}
					if stage && tc.name == "arrival" {
						tt.Advance(300 * time.Millisecond)
						a.setStageMode(false)
						tt.Frame()
						a.setStageMode(true)
						tt.Frame()
						if a.preview.stage.backgroundAt != start || a.preview.stage.backgroundProgress < .24 {
							t.Fatal("switching modes restarted the transition")
						}
					}
					deadline := start.Add(tc.wait)
					tt.Advance(deadline.Add(-time.Millisecond).Sub(tt.Now()))
					tt.Frame()
					if client.latest() != base {
						t.Fatal("continued before the transition or wait finished", client.latest())
					}
					tt.Advance(time.Millisecond)
					tt.Frame()
				}
				if client.latest().ExtraSteps != base.ExtraSteps+1 {
					t.Fatal("did not continue at the deadline", client.latest())
				}
			})
		}
	}
}

func TestPreviewInlineBackgroundDoesNotDelayNext(t *testing.T) {
	a, tt, client := stageLab(t)
	a.setStageMode(true)
	tt.SetPreferences(ui.Preferences{})
	tt.Frame()
	r := stageJSON(t, `{"ok":true,"currentIndex":0,"items":[{"kind":"line","text":"First"}],
		"timing":{"kind":"line","autoAdvance":0.1},"stage":{"events":[
		{"beat":0,"kind":"line","name":"bg","positionalArgs":["x",1.2],"namedArgs":{"transition":"black"},
		 "itemIndex":0,"afterItem":-1,"reached":true,"atCurrent":true}]}}`)
	deliverStage(t, tt, client, r)
	timingClick(t, tt, "播放")
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if client.latest().ExtraSteps != 1 || a.preview.stage.layers[0].target.id != "x" || !a.preview.stage.backgroundAt.IsZero() {
		t.Fatal("inline transition delayed or outlasted the advance", client.latest(), a.preview.stage.layers[0])
	}
}
