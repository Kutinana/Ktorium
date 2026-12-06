package main

import (
	"runtime/debug"
	"strings"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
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
	s := &a.settingsPage
	if s.licenses == nil {
		s.licenses = make(map[string]bool)
	}
	for i, license := range ktory.EmbeddedLicenses() {
		name := tr(license.NameKey)
		key := "license." + license.NameKey
		isOpen := s.licenses[key]
		content.add(key, 36, func() {
			button := ui.ButtonBase(c).Key(key).Label(name).Width(width).Height(36).PaddingX(10).
				Role(ui.RoleDisclosure).Expanded(isOpen).Radius(6).Gap(8).Justify(ui.Start).Bind(s.control(key)).HandleInput(a.handleApplicationOverlayKey)
			if button.Hovered() {
				button.Background(pal.text.Alpha(.06))
			}
			if i > 0 {
				button.BorderWidth(1, 0, 0, 0).BorderColor(pal.text.Alpha(.08))
			}
			button.Children(func() {
				mark := "›"
				if isOpen {
					mark = "⌄"
				}
				ui.Text(c, mark).FontSize(15).TextColor(pal.speaker)
				ui.Text(c, name).FontSize(13).TextColor(pal.text).MinWidth(0).SingleLine()
			}).OnClick(func() { s.licenses[key] = !s.licenses[key] })
		})
		if isOpen {
			// A selectable text node supplies native selection and copying,
			// including for a license spanning several viewport heights.
			text := newPreviewText(license.Text, interfaceFont(12, 18, 400), max(1, width-20), 0, 0)
			content.add(key+".text", text.box.H+20, func() {
				ui.Text(c, license.Text).Width(max(1, width-20)).Margin(8, 10, 12, 10).
					FontSize(12).FixedLineHeight(18).TextColor(pal.speaker).Selectable().
					Bind(s.control(key + ".text")).HandleInput(a.handleApplicationOverlayKey)
			})
		}
	}
}
