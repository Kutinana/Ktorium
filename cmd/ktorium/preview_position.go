package main

import (
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/motion"
)

func (a *lab) previewPosition() ktory.Position {
	return a.previewTarget().Position
}

type paperPreviewTarget struct {
	ktory.Position
	pendingChoice bool
	follow        bool
}

type previewSourceKey struct {
	editor       *ktory.Editor
	revision     uint64
	line, lineID int
}

type previewSourcePosition struct {
	key      previewSourceKey
	position ktory.Position
}

func (a *lab) previewTarget() paperPreviewTarget {
	p, e := &a.preview, a.doc.Editor
	current, _ := p.currentItem()
	file := current.FilePath
	if p.lastReply != nil && p.lastReply.StopLine != nil {
		file = p.lastReply.FilePath
	}
	if file != "" && file != p.appliedRequest.EntryPath {
		return paperPreviewTarget{}
	}
	line, pending, ok := p.currentSourceLine()
	if !ok {
		return paperPreviewTarget{}
	}
	// A newly typed choice can exist in the preview snapshot before the
	// manuscript commits it. Its provisional line has no source ID yet.
	if pending {
		if source, draftLine, ok := e.PreviewChoiceInput(); ok && source == p.appliedRequest.Text && line == draftLine+1 {
			return paperPreviewTarget{Position: ktory.Position{Block: e.Cursor.Block, Field: ktory.OptionField}, pendingChoice: true}
		}
	}
	key := previewSourceKey{editor: e, revision: e.ProjectionRevision(), line: line}
	if !e.TextEquals(p.appliedRequest.Text) {
		key.line, key.lineID = 0, a.previewSession.lineID
	}
	if a.previewSource.key != key {
		index := key.line - 1
		if key.lineID != 0 {
			index = e.SourceLineIndex(key.lineID)
		}
		a.previewSource = previewSourcePosition{key, manuscriptPosition(e, index)}
	}
	return paperPreviewTarget{Position: a.previewSource.position, pendingChoice: pending}
}

func (p *previewPane) currentSourceLine() (line int, pending, ok bool) {
	if p.lastReply != nil && p.lastReply.StopLine != nil {
		return *p.lastReply.StopLine, false, true
	}
	item, ok := p.currentItem()
	if !ok {
		return 0, false, false
	}
	return previewItemLine(item), item.Kind == "choice" && item.Pending, true
}

func (p *previewPane) currentItem() (coreItem, bool) {
	if p.current < 0 || p.current >= len(p.rows) {
		return coreItem{}, false
	}
	return p.rows[p.current].item, true
}

func previewItemLine(item coreItem) int {
	if item.Kind == "line" {
		return item.LineNumber
	}
	if item.Kind == "choice" {
		if item.Pending && len(item.Options) > 0 {
			return item.Options[0].LineNumber
		}
		for _, option := range item.Options {
			if option.Chosen {
				return option.LineNumber
			}
		}
	}
	return 0
}

func manuscriptPosition(e *ktory.Editor, index int) ktory.Position {
	if index < 0 || index >= len(e.Script.Lines) {
		return ktory.Position{}
	}
	if (e.Mode == ktory.Writing || e.Mode == ktory.TranslationMode) && e.Script.Lines[index].Owner >= 0 {
		index = e.Script.Lines[index].Owner
	}
	for i, block := range e.Blocks {
		if block.LineIndex != index || block.Draft {
			continue
		}
		if block.Choice == ktory.ChoiceStart {
			// The hidden #choice has a background but no caret position.
			for _, member := range e.Blocks[i+1:] {
				if member.Choice == ktory.ChoiceEnd && member.ChoiceID == block.ChoiceID {
					break
				}
				if member.Kind == ktory.Option {
					return previewBlockStart(member)
				}
			}
		}
		if !block.Rule {
			return previewBlockStart(block)
		}
	}
	return ktory.Position{}
}

func previewBlockStart(block ktory.Block) ktory.Position {
	pos := ktory.Position{Block: block.ID}
	for _, field := range []ktory.Field{ktory.TranslationField, ktory.BodyField, ktory.OptionField, ktory.RawField, ktory.StopField} {
		if cell, ok := block.Cell(field); ok {
			pos.Field = field
			if field == ktory.RawField {
				pos.Offset = max(0, block.Line.BodyStart-cell.Start)
			}
			return pos
		}
	}
	return ktory.Position{}
}

func (a *lab) jumpToPreview(now time.Time) {
	pos := a.previewPosition()
	if pos.Block == 0 || a.client.marked != nil {
		return
	}
	a.setPreviewActive(false, now)
	if a.structure.active {
		a.leaveStructureView(false)
	}
	a.paperRef.Focus()
	a.dragging, a.paper.dragging, a.paper.verticalSet = false, false, false
	a.paper.affinity = ui.TextDownstream
	a.paper.manual = time.Time{}
	a.paper.wheel.Reset()
	a.paper.userAction(now, false)
	a.paper.focusFollowsPreview = false

	e, s := a.doc.Editor, &a.previewSession
	e.SetCursor(pos, false)
	if s.client == nil || !e.TextEquals(a.preview.appliedRequest.Text) {
		return
	}
	s.base, s.anchor = coreRequestAt(e), previewAnchorAt(e)
	s.cursor = e.Cursor
	s.rememberTarget(e)
	replay := a.preview.requestAtJump(s.base)
	replay.Locale, replay.SecondaryLocale = nil, nil
	s.replay, s.choicePath, s.extraSteps = &replay, nil, replay.ExtraSteps
	a.submitPreview()
}

func (p *previewPane) requestAtJump(target coreRequest) coreRequest {
	replay := p.appliedRequest
	// A directive has no history item (and may have no history at all).
	// Keep the successful path, including any earlier occurrences in loops.
	if p.lastReply != nil && p.lastReply.StopLine != nil {
		return replay
	}
	item := p.rows[p.current].item
	if item.Kind != "line" || item.LineNumber != target.TargetLine ||
		!sameOptionalString(target.EntryBlock, replay.EntryBlock) {
		return replay
	}
	// Retargeting can stop at an earlier occurrence of the line, or at a
	// larger line number reached before this one by a jump in the script.
	for _, row := range p.rows[:p.current] {
		if row.item.Kind == "line" && row.item.LineNumber >= target.TargetLine {
			return replay
		}
	}
	// All earlier choices retain the successful path. Pending or repeated
	// beats use the original target and continuation instead.
	replay.TargetLine, replay.ExtraSteps = target.TargetLine, 0
	return replay
}

const (
	previewMarkerOffset = 30
	previewMarkerWidth  = 6
	previewMarkerHeight = 8
)

type paperPreviewMarker struct {
	y, alpha motion.Spring
	followed paperPreviewTarget
}

// Follow the same source position as the marker, without changing the
// selection or sending a cursor change back to the preview session.
func (p *paper) followPreview(target paperPreviewTarget, resized bool) bool {
	if !target.follow || target.Block == 0 {
		p.previewMarker.followed = paperPreviewTarget{}
		return false
	}
	// A wheel gesture can take over until playback reaches a different beat.
	// Reflow alone must not pull the reader back after a manual scroll.
	if target != p.previewMarker.followed || resized && p.manual.IsZero() {
		if box, middle, ok := p.documentGeometry(target.Position); ok {
			// Reveal the whole beat if possible, or its first screen if it
			// overflows. Typewriter mode still centers the first visual line.
			if !p.typewriter {
				row := p.byID[target.Block]
				box.Y = row.y
				box.H = min(row.height, max(0, p.viewportHeight-2*revealMargin))
			}
			p.manual = time.Time{}
			p.wheel.Reset()
			p.edge.Snap(0)
			p.pin, p.reveal = false, false
			p.slideTo(box, middle, p.typewriter)
			p.previewMarker.followed = target
		}
	}
	return true
}

func (p *paper) updatePreviewMarker(row *paperRow, field ktory.Field, dt time.Duration, resizing bool) bool {
	m := &p.previewMarker
	if row == nil {
		if m.alpha.Target != 0 {
			dt = min(dt, time.Second/60)
		}
		return step(&m.alpha, 0, dt, motion.Control, true, p.reduced)
	}
	middle := row.height / 2
	for _, text := range row.texts {
		if text.field == field && len(text.lines) > 0 {
			first := text.lines[0].Rect
			middle = text.y + first.Y + first.H/2
			break
		}
	}
	y := float64(row.y + middle)
	if m.alpha.Target != .70 || m.y.Target != y {
		dt = min(dt, time.Second/60)
	}
	moving := step(&m.y, y, dt, motion.Caret, false, resizing || p.reduced || m.alpha.Value == 0)
	return step(&m.alpha, .70, dt, motion.Press, true, p.reduced) || moving
}

func (p *paper) previewMarkerRect() ui.Rect {
	return ui.Rect{X: p.left - previewMarkerOffset,
		Y: float32(p.previewMarker.y.Value) - p.scrollY() - previewMarkerHeight/2,
		W: previewMarkerWidth, H: previewMarkerHeight}
}

func (p *paper) previewMarkerHit(x, y float32) bool {
	m := p.previewMarker.alpha
	return m.Value > 0 && m.Target > 0 && contains(p.previewMarkerRect(), x, y)
}

func (p *paper) drawPreviewMarker(out *ui.Painter, viewport ui.Rect) {
	if alpha := p.previewMarker.alpha.Value; alpha > 0 {
		r := offsetRect(p.previewMarkerRect(), viewport.X, viewport.Y)
		var path ui.Path
		path.MoveTo(r.X, r.Y).LineTo(r.X+r.W, r.Y+r.H/2).LineTo(r.X, r.Y+r.H).Close()
		out.FillPath(&path, p.palette.speaker.Alpha(float32(alpha)))
	}
}
