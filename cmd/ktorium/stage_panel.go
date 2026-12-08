package main

import (
	"github.com/egoist/mygo/ui"
	"ktorium/motion"
)

const (
	folderIcon = 4 + iota
	aspectIcon
	soundIcon
	mutedIcon
	playIcon
	pauseIcon
	restartIcon
	autoPlayIcon
)

const (
	folderMenu               = "stage-folders"
	aspectMenu               = "stage-aspect"
	folderPanelWidth float32 = 320
	folderPadding    float32 = 12
	folderGap        float32 = 8
	folderHeader     float32 = 20
	folderRow        float32 = 28
)

type previewCircle struct {
	label, menu string
	icon        int
}

var previewPlayButton = previewCircle{"stagePlay", "", playIcon}
var previewRestartButton = previewCircle{"stageRestart", "", restartIcon}
var previewAutoButton = previewCircle{"stageAutoOff", "", autoPlayIcon}
var stagePreviewButtons = [...]previewCircle{
	previewPlayButton,
	previewRestartButton,
	previewAutoButton,
	{"stageAssetFolders", folderMenu, folderIcon},
	{"stageAspect", aspectMenu, aspectIcon},
	{"stageSoundOn", "", soundIcon},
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
		active := item.menu != "" && a.menu.open && a.menu.id == item.menu
		if active {
			a.menu.anchor = r
		}
		if item.icon == autoPlayIcon && a.previewAutoPlay {
			item.label = "stageAutoOn"
			active = true
		}
		b := a.circleButton(c, r, tr(item.label), item.icon, active, a.chrome.previewOpacity.Value*state.visible.Value, state, pal).
			IgnoreInput(!shown).AccessHidden(!shown)
		if i < len(previewButtonLists[false]) {
			// Keep existing playback controls above the stage-only buttons as their slots move.
			b.ZIndex(1)
		}
		if shown && b.Clicked() {
			switch item.menu {
			case folderMenu:
				a.openDropdown(folderMenu, r, nil)
			case aspectMenu:
				a.openDropdown(aspectMenu, r, a.aspectMenuItems())
			default:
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
		}
		showTooltip := a.chromeHover(c, &state.hoverSince, shown && b.Hovered())
		a.renderTooltip(c, &state.tooltip, showTooltip, r.X-6, r.Y+2, width, tr(item.label), pal, true)
	}
}

func (a *lab) aspectMenuItems() []menuItem {
	var items []menuItem
	for i, label := range []string{"16:9", "16:10", "4:3"} {
		items = append(items, menuItem{label: label, radio: true, checked: i == a.stageConfig.aspect, action: func() {
			if s := a.preview.stage; s != nil && s.cfg.aspect != i {
				s.cfg.aspect, s.settingsChanged = i, true
			}
		}})
	}
	return items
}

func folderPanelHeight(c *ui.Context, width float32) float32 {
	_, hintHeight := c.MeasureText(max(1, width-2*folderPadding-2), ui.Span{
		Text: messages().StageFolderListHint(), Font: interfaceFontFamily(), Size: 11,
	})
	return 2 + 2*folderPadding + folderHeader + folderGap + float32(len(stageFolders))*(folderRow+folderGap) + max(16, hintHeight)
}

func (a *lab) folderPanel(c *ui.Context, panel ui.Element, pal palette) {
	cfg := a.stageConfig
	changed := func() {
		if s := a.preview.stage; s != nil {
			s.settingsChanged = true
		}
		c.Invalidate()
	}
	contentWidth := max(0, a.menu.box.W-2*folderPadding-2)
	labelWidth := float32(40)
	for _, folder := range stageFolders {
		width, _ := c.MeasureText(0, ui.Span{Text: tr(folder.label), Font: interfaceFontFamily(), Size: 13})
		labelWidth = max(labelWidth, width)
	}
	labelWidth = min(labelWidth, contentWidth/2)
	panel.Column().Clip().Label(messages().StageAssetFoldersPanel()).Padding(folderPadding).Gap(folderGap).
		Font(interfaceFontFamily()).FontSize(13).TextColor(pal.text).Children(func() {
		ui.Row(c).Height(folderHeader).FillWidth().Gap(folderGap).AlignItems(ui.Center).Children(func() {
			ui.Text(c, messages().StageAssetFolders()).FontWeight(600).FontSize(12).TextColor(pal.speaker).
				SingleLine().MinWidth(0).Grow(1)
			ui.ButtonBase(c).Label(messages().SettingsRestoreDefault()).KeepFocus().Height(folderHeader).MaxWidth(contentWidth / 2).
				MinWidth(0).Shrink(0).OnClick(func() {
				cfg.resetFolders()
				changed()
			}).Children(func() {
				ui.Text(c, messages().SettingsRestoreDefault()).FontSize(12).TextColor(pal.speaker).SingleLine().MinWidth(0)
			})
		})
		for i, folder := range stageFolders {
			ui.Row(c).FillWidth().Height(folderRow).Gap(folderGap).AlignItems(ui.Center).Children(func() {
				label := tr(folder.label)
				ui.Text(c, label).Width(labelWidth).MinWidth(0).SingleLine().Shrink(0).TextColor(pal.speaker)
				field := ui.TextInputBase(c, &cfg.folderText[i]).Label(messages().StageFolderField(label)).Grow(1).MinWidth(0).Height(folderRow).
					PaddingX(7).Radius(6).Background(pal.text.Alpha(.05)).FocusRing(false).OnChange(func() { cfg.updateFolders(); changed() })
				border := float32(.10)
				if field.Focused() {
					border = .40
				}
				field.Border(1, pal.text.Alpha(border))
			})
		}
		ui.Text(c, messages().StageFolderListHint()).FillWidth().MinHeight(16).FontSize(11).TextColor(pal.speaker.Alpha(.6))
	})
}
