package main

import (
	"sort"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
	"ktory-lab/motion"
)

const (
	transferFadeIn  = 90 * time.Millisecond
	transferFadeOut = 200 * time.Millisecond
)

type transferFragment struct {
	hit        ui.Rect
	underlineY float32
}

type paperTransfer struct {
	target    int
	fragments []transferFragment
}

func (p *paper) transferLink(block ktory.Block, row paperRowLayout, target int) paperTransfer {
	link := paperTransfer{target: target}
	if row.flow.kind != 0 {
		label := row.texts[len(row.texts)-1]
		box := row.flow.box
		box.X, box.W = row.flow.leading, label.x+label.width-row.flow.leading
		link.fragments = []transferFragment{{box, label.y + label.lines[0].Baseline + p.s(2)}}
		return link
	}
	if !row.raw {
		return paperTransfer{}
	}
	label := row.texts[0]
	cell, _ := block.Cell(ktory.RawField)
	start, end := block.Line.ContentStart-cell.Start, block.Line.BodyEnd-cell.Start
	for _, box := range label.selectionRects(start, end) {
		underline := box.Y + box.H - p.s(2)
		for _, line := range label.lines {
			if box.Y >= line.Rect.Y && box.Y < line.Rect.Y+line.Rect.H {
				underline = line.Baseline + p.s(2)
				break
			}
		}
		link.fragments = append(link.fragments, transferFragment{offsetRect(box, label.x, label.y), label.y + underline})
	}
	return link
}

type paperPointerHit struct {
	row                        *paperRow
	transfer, call, multiline  bool
	repeat, stale, acknowledge bool
}

func (p *paper) pointerTargetAt(x, y float32) paperPointerHit {
	y += p.scrollY()
	// Rows that are sliding out of their document position are indexed
	// separately so the remaining hit areas stay ordered by height.
	for i := len(p.slidingPointerRows) - 1; i >= 0; i-- {
		if hit := p.slidingPointerRows[i].pointerTargetAt(x, y, p.left-p.s(8)); hit.row != nil {
			return hit
		}
	}
	i := sort.Search(len(p.pointerRows), func(i int) bool {
		row := p.pointerRows[i]
		return y < row.y+float32(row.heightSpring.Value)
	})
	if i < len(p.pointerRows) {
		return p.pointerRows[i].pointerTargetAt(x, y, p.left-p.s(8))
	}
	return paperPointerHit{}
}

func (r *paperRow) pointerTargetAt(x, y, left float32) paperPointerHit {
	x, y = x-r.shiftX(), y-r.y
	if y < 0 || y >= float32(r.heightSpring.Value) {
		return paperPointerHit{}
	}
	hit := paperPointerHit{row: r}
	hit.stale = r.staleHint != "" && x >= left && x <= r.right && y < float32(r.heightSpring.Value)-r.trailing
	hit.acknowledge = contains(r.acknowledge, x, y)
	hit.call = r.flow.description != "" && contains(r.flow.box, x, y)
	hit.repeat = r.repeat && contains(r.repeatIcon, x, y)
	hit.multiline = contains(r.multilineLink, x, y)
	for _, fragment := range r.transfer.fragments {
		if contains(fragment.hit, x, y) {
			hit.transfer = true
			break
		}
	}
	if hit.call || hit.repeat || hit.multiline || hit.transfer || hit.stale || hit.acknowledge {
		return hit
	}
	return paperPointerHit{}
}

func (p *paper) overPopup(x, y float32) bool {
	return (p.popup.open || p.popup.opacity > 0) && contains(p.popup.box, x, y)
}

func (a *lab) transferLinksEnabled(mods ui.Modifiers) bool {
	switch a.doc.Editor.Mode {
	case ktory.Writing, ktory.TranslationMode:
		return true
	case ktory.Performance:
		return mods&ui.Cmd != 0 || a.window == nil && mods&ui.Ctrl != 0
	}
	return false
}

func (a *lab) paperPointer(x, y float32, over bool, mods ui.Modifiers) (ui.Cursor, paperPointerHit) {
	p := &a.paper
	if !over || a.menu.open || a.files.confirm != nil {
		return ui.CursorText, paperPointerHit{}
	}
	if p.overPopup(x, y) {
		if _, ok := p.candidateAt(x, y); ok {
			return ui.CursorPointer, paperPointerHit{}
		}
		return ui.CursorDefault, paperPointerHit{}
	}
	if p.previewMarkerHit(x, y) {
		return ui.CursorPointer, paperPointerHit{}
	}
	hit := p.pointerTargetAt(x, y)
	hit.transfer = hit.transfer && a.client.marked == nil && a.transferLinksEnabled(mods)
	if hit.transfer || hit.multiline || hit.acknowledge {
		return ui.CursorPointer, hit
	}
	return ui.CursorText, hit
}

type paperFade struct {
	active      bool
	since       time.Time
	from, value float64
}

func (fade *paperFade) step(active bool, now time.Time, duration time.Duration, instant bool) bool {
	target := 0.
	if active {
		target = 1
	}
	if instant {
		*fade = paperFade{active: active, from: target, value: target}
		return false
	}
	if active != fade.active {
		fade.active, fade.since, fade.from = active, now, fade.value
	}
	if fade.value == target {
		return false
	}
	progress := motion.EaseOut(now.Sub(fade.since), duration)
	fade.value = fade.from + (target-fade.from)*progress
	return fade.value != target
}

func (p *paper) updateTransferHover(hovered int, now time.Time) bool {
	if hovered != 0 {
		if p.transferHovers == nil {
			p.transferHovers = make(map[int]paperFade)
		}
		if _, exists := p.transferHovers[hovered]; !exists {
			p.transferHovers[hovered] = paperFade{}
		}
	}
	moving := false
	for id, hover := range p.transferHovers {
		active := id == hovered
		duration := transferFadeOut
		if active {
			duration = transferFadeIn
		}
		moving = hover.step(active, now, duration, p.reduced) || moving
		if !active && hover.value == 0 {
			delete(p.transferHovers, id)
		} else {
			p.transferHovers[id] = hover
		}
	}
	return moving
}

func (p *paper) drawTransferUnderline(out *ui.Painter, link paperTransfer, x, y, alpha float32) {
	for _, fragment := range link.fragments {
		line := ui.Rect{X: x + fragment.hit.X, Y: y + fragment.underlineY, W: fragment.hit.W, H: p.s(1)}
		out.Fill(line, p.palette.text.Alpha(alpha), 0)
	}
}

func (a *lab) followTransfer(ev ui.InputEvent) bool {
	p, e := &a.paper, a.doc.Editor
	if !a.transferLinksEnabled(ev.Mods) || p.overPopup(ev.X, ev.Y) {
		return false
	}
	hit := p.pointerTargetAt(ev.X, ev.Y)
	if !hit.transfer {
		return false
	}
	pos := ktory.Position{Block: hit.row.transfer.target, Field: ktory.StopField}
	switch e.Mode {
	case ktory.Performance:
		pos.Field = ktory.RawField
	case ktory.TranslationMode:
		sectionLine := e.SourceLineIndex(pos.Block)
		for _, block := range e.Blocks {
			if block.Line.SectionStart != sectionLine || block.LineIndex <= sectionLine {
				continue
			}
			if cell, ok := block.Cell(ktory.TranslationField); ok && cell.Editable {
				pos = ktory.Position{Block: block.ID, Field: ktory.TranslationField}
				break
			}
		}
	}
	a.dragging, p.dragging, p.verticalSet = false, false, false
	p.affinity = ui.TextDownstream
	p.manual = time.Time{}
	p.edge.Snap(0)
	if e.Mode == ktory.TranslationMode && pos.Field == ktory.StopField {
		if box, middle, ok := p.documentGeometry(pos); ok {
			p.pointerAction(ev.Time)
			p.slideTo(box, middle, false)
		}
	} else {
		e.SetCursor(pos, false)
		p.userAction(ev.Time, false)
	}
	return true
}
