package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const dividerFadeDuration = 120 * time.Millisecond

type workspaceDivider struct {
	dragging, changed  bool
	grab, previewWidth float32
	highlighted        bool
	from               float32
	fadeStart          time.Time
}

func (d *workspaceDivider) highlight(now time.Time) (float32, bool) {
	target := float32(0)
	if d.highlighted {
		target = 1
	}
	elapsed := now.Sub(d.fadeStart)
	if d.fadeStart.IsZero() || elapsed >= dividerFadeDuration {
		return target, false
	}
	progress := float32(elapsed) / float32(dividerFadeDuration)
	return d.from + (target-d.from)*progress, true
}

func (a *lab) renderDivider(c *ui.Context, d *workspaceDivider, center, height float32, pal palette) {
	key := "preview-divider"
	if d == &a.projectDivider {
		key = "project-divider"
	}
	grip := ui.Box(c).Key(key).Absolute().Left(center-dividerGrip/2).Top(0).Size(dividerGrip, height).
		Role(ui.RoleNone).KeepFocus().IgnoreInput(a.sidebarMoving).Cursor(ui.CursorResizeEW).HandleInput(func(ev ui.InputEvent) bool {
		return a.dividerInput(d, ev)
	})
	if highlighted := grip.Hovered() || d.dragging; highlighted != d.highlighted {
		d.from, _ = d.highlight(c.Now())
		d.highlighted, d.fadeStart = highlighted, c.Now()
	}
	if a.reduceMotion(c) {
		d.fadeStart = time.Time{}
	}
	mix, moving := d.highlight(c.Now())
	if moving {
		c.AnimationFrame()
	}
	grip.Draw(func(p *ui.Painter, box ui.Rect) {
		width := dividerWidth + mix
		p.Fill(ui.Rect{X: box.X + (box.W-width)/2, Y: box.Y, W: width, H: box.H},
			pal.text.Alpha(.10+.18*mix), 0)
	})
}

func (a *lab) dividerInput(d *workspaceDivider, ev ui.InputEvent) bool {
	switch ev.Kind {
	case ui.InputPointerDown:
		if ev.Button == 0 && !ev.Canceled {
			d.grab, d.dragging, d.changed = ev.X, true, false
			d.previewWidth = a.windowWidth - a.previewOrigin()
			a.paper.stopViewportSlide()
			return true
		}
	case ui.InputPointerMove:
		if !d.dragging {
			return false
		}
		delta := ev.X - d.grab
		sidebar := a.projectSidebarWidth()
		if d == &a.projectDivider {
			width := a.clampProjectWidth(sidebar + delta)
			if width != sidebar {
				a.projectWidth, d.changed = width, true
				if a.splitShown {
					remaining := a.windowWidth - width
					preview := min(remaining-editorMinimum-dividerWidth, max(previewMinimum, d.previewWidth))
					a.previewFraction = preview / remaining
				}
			}
		} else {
			width := a.windowWidth - sidebar
			editor := min(width-previewMinimum-dividerWidth, max(editorMinimum, a.editorWidth+delta))
			if editor != a.editorWidth {
				a.previewFraction, d.changed = (width-editor-dividerWidth)/width, true
			}
		}
		return true
	case ui.InputPointerUp:
		if d.dragging && (ev.Button == 0 || ev.Canceled) {
			d.dragging = false
			if d.changed {
				a.persistFileState()
			}
			return true
		}
	}
	return false
}
