package main

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
	"ktory-lab/motion"
)

const (
	settingsTop             float32 = 64
	settingsPanelLeft       float32 = 60
	settingsPanelRadius     float32 = 12
	settingsOpenDuration            = 280 * time.Millisecond
	settingsCloseDuration           = 200 * time.Millisecond
	settingSliderTrackWidth         = 160
	settingSliderGap                = 8
	settingSliderThumbSize          = 14
	settingSliderFontSize           = 12
)

type settingsPage struct {
	open, focusSearch                      bool
	category, query, shortcutQuery         string
	queryPreedit, shortcutPreedit          string
	queryInput, shortcutInput, recordInput ui.Handle
	controls                               map[string]*ui.Handle
	transitionTime                         time.Time
	progress, transitionFrom               float32
	selection                              motion.Spring
	scroll                                 settingsScroll
	toggles                                map[string]*motion.Spring
	reveal, highlighted                    string
	highlightTime                          time.Time
	recording                              shortcutRecording
	licenses                               map[string]bool
	association                            *fileAssociationStatus
	speakers                               speakerSettingsState
	languages                              scriptLanguagePage
}

type settingsScroll struct {
	viewport motion.Viewport
	wheel    motion.Wheel
	edge     motion.Spring
	holdEdge time.Time
	limit    float64
	height   float32
	reduced  bool
}

type settingsPageLayout struct {
	left, leftWidth, gap, rightWidth float32
}

func layoutSettingsPage(panelWidth float32) settingsPageLayout {
	total := max(0, min(panelWidth-2*48, 980))
	left, gap := float32(220), float32(48)
	if panelWidth+settingsPanelLeft < 900 {
		left, gap = 180, 32
	}
	left = min(left, total)
	return settingsPageLayout{(panelWidth - total) / 2, left, gap, max(0, min(680, total-left-gap))}
}

func isScriptSettingsCategory(category string) bool {
	return category == "speakers" || category == "languages"
}

func (a *lab) jumpToScriptLine(line int) {
	if a.client.marked != nil || line < 1 || line > len(a.doc.Editor.Script.Lines) {
		return
	}
	a.closeSettingsPage()
	index := line - 1
	e := a.doc.Editor
	pos := manuscriptPosition(e, index)
	if pos.Block != e.SourceLineID(index) {
		a.setMode(ktory.ScriptMode)
	}
	a.goToSourceLine(index)
}

func (a *lab) scriptSettingsDiagnostic(line int) string {
	if a.preview.errorBar.active && a.preview.errorSource == a.doc.Editor.Text && a.preview.errorBar.issue.Line == line {
		return a.preview.errorBar.issue.Message
	}
	return ""
}

func (a *lab) settingsPageComposing() bool {
	s := &a.settingsPage
	return s.open && (s.queryPreedit != "" || s.shortcutPreedit != "" || s.category == "speakers" &&
		(s.speakers.fieldPreedit != "" || s.speakers.queryPreedit != ""))
}

func (a *lab) settingsPageRecording() bool {
	return a.settingsPage.open && a.settingsPage.recording.id != ""
}

func (a *lab) toggleSettingsPage() {
	if a.settingsPage.open {
		a.closeSettingsPage()
		return
	}
	a.rememberPaletteCommand("app.settings")
	a.openSettingsPage("", "")
}

func (a *lab) openSettingsPage(category, item string) {
	s := &a.settingsPage
	if !s.open {
		a.paperRef.CancelFocus()
		a.previewRef.CancelFocus()
		a.search.input.CancelFocus()
		s.open, s.focusSearch = true, true
		s.transitionFrom, s.transitionTime = s.progress, a.fileNow()
		s.query, s.shortcutQuery = "", ""
		s.queryPreedit, s.shortcutPreedit = "", ""
		s.association = nil
		s.scroll.reset()
	}
	if category != "" {
		a.selectSettingsCategory(category)
	} else if s.category == "" {
		s.selectCategory("general")
	}
	if item != "" {
		s.reveal = item
	}
	a.menu.open = false
	a.ui.Invalidate()
}

func (a *lab) selectSettingsCategory(category string) {
	if a.settingsPage.category == "speakers" && category != "speakers" {
		a.finishSpeakerSettingsInput()
	}
	a.menu.open = false
	a.settingsPage.selectCategory(category)
}

func (s *settingsPage) selectCategory(category string) {
	s.category, s.query, s.shortcutQuery = category, "", ""
	s.queryPreedit, s.shortcutPreedit = "", ""
	s.reveal, s.highlighted = "", ""
	s.recording = shortcutRecording{}
	s.scroll.reset()
}

func (a *lab) closeSettingsPage() {
	s := &a.settingsPage
	if s.category == "speakers" {
		a.finishSpeakerSettingsInput()
		s.speakers.fieldPreedit, s.speakers.queryPreedit = "", ""
		s.speakers.portraitOpen, s.speakers.dialog.open = false, false
	}
	a.menu.open = false
	s.open, s.focusSearch = false, false
	s.queryPreedit, s.shortcutPreedit = "", ""
	s.recording = shortcutRecording{}
	s.transitionFrom, s.transitionTime = s.progress, a.fileNow()
	a.paperRef.Focus()
	a.ui.Invalidate()
}

func (a *lab) settingsPageKey(ev ui.InputEvent) bool {
	s := &a.settingsPage
	if !s.open || a.files.confirm != nil || ev.Kind != ui.InputKeyDown {
		return false
	}
	if s.recording.id != "" {
		return a.recordSettingsShortcut(ev)
	}
	if a.settingsPageComposing() {
		return false
	}
	switch {
	case a.matchesShortcut(ev, "edit.find"):
		s.focusSearch = true
	case ev.Mods == 0 && ev.Key == ui.KeyEscape:
		switch {
		case s.query != "":
			s.query = ""
			s.scroll.reset()
		case s.shortcutQuery != "":
			s.shortcutQuery = ""
			s.scroll.reset()
		default:
			a.closeSettingsPage()
		}
	default:
		return false
	}
	a.ui.Invalidate()
	return true
}

func (s *settingsPage) control(key string) *ui.Handle {
	if s.controls == nil {
		s.controls = make(map[string]*ui.Handle)
	}
	if s.controls[key] == nil {
		s.controls[key] = new(ui.Handle)
	}
	return s.controls[key]
}

func (s *settingsPage) focusedControl(c *ui.Context) *ui.Handle {
	if s.speakers.queryInput.Focused(c) {
		return &s.speakers.queryInput
	}
	if s.shortcutInput.Focused(c) {
		return &s.shortcutInput
	}
	for _, ref := range s.controls {
		if ref.Focused(c) {
			return ref
		}
	}
	return &s.queryInput
}

func (s *settingsPage) advanceTransition(now time.Time, reduced bool) bool {
	duration, target := settingsCloseDuration, float32(0)
	if s.open {
		duration, target = settingsOpenDuration, 1
	}
	elapsed := now.Sub(s.transitionTime)
	if reduced || elapsed >= duration || s.transitionFrom == target {
		s.progress, s.transitionFrom = target, target
		return false
	}
	t := float64(max(0, elapsed)) / float64(duration)
	eased := t * t * t
	if s.open {
		// Normalize the critically damped step response to finish at 280 ms.
		const frequency = 2 * math.Pi
		phase := frequency * t
		eased = (1 - (1+phase)*math.Exp(-phase)) / (1 - (1+frequency)*math.Exp(-frequency))
	}
	s.progress = s.transitionFrom + (target-s.transitionFrom)*float32(eased)
	return true
}

func (a *lab) renderSettingsPage(c *ui.Context, width, height float32, pal palette) {
	s := &a.settingsPage
	if s.advanceTransition(a.now, a.reduceMotion(c)) {
		c.AnimationFrame()
	}
	if !s.open && s.progress == 0 {
		return
	}
	maskAlpha, shadowAlpha := float32(.06), float32(.16)
	if pal.dark {
		maskAlpha, shadowAlpha = .24, .40
	}
	black := ui.Hex("#000000")
	mask := ui.Box(c).Key("settings-mask").Absolute().Left(0).Top(0).Size(settingsPanelLeft, height).
		Background(black.Alpha(maskAlpha * s.progress)).Role(ui.RoleNone).KeepFocus()
	if s.open {
		mask.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown && ev.Button == 0 && !ev.Canceled {
				a.closeSettingsPage()
			}
			return true
		})
	} else {
		mask.PassThrough()
	}
	panelWidth := max(0, width-settingsPanelLeft)
	layout := layoutSettingsPage(panelWidth)
	catalog := a.settingsCatalog()
	ui.Box(c).Key("settings-page").Absolute().Left(settingsPanelLeft).Top(0).Size(panelWidth, height).
		Translate(panelWidth*(1-s.progress), 0).Background(pal.paper).Radius(settingsPanelRadius, 0, 0, settingsPanelRadius).
		Shadow(-6, 0, 32, 0, black.Alpha(shadowAlpha)).Clip().Role(ui.RoleNone).
		TabStop(false).FocusRing(false).HandleInput(a.handleApplicationOverlayKey).
		IgnoreInput(!s.open).AccessHidden(!s.open).Draw(func(p *ui.Painter, box ui.Rect) {
		drawSettingsPanelEdge(p, box, pal.text.Alpha(.10))
	}).Children(func() {
		bar := c.TitleBar()
		left := max(0, bar.Left-settingsPanelLeft)
		if ui.Box(c).Absolute().Top(0).Left(left).Size(max(0, panelWidth-left-bar.Right), 44).
			DragWindow().WindowDoubleClicked() {
			a.toggleWindowMaximize()
		}
		a.settingsSidebar(c, pal, layout, max(0, height-settingsTop-12), catalog)
		a.settingsRight(c, pal, layout, max(0, height-settingsTop), catalog)
		if a.files.notice != nil {
			noticeWidth := max(0, panelWidth-left-bar.Right)
			ui.Box(c).Absolute().Left(left+16).Top(12).Size(max(0, noticeWidth-32), 32).Children(func() {
				a.renderFileNotice(c, noticeWidth, 32, pal)
			})
		}
		a.renderToastAt(c, panelWidth, height, pal)
	})
}

func drawSettingsPanelEdge(p *ui.Painter, box ui.Rect, ink ui.Color) {
	const inset = .5
	const radius = settingsPanelRadius - inset
	const tangent = radius * .55228475 // Bézier approximation of a quarter circle.
	x, top, bottom := box.X+inset, box.Y+inset, box.Y+box.H-inset
	var edge ui.Path
	edge.MoveTo(x+radius, top).CubeTo(x+radius-tangent, top, x, top+radius-tangent, x, top+radius).
		LineTo(x, bottom-radius).CubeTo(x, bottom-radius+tangent, x+radius-tangent, bottom, x+radius, bottom)
	p.StrokePath(&edge, 1, ink)
}

func (a *lab) settingsSidebar(c *ui.Context, pal palette, layout settingsPageLayout, height float32, catalog []settingsCategory) {
	s := &a.settingsPage
	ui.Column(c).Key("settings-categories").Absolute().Left(layout.left).Top(settingsTop).Width(layout.leftWidth).
		Children(func() {
			ui.Text(c, messages().SettingsTitle()).FontSize(22).FontWeight(600).FixedLineHeight(27).TextColor(pal.text)
			ui.Box(c).Height(16)
			pageSearch(c, "settings-search", layout.leftWidth, pal, &s.query, messages().SettingsSearch(), &s.queryInput,
				&s.queryPreedit, &s.focusSearch, func() {
					s.recording = shortcutRecording{}
					if s.category == "speakers" && searchQuery(s.query, s.queryPreedit) != "" {
						a.finishSpeakerSettingsInput()
					}
					s.scroll.reset()
				}, a.handleApplicationOverlayKey)
			ui.Box(c).Height(20)
			fileName := messages().SettingsScriptUntitled()
			if a.doc.Path != "" {
				fileName = filepath.Base(a.doc.Path)
			}
			ui.Scroll(c).Width(layout.leftWidth).Height(max(0, height-97)).Children(func() {
				ui.Column(c).Width(layout.leftWidth).Children(func() {
					a.settingsCategories(c, pal, layout.leftWidth, catalog, fileName)
				})
			})
		})
}

func (a *lab) settingsCategories(c *ui.Context, pal palette, width float32, catalog []settingsCategory, fileName string) {
	s := &a.settingsPage
	ui.Text(c, messages().SettingsScript(fileName)).FontSize(11).TextColor(pal.speaker).
		FixedLineHeight(22).SingleLine().Tooltip(fileName)
	ui.Column(c).Width(width).Children(func() {
		selected := -1
		const programHeadingSpace float32 = 34
		rowY := func(index int) float32 {
			y := float32(index * 32)
			if index >= scriptSettingsCategoryCount {
				y += programHeadingSpace
			}
			return y
		}
		for i, category := range catalog {
			if category.id == s.category && searchQuery(s.query, s.queryPreedit) == "" {
				selected = i
				break
			}
		}
		if selected >= 0 {
			if step(&s.selection, float64(rowY(selected)), a.frameDelta(), motion.Caret, false, a.reduceMotion(c)) {
				c.AnimationFrame()
			}
			ui.Box(c).Absolute().Top(float32(s.selection.Value)).Left(0).Size(width, 32).
				Radius(6).Background(pal.text.Alpha(.10)).Role(ui.RoleNone).IgnoreInput(true)
		}
		for i, category := range catalog {
			if i == scriptSettingsCategoryCount {
				ui.Box(c).Height(programHeadingSpace - 22)
				ui.Text(c, messages().SettingsProgram()).FontSize(11).TextColor(pal.speaker).FixedLineHeight(22)
			}
			name := tr(category.label)
			b := ui.ButtonBase(c).Key(category.id).Label(name).Size(width, 32).PaddingX(10).
				Radius(6).Justify(ui.Start).AccessSelected(selected == i).Bind(s.control("category." + category.id)).HandleInput(a.handleApplicationOverlayKey)
			if i != selected && b.Hovered() {
				b.Background(pal.text.Alpha(.06))
			}
			b.Children(func() { ui.Text(c, name).FontSize(13).TextColor(pal.text) })
			b.OnClick(func() { a.selectSettingsCategory(category.id) })
		}
	})
}

func pageSearch(c *ui.Context, key string, width float32, pal palette, value *string, placeholder string, ref *ui.Handle,
	preedit *string, focus *bool, onChange func(), onInput func(ui.InputEvent) bool) {
	ui.Row(c).Key(key).Size(width, 34).Radius(8).PaddingX(10).Gap(8).AlignItems(ui.Center).
		Background(popupFill(pal)).Border(1, pal.text.Alpha(.10)).Children(func() {
		ui.Box(c).Size(14, 14).Shrink(0).Role(ui.RoleNone).Draw(func(out *ui.Painter, box ui.Rect) {
			out.Stroke(ui.Rect{X: box.X + 1, Y: box.Y + 1, W: 9, H: 9}, pal.speaker, 4.5, 1.4)
			out.StrokePolyline([][2]float32{{box.X + 8.5, box.Y + 8.5}, {box.X + 13, box.Y + 13}}, 1.4, pal.speaker)
		})
		input := ui.TextInputBase(c, value).Label(placeholder).Placeholder(placeholder).PlaceholderColor(pal.speaker.Alpha(.60)).
			FontSize(13).TextColor(pal.text).CaretColor(pal.text).Height(28).Grow(1).MinWidth(0).PaddingX(0).FocusRing(false).
			Bind(ref).HandleInput(onInput).ObserveInput(func(ev ui.InputEvent) {
			previous := *preedit
			trackSearchPreedit(ev, preedit)
			if *preedit != previous {
				onChange()
			}
		}).OnChange(onChange)
		if input.FocusLeft() && *preedit != "" {
			*preedit = ""
			onChange()
			c.AnimationFrame()
		}
		if *focus {
			input.Focus()
			*focus = false
		}
	})
}

type settingsContent struct {
	height float32
	items  []settingsContentItem
}

type settingsContentItem struct {
	id        string
	y, height float32
	draw      func()
}

func (content *settingsContent) space(px float32) {
	content.height += px
}

func (content *settingsContent) add(id string, height float32, render func()) {
	content.items = append(content.items, settingsContentItem{id, content.height, height, render})
	content.height += height
}

func (content *settingsContent) heading(c *ui.Context, pal palette, label string) {
	content.add("", 18, func() {
		ui.Text(c, label).FontSize(12).TextColor(pal.speaker).Role(ui.RoleHeading).Level(3)
	})
	content.space(8)
}

func (a *lab) settingsRight(c *ui.Context, pal palette, layout settingsPageLayout, height float32, catalog []settingsCategory) {
	s := &a.settingsPage
	width := layout.rightWidth
	left := layout.left + layout.leftWidth + layout.gap
	category := catalog[scriptSettingsCategoryCount]
	for _, entry := range catalog {
		if entry.id == s.category {
			category = entry
			break
		}
	}
	query := searchQuery(s.query, s.queryPreedit)
	searching := query != ""
	title := tr(category.label)
	var content settingsContent
	if searching {
		title = messages().SettingsResults()
		for _, scriptCategory := range catalog[:scriptSettingsCategoryCount] {
			label := tr(scriptCategory.label)
			if matchesSettingsText(query, label, tr(scriptCategory.keywords)) {
				content.add("search-"+scriptCategory.id, 40, func() {
					a.settingButton(c, pal, "search-"+scriptCategory.id, settingAction{name: label, run: func() {
						a.selectSettingsCategory(scriptCategory.id)
					}})
				})
			}
		}
		a.settingSections(c, pal, width, &content, searchSettings(catalog, query))
	} else {
		switch category.id {
		case "speakers":
			a.speakerSettings(c, pal, width, max(0, height-60), &content)
		case "languages":
			a.scriptLanguageSettings(c, pal, width, &content)
		case "shortcuts":
			a.shortcutSettings(c, pal, width, &content)
		case "about":
			a.aboutSettings(c, pal, width, &content, category.sections)
		default:
			a.settingSections(c, pal, width, &content, category.sections)
			content.space(24)
			content.add("", 24, func() {
				a.settingTextButton(c, pal, "restore-category", messages().SettingsRestoreCategory(), func() {
					a.resetSettingsCategory(category.id)
				})
			})
		}
	}
	ui.Text(c, title).Key("settings-content-title").Absolute().Left(left).Top(settingsTop).Width(width).
		FontSize(20).FontWeight(600).FixedLineHeight(24).TextColor(pal.text).Role(ui.RoleHeading).Level(2)
	y := settingsTop + 48
	if !searching && category.id == "shortcuts" {
		ui.Box(c).Absolute().Left(left).Top(y).Width(width).Children(func() {
			focus := false
			pageSearch(c, "settings-shortcut-search", width, pal, &s.shortcutQuery, messages().SettingsSearchShortcuts(),
				&s.shortcutInput, &s.shortcutPreedit, &focus, func() { s.scroll.reset() }, a.handleApplicationOverlayKey)
		})
		y += 48
	}
	viewportHeight := max(0, height-(y-settingsTop)-12)
	if searching && len(content.items) == 0 {
		ui.Row(c).Absolute().Left(left).Top(y).Size(width, viewportHeight).Center().Children(func() {
			ui.Text(c, messages().SettingsNoResults()).FontSize(13).TextColor(pal.speaker)
		})
		return
	}
	s.scroll.height = viewportHeight
	s.scroll.limit = max(0, float64(content.height-viewportHeight))
	if s.reveal != "" {
		for _, item := range content.items {
			if item.id == s.reveal {
				s.scroll.wheel.Reset()
				s.scroll.edge.Snap(0)
				target := min(s.scroll.limit, max(0, float64(item.y-(viewportHeight-item.height)/2)))
				if a.reduceMotion(c) {
					s.scroll.viewport.Snap(target)
				} else {
					s.scroll.viewport.Retarget(target)
				}
				s.highlighted, s.highlightTime = item.id, a.now
				break
			}
		}
		s.reveal = ""
	}
	s.scroll.update(c, a.now, a.frameDelta(), a.reduceMotion(c))
	ui.Box(c).Key("settings-viewport").Absolute().Left(left).Top(y).Size(width, viewportHeight).Clip().
		HandleInput(s.scroll.input).Children(func() {
		offset := float32(s.scroll.viewport.Value + s.scroll.edge.Value)
		for index, item := range content.items {
			if item.y+item.height < offset-32 || item.y > offset+viewportHeight+32 {
				continue
			}
			key := item.id
			if key == "" {
				key = fmt.Sprintf("settings-content-%d", index)
			}
			node := ui.Column(c).Key(key).Absolute().Left(0).Top(item.y-offset).Size(width, item.height)
			if item.id != "" && item.id == s.highlighted {
				ratio := float32(1 - a.now.Sub(s.highlightTime).Seconds()/1.2)
				if ratio > 0 {
					node.Radius(6).Background(pal.text.Alpha(.08 * ratio))
					c.AnimationFrame()
				} else {
					s.highlighted = ""
				}
			}
			node.Children(item.draw)
		}
	})
}

func (s *settingsScroll) reset() {
	s.viewport.Snap(0)
	s.wheel.Reset()
	s.edge.Snap(0)
	s.holdEdge = time.Time{}
}

func (s *settingsScroll) input(ev ui.InputEvent) bool {
	if ev.Kind != ui.InputScroll || s.limit == 0 || ev.DY == 0 {
		return false
	}
	s.viewport.Snap(s.viewport.Value)
	if ev.Precise || s.reduced {
		s.wheel.Reset()
		s.apply(float64(ev.DY), false)
		s.holdEdge = ev.Time.Add(60 * time.Millisecond)
	} else {
		s.wheel.Add(float64(ev.DY))
	}
	return true
}

func (s *settingsScroll) apply(delta float64, wheel bool) {
	band := motion.Band(float64(s.height))
	if edge := s.edge.Value; edge*delta < 0 {
		pulled := motion.Pull(edge, delta, band, wheel)
		s.edge.Snap(pulled)
		delta -= pulled - edge
	}
	want := s.viewport.Value + delta
	value := min(max(0, want), s.limit)
	s.viewport.Snap(value)
	if !s.reduced && value != want {
		s.edge.Snap(motion.Pull(s.edge.Value, want-value, band, wheel))
	}
}

func (s *settingsScroll) update(c *ui.Context, now time.Time, dt time.Duration, reduced bool) {
	s.reduced = reduced
	if s.viewport.Value > s.limit {
		s.viewport.Snap(s.limit)
	}
	if reduced {
		s.edge.Snap(0)
	}
	moving := s.viewport.Step(dt)
	if s.wheel.Active() {
		s.apply(s.wheel.Step(dt), true)
		moving = moving || s.wheel.Active()
	}
	if s.edge.Value != 0 && !s.wheel.Active() {
		if now.Before(s.holdEdge) {
			c.After(s.holdEdge.Sub(now))
		} else {
			moving = step(&s.edge, 0, dt, motion.EdgeReturn, false, reduced) || moving
		}
	}
	if moving {
		c.AnimationFrame()
	}
}

func (a *lab) settingSections(c *ui.Context, pal palette, width float32, content *settingsContent, sections []settingsSection) {
	for index, section := range sections {
		if section.heading != "" {
			if index > 0 {
				content.space(28)
			}
			content.heading(c, pal, tr(section.heading))
		}
		for i, row := range section.rows {
			a.settingRow(c, pal, width, content, row, i > 0)
		}
	}
}

func (a *lab) settingRow(c *ui.Context, pal palette, width float32, content *settingsContent, row settingRow, separator bool) {
	if row.id == "Association" {
		row = a.settingAssociationRow(row)
	}
	controlWidth := measureSettingControl(c, row)
	// Leave one pixel between the controls and the viewport clip.
	const rightInset = 1
	labelWidth := max(1, width-rightInset-controlWidth-24)
	name := newPreviewText(row.name, interfaceFont(14, 18, 400), labelWidth, 0, 0)
	detail := newPreviewText(row.detail, interfaceFont(12, 18, 400), labelWidth, 0, 0)
	status := newPreviewText(row.status, interfaceFont(12, 18, 400), labelWidth, 0, 0)
	if row.detail == "" {
		detail.box.H = 0
	}
	if row.status == "" {
		status.box.H = 0
	}
	height := max(56, 24+name.box.H+detail.box.H+status.box.H)
	if row.footer.run != nil {
		height += 34
	}
	content.add(row.id, height, func() {
		group := ui.Column(c).Height(height).Width(width).Disabled(row.disabled)
		if row.disabled {
			group.Opacity(.40)
		}
		if separator {
			group.BorderWidth(1, 0, 0, 0).BorderColor(pal.text.Alpha(.08))
		}
		group.Children(func() {
			bodyHeight := height
			if row.footer.run != nil {
				bodyHeight -= 34
			}
			ui.Row(c).Width(width).Height(bodyHeight).PaddingRight(rightInset).AlignItems(ui.Center).
				Justify(ui.SpaceBetween).Children(func() {
				ui.Box(c).Size(labelWidth, name.box.H+detail.box.H+status.box.H).Shrink(0).
					Role(ui.RoleText).Label(strings.TrimSpace(row.name + " " + row.detail + " " + row.status)).
					Draw(func(out *ui.Painter, box ui.Rect) {
						paintPreviewText(out, name, box.X, box.Y, pal.text)
						if row.detail != "" {
							paintPreviewText(out, detail, box.X, box.Y+name.box.H, pal.speaker.Alpha(.75))
						}
						if row.status != "" {
							paintPreviewText(out, status, box.X, box.Y+name.box.H+detail.box.H, pal.speaker)
						}
					})
				a.settingControl(c, pal, row, controlWidth)
			})
			if row.footer.run != nil {
				a.settingButton(c, pal, row.id+".footer", row.footer)
			}
		})
	})
}

func measureSettingControl(c *ui.Context, row settingRow) float32 {
	switch {
	case row.toggle != nil:
		return 36
	case row.slider != nil:
		return settingSliderTrackWidth + settingSliderGap + settingLabelWidth(c, "100%", settingSliderFontSize)
	case len(row.options) != 0:
		width := float32(4)
		for _, option := range row.options {
			width += settingLabelWidth(c, tr(option.name), 12.5) + 24
		}
		return width
	default:
		width := float32(0)
		for _, button := range row.buttons {
			width += settingButtonWidth(c, button)
		}
		return width + 6*float32(max(0, len(row.buttons)-1))
	}
}

func settingLabelWidth(c *ui.Context, text string, size float32) float32 {
	w, _ := c.MeasureText(0, ui.Span{Text: text, Size: size})
	return float32(math.Ceil(float64(w)))
}

func (a *lab) settingControl(c *ui.Context, pal palette, row settingRow, width float32) {
	switch {
	case row.toggle != nil:
		a.settingToggle(c, pal, row)
	case row.slider != nil:
		a.settingSlider(c, pal, row, width)
	case len(row.options) != 0:
		ui.Row(c).Size(width, 28).Shrink(0).Padding(2).Radius(8).Background(pal.text.Alpha(.06)).
			Children(func() {
				for i, choice := range row.options {
					name := tr(choice.name)
					button := ui.ButtonBase(c).Key(choice.name).Label(name).Role(ui.RoleRadio).
						Checked(choice.active).Size(settingLabelWidth(c, name, 12.5)+24, 24).Radius(6).
						Bind(a.settingsPage.control(fmt.Sprintf("%s.option.%d", row.id, i))).HandleInput(a.handleApplicationOverlayKey)
					ink := pal.text
					if choice.active {
						button.Background(pal.text)
						ink = pal.paper
					} else if button.Hovered() {
						button.Background(pal.text.Alpha(.08))
					}
					button.Children(func() { ui.Text(c, name).FontSize(12.5).TextColor(ink) }).OnClick(choice.choose)
				}
			})
	case len(row.buttons) != 0:
		ui.Row(c).Width(width).Shrink(0).AlignItems(ui.Center).Gap(6).Children(func() {
			for i, button := range row.buttons {
				a.settingButton(c, pal, fmt.Sprintf("%s.button.%d", row.id, i), button)
			}
		})
	}
}

func (a *lab) settingToggle(c *ui.Context, pal palette, row settingRow) {
	s := &a.settingsPage
	if s.toggles == nil {
		s.toggles = make(map[string]*motion.Spring)
	}
	track, target := pal.text.Alpha(.18), float64(0)
	if row.on {
		track, target = pal.text, 16
	}
	thumb := s.toggles[row.id]
	if thumb == nil {
		thumb = new(motion.Spring)
		thumb.Snap(target)
		s.toggles[row.id] = thumb
	}
	if step(thumb, target, a.frameDelta(), 160*time.Millisecond, false, a.reduceMotion(c)) {
		c.AnimationFrame()
	}
	ui.ButtonBase(c).Key("switch").Label(row.name).Role(ui.RoleSwitch).Checked(row.on).
		Size(36, 20).Radius(10).Background(track).Bind(s.control(row.id)).HandleInput(a.handleApplicationOverlayKey).
		Draw(func(out *ui.Painter, box ui.Rect) {
			out.Fill(ui.Rect{X: box.X + 2 + float32(thumb.Value), Y: box.Y + 2, W: 16, H: 16}, pal.paper, 8)
		}).OnClick(row.toggle)
}

func (a *lab) settingSlider(c *ui.Context, pal palette, row settingRow, width float32) {
	const trackWidth = settingSliderTrackWidth
	const radius = settingSliderThumbSize / 2
	const travel = trackWidth - settingSliderThumbSize
	r := row.slider
	percent := fmt.Sprintf("%d%%", r.value)
	ui.Row(c).Size(width, 24).Shrink(0).AlignItems(ui.Center).Gap(settingSliderGap).Children(func() {
		track := ui.Box(c).Key("slider").Size(trackWidth, 24).Shrink(0).Focusable().Role(ui.RoleSlider).Label(row.name).
			Range(float64(r.minimum), float64(r.maximum), float64(r.value)).Bind(a.settingsPage.control(row.id))
		track.HandleInput(func(ev ui.InputEvent) bool {
			switch ev.Kind {
			case ui.InputPointerDown, ui.InputPointerMove, ui.InputPointerUp:
				if ev.Button != 0 || ev.Canceled {
					return false
				}
				fraction := float64(min(travel, max(0, ev.X-radius))) / travel
				value := r.minimum + int(math.Round(fraction*float64(r.maximum-r.minimum)/float64(r.increment)))*r.increment
				r.change(value)
				return true
			case ui.InputScroll:
				return a.settingsPage.scroll.input(ev)
			case ui.InputKeyDown:
				if ev.Mods == 0 && (ev.Key == ui.KeyLeft || ev.Key == ui.KeyRight) {
					delta := r.keyStep
					if ev.Key == ui.KeyLeft {
						delta = -delta
					}
					r.change(max(r.minimum, min(r.maximum, r.value+delta)))
					return true
				}
				return a.handleApplicationOverlayKey(ev)
			}
			return false
		}).Draw(func(out *ui.Painter, box ui.Rect) {
			y := box.Y + (box.H-4)/2
			fraction := float32(r.value-r.minimum) / float32(r.maximum-r.minimum)
			center := radius + travel*fraction
			out.Fill(ui.Rect{X: box.X, Y: y, W: trackWidth, H: 4}, pal.text.Alpha(.15), 2)
			out.Fill(ui.Rect{X: box.X, Y: y, W: trackWidth * fraction, H: 4}, pal.text, 2)
			knob := ui.Rect{X: box.X + center - radius, Y: box.Y + box.H/2 - radius, W: settingSliderThumbSize, H: settingSliderThumbSize}
			out.Fill(knob, pal.paper, radius)
			out.Stroke(knob, pal.text.Alpha(.30), radius, 1)
		})
		ui.Text(c, percent).Width(width - trackWidth - settingSliderGap).Shrink(0).
			FontSize(settingSliderFontSize).TextAlign(ui.End).SingleLine().TextColor(pal.text)
	})
}

func settingButtonWidth(c *ui.Context, action settingAction) float32 {
	// Twelve pixels of padding and a one-pixel border on each side.
	return settingLabelWidth(c, action.name, 13) + 26
}

func (a *lab) settingButton(c *ui.Context, pal palette, key string, action settingAction) ui.Element {
	return a.settingActionButton(c, pal, key, action, 28, 12, 13).AlignSelf(ui.Start)
}

func (a *lab) settingActionButton(c *ui.Context, pal palette, key string, action settingAction, height, padding, fontSize float32) ui.Element {
	width := settingLabelWidth(c, action.name, fontSize) + 2*(padding+1)
	b := ui.ButtonBase(c).Key(key).Label(action.name).Size(width, height).PaddingX(padding).Radius(8).
		Border(1, pal.text.Alpha(.15)).Bind(a.settingsPage.control(key)).HandleInput(a.handleApplicationOverlayKey)
	if b.Hovered() {
		b.Background(pal.text.Alpha(.08))
	}
	color := pal.text
	if action.risk {
		color = ui.Hex("#B4473A")
		if pal.dark {
			color = ui.Hex("#E07A6B")
		}
	}
	return b.Children(func() { ui.Text(c, action.name).FontSize(fontSize).TextColor(color) }).OnClick(action.run)
}

func (a *lab) settingTextButton(c *ui.Context, pal palette, key, label string, run func()) ui.Element {
	b := ui.ButtonBase(c).Key(key).Label(label).Height(24).AlignSelf(ui.Start).Bind(a.settingsPage.control(key)).HandleInput(a.handleApplicationOverlayKey)
	hover := b.Hovered()
	return b.Children(func() {
		text := ui.Text(c, label).FontSize(12).TextColor(pal.speaker)
		if hover {
			text.Underline()
		}
	}).OnClick(run)
}

func settingDropdownChevron(button ui.Element, ink ui.Color) {
	button.PaddingRight(26).Draw(func(p *ui.Painter, box ui.Rect) {
		const width, stroke = 10, 1.5
		const halfSpan = (width - stroke) / 2 // Include the round caps in the icon width.
		x, y := box.X+box.W-10-width/2, box.Y+box.H/2
		p.StrokePolyline([][2]float32{{x - halfSpan, y - 2.5}, {x, y + 2.5}, {x + halfSpan, y - 2.5}}, stroke, ink)
	})
}
