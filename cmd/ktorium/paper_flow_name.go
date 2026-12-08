package main

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/motion"
)

type paperFlowName struct {
	kind        ktory.FlowKind
	box         ui.Rect
	placeholder paperText
	issue       paperText
}

func (p *paper) flowNameRow(e *ktory.Editor, block ktory.Block, row paperRowLayout) paperRowLayout {
	cell, _ := block.Cell(ktory.FlowNameField)
	name := paperFlowName{kind: block.Flow}
	font := p.style(p.font, 15, 27, 400)
	issue := e.FlowError()
	nameInk := p.palette.text
	if issue != "" {
		nameInk = errorInk(p.palette.dark)
	}
	x, y, align := row.body+p.s(20), p.s(4), ui.Start
	if block.Flow == ktory.FlowSection {
		font = p.style(p.font, 14, 25, 500)
		y, align = p.s(28), ui.Center
		row.x, row.body, row.section = p.left, p.left, true
	}
	placeholder := block.Flow.Placeholder()
	minimum := max(p.shape(placeholder, font, 0, ui.Start).width+p.s(8), p.s(114))
	wanted := max(minimum, p.shape(cell.Text, font, 0, ui.Start).width+p.s(8))
	if row.section {
		wanted = min(wanted, max(1, p.width-p.s(98)))
		x = p.left + (p.width-wanted)/2
	} else {
		wanted = min(wanted, max(1, row.right-x-p.s(18)))
	}
	label := p.text(cell.Text, font, wanted, x, y, align, nameInk, ktory.FlowNameField)
	name.box = ui.Rect{X: x - p.s(3), Y: y - p.s(2), W: wanted + p.s(6), H: label.height + p.s(4)}
	if cell.Text == "" {
		name.placeholder = p.text(placeholder, font, wanted, x, y, align, p.palette.speaker.Alpha(.66), ktory.StopField)
	}
	row.height = y + label.height + p.s(8)
	if row.section {
		row.height += p.s(6)
	} else {
		kind := ktory.Jump
		color := p.palette.muted
		if block.Flow == ktory.FlowCall {
			kind, color = ktory.Call, p.palette.tags[ktory.Flow].text
		}
		row.flow = paperFlow{kind: kind, ink: ink{text: color}, leading: row.body + p.s(2),
			trailing: name.box.X + name.box.W + p.s(2), box: ui.Rect{Y: y, H: label.height}}
	}
	if issue != "" {
		x, w := row.body, max(1, row.right-row.body)
		name.issue = p.text(issue, p.style(p.font, 12, 18, 400), w, x, row.height-p.s(2), align, nameInk, ktory.StopField)
		row.height += name.issue.height
	}
	row.flowName, row.texts = name, []paperText{label}
	return row
}

func (p *paper) drawFlowName(out *ui.Painter, r paperRowLayout, x, y, alpha float32) {
	n := r.flowName
	box := offsetRect(n.box, x, y)
	color := p.palette.rule
	if n.issue.layout != nil {
		color = errorInk(p.palette.dark)
	}
	out.Stroke(box, color.Alpha(alpha), p.s(4), p.s(1))
	if n.placeholder.layout != nil {
		p.drawText(out, n.placeholder, x, y, alpha)
	}
	if n.issue.layout != nil {
		p.drawText(out, n.issue, x, y, alpha)
	}
}

func (p *paper) updateFlowShake(e *ktory.Editor, dt time.Duration) (moving, changed bool) {
	if p.flowEditor != e {
		p.flowEditor, p.flowRejected, p.flowFeedbackRow = e, 0, 0
		p.flowFeedback.Snap(0)
	}
	row := p.byID[e.Cursor.Block]
	active := e.Cursor.Field == ktory.FlowNameField || row != nil && row.choiceInput
	if rejected := e.FlowRejected(); p.flowRejected != rejected {
		p.flowRejected = rejected
		if active && !p.reduced {
			if p.flowFeedbackRow != e.Cursor.Block {
				p.flowFeedbackRow = e.Cursor.Block
				p.flowFeedback.Snap(0)
			}
			// A velocity impulse moves the field out and back without teleporting it.
			frequency := 2 * math.Pi / motion.Layout.Seconds()
			p.flowFeedback.Velocity = float64(p.s(4)) * math.E * frequency
			dt = 0
		}
	}
	if p.flowFeedback.Value != 0 || p.flowFeedback.Velocity != 0 {
		moving = step(&p.flowFeedback, 0, dt, motion.Layout, false, p.reduced || !active || p.flowFeedbackRow != e.Cursor.Block)
	}
	var target *paperRow
	if p.flowFeedback.Value != 0 {
		target = p.byID[p.flowFeedbackRow]
		if target == nil {
			// A rejected draft may still be visible while it exits.
			for _, row := range p.rows {
				if row.id == p.flowFeedbackRow {
					target = row
					break
				}
			}
		}
	}
	if previous := p.flowShakeRow; previous != nil && previous != target {
		previous.shake = 0
		changed = true
	}
	if target != nil {
		value := float32(p.flowFeedback.Value)
		changed = changed || target.shake != value
		target.shake = value
	}
	p.flowShakeRow = target
	return moving, changed
}
