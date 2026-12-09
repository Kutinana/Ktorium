package main

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// Stage geometry from §3. Font sizes retain subpixel precision when shaped.
const (
	stageFrameRadius  = 8
	stageStatusHeight = 28

	placeholderRadius      = .045
	placeholderLabelHeight = .044
	placeholderLabelInset  = .048
	placeholderFontSize    = .025
	stageLabelLeading      = 1.35

	portraitHeight           = 1.6
	portraitTop              = .04
	portraitLeftW            = .22
	portraitCenterW          = .50
	portraitRightW           = .78
	portraitRise             = .02
	portraitSilhouetteAspect = .4
	stageShakeDistance       = .04

	dialogueFontSize    = .034
	dialogueMinFont     = 12
	dialogueLeading     = 1.72
	translationGap      = .014
	translationFontSize = .026
	translationLeading  = 1.6
	nameFontSize        = .028
	nameTrackingEm      = .06

	optionWidthW   = .44
	optionGap      = .02
	optionFontSize = .03
	endFontSize    = .057
)

// stageFrame fits the picture and its fixed-height status strip in pane coordinates.
func stageFrame(width, height, toolbarBottom, errorHeight, aspect float32, buttons ui.Rect) ui.Rect {
	top := toolbarBottom + 8
	maxHeight := height - errorHeight - 12 - top - stageStatusHeight
	maxWidth := width - 2*previewSide
	if maxWidth <= 0 || maxHeight <= 0 || aspect <= 0 {
		return ui.Rect{}
	}
	centered := func(w float32) ui.Rect {
		h := min(maxHeight, w/aspect)
		return ui.Rect{X: (width - w) / 2, Y: top + (maxHeight-h)/2, W: w, H: h}
	}
	frame := centered(min(maxWidth, maxHeight*aspect))
	const gap = 8
	left, above := buttons.X-gap, buttons.Y-gap
	if buttons.W <= 0 || buttons.H <= 0 || frame.X+frame.W <= left || frame.Y+frame.H+stageStatusHeight <= above ||
		frame.X >= buttons.X+buttons.W+gap || frame.Y >= buttons.Y+buttons.H+gap {
		return frame
	}

	// Horizontal centering requires the same clearance on both sides.
	sideWidth := min(frame.W, 2*left-width)
	aboveHeight := min(frame.H, above-top-stageStatusHeight)
	aboveWidth := min(frame.W, aboveHeight*aspect)
	if aboveWidth > sideWidth && aboveWidth > 0 {
		return ui.Rect{X: (width - aboveWidth) / 2, Y: top, W: aboveWidth, H: aboveHeight}
	}
	if sideWidth > 0 {
		return centered(sideWidth)
	}
	return ui.Rect{}
}

// Layout uses DIPs, while the stage specification rounds at display resolution.
func (s *stageView) pixel(v float32) float32 {
	scale := s.pixelScale()
	return float32(math.Round(float64(v*scale))) / scale
}

func (s *stageView) pixelScale() float32 {
	if s.scale > 0 {
		return s.scale
	}
	return 1
}

func (s *stageView) dialogueRect(showSecondary bool) ui.Rect {
	frame := s.overlaySize()
	height := float32(.42)
	if showSecondary {
		height = .52
	}
	h := s.pixel(frame.H * height)
	return ui.Rect{Y: frame.H - h, W: frame.W, H: h}
}

func (s *stageView) overlaySize() ui.Rect {
	if s.overlayFrame.W > 0 && s.overlayFrame.H > 0 {
		return s.overlayFrame
	}
	return s.frame
}

func (s *stageView) overlayScale() (float32, float32) {
	ref := s.overlaySize()
	if ref.W <= 0 || ref.H <= 0 || s.frame.W <= 0 || s.frame.H <= 0 {
		return 1, 1
	}
	return s.frame.W / ref.W, s.frame.H / ref.H
}

func (s *stageView) overlayPoint(x, y float32) (float32, float32) {
	sx, sy := s.overlayScale()
	return (x - s.frame.X) / sx, (y - s.frame.Y) / sy
}

func portraitRect(frame ui.Rect, side int, aspect float32, pos stagePlacement) ui.Rect {
	centers := [...]float32{portraitLeftW, portraitCenterW, portraitRightW}
	h := frame.H * portraitHeight * float32(pos.Scale/100)
	w := h * aspect
	return ui.Rect{X: frame.X + frame.W*(centers[side]+float32(pos.X/100)) - w/2,
		Y: frame.Y + frame.H*(portraitTop+float32(pos.Y/100)), W: w, H: h}
}

func smoothstep(t float32) float32 {
	return t * t * (3 - 2*t)
}

func stageWipeGradient(from string, progress float32) ui.LinearGradient {
	const edge = .08
	front := smoothstep(progress) * (1 + edge)
	angle := float32(90)
	switch from {
	case "right":
		angle = 270
	case "up":
		angle = 180
	case "down":
		angle = 0
	}
	return ui.LinearGradient{From: ui.RGB(255, 255, 255), To: ui.Transparent, Angle: angle, Start: front - edge, End: front}
}

// Crop in source pixels: ImageRegion keeps its source rectangle fractional
// even when the destination rectangle is snapped to the screen.
func backgroundCrop(frame ui.Rect, w, h float32, pan stagePan, elapsed time.Duration, reduced bool) (ui.Rect, bool) {
	if frame.W <= 0 || frame.H <= 0 {
		return ui.Rect{}, false
	}
	crop := ui.Rect{W: w, H: h}
	if w*frame.H > h*frame.W {
		crop.W = h * frame.W / frame.H
	} else {
		crop.H = w * frame.H / frame.W
	}
	dx, dy := w-crop.W, h-crop.H
	crop.X, crop.Y = dx/2, dy/2
	if pan.Direction == "" || pan.Direction == "none" {
		return crop, false
	}
	t := 1.0
	if pan.Seconds > 0 {
		t = min(1., max(0., elapsed.Seconds()/pan.Seconds))
	}
	if reduced {
		t = 0
	}
	progress := float32(t)
	if pan.Direction == "down" || pan.Direction == "right" {
		progress = 1 - progress
	}
	travel := dy
	switch pan.Direction {
	case "left", "right":
		travel = dx
		crop.X = travel * progress
	default:
		crop.Y = travel * progress
	}
	return crop, !reduced && t < 1 && travel > 0
}
