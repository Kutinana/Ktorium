package main

import (
	"time"

	"ktorium/internal/stage"
)

// Keep a live transition separate from the deterministic end state. A Main
// directive can advance into dialogue before its images have even decoded.
type stagePreset struct {
	animation stage.Animation
	start     time.Time
}

func (p stagePreset) sample(now time.Time) (stage.AnimationFrame, bool) {
	a := p.animation
	if a.Seconds > 0 {
		t := now.Sub(p.start).Seconds() / a.Seconds
		if t < 1 {
			return a.Sample(t), true
		}
	}
	return stage.AnimationFrame{Scale: 1, Opacity: 1}, false
}

func (s *stageView) beginPresets(previous stageScenery, now time.Time, animate bool) {
	if !animate {
		s.portraitPresets = [3]stagePreset{}
		s.dialoguePreset = stagePreset{}
		return
	}
	if previous.UIHidden != s.target.UIHidden || previous.UIScale != s.target.UIScale || previous.UIOpacity != s.target.UIOpacity {
		s.dialoguePreset = stagePreset{}
	}
	for i, p := range previous.Portraits {
		next := s.target.Portraits[i]
		if p.Speaker != next.Speaker || p.ID != next.ID {
			s.portraitPresets[i] = stagePreset{}
		}
	}
	for _, a := range s.target.Animations {
		current := stagePreset{animation: a, start: now}
		if a.Target == "ui" {
			s.dialoguePreset = current
			continue
		}
		for i := range s.portraitPresets {
			if stage.SideName(i) == a.Target {
				s.portraitPresets[i] = current
			}
		}
	}
}

func (s *stageView) portraitFrame(side int) stage.AnimationFrame {
	pose := stage.AnimationFrame{Scale: 1, Opacity: 1}
	if s.beforeMidpoint {
		return pose
	}
	p := s.target.Portraits[side]
	if p.Speaker != "" {
		pose.Opacity = p.Opacity
	}
	if f, moving := s.portraitPresets[side].sample(s.now); moving {
		if s.portraitPresets[side].animation.Name != "fade" {
			f.Opacity = pose.Opacity
		}
		return f
	}
	return pose
}

func (s *stageView) dialogueFrame() stage.AnimationFrame {
	scale := s.target.UIScale
	if scale == 0 {
		scale = 1
	}
	if f, moving := s.dialoguePreset.sample(s.now); moving {
		f.Scale *= scale
		return f
	}
	return stage.AnimationFrame{Scale: scale, Opacity: float64(s.visuals.dialogue.value(s.now, stageMix))}
}

func dialogueOpacity(scene stageScenery) float32 {
	if scene.UIHidden {
		return 0
	}
	if scene.UIScale == 0 {
		return 1
	}
	return float32(scene.UIOpacity)
}
