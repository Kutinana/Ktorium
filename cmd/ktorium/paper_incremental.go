package main

import (
	"strings"

	ktory "ktorium"
)

func (p *paper) reconcileWritingBeat(e *ktory.Editor, key paperLayoutKey) bool {
	previous := p.layoutKey
	if !p.ready || key.mode != ktory.Writing || key.cell != ktory.BodyField || key.typing ||
		previous.source == key.source || !p.writingBeat.IsBeat() || len(p.rows) != len(e.Blocks) {
		return false
	}
	previous.source = key.source
	if previous != key {
		return false
	}
	block, ok := e.CursorBlock()
	if !ok || block.Draft {
		return false
	}
	before, after := p.writingBeat, block.Line
	if before.Kind != after.Kind || before.Indent != after.Indent || before.Owner != after.Owner ||
		before.SectionStart != after.SectionStart || before.OriginalLocale != after.OriginalLocale ||
		before.Multiline || after.Multiline {
		return false
	}
	// Match everything outside the beat's body, including its physical line
	// ending and any tag suffix. An edit to the manuscript structure uses the
	// full projection even when the number of visible rows happens to match.
	if p.layoutKey.source[:before.BodyStart] != key.source[:after.BodyStart] ||
		p.layoutKey.source[before.BodyEnd:] != key.source[after.BodyEnd:] {
		return false
	}
	row := p.byID[block.ID]
	if row == nil {
		return false
	}
	indent := p.s(choiceIndent)
	for i := range e.Blocks {
		projected, existing := &e.Blocks[i], p.rows[i]
		if existing.exiting || projected.Draft || projected.Flow != 0 || projected.ID != existing.id ||
			projected.LineIndex != existing.lineIndex || projected.Kind != existing.kind ||
			float32(projected.Depth)*indent != existing.indent || projected.Choice != existing.choice {
			return false
		}
		if projected.Line.IsBeat() && existing != row {
			// The editor's field projection can change independently of the
			// source bytes, for example when Undo restores field boundaries.
			if len(projected.Fields) != 2 || len(existing.texts) != 2 ||
				projected.Fields[0].Text != existing.texts[0].value ||
				projected.Fields[1].Text != existing.texts[1].value {
				return false
			}
		}
	}

	// Keep the manuscript-wide cache for the next full pass. Only the current
	// beat's shapes are retained in the small cache used during typing.
	full, previousFull := p.layouts, p.previousLayouts
	clear(p.writingLayouts)
	p.layouts, p.previousLayouts = p.writingLayouts, full
	next := row.paperRowLayout
	next.texts = nil
	next = p.beat(e, block, next)
	p.writingLayouts, p.layouts, p.previousLayouts = p.layouts, full, previousFull
	for i := range next.texts {
		next.texts[i].value = strings.Clone(next.texts[i].value)
	}
	// Other rows still use the same spacing. placeRows moves them if the
	// edited beat wraps to a new height.
	next.height += next.trailing
	if row.heightSpring.Value == row.heightSpring.Target {
		row.heightSpring.Snap(float64(next.height))
	}
	row.paperRowLayout = next
	return true
}
