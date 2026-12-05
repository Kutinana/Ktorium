package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

const stagePanelInsetX = 16

type stageForm struct {
	c   *ui.Context
	pal palette
}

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
	f := stageForm{c, pal}
	// Leave room for the scroll bar so right-aligned buttons stay clickable.
	contentWidth := r.W - 2*(stagePanelInsetX+1) - 14
	ui.Column(c).Key("stage-settings").Label("舞台设置面板").Absolute().Left(r.X).Top(r.Y).Size(r.W, r.H).
		Clip().Radius(8).Background(popupFill(pal)).Border(1, pal.rule).Padding(14, stagePanelInsetX, 16).
		Font(interfaceFontFamily()).FontSize(12).TextColor(pal.text).Gap(12).Children(func() {
		ui.Row(c).FillWidth().Height(28).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, "舞台设置").FontSize(13).FontWeight(600)
			f.textButton("恢复默认", "恢复默认", func() { *cfg = *defaultStageConfig(); changed() })
		})
		ui.ScrollBoth(c).Key("stage-settings-scroll").Label("舞台设置内容").FillWidth().Grow(1).MinHeight(0).
			AlignItems(ui.Start).Gap(18).Children(func() {
			f.section("画面", 6, func() {
				f.segments("比例", "画面比例", &cfg.aspect, changed, "16:9", "16:10", "4:3")
				f.row("背景缓慢移动").Children(func() {
					sw := ui.SwitchBase(c, &cfg.pan.enabled).Label("背景缓慢移动").Size(36, 20).Radius(10).
						Padding(2).AlignItems(ui.Center).Background(pal.rule).FocusRingColor(pal.speaker).OnChange(changed)
					if cfg.pan.enabled {
						sw.Justify(ui.End).Background(pal.speaker)
					}
					sw.Children(func() { ui.Box(c).Size(16, 16).Radius(8).Background(pal.text) })
				})
				pan := ui.Column(c).Gap(6)
				if !cfg.pan.enabled {
					pan.Disabled(true).DimDisabled(false).Opacity(.4)
				}
				pan.Children(func() {
					f.segments("方向", "移动方向", &cfg.pan.direction, changed, "向下", "向上", "向左", "向右")
					f.slider("全程时长", "全程时长", "%.0f 秒", &cfg.pan.seconds, 10, 120, changed)
				})
			})
			f.section("素材文件夹", 6, func() {
				for i, row := range stageFolders {
					hint := ""
					if i == 0 {
						hint = "按剧本所在文件夹，逗号分隔"
					}
					f.field(row.label, "文件夹", hint, &cfg.folderText[i], namesChanged)
				}
			})
			f.section("立绘位置", 12, func() {
				ui.Column(c).Gap(6).Children(func() {
					ui.Text(c, "全部立绘")
					f.placement("全部立绘", &cfg.all, changed)
				})
				for _, id := range s.target.PortraitIDs {
					s.portraitBlock(f, id, contentWidth, changed)
				}
			})
			f.section("标签对应", 6, func() {
				for i, effect := range stageEffects {
					f.field(effect.label, "标签", effect.hint, &cfg.aliases[i], namesChanged)
				}
			})
		})
	})
}

func (f stageForm) section(label string, gap float32, contents func()) {
	ui.Column(f.c).Gap(8).Children(func() {
		ui.Text(f.c, label).FontSize(11).FontWeight(600).LetterSpacing(11 * .08).TextColor(f.pal.speaker.Alpha(.7))
		ui.Column(f.c).Gap(gap).Children(contents)
	})
}

func (f stageForm) row(label string) ui.Element {
	return ui.Row(f.c).Height(28).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(f.c, label).Width(72).Shrink(0).NoWrap().TextColor(f.pal.speaker)
	})
}

func (f stageForm) textButton(text, label string, action func()) {
	b := ui.ButtonBase(f.c).Label(label).Height(28).Cursor(ui.CursorPointer).FocusRingColor(f.pal.speaker).OnClick(action)
	color := f.pal.speaker
	if b.Hovered() {
		color = f.pal.text
	}
	b.Children(func() { ui.Text(f.c, text).SingleLine().TextColor(color) })
}

func (f stageForm) segments(label, accessible string, value *int, changed func(), options ...string) {
	f.row(label).Children(func() {
		parts := ui.SegmentedBase(f.c, value, len(options))
		parts.Track.Label(accessible).Height(26).AlignItems(ui.Stretch).Radius(6).Clip().Border(1, f.pal.rule).
			Children(func() {
				for i, option := range options {
					part := parts.Segment(i).Label(option).PaddingX(12).FocusRingColor(f.pal.speaker).FocusRingOffset(-2)
					color := f.pal.speaker
					if i == *value {
						part.Background(f.pal.text.Alpha(.1))
						color = f.pal.text
					}
					part.Children(func() { ui.Text(f.c, option).SingleLine().TextColor(color) })
				}
			}).OnChange(changed)
	})
}

func (f stageForm) field(label, suffix, hint string, value *string, changed func()) {
	f.row(label).Children(func() {
		input := ui.TextInputBase(f.c, value).Label(label+suffix).Size(280, 26).Shrink(0).
			PaddingX(7).Radius(6).Background(f.pal.text.Alpha(.05)).FocusRing(false).OnChange(changed)
		border := f.pal.rule
		if input.Focused() {
			border = f.pal.text.Alpha(.4)
		}
		input.Border(1, border)
		if hint != "" {
			ui.Text(f.c, hint).SingleLine().FontSize(11).TextColor(f.pal.speaker.Alpha(.6))
		}
	})
}

func (f stageForm) slider(label, accessible, format string, value *float64, lo, hi float64, changed func()) {
	f.row(label).Children(func() {
		const radius = 6
		slider := ui.SliderBase(f.c, value, lo, hi).Label(accessible).Size(220, 22).Shrink(0).
			PaddingX(radius).Step(1).FocusRingColor(f.pal.speaker).OnChange(changed)
		fraction := float32((*value - lo) / (hi - lo))
		rtl := f.c.Direction() == ui.RightToLeft
		if rtl {
			fraction = 1 - fraction
		}
		slider.Draw(func(out *ui.Painter, r ui.Rect) {
			cy := r.Y + r.H/2
			x := r.X + radius + (r.W-2*radius)*fraction
			track := ui.Rect{X: r.X, Y: cy - 2, W: r.W, H: 4}
			out.Fill(track, f.pal.rule, 2)
			track.W = x - r.X
			if rtl {
				track.X, track.W = x, r.X+r.W-x
			}
			out.Fill(track, f.pal.speaker, 2)
			out.Fill(ui.Rect{X: x - radius, Y: cy - radius, W: 2 * radius, H: 2 * radius}, f.pal.text, radius)
		})
		ui.Text(f.c, fmt.Sprintf(format, *value)).Width(52).Shrink(0).TextAlign(ui.End).SingleLine()
	})
}

func stageOffsetFormat(value float64) string {
	if value > 0 {
		return "+%.0f%%"
	}
	return "%.0f%%"
}

func (f stageForm) placement(name string, pos *stagePlacement, changed func()) {
	f.slider("缩放", name+" 缩放", "%.0f%%", &pos.scale, 60, 250, changed)
	f.slider("上下", name+" 上下", stageOffsetFormat(pos.vertical), &pos.vertical, -50, 50, changed)
}

func (s *stageView) portraitBlock(f stageForm, id string, contentWidth float32, changed func()) {
	pos, ok := s.cfg.portraits[id]
	if !ok {
		pos = stagePlacement{scale: 100}
	}
	save := func() {
		if pos == (stagePlacement{scale: 100}) {
			delete(s.cfg.portraits, id)
		} else {
			s.cfg.portraits[id] = pos
		}
		changed()
	}
	ui.Column(f.c).Key("placement/" + id).Gap(6).Children(func() {
		ui.Row(f.c).Width(contentWidth).Height(28).AlignItems(ui.Center).Gap(8).Children(func() {
			s.thumbnail(f.c, f.pal, id)
			ui.Text(f.c, id).SingleLine().MinWidth(0).Grow(1)
			f.textButton("重置", "重置 "+id, func() { pos = stagePlacement{scale: 100}; save() })
		})
		f.placement(id, &pos, save)
		f.slider("左右", id+" 左右", stageOffsetFormat(pos.horizontal), &pos.horizontal, -50, 50, save)
	})
}

func (s *stageView) thumbnail(c *ui.Context, pal palette, id string) {
	box := ui.Box(c).Size(28, 28).Shrink(0).Radius(4).Clip().Background(pal.text.Alpha(.08))
	if !box.InView() {
		return
	}
	if file := s.thumbFiles[id]; file.path != "" {
		size := int(64 * max(1, s.scale))
		entry, ready := s.assets.get(stageAssetKey{file, "thumbnail", size, size})
		if !ready {
			c.AnimationFrame()
		} else if entry.image != nil {
			box.Children(func() { ui.Image(c, entry.image).Fill().Fit(ui.Cover).ObjectPosition(.5, 0) })
			return
		}
	}
	box.Center().Children(func() { ui.Text(c, "·").TextColor(pal.speaker) })
}
