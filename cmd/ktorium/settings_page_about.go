package main

import (
	"bytes"
	_ "embed"
	"image/png"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"ktorium/motion"
)

//go:embed about_logo.png
var aboutLogoPNG []byte

var (
	aboutLogoOnce sync.Once
	aboutLogoBmp  *ui.Bitmap
)

func aboutLogoBitmap() *ui.Bitmap {
	aboutLogoOnce.Do(func() {
		if img, err := png.Decode(bytes.NewReader(aboutLogoPNG)); err == nil {
			aboutLogoBmp = ui.NewBitmap(img)
		}
	})
	return aboutLogoBmp
}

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
	content.space(12)
	content.add("about-logo", 64, func() {
		ui.Row(c).Width(width).Height(64).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			if bmp := aboutLogoBitmap(); bmp != nil {
				ui.Box(c).Size(64, 64).Radius(14).Clip().Children(func() {
					ui.Image(c, bmp).Size(64, 64).Fit(ui.Contain)
				})
			} else {
				ui.Box(c).Size(64, 64).Radius(14).Background(pal.text.Alpha(.06)).Border(1, pal.text.Alpha(.10))
			}
		})
	})
	content.space(12)
	content.add("about-title", 24, func() {
		ui.Text(c, messages().SettingsEditor()).Width(width).FontSize(18).FontWeight(600).
			TextAlign(ui.Center).TextColor(pal.text)
	})
	content.space(4)
	content.add("about-version", 18, func() {
		ui.Text(c, settingsBuildVersion()).Width(width).FontSize(12.5).
			TextAlign(ui.Center).TextColor(pal.speaker)
	})
	content.space(20)
	for _, section := range sections {
		for i, row := range section.rows {
			if row.id == "Update" {
				a.aboutUpdateRow(c, pal, width, content)
				content.space(16)
			} else if row.link != nil {
				a.settingLinkRow(c, pal, width, content, row, i == 0, i == len(section.rows)-1)
			}
		}
	}
}

func (a *lab) settingLinkRow(c *ui.Context, pal palette, width float32, content *settingsContent, row settingRow, first, last bool) {
	const height, inset, labelX = 42, 12, 40
	content.add(row.id, height, func() {
		key := row.id + ".button.0"
		ref := a.settingsPage.focusControl(key)
		b := ui.ButtonBase(c).Key(key).Label(row.name).Size(width, height).Cursor(ui.CursorPointer).
			PaddingLeft(labelX).PaddingRight(36).Justify(ui.Start).FocusRingOffset(-2).
			Bind(ref).HandleInput(a.handleApplicationOverlayKey).OnClick(row.link.open)
		var top, bottom, hover float32
		if first {
			top = 10
		}
		if last {
			bottom = 10
		}
		// A page also focuses its first control on open, before any Tab press.
		if b.Hovered() || ref != nil && ref == a.settingsPage.tabFocus && b.Focused() {
			hover = 1
		}
		if !a.reduceMotion(c) {
			hover = b.Animate("hover", hover, motion.Press)
		}
		fill := .045 + .055*hover
		if b.Pressed() {
			fill = .15
		}
		b.Radius(top, top, bottom, bottom).Background(pal.text.Alpha(fill)).Draw(func(p *ui.Painter, box ui.Rect) {
			if !first {
				p.Fill(ui.Rect{X: box.X + labelX, Y: box.Y, W: box.W - labelX - inset, H: 1}, pal.text.Alpha(.08), 0)
			}
			mid := box.Y + box.H/2
			ink := pal.speaker.Mix(pal.text, hover)
			drawChromeIcon(p, ui.Rect{X: box.X + inset, Y: mid - 8, W: 16, H: 16}, row.link.icon, ink)
			x, y := box.X+box.W-inset-6, mid
			p.StrokePolyline([][2]float32{{x - 4, y + 4}, {x + 4, y - 4}}, 1.4, ink)
			p.StrokePolyline([][2]float32{{x - 3, y - 4}, {x + 4, y - 4}, {x + 4, y + 3}}, 1.4, ink)
		}).Children(func() {
			ui.Text(c, row.name).FontSize(14).TextColor(pal.text).SingleLine().Ellipsis("…").MinWidth(0)
		})
	})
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
	case distribution == "store":
		status = messages().SettingsUpdateStore()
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
	a.settingsFormRow(c, pal, width, content, row, controlWidth, max(controlHeight, textHeight), true, func() {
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
