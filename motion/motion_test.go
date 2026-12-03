package motion

import (
	"math"
	"testing"
	"time"
)

func TestSpringConverges(t *testing.T) {
	frame := time.Second / 60
	s := Spring{Target: 250}
	for range 60 {
		before := s.Value
		moving := s.Step(frame, Layout, false)
		if s.Value < before || s.Value > s.Target {
			t.Fatalf("critically damped spring overshot or reversed: %+v", s)
		}
		if !moving {
			if s.Value != s.Target || s.Velocity != 0 {
				t.Fatalf("spring did not land on the target: %+v", s)
			}
			return
		}
	}
	t.Fatalf("spring did not converge: %+v", s)
}

func TestSpringStopThresholds(t *testing.T) {
	for _, tt := range []struct {
		name                string
		displacement, speed float64
		opacity, moving     bool
	}{
		{"pixels below both", 0.249, 7.99, false, false},
		{"pixel threshold", -0.25, 0, false, true},
		{"velocity threshold", 0, -8, false, true},
		{"opacity below both", 0.00249, 0.0799, true, false},
		{"opacity threshold", 0.0025, 0, true, true},
		{"opacity velocity threshold", 0, 0.08, true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := Spring{Value: tt.displacement, Velocity: tt.speed}
			if moving := s.Step(0, Control, tt.opacity); moving != tt.moving {
				t.Fatalf("moving = %t, want %t", moving, tt.moving)
			}
			if !tt.moving && (s.Value != s.Target || s.Velocity != 0) {
				t.Fatalf("threshold did not snap: %+v", s)
			}
		})
	}
}

func TestSpringRetargetPreservesVelocity(t *testing.T) {
	s := Spring{Target: 100}
	s.Step(20*time.Millisecond, Caret, false)
	start, velocity := s.Value, s.Velocity
	s.Target = -100
	if velocity <= 0 {
		t.Fatalf("spring did not start moving forward: %+v", s)
	}
	s.Step(time.Microsecond, Caret, false)
	// A target behind the current position must still move forward at first.
	requireNear(t, (s.Value-start)/time.Microsecond.Seconds(), velocity, 0.5)
	for range 60 {
		s.Step(time.Second/60, Caret, false)
	}
	if s.Value != -100 || s.Velocity != 0 {
		t.Fatalf("spring did not reach new target: %+v", s)
	}
}

func TestViewportRetargetPreservesVelocity(t *testing.T) {
	var v Viewport
	v.Retarget(480)
	v.Step(110 * time.Millisecond)
	start, velocity := v.Value, v.Velocity
	v.Retarget(-80)
	if !v.Active() || v.Value != start || v.Velocity != velocity || velocity <= 0 {
		t.Fatalf("retarget changed the displayed position or velocity: %+v", v)
	}
	v.Step(time.Microsecond)
	requireNear(t, (v.Value-start)/time.Microsecond.Seconds(), velocity, 0.1)
}

func TestViewportDurationLimit(t *testing.T) {
	var v Viewport
	// An unusually large motion is still far from its target at the limit.
	const target = 1e9
	v.Retarget(target)
	if !v.Step(ViewportLimit-time.Millisecond) || v.Value == target {
		t.Fatalf("viewport slide stopped early: %+v", v)
	}
	v.Retarget(target) // An unchanged target must not restart the slide.
	if v.Step(time.Millisecond) || v.Active() || v.Value != target || v.Velocity != 0 {
		t.Fatalf("viewport slide did not stop at %s: %+v", ViewportLimit, v)
	}
}

func TestWheelAccumulationAndReverse(t *testing.T) {
	var w Wheel
	w.Add(60)
	first := w.Step(WheelDecay)
	requireNear(t, first, 60*(1-math.Exp(-1)), 1e-10)
	w.Add(30)
	second := w.Step(WheelDecay)
	requireNear(t, second, (90-first)*(1-math.Exp(-1)), 1e-10)
	w.Add(-20)
	third := w.Step(WheelDecay)
	requireNear(t, third, -20*(1-math.Exp(-1)), 1e-10)
	for range 60 {
		third += w.Step(time.Second / 60)
	}
	requireNear(t, third, -20, 1e-10)
	if w.Active() || w.Step(WheelDecay) != 0 {
		t.Fatal("wheel remained active after it exhausted the remaining distance")
	}
}

func TestEdgePullAndReturn(t *testing.T) {
	if Band(240) != 120 || Band(800) != 280 {
		t.Fatal("edge band did not honor its percentage and minimum")
	}
	band := Band(800)
	first := Pull(0, 50, band, false)
	second := Pull(first, 50, band, false)
	if first <= 0 || second-first >= first {
		t.Fatalf("edge did not resist increasingly: %g then %g", first, second)
	}
	requireNear(t, second, Pull(0, 100, band, false), 1e-12)
	requireNear(t, Pull(0, -100, band, false), -second, 1e-12)
	requireNear(t, Pull(0, 1e-6, band, false)/1e-6, 0.6, 1e-6)
	requireNear(t, Pull(0, 1e-6, band, true)/1e-6, 0.8, 1e-6)
	requireNear(t, Pull(0, 1e6, band, true), band*0.35, 1e-10)

	edge := Spring{Value: second}
	for range 90 {
		before := edge.Value
		edge.Step(time.Second/60, EdgeReturn, false)
		if edge.Value < 0 || edge.Value > before {
			t.Fatalf("edge return overshot or changed direction: %+v", edge)
		}
	}
	if edge.Value != 0 || edge.Velocity != 0 {
		t.Fatalf("edge return did not land at 0: %+v", edge)
	}
}

func TestCaretBreathingAndFade(t *testing.T) {
	for _, tt := range []struct {
		at   time.Duration
		want float64
	}{
		{0, 1},
		{BreathHold - time.Millisecond, 1},
		{BreathHold, 1},
		{BreathHold + BreathPeriod/4, 0.5},
		{BreathHold + BreathPeriod/2, 0},
		{BreathHold + 3*BreathPeriod/4, 0.5},
		{BreathHold + BreathPeriod, 1},
		{BreathHold + 5*BreathPeriod/2, 0},
	} {
		requireNear(t, Breath(tt.at), tt.want, 1e-12)
	}
	requireNear(t, EaseOut(SelectionFade/2, SelectionFade), 0.875, 1e-12)
	requireNear(t, EaseOut(SelectionFade, SelectionFade), 1, 0)
	requireNear(t, EaseOut(0, SelectionFade), 0, 0)
}

func requireNear(t *testing.T, got, want, tolerance float64) {
	t.Helper()
	if math.IsNaN(got) || math.Abs(got-want) > tolerance {
		t.Fatalf("got %g, want %g (tolerance %g)", got, want, tolerance)
	}
}
