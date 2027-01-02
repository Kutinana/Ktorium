package main

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"ktorium/internal/stage"
)

type stageTween[T comparable] struct {
	from, target T
	at           time.Time
	seconds      float64
}

func (t stageTween[T]) progress(now time.Time) float32 {
	if t.seconds <= 0 {
		return 1
	}
	return float32(min(1, max(0, now.Sub(t.at).Seconds()/t.seconds)))
}

func (t stageTween[T]) value(now time.Time, mix func(T, T, float32) T) T {
	if p := t.progress(now); p < 1 {
		return mix(t.from, t.target, smoothstep(p))
	}
	return t.target
}

func (t *stageTween[T]) update(now time.Time, goal T, seconds float64, snap bool, mix func(T, T, float32) T) bool {
	if snap {
		*t = stageTween[T]{target: goal}
	} else if t.target != goal {
		from := t.value(now, mix)
		*t = stageTween[T]{from, goal, now, seconds}
	}
	return t.progress(now) < 1
}

type stageOverlay struct {
	r, g, b, alpha float32
}

func overlayOf(v stage.Overlay) stageOverlay {
	return stageOverlay{float32(uint8(v.Color >> 16)), float32(uint8(v.Color >> 8)), float32(uint8(v.Color)), float32(v.Opacity)}
}

func (v stageOverlay) ink() ui.Color {
	return ui.RGB(uint8(v.r), uint8(v.g), uint8(v.b)).Alpha(v.alpha)
}

func stageMix(a, b, t float32) float32 { return a + (b-a)*t }

func mixStageOverlay(a, b stageOverlay, t float32) stageOverlay {
	if a.alpha == 0 {
		a.r, a.g, a.b = b.r, b.g, b.b
	}
	if b.alpha == 0 {
		b.r, b.g, b.b = a.r, a.g, a.b
	}
	return stageOverlay{
		stageMix(a.r, b.r, t), stageMix(a.g, b.g, t), stageMix(a.b, b.b, t),
		stageMix(a.alpha, b.alpha, t),
	}
}

func mixStageCamera(a, b stagePlacement, t float32) stagePlacement {
	p := float64(t)
	return stagePlacement{X: a.X + (b.X-a.X)*p, Y: a.Y + (b.Y-a.Y)*p, Scale: a.Scale + (b.Scale-a.Scale)*p}
}

type stageVisuals struct {
	tint, mask stageTween[stageOverlay]
	camera     stageTween[stagePlacement]
	dialogue   stageTween[float32]
	ready      bool
}

func (v *stageVisuals) snap(s stage.Scenery) {
	opacity := dialogueOpacity(s)
	*v = stageVisuals{
		tint:     stageTween[stageOverlay]{target: overlayOf(s.Tint)},
		mask:     stageTween[stageOverlay]{target: overlayOf(s.Mask)},
		camera:   stageTween[stagePlacement]{target: s.Camera},
		dialogue: stageTween[float32]{target: opacity},
		ready:    true,
	}
}

func (s *stageView) updateVisuals(now time.Time, snap bool) bool {
	v, t := &s.visuals, s.target
	if snap || s.snapVisuals {
		s.dialoguePreset = stagePreset{}
	}
	snap = snap || !v.ready || s.snapVisuals
	v.ready = true
	camera := t.Camera
	if camera.Scale == 0 {
		camera = stagePlacement{X: 50, Y: 50, Scale: 100}
	}
	opacity := dialogueOpacity(t.Scenery)
	tint := v.tint.update(now, overlayOf(t.Tint), t.Tint.Seconds, snap, mixStageOverlay)
	mask := v.mask.update(now, overlayOf(t.Mask), t.Mask.Seconds, snap, mixStageOverlay)
	zoom := v.camera.update(now, camera, t.CameraSeconds, snap, mixStageCamera)
	_, running := s.dialoguePreset.sample(now)
	dialogue := v.dialogue.update(now, opacity, t.UISeconds, snap || s.dialoguePreset.animation.Name != "", stageMix)
	if !running {
		s.dialoguePreset = stagePreset{}
	}
	return tint || mask || zoom || dialogue || running
}

func stagePortraitMotion(motion string, progress float64, height float32) (x, y, scale float32) {
	t := min(1, max(0, progress))
	switch motion {
	case "hop":
		return 0, -.04 * height * float32(math.Sin(math.Pi*t)), 1
	case "nod":
		return 0, .03 * height * float32(math.Sin(math.Pi*t)), 1
	case "shiver":
		return .008 * height * float32(math.Sin(12*math.Pi*t)*(1-t)), 0, 1
	case "flinch":
		recoil := float32(math.Sin(math.Pi * math.Sqrt(t)))
		return 0, -.012 * height * recoil, 1 - .035*recoil
	}
	return 0, 0, 1
}

type stageCG struct {
	current, previous stagePicture
	progress          float32
	transition        string
}

func stageCurtain(transition string) bool { return transition == "black" || transition == "white" }

func stageCurtainInk(transition string) ui.Color {
	if transition == "white" {
		return ui.RGB(255, 255, 255)
	}
	return ui.RGB(0, 0, 0)
}

func (s *stageView) finishEffects() {
	s.snapVisuals = true
	s.portraitPresets = [3]stagePreset{}
	s.pulses = nil
	s.updateVisuals(s.now, true)
}
