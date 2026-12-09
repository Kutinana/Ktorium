package main

import (
	"github.com/egoist/mygo/ui"
	"ktorium/internal/locale"
)

type previewBadge struct {
	label  previewText
	bounds ui.Rect
	radius float32
}

func untranslatedLocale(actual, requested string) bool {
	return requested != "" && !locale.MatchesPrimary(actual, requested)
}

func untranslatedColor(dark bool) ui.Color {
	if dark {
		return ui.Hex("#D9A05B")
	}
	return ui.Hex("#B07A2E")
}

func previewTextWithBadge(value string, font ui.Font, width, x, y, zoom float32, untranslated bool) (previewText, previewBadge) {
	return layoutTextWithBadge(newPreviewProse, value, font, width, x, y, zoom, untranslated)
}

func layoutTextWithBadge(shape func(string, ui.Font, float32, float32, float32) previewText, value string, font ui.Font, width, x, y, zoom float32, untranslated bool) (previewText, previewBadge) {
	text := shape(value, font, width, x, y)
	if !untranslated {
		return text, previewBadge{}
	}
	label := newPreviewText(messages().PreviewUntranslated(), interfaceFont(11*zoom, 15*zoom, 400), 0, 0, 0)
	gap, inset := 6*zoom, 5*zoom
	badgeWidth := label.box.W + 2*inset
	last := func(text previewText) ui.Rect {
		if text.layout == nil {
			return ui.Rect{}
		}
		lines := text.layout.Lines()
		if len(lines) == 0 {
			return ui.Rect{H: text.box.H}
		}
		return lines[len(lines)-1].Rect
	}
	line := last(text)
	if line.X+line.W+gap+badgeWidth > width {
		// Shape the fallback again with space for the marker at the end.
		text = shape(value, font, max(1, width-gap-badgeWidth), x, y)
		line = last(text)
	}
	bounds := ui.Rect{X: x + line.X + line.W + gap,
		Y: y + line.Y + (line.H-label.box.H)/2, W: badgeWidth, H: label.box.H}
	label.box.X, label.box.Y = bounds.X+inset, bounds.Y
	return text, previewBadge{label: label, bounds: bounds, radius: 4 * zoom}
}

func (b previewBadge) draw(out *ui.Painter, x, y, opacity float32, dark bool) {
	if b.label.layout == nil {
		return
	}
	color := untranslatedColor(dark)
	out.Fill(offsetRect(b.bounds, x, y), color.Alpha(.12*opacity), b.radius)
	paintPreviewText(out, b.label, x, y, color.Alpha(opacity))
}
