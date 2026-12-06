package main

import (
	"runtime/debug"
	"strings"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
	"ktory-lab/motion"
)

func settingsBuildVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return messages().SettingsDevelopment()
	}
	return formatSettingsBuildVersion(info.Settings)
}

func formatSettingsBuildVersion(settings []debug.BuildSetting) string {
	version := messages().SettingsDevelopment()
	var revision, date string
	var modified bool
	for _, setting := range settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
		case "vcs.time":
			date, _, _ = strings.Cut(setting.Value, "T")
		case "vcs.modified":
			modified = setting.Value == "true"
		}
	}
	if revision == "" || date == "" {
		return version
	}
	version += " · " + revision[:min(7, len(revision))] + " · " + date
	if modified {
		version += " · " + messages().SettingsBuildModified()
	}
	return version
}

type licensePanel struct {
	open            bool
	height, opacity motion.Spring
}

func (a *lab) aboutSettings(c *ui.Context, pal palette, width float32, content *settingsContent, sections []settingsSection) {
	content.add("", 22, func() {
		ui.Text(c, messages().SettingsEditor()).FontSize(17).FontWeight(600).TextColor(pal.text)
	})
	content.add("", 18, func() {
		ui.Text(c, settingsBuildVersion()).FontSize(13).TextColor(pal.speaker)
	})
	content.space(24)
	for _, section := range sections {
		for _, row := range section.rows {
			content.add(row.id, 36, func() {
				a.settingButton(c, pal, row.id+".button.0", row.buttons[0])
			})
		}
	}
	content.space(28)
	content.heading(c, pal, messages().SettingsLicenses())
	s := a.settingsPage
	if s.licenses == nil {
		s.licenses = make(map[string]*licensePanel)
	}
	for i, license := range ktory.EmbeddedLicenses() {
		name := tr(license.NameKey)
		key := "license." + license.NameKey
		panel := s.licenses[key]
		if panel == nil {
			panel = new(licensePanel)
			s.licenses[key] = panel
		}
		isOpen := panel.open
		content.add(key, 36, func() {
			button := ui.ButtonBase(c).Key(key).Label(name).Width(width).Height(36).PaddingX(10).
				Role(ui.RoleDisclosure).Expanded(isOpen).Radius(6).Gap(8).Justify(ui.Start).Bind(s.focusControl(key)).HandleInput(a.handleApplicationOverlayKey)
			if button.Hovered() {
				button.Background(pal.text.Alpha(.06))
			}
			if i > 0 {
				button.BorderWidth(1, 0, 0, 0).BorderColor(pal.text.Alpha(.08))
			}
			button.Children(func() {
				direction := ui.KeyRight
				if isOpen {
					direction = ui.KeyDown
				}
				ui.Box(c).Size(10, 16).Shrink(0).Draw(func(p *ui.Painter, box ui.Rect) {
					drawSettingsChevron(p, box.X+box.W/2, box.Y+box.H/2, direction, pal.speaker)
				})
				ui.Text(c, name).FontSize(13).TextColor(pal.text).MinWidth(0).SingleLine()
			}).OnClick(func() { panel.open = !panel.open })
		})
		target := 0.
		if isOpen {
			text := newPreviewText(license.Text, interfaceFont(12, 18, 400), max(1, width-20), 0, 0)
			target = float64(text.box.H + 20)
		}
		dt, reduced := a.frameDelta(), a.reduceMotion(c)
		fading := !s.paintingOutgoing && stepVisibility(&panel.opacity, isOpen, dt, reduced)
		if !s.paintingOutgoing && (step(&panel.height, target, dt, motion.Layout, false, reduced) || fading) {
			c.AnimationFrame()
		}
		if height := float32(panel.height.Value); height > 0 {
			// Native selection and copying also work for licenses taller than the viewport.
			content.add(key+".text", height, func() {
				ui.Box(c).Size(width, height).Clip().Opacity(float32(panel.opacity.Value)).
					IgnoreInput(!isOpen).AccessHidden(!isOpen).Children(func() {
					ui.Text(c, license.Text).Width(max(1, width-20)).Margin(8, 10, 12, 10).
						FontSize(12).FixedLineHeight(18).TextColor(pal.speaker).Selectable().
						Bind(s.focusControl(key + ".text")).HandleInput(a.handleApplicationOverlayKey)
				})
			})
		}
	}
}
