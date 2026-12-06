package main

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
)

type scriptStatisticsState struct {
	editor *ktory.Editor
	text   string
	due    time.Time
	value  ktory.ScriptStatistics
}

func (s *scriptStatisticsState) sync(c *ui.Context, e *ktory.Editor) {
	if s.editor != e {
		*s = scriptStatisticsState{editor: e, text: e.Text, value: e.Statistics()}
		return
	}
	if s.text != e.Text {
		s.text, s.due = e.Text, c.Now().Add(problemEditDelay)
	}
	if s.due.IsZero() {
		return
	}
	if wait := s.due.Sub(c.Now()); wait > 0 {
		c.After(wait)
		return
	}
	s.due = time.Time{}
	s.value = e.Statistics()
}

func groupedCount(value int) string {
	digits := strconv.Itoa(value)
	var out strings.Builder
	for i, r := range digits {
		if i != 0 && (len(digits)-i)%3 == 0 {
			out.WriteByte(',')
		}
		out.WriteRune(r)
	}
	return out.String()
}

func counted(key string, n int) string {
	return speakerMessage(key, map[string]any{"count": groupedCount(n)})
}

func assetUseLabel(n int) string {
	if n == 0 {
		return tr("overviewUnused")
	}
	return counted("overviewUsed", n)
}

func (a *lab) jumpToOverviewUse(key string, lines []int) {
	if len(lines) == 0 || a.client.marked != nil {
		return
	}
	e := a.doc.Editor
	if a.overviewJumpEditor != e || a.overviewJumpText != e.Text {
		a.overviewJumpEditor, a.overviewJumpText = e, e.Text
		a.overviewJumps = make(map[string]int)
	}
	index := a.overviewJumps[key] % len(lines)
	a.overviewJumps[key] = index + 1
	before := e.Mode
	a.revealScriptLineWithFocus(lines[index], false)
	a.paper.problemLine = e.SourceLineID(lines[index])
	a.paper.problemAlpha.Snap(1)
	a.paper.problemUntil = a.now.Add(problemRevealDuration)
	label := speakerMessage("overviewJumpProgress", map[string]any{"index": groupedCount(index + 1), "total": groupedCount(len(lines))})
	a.showOverviewToast(label, before)
}

func (a *lab) showOverviewToast(label string, before ktory.Mode) {
	mode := a.doc.Editor.Mode
	if mode != before {
		label = messages().ProblemSwitched(problemModeName(mode)) + " · " + label
	}
	a.showFileToastFor(label, actionToastHold)
	a.files.toast.aboveSettings = true
	if mode != before {
		a.files.toast.Actions = []fileNoticeAction{{messages().ProblemSwitchBack(problemModeName(before)), func() { a.setMode(before) }}}
	}
}

func overviewNote(c *ui.Context, pal palette, width float32, content *settingsContent, message string) {
	text := newPreviewText(message, interfaceFont(11, 16, 400), width, 0, 0)
	content.add("", text.box.H+8, func() {
		settingsFormText(c, message, text, width, pal.speaker)
	})
}

func (a *lab) overviewEmpty(c *ui.Context, pal palette, width float32, content *settingsContent, message string, action settingAction) {
	text := newPreviewText(message, interfaceFont(13, 20, 400), max(1, width-32), 0, 0)
	height := text.box.H + 24
	if action.name != "" {
		height += 38
	}
	content.add("overview-empty", height, func() {
		ui.Column(c).Size(width, height).AlignItems(ui.Center).Justify(ui.Center).Gap(10).Children(func() {
			ui.Text(c, message).FontSize(13).TextColor(pal.speaker).MaxWidth(max(1, width-32)).TextAlign(ui.Center)
			if action.name != "" {
				ui.Row(c).Justify(ui.Center).Width(width).Children(func() {
					a.settingActionButton(c, pal, "overview-empty-action", action, 28, 12, 13, action.run == nil)
				})
			}
		})
	})
}

func (a *lab) statisticsSettings(c *ui.Context, pal palette, width float32, content *settingsContent) {
	stats := a.statistics.value
	content.heading(c, pal, tr("statsEntire"))
	for _, row := range []struct{ label, value string }{
		{tr("statsWords"), counted("statusWordCount", stats.Words)},
		{tr("statsDialogue"), counted("statsLines", stats.Dialogue)},
		{tr("statsNarration"), counted("statsLines", stats.Narration)},
		{tr("statsOptions"), counted("overviewCount", stats.Options)},
		{tr("statsSections"), counted("statsSectionCount", len(stats.Sections))},
	} {
		content.add("", 26, func() { overviewValueRow(c, pal, width, 26, row.label, row.value) })
	}
	overviewNote(c, pal, width, content, tr("statsWordDetail"))
	content.space(14)
	content.heading(c, pal, tr("settingsScriptSpeakers"))
	if len(stats.Speakers) == 0 {
		overviewNote(c, pal, width, content, tr("statsNoDialogue"))
	}
	total := 0
	for _, speaker := range stats.Speakers {
		total += speaker.Words
	}
	for i, speaker := range stats.Speakers {
		key := "statistics-speaker-" + strconv.Itoa(i)
		content.add(key, 36, func() {
			b := ui.ButtonBase(c).Key(key).Label(speaker.Name).Size(width, 36).Radius(6).
				Bind(a.settingsPage.focusControl(key)).HandleInput(a.handleApplicationOverlayKey).
				OnClick(func() {
					a.jumpToOverviewUse(key, speaker.Lines)
				})
			if b.Hovered() {
				b.Background(pal.text.Alpha(.06))
			}
			b.Column().AlignItems(ui.Stretch).Children(func() {
				ui.Row(c).Width(width).Height(24).Gap(5).AlignItems(ui.Center).Children(func() {
					ui.Text(c, speaker.Name).FontSize(13).TextColor(pal.text).SingleLine().MinWidth(0).Tooltip(speaker.Name)
					if speaker.Undeclared {
						ui.Text(c, tr("statsUndeclared")).FontSize(11).TextColor(pal.speaker).Shrink(0)
					}
					ui.Box(c).Grow(1)
					ui.Text(c, counted("statsLines", len(speaker.Lines))+" · "+counted("statusWordCount", speaker.Words)).
						FontSize(13).TextColor(pal.text).Shrink(0)
				})
				fraction := float32(speaker.Words) / float32(max(total, 1))
				ui.Box(c).Size(width, 4).Radius(2).Background(pal.text.Alpha(.12)).Draw(func(p *ui.Painter, box ui.Rect) {
					box.W *= fraction
					p.Fill(box, pal.text, 2)
				})
			})
		})
	}
	content.add("stats-translation", 24, func() {
		a.settingTextButton(c, pal, "stats-translation", tr("statsTranslation"), func() { a.openSettingsPage("languages", "") })
	})
	if len(stats.Sections) == 0 {
		return
	}
	content.space(16)
	content.heading(c, pal, tr("statsPerSection"))
	for _, section := range stats.Sections {
		key := "statistics-section-" + strconv.Itoa(section.Line)
		content.add(key, 28, func() {
			b := ui.ButtonBase(c).Key(key).Label(section.Name).Size(width, 28).Radius(6).
				Bind(a.settingsPage.focusControl(key)).HandleInput(a.handleApplicationOverlayKey).
				OnClick(func() { a.jumpToScriptLine(section.Line + 1) })
			if b.Hovered() {
				b.Background(pal.text.Alpha(.06))
			}
			b.Children(func() { overviewValueRow(c, pal, width, 28, section.Name, counted("statusWordCount", section.Words)) })
		})
	}
}

func overviewValueRow(c *ui.Context, pal palette, width, height float32, label, value string) {
	ui.Row(c).Size(width, height).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, label).FontSize(13).TextColor(pal.text).Grow(1).MinWidth(0).SingleLine().Tooltip(label)
		ui.Text(c, value).FontSize(13).TextColor(pal.text).Shrink(0)
	})
}
