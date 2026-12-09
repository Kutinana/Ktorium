package main

import (
	"github.com/egoist/mygo/ui"
	"ktorium/motion"
)

const (
	soundIcon = chromeScript + 1 + iota
	mutedIcon
	playIcon
	pauseIcon
	restartIcon
	autoPlayIcon
)

type previewCircle struct {
	label string
	icon  int
}

var previewPlayButton = previewCircle{"stagePlay", playIcon}
var previewRestartButton = previewCircle{"stageRestart", restartIcon}
var previewAutoButton = previewCircle{"stageAutoOff", autoPlayIcon}
var stagePreviewButtons = [...]previewCircle{
	previewPlayButton,
	previewRestartButton,
	previewAutoButton,
	{"stageSoundOn", soundIcon},
}
var previewButtonLists = map[bool][]previewCircle{
	false: {previewPlayButton, previewRestartButton, previewAutoButton},
	true:  stagePreviewButtons[:],
}

func (a *lab) previewButtonRect(i, count int) ui.Rect {
	return previewButtonRect(a.windowWidth, a.preview.historyBottom, i, count)
}

func previewButtonRect(right, bottom float32, i, count int) ui.Rect {
	return ui.Rect{X: right - 14 - 32, Y: bottom - 12 - 32 - float32(count-1-i)*40, W: 32, H: 32}
}

func stageButtonColumn(width, bottom float32) ui.Rect {
	count := len(previewButtonLists[true])
	first := previewButtonRect(width, bottom, 0, count)
	last := previewButtonRect(width, bottom, count-1, count)
	return ui.Rect{X: first.X, Y: first.Y, W: first.W, H: last.Y + last.H - first.Y}
}

func (a *lab) renderPreviewButtons(c *ui.Context, width float32, pal palette) {
	dt, reduced := a.frameDelta(), a.reduceMotion(c)
	count := len(previewButtonLists[a.stageMode])
	for i, item := range stagePreviewButtons {
		shown := a.splitShown && i < count
		state := &a.chrome.previewButtons[i]
		r := a.previewButtonRect(i, count)
		fading := stepVisibility(&state.visible, shown, dt, reduced || a.previousFrame.IsZero())
		if step(&state.y, float64(r.Y), dt, motion.Layout, false, reduced || state.visible.Value == 0 || a.previousFrame.IsZero()) || fading {
			c.AnimationFrame()
		}
		r.Y = float32(state.y.Value)
		if !shown && state.visible.Value == 0 {
			a.renderTooltip(c, &state.tooltip, false, 0, 0, width, "", pal, true)
			continue
		}
		if item.icon == soundIcon && a.stageMuted {
			item.label, item.icon = "stageMuted", mutedIcon
		}
		if item.icon == playIcon && a.preview.active {
			item.label, item.icon = "stagePause", pauseIcon
		}
		active := item.icon == autoPlayIcon && a.previewAutoPlay
		if active {
			item.label = "stageAutoOn"
		}
		b := a.circleButton(c, r, tr(item.label), item.icon, active, a.chrome.previewOpacity.Value*state.visible.Value, state, pal).
			IgnoreInput(!shown).AccessHidden(!shown)
		if i < len(previewButtonLists[false]) {
			// Keep existing playback controls above the stage-only buttons as their slots move.
			b.ZIndex(1)
		}
		if shown && b.Clicked() {
			a.menu.open = false
			switch item.icon {
			case playIcon:
				a.playPreviewBeat(c.Now())
			case pauseIcon:
				a.setPreviewActive(false, c.Now())
			case restartIcon:
				a.restartPreview(c.Now())
			case autoPlayIcon:
				a.togglePreviewAutoPlay(c.Now())
			case soundIcon, mutedIcon:
				a.handleStageControl("mute")
			}
		}
		showTooltip := a.chromeHover(c, &state.hoverSince, shown && b.Hovered())
		a.renderTooltip(c, &state.tooltip, showTooltip, r.X-6, r.Y+2, width, tr(item.label), pal, true)
	}
}
