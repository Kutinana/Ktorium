package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

func (s *stageView) settingsPanel(c *ui.Context, p *previewPane) {
	pal, cfg := p.palette, s.cfg
	r := offsetRect(s.panelBox, 0, -s.scroll)
	bottom := min(r.Y+r.H, p.historyBottom)
	r.Y = max(r.Y, p.historyY)
	r.H = bottom - r.Y
	if r.H <= 0 {
		return
	}
	changed := func() {
		s.settingsChanged = true
		c.Invalidate()
	}
	namesChanged := func() { cfg.updateNames(); changed() }
	title := func(label string) {
		ui.Text(c, label).FontSize(13).FontWeight(500).TextColor(pal.text)
	}
	field := func(label, suffix string, value *string) {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, label).Width(58).TextColor(pal.speaker)
			ui.TextInputBase(c, value).Label(label + suffix).Grow(1).MinWidth(0).Height(26).
				PaddingX(7).Background(pal.text.Alpha(.05)).Radius(6).TextColor(pal.text).OnChange(namesChanged)
		})
	}
	section := func(label string, contents func()) {
		ui.Box(c).FillWidth().Height(1).Background(pal.rule)
		title(label)
		contents()
	}
	ui.Column(c).Key("stage-settings").Label("舞台设置面板").Absolute().Left(r.X).Top(r.Y).Size(r.W, r.H).
		Clip().Radius(10).Background(popupFill(pal)).Border(1, pal.text.Alpha(.10)).
		Font(interfaceFontFamily()).FontSize(12).TextColor(pal.text).Children(func() {
		ui.Row(c).FillWidth().Height(32).PaddingX(10).AlignItems(ui.Center).Children(func() {
			title("舞台设置")
			ui.Box(c).Grow(1)
			ui.Button(c, "恢复默认").FontSize(12).OnClick(func() { *cfg = *defaultStageConfig(); changed() })
		})
		ui.Scroll(c).Key("stage-settings-scroll").FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Shrink(0).Padding(10).Gap(6).Children(func() {
				title("画面")
				ui.Segmented(c, &cfg.aspect, "16:9", "16:10", "4:3").Label("画面比例").FillEqually().OnChange(changed)
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, "背景缓慢移动")
					ui.Switch(c, &cfg.pan.enabled).Label("背景缓慢移动").OnChange(changed)
				})
				ui.Segmented(c, &cfg.pan.direction, "向下", "向上", "向左", "向右").Label("移动方向").FillEqually().OnChange(changed)
				stageSlider(c, "全程时长", "全程时长", "秒", &cfg.pan.seconds, 10, 120, changed)
				section("素材文件夹", func() {
					for i, row := range stageFolders {
						field(row.label, "文件夹", &cfg.folderText[i])
					}
				})
				section("立绘位置", func() {
					s.placementRow(c, pal, "", &cfg.all, changed)
					for _, id := range s.target.PortraitIDs {
						pos, ok := cfg.portraits[id]
						if !ok {
							pos = stagePlacement{scale: 100}
						}
						s.placementRow(c, pal, id, &pos, func() {
							if pos == (stagePlacement{scale: 100}) {
								delete(cfg.portraits, id)
							} else {
								cfg.portraits[id] = pos
							}
							changed()
						})
					}
				})
				section("标签对应", func() {
					for i, effect := range stageEffects {
						field(effect.label, "标签", &cfg.aliases[i])
						ui.Text(c, effect.hint).PaddingX(66).FontSize(11).TextColor(pal.speaker)
					}
				})
			})
		})
	})
}

func stageSlider(c *ui.Context, label, accessible, unit string, value *float64, lo, hi float64, changed func()) {
	ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
		ui.Text(c, fmt.Sprintf("%s %.0f%s", label, *value, unit)).SingleLine()
		ui.Slider(c, value, lo, hi).Step(1).FillWidth().MinWidth(0).Label(accessible).OnChange(changed)
	})
}

func (s *stageView) placementRow(c *ui.Context, pal palette, id string, pos *stagePlacement, changed func()) {
	name := id
	if id == "" {
		name = "全部立绘"
	}
	ui.Column(c).Key("placement/" + id).FillWidth().Gap(3).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			if id != "" {
				s.thumbnail(c, pal, id)
			}
			ui.Text(c, name).SingleLine().MinWidth(0).Grow(1)
			if id != "" {
				ui.Button(c, "重置").Label("重置 " + name).FontSize(12).OnClick(func() { *pos = stagePlacement{scale: 100}; changed() })
			}
		})
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			stageSlider(c, "缩放", name+" 缩放", "%", &pos.scale, 60, 250, changed)
			stageSlider(c, "上下", name+" 上下", "%", &pos.vertical, -50, 50, changed)
			if id != "" {
				stageSlider(c, "左右", name+" 左右", "%", &pos.horizontal, -50, 50, changed)
			}
		})
	})
}

func (s *stageView) thumbnail(c *ui.Context, pal palette, id string) {
	box := ui.Box(c).Size(28, 32).Radius(4).Clip().Background(pal.text.Alpha(.08))
	if !box.InView() {
		return
	}
	if file := s.thumbFiles[id]; file.path != "" {
		size := int(64 * max(1, s.scale))
		entry, ready := s.assets.get(stageAssetKey{file, "thumbnail", size, size})
		if !ready {
			c.AnimationFrame()
		} else if entry.image != nil {
			box.Draw(func(out *ui.Painter, r ui.Rect) { out.Image(entry.image, r, ui.Contain) })
			return
		}
	}
	box.Center().Children(func() { ui.Text(c, "·").TextColor(pal.speaker) })
}
