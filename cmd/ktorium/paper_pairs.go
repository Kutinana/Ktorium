package main

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/motion"
)

const (
	pairTabIdle  = 500 * time.Millisecond
	keycapHeight = 16
)

type pairTabKey struct {
	cursor, open, close, after ktory.Position
	affinity                   ui.TextAffinity
}

type paperPairCues struct {
	tab struct {
		open                      ktory.Position
		x, y, height, top, bottom motion.Spring
		opacity                   motion.Spring
		lineEnd, blockAbove       bool
		sliding                   bool
		targetKey                 pairTabKey
		targetCaret               ui.Rect
		targetAnchor              pairKeycapAnchor
		targetVisible             bool
	}
	deletion struct {
		frames        [2]ui.Rect
		ink           [2]pairInk
		key           ktory.Key
		anchor        pairKeycapAnchor
		opacity       motion.Spring
		target        ktory.PairDeletionHint
		targetVisible bool
	}
	tabReady         time.Time
	jumps, deletions uint64
}

type pairKeycapAnchor struct {
	x, lineTop, lineBottom      float32
	atOpen, lineEnd, blockAbove bool
}

func (p *paper) revealPairTab() {
	p.pairCues.tabReady = time.Time{}
}

func (p *paper) updatePairCues(c *ui.Context, e *ktory.Editor, dt time.Duration, geometryChanged bool) bool {
	cues := &p.pairCues
	jumps, deletions := e.PairActions()
	var hints ktory.PairHints
	if p.focused && p.composed == nil {
		hints = e.PairHints()
	}
	if cues.jumps != jumps {
		cues.tab.opacity.Snap(0)
		cues.tab.sliding = false
		cues.tabReady = c.Now().Add(pairTabIdle)
		if hints.Tab != nil && e.Cursor == hints.TabClose {
			p.revealPairTab()
		}
	}
	if cues.deletions != deletions {
		cues.deletion.opacity.Snap(0)
	}
	cues.jumps, cues.deletions = jumps, deletions

	if hints.Deletion != nil {
		cues.tab.opacity.Snap(0)
		cues.tab.sliding = false
	}
	tabMoving := p.updatePairTab(c, e.Cursor, hints, dt, geometryChanged)
	deleteMoving := p.updatePairDeletion(hints.Deletion, dt, geometryChanged)
	return tabMoving || deleteMoving
}

func (p *paper) updatePairTab(c *ui.Context, cursor ktory.Position, hints ktory.PairHints, dt time.Duration, geometryChanged bool) bool {
	tab := &p.pairCues.tab
	if hints.Tab == nil {
		tab.targetKey = pairTabKey{}
		return p.stepPairOpacity(&tab.opacity, false, dt)
	}
	key := pairTabKey{cursor, hints.TabOpen, hints.TabClose, *hints.Tab, p.affinityFor(cursor)}
	if geometryChanged || tab.targetKey != key {
		tab.targetKey = key
		tab.targetCaret, tab.targetAnchor, tab.targetVisible = p.pairTabTarget(cursor, hints)
	}
	if !tab.targetVisible {
		return p.stepPairOpacity(&tab.opacity, false, dt)
	}
	if wait := p.pairCues.tabReady.Sub(c.Now()); wait > 0 {
		c.After(wait)
		return p.stepPairOpacity(&tab.opacity, false, dt)
	}

	if tab.open != hints.TabOpen {
		tab.sliding = tab.opacity.Value > 0
		tab.open = hints.TabOpen
		dt = min(dt, time.Second/60)
	}
	caret, anchor := tab.targetCaret, tab.targetAnchor
	snap := p.reduced || !tab.sliding
	moving := step(&tab.x, float64(caret.X), dt, motion.Layout, false, snap)
	moving = step(&tab.y, float64(caret.Y), dt, motion.Layout, false, snap) || moving
	moving = step(&tab.height, float64(caret.H), dt, motion.Layout, false, snap) || moving
	moving = step(&tab.top, float64(anchor.lineTop), dt, motion.Layout, false, snap) || moving
	moving = step(&tab.bottom, float64(anchor.lineBottom), dt, motion.Layout, false, snap) || moving
	tab.lineEnd, tab.blockAbove, tab.sliding = anchor.lineEnd, anchor.blockAbove, moving
	return p.stepPairOpacity(&tab.opacity, true, dt) || moving
}

func (p *paper) pairTabTarget(cursor ktory.Position, hints ktory.PairHints) (ui.Rect, pairKeycapAnchor, bool) {
	if hints.Tab == nil {
		return ui.Rect{}, pairKeycapAnchor{}, false
	}
	row, item, close, ok := p.pairText(hints.TabClose)
	if !ok {
		return ui.Rect{}, pairKeycapAnchor{}, false
	}
	line, ok := item.pairLine(close, ui.TextDownstream)
	if !ok {
		return ui.Rect{}, pairKeycapAnchor{}, false
	}
	if cursor != hints.TabClose {
		offset, ok := item.index(cursor)
		if !ok {
			return ui.Rect{}, pairKeycapAnchor{}, false
		}
		at, ok := item.pairLine(offset, p.affinityFor(cursor))
		if !ok || at.Rect.Y != line.Rect.Y {
			return ui.Rect{}, pairKeycapAnchor{}, false
		}
	}
	after, ok := item.index(*hints.Tab)
	if !ok {
		return ui.Rect{}, pairKeycapAnchor{}, false
	}
	// The after-symbol edge stays with the closer when it ends a wrapped line.
	caret, _ := item.bound(after, ui.TextUpstream)
	caret = offsetRect(caret, row.shiftX(), row.y)
	return caret, p.pairAnchor(row, item, line, after, caret.X+1, false), true
}

func (p *paper) updatePairDeletion(hint *ktory.PairDeletionHint, dt time.Duration, geometryChanged bool) bool {
	state := &p.pairCues.deletion
	if hint == nil {
		state.target = ktory.PairDeletionHint{}
		state.targetVisible = false
	} else if geometryChanged || state.target != *hint {
		state.target = *hint
		open, openAnchor, openOK := p.pairFrame(hint.Open, true, &state.ink[0])
		close, closeAnchor, closeOK := p.pairFrame(hint.Close, false, &state.ink[1])
		state.targetVisible = openOK && closeOK
		if state.targetVisible {
			state.frames = [2]ui.Rect{open, close}
			state.anchor, state.key = closeAnchor, hint.Key
			if hint.AtOpen {
				state.anchor = openAnchor
			}
		}
	}
	return p.stepPairOpacity(&state.opacity, state.targetVisible, dt)
}

func (p *paper) stepPairOpacity(alpha *motion.Spring, shown bool, dt time.Duration) bool {
	target := 0.0
	if shown {
		target = 1
	}
	if alpha.Target == target && alpha.Value == target && alpha.Velocity == 0 {
		return false
	}
	if alpha.Target != target {
		dt = min(dt, time.Second/60)
	}
	return stepVisibility(alpha, shown, dt, p.reduced)
}

func (p *paper) pairText(pos ktory.Position) (*paperRow, paperText, int, bool) {
	row := p.byID[pos.Block]
	if row != nil {
		for _, item := range row.texts {
			if offset, ok := item.index(pos); ok {
				return row, item, offset, true
			}
		}
	}
	return nil, paperText{}, 0, false
}

func (item paperText) pairLine(offset int, affinity ui.TextAffinity) (ui.TextLine, bool) {
	caret := item.layout.CaretAt(item.visualCaret(item.displayIndex(offset, affinity), affinity))
	for _, line := range item.lines {
		if abs(line.Rect.Y-caret.Y) < .1 {
			return line, true
		}
	}
	return ui.TextLine{}, false
}

func (p *paper) pairAnchor(row *paperRow, item paperText, line ui.TextLine, after int, x float32, atOpen bool) pairKeycapAnchor {
	end := item.sourceOffset(line.End)
	top := row.y + item.y + line.Rect.Y
	return pairKeycapAnchor{
		x: x, lineTop: top, lineBottom: top + line.Rect.H, atOpen: atOpen,
		lineEnd: after >= end || strings.TrimSpace(item.value[after:end]) == "",
		blockAbove: p.layoutKey.mode == ktory.TranslationMode && row.kind != ktory.SpeakerDeclaration &&
			item.field == ktory.TranslationField && line.Start == 0,
	}
}

type pairInk struct {
	layout *ui.TextLayout
	span   ui.TextInputRange
	box    ui.Rect
	ok     bool
}

func (ink *pairInk) measure(item paperText, span ui.TextInputRange, symbol rune) (ui.Rect, bool) {
	if ink.layout == item.layout && ink.span == span {
		return ink.box, ink.ok
	}
	ink.layout, ink.span = item.layout, span
	ink.box, ink.ok = item.layout.InkBounds(span)
	if !ink.ok {
		if rects := item.layout.SelectionRects(span); len(rects) > 0 {
			ink.box, ink.ok = rects[0], true
			switch {
			case strings.ContainsRune("「『（【《〈“", symbol):
				ink.box.X += ink.box.W / 2
				ink.box.W /= 2
			case strings.ContainsRune("」』）】》〉”", symbol):
				ink.box.W /= 2
			}
		}
	}
	return ink.box, ink.ok
}

func (p *paper) pairFrame(symbol ktory.PairSymbolRange, atOpen bool, ink *pairInk) (ui.Rect, pairKeycapAnchor, bool) {
	row, item, start, ok := p.pairText(symbol.Start)
	if !ok {
		return ui.Rect{}, pairKeycapAnchor{}, false
	}
	end, ok := item.index(symbol.End)
	if !ok || end <= start {
		return ui.Rect{}, pairKeycapAnchor{}, false
	}
	if end > start+1 && item.value[start] == '\\' {
		start++ // The escape is part of the edit, but the frame marks the symbol.
	}
	r := item.displayRange(start, end)
	ch, _ := utf8.DecodeRuneInString(item.value[start:end])
	box, inkOK := ink.measure(item, r, ch)
	line, lineOK := item.pairLine(start, ui.TextDownstream)
	if !inkOK || !lineOK {
		return ui.Rect{}, pairKeycapAnchor{}, false
	}
	caret, _ := item.bound(start, ui.TextDownstream)
	width := max(10, box.W+4)
	frame := ui.Rect{X: row.shiftX() + item.x + box.X + (box.W-width)/2, Y: row.y + caret.Y, W: width, H: caret.H}
	x := frame.X
	if !atOpen {
		x += frame.W
	}
	return frame, p.pairAnchor(row, item, line, end, x, atOpen), true
}

func (p *paper) drawPairFrames(out *ui.Painter, viewport ui.Rect, coord float32) {
	state := &p.pairCues.deletion
	if alpha := float32(state.opacity.Value); alpha > 0 {
		danger := errorInk(p.palette.dark)
		for _, rect := range state.frames {
			box := offsetRect(rect, viewport.X, coord)
			out.Fill(box, danger.Alpha(.10*alpha), 3)
			left, top, right, bottom := box.X, box.Y, box.X+box.W, box.Y+box.H
			path := new(ui.Path).MoveTo(left+3, top).LineTo(right-3, top).
				QuadTo(right, top, right, top+3).LineTo(right, bottom-3).
				QuadTo(right, bottom, right-3, bottom).LineTo(left+3, bottom).
				QuadTo(left, bottom, left, bottom-3).LineTo(left, top+3).
				QuadTo(left, top, left+3, top).Close()
			out.StrokePath(path, 1.5, danger.Alpha(alpha))
		}
	}
}

func (p *paper) drawPairHints(out *ui.Painter, viewport ui.Rect, coord float32) {
	tab := &p.pairCues.tab
	if alpha := float32(tab.opacity.Value); alpha > 0 {
		line := ui.Rect{X: viewport.X + float32(tab.x.Value), Y: coord + float32(tab.y.Value),
			W: 1, H: float32(tab.height.Value)}
		dashColor := p.palette.speaker.Alpha(.45 * alpha)
		for y := float32(0); y < line.H; y += 4 {
			out.Fill(ui.Rect{X: line.X, Y: line.Y + y, W: line.W, H: min(2, line.H-y)}, dashColor, 0)
		}
		anchor := pairKeycapAnchor{x: float32(tab.x.Value) + 1,
			lineTop: float32(tab.top.Value), lineBottom: float32(tab.bottom.Value),
			lineEnd: tab.lineEnd, blockAbove: tab.blockAbove}
		p.drawKeycap(out, viewport, coord, anchor, ktory.Tab, alpha)
	}
	state := &p.pairCues.deletion
	if alpha := float32(state.opacity.Value); alpha > 0 {
		p.drawKeycap(out, viewport, coord, state.anchor, state.key, alpha)
	}
}

func keycapBox(anchor pairKeycapAnchor, width, right, viewTop float32) ui.Rect {
	x := anchor.x
	if !anchor.atOpen {
		x += 6
	}
	straddle := anchor.atOpen || !anchor.lineEnd
	if x+width > right {
		x = right - width
		straddle = true
	}
	y := (anchor.lineTop + anchor.lineBottom - keycapHeight) / 2
	if straddle {
		y = anchor.lineTop + 6 - keycapHeight
		if anchor.blockAbove || y < viewTop {
			y = anchor.lineBottom + 2
		}
	}
	return ui.Rect{X: x, Y: y, W: width, H: keycapHeight}
}

func (p *paper) drawKeycap(out *ui.Painter, viewport ui.Rect, coord float32, anchor pairKeycapAnchor, key ktory.Key, alpha float32) {
	text, width := p.keycapText(key)
	anchor.x += viewport.X
	anchor.lineTop += coord
	anchor.lineBottom += coord
	box := keycapBox(anchor, width, viewport.X+p.left+p.width-8, viewport.Y)
	p.paintKeycap(out, box, text, key, alpha)
}

func (p *paper) keycapText(key ktory.Key) (shapedText, float32) {
	width := float32(12) // The backspace icon is 12 × 8 DIPs.
	var text shapedText
	if key != ktory.Backspace {
		label := "Tab"
		if key == ktory.Delete {
			label = "Del"
		}
		text = p.shape(label, interfaceFont(10, keycapHeight, 400), 0, ui.Start)
		width = text.width
	}
	return text, max(18, width+10)
}

func (p *paper) paintKeycap(out *ui.Painter, box ui.Rect, text shapedText, key ktory.Key, alpha float32) {
	fill, color, border := p.palette.paper, p.palette.speaker, float32(.30)
	if key != ktory.Tab {
		color, border = errorInk(p.palette.dark), .45
		fill = color.Alpha(.08).Over(fill)
	}
	out.Fill(box, fill.Alpha(alpha), 4)
	out.Stroke(box, color.Alpha(border*alpha), 4, 1)
	if key == ktory.Backspace {
		drawBackspaceIcon(out, box.X+(box.W-12)/2, box.Y+(box.H-8)/2, color.Alpha(alpha))
	} else {
		out.TextLayout(text.layout, box.X+(box.W-text.width)/2, box.Y+(box.H-text.height)/2, color.Alpha(alpha))
	}
}

func drawBackspaceIcon(out *ui.Painter, x, y float32, color ui.Color) {
	path := new(ui.Path).MoveTo(x, y+4).LineTo(x+4, y).LineTo(x+10.5, y).
		QuadTo(x+12, y, x+12, y+1.5).LineTo(x+12, y+6.5).
		QuadTo(x+12, y+8, x+10.5, y+8).LineTo(x+4, y+8).Close().
		MoveTo(x+6, y+2.5).LineTo(x+9, y+5.5).
		MoveTo(x+9, y+2.5).LineTo(x+6, y+5.5)
	out.StrokePath(path, 1.2, color)
}
