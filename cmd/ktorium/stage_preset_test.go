package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"ktorium/internal/stage"
)

func TestStageD26SpeakerAndUIMotion(t *testing.T) {
	now := time.Unix(10, 0)
	s := stageView{now: now, frame: ui.Rect{W: 1024, H: 576}}
	s.target.Portraits[0] = stage.Portrait{ID: "face", Speaker: "actor", Placement: stage.Placement{Scale: 100}, Opacity: .8}
	s.expressions[0] = "face"
	s.target.Animations = []stage.Animation{
		{Target: "left", Name: "fade", Entering: true, From: .2, To: .8, Seconds: 1, Easing: "linear"},
		{Target: "ui", Name: "slide", Entering: true, Direction: "bottom", Seconds: 1, Easing: "linear"},
	}
	s.beginPresets(stageScenery{}, now, true)
	s.updatePictures(now, false, false, false, 1)
	s.updateVisuals(now, false)
	if s.portraitFrame(0).Opacity != .2 || s.dialogueFrame().Y != .12 || s.layers[1].sprites[0].progress(s.now) != 1 {
		t.Fatal("did not start on the preset's initial frame")
	}
	s.now = now.Add(500 * time.Millisecond)
	s.target.Animations = nil
	s.beginPresets(s.target.Scenery, s.now, true)
	if s.portraitFrame(0).Opacity != .5 || s.dialogueFrame().Y != .06 {
		t.Fatal("first dialogue interrupted the directive")
	}
	s.finishEffects()
	if s.portraitFrame(0).Opacity != .8 || s.dialogueFrame().Y != 0 {
		t.Fatal("skip did not settle")
	}
	before := s.target.Scenery
	s.target.Portraits[0] = stage.Portrait{}
	s.expressions[0] = ""
	s.target.Animations = []stage.Animation{{Target: "left", Name: "slide", Direction: "left", Seconds: 1, Easing: "linear"}}
	s.beginPresets(before, s.now, true)
	s.now = s.now.Add(500 * time.Millisecond)
	s.updatePictures(s.now, false, false, false, 1)
	if len(s.layers[1].sprites) != 1 || s.portraitFrame(0).X != -.06 {
		t.Fatal("exit clipped early")
	}
	s.updatePictures(s.now, true, false, false, 1)
	if len(s.layers[1].sprites) != 0 {
		t.Fatal("reduced motion did not hide exiting portrait")
	}
}
