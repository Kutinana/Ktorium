package main

import (
	"iter"
	"sort"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/motion"
)

type deletionFrame struct {
	first, last *paperRow
	rows        []*paperRow
	groups      []paperChoice
	box         ui.Rect
}

type paperBlockDeletion struct {
	frames     []deletionFrame
	key        ktory.Key
	opacity    motion.Spring
	confirmed  uint64
	collapsing bool
	editor     *ktory.Editor
	layout     uint64
	ranges     []ktory.LineRange
}

func (p *paper) updateBlockDeletion(e *ktory.Editor, dt time.Duration, geometryChanged bool) bool {
	frame := &p.blockDeletion
	hint := e.BlockDeletionHint()
	if hint.Key != 0 && p.focused && p.composed == nil {
		// The editor publishes immutable ranges for each confirmation.
		sameRanges := len(frame.ranges) == len(hint.Ranges) &&
			(len(hint.Ranges) == 0 || &frame.ranges[0] == &hint.Ranges[0])
		if frame.editor != e || frame.layout != p.rowLayoutVersion || !sameRanges {
			frame.frames = p.blockDeletionFrames(hint.Ranges, e)
			frame.editor, frame.layout, frame.ranges = e, p.rowLayoutVersion, hint.Ranges
		} else if geometryChanged {
			for i := range frame.frames {
				f := &frame.frames[i]
				f.box = p.blockDeletionBox(*f)
			}
		}
		frame.key, frame.collapsing = hint.Key, false
		frame.confirmed = e.ConfirmedBlockDeletions()
		return p.stepPairOpacity(&frame.opacity, len(frame.frames) > 0, dt)
	}
	frame.editor, frame.ranges = nil, nil
	if confirmed := e.ConfirmedBlockDeletions(); frame.confirmed != confirmed {
		frame.confirmed = confirmed
		frame.collapsing = true
	}
	if frame.collapsing {
		live := frame.frames[:0]
		for _, f := range frame.frames {
			if f.first.exiting && f.first.opacity.Value > 0 {
				f.box = p.blockDeletionBox(f)
				live = append(live, f)
			}
		}
		frame.frames = live
		if len(live) == 0 {
			frame.opacity.Snap(0)
			frame.collapsing = false
		}
		return false
	}
	moving := p.stepPairOpacity(&frame.opacity, false, dt)
	if frame.opacity.Value == 0 {
		frame.frames = nil
	}
	return moving
}

func (p *paper) blockDeletionFrames(ranges []ktory.LineRange, e *ktory.Editor) []deletionFrame {
	frames := make([]deletionFrame, len(ranges))
	frameAt := func(line int) *deletionFrame {
		i := sort.Search(len(ranges), func(i int) bool { return ranges[i].EndLine > line })
		if i == len(ranges) || ranges[i].StartLine > line {
			return nil
		}
		return &frames[i]
	}
	for _, row := range p.rows {
		if row.exiting || row.rule || row.id != e.SourceLineID(row.lineIndex) {
			continue
		}
		if f := frameAt(row.lineIndex); f != nil {
			if f.first == nil {
				f.first = row
			}
			f.last = row
			f.rows = append(f.rows, row)
		}
	}
	if e.Mode == ktory.Writing {
		for _, group := range p.choices {
			f := frameAt(group.top.lineIndex)
			if f == nil || group.top.exiting {
				continue
			}
			f.groups = append(f.groups, group)
			if f.first == nil || group.top.order < f.first.order {
				f.first = group.top
			}
			if f.last == nil || group.bottom.order > f.last.order {
				f.last = group.bottom
			}
		}
	}
	visible := frames[:0]
	for _, f := range frames {
		if f.first != nil {
			f.box = p.blockDeletionBox(f)
			visible = append(visible, f)
		}
	}
	return visible
}

func (p *paper) blockDeletionBox(f deletionFrame) ui.Rect {
	first, last := f.first, f.last
	left, right := first.x+first.shiftX(), first.right+first.shiftX()
	top := first.y
	height := float32(last.heightSpring.Value)
	bottom := last.y + height - last.trailing*min(1, height/last.height)
	if first.section {
		top += p.s(28) * float32(first.heightSpring.Value) / first.height
		if first != last {
			left = min(left, p.left-p.s(18))
		}
	}
	for _, row := range f.rows {
		// A crossed stop marker spans the paper; keep the frame at the text column.
		if row.stop && row != first {
			continue
		}
		left = min(left, row.x+row.shiftX())
		right = max(right, row.right+row.shiftX())
	}
	for _, group := range f.groups {
		box := group.scaledRect(p.s(choiceInset), p.s(choicePad))
		left, right = min(left, box.X), max(right, box.X+box.W)
		if first == group.top {
			top = box.Y
		}
		if last == group.bottom {
			bottom = box.Y + box.H
		}
	}
	return ui.Rect{X: left - 4, Y: top - 4, W: right - left + 8, H: max(0, bottom-top) + 8}
}

func blockDeletionKeycap(frame, viewport ui.Rect, width float32) ui.Rect {
	top := frame.Y - keycapHeight/2
	if frame.H > viewport.H || frame.Y < viewport.Y {
		top = viewport.Y
	}
	return ui.Rect{X: frame.X + frame.W - width, Y: top, W: width, H: keycapHeight}
}

func (p *paper) drawBlockDeletion(out *ui.Painter, viewport ui.Rect, coord float32, keycap bool) {
	frame := &p.blockDeletion
	for box, alpha := range frame.visibleBoxes(viewport, coord, keycap) {
		if keycap {
			text, width := p.keycapText(frame.key)
			p.paintKeycap(out, blockDeletionKeycap(box, viewport, width), text, frame.key, alpha)
			continue
		}
		danger := errorInk(p.palette.dark)
		out.Fill(box, danger.Alpha(.08).Over(p.palette.paper).Alpha(alpha), 8)
		out.Stroke(box, danger.Alpha(.45*alpha), 8, 1)
	}
}

// Source ranges are in paper order, so the first visible frame owns the keycap.
func (frame *paperBlockDeletion) visibleBoxes(viewport ui.Rect, coord float32, keycap bool) iter.Seq2[ui.Rect, float32] {
	return func(yield func(ui.Rect, float32) bool) {
		for _, f := range frame.frames {
			alpha := float32(frame.opacity.Value)
			if frame.collapsing {
				alpha *= float32(f.first.opacity.Value)
			}
			box := offsetRect(f.box, viewport.X, coord)
			if alpha > 0 && box.Y+box.H > viewport.Y && box.Y < viewport.Y+viewport.H {
				if !yield(box, alpha) || keycap {
					return
				}
			}
		}
	}
}
