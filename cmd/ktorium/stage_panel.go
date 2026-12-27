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
	stepBackIcon
	backlogIcon
)

type previewCircle struct {
	label string
	icon  int
}

var previewPlayButton = previewCircle{"stagePlay", playIcon}
var previewStepBackButton = previewCircle{"stageStepBack", stepBackIcon}
var previewRestartButton = previewCircle{"stageRestart", restartIcon}
var previewAutoButton = previewCircle{"stageAutoOff", autoPlayIcon}
var stagePreviewButtons = [...]previewCircle{
	previewPlayButton,
	previewStepBackButton,
	previewRestartButton,
	previewAutoButton,
	{"stageBacklog", backlogIcon},
	{"stageSoundOn", soundIcon},
}
var previewButtonLists = map[bool][]previewCircle{
	false: {previewPlayButton, previewStepBackButton, previewRestartButton, previewAutoButton},
	true:  stagePreviewButtons[:],
}

func (a *lab) previewButtonRect(i, count int) ui.Rect {
	return previewButtonRect(a.windowWidth, a.preview.historyBottom, i, count)
}

func previewButtonRect(right, bottom float32, i, count int) ui.Rect {
	return ui.Rect{X: right - chromeButtonInset - chromeButtonSize, Y: bottom - 12 - chromeButtonSize - float32(count-1-i)*40, W: chromeButtonSize, H: chromeButtonSize}
}

func (a *lab) previewJumpRect() ui.Rect {
	r := a.previewButtonRect(0, 1)
	r.X = a.previewOrigin() + chromeButtonInset
	return r
}

func stageButtonColumn(width, bottom float32) ui.Rect {
	count := len(previewButtonLists[true])
	first := previewButtonRect(width, bottom, 0, count)
	last := previewButtonRect(width, bottom, count-1, count)
	return ui.Rect{X: first.X, Y: first.Y, W: first.W, H: last.Y + last.H - first.Y}
}

func (a *lab) renderPreviewButtons(c *ui.Context, width float32, pal palette) {
	a.renderPreviewJump(c, width, pal)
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
		enabled := shown && (item.icon != stepBackIcon || a.previewSession.extraSteps > 0)
		active := item.icon == autoPlayIcon && a.previewAutoPlay ||
			item.icon == backlogIcon && a.preview.stage != nil && a.preview.stage.backlogOpen
		if item.icon == autoPlayIcon && a.previewAutoPlay {
			item.label = "stageAutoOn"
		}
		b := a.circleButton(c, r, tr(item.label), item.icon, active, a.chrome.previewOpacity.Value*state.visible.Value, state, pal).
			Disabled(!enabled).IgnoreInput(!shown).AccessHidden(!shown)
		if i < len(previewButtonLists[false]) {
			// Keep existing playback controls above the stage-only buttons as their slots move.
			b.ZIndex(1)
		}
		if enabled && b.Clicked() {
			a.menu.open = false
			switch item.icon {
			case playIcon:
				a.playPreviewBeat(c.Now())
			case pauseIcon:
				a.setPreviewActive(false, c.Now())
			case stepBackIcon:
				a.applyPreviewAction(previewAction{stepBack: true}, c.Now())
			case restartIcon:
				a.restartPreview(c.Now())
			case autoPlayIcon:
				a.togglePreviewAutoPlay(c.Now())
			case backlogIcon:
				a.handleStageControl("backlog")
			case soundIcon, mutedIcon:
				a.handleStageControl("mute")
			}
		}
		showTooltip := a.chromeHover(c, &state.hoverSince, shown && b.Hovered())
		a.renderTooltip(c, &state.tooltip, showTooltip, r.X-6, r.Y+2, width, tr(item.label), pal, true)
	}
}

func (a *lab) renderPreviewJump(c *ui.Context, width float32, pal palette) {
	state := &a.chrome.previewJump
	r := a.previewJumpRect()
	// During a split animation both sets of controls share a narrow strip.
	shown := a.splitShown && r.X+r.W+8 <= width-chromeButtonInset-chromeButtonSize && r.Y >= a.preview.historyY
	if stepVisibility(&state.visible, shown, a.frameDelta(), a.reduceMotion(c) || a.previousFrame.IsZero()) {
		c.AnimationFrame()
	}
	hovered := false
	label := messages().CommandNavPreview()
	if state.visible.Value > 0 {
		enabled := shown && a.previewPosition().Block != 0 && a.client.marked == nil && !a.search.marked && !a.search.replaceMarked
		b := a.circleButton(c, r, label, previewJumpIcon, false, a.chrome.previewOpacity.Value*state.visible.Value, state, pal).
			Disabled(!enabled).IgnoreInput(!shown).AccessHidden(!shown)
		if enabled && b.Clicked() {
			a.menu.open = false
			a.jumpToPreview(c.Now())
			c.Invalidate()
		}
		hovered = shown && b.Hovered()
	}
	show := a.chromeHover(c, &state.hoverSince, hovered)
	if show {
		if chord := a.shortcutText("nav.preview"); chord != "" {
			label += "  " + chord
		}
	}
	a.renderTooltip(c, &state.tooltip, show, r.X+r.W+6, r.Y+2, width, label, pal, false)
}
