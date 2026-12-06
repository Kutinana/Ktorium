package main

import (
	"time"

	"github.com/egoist/mygo/ui"
	"ktory-lab/motion"
)

type panelScroll struct {
	viewport   motion.Viewport
	wheel      motion.Wheel
	edge       motion.Spring
	holdEdge   time.Time
	limit      float64
	height     float32
	reduced    bool
	clampEdges bool
}

func (s *panelScroll) reset() {
	s.viewport.Snap(0)
	s.wheel.Reset()
	s.edge.Snap(0)
	s.holdEdge = time.Time{}
}

func (s *panelScroll) input(ev ui.InputEvent) bool {
	if ev.Kind != ui.InputScroll || s.limit == 0 || ev.DY == 0 {
		return false
	}
	s.viewport.Snap(s.viewport.Value)
	if ev.Precise || s.reduced {
		s.wheel.Reset()
		s.apply(float64(ev.DY), false)
		s.holdEdge = ev.Time.Add(60 * time.Millisecond)
	} else {
		s.wheel.Add(float64(ev.DY))
	}
	return true
}

func (s *panelScroll) apply(delta float64, wheel bool) {
	band := motion.Band(float64(s.height))
	if edge := s.edge.Value; edge*delta < 0 {
		pulled := motion.Pull(edge, delta, band, wheel)
		s.edge.Snap(pulled)
		delta -= pulled - edge
	}
	want := s.viewport.Value + delta
	value := min(max(0, want), s.limit)
	s.viewport.Snap(value)
	if want != value {
		if s.clampEdges {
			s.wheel.Reset()
		} else if !s.reduced {
			s.edge.Snap(motion.Pull(s.edge.Value, want-value, band, wheel))
		}
	}
}

func (s *panelScroll) update(c *ui.Context, now time.Time, dt time.Duration, reduced bool) {
	s.reduced = reduced
	if reduced {
		s.edge.Snap(0)
		s.viewport.Step(motion.ViewportLimit)
		if s.wheel.Active() {
			s.apply(s.wheel.Finish(), false)
		}
	}
	moving := s.viewport.Step(dt)
	if value := s.viewport.Value; value < 0 || value > s.limit {
		s.viewport.Snap(min(s.limit, max(0, value)))
		moving = false
	}
	if s.wheel.Active() {
		s.apply(s.wheel.Step(dt), true)
		moving = moving || s.wheel.Active()
	}
	if s.edge.Value != 0 && !s.wheel.Active() {
		if now.Before(s.holdEdge) {
			c.After(s.holdEdge.Sub(now))
		} else {
			moving = step(&s.edge, 0, dt, motion.EdgeReturn, false, reduced) || moving
		}
	}
	if moving {
		c.AnimationFrame()
	}
}
