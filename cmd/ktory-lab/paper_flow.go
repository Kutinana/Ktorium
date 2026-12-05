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
	field := ktory.StopField
	if e.Mode == ktory.Performance {
		field = ktory.RawField
		marker := "->"
		if kind == ktory.Call {
			marker = "=>"
		}
		p.addMarker(&row, marker, height)
	} else {
		row.stop = true
	}
	leading := p.s(17)
	font := p.style(p.font, size, height, 400)
	available := max(1, room-2*pad-leading-tail)
	visible := p.ellipsize(word, font, available)
	label := p.text(visible, font, available, row.body+pad+leading, 0, ui.Start, color, field)
	if cell, ok := block.Cell(ktory.RawField); ok {
		label.origin = max(0, block.Line.BodyStart-cell.Start)
		label.atomic = visible != word || kind != ktory.Call && kind != ktory.Jump
		label.sourceLen = block.Line.BodyEnd - block.Line.BodyStart
	}
	row.texts = append(row.texts, label)
	row.height = max(p.s(height), label.height)
	row.flow = paperFlow{kind: kind, ink: ink{fill, color}, leading: row.body + pad,
		description: description, trailing: label.x + label.width + p.s(6),
		box: ui.Rect{X: row.body, Y: p.s(2), W: min(room, 2*pad+leading+label.width+tail), H: row.height - p.s(4)}}
	return row
}

func (p *paper) drawFlow(out *ui.Painter, flow paperFlow, x, y, alpha float32) {
	if flow.kind == 0 {
		return
	}
	if flow.kind == ktory.Call {
		out.Fill(offsetRect(flow.box, x, y), flow.ink.fill.Alpha(alpha), p.s(6))
	}
	mid := y + flow.box.Y + flow.box.H/2
	p.drawFlowArrow(out, flow.kind, x+flow.leading, mid, flow.ink.text.Alpha(alpha))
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
}

func (a *lab) renderCallTooltip(c *ui.Context, x, y float32, over bool, width float32, pal palette) {
	if !over || a.menu.open || a.files.confirm != nil {
		a.chrome.call = callHover{}
		return
	}
	docY := y + a.paper.scrollY()
	for _, row := range a.paper.rows {
		if row.flow.description == "" || row.exiting {
			continue
		}
		r := offsetRect(row.flow.box, row.shiftX(), row.y)
		if !r.Contains(x, docY) {
			continue
		}
		if a.chrome.call.block != row.id {
			a.chrome.call = callHover{row.id, a.now}
		}
		if remain := 600*time.Millisecond - a.now.Sub(a.chrome.call.at); remain > 0 {
			c.After(remain)
		} else {
			chromeTooltip(c, r.X+r.W+6, y+a.chrome.paperTop, width, row.flow.description, pal)
		}
		return
	}
	a.chrome.call = callHover{}
}
