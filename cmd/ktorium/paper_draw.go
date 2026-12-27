package main

import (
	"iter"
	"math"
	"math/bits"
	"slices"
	"sort"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/motion"
)

type rectangleMotion struct {
	left, top, right, bottom motion.Spring
}

type paperPaintSpan struct {
	top, bottom float32
}

// Keep paint order for overlapping spans such as nested choice groups.
// Each node bounds all of its children's spans for viewport culling.
type paperPaintBounds []paperPaintSpan

func (b *paperPaintBounds) build(count int, at func(int) paperPaintSpan) {
	*b = (*b)[:0]
	if count == 0 {
		return
	}
	leaves := 1 << bits.Len(uint(count-1))
	tree := slices.Grow(*b, 2*leaves)[:2*leaves]
	empty := paperPaintSpan{float32(math.Inf(1)), float32(math.Inf(-1))}
	for i := range leaves {
		span := empty
		if i < count {
			if got := at(i); got.top <= got.bottom {
				span = got
			}
		}
		tree[leaves+i] = span
	}
	for i := leaves - 1; i > 0; i-- {
		l, r := tree[2*i], tree[2*i+1]
		tree[i] = paperPaintSpan{min(l.top, r.top), max(l.bottom, r.bottom)}
	}
	*b = tree
}

func (b paperPaintBounds) intersecting(top, bottom float32) iter.Seq[int] {
	return func(yield func(int) bool) {
		if len(b) > 0 {
			b.visit(1, len(b)/2, top, bottom, yield)
		}
	}
}

func (b paperPaintBounds) visit(node, leaves int, top, bottom float32, yield func(int) bool) bool {
	span := b[node]
	if span.bottom < top || span.top > bottom {
		return true
	}
	if node >= leaves {
		return yield(node - leaves)
	}
	return b.visit(2*node, leaves, top, bottom, yield) && b.visit(2*node+1, leaves, top, bottom, yield)
}

func (b paperPaintBounds) visible(viewport ui.Rect, coord float32) iter.Seq[int] {
	// Allow for float32 rounding when translating both ends to screen space.
	top := viewport.Y - coord
	bottom := viewport.Y + viewport.H - coord
	return b.intersecting(math.Nextafter32(top, float32(math.Inf(-1)))-1, math.Nextafter32(bottom, float32(math.Inf(1)))+1)
}

type paperSelectionGeometry struct {
	target []ui.Rect
	moving bool
	bounds paperPaintBounds
}

type paperChoiceGeometry struct {
	version uint64
	bounds  paperPaintBounds
}

func (r rectangleMotion) rect() ui.Rect {
	return ui.Rect{X: float32(r.left.Value), Y: float32(r.top.Value),
		W: float32(max(0, r.right.Value-r.left.Value)), H: float32(max(0, r.bottom.Value-r.top.Value))}
}

func springRectangle(r *rectangleMotion, target ui.Rect, dt time.Duration, instant bool) bool {
	a := step(&r.left, float64(target.X), dt, motion.Selection, false, instant)
	b := step(&r.top, float64(target.Y), dt, motion.Selection, false, instant)
	c := step(&r.right, float64(target.X+target.W), dt, motion.Selection, false, instant)
	d := step(&r.bottom, float64(target.Y+target.H), dt, motion.Selection, false, instant)
	return a || b || c || d
}

func lessPosition(a ktory.Position, aRow *paperRow, b ktory.Position, bRow *paperRow) bool {
	if aRow.order != bRow.order {
		return aRow.order < bRow.order
	}
	if a.Field != b.Field {
		return a.Field < b.Field
	}
	return a.Offset < b.Offset
}

func (p *paper) selectionRects(e *ktory.Editor) []ui.Rect {
	begin, end := e.Anchor, e.Cursor
	if begin == end {
		return nil
	}
	first, last := p.byID[begin.Block], p.byID[end.Block]
	if first == nil || last == nil {
		return nil
	}
	if lessPosition(end, last, begin, first) {
		begin, end, first, last = end, begin, last, first
	}
	var rectangles []ui.Rect
	for _, row := range p.rows[first.index : last.index+1] {
		if row.exiting || row.rule || row.order < first.order || row.order > last.order {
			continue
		}
		for _, text := range row.texts {
			if text.field == ktory.StopField {
				continue
			}
			lastField := text.field
			if text.hasSuffix {
				lastField = ktory.TagField
			}
			if row == first && begin.Field > lastField || row == last && end.Field < text.field {
				continue
			}
			start, stop := 0, len(text.value)
			if row == first {
				if i, ok := text.index(begin); ok {
					start = i
				}
			}
			if row == last {
				if i, ok := text.index(end); ok {
					stop = i
				}
			}
			if start >= stop {
				continue
			}
			for _, r := range text.selectionRects(start, stop) {
				r.X += text.x + row.shiftX()
				r.Y += row.y + text.y
				rectangles = append(rectangles, r)
			}
		}
		for _, chip := range row.chips {
			if row == first && (begin.Field > chip.field || begin.Field == chip.field && begin.Offset > chip.offset) ||
				row == last && (end.Field < chip.field || end.Field == chip.field && end.Offset <= chip.offset) {
				continue
			}
			r := chip.box
			r.X += row.shiftX()
			r.Y += row.y
			rectangles = append(rectangles, r)
		}
	}
	return rectangles
}

func (p *paper) updateSelection(e *ktory.Editor, dt time.Duration, geometryChanged bool) bool {
	geometry := &p.selectionGeometry
	if geometryChanged || e.Anchor != p.lastAnchor || e.Cursor != p.lastCursor {
		geometry.target = p.selectionRects(e)
	} else if !geometry.moving {
		return false
	}
	target := geometry.target
	if len(target) == 0 {
		p.selection = nil
		p.selectionOpacity.Snap(0)
		geometry.moving = false
		geometry.bounds.build(0, nil)
		return false
	}
	moving := false
	if len(p.selection) == 0 {
		p.selection = make([]rectangleMotion, len(target))
		for i, r := range target {
			springRectangle(&p.selection[i], r, 0, true)
		}
		dt = 0
	} else if len(p.selection) != len(target) {
		next := make([]rectangleMotion, len(target))
		for i, to := range target {
			closest := p.selection[0]
			for _, r := range p.selection[1:] {
				if abs(r.rect().Y-to.Y) < abs(closest.rect().Y-to.Y) {
					closest = r
				}
			}
			next[i] = closest
		}
		p.selection = next
	}
	for i, r := range target {
		moving = springRectangle(&p.selection[i], r, dt, p.reduced || p.dragging || p.splitResizing) || moving
	}
	geometry.moving = step(&p.selectionOpacity, 1, dt, motion.SelectionFade, true, p.reduced || p.dragging) || moving
	if !geometry.moving {
		geometry.bounds.build(len(p.selection), func(i int) paperPaintSpan {
			rect := p.selection[i].rect()
			return paperPaintSpan{rect.Y, rect.Y + rect.H}
		})
	}
	return geometry.moving
}

type popupItem struct {
	index    int
	name, id shapedText
}

type popupState struct {
	open, flow     bool
	opacity        motion.Spring
	items          []popupItem
	box            ui.Rect
	highlight      motion.Spring
	selected       bool
	manage         shapedText
	manageSelected bool
}

const popupHeight float32 = 26
const popupManageGap float32 = 5
const manageSpeakersCandidate = -1

func (p *paper) updatePopup(e *ktory.Editor, dt time.Duration) bool {
	state := &p.popup
	geom, haveCaret := p.caret(e.Cursor)
	if p.composed != nil {
		geom, haveCaret = p.preeditCaret(p.composition.Caret)
	}
	flows, selected := e.FlowCandidates()
	isFlow := len(flows) > 0
	type entry struct{ label, hint string }
	var entries []entry
	if isFlow {
		for _, candidate := range flows {
			entries = append(entries, entry{candidate.Label, candidate.Hint})
		}
	} else if e.Cursor.Field == ktory.SpeakerField {
		selected = e.Candidate
		for _, candidate := range e.Candidates {
			entries = append(entries, entry{e.SpeakerDisplayName(candidate.ID), candidate.ID})
		}
	}
	open := p.focused && haveCaret && len(entries) > 0
	opening := open && !state.open
	state.open = open
	duration, target := motion.SuggestionOut, float64(0)
	if open {
		duration, target = motion.SuggestionIn, 1
	}
	moving := step(&state.opacity, target, dt, duration, true, p.reduced)
	if !open {
		state.manageSelected = false
		return moving
	}
	state.flow = isFlow
	state.selected = selected >= 0 && !state.manageSelected
	const visible = 6
	first := max(0, min(len(entries)-visible, selected-visible+1))
	last := min(first+visible, len(entries))
	state.items = state.items[:0]
	width := float32(126)
	for i, candidate := range entries[first:last] {
		name := p.shape(candidate.label, interfaceFont(15, popupHeight, 500), 0, ui.Start)
		id := p.shape(candidate.hint, interfaceFont(12, popupHeight, 400), 0, ui.Start)
		width = max(width, name.width+id.width+36)
		state.items = append(state.items, popupItem{index: first + i, name: name, id: id})
	}
	height := float32(len(state.items))*popupHeight + 10
	state.manage = shapedText{}
	if !isFlow && e.Mode == ktory.Writing {
		state.manage = p.shape(messages().ScriptManageSpeakers(), interfaceFont(13, popupHeight, 400), 0, ui.Start)
		width = max(width, state.manage.width+24)
		height += popupManageGap + popupHeight
	}
	width = min(width, p.viewportWidth-24)
	x := min(max(12, geom.X-24), p.viewportWidth-width-12)
	y := geom.Y + geom.H + 7
	if y+height > p.viewportHeight-7 {
		y = max(4, geom.Y-height-7)
	}
	state.box = ui.Rect{X: x, Y: y, W: width, H: height}
	return step(&state.highlight, float64(max(0, selected-first))*float64(popupHeight),
		dt, motion.Caret, false, p.reduced || opening) || moving
}

func (p *paper) candidateAt(x, y float32) (int, bool) {
	state := &p.popup
	if !state.open || !contains(state.box, x, y) || y < state.box.Y+5 {
		return 0, false
	}
	offset := y - state.box.Y - 5
	i := int(offset / popupHeight)
	if i >= len(state.items) {
		if state.manage.layout != nil && offset >= float32(len(state.items))*popupHeight+popupManageGap &&
			offset < float32(len(state.items)+1)*popupHeight+popupManageGap {
			return manageSpeakersCandidate, true
		}
		return 0, false
	}
	return state.items[i].index, true
}

func offsetRect(r ui.Rect, x, y float32) ui.Rect {
	r.X += x
	r.Y += y
	return r
}

func (c paperChoice) rect() ui.Rect {
	return c.scaledRect(choiceInset, choicePad)
}

func (c paperChoice) scaledRect(inset, pad float32) ui.Rect {
	left := c.top.x - inset
	top := c.top.y + float32(c.top.heightSpring.Value)*c.top.choiceOutside/c.top.height
	bottom := c.bottom.y + float32(c.bottom.heightSpring.Value)*pad/c.bottom.height
	return ui.Rect{X: left, Y: top, W: c.top.right + inset - left, H: max(0, bottom-top)}
}

func (c paperChoice) opacity() float32 {
	return float32(min(c.top.opacity.Value, c.bottom.opacity.Value))
}

func (p *paper) updateChoiceGeometry() {
	geometry := &p.choiceGeometry
	if !p.rowPositionsChanged && geometry.version == p.rowLayoutVersion {
		return
	}
	geometry.version = p.rowLayoutVersion
	geometry.bounds.build(len(p.choices), func(i int) paperPaintSpan {
		box := p.choices[i].scaledRect(p.s(choiceInset), p.s(choicePad))
		return paperPaintSpan{box.Y, box.Y + box.H}
	})
}

func (p *paper) rowsInViewport(coord, top, bottom float32) []*paperRow {
	if p.rowsSliding {
		return p.rows
	}
	start := sort.Search(len(p.rows), func(i int) bool { return coord+p.rows[i].y >= top })
	end := sort.Search(len(p.rows), func(i int) bool { return coord+p.rows[i].y > bottom })
	// Include the row crossing the top of the viewport even when its origin
	// is above the visible range.
	return p.rows[max(0, start-1):end]
}

func (p *paper) draw(out *ui.Painter, viewport ui.Rect) {
	if viewport.W <= 0 || viewport.H <= 0 {
		return
	}
	out.Clip(viewport, 0, func() {
		coord := viewport.Y - p.scrollY()
		fill := p.palette.choiceFill()
		choices := p.choiceGeometry.bounds.visible(viewport, coord)
		for i := range choices {
			choice := p.choices[i]
			box := offsetRect(choice.scaledRect(p.s(choiceInset), p.s(choicePad)), viewport.X, coord)
			if alpha := choice.opacity(); alpha > 0 && box.Y+box.H > viewport.Y && box.Y < viewport.Y+viewport.H {
				out.Fill(box, fill.Alpha(alpha), p.s(10))
			}
		}
		p.drawBlockDeletion(out, viewport, coord, false)
		for i := range choices {
			choice := p.choices[i]
			box := offsetRect(choice.scaledRect(p.s(choiceInset), p.s(choicePad)), viewport.X, coord)
			if alpha := choice.opacity(); alpha > 0 && box.Y+box.H > viewport.Y && box.Y < viewport.Y+viewport.H {
				p.drawChoiceLoop(out, choice, box, alpha)
			}
		}
		p.drawTranslationCard(out, viewport, coord)
		p.drawSectionRules(out, viewport)
		p.drawPreviewMarker(out, viewport)
		if row := p.byID[p.problemLine]; row != nil && p.problemAlpha.Value > 0 {
			box := ui.Rect{X: viewport.X, Y: coord + row.y, W: viewport.W, H: float32(row.heightSpring.Value)}
			out.Fill(box, p.palette.text.Alpha(.08*float32(p.problemAlpha.Value)), 0)
		}
		p.drawSearch(out, viewport)
		// Selection is behind the manuscript's letters and inline tags.
		if len(p.selection) > 0 {
			ink := p.palette.selection.Alpha(float32(p.selectionOpacity.Value))
			if p.selectionGeometry.moving {
				for _, rect := range p.selection {
					out.Fill(offsetRect(rect.rect(), viewport.X, coord), ink, 0)
				}
			} else {
				for i := range p.selectionGeometry.bounds.visible(viewport, coord) {
					out.Fill(offsetRect(p.selection[i].rect(), viewport.X, coord), ink, 0)
				}
			}
		}
		p.drawPairFrames(out, viewport, coord)
		for _, row := range p.rowsInViewport(coord, viewport.Y, viewport.Y+viewport.H) {
			if row.rule {
				continue
			}
			x := viewport.X + row.shiftX()
			y := coord + row.y
			height := float32(row.heightSpring.Value)
			if height <= 0 || y+height < viewport.Y || y > viewport.Y+viewport.H {
				continue
			}
			opacity := float32(row.opacity.Value * row.dim.Value)
			p.drawTranslationMark(out, viewport, row, y, height, opacity)
			if row.highlight.Value > 0 {
				box := ui.Rect{X: x + row.x, Y: y, W: row.right - row.x, H: height}
				out.Fill(box, p.palette.speaker.Alpha(.10*opacity*float32(row.highlight.Value)), 3)
			}
			paintRow := func() {
				if fade := float32(row.repeatStyle.Value); fade > 0 && row.repeatIcon.W > 0 {
					p.drawRepeatIcon(out, offsetRect(row.repeatIcon, x, y), opacity*fade)
				}
				if row.old != nil {
					alpha := float32(row.swap.Value)
					p.drawLayer(out, *row.old, x, y, opacity*(1-alpha), float32(row.widthSpring.Value), 1)
					p.drawLayer(out, row.paperRowLayout, x, y, opacity*alpha, float32(row.widthSpring.Value), 1)
				} else if row.oldName != nil {
					alpha := float32(row.nameSwap.Value)
					p.drawLayer(out, row.paperRowLayout, x, y, opacity, 0, alpha)
					p.drawText(out, *row.oldName, x, y, opacity*(1-alpha))
				} else {
					p.drawLayer(out, row.paperRowLayout, x, y, opacity, 0, 1)
				}
			}
			if height < row.height || row.exiting {
				out.Clip(ui.Rect{X: x + row.x, Y: max(y, viewport.Y),
					W: row.right - row.x, H: max(0, min(y+height, viewport.Y+viewport.H)-max(y, viewport.Y))}, 0, paintRow)
			} else {
				paintRow()
			}
		}
		if p.placeholder.Value > 0 {
			p.drawText(out, p.placeholderText, viewport.X, coord, float32(p.placeholder.Value))
		}
		if p.composed != nil {
			t := *p.composed
			x := viewport.X + p.composeRow.shiftX()
			y := coord + p.composeRow.y
			background := p.palette.paper
			baseY := p.composeRow.y + t.y
			for i := range p.choiceGeometry.bounds.intersecting(baseY, baseY) {
				choice := p.choices[i]
				if contains(choice.scaledRect(p.s(choiceInset), p.s(choicePad)), t.x+p.composeRow.shiftX(), p.composeRow.y+t.y) {
					background = fill.Alpha(choice.opacity()).Over(background)
				}
			}
			out.Fill(ui.Rect{X: x + t.x, Y: y + t.y, W: t.room, H: t.height}, background, 0)
			p.drawText(out, t, x, y, 1)
		}
	})
}

func (a *lab) drawManuscriptOverlay(out *ui.Painter, viewport ui.Rect) {
	if viewport.W <= 0 || viewport.H <= 0 {
		return
	}
	p := &a.paper
	out.Clip(viewport, 0, func() {
		coord := viewport.Y - p.scrollY()
		if p.caretVisible {
			caretY := float32(p.caretY.Value) - p.scrollY()
			if caretY >= -100 && caretY <= p.viewportHeight+100 {
				now := out.Now()
				if now.After(a.now) {
					// A paint-only frame still precedes the next input and spring step.
					a.previousFrame, a.now = a.now, now
					p.lastFrame = now
				}
				elapsed := now.Sub(p.lastAction)
				p.caretAlpha = float32(motion.Breath(elapsed))
				if elapsed < motion.BreathHold {
					out.After(motion.BreathHold - elapsed)
				} else {
					out.After(motion.BreathFrame)
				}
			}
			box := ui.Rect{X: viewport.X + float32(p.caretX.Value), Y: coord + float32(p.caretY.Value),
				W: 2, H: float32(p.caretH.Value)}
			out.Fill(box, p.palette.text.Alpha(p.caretAlpha), 0)
		}
		a.search.drawBottomFade(out, viewport, p.palette.paper, p.scrollY())
		p.drawPairHints(out, viewport, coord)
		p.drawBlockDeletion(out, viewport, coord, true)
		p.drawPopup(out, viewport)
		if a.staging.Phase != 0 {
			a.drawStaging(out, viewport)
		}
	})
}

func (p *paper) drawText(out *ui.Painter, text paperText, x, y, alpha float32) {
	if alpha > 0 {
		out.TextLayout(text.fadedScriptLayout(alpha), x+text.x, y+text.y, text.color.Alpha(alpha))
	}
}

func (p *paper) drawChoiceLoop(out *ui.Painter, choice paperChoice, box ui.Rect, alpha float32) {
	top := choice.top
	alpha *= float32(top.loopStyle.Value)
	if alpha <= 0 {
		return
	}
	start := box.Y + float32(top.heightSpring.Value)*(top.height-top.choiceOutside)/top.height
	bottomPad := float32(choice.bottom.heightSpring.Value) * p.s(choicePad) / choice.bottom.height
	height := box.Y + box.H - bottomPad - start
	if height > 0 {
		out.Fill(ui.Rect{X: box.X + p.s(2), Y: start, W: p.s(2), H: height}, p.palette.speaker.Alpha(.25*alpha), p.s(1))
	}
	if top.lastLoopCaption.layout != nil {
		p.drawText(out, top.lastLoopCaption, box.X+p.s(choiceInset)-top.x, box.Y, alpha)
	}
}

func (p *paper) drawRepeatIcon(out *ui.Painter, box ui.Rect, alpha float32) {
	point := func(x, y float32) [2]float32 {
		return [2]float32{box.X + p.s(x), box.Y + p.s(y)}
	}
	color := p.palette.speaker.Alpha(.6 * alpha)
	weight := p.s(1.25)
	out.StrokePolyline([][2]float32{point(10.5, 5), point(9, 2.5), point(6, 1.5),
		point(3, 2.5), point(1.5, 5), point(1.5, 7), point(3, 9.5), point(6, 10.5), point(9, 9.5), point(10.5, 7.5)}, weight, color)
	out.StrokePolyline([][2]float32{point(7.5, 4.5), point(10.5, 5), point(11, 2)}, weight, color)
}

func (p *paper) drawLayer(out *ui.Painter, r paperRowLayout, x, y, alpha, animatedWidth, nameAlpha float32) {
	if alpha <= 0 {
		return
	}
	if r.lineNumber.layout != nil {
		p.drawText(out, r.lineNumber, x, y, alpha)
	}
	if r.section && len(r.texts) > 0 {
		label := r.texts[0]
		left := x + label.x - p.s(39)
		labelWidth := label.width
		if r.flowName.kind != 0 {
			labelWidth = label.room
		}
		right := x + label.x + labelWidth + p.s(11)
		linesY := y + label.y + p.s(12)
		out.Fill(ui.Rect{X: left, Y: linesY, W: p.s(28), H: p.s(1)}, p.palette.rule.Alpha(alpha), 0)
		out.Fill(ui.Rect{X: right, Y: linesY, W: p.s(28), H: p.s(1)}, p.palette.rule.Alpha(alpha), 0)
	}
	if name, marked := p.invalidSectionName(r); marked && len(r.texts) > 0 {
		p.drawSectionNameError(out, r.texts[0], name, x, y, alpha)
	}
	for _, text := range r.texts {
		if text.x < r.body {
			a := alpha
			if text.field == ktory.SpeakerField {
				a *= nameAlpha
			}
			p.drawText(out, text, x, y, a)
		}
	}
	body := func() {
		hover := float32(p.transferHovers[r.id].Value)
		p.drawFlow(out, r.flow, x, y, alpha, hover)
		if r.flowName.kind != 0 {
			p.drawFlowName(out, r, x, y, alpha)
		}
		for _, text := range r.texts {
			if text.x >= r.body {
				if hover > 0 && r.flow.kind != 0 && r.transfer.valid() {
					text.color = text.color.Mix(p.palette.text, hover)
				}
				p.drawText(out, text, x, y, alpha)
				p.drawTranslationPlaceholder(out, text, x, y, alpha)
			}
		}
		if hover > 0 {
			p.drawTransferUnderline(out, r.transfer, x, y, alpha*hover)
		}
		p.drawTranslationSourceBadge(out, r.sourceBadge, x, y, alpha)
		for _, chip := range r.chips {
			box := offsetRect(chip.box, x, y)
			out.Fill(box, chip.ink.fill.Alpha(alpha), p.s(5))
			out.TextLayout(chip.label.layout, box.X+(box.W-chip.label.width)/2,
				box.Y+(box.H-chip.label.height)/2, chip.ink.text.Alpha(alpha))
		}
	}
	if animatedWidth > 0 && animatedWidth < r.contentWidth() {
		// Vary the width of the reveal without stretching manuscript
		// glyphs, which must keep their usual advance while the edit moves.
		out.Clip(ui.Rect{X: x + r.body, Y: y, W: animatedWidth, H: r.height}, 0, body)
	} else {
		body()
	}
}

func (p *paper) invalidSectionName(row paperRowLayout) (ktory.TextRange, bool) {
	if row.kind == ktory.Section {
		_, marked := p.invalidSections[row.lineIndex]
		return row.sectionNameRange, marked
	}
	return ktory.TextRange{}, false
}

func (p *paper) drawSectionNameError(out *ui.Painter, label paperText, name ktory.TextRange, x, y, alpha float32) {
	if label.field == ktory.StopField {
		name = ktory.TextRange{End: len(label.value)}
	}
	boxes := label.selectionRects(name.Start, name.End)
	if len(boxes) == 0 {
		box := label.layout.CaretAt(label.visualCaret(name.Start, ui.TextDownstream))
		boxes = []ui.Rect{box}
	}
	color := errorInk(p.palette.dark).Alpha(alpha)
	for _, box := range boxes {
		box = offsetRect(box, x+label.x, y+label.y)
		box.Y += box.H - p.s(2)
		box.W = max(box.W, p.s(4))
		box.H = p.s(1)
		out.Fill(box, color, 0)
	}
}

func (p *paper) drawPopup(out *ui.Painter, viewport ui.Rect) {
	state := p.popup
	alpha := float32(state.opacity.Value)
	if alpha <= 0 || len(state.items) == 0 {
		return
	}
	box := offsetRect(state.box, viewport.X, viewport.Y)
	out.Fill(offsetRect(box, 0, 1), p.palette.text.Alpha(.20*alpha), 7)
	out.Fill(box, p.palette.paper.Alpha(alpha), 7)
	out.Clip(box, 7, func() {
		if state.selected {
			highlight := ui.Rect{X: box.X + 4, Y: box.Y + 5 + float32(state.highlight.Value), W: box.W - 8, H: popupHeight}
			out.Fill(highlight, p.palette.tint.Alpha(alpha), 4)
		}
		for i, item := range state.items {
			y := box.Y + 5 + float32(i)*popupHeight
			out.TextLayout(item.name.layout, box.X+12, y, p.palette.text.Alpha(alpha))
			out.TextLayout(item.id.layout, box.X+box.W-item.id.width-12, y, p.palette.speaker.Alpha(.67*alpha))
		}
		if state.manage.layout != nil {
			y := box.Y + 5 + float32(len(state.items))*popupHeight
			out.Fill(ui.Rect{X: box.X + 8, Y: y + 2, W: box.W - 16, H: 1}, p.palette.rule.Alpha(alpha), 0)
			y += popupManageGap
			if state.manageSelected {
				out.Fill(ui.Rect{X: box.X + 4, Y: y, W: box.W - 8, H: popupHeight}, p.palette.tint.Alpha(alpha), 4)
			}
			out.TextLayout(state.manage.layout, box.X+12, y, p.palette.speaker.Alpha(.72*alpha))
		}
	})
}
