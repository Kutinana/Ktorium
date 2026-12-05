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

	dialogueMargin     = .06
	dialogueBottom     = .045
	dialogueHeight     = .24
	dialogueRadius     = .016
	dialogueInsetX     = .06
	dialogueInsetTop   = .05
	dialogueFontSize   = .036
	dialogueMinFont    = 12
	dialogueLeading    = 1.75
	translationGap     = .012
	translationScale   = .82
	translationLeading = 1.6

	plateRadius     = .012
	platePadding    = .028
	plateHeight     = .058
	plateFontSize   = .03
	plateTrackingEm = .06

	optionWidthW   = .5
	optionHeight   = .075
	optionGap      = .022
	optionRadius   = .014
	optionFontSize = .032
	endFontSize    = .057
)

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

func (s *stageView) dialogueRect() ui.Rect {
	w, h := s.frame.W, s.frame.H
	x, height := s.pixel(h*dialogueMargin), s.pixel(h*dialogueHeight)
	return ui.Rect{X: x, Y: h - s.pixel(h*dialogueBottom) - height, W: w - 2*x, H: height}
}

// Both scale controls multiply the default height. Offsets add in frame
// coordinates so moving the whole cast preserves each actor's own placement.
func portraitRect(frame ui.Rect, side int, id string, aspect float32, cfg *stageConfig) ui.Rect {
	centers := [...]float32{portraitLeftW, portraitCenterW, portraitRightW}
	scale, y, x := cfg.all.scale/100, cfg.all.vertical/100, 0.
	if local, ok := cfg.portraits[id]; ok {
		scale *= local.scale / 100
		y += local.vertical / 100
		x = local.horizontal / 100
	}
	h := frame.H * portraitHeight * float32(scale)
	w := h * aspect
	return ui.Rect{X: frame.X + frame.W*(centers[side]+float32(x)) - w/2, Y: frame.Y + frame.H*(portraitTop+float32(y)), W: w, H: h}
}

const (
	panDown = iota
	panUp
	panLeft
	panRight
)

// Crop in source pixels: ImageRegion keeps its source rectangle fractional
// even when the destination rectangle is snapped to the screen.
func backgroundCrop(frame ui.Rect, w, h float32, pan stagePan, elapsed time.Duration, reduced bool) (ui.Rect, bool) {
	crop := ui.Rect{W: w, H: h}
	if w*frame.H > h*frame.W {
		crop.W = h * frame.W / frame.H
	} else {
		crop.H = w * frame.H / frame.W
	}
	dx, dy := w-crop.W, h-crop.H
	crop.X, crop.Y = dx/2, dy/2
	if !pan.enabled {
		return crop, false
	}
	t := min(1., max(0., elapsed.Seconds()/pan.seconds))
	if reduced {
		t = 0
	}
	progress := float32(t)
	if pan.direction == panDown || pan.direction == panRight {
		progress = 1 - progress
	}
	travel := dy
	switch pan.direction {
	case panLeft, panRight:
		travel = dx
		crop.X = travel * progress
	default:
		crop.Y = travel * progress
	}
	return crop, !reduced && t < 1 && travel > 0
}
