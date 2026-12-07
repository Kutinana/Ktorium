// Package motion implements the manuscript's frame-rate-independent motion.
// Callers supply elapsed frame time and decide when to request another frame.
package motion

import (
	"math"
	"time"
)

const (
	Press            = 90 * time.Millisecond
	Control          = 200 * time.Millisecond
	Layout           = 280 * time.Millisecond
	Caret            = 105 * time.Millisecond
	Selection        = 120 * time.Millisecond
	SelectionFade    = 160 * time.Millisecond
	EdgeReturn       = 550 * time.Millisecond
	WheelDecay       = 100 * time.Millisecond
	ViewportLimit    = 975 * time.Millisecond
	ManualGrace      = 650 * time.Millisecond
	BreathHold       = 450 * time.Millisecond
	BreathPeriod     = 1200 * time.Millisecond
	BreathFrame      = time.Second / 30
	PlaceholderDelay = 600 * time.Millisecond
	SuggestionIn     = 65 * time.Millisecond
	SuggestionOut    = 140 * time.Millisecond
)

const viewportDecay = 7 * math.Ln2 / 0.650

// Spring follows a target with critical damping. Set Target directly to
// retarget without losing velocity.
type Spring struct {
	Value, Velocity, Target float64
}

func (s *Spring) Snap(value float64) {
	*s = Spring{Value: value, Target: value}
}

// Step advances the spring and reports whether it still needs frames.
// Opacity springs use the same equations with scaled stopping thresholds.
func (s *Spring) Step(dt, period time.Duration, opacity bool) bool {
	if dt > 0 && period > 0 {
		displacement := s.Value - s.Target
		frequency := 2 * math.Pi / period.Seconds()
		travel := (frequency*displacement + s.Velocity) * dt.Seconds()
		decay := math.Exp(-frequency * dt.Seconds())
		s.Value = s.Target + (displacement+travel)*decay
		s.Velocity = (s.Velocity - frequency*travel) * decay
	}
	distance, speed := 0.25, 8.0
	if opacity {
		distance /= 100
		speed /= 100
	}
	if period <= 0 || (math.Abs(s.Value-s.Target) < distance && math.Abs(s.Velocity) < speed) {
		s.Snap(s.Target)
		return false
	}
	return true
}

// Viewport is the bounded-time slide used for programmatic scrolling.
// Value and Velocity describe the currently displayed position.
type Viewport struct {
	Value, Velocity float64
	target          float64
	difference      float64
	coefficient     float64
	elapsed         time.Duration
	active          bool
}

// ViewportState exposes the analytic segment for recording/auditing motion.
type ViewportState struct {
	Value, Velocity, Target, Lead, Carry, Seconds float64
	Active                                        bool
}

func (v *Viewport) State() ViewportState {
	return ViewportState{v.Value, v.Velocity, v.target, v.difference, v.coefficient, v.elapsed.Seconds(), v.active}
}

func (v *Viewport) Snap(value float64) {
	*v = Viewport{Value: value, target: value}
}

func (v *Viewport) Retarget(target float64) {
	if target == v.target && v.active {
		return
	}
	if target == v.Value && v.Velocity == 0 {
		v.Snap(target)
		return
	}
	v.target = target
	v.difference = v.Value - target
	// The derivative at t=0 is coefficient - decay*displacement. From rest
	// the slide rises at once and lands softly (pure exponential, as in
	// Incipit's Glide); a slide in flight hands over its current speed.
	v.coefficient = 0
	if v.active {
		v.coefficient = v.Velocity + viewportDecay*v.difference
	}
	v.elapsed = 0
	v.active = true
}

func (v *Viewport) Active() bool {
	return v.active
}

func (v *Viewport) Step(dt time.Duration) bool {
	if !v.active || dt <= 0 {
		return v.active
	}
	if dt >= ViewportLimit-v.elapsed {
		v.Snap(v.target)
		return false
	}
	v.elapsed += dt
	seconds := v.elapsed.Seconds()
	displacement := v.difference + v.coefficient*seconds
	decay := math.Exp(-viewportDecay * seconds)
	v.Value = v.target + displacement*decay
	v.Velocity = (v.coefficient - viewportDecay*displacement) * decay
	if math.Abs(v.Value-v.target) < 0.25 && math.Abs(v.Velocity) < 8 {
		v.Snap(v.target)
	}
	return v.active
}

// Wheel stores the signed distance from the current scroll position to the
// wheel's destination. It leaves clamping and overscroll to the view.
type Wheel struct {
	remaining float64
}

func (w *Wheel) Add(delta float64) {
	if (delta < 0 && w.remaining > 0) || (delta > 0 && w.remaining < 0) {
		w.remaining = 0
	}
	w.remaining += delta
}

func (w *Wheel) Reset() {
	w.remaining = 0
}

// Finish returns the queued distance when reduced motion takes effect.
func (w *Wheel) Finish() float64 {
	distance := w.remaining
	w.Reset()
	return distance
}

func (w *Wheel) Active() bool {
	return w.remaining != 0
}

// Step returns the displacement during this frame.
func (w *Wheel) Step(dt time.Duration) float64 {
	if dt <= 0 {
		return 0
	}
	before := w.remaining
	w.remaining *= math.Exp(-float64(dt) / float64(WheelDecay))
	if math.Abs(w.remaining) < 0.25 {
		w.Reset()
	}
	return before - w.remaining
}

// Band is the maximum distance the paper can be pulled outside the viewport.
func Band(height float64) float64 {
	return max(120, height*0.35)
}

// Pull adjusts the overscroll by the part of a scroll delta beyond an edge.
// It returns the signed total overscroll. Inward deltas may relax the pull
// back to zero. The caller handles any in-bounds remainder.
func Pull(overscroll, delta, band float64, wheel bool) float64 {
	if band <= 0 {
		return 0
	}
	if delta == 0 {
		return overscroll
	}
	if overscroll*delta < 0 {
		remaining := max(0, math.Abs(overscroll)-math.Abs(delta))
		return math.Copysign(remaining, overscroll)
	}
	resistance := 0.4
	if wheel {
		band *= 0.35
		resistance *= 0.5
	}
	distance := math.Abs(overscroll)
	if distance >= band {
		return overscroll
	}
	// Integrate a gain that falls linearly as the pull approaches the limit.
	// Splitting the same input distance across frames gives the same result.
	gain := 1 - resistance
	advance := (band - distance) * -math.Expm1(-gain*math.Abs(delta)/band)
	return math.Copysign(distance+advance, delta)
}

func Breath(elapsed time.Duration) float64 {
	if elapsed <= BreathHold {
		return 1
	}
	phase := (elapsed - BreathHold) % BreathPeriod
	return 0.5 + 0.5*math.Cos(2*math.Pi*float64(phase)/float64(BreathPeriod))
}
