package stage

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"ktorium/internal/preview"
)

type Cue struct {
	Name, Arguments string
	Class           TagClass
}

func (c Cue) Label() string {
	if c.Arguments == "" {
		return c.Name
	}
	return c.Name + "(" + c.Arguments + ")"
}

func cueOf(e preview.Event, class TagClass) Cue {
	values := make([]string, 0, len(e.Positional)+len(e.Named))
	valueText := func(value any) string {
		if s, ok := value.(string); ok {
			return s
		}
		data, _ := json.Marshal(value)
		return string(data)
	}
	for _, value := range e.Positional {
		values = append(values, valueText(value))
	}
	var keys []string
	for key := range e.Named {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		values = append(values, key+"="+valueText(e.Named[key]))
	}
	return Cue{Name: e.Name, Arguments: strings.Join(values, ", "), Class: class}
}

const (
	CueLimit   = 3
	CueFadeIn  = 150 * time.Millisecond
	CueHold    = 2200 * time.Millisecond
	CueFadeOut = 300 * time.Millisecond
)

type CueState struct {
	Items    []Cue
	Expanded bool
	beat     CueBeat
	start    time.Time
	active   bool
}

type CueBeat struct {
	Index, Line, Event int
}

func (s *CueState) Set(beat CueBeat, items []Cue, active bool, now time.Time) {
	changed := s.beat != beat || len(s.Items) != len(items)
	for i, item := range items {
		if i < len(s.Items) && (s.Items[i].Name != item.Name || s.Items[i].Arguments != item.Arguments) {
			changed = true
		}
	}
	if changed || s.active != active {
		s.start, s.Expanded = now, false
	}
	s.beat, s.active = beat, active
	s.Items = append(s.Items[:0], items...)
}

func (s *CueState) Folded() ([]Cue, int) {
	return s.Items[:min(len(s.Items), CueLimit)], max(0, len(s.Items)-CueLimit)
}

// Presentation returns opacity, whether to repaint immediately, and the wait
// until the next change when opacity is currently steady.
func (s *CueState) Presentation(now time.Time, reduced bool) (float32, bool, time.Duration) {
	if len(s.Items) == 0 {
		return 0, false, 0
	}
	if !s.active {
		return 1, false, 0
	}
	elapsed := max(0, now.Sub(s.start))
	if reduced {
		if elapsed < CueHold {
			return 1, false, CueHold - elapsed
		}
		return 0, false, 0
	}
	switch {
	case elapsed < CueFadeIn:
		return float32(elapsed) / float32(CueFadeIn), true, 0
	case elapsed < CueHold:
		return 1, false, CueHold - elapsed
	case elapsed < CueHold+CueFadeOut:
		return 1 - float32(elapsed-CueHold)/float32(CueFadeOut), true, 0
	default:
		return 0, false, 0
	}
}
