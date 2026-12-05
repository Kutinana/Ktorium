package main

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
	"ktory-lab/motion"
)

const (
	previewErrorHeader float32 = 32
	previewErrorInset  float32 = 8
	previewErrorMax    float32 = .4
	previewCopiedFor           = 1500 * time.Millisecond
)

type previewErrorBar struct {
	issue                  coreError
	active, expanded       bool
	copiedUntil            time.Time
	height, opacity        motion.Spring
	scroll                 float32
	summary, detail        previewText
	closedArrow, openArrow previewText
	copyLabel, copiedLabel previewText
	copyBox                ui.Rect
}

func errorInk(dark bool) ui.Color {
	if dark {
		return ui.Hex("#E07A6B")
	}
	return ui.Hex("#B4473A")
}

func (b *previewErrorBar) set(issue coreError) {
	if !b.active || issue != b.issue {
		b.scroll, b.copiedUntil = 0, time.Time{}
	}
	b.issue, b.active = issue, true
}

func (b *previewErrorBar) dismiss() {
	b.active, b.expanded = false, false
	b.scroll, b.copiedUntil = 0, time.Time{}
}

func (b *previewErrorBar) fullMessage() string {
	if b.issue.Line > 0 {
		return fmt.Sprintf("第 %d 行，第 %d 列：%s", b.issue.Line, b.issue.Column, b.issue.Message)
	}
	return b.issue.Message
}

func (b *previewErrorBar) layout(left, width float32) {
	font := styled(scriptFont("zh"), 12, 16, 400)
	arrowFont := styled(scriptFont("zh"), 16, 20, 400)
	b.closedArrow = newPreviewText("›", arrowFont, 0, left, 5)
	b.openArrow = newPreviewText("⌄", arrowFont, 0, left, 5)
	textLeft := left + 18
	message := b.issue.Message
	if b.issue.Line > 0 {
		message = fmt.Sprintf("第 %d 行：%s", b.issue.Line, message)
	}
	b.summary = previewSingleLine(message, font, max(1, width-18), textLeft, 8)
	b.detail = newPreviewText(b.fullMessage(), font, max(1, width-18), textLeft, 0)
	b.copyLabel = newPreviewText("复制", font, 0, 0, 8)
	b.copiedLabel = newPreviewText("已复制", font, 0, 0, 8)
	buttonWidth := b.copiedLabel.box.W + 2*previewErrorInset
	b.copyBox = ui.Rect{X: left + width - buttonWidth, Y: 4, W: buttonWidth, H: 24}
	b.copyLabel.box.X = b.copyBox.X + (buttonWidth-b.copyLabel.box.W)/2
	b.copiedLabel.box.X = b.copyBox.X + previewErrorInset
}

func (b *previewErrorBar) rect(width, height float32) ui.Rect {
	cap := min(height, max(previewErrorHeader, height*previewErrorMax))
	h := min(cap, float32(max(0, b.height.Value)))
	return ui.Rect{Y: height - h, W: width, H: h}
}

func (b *previewErrorBar) animate(c *ui.Context, paneHeight float32, dt time.Duration, reduced bool) bool {
	height, opacity := 0.0, 0.0
	if b.active {
		height, opacity = float64(min(paneHeight, previewErrorHeader)), 1
		if b.expanded {
			height = float64(min(paneHeight*previewErrorMax, previewErrorHeader+b.detail.box.H+previewErrorInset))
		}
	}
	moving := step(&b.height, height, dt, motion.Control, false, reduced)
	moving = step(&b.opacity, opacity, dt, previewFade, true, reduced) || moving
	b.scrollBy(0, b.rect(0, paneHeight).H)
	if !b.copiedUntil.IsZero() {
		if wait := b.copiedUntil.Sub(c.Now()); wait > 0 {
			c.After(wait)
		} else {
			b.copiedUntil = time.Time{}
		}
	}
	return moving
}

func (b *previewErrorBar) scrollBy(delta, height float32) {
	body := max(0, height-previewErrorHeader)
	b.scroll = min(max(0, b.detail.box.H+previewErrorInset-body), max(0, b.scroll+delta))
}

func (b *previewErrorBar) draw(out *ui.Painter, viewport ui.Rect, dark bool) {
	bar := offsetRect(b.rect(viewport.W, viewport.H), viewport.X, viewport.Y)
	alpha := float32(b.opacity.Value)
	if bar.H <= 0 || alpha <= 0 {
		return
	}
	color := errorInk(dark)
	out.Clip(bar, 0, func() {
		out.Fill(bar, color.Alpha(.08*alpha), 0)
		out.Fill(ui.Rect{X: bar.X, Y: bar.Y, W: bar.W, H: 1}, color.Alpha(.25*alpha), 0)
		if !b.expanded {
			paintPreviewText(out, b.closedArrow, bar.X, bar.Y, color.Alpha(alpha))
			paintPreviewText(out, b.summary, bar.X, bar.Y, color.Alpha(alpha))
			return
		}
		paintPreviewText(out, b.openArrow, bar.X, bar.Y, color.Alpha(alpha))
		button := b.copyLabel
		if !b.copiedUntil.IsZero() {
			button = b.copiedLabel
		}
		out.Fill(offsetRect(b.copyBox, bar.X, bar.Y), color.Alpha(.08*alpha), 4)
		paintPreviewText(out, button, bar.X, bar.Y, color.Alpha(alpha))
		if bar.H > previewErrorHeader {
			body := ui.Rect{X: bar.X, Y: bar.Y + previewErrorHeader, W: bar.W, H: bar.H - previewErrorHeader}
			out.Clip(body, 0, func() {
				paintPreviewText(out, b.detail, body.X, body.Y-b.scroll, color.Alpha(alpha))
			})
		}
	})
}
