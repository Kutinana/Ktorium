package main

import (
	"time"

	"ktorium/motion"
)

type paperRowMotion struct {
	active                        []*paperRow
	focus                         paperRowFocus
	highlight                     *paperRow
	reconciled, reduced           bool
	positionsDirty, pointersDirty bool
	geometryChanged               bool
	top, bottom, viewportHeight   float32
	baseLimit                     float64
}

type paperRowFocus struct {
	active            bool
	owner, start, end int
}

type paperRowFrame struct {
	moving, structural                bool
	positions, pointers, shift, exits bool
}

// reconcileWritingBeat can snap a wrapping line's height before the frame.
// Seed the active list and invalidate positions for that immediate change.
func (p *paper) invalidateRowLayout(row *paperRow, beforeHeight float32) {
	m := &p.rowMotion
	afterHeight := float32(row.heightSpring.Value)
	m.positionsDirty = m.positionsDirty || beforeHeight != afterHeight
	m.pointersDirty = m.pointersDirty || (beforeHeight > 0) != (afterHeight > 0)
	m.add(row)
}

func (m *paperRowMotion) add(row *paperRow) {
	if row != nil && !row.animating {
		row.animating = true
		m.active = append(m.active, row)
	}
}

func (p *paper) placeRows(current, focusRow *paperRow, groupStart, groupEnd int, focus, typewriter bool, dt time.Duration) (moving, structural bool) {
	m := &p.rowMotion
	top := float32(0)
	if typewriter {
		top = p.viewportHeight / 2
	}
	nextFocus := paperRowFocus{}
	if focus && focusRow != nil {
		nextFocus = paperRowFocus{true, focusRow.owner, groupStart, groupEnd}
	}
	highlight := current
	if highlight != nil && !highlight.stop {
		highlight = nil
	}
	frame := paperRowFrame{
		positions: m.reconciled || m.positionsDirty || top != m.top,
		pointers:  m.reconciled || m.pointersDirty,
	}
	all := m.reconciled || m.reduced != p.reduced || m.focus != nextFocus
	if !all && highlight != m.highlight {
		m.add(m.highlight)
		m.add(highlight)
	}
	m.focus, m.highlight, m.reduced = nextFocus, highlight, p.reduced

	previous := m.active
	candidates := previous
	if all {
		for _, row := range previous {
			row.animating = false
		}
		candidates = p.rows
	}
	m.active = previous[:0]
	for _, row := range candidates {
		row.animating = false
		if p.advanceRow(row, dt, &frame) {
			m.add(row)
		}
	}
	clear(previous[min(len(previous), len(m.active)):])

	// Row heights are accumulated in source order so even the final
	// floating-point positions match a full placement pass.
	if frame.positions || frame.exits {
		p.positionRows(top, dt, &frame)
	}
	if frame.pointers {
		p.updatePointerRows()
	}
	if frame.positions || frame.exits || m.viewportHeight != p.viewportHeight {
		m.baseLimit = float64(max(0, m.bottom+top-p.viewportHeight))
	}
	// IME preedit can extend limit temporarily in render. Use the committed
	// document's limit again even when its rows did not advance.
	p.limit = m.baseLimit
	p.rowPositionsChanged = frame.positions || frame.exits
	m.geometryChanged = p.rowPositionsChanged || frame.shift
	m.top, m.viewportHeight = top, p.viewportHeight
	m.positionsDirty, m.pointersDirty, m.reconciled = false, false, false
	return frame.moving || frame.structural, frame.structural
}

func rowStep(s *motion.Spring, target float64, dt, period time.Duration, opacity, instant bool) bool {
	if s.Target == target && s.Value == target && s.Velocity == 0 {
		return false
	}
	return step(s, target, dt, period, opacity, instant)
}

func rowVisibility(s *motion.Spring, shown bool, dt time.Duration, instant bool) bool {
	if shown {
		return rowStep(s, 1, dt, motion.Press, true, instant)
	}
	return rowStep(s, 0, dt, motion.Control, true, instant)
}

func (p *paper) advanceRow(row *paperRow, dt time.Duration, frame *paperRowFrame) bool {
	height := float64(row.height)
	if row.exiting {
		height = 0
	}
	oldHeight, oldShift := row.heightSpring.Value, row.slide.Value
	structural := rowStep(&row.heightSpring, height, dt, motion.Layout, false, p.reduced)
	frame.structural = structural || frame.structural
	frame.positions = frame.positions || row.heightSpring.Value != oldHeight || row.flowSlidePending
	frame.pointers = frame.pointers || (row.heightSpring.Value > 0) != (oldHeight > 0)
	instant := p.reduced || !p.ready
	moving := rowVisibility(&row.loopStyle, row.loop, dt, instant)
	moving = rowVisibility(&row.repeatStyle, row.repeat, dt, instant) || moving
	moving = rowStep(&row.slide, 0, dt, motion.Layout, false, p.reduced) || moving
	frame.shift = frame.shift || row.slide.Value != oldShift
	moving = rowVisibility(&row.opacity, !row.exiting, dt, p.reduced) || moving
	moving = rowVisibility(&row.untranslated, row.missing, dt, instant) || moving
	if row.exiting && row.heightSpring.Value == 0 && row.opacity.Value == 0 {
		frame.moving = frame.moving || moving
		frame.exits = true
		return false
	}
	if !row.flowSlidePending {
		moving = p.advanceFlowSlide(row, dt, frame) || moving
	}
	focus := p.rowMotion.focus
	dim := 1.0
	inGroup := row.lineIndex >= focus.start && row.lineIndex < focus.end
	if focus.active && row.owner != focus.owner && !inGroup {
		dim = .35
	}
	dimDT := dt
	if row.dim.Target != dim {
		dimDT = min(dt, time.Second/60)
	}
	moving = rowStep(&row.dim, dim, dimDT, motion.Control, true, p.reduced) || moving
	highlight, phase := 0.0, motion.Control
	if p.rowMotion.highlight == row {
		highlight, phase = 1, motion.Press
	}
	moving = rowStep(&row.highlight, highlight, dt, phase, true, p.reduced) || moving
	if row.old != nil {
		moving = rowStep(&row.widthSpring, float64(row.contentWidth()), dt, motion.Layout, false, p.reduced) || moving
		if rowStep(&row.swap, 1, dt, motion.Control, true, p.reduced) {
			moving = true
		} else {
			row.old = nil
		}
	}
	if row.oldName != nil {
		if rowStep(&row.nameSwap, 1, dt, motion.Press, true, p.reduced) {
			moving = true
		} else {
			row.oldName = nil
		}
	}
	frame.moving = frame.moving || moving
	return moving || structural
}

func (p *paper) advanceFlowSlide(row *paperRow, dt time.Duration, frame *paperRowFrame) bool {
	before := row.flowSlide.Value
	moving := rowStep(&row.flowSlide, 0, dt, motion.Layout, false, p.reduced)
	frame.positions = frame.positions || before != row.flowSlide.Value
	frame.pointers = frame.pointers || (before == 0) != (row.flowSlide.Value == 0)
	return moving
}

func (p *paper) positionRows(top float32, dt time.Duration, frame *paperRowFrame) {
	rows := p.rows[:0]
	y := top
	p.rowsSliding = false
	for _, row := range p.rows {
		if row.exiting && row.heightSpring.Value == 0 && row.opacity.Value == 0 {
			continue
		}
		if row.flowSlidePending {
			wasSliding := row.flowSlide.Value != 0
			row.flowSlide.Snap(float64(row.y - y))
			row.flowSlidePending = false
			if p.advanceFlowSlide(row, dt, frame) {
				p.rowMotion.add(row)
				frame.moving = true
			}
			frame.pointers = frame.pointers || wasSliding != (row.flowSlide.Value != 0)
		}
		p.rowsSliding = p.rowsSliding || row.flowSlide.Value != 0
		row.y = y + float32(row.flowSlide.Value)
		y += float32(max(0, row.heightSpring.Value))
		row.index = len(rows)
		rows = append(rows, row)
	}
	if frame.exits {
		p.rowLayoutVersion++
	}
	clear(p.rows[len(rows):])
	p.rows, p.rowMotion.bottom = rows, y
}

func (p *paper) updatePointerRows() {
	previous, previousSliding := p.pointerRows, p.slidingPointerRows
	p.pointerRows, p.slidingPointerRows = previous[:0], previousSliding[:0]
	for _, row := range p.rows {
		if !row.exiting && row.heightSpring.Value > 0 &&
			(row.transfer.valid() || row.flow.description != "" || row.multilineLink.W > 0 || row.repeat) {
			if row.flowSlide.Value == 0 {
				p.pointerRows = append(p.pointerRows, row)
			} else {
				p.slidingPointerRows = append(p.slidingPointerRows, row)
			}
		}
	}
	clear(previous[min(len(previous), len(p.pointerRows)):])
	clear(previousSliding[min(len(previousSliding), len(p.slidingPointerRows)):])
}
