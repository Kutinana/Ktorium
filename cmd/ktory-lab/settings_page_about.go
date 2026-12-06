package main

import (
	"runtime/debug"
	"strings"

	"github.com/egoist/mygo/ui"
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

// updateFeedURL is set at build time with -ldflags "-X main.updateFeedURL=...".
var updateFeedURL string

func (a *lab) aboutSettings(c *ui.Context, pal palette, width float32, content *settingsContent, sections []settingsSection) {
	content.add("", 22, func() {
		ui.Text(c, messages().SettingsEditor()).FontSize(17).FontWeight(600).TextColor(pal.text)
	})
	content.add("", 18, func() {
		ui.Text(c, settingsBuildVersion()).FontSize(13).TextColor(pal.speaker)
	})
	update := messages().SettingsUpdate()
	var status string
	if updateFeedURL == "" {
		status = messages().SettingsUpdateStatus()
	}
	// 发布渠道定了以后在这里接。
	statusWidth := settingLabelWidth(c, status, 12)
	a.settingsFormRow(c, pal, width, content, settingRow{id: "Update", name: update},
		statusWidth, 18, false, func() {
			ui.Text(c, status).FontSize(12).TextColor(pal.speaker)
		}, nil)
	content.space(24)
	for _, section := range sections {
		for _, row := range section.rows {
			content.add(row.id, 36, func() {
				a.settingButton(c, pal, row.id+".button.0", row.buttons[0])
			})
		}
	}
}
