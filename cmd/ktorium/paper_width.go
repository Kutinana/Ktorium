package main

import (
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

const paperWidthBudget = 2 * time.Millisecond

type paperWidthProjection struct {
	blocks                []ktory.Block
	owners, sectionIndent map[int]int
}

type paperWidthLayout struct {
	projection      paperWidthProjection
	projectionDirty bool
	pending         bool
	first, end int // Contiguous range already laid out at the current width.
	version    uint64
	above      bool
	next       time.Time
	scroll     []ui.InputEvent
	reveal     ktory.Position
}

func (p *paper) layoutWidth(c *ui.Context, e *ktory.Editor, key paperLayoutKey, preedit paperPreedit, preview paperPreviewTarget) (changed bool, anchor *paperRow, anchorY float32) {
	state := &p.widthLayout
	changed = !p.ready || p.layoutKey != key
	if !changed && !state.pending {
		return false, nil, 0
	}

	previous := p.layoutKey
	previous.width, previous.left = key.width, key.left
	widthOnly := p.ready && p.layoutEditor == e && p.layoutRevision == e.ProjectionRevision() && previous == key
	keepView := e.Cursor == p.lastCursor && e.Anchor == p.lastAnchor && !p.reveal &&
		(p.search == nil || !p.search.reveal) && !p.pin && !p.viewport.Active() && !p.wheel.Active()
	if widthOnly && keepView && (p.splitResizing || p.splitWidthChanged || state.pending) && !p.rowsSliding {
		if rows := p.rowsInViewport(-p.scrollY(), 0, p.viewportHeight); len(rows) > 0 {
			anchor = rows[0]
			anchorY = anchor.y - p.scrollY()
		}
	}
	if anchor == nil || !p.canDeferWidth(e, key, preedit) {
		p.updateLayout(e, key)
		return true, anchor, anchorY
	}

	now := c.Now()
	settling := !p.splitResizing && (changed || !now.Before(state.next))
	needsViewport := changed || p.viewportHeight != p.rowMotion.viewportHeight ||
		anchor.index < state.first || anchor.index >= state.end
	if !needsViewport && !settling && !p.rowMotion.positionsDirty {
		return false, nil, 0
	}
	// Shape the visible rows first. Once the width settles, use the
	// remaining budget to extend the laid-out range on both sides.
	deadline := time.Now().Add(paperWidthBudget)
	if changed {
		state.version++
		state.pending, state.above, state.next = true, true, time.Time{}
		state.first, state.end = anchor.index, anchor.index
		p.layoutKey = key
		if key.mode != ktory.ScriptMode {
			if state.projectionDirty {
				state.projection.blocks = e.PaperBlocks()
				state.projectionDirty = false
			}
			p.rotateLayoutCache()
			// An open choice can surround the viewport even when its
			// opening row is outside it. Its background uses that row's width.
			for _, choice := range p.choices {
				p.resizeWidthRow(e, choice.top)
			}
		}
	}
	if needsViewport {
		p.resizeWidthViewport(e, anchor, anchorY)
	}
	p.resizeWidthRow(e, p.byID[e.Cursor.Block])
	p.resizeWidthRow(e, p.byID[preview.Block])
	if settling {
		for (state.first > 0 || state.end < len(p.rows)) && time.Now().Before(deadline) {
			if state.first > 0 && (state.above || state.end == len(p.rows)) {
				state.first--
				p.resizeWidthRow(e, p.rows[state.first])
			} else {
				p.resizeWidthRow(e, p.rows[state.end])
				state.end++
			}
			state.above = !state.above
		}
		state.next = now.Add(time.Second / 60)
	}
	state.pending = state.first > 0 || state.end < len(p.rows)
	if state.pending && !p.splitResizing {
		c.After(state.next.Sub(now))
	}
	return true, anchor, anchorY
}

func (p *paper) canDeferWidth(e *ktory.Editor, key paperLayoutKey, preedit paperPreedit) bool {
	if key.mode != ktory.ScriptMode && key.mode != ktory.Performance && key.mode != ktory.TranslationMode ||
		e.Anchor != e.Cursor || p.dragging || preedit.Text != "" ||
		p.edge.Value != 0 ||
		len(p.widthLayout.scroll) != 0 || p.widthLayout.reveal.Block != 0 {
		return false
	}
	for _, row := range p.rowMotion.active {
		if row.exiting || row.heightSpring.Value != row.heightSpring.Target || row.old != nil {
			return false
		}
	}
	return true
}

func (p *paper) resizeWidthViewport(e *ktory.Editor, anchor *paperRow, anchorY float32) {
	state := &p.widthLayout
	y, end := anchorY, anchor.index
	for end < len(p.rows) && y <= p.viewportHeight {
		row := p.rows[end]
		p.resizeWidthRow(e, row)
		y += row.height
		end++
	}
	// If the tail shrinks past the viewport bottom, clamping the scroll
	// offset can expose rows before the anchor in the same frame.
	above := min(0, y-p.viewportHeight)
	y, first := anchorY, anchor.index
	for first > 0 && y >= above {
		first--
		row := p.rows[first]
		p.resizeWidthRow(e, row)
		y -= row.height
	}
	if end < state.first || first > state.end {
		state.first, state.end = first, end
	} else {
		state.first, state.end = min(state.first, first), max(state.end, end)
	}
}

func (p *paper) projectedRow(e *ktory.Editor, projection paperWidthProjection, i int) paperRowLayout {
	block := projection.blocks[i]
	row := p.block(e, block, projection.owners, projection.sectionIndent[block.Line.SectionStart])
	if e.Mode == ktory.TranslationMode && row.kind == ktory.SpeakerDeclaration {
		p.prepareTranslationSpeakerRow(&row, i == 0 || projection.blocks[i-1].Kind != ktory.SpeakerDeclaration,
			i+1 == len(projection.blocks) || projection.blocks[i+1].Kind != ktory.SpeakerDeclaration)
	}
	return row
}

func (p *paper) resizeWidthRow(e *ktory.Editor, row *paperRow) {
	state := &p.widthLayout
	if row == nil || row.exiting || row.widthRevision == state.version {
		return
	}
	row.widthRevision = state.version
	if row.raw && e.Mode == ktory.ScriptMode {
		p.resizeScriptRow(row)
	} else if row.id == translationIntroID {
		row.paperRowLayout = p.translationIntro()
	} else {
		projection := state.projection
		i := row.order
		if e.Mode == ktory.TranslationMode && p.rows[0].id == translationIntroID {
			i--
		}
		next := p.projectedRow(e, projection, i)
		if link := row.transfer; link.valid() {
			link.fragments = nil
			next.transfer = p.transferLink(projection.blocks[i], next, link)
		}
		// Neighbour spacing depends on the source projection and settings,
		// both of which are held constant during a width pass.
		next.height += row.choiceOutside
		if next.trailing != row.trailing {
			next.height += row.trailing
		}
		next.choiceOutside, next.trailing = row.choiceOutside, row.trailing
		if (row.multilineLink.W > 0) != (next.multilineLink.W > 0) {
			p.rowMotion.pointersDirty = true
		}
		row.paperRowLayout = next
		if row.loop {
			row.lastLoopCaption = next.loopCaption
		}
	}
	if row.height != float32(row.heightSpring.Value) {
		row.heightSpring.Snap(float64(row.height))
		p.rowMotion.positionsDirty = true
	}
}
