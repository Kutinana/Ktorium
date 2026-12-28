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
	settingsListInset      = 8
	settingsRootWidth      = 300
	settingsPaneGap        = 8
	settingsHoverCatDelay  = 220 * time.Millisecond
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

type settingsClosingPane struct {
	page     *settingsPage
	box      ui.Rect
	progress motion.Spring
}

func (pane *settingsClosingPane) reopen(category string, child int) motion.Spring {
	if pane.page != nil && pane.page.category == category && pane.page.child == child {
		progress := pane.progress
		*pane = settingsClosingPane{}
		return progress
	}
	return motion.Spring{}
}

type settingsPage struct {
	open, pinned, focusSearch              bool
	inspector                              bool
	categoryPreview                        bool
	category, query, shortcutQuery         string
	queryPreedit, shortcutPreedit          string
	queryInput, shortcutInput, recordInput ui.Handle
	controls                               map[string]*ui.Handle
	controlPositions                       map[string]*motion.Spring
	returnFocus, menuFocus, pendingFocus   *ui.Handle
	tabFocus                               *ui.Handle
	focusOrder                             []settingsFocus
	focusRow                               settingsFocus
	focusIndex                             int
	collectFocus, focusFirst               bool

	selected                               string
	targets                                []settingsTarget
	selection                              motion.Spring
	selectedHeight                         float32
	revealSelection                        bool
	rootScroll, childScroll, problemScroll panelScroll
	problemReturn                          bool
	rootReturn, childReturn                string
	child                                  int

	transition, offset, change, width   motion.Spring
	paneLeft                            float32
	catPane, childPane                  motion.Spring
	catPaneBox, childPaneBox            ui.Rect
	closingCatPane, closingChildPane    settingsClosingPane
	outgoing                            []settingsPageLayer
	pageFromX, pageFromAlpha            float32
	pageLayer                           int
	rendered, paintingOutgoing          bool
	paintingParent                      bool
	navigation                          uint64
	leaveSince                          time.Time
	leaveCategorySince                  time.Time
	categoryUnderPointer, hoverCategory string
	hoverCategorySince                  time.Time
	hoverPointer                        ui.Point
	waitForHoverMove                    bool
	scroll                              panelScroll
	reveal, highlighted                 string
	highlightUntil                      time.Time
	recording                           shortcutRecording
	speakers                            speakerSettingsState
	languages                           scriptLanguagePage
	tags                                tagSettingsPage
	history                             historySettingsPage
	assetQuery, assetPreedit            string
	assetManaging, assetFoldersOpen     bool
	assetSelection                      map[string]stageFile
	assetFilter                         int
	assetsMissing                       bool
	assetRows                           []assetFocusRow
	shortcutTier                        int
	shortcutExpand                      motion.Spring
	shortcutExpandInit                  bool
}

func settingsPageWidth(category string) float32 {
	switch category {
	case "":
		return settingsRootWidth
	case "shortcuts", "problems", "assets", "tag-detail", "history":
		return 520
	case "history-detail":
		return 880
	default:
		return 380
	}
}

func settingsCardBounds(anchor ui.Rect, width, height float32, inspector bool) ui.Rect {
	const inset = 12
	h := max(0, min(560, height-2*inset))
	y := max(inset, anchor.Y+anchor.H-h)
	if inspector {
		y = max(inset, anchor.Y)
		h = max(0, min(h, height-y-inset))
	}
	return ui.Rect{X: anchor.X + anchor.W + 8, Y: y,
		W: max(260, min(settingsRootWidth, width-76)), H: h}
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

func (s *settingsPage) chromeButton() int {
	if s.inspector {
		return chromeScript
	}
	return chromeSettings
}

func (a *lab) toggleSettingsPanel(inspector bool) {
	if a.settingsPage.open && a.settingsPage.inspector == inspector {
		a.closeSettingsPage()
		return
	}
	a.openSettingsRoot(inspector, true)
	a.rememberPaletteCommand(chromeCommandIDs[a.settingsPage.chromeButton()])
}

func (a *lab) clickSettingsButton(inspector bool) {
	s := a.settingsPage
	if s.open && s.inspector == inspector {
		if !s.pinned {
			s.pinned = true
			s.leaveSince = time.Time{}
			if s.category == "" {
				s.focusSearch = true
			}
			a.ui.Invalidate()
			return
		}
		a.closeSettingsPage()
		return
	}
	a.openSettingsRoot(inspector, true)
	a.rememberPaletteCommand(chromeCommandIDs[s.chromeButton()])
}

func (a *lab) initSettingsPageOpen(inspector, pinned bool) {
	s := a.settingsPage
	s.navigation++
	if inspector {
		s.history.refreshList()
	}
	s.returnFocus = a.overlayFocus
	if s.returnFocus == nil {
		s.returnFocus = &a.paperRef
	}
	if pinned {
		s.returnFocus.CancelFocus()
	}
	s.open, s.pinned, s.rendered = true, pinned, false
	s.inspector = inspector
	s.categoryPreview = false
	s.leaveSince, s.leaveCategorySince, s.hoverCategorySince = time.Time{}, time.Time{}, time.Time{}
	s.hoverCategory = ""
	s.waitForHoverMove = false
	a.assetBrowser.poll, a.tagPoll = time.Time{}, time.Time{}
	s.category, s.child = "", 0
	s.query, s.shortcutQuery = "", ""
	s.queryPreedit, s.shortcutPreedit = "", ""
	s.selected = ""
	s.selection = motion.Spring{}
	s.selectedHeight, s.revealSelection = 0, true
	s.scroll.reset()
	s.rootScroll.reset()
	s.childScroll.reset()
	s.catPane.Snap(0)
	s.childPane.Snap(0)
	s.catPaneBox, s.childPaneBox = ui.Rect{}, ui.Rect{}
	s.closingCatPane, s.closingChildPane = settingsClosingPane{}, settingsClosingPane{}
	s.outgoing = nil
	s.problemReturn = false
	s.shortcutExpandInit = false
	s.focusSearch = pinned
}

func (a *lab) openSettingsRoot(inspector, pinned bool) {
	s := a.settingsPage
	if s.open {
		returnFocus := s.returnFocus
		a.closeSettingsPage()
		a.overlayFocus = returnFocus
	}
	if s.inspector != inspector {
		previous := a.closingSettingsPage
		a.closingSettingsPage = nil
		if s.transition.Value > 0 {
			closing := *s
			closing.paintingOutgoing = true
			closing.controls, closing.focusOrder, closing.targets = nil, nil, nil
			a.closingSettingsPage = &closing
		}
		s.transition, s.offset = motion.Spring{}, motion.Spring{}
		if previous != nil {
			s.transition, s.offset = previous.transition, previous.offset
		}
	}
	a.initSettingsPageOpen(inspector, pinned)
	a.menu.open = false
	a.ui.Invalidate()
}

func (a *lab) openSettingsPage(category, item string) {
	s := a.settingsPage
	inspector := isScriptSettingsCategory(category)
	wasOpen := s.open && s.inspector == inspector
	if !wasOpen {
		a.openSettingsRoot(inspector, true)
	} else {
		s.pinned = true
		s.leaveSince = time.Time{}
	}
	if category != "" || s.category != "" {
		a.navigateSettings(settingsTarget{category: category, item: item}, 1, "")
		if !wasOpen && s.category != "" {
			s.catPane.Snap(1)
			if s.child != 0 {
				s.childPane.Snap(1)
			}
		}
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

func (s *settingsPage) outgoingPage() *settingsPage {
	old := *s
	old.outgoing, old.controls, old.focusOrder, old.targets = nil, nil, nil, nil
	old.closingCatPane, old.closingChildPane = settingsClosingPane{}, settingsClosingPane{}
	old.paintingOutgoing = true
	return &old
}

func (s *settingsPage) startPageChange(target settingsTarget, direction float32) {
	progress := s.pageProgress()
	x, alpha := s.pagePosition(progress)
	old := s.outgoingPage()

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
			add(settingsPageLayer{old, x, -24 * direction, alpha})
		}
		add(settingsPageLayer{layer.state, layer.position(progress), -24 * direction, layer.fromAlpha * (1 - progress)})
	}
	if len(s.outgoing) == 0 || s.pageLayer == len(s.outgoing) {
		add(settingsPageLayer{old, x, -24 * direction, alpha})
	}
	if pageLayer < 0 {
		pageLayer = len(layers)
	}
	s.outgoing, s.pageLayer = layers, pageLayer
	s.change.Snap(0)
}

func (a *lab) navigateSettings(target settingsTarget, direction float32, returnKey string) {
	s := a.settingsPage
	s.navigation++
	s.categoryPreview = false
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
			s.assetManaging, s.assetFoldersOpen = false, false
			s.assetSelection = nil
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
	sameLevel := (s.category != "" && target.category != "" && s.child == 0 && target.child == 0) ||
		(s.child != 0 && target.child != 0)
	if viewChanged && s.rendered {
		if sameLevel {
			s.startPageChange(target, direction)
		} else {
			if s.child != 0 && target.child == 0 && s.childPaneBox.W > 0 && s.childPane.Value > 0 {
				s.closingChildPane = settingsClosingPane{s.outgoingPage(), s.childPaneBox, s.childPane}
			}
			if s.category != "" && target.category == "" && s.catPaneBox.W > 0 && s.catPane.Value > 0 {
				page := s.outgoingPage()
				if page.child != 0 {
					page.child, page.scroll = 0, s.childScroll
					page.reveal, page.highlighted = "", ""
				}
				s.closingCatPane = settingsClosingPane{page, s.catPaneBox, s.catPane}
			}
			s.outgoing = nil
			if s.category == "" && target.category != "" {
				s.catPane = s.closingCatPane.reopen(target.category, 0)
			}
			if s.child == 0 && target.child != 0 {
				s.childPane = s.closingChildPane.reopen(target.category, target.child)
			}
		}
	}
	if direction > 0 && s.category == "" {
		s.rootScroll, s.rootReturn = s.scroll, returnKey
	} else if direction > 0 && s.child == 0 && target.child != 0 {
		s.childScroll, s.childReturn = s.scroll, returnKey
	}
	if target.category != "" && target.category != s.category {
		s.shortcutQuery, s.speakers.query = "", ""
		s.shortcutExpandInit = false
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
	a.returnToSettingsRoot(true)
}

func (a *lab) returnToSettingsRoot(restoreRowFocus bool) {
	s := a.settingsPage
	a.navigateSettings(settingsTarget{}, -1, "")
	s.scroll, s.selected = s.rootScroll, ""
	s.waitForHoverMove = true
	if restoreRowFocus && s.rootReturn != "" {
		s.pendingFocus = s.control(s.rootReturn)
		s.focusSearch = false
	}
}

func (a *lab) closeSettingsPage() {
	s := a.settingsPage
	s.navigation++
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
	wasPinned := s.pinned
	s.open, s.pinned, s.focusSearch, s.focusFirst = false, false, false, false
	s.leaveSince, s.leaveCategorySince, s.hoverCategorySince = time.Time{}, time.Time{}, time.Time{}
	s.hoverCategory = ""
	s.history.dialog.open = false
	s.queryPreedit, s.shortcutPreedit = "", ""
	s.menuFocus = nil
	s.recording = shortcutRecording{}
	s.cancelPendingFocus()
	if wasPinned && s.returnFocus != nil {
		a.overlayFocus = s.returnFocus
		s.returnFocus.Focus()
	}
	a.ui.Invalidate()
}

func (s *settingsPage) cancelPendingFocus() {
	s.tabFocus = nil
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
		case s.category == "assets" && !s.assetFoldersOpen && s.assetQuery != "":
			s.assetQuery = ""
			s.resetAssetResults()
		case s.category == "assets" && s.assetManaging:
			s.assetSelection = nil
			if s.assetFoldersOpen {
				s.assetFoldersOpen = false
			} else {
				s.assetManaging = false
			}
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
	if s.open {
		s.pinned = true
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
	if s.paintingParent {
		return s.control("parent." + s.category + "." + key)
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
	s.pendingFocus, s.tabFocus = focus.ref, focus.ref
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
	closedOffset, startOffset := 4., 8.
	if s.inspector {
		closedOffset, startOffset = -chromePopupSlide, -chromePopupSlide
	}
	alpha, offset, period := 0., closedOffset, motion.Control
	if s.open {
		alpha, offset, period = 1, 0, motion.Layout
		if s.transition.Target == 0 && s.transition.Value == 0 {
			s.offset.Snap(startOffset)
		}
	}
	fading := advanceSettingsSpring(&s.transition, alpha, dt, period, true, reduced)
	moving := advanceSettingsSpring(&s.offset, offset, dt, period, false, reduced)
	return fading || moving
}

func (a *lab) renderSettingsPage(c *ui.Context, width, height float32, pal palette, pointer ui.Point, pointerIn bool) {
	s := a.settingsPage
	if closing := a.closingSettingsPage; closing != nil {
		ui.Box(c).Key("closing-settings").Absolute().Left(0).Top(0).Size(width, height).
			IgnoreInput(true).AccessHidden(true).Children(func() {
			a.settingsPage = closing
			a.renderSettingsCard(c, width, height, pal, ui.Point{}, false)
			a.settingsPage = s
		})
		if closing.transition.Value == 0 {
			a.closingSettingsPage = nil
		}
	}
	a.renderSettingsCard(c, width, height, pal, pointer, pointerIn)
}

func (s *settingsPage) cardOffset() (x, y float32) {
	if s.inspector {
		return float32(s.offset.Value), 0
	}
	return 0, float32(s.offset.Value)
}

func (a *lab) renderSettingsCard(c *ui.Context, width, height float32, pal palette, pointer ui.Point, pointerIn bool) {
	s := a.settingsPage
	if s.open && s.inspector {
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
	anchor := a.chromeButtonRect(s.chromeButton())
	box := settingsCardBounds(anchor, width, height, s.inspector)
	available := max(260, width-box.X-12)
	activeCat := s.category
	if activeCat == "tags" && s.child != 0 {
		activeCat = "tag-detail"
	}
	if activeCat == "history" && s.child != 0 {
		activeCat = "history-detail"
		available = max(1, width-box.X-12)
	}
	rootW := min(float32(settingsRootWidth), available)
	catW := float32(0)
	if s.category != "" {
		catW = min(settingsPageWidth(s.category), available)
	}
	childW := float32(0)
	if s.child != 0 {
		childW = min(settingsPageWidth(activeCat), available)
	}

	var showRoot, showCat, showChild bool
	switch {
	case s.category == "":
		showRoot = true
	case s.child == 0:
		showCat = true
		showRoot = rootW+settingsPaneGap+catW <= available
	default:
		showChild = true
		showCat = catW+settingsPaneGap+childW <= available
		showRoot = showCat && rootW+settingsPaneGap+catW+settingsPaneGap+childW <= available
	}

	catTarget := 0.
	if showCat {
		catTarget = 1
	}
	if advanceSettingsSpring(&s.catPane, catTarget, dt, motion.Layout, true, reduced) {
		c.AnimationFrame()
	}
	childTarget := 0.
	if showChild {
		childTarget = 1
	}
	if advanceSettingsSpring(&s.childPane, childTarget, dt, motion.Layout, true, reduced) {
		c.AnimationFrame()
	}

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
	catalog := a.settingsCatalog()
	if s.inspector {
		catalog = catalog[:scriptSettingsCategoryCount]
	} else {
		catalog = catalog[scriptSettingsCategoryCount:]
	}
	assetPage := s.open && s.category == "assets"
	if assetPage {
		b := &a.assetBrowser
		b.hoverAnchor = ui.Rect{}
		b.cache.recovery = a.recovery
		b.cache.onReady = c.Services().Invalidate
		b.cache.frameStart = b.cache.tick + 1
		defer b.cache.cancelInvisible()
	}

	cardAlpha := float32(s.transition.Value)
	offsetX, offsetY := s.cardOffset()
	a.renderSettingsClosingPane(c, pal, &s.closingCatPane, "settings-closing-category", box, cardAlpha, offsetX, offsetY, shadow, catalog)
	a.renderSettingsClosingPane(c, pal, &s.closingChildPane, "settings-closing-child", box, cardAlpha, offsetX, offsetY, shadow, catalog)
	s.catPaneBox, s.childPaneBox = ui.Rect{}, ui.Rect{}
	parentHovered := false
	s.categoryUnderPointer = ""
	paneX := box.X
	navigation := s.navigation

	// Render cascading parent panes to the left of the active pane.
	if showRoot && (showCat || showChild) {
		rootRect := ui.Rect{X: paneX, Y: box.Y, W: rootW, H: box.H}
		parentHovered = a.renderSettingsParentPane(c, pal, rootRect, offsetX, offsetY, cardAlpha, shadow, "", &s.rootScroll, catalog, s.category)
		if s.navigation != navigation {
			return
		}
		paneX += rootW + settingsPaneGap
	}
	if showCat && showChild {
		catAlpha := float32(max(0, min(1, s.catPane.Value)))
		catRect := ui.Rect{X: paneX, Y: box.Y, W: catW, H: box.H}
		s.catPaneBox = catRect
		parentHovered = a.renderSettingsParentPane(c, pal, catRect, offsetX, offsetY, cardAlpha*catAlpha, shadow, s.category, &s.childScroll, catalog, "") || parentHovered
		if s.navigation != navigation {
			return
		}
		paneX += catW + settingsPaneGap
	}

	// Render the active (rightmost) pane.
	targetWidth := float64(min(settingsPageWidth(activeCat), available))
	if s.paneLeft != paneX || s.width.Value == 0 || !s.rendered && s.open && s.transition.Value == 0 {
		s.width.Snap(targetWidth)
	}
	s.paneLeft = paneX
	if s.width.Value > float64(available) {
		s.width.Snap(float64(available))
	}
	if s.width.Target != targetWidth {
		s.width.Velocity = 0
	}
	if advanceSettingsSpring(&s.width, targetWidth, dt, motion.Layout, false, reduced) {
		c.AnimationFrame()
	}
	activeW := float32(s.width.Value)
	activeBox := ui.Rect{X: paneX, Y: box.Y, W: activeW, H: box.H}
	slideX := float32(0)
	paneAlpha := cardAlpha
	if showChild {
		if showCat {
			s.childPaneBox = activeBox
		}
		slideX, paneAlpha = settingsPaneAppearance(s.childPane.Value, cardAlpha)
	} else if showCat && showRoot {
		s.catPaneBox = activeBox
		slideX, paneAlpha = settingsPaneAppearance(s.catPane.Value, cardAlpha)
	}
	card := ui.Box(c).Key("settings-card").Absolute().Left(paneX).Top(box.Y).Size(activeW, box.H).
		Translate(offsetX+slideX, offsetY).Opacity(paneAlpha).
		Background(popupFill(pal)).Radius(settingsCardRadius).Border(1, pal.text.Alpha(.10)).
		Shadow(0, 2, 24, 0, ui.Hex("#000000").Alpha(shadow)).Clip().
		Focusable().TabStop(false).FocusRing(false).IgnoreInput(!s.open).AccessHidden(!s.open).ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerDown && ev.Button == 0 && !ev.Canceled {
			s.pinned, s.categoryPreview = true, false
		}
	}).HandleInput(func(ev ui.InputEvent) bool {
		return a.handleSettingsPaneInput(&s.scroll, ev)
	})
	activeHovered := card.Hovered()
	card.Children(func() {
		if len(s.outgoing) != 0 && !advanceSettingsSpring(&s.change, 1, dt, motion.Layout, true, reduced) {
			s.outgoing = nil
		}
		progress := s.pageProgress()
		drawCurrent := func() {
			x, alpha := s.pagePosition(progress)
			a.renderSettingsView(c, pal, activeW, box.H, catalog, x, alpha)
		}
		for i, layer := range s.outgoing {
			if i == s.pageLayer {
				drawCurrent()
			}
			a.settingsPage = layer.state
			a.renderSettingsView(c, pal, activeW, box.H, catalog, layer.position(progress), layer.fromAlpha*(1-progress))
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
	if s.open {
		if pointer != s.hoverPointer || !pointerIn {
			s.waitForHoverMove = false
		}
		s.hoverPointer = pointer
		buttonHovered := pointerIn && anchor.Contains(pointer.X, pointer.Y)
		a.updateSettingsHover(c, parentHovered || activeHovered || buttonHovered, showRoot && !activeHovered)
	}
	s.rendered = s.open
}

func settingsPaneAppearance(progress float64, cardAlpha float32) (x, alpha float32) {
	p := float32(max(0, min(1, progress)))
	return -16 * (1 - p), cardAlpha * p
}

func (a *lab) renderSettingsClosingPane(c *ui.Context, pal palette, pane *settingsClosingPane, key string,
	box ui.Rect, cardAlpha, offsetX, offsetY, shadow float32, catalog []settingsCategory) {
	if pane.page == nil {
		return
	}
	if !advanceSettingsSpring(&pane.progress, 0, a.frameDelta(), motion.Layout, true, a.reduceMotion(c)) {
		*pane = settingsClosingPane{}
		return
	}
	x, alpha := settingsPaneAppearance(pane.progress.Value, cardAlpha)
	ui.Box(c).Key(key).Absolute().Left(pane.box.X).Top(box.Y).Size(pane.box.W, box.H).
		Translate(offsetX+x, offsetY).Opacity(alpha).IgnoreInput(true).AccessHidden(true).
		Background(popupFill(pal)).Radius(settingsCardRadius).Border(1, pal.text.Alpha(.10)).
		Shadow(0, 2, 24, 0, ui.Hex("#000000").Alpha(shadow)).Clip().Children(func() {
		active := a.settingsPage
		a.settingsPage = pane.page
		a.renderSettingsView(c, pal, pane.box.W, box.H, catalog, 0, 1)
		a.settingsPage = active
	})
	c.AnimationFrame()
}

func (a *lab) handleSettingsPaneInput(scroll *panelScroll, ev ui.InputEvent) bool {
	if ev.Kind == ui.InputScroll {
		scroll.input(ev)
		return true
	}
	return a.handleApplicationOverlayKey(ev)
}

func (a *lab) updateSettingsHover(c *ui.Context, inside, canCollapseCategory bool) {
	s := a.settingsPage
	blocked := a.menu.open || a.commandPalette.open || a.files.confirm != nil ||
		s.speakers.dialog.open || s.languages.dialog.open || s.history.dialog.open
	if s.pinned || inside || blocked {
		s.leaveSince = time.Time{}
	} else if a.settingsHoverElapsed(c, &s.leaveSince, hoverCloseDelay) {
		a.closeSettingsPage()
		return
	}

	category := s.categoryUnderPointer
	if category == "" || category == s.category || blocked || s.waitForHoverMove {
		s.hoverCategory, s.hoverCategorySince = "", time.Time{}
	} else {
		if s.hoverCategory != category {
			s.hoverCategory, s.hoverCategorySince = category, a.now
		}
		if a.settingsHoverElapsed(c, &s.hoverCategorySince, settingsHoverCatDelay) {
			target := settingsTarget{category: category}
			a.navigateSettings(target, 1, target.key())
			s.categoryPreview = true
			s.focusSearch, s.focusFirst, s.pendingFocus = false, false, nil
		}
	}

	if !s.categoryPreview || category != "" || !canCollapseCategory || blocked {
		s.leaveCategorySince = time.Time{}
	} else if a.settingsHoverElapsed(c, &s.leaveCategorySince, hoverCloseDelay) {
		a.returnToSettingsRoot(false)
		s.focusSearch = s.pinned
		s.leaveCategorySince = time.Time{}
	}
}

func (a *lab) settingsHoverElapsed(c *ui.Context, since *time.Time, delay time.Duration) bool {
	if since.IsZero() {
		*since = a.now
	}
	if remaining := delay - a.now.Sub(*since); remaining > 0 {
		c.After(remaining)
		return false
	}
	return true
}

func (a *lab) renderSettingsParentPane(c *ui.Context, pal palette, rect ui.Rect, offsetX, offsetY, opacity, shadow float32,
	category string, scrollPtr *panelScroll, catalog []settingsCategory, activeCategory string) bool {
	s := a.settingsPage
	key := "settings-parent-" + category
	pane := ui.Box(c).Key(key).Absolute().Left(rect.X).Top(rect.Y).Size(rect.W, rect.H).
		Translate(offsetX, offsetY).Opacity(opacity).
		Background(popupFill(pal)).Radius(settingsCardRadius).Border(1, pal.text.Alpha(.10)).
		Shadow(0, 2, 24, 0, ui.Hex("#000000").Alpha(shadow)).Clip().
		IgnoreInput(!s.open).AccessHidden(!s.open).HandleInput(func(ev ui.InputEvent) bool {
		return a.handleSettingsPaneInput(scrollPtr, ev)
	}).OnClick(func() {
		s.pinned = true
		if category == "" {
			a.returnToSettingsRoot(false)
		} else {
			a.backSettingsPage()
		}
	})
	hovered := pane.Hovered()
	pane.Children(func() {
		s.withParentView(category, activeCategory, scrollPtr, func() {
			a.renderSettingsView(c, pal, rect.W, rect.H, catalog, 0, 1)
		})
	})
	return hovered
}

func (s *settingsPage) withParentView(category, activeCategory string, scroll *panelScroll, draw func()) {
	navigation := s.navigation
	savedCat, savedChild := s.category, s.child
	savedScroll := s.scroll
	savedReveal, savedHighlighted := s.reveal, s.highlighted
	savedSelected := s.selected
	savedFocusSearch, savedFocusFirst := s.focusSearch, s.focusFirst
	savedPending := s.pendingFocus
	savedOrder := s.focusOrder
	savedParent := s.paintingParent
	s.category, s.child = category, 0
	s.scroll = *scroll
	s.reveal, s.highlighted = "", ""
	if category == "" && activeCategory != "" {
		s.selected = settingsTarget{category: activeCategory}.key()
	}
	s.focusSearch, s.focusFirst, s.pendingFocus = false, false, nil
	s.paintingParent = true

	draw()

	s.paintingParent = savedParent
	if s.navigation != navigation {
		return
	}
	*scroll = s.scroll
	s.focusOrder = savedOrder
	s.category, s.child = savedCat, savedChild
	s.scroll = savedScroll
	s.reveal, s.highlighted = savedReveal, savedHighlighted
	s.selected = savedSelected
	s.focusSearch, s.focusFirst, s.pendingFocus = savedFocusSearch, savedFocusFirst, savedPending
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
		s.collectFocus = s.open && !s.paintingOutgoing && !s.paintingParent && s.pinned && !s.categoryPreview
		if s.collectFocus {
			s.focusOrder = s.focusOrder[:0]
		}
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
		if !s.inspector || s.category != "" {
			a.settingsHeader(c, pal, width, a.settingsChildTitle(title))
		}
		firstControl := len(s.focusOrder)
		var content settingsContent
		left, top := float32(settingsContentInset), float32(settingsHeaderHeight+12)
		contentWidth := width - 2*left
		switch s.category {
		case "":
			left, contentWidth = settingsListInset, width-2*settingsListInset
			searchLabel := messages().SettingsSearch()
			if s.inspector {
				searchLabel = messages().ScriptInspectorSearch()
				top = settingsListInset
			}
			ui.Box(c).Absolute().Left(left).Top(top).Width(contentWidth).Children(func() {
				pageSearch(c, "settings-search", contentWidth, pal, &s.query, searchLabel, s.registerFocus(&s.queryInput),
					&s.queryPreedit, &s.focusSearch, a.resetSettingsResults, a.handleApplicationOverlayKey)
			})
			top += settingsSearchHeight + settingsListInset
			a.settingsRoot(c, pal, contentWidth, &content, catalog)
		case "speakers":
			a.speakerSettings(c, pal, contentWidth, &content)
		case "languages":
			a.scriptLanguageSettings(c, pal, contentWidth, &content)
		case "assets":
			if a.projectContext().root() != "" {
				a.assetToolbar(c, pal, left, top, contentWidth)
				top += 36
			}
			visible := a.assetSettings(c, pal, contentWidth, &content)
			if s.assetManaging && a.projectContext().root() != "" {
				a.assetManagementBar(c, pal, left, top, contentWidth, visible)
				top += 36
			}
		case "projectFonts":
			a.projectFontSettings(c, pal, contentWidth, &content, category.sections)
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
		if s.category == "" {
			viewportHeight = max(0, viewportHeight-settingsListInset)
		}
		a.settingsViewport(c, pal, left, top, contentWidth, viewportHeight, content)
		if s.collectFocus && !a.files.transfer.open {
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
		Disabled(disabled).Bind(a.settingsPage.focusControl(key, disabled)).HandleInput(a.handleApplicationOverlayKey).OnClick(run)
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
	bottom := float32(12)
	if s.category == "" {
		bottom = 0 // The root viewport already leaves room below the last row.
	}
	s.scroll.limit = float64(max(0, content.height+bottom-height))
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
	if s.revealSelection && !s.paintingParent && !s.paintingOutgoing {
		for _, item := range content.items {
			if item.id == s.selected {
				s.scroll.revealRow(item.y, item.height)
				break
			}
		}
		s.revealSelection = false
	}
	s.scroll.update(c, a.now, a.frameDelta(), a.reduceMotion(c))
	viewport := ui.Box(c).Key("settings-viewport").Absolute().Left(left).Top(top).Size(width, height).Clip()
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
