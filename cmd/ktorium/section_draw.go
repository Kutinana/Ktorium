package main

import (
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/motion"
)

type sectionRule struct {
	id                   int
	heading, tail        *paperRow
	start, end, lastEnd  float32
	lastRow, previousRow int
	moving               bool
	alpha, adjustment    motion.Spring
}

type paperSectionGeometry struct {
	layoutVersion uint64
	active        int
	ordered       []*sectionRule
	moving        []*sectionRule
	bounds        paperPaintBounds
	boundsDirty   bool
	endpointDirty bool
}

func (p *paper) reconcileSectionRules() {
	if p.sectionRules == nil {
		p.sectionRules = make(map[int]*sectionRule)
	}
	geometry := &p.sectionGeometry
	clear(geometry.ordered)
	geometry.ordered = geometry.ordered[:0]
	for _, rule := range p.sectionRules {
		rule.heading, rule.tail = nil, nil
		rule.lastRow = 0
	}
	for _, row := range p.rows {
		if row.sectionID == 0 {
			continue
		}
		if row.kind == ktory.Section && row.id == row.sectionID {
			rule := p.sectionRules[row.id]
			if rule == nil {
				rule = &sectionRule{id: row.id}
				p.sectionRules[row.id] = rule
			}
			if rule.heading == nil {
				geometry.ordered = append(geometry.ordered, rule)
			}
			rule.heading, rule.tail = row, nil
		} else if rule := p.sectionRules[row.sectionID]; rule != nil && rule.heading != nil {
			rule.tail, rule.lastRow = row, row.id
		}
	}
	for id, rule := range p.sectionRules {
		if rule.heading == nil {
			delete(p.sectionRules, id)
		}
	}
}

func (p *paper) updateSectionRules(e *ktory.Editor, dt time.Duration) bool {
	geometry := &p.sectionGeometry
	active := 0
	if row := p.byID[e.Cursor.Block]; row != nil {
		active = row.sectionID
	}
	layoutChanged := geometry.layoutVersion != p.rowLayoutVersion || !p.ready
	if layoutChanged {
		p.reconcileSectionRules()
		geometry.layoutVersion = p.rowLayoutVersion
		geometry.boundsDirty = true
	}
	instant := p.reduced || !p.ready
	if layoutChanged || p.rowPositionsChanged || geometry.endpointDirty {
		geometry.endpointDirty = false
		clear(geometry.moving)
		geometry.moving = geometry.moving[:0]
		for _, rule := range geometry.ordered {
			p.placeSectionRule(rule)
			if p.stepSectionRule(rule, active, dt, instant) {
				geometry.moving = append(geometry.moving, rule)
			}
		}
	} else {
		if active != geometry.active {
			for _, id := range [...]int{geometry.active, active} {
				if rule := p.sectionRules[id]; rule != nil && !rule.moving {
					geometry.moving = append(geometry.moving, rule)
				}
			}
		}
		moving := geometry.moving[:0]
		for _, rule := range geometry.moving {
			if p.stepSectionRule(rule, active, dt, instant) {
				moving = append(moving, rule)
			}
		}
		clear(geometry.moving[len(moving):])
		geometry.moving = moving
	}
	geometry.active = active
	return len(geometry.moving) > 0
}

func (p *paper) placeSectionRule(rule *sectionRule) {
	heading := rule.heading
	height := float32(max(0, heading.heightSpring.Value))
	start := heading.y + height
	// The writing heading has 14 px of spacing below the label.
	if heading.section {
		start -= p.s(14) * min(1, height/heading.height)
	}
	if start != rule.start {
		p.sectionGeometry.boundsDirty = true
	}
	rule.start, rule.end = start, start
	if tail := rule.tail; tail != nil {
		height := float32(max(0, tail.heightSpring.Value))
		rule.end = tail.y + height
		if tail.trailing > 0 {
			rule.end -= tail.trailing * min(1, height/tail.height)
		}
	}
}

func (p *paper) stepSectionRule(rule *sectionRule, active int, dt time.Duration, instant bool) bool {
	if !instant && rule.previousRow != 0 && rule.previousRow != rule.lastRow {
		// Continue from the former endpoint when a surviving draft moves
		// across a section boundary without collapsing.
		if _, stillVisible := p.byID[rule.previousRow]; stillVisible {
			rule.adjustment.Value = float64(rule.lastEnd - rule.end)
		}
	}
	rule.previousRow = rule.lastRow
	adjusting := step(&rule.adjustment, 0, dt, motion.Layout, false, instant)
	end := rule.end + float32(rule.adjustment.Value)
	if end != rule.lastEnd {
		p.sectionGeometry.boundsDirty = true
	}
	rule.lastEnd = end
	alpha := 0.0
	if rule.lastRow != 0 {
		alpha = .10
		if rule.id == active {
			alpha = .28
		}
	}
	period := motion.Control
	if alpha > rule.alpha.Value {
		period = motion.Press
	}
	rule.moving = step(&rule.alpha, alpha, dt, period, true, instant) || adjusting
	return rule.moving
}

func (p *paper) drawSectionRules(out *ui.Painter, viewport ui.Rect) {
	geometry := &p.sectionGeometry
	if geometry.boundsDirty {
		geometry.bounds.build(len(geometry.ordered), func(i int) paperPaintSpan {
			rule := geometry.ordered[i]
			return paperPaintSpan{rule.start, rule.lastEnd}
		})
		geometry.boundsDirty = false
	}
	coord := viewport.Y - p.scrollY()
	for i := range geometry.bounds.visible(viewport, coord) {
		rule := geometry.ordered[i]
		if rule.lastEnd > rule.start && rule.alpha.Value > 0 {
			out.Fill(ui.Rect{X: viewport.X + p.left - p.s(18), Y: coord + rule.start,
				W: p.s(1), H: rule.lastEnd - rule.start}, p.palette.text.Alpha(float32(rule.alpha.Value)), 0)
		}
	}
}
