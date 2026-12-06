package main

import (
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
	"ktory-lab/motion"
)

type sectionRule struct {
	start, end, lastEnd  float32
	lastRow, previousRow int
	seen                 bool
	alpha, adjustment    motion.Spring
}

func (p *paper) updateSectionRules(e *ktory.Editor, dt time.Duration) bool {
	if p.sectionRules == nil {
		p.sectionRules = make(map[int]*sectionRule)
	}
	for _, rule := range p.sectionRules {
		rule.seen = false
		rule.lastRow = 0
	}
	for _, row := range p.rows {
		if row.sectionID == 0 {
			continue
		}
		height := float32(max(0, row.heightSpring.Value))
		bottom := row.y + height
		if row.kind == ktory.Section && row.id == row.sectionID {
			rule := p.sectionRules[row.id]
			if rule == nil {
				rule = &sectionRule{}
				p.sectionRules[row.id] = rule
			}
			// The writing heading has 14 px of spacing below the label.
			rule.start = bottom
			if row.section {
				rule.start -= p.s(14) * min(1, height/row.height)
			}
			rule.seen, rule.end = true, rule.start
		} else if rule := p.sectionRules[row.sectionID]; rule != nil && rule.seen {
			if row.trailing > 0 {
				bottom -= row.trailing * min(1, height/row.height)
			}
			rule.end, rule.lastRow = bottom, row.id
		}
	}
	active := 0
	if row := p.byID[e.Cursor.Block]; row != nil {
		active = row.sectionID
	}
	instant := p.reduced || !p.ready
	moving := false
	for id, rule := range p.sectionRules {
		if !rule.seen {
			delete(p.sectionRules, id)
			continue
		}
		if !instant && rule.previousRow != 0 && rule.previousRow != rule.lastRow {
			// A draft can move across a section boundary without collapsing.
			// Continue from the former endpoint when the last owned row changes.
			if _, stillVisible := p.byID[rule.previousRow]; stillVisible {
				rule.adjustment.Value = float64(rule.lastEnd - rule.end)
			}
		}
		rule.previousRow = rule.lastRow
		moving = step(&rule.adjustment, 0, dt, motion.Layout, false, instant) || moving
		rule.lastEnd = rule.end + float32(rule.adjustment.Value)
		alpha := 0.0
		if rule.lastRow != 0 {
			alpha = .10
			if id == active {
				alpha = .28
			}
		}
		period := motion.Control
		if alpha > rule.alpha.Value {
			period = motion.Press
		}
		moving = step(&rule.alpha, alpha, dt, period, true, instant) || moving
	}
	return moving
}

func (p *paper) drawSectionRules(out *ui.Painter, viewport ui.Rect) {
	for _, rule := range p.sectionRules {
		if rule.lastEnd > rule.start && rule.alpha.Value > 0 {
			out.Fill(ui.Rect{X: viewport.X + p.left - p.s(18), Y: viewport.Y - p.scrollY() + rule.start,
				W: p.s(1), H: rule.lastEnd - rule.start}, p.palette.text.Alpha(float32(rule.alpha.Value)), 0)
		}
	}
}
