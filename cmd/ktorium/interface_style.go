package main

import (
	"runtime"

	"github.com/egoist/mygo/ui"
)

func interfaceFontFamily() string {
	switch runtime.GOOS {
	case "windows":
		return "Segoe UI, Microsoft YaHei UI, Malgun Gothic"
	case "darwin":
		// Core Text exposes SF Pro through its system UI font.
		return "system-ui, PingFang SC"
	default:
		return "system-ui"
	}
}

func interfaceFont(size, line float32, weight int) ui.Font {
	return styled(ui.Font{Family: interfaceFontFamily()}, size, line, weight)
}

const (
	dropdownHeight  float32 = 28
	dropdownRadius  float32 = 8
	dropdownPadding float32 = 10
	dropdownGap     float32 = 6
	dropdownArrowW  float32 = 8
	dropdownArrowH  float32 = 5
)

func languageLabel(value string, limit float32) previewText {
	font := interfaceFont(13, 18, 400)
	label := newPreviewText(value, font, 0, 0, 0)
	if limit > 0 && label.box.W > limit {
		label = previewSingleLine(value, font, limit, 0, 0)
	}
	if label.layout != nil {
		if lines := label.layout.Lines(); len(lines) > 0 {
			// Align Han and Latin labels even if their font metrics differ.
			label.box.Y = 18 - lines[0].Baseline
		}
	}
	return label
}

func languageButtonLabel(value string, arrow bool, minimum, limit, padding float32) (previewText, float32) {
	arrowSpace := float32(0)
	if arrow {
		arrowSpace = dropdownGap + dropdownArrowW
	}
	extra := 2*padding + arrowSpace
	available := limit
	if limit > 0 {
		available = max(1, limit-extra)
	}
	label := languageLabel(value, available)
	width := max(minimum, label.box.W+extra)
	label.box.X = (width - label.box.W - arrowSpace) / 2
	return label, width
}

func paintLanguageLabel(out *ui.Painter, box ui.Rect, label previewText, arrow bool, color ui.Color) {
	paintPreviewText(out, label, box.X, box.Y, color)
	if arrow {
		x := box.X + label.box.X + label.box.W + dropdownGap
		y := box.Y + (box.H-dropdownArrowH)/2
		var triangle ui.Path
		triangle.MoveTo(x, y).LineTo(x+dropdownArrowW, y).
			LineTo(x+dropdownArrowW/2, y+dropdownArrowH).Close()
		out.FillPath(&triangle, color)
	}
}

func paintLanguageDropdown(out *ui.Painter, box ui.Rect, label previewText, hover, alpha float32, pal palette) {
	out.Fill(box, pal.text.Alpha((.05+.04*hover)*alpha), dropdownRadius)
	paintLanguageLabel(out, box, label, true, pal.text.Alpha(alpha))
}
