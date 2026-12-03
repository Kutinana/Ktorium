package editor

import (
	"time"

	"github.com/egoist/mygo/internal/rope"
	"github.com/egoist/mygo/ui"
)

const (
	typewriterFraction  = .45
	typewriterDuration  = 180 * time.Millisecond
	editorWheelDuration = 150 * time.Millisecond
	softCaretIdle       = 500 * time.Millisecond
	softCaretInterval   = 530 * time.Millisecond
	softCaretFade       = 120 * time.Millisecond
)

type scrollMotionKind uint8

const (
	scrollStationary scrollMotionKind = iota
	scrollTyping
	scrollWheel
)

type scrollMotion struct {
	kind     scrollMotionKind
	from, to float64
	start    time.Time
	duration time.Duration
}

func (ed *editor) cancelScrollMotion() {
	ed.scrollMotion = scrollMotion{}
	ed.typewriterPending = false
}

func (ed *editor) cancelTypewriter() {
	if ed.scrollMotion.kind == scrollTyping {
		ed.scrollMotion = scrollMotion{}
	}
	ed.typewriterPending = false
}

func (ed *editor) noteTyping() {
	if !ed.o.softCaret && !ed.o.typewriterScroll {
		return
	}
	if ed.o.softCaret {
		ed.typingAgain = true
		ed.blinkAgain = true
	}
	if ed.o.typewriterScroll && !ed.o.fitContent && ed.o.sharedScroll == nil && ed.scrollMotion.kind != scrollWheel {
		ed.typewriterPending = true
		ed.reveal = revealNone
	}
	ed.services.Invalidate()
}

func (ed *editor) glideWheel(d float64, now time.Time) bool {
	at := ed.scrollY
	g := &ed.scrollMotion
	if g.kind == scrollWheel {
		if (g.to-at)*d > 0 {
			at = g.to
		} else {
			*g = scrollMotion{}
		}
	}
	to := max(min(0, ed.scrollY), min(at+d, ed.scrollMax()))
	if to == at {
		return g.kind == scrollWheel
	}
	*g = scrollMotion{scrollWheel, ed.scrollY, to, now, editorWheelDuration}
	ed.reveal = revealNone
	return true
}

// stepScroll is run before building the replacement elements so the elements
// and glyphs are always drawn at the same offset.
func (ed *editor) stepScroll(c *ui.Context) {
	if ed.holdCaret {
		ed.cancelScrollMotion()
		return
	}
	if !ed.o.typewriterScroll {
		ed.cancelTypewriter()
	}
	g := &ed.scrollMotion
	if ed.typewriterPending && ed.viewH > 0 {
		ed.typewriterPending = false
		if cr, ok := ed.caretRect(ed.primary().head); ok {
			// A temporary inset lets even the first line reach the guide.
			guide := float64(ed.viewH)*typewriterFraction + float64(ed.o.typewriterOffset)
			to := min(ed.scrollMax(), float64(cr.Y)-guide)
			if g.kind != scrollTyping || to != g.to {
				*g = scrollMotion{scrollTyping, ed.scrollY, to, c.Now(), typewriterDuration}
			}
		}
	}
	if g.kind == scrollStationary {
		return
	}
	fraction := float32(c.Now().Sub(g.start)) / float32(g.duration)
	if c.Preferences().ReduceMotion {
		fraction = 1
	}
	top := min(0, ed.scrollY)
	if g.kind == scrollTyping {
		top = min(top, g.to)
	}
	if fraction >= 1 || g.from == g.to {
		ed.setScrollWithTop(g.to, top)
		*g = scrollMotion{}
		return
	}
	progress := float64(ui.EaseOut(max(0, fraction)))
	ed.setScrollWithTop(g.from+(g.to-g.from)*progress, top)
	c.AnimationFrame()
}

func (ed *editor) softCaretFrame(p *ui.Painter) float32 {
	if ed.gesture.active || ed.markedActive {
		return 1
	}
	start := ed.blinkStart
	if ready := ed.typedAt.Add(softCaretIdle); ready.After(start) {
		start = ready
	}
	elapsed := p.Now().Sub(start)
	if elapsed < softCaretInterval {
		p.After(softCaretInterval - elapsed)
		return 1
	}
	phase := elapsed / softCaretInterval
	part := elapsed % softCaretInterval
	if part >= softCaretFade {
		p.After(softCaretInterval - part)
		if phase%2 == 0 {
			return 1
		}
		return 0
	}
	p.AnimationFrame()
	t := float32(part) / float32(softCaretFade)
	opacity := t * t * (3 - 2*t)
	if phase%2 == 1 {
		return 1 - opacity
	}
	return opacity
}

// keepPreeditLayouts reuses unaffected rows while a native input method
// replaces its marked string. In this common path only one
// line changes. Subsequent lines keep their wraps even when their Y
// coordinates move to leave room for the new composition rows.
func (v *view) keepPreeditLayouts(changes [][]change, next rope.Text, version uint64) bool {
	if !v.preeditEdit || len(changes) != 1 || len(changes[0]) != 1 {
		return false
	}
	if v.hl != nil {
		h, ok := v.hl.(interface{ StablePreedit() bool })
		if !ok || !h.StablePreedit() {
			return false
		}
	}
	c := changes[0][0]
	line := c.oldLine
	if c.oldEndLine != line || c.newLine != line || c.newEndLine != line {
		return false
	}
	start, end := v.text.LineStart(line), v.text.LineEnd(line)
	for _, r := range v.replsIn(start, end) {
		if r.Start < start || r.End > end {
			return false
		}
	}
	delta := c.newEnd - c.oldEnd
	v.lines.moveAfterPreedit(line, delta)
	for _, child := range v.styleViews {
		if child.buf == v.buf && child.version == v.version && child.hl == v.hl {
			child.lines.moveAfterPreedit(line, delta)
			child.text, child.version = next, version
		}
	}
	return true
}

func (cache *lineCache) moveAfterPreedit(line, delta int) {
	delete(cache.m, line)
	for i, layout := range cache.m {
		if i <= line {
			continue
		}
		layout.start += delta
		for j := range layout.reps {
			layout.reps[j].Start += delta
			layout.reps[j].End += delta
		}
	}
}
