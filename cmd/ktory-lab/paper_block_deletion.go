package main

import (
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
	"ktory-lab/motion"
)

type paperBlockDeletion struct {
	first, last *paperRow
	nestedEnd   bool
	box         ui.Rect
	key         ktory.Key
	opacity     motion.Spring
	confirmed   uint64
	collapsing  bool
}

func (p *paper) updateBlockDeletion(e *ktory.Editor, dt time.Duration) bool {
	frame := &p.blockDeletion
	hint := e.BlockDeletionHint()
	if hint.Key != 0 && p.focused && p.composed == nil {
		first, last, nestedEnd := p.blockDeletionRows(hint)
		if first != nil && last != nil {
			frame.first, frame.last, frame.nestedEnd = first, last, nestedEnd
			frame.key, frame.collapsing = hint.Key, false
			frame.confirmed = e.ConfirmedBlockDeletions()
			frame.box = p.blockDeletionBox()
			return p.stepPairOpacity(&frame.opacity, true, dt, pairDeleteIn)
		}
	}
	if confirmed := e.ConfirmedBlockDeletions(); frame.confirmed != confirmed {
		frame.confirmed = confirmed
		frame.collapsing = frame.first != nil && frame.first.exiting
		if !frame.collapsing {
			frame.opacity.Snap(0)
		}
	}
	if frame.collapsing {
		frame.box = p.blockDeletionBox()
		if frame.first.opacity.Value == 0 || !frame.first.exiting {
			frame.opacity.Snap(0)
			frame.collapsing = false
		}
		// The exiting rows already drive the animation clock.
		return false
	}
	return p.stepPairOpacity(&frame.opacity, false, dt, pairDeleteIn)
}

func (p *paper) blockDeletionRows(hint ktory.BlockDeletionHint) (first, last *paperRow, nestedEnd bool) {
	if hint.ChoiceID != 0 {
		for _, group := range p.choices {
			if group.top.choiceID == hint.ChoiceID && !group.top.exiting {
				return group.top, group.bottom, false
			}
		}
		return nil, nil, false
	}
	for _, row := range p.rows {
		if row.exiting || row.rule || row.lineIndex < hint.StartLine || row.lineIndex >= hint.EndLine {
			continue
		}
		if first == nil {
			first = row
		}
		last = row
	}
	if first != nil {
		// A nested group at the tail includes its closing background padding.
		for _, group := range p.choices {
			if !group.top.exiting && group.top.lineIndex > hint.StartLine &&
				group.top.lineIndex < hint.EndLine && group.bottom.y > last.y {
				last, nestedEnd = group.bottom, true
			}
		}
	}
	return first, last, nestedEnd
}

func (p *paper) blockDeletionBox() ui.Rect {
	frame := &p.blockDeletion
	first, last := frame.first, frame.last
	var box ui.Rect
	if first.choice == ktory.ChoiceStart {
		box = (paperChoice{first, last}).scaledRect(p.s(choiceInset), p.s(choicePad))
	} else {
		left, right := first.x+first.shiftX(), first.right+first.shiftX()
		if first != last && (first.kind == ktory.Narration || first.kind == ktory.Dialogue) {
			// Performance can show an owned raw line to the left of its beat.
			for _, row := range p.rows {
				if row.rule || row.exiting != first.exiting || row.lineIndex <= first.lineIndex || row.lineIndex > last.lineIndex {
					continue
				}
				left = min(left, row.x+row.shiftX())
				right = max(right, row.right+row.shiftX())
			}
		}
		top := first.y
		height := float32(last.heightSpring.Value)
		bottom := last.y + height
		if frame.nestedEnd {
			bottom = last.y + height*p.s(choicePad)/last.height
		} else if last.trailing > 0 {
			bottom -= last.trailing * min(1, height/last.height)
		}
		if first.section {
			if first != last {
				left = min(left, p.left-p.s(18))
			}
			top += p.s(28) * float32(first.heightSpring.Value) / first.height
		}
		box = ui.Rect{X: left, Y: top, W: right - left, H: max(0, bottom-top)}
	}
	return ui.Rect{X: box.X - 4, Y: box.Y - 4, W: box.W + 8, H: box.H + 8}
}

func blockDeletionKeycap(frame, viewport ui.Rect, width float32) ui.Rect {
	top := frame.Y - keycapHeight/2
	if frame.H > viewport.H {
		top = viewport.Y
	}
	return ui.Rect{X: frame.X + frame.W - width, Y: top, W: width, H: keycapHeight}
}

func (p *paper) drawBlockDeletion(out *ui.Painter, viewport ui.Rect, coord float32, keycap bool) {
	frame := &p.blockDeletion
	alpha := float32(frame.opacity.Value)
	if frame.collapsing {
		alpha *= float32(frame.first.opacity.Value)
	}
	box := offsetRect(frame.box, viewport.X, coord)
	if alpha <= 0 || box.Y+box.H <= viewport.Y || box.Y >= viewport.Y+viewport.H {
		return
	}
	if keycap {
		text, width := p.keycapText(frame.key)
		p.paintKeycap(out, blockDeletionKeycap(box, viewport, width), text, frame.key, alpha)
		return
	}
	danger := errorInk(p.palette.dark)
	out.Fill(box, danger.Alpha(.08).Over(p.palette.paper).Alpha(alpha), 8)
	out.Stroke(box, danger.Alpha(.45*alpha), 8, 1)
}
