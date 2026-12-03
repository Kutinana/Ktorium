package editor

import (
	"slices"
	"sort"
)

// LinePresentation changes geometry and painting without shaping a different
// font. Collapse clips the line and its spacing from full height (0) to
// hidden (1). Fade runs from solid (0) to transparent (1).
type LinePresentation struct {
	Line                       int
	SpaceAfter, Collapse, Fade float32
}

// SetLinePresentation applies presentation values in line order. Supply at
// most one per line. As with LineBackgrounds, line numbers are positional.
func (st *State) SetLinePresentation(lines []LinePresentation) {
	st.ensure()
	h := &st.ed.view.heights
	if !slices.Equal(h.presentation, lines) {
		h.presentation = append(h.presentation[:0], lines...)
		h.dirty = true
	}
}

func (h *heights) linePresentation(line int) LinePresentation {
	i := sort.Search(len(h.presentation), func(i int) bool { return h.presentation[i].Line >= line })
	if i < len(h.presentation) && h.presentation[i].Line == line {
		return h.presentation[i]
	}
	return LinePresentation{}
}

// SetTextInsets sets the horizontal space around the text in DIPs, while
// the whole editor remains a scroll and input surface. Call before View.
func (st *State) SetTextInsets(left, right float32) {
	st.ed.textInsets = horizontalInsets{left: left, right: right, set: true}
}

type horizontalInsets struct {
	left, right float32
	set         bool
}

// HoldCaretY pins the caret's visual row to y DIPs from the editor's top
// for the next build, subject to the scroll limits. Call before View.
func (st *State) HoldCaretY(y float64) {
	st.ed.holdCaret, st.ed.caretY = true, y
}

// ApplyEdit applies an app editing command as one undo step, restoring
// the selections on undo and keeping typing in its own undo step.
func (st *State) ApplyEdit(change Edit, cursor int) bool {
	st.ensure()
	ed := &st.ed
	return ed.retry(func() bool {
		ed.endGroup()
		return ed.apply([]Edit{change}, editOther, func(func(int, bias) int) []sel {
			return []sel{ed.newSel(cursor, cursor)}
		})
	})
}

func (ed *editor) placeHeldCaret() {
	if ed.holdCaret {
		if rect, ok := ed.caretRect(ed.primary().head); ok {
			ed.setScrollWithTop(float64(rect.Y)-ed.caretY, -float64(ed.viewH))
		}
	}
}
