package main

import (
	"runtime/debug"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

func settingsBuildVersion() string {
	if releaseVersion != "" {
		version := messages().SettingsReleaseVersion(releaseVersion)
		parsed, _ := parseSemanticVersion(strings.TrimPrefix(releaseVersion, "v"))
		if updateChannel == "beta" || len(parsed.pre) != 0 {
			version += " · " + messages().SettingsBetaVersion()
		}
		return version
	}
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
	for _, section := range sections {
		for _, row := range section.rows {
			if row.id == "Update" {
				a.aboutUpdateRow(c, pal, width, content)
				content.space(24)
			} else {
				content.add(row.id, 36, func() {
					a.settingButton(c, pal, row.id+".button.0", row.buttons[0])
				})
			}
		}
	}
}

func formatLastUpdateCheck(last, now time.Time) string {
	last = last.In(now.Location())
	date := last.Format("2006-01-02 15:04")
	yesterday := now.AddDate(0, 0, -1)
	switch {
	case last.Year() == now.Year() && last.YearDay() == now.YearDay():
		date = messages().SettingsUpdateToday(last.Format("15:04"))
	case last.Year() == yesterday.Year() && last.YearDay() == yesterday.YearDay():
		date = messages().HistoryYesterdayAt(last.Format("15:04"))
	}
	return messages().SettingsLastUpdateCheck(date)
}

func (a *lab) aboutUpdateRow(c *ui.Context, pal palette, width float32, content *settingsContent) {
	var status, detail string
	var action settingAction
	action.run = func() { a.checkForUpdates(false) }
	switch {
	case releaseVersion == "":
		status = messages().SettingsUpdateStatus()
	case a.update.status == updateChecking:
		status = messages().SettingsUpdateChecking()
	case a.update.status == updateCurrent:
		status = messages().SettingsUpdateCurrent()
		detail = formatLastUpdateCheck(a.files.state.LastUpdateCheck, time.Now())
		action.name = messages().SettingsCheckUpdate()
	case a.update.status == updateFailed:
		status = messages().SettingsUpdateFailed()
		action.name = messages().SettingsUpdateRetry()
	case a.update.status == updateAvailable:
		release := a.update.release
		status = messages().SettingsUpdateAvailable(release.Version)
		detail = release.Notes
		action = settingAction{name: messages().SettingsUpdateDownload(), run: func() { a.ui.OpenURL(release.Download) }}
	default:
		action.name = messages().SettingsCheckUpdate()
	}

	row := settingRow{id: "Update", name: messages().SettingsUpdate()}
	var buttonWidth, controlHeight float32
	if action.name != "" {
		buttonWidth = settingButtonWidth(c, action)
		controlHeight = 28
	}
	var textWidth, textHeight float32
	if status != "" {
		textWidth = settingLabelWidth(c, status, 12)
		textHeight = 18
	}
	if detail != "" {
		textWidth = max(textWidth, settingLabelWidth(c, detail, 11))
		textHeight += 16
	}
	gap := float32(0)
	if buttonWidth > 0 && textWidth > 0 {
		gap = 12
	}
	textWidth = min(textWidth, max(1, width-settingLabelWidth(c, row.name, 14)-16-buttonWidth-gap))
	controlWidth := buttonWidth + gap + textWidth
	a.settingsFormRow(c, pal, width, content, row, controlWidth, max(controlHeight, textHeight), false, func() {
		ui.Row(c).Size(controlWidth, max(controlHeight, textHeight)).AlignItems(ui.Center).Gap(gap).Children(func() {
			if status != "" {
				ui.Column(c).Size(textWidth, textHeight).Shrink(0).Children(func() {
					ui.Text(c, status).Size(textWidth, 18).FontSize(12).TextColor(pal.speaker).SingleLine().Ellipsis("…")
					if detail != "" {
						ui.Text(c, detail).Size(textWidth, 16).FontSize(11).TextColor(pal.speaker).SingleLine().Ellipsis("…")
					}
				})
			}
			if action.name != "" {
				a.settingActionButton(c, pal, "Update.button.0", action, 28, 12, 13).Shrink(0)
			}
		})
	}, nil)
}
