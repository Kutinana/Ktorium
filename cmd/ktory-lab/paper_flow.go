package main

import (
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
)

type paperFlow struct {
	kind        ktory.Kind
	box         ui.Rect
	ink         ink
	leading     float32
	trailing    float32
	description string
}

func (p *paper) transferRow(e *ktory.Editor, block ktory.Block, row paperRowLayout, room float32) paperRowLayout {
	kind := block.Kind
	word := lineSlice(e, block.Line.BodyStart, block.Line.BodyEnd)
	label, flow := p.transferLabel(kind, word, row.body, 0, room)
	field := ktory.StopField
	if e.Mode == ktory.Performance {
		field = ktory.RawField
		marker := "->"
		if kind == ktory.Call {
			marker = "=>"
		}
		p.addMarker(&row, marker, label.font.LineHeight/p.zoom)
	} else {
		row.stop = true
	}
	label.field = field
	if cell, ok := block.Cell(ktory.RawField); ok {
		label.origin = max(0, block.Line.BodyStart-cell.Start)
		label.atomic = label.value != word || kind != ktory.Call && kind != ktory.Jump
		label.sourceLen = block.Line.BodyEnd - block.Line.BodyStart
	}
	row.texts = append(row.texts, label)
	row.height = flow.box.H + p.s(4)
	row.flow = flow
	return row
}

func (p *paper) transferLabel(kind ktory.Kind, word string, x, y, room float32) (paperText, paperFlow) {
	color := p.palette.muted
	size, height := float32(15), float32(27)
	if kind != ktory.Call && kind != ktory.Jump {
		size, height = 14, 25
	}
	pad, tail := float32(0), float32(0)
	var fill ui.Color
	var description string
	switch kind {
	case ktory.Call:
		flow := p.palette.tags[ktory.Flow]
		color, fill = flow.text, flow.fill
		pad, tail = p.s(8), p.s(19)
		description = "进入 " + word + "，演完回到这里"
	case ktory.Return:
		color = p.palette.tags[ktory.Flow].text.Alpha(.80)
		word = "返回"
	case ktory.EndJump:
		color = p.palette.speaker.Alpha(.60)
		word = "结束"
	case ktory.Break:
		word = "退出循环"
	}
	leading := p.s(17)
	font := p.style(p.font, size, height, 400)
	available := max(1, room-2*pad-leading-tail)
	visible := p.ellipsize(word, font, available)
	label := p.text(visible, font, available, x+pad+leading, y, ui.Start, color, ktory.StopField)
	flow := paperFlow{kind: kind, ink: ink{fill, color}, leading: x + pad,
		description: description, trailing: label.x + label.width + p.s(6),
		box: ui.Rect{X: x, Y: y + p.s(2), W: min(room, 2*pad+leading+label.width+tail), H: max(p.s(height), label.height) - p.s(4)}}
	return label, flow
}

func (p *paper) addOptionTransfer(row *paperRowLayout, option paperText, transfer ktory.OptionTransfer) {
	if transfer.Kind == 0 {
		return
	}
	room := max(1, row.right-row.body)
	label, flow := p.transferLabel(transfer.Kind, transfer.Target, row.body, 0, room)
	x, y := row.body, float32(0)
	if len(option.lines) > 0 {
		last := option.lines[len(option.lines)-1].Rect
		x = option.x + last.X + last.W + p.s(10)
		y = option.y + last.Y + (last.H-label.height)/2
		end := option.y + option.height
		if badge := row.sourceBadge; badge != nil {
			x = max(x, badge.bounds.X+badge.bounds.W+p.s(10))
			end = max(end, badge.bounds.Y+badge.bounds.H)
		}
		if x+flow.box.W > row.right || end > option.y+option.height {
			x, y = row.body, end
		}
	}
	label.x += x - row.body
	label.y += y
	flow.leading += x - row.body
	flow.trailing += x - row.body
	flow.box = offsetRect(flow.box, x-row.body, y)
	flow.description = ""
	row.flow = flow
	row.texts = append(row.texts, label)
	row.height = max(row.height, y+label.height, flow.box.Y+flow.box.H+p.s(2))
}

func (p *paper) drawFlow(out *ui.Painter, flow paperFlow, x, y, alpha, hover float32) {
	if flow.kind == 0 {
		return
	}
	if flow.kind == ktory.Call {
		out.Fill(offsetRect(flow.box, x, y), flow.ink.fill.Alpha(alpha), p.s(6))
	}
	mid := y + flow.box.Y + flow.box.H/2
	p.drawFlowArrow(out, flow.kind, x+flow.leading, mid, flow.ink.text.Mix(p.palette.text, hover).Alpha(alpha))
	if flow.kind == ktory.Call {
		p.drawFlowArrow(out, ktory.Return, x+flow.trailing, mid, flow.ink.text.Alpha(.55*alpha))
	}
}

func (p *paper) drawFlowArrow(out *ui.Painter, kind ktory.Kind, x, y float32, color ui.Color) {
	line := func(x0, y0, x1, y1 float32) {
		out.StrokePolyline([][2]float32{{x + p.s(x0), y + p.s(y0)}, {x + p.s(x1), y + p.s(y1)}}, p.s(1.25), color)
	}
	switch kind {
	case ktory.Jump:
		line(0, 0, 12, 0)
		line(8, -4, 12, 0)
		line(12, 0, 8, 4)
	case ktory.Call:
		line(0, -2, 10, -2)
		line(0, 2, 10, 2)
		line(7, -5, 12, 0)
		line(12, 0, 7, 5)
	case ktory.Return:
		line(1, 0, 10, 0)
		line(10, 0, 10, -4)
		line(1, 0, 4, -3)
		line(1, 0, 4, 3)
	case ktory.EndJump:
		out.Fill(ui.Rect{X: x + p.s(3), Y: y - p.s(3), W: p.s(6), H: p.s(6)}, color, 0)
	case ktory.Break:
		line(2, 3, 10, 3)
		line(10, 3, 10, -4)
		line(10, -4, 7, -1)
		line(10, -4, 13, -1)
	}
}

type callHover struct {
	block int
	at    time.Time
	text  string
}

func (a *lab) renderPaperTooltip(c *ui.Context, width float32, pal palette) {
	hit := a.chrome.paperHover
	if (!hit.call && !hit.repeat && !hit.stale) || a.menu.open || a.files.confirm != nil {
		a.chrome.call = callHover{}
		return
	}
	row := hit.row
	anchor, text := row.flow.box, row.flow.description
	delay := 600 * time.Millisecond
	if hit.stale {
		anchor, text = ui.Rect{X: a.paper.left}, row.staleHint
		delay = 500 * time.Millisecond
	} else if hit.repeat {
		anchor, text = row.repeatIcon, "可重复选"
	}
	if a.chrome.call.block != row.id || a.chrome.call.text != text {
		a.chrome.call = callHover{row.id, a.now, text}
	}
	if remain := delay - a.now.Sub(a.chrome.call.at); remain > 0 {
		c.After(remain)
	} else if hit.stale {
		// Sit in the empty margin right of the beat so the hint never covers any text.
		y := a.paper.viewportTop + row.y - a.paper.scrollY()
		chromeTooltip(c, row.shiftX()+row.right+12, y, width, text, pal)
	} else {
		chromeTooltip(c, row.shiftX()+anchor.X+anchor.W+6, a.chrome.paperHoverY+a.paper.viewportTop, width, text, pal)
	}
}
