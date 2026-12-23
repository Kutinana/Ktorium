package main

import (
	"strings"

	ktory "ktorium"
)

func (p *paper) reuseWritingLayout(e *ktory.Editor, key paperLayoutKey) bool {
	previous := p.layoutKey
	if !p.ready || p.layoutEditor != e || p.layoutRevision != e.ProjectionRevision() ||
		(key.mode != ktory.Writing && key.mode != ktory.Performance) ||
		previous.cell != ktory.BodyField || key.cell != ktory.BodyField || key.typing {
		return false
	}
	if key.mode == ktory.Performance {
		if e.Anchor != e.Cursor || p.layoutSelection {
			return false
		}
		previousRow, currentRow := p.byID[previous.block], p.byID[key.block]
		if previousRow == nil || currentRow == nil || previousRow.raw || currentRow.raw ||
			p.search.rawPerformance(previous.block) || p.search.rawPerformance(key.block) {
			return false
		}
	}
	// In writing and performance modes, body-to-body moves between non-raw rows
	// affect row motion and caret geometry in render. The same projection uses
	// the same text and adornment layouts.
	previous.block = key.block
	return previous == key
}

func sameBeatTags(beforeTail string, before ktory.Line, afterTail string, after ktory.Line) bool {
	if len(before.Tags) != len(after.Tags) {
		return false
	}
	if beforeTail != afterTail {
		return false
	}
	for i := range before.Tags {
		b, a := before.Tags[i], after.Tags[i]
		if b.Start-before.BodyEnd != a.Start-after.BodyEnd ||
			b.End-before.BodyEnd != a.End-after.BodyEnd ||
			b.Name != a.Name || b.Category != a.Category {
			return false
		}
	}
	return true
}

func (p *paper) reconcileWritingBeat(e *ktory.Editor, key paperLayoutKey) bool {
	previous := p.layoutKey
	sameEditor := p.layoutEditor == e
	if !p.ready || (key.mode != ktory.Writing && key.mode != ktory.Performance) ||
		key.cell != ktory.BodyField || key.typing ||
		(sameEditor && previous.textRevision == key.textRevision) || !p.writingBeat.IsBeat() {
		return false
	}
	if key.mode == ktory.Performance {
		if e.Anchor != e.Cursor || p.layoutSelection || len(p.rows) != len(p.widthLayout.projection.blocks) {
			return false
		}
	} else if len(p.rows) != len(e.Blocks) {
		return false
	}
	previous.editor, previous.textRevision = key.editor, key.textRevision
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
	row := p.byID[block.ID]
	if row == nil {
		return false
	}
	if key.mode == ktory.Performance {
		afterTail := e.LineSlice(block.LineIndex, after.BodyEnd, after.End)
		if row.raw || p.search.rawPerformance(block.ID) ||
			!sameBeatTags(p.writingBeatTail, before, afterTail, after) ||
			row.order < 0 || row.order >= len(p.widthLayout.projection.blocks) ||
			p.widthLayout.projection.blocks[row.order].ID != block.ID {
			return false
		}
	}
	var refreshedBlocks []ktory.Block
	singleBlock := sameEditor && e.SingleBlockChangeSince(p.layoutRevision) == block.ID
	if !singleBlock {
		beforeSource := p.layoutPatch.Materialize()
		afterSource := e.SourceText()
		if before.BodyStart > len(beforeSource) || before.BodyEnd > len(beforeSource) ||
			after.BodyStart > len(afterSource) || after.BodyEnd > len(afterSource) ||
			beforeSource[:before.BodyStart] != afterSource[:after.BodyStart] ||
			beforeSource[before.BodyEnd:] != afterSource[after.BodyEnd:] {
			return false
		}
		blocks := e.Blocks
		if key.mode == ktory.Performance {
			blocks = e.PaperBlocks()
			if len(blocks) != len(p.rows) {
				return false
			}
			refreshedBlocks = blocks
		}
		indent := p.s(choiceIndent)
		for i := range blocks {
			projected, existing := &blocks[i], p.rows[i]
			wantIndent := float32(projected.Depth) * indent
			if key.mode == ktory.Performance {
				sectionIndent := p.widthLayout.projection.sectionIndent[projected.Line.SectionStart]
				wantIndent = float32(max(0, projected.Line.Indent-sectionIndent)) * p.s(9)
			}
			if existing.exiting || projected.Draft || projected.Flow != 0 || projected.ID != existing.id ||
				projected.LineIndex != existing.lineIndex || projected.Kind != existing.kind ||
				wantIndent != existing.indent || projected.Choice != existing.choice {
				return false
			}
			if projected.Line.IsBeat() && existing != row {
				// Undo can restore field boundaries outside the changed text.
				if key.mode == ktory.Performance && existing.raw {
					if len(projected.Fields) != 3 || len(existing.texts) != 2 ||
						projected.Fields[0].Text != existing.texts[0].value ||
						projected.Fields[1].Text+projected.Fields[2].Text != existing.texts[1].value {
						return false
					}
				} else if len(projected.Fields) < 2 || (key.mode == ktory.Writing && len(projected.Fields) != 2) ||
					len(existing.texts) != 2 ||
					projected.Fields[0].Text != existing.texts[0].value ||
					projected.Fields[1].Text != existing.texts[1].value {
					return false
				}
			}
		}
		p.layoutPatch = ktory.TextPatch{Base: afterSource}
	} else {
		p.layoutPatch = e.TextPatch()
	}

	// Keep the manuscript-wide caches for the next full pass. Only the current
	// beat's shapes are retained in the small caches used during typing.
	full, previousFull := p.layouts, p.previousLayouts
	fullChips, previousFullChips := p.chipLayouts, p.previousChipLayouts
	clear(p.writingLayouts)
	clear(p.writingChipLayouts)
	p.layouts, p.previousLayouts = p.writingLayouts, full
	p.chipLayouts, p.previousChipLayouts = p.writingChipLayouts, fullChips
	next := row.paperRowLayout
	next.texts = nil
	next.chips = nil
	next = p.beat(e, block, next)
	p.writingLayouts, p.layouts, p.previousLayouts = p.layouts, full, previousFull
	p.writingChipLayouts, p.chipLayouts, p.previousChipLayouts = p.chipLayouts, fullChips, previousFullChips
	for i := range next.texts {
		next.texts[i].value = strings.Clone(next.texts[i].value)
	}
	// Other rows still use the same spacing. placeRows moves them if the
	// edited beat wraps to a new height.
	next.height += next.trailing
	previousHeight := float32(row.heightSpring.Value)
	if row.heightSpring.Value == row.heightSpring.Target {
		row.heightSpring.Snap(float64(next.height))
	}
	if row.height != next.height {
		p.sectionGeometry.endpointDirty = true
	}
	row.paperRowLayout = next
	if key.mode == ktory.Performance {
		if refreshedBlocks != nil {
			p.widthLayout.projection.blocks = refreshedBlocks
			p.widthLayout.projectionDirty = false
		} else {
			p.widthLayout.projection.blocks[row.order] = block
			p.widthLayout.projectionDirty = true
		}
	}
	p.invalidateRowLayout(row, previousHeight)
	return true
}
