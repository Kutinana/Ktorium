package main

import "github.com/egoist/mygo/ui"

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
	folderMenu        = "stage-folders"
	aspectMenu        = "stage-aspect"
	folderPanelHeight = 2 + 12 + 20 + 8 + 4*(28+8) + 16 + 12
)

type previewCircle struct {
	label, menu string
	icon        int
}

var previewPlayButton = previewCircle{"播放", "", playIcon}
var previewRestartButton = previewCircle{"从头播放", "", restartIcon}
var previewAutoButton = previewCircle{"自动播放：关", "", autoPlayIcon}
var stagePreviewButtons = [...]previewCircle{
	previewPlayButton,
	previewRestartButton,
	previewAutoButton,
	{"素材文件夹", folderMenu, folderIcon},
	{"画面比例", aspectMenu, aspectIcon},
	{"声音：开", "", soundIcon},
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
	if !a.splitShown {
		return
	}
	buttons := previewButtonLists[a.stageMode]
	for i, item := range buttons {
		r := a.previewButtonRect(i, len(buttons))
		if item.icon == soundIcon && a.stageMuted {
			item.label, item.icon = "已静音", mutedIcon
		}
		if item.icon == playIcon && a.preview.active {
			item.label, item.icon = "暂停", pauseIcon
		}
		active := item.menu != "" && a.menu.open && a.menu.id == item.menu
		if active {
			a.menu.anchor = r
		}
		if item.icon == autoPlayIcon && a.previewAutoPlay {
			item.label = "自动播放：开"
			active = true
		}
		state := &a.chrome.previewButtons[i]
		b := a.circleButton(c, r, item.label, item.icon, active, a.chrome.previewOpacity.Value, state, pal)
		if b.Clicked() {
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
		if a.chromeHover(c, &state.hoverSince, b.Hovered()) {
			chromeTooltipAt(c, r.X-6, r.Y+2, width, item.label, pal, true)
		}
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

func (a *lab) folderPanel(c *ui.Context, panel ui.Element, pal palette) {
	cfg := a.stageConfig
	changed := func() {
		if s := a.preview.stage; s != nil {
			s.settingsChanged = true
		}
		c.Invalidate()
	}
	panel.Column().Clip().Label("素材文件夹面板").Padding(12).Gap(8).
		Font(interfaceFontFamily()).FontSize(13).TextColor(pal.text).Children(func() {
		ui.Row(c).Height(20).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, "素材文件夹").FontWeight(600).FontSize(12).TextColor(pal.speaker)
			ui.ButtonBase(c).Label("恢复默认").KeepFocus().Height(20).OnClick(func() {
				cfg.resetFolders()
				changed()
			}).Children(func() { ui.Text(c, "恢复默认").FontSize(12).TextColor(pal.speaker) })
		})
		for i, folder := range stageFolders {
			ui.Row(c).FillWidth().Height(28).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, folder.label).Width(40).Shrink(0).TextColor(pal.speaker)
				field := ui.TextInputBase(c, &cfg.folderText[i]).Label(folder.label + "文件夹").Grow(1).MinWidth(0).Height(28).
					PaddingX(7).Radius(6).Background(pal.text.Alpha(.05)).FocusRing(false).OnChange(func() { cfg.updateFolders(); changed() })
				border := float32(.10)
				if field.Focused() {
					border = .40
				}
				field.Border(1, pal.text.Alpha(border))
			})
		}
		ui.Text(c, "按剧本所在文件夹，多个用逗号隔开").Height(16).FontSize(11).TextColor(pal.speaker.Alpha(.6)).SingleLine()
	})
}
