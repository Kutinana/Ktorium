package main

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/motion"
)

const (
	settingsRevealDuration = 1200 * time.Millisecond
	settingsContentInset   = 16
)

type settingsTarget struct {
	category, item string
	child          int
}

type settingsFocus struct {
	ref         *ui.Handle
	top, height float32
}

type settingsPageLayer struct {
	state                 *settingsPage
	fromX, toX, fromAlpha float32
}

func (layer settingsPageLayer) position(progress float32) float32 {
	return layer.fromX + (layer.toX-layer.fromX)*progress
}

type settingsPage struct {
	open, focusSearch                      bool
	category, query, shortcutQuery         string
	queryPreedit, shortcutPreedit          string
	queryInput, shortcutInput, recordInput ui.Handle
	controls                               map[string]*ui.Handle
	controlPositions                       map[string]*motion.Spring
	returnFocus, menuFocus, pendingFocus   *ui.Handle
	focusOrder                             []settingsFocus
	focusRow                               settingsFocus
	focusIndex                             int
	collectFocus, focusFirst               bool

	lastCategory, selected                 string
	targets                                []settingsTarget
	selection                              motion.Spring
	selectedHeight                         float32
	revealSelection                        bool
	rootScroll, childScroll, problemScroll panelScroll
	problemReturn                          bool
	rootReturn, childReturn                string
	child                                  int

	transition, offset, change, width motion.Spring
	outgoing                          []settingsPageLayer
	pageFromX, pageFromAlpha          float32
	pageLayer                         int
	rendered, paintingOutgoing        bool
	scroll                            panelScroll
	reveal, highlighted               string
	highlightUntil                    time.Time
	recording                         shortcutRecording
	speakers                          speakerSettingsState
	languages                         scriptLanguagePage
	tags                              tagSettingsPage
	history                           historySettingsPage
	assetQuery, assetPreedit          string
	assetFilter                       int
	assetsMissing                     bool
	assetRows                         []assetFocusRow
}

func settingsPageWidth(category string) float32 {
	switch category {
	case "shortcuts", "problems", "assets", "tag-detail", "history":
		return 520
	case "history-detail":
		return 880
	default:
		return 380
	}
}

func settingsCardBounds(anchor ui.Rect, width, height float32) ui.Rect {
	h := max(0, min(560, height-24))
	return ui.Rect{X: anchor.X + anchor.W + 8, Y: max(12, anchor.Y+anchor.H-h),
		W: max(300, min(380, width-76)), H: h}
}

func (a *lab) settingsPageComposing() bool {
	s := a.settingsPage
	return s.open && (s.queryPreedit != "" || s.shortcutPreedit != "" || s.category == "speakers" &&
		(s.speakers.fieldPreedit != "" || s.speakers.queryPreedit != "") ||
		s.category == "assets" && s.assetPreedit != "" || s.history.dialog.open && s.history.dialog.preedit != "" ||
		s.category == "tags" && (s.tags.preedit != "" || s.tags.fieldPreedit != ""))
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
	s := a.settingsPage
	if !s.open {
		s.history.refreshList()
		s.returnFocus = a.overlayFocus
		if s.returnFocus == nil {
			s.returnFocus = &a.paperRef
		}
		s.returnFocus.CancelFocus()
		s.open, s.rendered = true, false
		a.assetBrowser.poll, a.tagPoll = time.Time{}, time.Time{}
		s.category, s.child = "", 0
		s.query, s.shortcutQuery = "", ""
		s.queryPreedit, s.shortcutPreedit = "", ""
		s.selected = settingsTarget{category: s.lastCategory}.key()
		s.selection = motion.Spring{}
		s.selectedHeight, s.revealSelection = 0, true
		s.scroll.reset()
		s.outgoing = nil
		s.problemReturn = false
		s.focusSearch = true
	}
	if category != "" || s.category != "" {
		a.navigateSettings(settingsTarget{category: category, item: item}, 1, "")
	}
	a.menu.open = false
	a.ui.Invalidate()
}

func (s *settingsPage) pageProgress() float32 {
	if len(s.outgoing) == 0 {
		return 1
	}
	return float32(s.change.Value)
}

func (s *settingsPage) pagePosition(progress float32) (x, alpha float32) {
	return s.pageFromX * (1 - progress), s.pageFromAlpha + (1-s.pageFromAlpha)*progress
}

func (s *settingsPage) startPageChange(target settingsTarget, direction float32) {
	progress := s.pageProgress()
	x, alpha := s.pagePosition(progress)
	old := *s
	old.outgoing, old.controls, old.focusOrder, old.targets = nil, nil, nil, nil
	old.speakers.focusID = false
	old.paintingOutgoing = true

	// Preserve every visible layer at its current position and opacity.
	// Returning to a visible page keeps its place in the paint order, too.
	layers := make([]settingsPageLayer, 0, len(s.outgoing)+1)
	s.pageFromX, s.pageFromAlpha = 24*direction, 0
	pageLayer := -1
	add := func(layer settingsPageLayer) {
		if layer.state.category == target.category && layer.state.child == target.child {
			pageLayer = len(layers)
			s.pageFromX, s.pageFromAlpha = layer.fromX, layer.fromAlpha
		} else if layer.fromAlpha > 0 {
			layers = append(layers, layer)
		}
	}
	for i, layer := range s.outgoing {
		if i == s.pageLayer {
			add(settingsPageLayer{&old, x, -24 * direction, alpha})
		}
		add(settingsPageLayer{layer.state, layer.position(progress), -24 * direction, layer.fromAlpha * (1 - progress)})
	}
	if len(s.outgoing) == 0 || s.pageLayer == len(s.outgoing) {
		add(settingsPageLayer{&old, x, -24 * direction, alpha})
	}
	if pageLayer < 0 {
		pageLayer = len(layers)
	}
	s.outgoing, s.pageLayer = layers, pageLayer
	s.change.Snap(0)
}

func (a *lab) navigateSettings(target settingsTarget, direction float32, returnKey string) {
	s := a.settingsPage
	if s.category == "speakers" {
		a.finishSpeakerSettingsInput()
	}
	if s.category == "tags" && s.child != 0 && (target.category != "tags" || target.child != s.child) {
		a.finishTagInput()
	}
	if s.category == "assets" && target.category != "assets" {
		a.leaveAssetPage()
	}
	if target.category != s.category {
		if target.category == "assets" {
			a.assetBrowser.poll = time.Time{}
		}
		if target.category == "tags" {
			a.tagPoll = time.Time{}
		}
	}
	a.menu.open = false
	s.menuFocus = nil
	s.cancelPendingFocus()
	s.focusSearch, s.focusFirst = false, false
	s.revealSelection = false
	s.recording = shortcutRecording{}
	s.queryPreedit, s.shortcutPreedit = "", ""
	s.speakers.queryPreedit, s.speakers.fieldPreedit = "", ""
	s.speakers.portraitOpen = false
	viewChanged := s.category != target.category || s.child != target.child
	if viewChanged && s.rendered {
		s.startPageChange(target, direction)
	}
	if direction > 0 && s.category == "" {
		s.rootScroll, s.rootReturn = s.scroll, returnKey
	} else if direction > 0 && s.child == 0 && target.child != 0 {
		s.childScroll, s.childReturn = s.scroll, returnKey
	}
	if target.category != "" && target.category != s.category {
		s.lastCategory = target.category
		s.shortcutQuery, s.speakers.query = "", ""
	}
	if target.category == "problems" && s.category != "problems" && !s.problemReturn {
		a.problems.selected = 0
	}
	s.category, s.child = target.category, target.child
	if s.category == "about" {
		a.update.badge = false
	}
	if s.category != "history" || s.child != 0 {
		s.history.dialog.open = false
	}
	if s.category != "speakers" {
		s.problemReturn = false
	}
	if s.category == "speakers" && s.child != 0 {
		a.speakerSettingsState().selectSpeaker(s.child)
	}
	s.reveal, s.highlighted = target.item, ""
	s.scroll.reset()
	switch {
	case s.category == "":
		s.focusSearch = true
	case s.child == 0 && s.category == "speakers":
		s.pendingFocus = &a.speakerSettingsState().queryInput
	case s.category == "problems":
		a.focusProblemSelection()
	case s.category == "shortcuts":
		s.pendingFocus = &s.shortcutInput
	default:
		s.focusFirst = true
	}
	a.ui.Invalidate()
}

func (a *lab) backSettingsPage() {
	s := a.settingsPage
	if s.category == "" {
		return
	}
	if s.child != 0 {
		a.navigateSettings(settingsTarget{category: s.category}, -1, "")
		s.scroll = s.childScroll
		if s.childReturn != "" {
			s.pendingFocus = s.control(s.childReturn)
		}
		return
	}
	if s.category == "speakers" && s.problemReturn {
		a.navigateSettings(settingsTarget{category: "problems"}, -1, "")
		s.scroll = s.problemScroll
		return
	}
	a.navigateSettings(settingsTarget{}, -1, "")
	s.scroll = s.rootScroll
	s.selected = settingsTarget{category: s.lastCategory}.key()
	if s.rootReturn != "" {
		s.selected = s.rootReturn
		s.pendingFocus = s.control(s.rootReturn)
		s.focusSearch = false
	}
}

func (a *lab) closeSettingsPage() {
	s := a.settingsPage
	if s.category == "speakers" {
		a.finishSpeakerSettingsInput()
		s.speakers.fieldPreedit, s.speakers.queryPreedit = "", ""
		s.speakers.portraitOpen, s.speakers.dialog.open = false, false
	}
	a.menu.open = false
	s.languages.dialog.open = false
	if s.category == "tags" && s.child != 0 {
		a.finishTagInput()
	}
	if s.category == "assets" {
		a.leaveAssetPage()
	}
	s.open, s.focusSearch, s.focusFirst = false, false, false
	s.history.dialog.open = false
	s.queryPreedit, s.shortcutPreedit = "", ""
	s.menuFocus = nil
	s.recording = shortcutRecording{}
	s.cancelPendingFocus()
	if s.returnFocus != nil {
		a.overlayFocus = s.returnFocus
		s.returnFocus.Focus()
	}
	a.ui.Invalidate()
}

func (s *settingsPage) cancelPendingFocus() {
	if s.pendingFocus != nil {
		s.pendingFocus.CancelFocus()
		s.pendingFocus = nil
	}
	s.queryInput.CancelFocus()
	s.shortcutInput.CancelFocus()
	s.speakers.queryInput.CancelFocus()
	s.recordInput.CancelFocus()
}

func (a *lab) settingsPageKey(ev ui.InputEvent) bool {
	s := a.settingsPage
	if !s.open || a.files.confirm != nil || ev.Kind != ui.InputKeyDown || a.settingsPageComposing() {
		return false
	}
	if ev.Mods == 0 && ev.Key == ui.KeyEscape {
		switch {
		case a.menu.open && a.menu.settings:
			a.menu.open = false
		case s.history.dialog.open:
			s.history.dialog.open = false
		case s.speakers.portraitOpen:
			s.speakers.portraitOpen = false
			s.control("script-speaker-portrait-picker").Focus()
		case s.recording.id != "":
			a.endSettingsRecording()
		case s.category == "" && s.query != "":
			s.query = ""
			a.resetSettingsResults()
		case s.category == "shortcuts" && s.shortcutQuery != "":
			s.shortcutQuery = ""
			s.scroll.reset()
		case s.category == "assets" && s.assetQuery != "":
			s.assetQuery = ""
			s.scroll.reset()
		case s.category == "tags" && s.child == 0 && s.tags.query != "":
			s.tags.query = ""
			s.scroll.reset()
		case s.category == "speakers" && s.child == 0 && s.speakers.query != "":
			s.speakers.query = ""
			s.scroll.reset()
		default:
			a.closeSettingsPage()
		}
	} else if s.recording.id != "" {
		return a.recordSettingsShortcut(ev)
	} else {
		switch {
		case a.matchesShortcut(ev, "edit.find"):
			a.navigateSettings(settingsTarget{}, -1, "")
			s.focusSearch = true
		case ev.Mods == ui.Alt && ev.Key == ui.KeyLeft, ev.Mods == 0 && ev.Key == ui.KeyBack:
			a.backSettingsPage()
		case s.category == "speakers" && s.child != 0 && ev.Mods == ui.Alt && (ev.Key == ui.KeyUp || ev.Key == ui.KeyDown):
			delta := 1
			if ev.Key == ui.KeyUp {
				delta = -1
			}
			a.moveSettingsSpeaker(delta)
		case s.category == "problems" && ev.Mods == 0 && a.problemPageKey(ev):
		case ev.Key == ui.KeyTab && (ev.Mods == 0 || ev.Mods == ui.Shift):
			s.tab(ev.Mods == ui.Shift)
		case s.category == "" && ev.Mods == 0 && (ev.Key == ui.KeyUp || ev.Key == ui.KeyDown):
			a.moveSettingsSelection(ev.Key == ui.KeyUp)
		case s.category == "" && ev.Mods == 0 && (ev.Key == ui.KeyEnter ||
			ev.Key == ui.KeyRight && searchQuery(s.query, s.queryPreedit) == "") && s.pendingActivateSearch():
			a.activateSettingsSelection()
		default:
			return false
		}
	}
	a.ui.Invalidate()
	return true
}

func (s *settingsPage) pendingActivateSearch() bool {
	return s.focusIndex < 0 || s.focusIndex < len(s.focusOrder) && s.focusOrder[s.focusIndex].ref == &s.queryInput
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

func (s *settingsPage) focusControl(key string, disabled ...bool) *ui.Handle {
	if s.paintingOutgoing {
		return nil
	}
	ref := s.control(key)
	if len(disabled) == 0 || !disabled[0] {
		s.registerFocus(ref)
	}
	return ref
}

func (s *settingsPage) registerFocus(ref *ui.Handle) *ui.Handle {
	if s.paintingOutgoing {
		return nil
	}
	if s.collectFocus {
		row := s.focusRow
		row.ref = ref
		s.focusOrder = append(s.focusOrder, row)
	}
	return ref
}

func (s *settingsPage) focusedControl(c *ui.Context) *ui.Handle {
	for _, f := range s.focusOrder {
		if f.ref.Focused(c) {
			return f.ref
		}
	}
	return &s.queryInput
}

func (s *settingsPage) tab(backward bool) {
	count := len(s.focusOrder)
	if count == 0 {
		return
	}
	index := s.focusIndex + 1
	if backward {
		index = count - 1
		if s.focusIndex >= 0 {
			index = s.focusIndex - 1
		}
	}
	s.focusIndex = (index + count) % count
	focus := s.focusOrder[s.focusIndex]
	s.pendingFocus = focus.ref
	s.scroll.revealRow(focus.top, focus.height)
}

func (s *panelScroll) revealRow(top, height float32) {
	if height == 0 {
		return
	}
	start := float64(top)
	end := start + float64(min(height, s.height)-s.height)
	s.wheel.Reset()
	s.edge.Snap(0)
	s.viewport.Snap(min(s.limit, max(0, min(start, max(end, s.viewport.Value)))))
}

func (s *settingsPage) applyFocus(c *ui.Context, firstControl int, recoverFocus bool) {
	s.focusIndex = -1
	for i, f := range s.focusOrder {
		if element := c.Resolve(*f.ref); element.Valid() && element.Focused() {
			s.focusIndex = i
			break
		}
	}
	if s.pendingFocus == nil && (s.focusFirst || recoverFocus && s.focusIndex < 0) && len(s.focusOrder) != 0 {
		s.pendingFocus = s.focusOrder[min(firstControl, len(s.focusOrder)-1)].ref
	}
	s.focusFirst = false
	if s.pendingFocus != nil {
		for _, f := range s.focusOrder {
			if f.ref == s.pendingFocus {
				previous := s.scroll.viewport.Value
				if s.highlighted == "" {
					s.scroll.revealRow(f.top, f.height)
				}
				if previous != s.scroll.viewport.Value {
					c.AnimationFrame()
				}
				if element := c.Resolve(*s.pendingFocus); element.Valid() {
					element.Focus()
					s.focusIndex = slices.Index(s.focusOrder, f)
				}
				break
			}
		}
		s.pendingFocus = nil
	}
}

func advanceSettingsSpring(s *motion.Spring, target float64, dt, period time.Duration, opacity, reduced bool) bool {
	if s.Target != target {
		// Keep the displayed value when the direction changes. Momentum
		// pointing away from the new target would briefly undo the motion.
		if s.Velocity*(target-s.Value) < 0 {
			s.Velocity = 0
		}
		dt = 0
	}
	return step(s, target, dt, period, opacity, reduced)
}

func (s *settingsPage) advanceTransition(dt time.Duration, reduced bool) bool {
	alpha, offset, period := 0., 4., motion.Control
	if s.open {
		alpha, offset, period = 1, 0, motion.Layout
		if s.transition.Target == 0 && s.transition.Value == 0 {
			s.offset.Snap(8)
		}
	}
	fading := advanceSettingsSpring(&s.transition, alpha, dt, period, true, reduced)
	moving := advanceSettingsSpring(&s.offset, offset, dt, period, false, reduced)
	return fading || moving
}

func (a *lab) renderSettingsPage(c *ui.Context, width, height float32, pal palette) {
	s := a.settingsPage
	if s.open {
		a.syncSettingsHistory(c)
	}
	dt, reduced := a.frameDelta(), a.reduceMotion(c)
	if s.advanceTransition(dt, reduced) {
		c.AnimationFrame()
	}
	if !s.open && s.transition.Value == 0 {
		return
	}
	a.chrome.windowHeight = height
	box := settingsCardBounds(a.chromeButtonRect(chromeSettings), width, height)
	limit := max(300, width-76)
	category := s.category
	if category == "tags" && s.child != 0 {
		category = "tag-detail"
	}
	if category == "history" && s.child != 0 {
		category = "history-detail"
		limit = max(1, width-76)
	}
	target := float64(min(settingsPageWidth(category), limit))
	if s.width.Value == 0 || !s.rendered && s.open && s.transition.Value == 0 {
		s.width.Snap(target)
	}
	if s.width.Value > float64(limit) {
		s.width.Snap(float64(limit))
	}
	if s.width.Target != target {
		s.width.Velocity = 0
	}
	if advanceSettingsSpring(&s.width, target, dt, motion.Layout, false, reduced) {
		c.AnimationFrame()
	}
	box.W = float32(s.width.Value)
	if s.open {
		a.settingsBackdrop(c, width, height)
	}
	if s.menuFocus != nil && !a.menu.open && !a.commandPalette.open {
		if a.files.confirm == nil && !s.languages.dialog.open && !s.speakers.dialog.open && !s.history.dialog.open {
			s.pendingFocus = s.menuFocus
		}
		s.menuFocus = nil
	}
	shadow := float32(.14)
	if pal.dark {
		shadow = .30
	}
	card := ui.Box(c).Key("settings-card").Absolute().Left(box.X).Top(box.Y).Size(box.W, box.H).
		Translate(0, float32(s.offset.Value)).Opacity(float32(s.transition.Value)).
		Background(popupFill(pal)).Radius(settingsCardRadius).Border(1, pal.text.Alpha(.10)).
		Shadow(0, 2, 24, 0, ui.Hex("#000000").Alpha(shadow)).Clip().
		Focusable().TabStop(false).FocusRing(false).IgnoreInput(!s.open).AccessHidden(!s.open).HandleInput(func(ev ui.InputEvent) bool {
		return ev.Kind == ui.InputScroll || a.handleApplicationOverlayKey(ev)
	})
	catalog := a.settingsCatalog()
	assetPage := s.open && s.category == "assets"
	if assetPage {
		b := &a.assetBrowser
		b.hoverAnchor = ui.Rect{}
		b.cache.recovery = a.recovery
		b.cache.onReady = c.Services().Invalidate
		b.cache.frameStart = b.cache.tick + 1
		defer b.cache.cancelInvisible()
	}
	card.Children(func() {
		if len(s.outgoing) != 0 && !advanceSettingsSpring(&s.change, 1, dt, motion.Layout, true, reduced) {
			s.outgoing = nil
		}
		progress := s.pageProgress()
		drawCurrent := func() {
			x, alpha := s.pagePosition(progress)
			a.renderSettingsView(c, pal, box.W, box.H, catalog, x, alpha)
		}
		for i, layer := range s.outgoing {
			if i == s.pageLayer {
				drawCurrent()
			}
			a.settingsPage = layer.state
			a.renderSettingsView(c, pal, box.W, box.H, catalog, layer.position(progress), layer.fromAlpha*(1-progress))
			a.settingsPage = s
		}
		if len(s.outgoing) == 0 || s.pageLayer == len(s.outgoing) {
			drawCurrent()
		}
		if len(s.outgoing) != 0 {
			c.AnimationFrame()
		}
	})
	if assetPage {
		a.renderAssetHover(c, pal, width, height)
	}
	s.rendered = s.open
}

func (a *lab) settingsBackdrop(c *ui.Context, width, height float32) {
	bar := c.TitleBar()
	ui.Box(c).Key("settings-outside").Absolute().Left(0).Top(0).Size(width, height).
		KeepFocus().ScrollThrough().Role(ui.RoleNone).HitTest(func(x, y float32, _ ui.Rect) bool {
		return !(y < bar.Bottom && x < bar.Left || y < bar.Height && x >= width-bar.Right)
	}).HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind == ui.InputPointerDown && !ev.Canceled {
			a.closeSettingsPage()
			return true
		}
		return false
	})
}

func (a *lab) renderSettingsView(c *ui.Context, pal palette, width, height float32, catalog []settingsCategory, offset, opacity float32) {
	s := a.settingsPage
	key := fmt.Sprintf("settings-view-%s-%d", s.category, s.child)
	view := ui.Box(c).Key(key).Absolute().Left(0).Top(0).Size(width, height).Translate(offset, 0).Opacity(opacity).
		IgnoreInput(s.paintingOutgoing).AccessHidden(s.paintingOutgoing)
	view.Children(func() {
		s.collectFocus = s.open && !s.paintingOutgoing
		s.focusOrder = s.focusOrder[:0]
		s.focusRow = settingsFocus{}
		title := messages().SettingsTitle()
		var category settingsCategory
		for _, entry := range catalog {
			if entry.id == s.category {
				category = entry
				title = tr(entry.label)
				break
			}
		}
		title = a.settingsChildTitle(title)
		a.settingsHeader(c, pal, width, title)
		firstControl := len(s.focusOrder)
		var content settingsContent
		left, top := float32(settingsContentInset), float32(settingsHeaderHeight+12)
		contentWidth := width - 2*left
		switch s.category {
		case "":
			ui.Box(c).Absolute().Left(left).Top(top).Width(contentWidth).Children(func() {
				pageSearch(c, "settings-search", contentWidth, pal, &s.query, messages().SettingsSearch(), s.registerFocus(&s.queryInput),
					&s.queryPreedit, &s.focusSearch, a.resetSettingsResults, a.handleApplicationOverlayKey)
			})
			top += 32
			left, contentWidth = 8, width-16
			a.settingsRoot(c, pal, contentWidth, &content, catalog)
		case "speakers":
			a.speakerSettings(c, pal, contentWidth, &content)
		case "languages":
			a.scriptLanguageSettings(c, pal, contentWidth, &content)
		case "assets":
			a.assetSettings(c, pal, contentWidth, &content)
		case "statistics":
			a.statisticsSettings(c, pal, contentWidth, &content)
		case "tags":
			a.tagSettings(c, pal, contentWidth, &content)
		case "history":
			top += a.historySettings(c, pal, left, top, contentWidth, height, &content)
		case "problems":
			top += a.problemFilters(c, pal, left, top, contentWidth)
			a.problemSettings(c, pal, contentWidth, &content)
		case "shortcuts":
			ui.Box(c).Absolute().Left(left).Top(top).Width(contentWidth).Children(func() {
				pageSearch(c, "settings-shortcut-search", contentWidth, pal, &s.shortcutQuery, messages().SettingsSearchShortcuts(),
					s.registerFocus(&s.shortcutInput), &s.shortcutPreedit, new(bool), s.scroll.reset, a.handleApplicationOverlayKey)
			})
			top += 44
			a.shortcutSettings(c, pal, contentWidth, &content)
		case "about":
			a.aboutSettings(c, pal, contentWidth, &content, category.sections)
		default:
			a.settingSections(c, pal, contentWidth, &content, category.sections)
			content.space(24)
			content.add("restore-category", 24, func() {
				a.settingTextButton(c, pal, "restore-category", messages().SettingsRestoreCategory(), func() {
					a.resetSettingsCategory(category.id)
				})
			})
		}
		viewportHeight := max(0, height-top)
		a.settingsViewport(c, pal, left, top, contentWidth, viewportHeight, content)
		if s.collectFocus {
			recoverFocus := !a.menu.open && !a.commandPalette.open && a.files.confirm == nil &&
				!s.speakers.dialog.open && !s.speakers.portraitOpen && !s.languages.dialog.open && !s.history.dialog.open
			s.applyFocus(c, firstControl, recoverFocus)
		}
		s.collectFocus = false
	})
}

func (a *lab) settingsChildTitle(title string) string {
	s := a.settingsPage
	if s.child == 0 {
		return title
	}
	switch s.category {
	case "history":
		return historySnapshotName(s.history.detail.snapshot)
	case "tags":
		return s.tags.name
	case "speakers":
		entries, _ := a.speakerSettingsState().model()
		original, _ := a.scriptSettingsLanguages()
		for _, entry := range entries {
			if entry.Key == s.child {
				if name := speakerDisplayName(entry, original); name != "" {
					return name
				}
			}
		}
	case "languages":
		if section := a.settingsLanguageSection(s.child); section != nil {
			return section.name
		}
	}
	return title
}

func (a *lab) settingsHeader(c *ui.Context, pal palette, width float32, title string) {
	s := a.settingsPage
	left := float32(12)
	if s.category == "" {
		left += 4
	}
	ui.Row(c).Absolute().Left(0).Top(0).Size(width, settingsHeaderHeight).PaddingLeft(left).PaddingRight(12).Gap(4).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(pal.text.Alpha(.08)).Children(func() {
		if s.category != "" {
			a.settingsArrow(c, pal, "settings-back", tr("settingsBack"), ui.KeyLeft, false, a.backSettingsPage)
		}
		titleText := func() ui.Element {
			return ui.Text(c, title).FontSize(15).FontWeight(600).TextColor(pal.text).Role(ui.RoleHeading).Level(2).
				MinWidth(0).SingleLine()
		}
		if s.category == "history" && s.child != 0 {
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				titleText()
				ui.Text(c, historyFullTime(s.history.detail.snapshot.At)).FontSize(11).TextColor(pal.speaker)
			})
			a.historyRestoreButton(c, pal)
		} else {
			titleText().Grow(1)
		}
		if s.category == "speakers" && s.child != 0 {
			entries, _ := a.speakerSettingsState().model()
			index := slices.IndexFunc(entries, func(entry ktory.ScriptSpeaker) bool { return entry.Key == s.child })
			a.settingsArrow(c, pal, "settings-previous-speaker", tr("settingsPreviousSpeaker"), ui.KeyUp, index <= 0, func() { a.moveSettingsSpeaker(-1) })
			a.settingsArrow(c, pal, "settings-next-speaker", tr("settingsNextSpeaker"), ui.KeyDown, index < 0 || index+1 == len(entries), func() { a.moveSettingsSpeaker(1) })
		}
	})
}

func (a *lab) settingsArrow(c *ui.Context, pal palette, key, label string, direction ui.Key, disabled bool, run func()) ui.Element {
	b := ui.ButtonBase(c).Key(key).Label(label).Tooltip(label).Size(28, 28).Shrink(0).Radius(6).
		Disabled(disabled).Bind(a.settingsPage.focusControl(key, disabled)).OnClick(run)
	if disabled {
		b.Opacity(.40)
	} else if b.Hovered() {
		b.Background(pal.text.Alpha(.08))
	}
	return b.Draw(func(p *ui.Painter, box ui.Rect) {
		drawSettingsChevron(p, box.X+box.W/2, box.Y+box.H/2, direction, pal.speaker)
	})
}

func drawSettingsChevron(p *ui.Painter, x, y float32, direction ui.Key, ink ui.Color) {
	const span, depth, stroke = 4.25, 2.5, 1.5
	points := [][2]float32{{x - span, y - depth}, {x, y + depth}, {x + span, y - depth}}
	switch direction {
	case ui.KeyUp:
		points = [][2]float32{{x - span, y + depth}, {x, y - depth}, {x + span, y + depth}}
	case ui.KeyLeft:
		points = [][2]float32{{x + depth, y - span}, {x - depth, y}, {x + depth, y + span}}
	case ui.KeyRight:
		points = [][2]float32{{x - depth, y - span}, {x + depth, y}, {x - depth, y + span}}
	}
	p.StrokePolyline(points, stroke, ink)
}

func (a *lab) settingsViewport(c *ui.Context, pal palette, left, top, width, height float32, content settingsContent) {
	s := a.settingsPage
	s.scroll.height = height
	s.scroll.limit = float64(max(0, content.height+12-height))
	if s.reveal != "" {
		index := slices.IndexFunc(content.items, func(item settingsContentItem) bool { return item.id == s.reveal })
		var item settingsContentItem
		found := index >= 0
		if found {
			item = content.items[index]
		} else if content.revealRow != nil {
			item, found = content.revealRow(s.reveal)
		}
		if found {
			s.scroll.wheel.Reset()
			s.scroll.edge.Snap(0)
			target := min(s.scroll.limit, max(0, float64(item.y-(height-item.height)/2)))
			if a.reduceMotion(c) {
				s.scroll.viewport.Snap(target)
			} else {
				s.scroll.viewport.Retarget(target)
			}
			s.highlighted, s.highlightUntil = item.id, a.now.Add(settingsRevealDuration)
		}
		s.reveal = ""
	}
	highlight := float32(max(0, s.highlightUntil.Sub(a.now).Seconds()/settingsRevealDuration.Seconds()))
	if s.highlighted != "" {
		if highlight > 0 {
			c.AnimationFrame()
		} else {
			s.highlighted = ""
		}
	}
	if s.revealSelection {
		for _, item := range content.items {
			if item.id == s.selected {
				s.scroll.revealRow(item.y, item.height)
				break
			}
		}
		s.revealSelection = false
	}
	s.scroll.update(c, a.now, a.frameDelta(), a.reduceMotion(c))
	viewport := ui.Box(c).Key("settings-viewport").Absolute().Left(left).Top(top).Size(width, height).Clip().
		HandleInput(s.scroll.input)
	viewport.Children(func() {
		offset := float32(s.scroll.viewport.Value + s.scroll.edge.Value)
		if content.visibleRows != nil {
			_, pointerY, over := viewport.PointerPosition()
			if !over {
				pointerY = -1
			} else {
				pointerY += offset
			}
			content.items = content.visibleRows(offset, height, pointerY)
		}

		a.settingsSelection(c, pal, width, offset, content)
		if s.category == "" && len(s.targets) == 0 {
			ui.Box(c).Size(width, height).Center().Children(func() {
				ui.Text(c, messages().SettingsNoResults()).FontSize(13).TextColor(pal.speaker)
			})
		}
		for index, item := range content.items {
			if item.virtual && (item.y+item.height <= offset || item.y >= offset+height) {
				continue
			}
			key := item.id
			if key == "" {
				key = fmt.Sprintf("settings-row-%d", index)
			}
			s.focusRow = settingsFocus{top: item.y, height: item.height}
			node := ui.Column(c).Key(key).Absolute().Left(0).Top(item.y-offset).Size(width, item.height)
			if key == s.highlighted {
				node.Radius(6).Background(pal.text.Alpha(.08 * highlight))
			}
			node.Children(item.draw)
		}
	})
}
