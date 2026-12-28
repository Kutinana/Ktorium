package main

import (
	"fmt"
	"iter"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/locale"
	"ktorium/motion"
)

const (
	tooltipDelay     = 600 * time.Millisecond
	hoverOpenDelay   = 260 * time.Millisecond
	hoverSwitchDelay = 80 * time.Millisecond
	hoverCloseDelay  = 280 * time.Millisecond
)

const (
	chromeFile = iota
	chromeEdit
	chromeNavigation
	chromeScript
	chromeDisplay
	chromeHelp
	chromeSettings
	chromeCount
)

const chromeMenuCount = chromeHelp + 1

const (
	helpIcon = autoPlayIcon + 1 + iota
	settingsIcon
	displayIcon
	previewJumpIcon
	syntaxIcon
	feedbackIcon
)

var chromeLabels = [chromeCount]string{
	"chromeFile", "chromeEdit", "chromeNavigation", "chromeScript", "chromeDisplay", "chromeHelp", "chromeSettings",
}

var chromeCommandIDs = [chromeCount]string{
	"app.menuFile", "app.menuEdit", "app.menuNavigation", "app.menuScript", "app.menuDisplay", "app.menuHelp", "app.settings",
}

var chromeIcons = [chromeCount]int{chromeFile, chromeEdit, chromeNavigation, chromeScript, displayIcon, helpIcon, settingsIcon}

type circleMotion struct {
	hover, active  motion.Spring
	visible, y     motion.Spring
	tooltip        tooltipMotion
	hoverSince     time.Time
	openHoverSince time.Time
}

type editorChrome struct {
	opacity, dirty                  motion.Spring
	buttons                         [chromeCount]circleMotion
	buttonHovered                   [chromeCount]bool
	previewButtons                  [len(stagePreviewButtons)]circleMotion
	previewJump                     circleMotion
	previewOpacity                  motion.Spring
	windowHeight                    float32
	nameHoverSince                  time.Time
	nameTooltip, paperTooltip       tooltipMotion
	nameVisible                     bool
	nameHint                        bool
	flowNotice                      string
	paperHover                      paperPointerHit
	paperHoverY                     float32
	call                            callHover
	noticeHeight, translationHeight motion.Spring
	dialogMotion                    overlayMotion
	toastMotion                     overlayMotion
	notice                          *fileNotice
	noticeFade                      motion.Spring
	translationFade                 motion.Spring
	dialog                          *fileConfirmation
	outline                         navigationOutline
}

func (a *lab) frameDelta() time.Duration {
	return animationDelta(a.now, a.previousFrame)
}

func animationDelta(now, previous time.Time) time.Duration {
	return min(50*time.Millisecond, max(0, now.Sub(previous)))
}

func (a *lab) chromeOpacity(c *ui.Context, opacity *motion.Spring, near bool) {
	target, period := 1., motion.Press
	if a.hideChrome && !near && !a.menu.open && !a.paper.lastTyping.IsZero() {
		target, period = 0, motion.Control
		idle := a.now.Sub(a.paper.lastTyping)
		if idle >= 2*time.Second {
			target = .35
		} else {
			c.After(2*time.Second - idle)
		}
	}
	reduced := a.reduceMotion(c)
	if step(opacity, target, a.frameDelta(), period, true, reduced || a.previousFrame.IsZero()) {
		c.AnimationFrame()
	}
}

func (a *lab) updateChrome(c *ui.Context, near bool) {
	a.chromeOpacity(c, &a.chrome.opacity, near)
	reduced := a.reduceMotion(c)
	dirty := 0.
	if a.doc.Dirty() {
		dirty = 1
	}
	if stepVisibility(&a.chrome.dirty, dirty > 0, a.frameDelta(), reduced || a.previousFrame.IsZero()) {
		c.AnimationFrame()
	}
}

const (
	chromeButtonInset    float32 = 14
	chromeButtonSize     float32 = 32
	chromeWorkspaceInset         = 2*chromeButtonInset + chromeButtonSize
)

func (a *lab) chromeButtonRect(index int) ui.Rect {
	if index >= chromeHelp {
		return ui.Rect{X: chromeButtonInset, Y: a.chrome.windowHeight - 44 - float32(chromeSettings-index)*40, W: chromeButtonSize, H: chromeButtonSize}
	}
	top := float32(12)
	if runtime.GOOS == "darwin" {
		top = 52
	}
	top += float32(index * 40)
	return ui.Rect{X: chromeButtonInset, Y: top, W: chromeButtonSize, H: chromeButtonSize}
}

func (a *lab) chromeHover(c *ui.Context, since *time.Time, hovered bool) bool {
	if !hovered || a.menu.open || a.files.confirm != nil {
		*since = time.Time{}
		return false
	}
	if since.IsZero() {
		*since = a.now
	}
	if elapsed := a.now.Sub(*since); elapsed < tooltipDelay {
		c.After(tooltipDelay - elapsed)
		return false
	}
	return true
}

func (a *lab) circleButton(c *ui.Context, r ui.Rect, label string, icon int, selected bool, opacity float64, state *circleMotion, pal palette) ui.Element {
	key := icon
	switch icon {
	case mutedIcon:
		key = soundIcon
	case pauseIcon:
		key = playIcon
	}
	b := ui.ButtonBase(c).Key(key).Label(label).KeepFocus().Absolute().Left(r.X).Top(r.Y).Size(r.W, r.H).Radius(r.H / 2)
	hover := 0.
	period := motion.Control
	if b.Hovered() {
		hover, period = 1, motion.Press
	}
	dt, reduced := a.frameDelta(), a.reduceMotion(c)
	if step(&state.hover, hover, dt, period, true, reduced) {
		c.AnimationFrame()
	}
	if stepVisibility(&state.active, selected || b.Pressed(), dt, reduced) {
		c.AnimationFrame()
	}
	mix := float32(state.active.Value)
	ink := pal.speaker.Mix(pal.paper, mix)
	return b.Background(pal.text.Alpha(.08*float32(state.hover.Value)).Over(pal.paper).Mix(pal.text, mix)).
		Border(1, pal.text.Alpha(.12*(1-mix))).Opacity(float32(opacity)).
		Draw(func(p *ui.Painter, box ui.Rect) {
			drawChromeIcon(p, box, icon, ink)
			if icon == settingsIcon && a.update.badge {
				accent := ui.Hex("#315E97")
				if pal.dark {
					accent = ui.Hex("#A6BCDA")
				}
				p.Fill(ui.Rect{X: box.X + box.W - 7, Y: box.Y + 1, W: 6, H: 6}, accent, 3)
			}
		})
}

func (a *lab) hoverOpenChrome(index int, pinned bool) {
	if index == chromeSettings || index == chromeScript {
		a.openSettingsRoot(index == chromeScript, pinned)
		return
	}
	a.hoverChromeMenu(index, pinned)
}

func (a *lab) renderChrome(c *ui.Context, width, height float32, pal palette) {
	a.chrome.windowHeight = height
	opacity := a.chrome.opacity.Value
	if a.settingsPage.open || a.settingsPage.transition.Value > 0 {
		opacity = 1
	}
	canHoverOpen := a.client.marked == nil && !a.search.marked && a.files.confirm == nil && !a.settingsPageComposing() && c.WindowActive() && !c.WindowHidden()
	pinnedOpen := (a.menu.open && a.menu.pinned) || (a.settingsPage.open && a.settingsPage.pinned)
	popupOpen := a.menu.open || a.settingsPage.open
	for index, labelKey := range chromeLabels {
		label := tr(labelKey)
		r := a.chromeButtonRect(index)
		state := &a.chrome.buttons[index]
		selected := a.menu.open && a.menu.chrome == index || a.settingsPage.open && a.settingsPage.chromeButton() == index
		b := a.circleButton(c, r, label, chromeIcons[index], selected, opacity, state, pal)
		hovered := b.Hovered()
		a.chrome.buttonHovered[index] = hovered
		b.OnClick(func() {
			state.openHoverSince = time.Time{}
			if index == chromeSettings || index == chromeScript {
				if a.client.marked == nil && !a.search.marked && a.files.confirm == nil {
					a.menu.open = false
					a.clickSettingsButton(index == chromeScript)
				}
			} else {
				a.toggleChromeMenu(index)
			}
		})
		if hovered && canHoverOpen && !selected {
			delay := hoverOpenDelay
			if popupOpen {
				delay = hoverSwitchDelay
			}
			if state.openHoverSince.IsZero() {
				state.openHoverSince = a.now
			}
			if elapsed := a.now.Sub(state.openHoverSince); elapsed >= delay {
				state.openHoverSince = time.Time{}
				a.hoverOpenChrome(index, pinnedOpen)
			} else {
				c.After(delay - elapsed)
			}
		} else {
			state.openHoverSince = time.Time{}
		}
		showTooltip := !selected && a.chromeHover(c, &state.hoverSince, hovered)
		if showTooltip {
			if chord := a.shortcutText(chromeCommandIDs[index]); chord != "" {
				label += "  " + chord
			}
		}
		a.renderTooltip(c, &state.tooltip, showTooltip, r.X+r.W+6, r.Y+2, width, label, pal, false)
	}
}

func (a *lab) renderWorkspaceHints(c *ui.Context, width, height float32, pal palette) {
	r := a.menu.fileAnchor
	a.renderTooltip(c, &a.chrome.nameTooltip, a.chrome.nameHint, r.X, r.Y+r.H+5, width, a.doc.Path, pal, false)
	a.renderPaperTooltip(c, width, pal)
	if notice := a.doc.Editor.FlowNotice(); notice != a.chrome.flowNotice {
		a.chrome.flowNotice = notice
		if notice != "" {
			a.showFileToast(notice)
		}
	}
	if !a.files.toast.aboveSettings {
		a.renderToast(c, height, pal)
	}
}

type tooltipMotion struct {
	fade  motion.Spring
	x, y  float32
	label string
}

func (a *lab) renderTooltip(c *ui.Context, tip *tooltipMotion, show bool, x, y, windowWidth float32, label string, pal palette, leftward bool) {
	if show {
		tip.x, tip.y, tip.label = x, y, label
	}
	if stepVisibility(&tip.fade, show, a.frameDelta(), a.reduceMotion(c)) {
		c.AnimationFrame()
	}
	if !show && tip.fade.Value == 0 {
		return
	}
	row := ui.Row(c).Absolute().Top(tip.y).Height(28).Opacity(float32(tip.fade.Value)).
		IgnoreInput(true).AccessHidden(!show)
	if leftward {
		row.Right(windowWidth - tip.x).MaxWidth(max(0, tip.x-8))
	} else {
		row.Left(tip.x).MaxWidth(max(0, windowWidth-tip.x-8))
	}
	row.Padding(0, 9).
		AlignItems(ui.Center).Radius(8).Background(popupFill(pal)).Border(1, pal.text.Alpha(.10)).
		Shadow(0, 2, 10, 0, ui.RGBA(0, 0, 0, .14)).Role(ui.RoleNone).Children(func() {
		ui.Text(c, tip.label).FontSize(12).TextColor(pal.text).SingleLine().MinWidth(0)
	})
}

func (a *lab) renderFileName(c *ui.Context, leftInset, switcherX float32, pal palette) {
	sidebar := a.projectSidebarWidth()
	x := max(12, chromeWorkspaceInset-sidebar, leftInset)
	room := min(200, switcherX-x-20)
	a.chrome.nameVisible = room >= 56
	a.chrome.nameHint = false
	a.menu.fileAnchor = ui.Rect{}
	if !a.chrome.nameVisible {
		a.chromeHover(c, &a.chrome.nameHoverSince, false)
		return
	}
	r := ui.Rect{X: x, Y: 13, W: room, H: 26}
	a.menu.fileAnchor = offsetRect(r, sidebar, 0)
	opacity := float32(a.chrome.opacity.Value)
	if a.settingsPage.open {
		opacity = 1
	}
	b := ui.ButtonBase(c).Label(a.fileName()).KeepFocus().Absolute().Left(x).Top(r.Y).Size(r.W, r.H).
		Row().Gap(6).Justify(ui.Start).AlignItems(ui.Center).Opacity(opacity)
	if b.Clicked() {
		a.toggleChromeMenu(0)
	}
	a.chrome.nameHint = a.chromeHover(c, &a.chrome.nameHoverSince, b.Hovered()) && a.doc.Path != ""
	b.Children(func() {
		if a.chrome.dirty.Value > 0 {
			ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Background(pal.text.Alpha(.7 * float32(a.chrome.dirty.Value)))
		}
		ui.Text(c, a.fileName()).FontSize(12).TextColor(pal.speaker.Alpha(.72)).SingleLine().MinWidth(0)
	})
}

func drawChromeIcon(p *ui.Painter, box ui.Rect, index int, ink ui.Color) {
	x, y := box.X+(box.W-16)/2, box.Y+(box.H-16)/2
	line := func(x0, y0, x1, y1 float32) {
		p.StrokePolyline([][2]float32{{x + x0, y + y0}, {x + x1, y + y1}}, 1.5, ink)
	}
	switch index {
	case chromeFile:
		var path ui.Path
		path.MoveTo(x+3, y+1).LineTo(x+9, y+1).LineTo(x+13, y+5).
			LineTo(x+13, y+15).LineTo(x+3, y+15).Close()
		p.StrokePath(&path, 1.5, ink)
		line(9, 1, 9, 5)
		line(9, 5, 13, 5)
	case chromeEdit:
		var path ui.Path
		path.MoveTo(x+2, y+10.5).LineTo(x+11.5, y+1).LineTo(x+15, y+4.5).
			LineTo(x+5.5, y+14).LineTo(x+1, y+15).Close()
		p.StrokePath(&path, 1.5, ink)
		line(9.5, 3, 13, 6.5)
	case chromeNavigation:
		line(1, 3, 15, 3)
		line(1, 8, 15, 8)
		line(1, 13, 15, 13)
	case chromeScript:
		var path ui.Path
		path.MoveTo(x+8, y+4).QuadTo(x+5, y+1, x+1, y+2).LineTo(x+1, y+12).
			QuadTo(x+5, y+11, x+8, y+14).QuadTo(x+11, y+11, x+15, y+12).
			LineTo(x+15, y+2).QuadTo(x+11, y+1, x+8, y+4).Close()
		p.StrokePath(&path, 1.5, ink)
		line(8, 4, 8, 14)
	case syntaxIcon:
		p.StrokePolyline([][2]float32{{x + 5, y + 4}, {x + 1, y + 8}, {x + 5, y + 12}}, 1.5, ink)
		p.StrokePolyline([][2]float32{{x + 11, y + 4}, {x + 15, y + 8}, {x + 11, y + 12}}, 1.5, ink)
		line(9.5, 2, 6.5, 14)
	case feedbackIcon:
		var path ui.Path
		path.MoveTo(x+4, y+2).LineTo(x+12, y+2).QuadTo(x+15, y+2, x+15, y+5).
			LineTo(x+15, y+9).QuadTo(x+15, y+12, x+12, y+12).LineTo(x+8, y+12).
			LineTo(x+4, y+15).LineTo(x+4, y+12).QuadTo(x+1, y+12, x+1, y+9).
			LineTo(x+1, y+5).QuadTo(x+1, y+2, x+4, y+2).Close()
		p.StrokePath(&path, 1.5, ink)
		for _, dx := range []float32{5, 8, 11} {
			p.Fill(ui.Rect{X: x + dx - .8, Y: y + 6.2, W: 1.6, H: 1.6}, ink, .8)
		}
	case displayIcon:
		p.Stroke(ui.Rect{X: x + 1, Y: y + 2, W: 14, H: 12}, ink, 2, 1.5)
		line(8, 2, 8, 14)
	case settingsIcon:
		for i, knob := range []float32{5, 11, 6} {
			at := float32(3 + 5*i)
			line(1, at, knob-2, at)
			line(knob+2, at, 15, at)
			p.Stroke(ui.Rect{X: x + knob - 2, Y: y + at - 2, W: 4, H: 4}, ink, 2, 1.5)
		}
	case helpIcon:
		p.Stroke(ui.Rect{X: x + 1, Y: y + 1, W: 14, H: 14}, ink, 7, 1.5)
		var path ui.Path
		path.MoveTo(x+5.8, y+6).CubeTo(x+5.8, y+3.4, x+10.7, y+3.8, x+10.3, y+6).
			CubeTo(x+10.3, y+7.5, x+8, y+7.4, x+8, y+9.4)
		p.StrokePath(&path, 1.5, ink)
		p.Fill(ui.Rect{X: x + 7.2, Y: y + 10.9, W: 1.6, H: 1.6}, ink, .8)
	case soundIcon, mutedIcon:
		var path ui.Path
		path.MoveTo(x+1, y+6).LineTo(x+4, y+6).LineTo(x+8, y+2).LineTo(x+8, y+14).LineTo(x+4, y+10).LineTo(x+1, y+10).Close()
		p.StrokePath(&path, 1.5, ink)
		path = ui.Path{}
		path.MoveTo(x+11, y+4).QuadTo(x+15, y+8, x+11, y+12)
		p.StrokePath(&path, 1.5, ink)
		if index == mutedIcon {
			line(2, 1, 15, 15)
		}
	case playIcon:
		var path ui.Path
		path.MoveTo(x+5.5, y+2).LineTo(x+16, y+8).LineTo(x+5.5, y+14).Close()
		p.FillPath(&path, ink)
	case autoPlayIcon:
		for _, dx := range []float32{1, 8} {
			var path ui.Path
			path.MoveTo(x+dx, y+3).LineTo(x+dx+7, y+8).LineTo(x+dx, y+13).Close()
			p.FillPath(&path, ink)
		}
	case restartIcon:
		line(3, 2, 3, 14)
		var path ui.Path
		path.MoveTo(x+14, y+2).LineTo(x+4.5, y+8).LineTo(x+14, y+14).Close()
		p.FillPath(&path, ink)
	case pauseIcon:
		line(5, 2, 5, 14)
		line(11, 2, 11, 14)
	case previewJumpIcon:
		p.Stroke(ui.Rect{X: x + 2.5, Y: y + 2.5, W: 11, H: 11}, ink, 5.5, 1.5)
		p.Fill(ui.Rect{X: x + 6, Y: y + 6, W: 4, H: 4}, ink, 2)
		line(8, 0, 8, 2.5)
		line(8, 13.5, 8, 16)
		line(0, 8, 2.5, 8)
		line(13.5, 8, 16, 8)
	}
}

func (a *lab) chromeMenu(index int) []menuItem {
	return a.chromeMenuItems(index, false)
}

func (a *lab) chromeMenuItems(index int, includeUnavailable bool) []menuItem {
	switch index {
	case chromeFile:
		return a.fileMenuItems(includeUnavailable)
	case chromeEdit:
		return a.editMenu(includeUnavailable)
	case chromeNavigation:
		return a.navigationMenu()
	case chromeScript:
		if includeUnavailable {
			return a.scriptCommands()
		}
	case chromeDisplay:
		return a.displayMenu()
	case chromeHelp:
		return a.helpMenu()
	}
	return nil
}

func (a *lab) scriptCommands() []menuItem {
	return []menuItem{
		a.menuCommand("script.speakers", func() { a.openSettingsPage("speakers", "") }),
		a.menuCommand("script.languages", func() { a.openSettingsPage("languages", "") }),
		a.menuCommand("script.problems", a.openProblems),
		a.menuCommand("script.assets", func() { a.openSettingsPage("assets", "") }),
		a.menuCommand("script.statistics", func() { a.openSettingsPage("statistics", "") }),
		a.menuCommand("script.tags", func() { a.openSettingsPage("tags", "") }),
		a.menuCommand("file.history", func() { a.openSettingsPage("history", "") }),
		a.menuCommand("file.snapshot", a.openManualSnapshot),
		a.menuCommand("script.nextProblem", func() { a.cycleProblem(1) }),
		a.menuCommand("script.previousProblem", func() { a.cycleProblem(-1) }),
		a.menuCommand("script.newSpeaker", a.newScriptSpeaker),
		a.menuCommand("script.declareSpeakers", a.openDeclareSpeakers),
	}
}

type categorizedMenuItem struct {
	category string
	menuItem
}

func (a *lab) commandMenuEntries() []categorizedMenuItem {
	var entries []categorizedMenuItem
	for index := range chromeMenuCount {
		category := tr(chromeLabels[index])
		for item := range menuLeaves(a.chromeMenuItems(index, true)) {
			if !item.heading && !item.separator {
				entries = append(entries, categorizedMenuItem{category, item})
			}
		}
	}
	return entries
}

// Keep individual commands searchable and bindable even inside submenus.
func menuLeaves(items []menuItem) iter.Seq[menuItem] {
	return func(yield func(menuItem) bool) {
		for _, item := range items {
			if len(item.children) == 0 {
				if !yield(item) {
					return
				}
			} else {
				for _, child := range item.children {
					if !yield(child) {
						return
					}
				}
			}
		}
	}
}

func (a *lab) chromeCommand(id string) (menuItem, bool) {
	for _, entry := range a.commandMenuEntries() {
		if entry.id == id {
			return entry.menuItem, true
		}
	}
	return menuItem{}, false
}

func (a *lab) menuCommand(id string, action func()) menuItem {
	command, _ := shortcutByID(id)
	return menuItem{id: id, label: command.Name(), shortcut: a.shortcutText(id), action: a.trackPaletteAction(id, action)}
}

func (a *lab) trackPaletteAction(id string, action func()) func() {
	return func() {
		a.rememberPaletteCommand(id)
		action()
	}
}

func menuCommandKeywords(id string) string {
	command, ok := shortcutByID(id)
	if !ok {
		return ""
	}
	return command.Keywords + " " + tr(command.NameKey+"Keywords")
}

func (a *lab) fileMenu() []menuItem {
	return a.fileMenuItems(false)
}

func (a *lab) fileMenuItems(includeUnavailable bool) []menuItem {
	items := []menuItem{
		a.menuCommand("file.new", a.requestNew),
		a.menuCommand("file.newProject", a.requestNewProject),
		a.menuCommand("file.open", a.requestOpen),
		a.menuCommand("file.openProject", a.requestOpenProject),
		a.menuCommand("file.save", a.saveFile),
		a.menuCommand("file.saveAs", a.saveAs),
	}
	if a.project.workspace != nil || includeUnavailable {
		files := a.menuCommand("file.projectFiles", a.toggleProjectFiles)
		files.checked, files.disabled = a.project.sidebar, a.project.workspace == nil
		closeProject := a.menuCommand("file.closeProject", a.closeProject)
		closeProject.disabled = a.project.workspace == nil
		items = append(items, files, closeProject)
	}
	archive := a.menuCommand("file.exportZip", a.exportProjectZip)
	if a.project.workspace == nil {
		archive.disabled, archive.detail = true, tr("zipNeedsProject")
	}
	projectTranslations := a.menuCommand("file.exportProjectTranslations", a.exportProjectTranslationTable)
	if a.project.workspace == nil {
		projectTranslations.disabled, projectTranslations.detail = true, tr("zipNeedsProject")
	}
	importItems := []menuItem{
		a.menuCommand("file.importAssets", func() { a.chooseAssets(false) }),
		a.menuCommand("file.importAssetFolder", func() { a.chooseAssets(true) }),
		{separator: true},
		a.menuCommand("file.importTranslations", a.importTranslationTable),
	}
	if a.hasTranslationImportRecovery() || includeUnavailable {
		recovery := a.menuCommand("file.translationRecovery", a.reopenTranslationImportRecovery)
		recovery.disabled = !a.hasTranslationImportRecovery()
		importItems = append(importItems, recovery)
	}
	items = append(items, menuItem{separator: true},
		menuItem{id: "file.import", label: tr("menuImport"), children: importItems},
		menuItem{id: "file.export", label: tr("menuExport"), children: []menuItem{
			a.menuCommand("file.exportWeb", a.exportWeb),
			archive,
			{separator: true},
			a.menuCommand("file.exportTranslations", a.exportTranslationTable),
			projectTranslations,
		}})
	if len(a.files.state.Recent) > 0 {
		items = append(items, menuItem{separator: true}, menuItem{heading: true, label: messages().MenuRecent()})
		for _, entry := range a.files.state.Recent[:min(6, len(a.files.state.Recent))] {
			id := "recent." + entry.Path
			items = append(items, menuItem{id: id, label: filepath.Base(entry.Path), detail: filepath.Base(filepath.Dir(entry.Path)),
				dot: a.doc.Path == entry.Path, action: a.trackPaletteAction(id, func() { a.requestRecent(entry.Path) })})
		}
	}
	if includeUnavailable || len(a.files.state.Recent) > 0 {
		clear := a.menuCommand("file.clearRecent", a.clearRecent)
		clear.disabled = len(a.files.state.Recent) == 0
		items = append(items, clear)
	}
	reveal := a.menuCommand("file.reveal", a.revealFile)
	reveal.disabled = a.doc.Path == ""
	return append(items, menuItem{separator: true}, reveal)
}

func (a *lab) editMenu(includeUnavailable bool) []menuItem {
	e := a.doc.Editor
	edit := func(id, command string, disabled bool) menuItem {
		item := a.menuCommand(id, func() {
			a.command(command, a.now)
			a.paperRef.Focus()
		})
		item.disabled = disabled
		return item
	}
	items := []menuItem{
		edit("edit.undo", "undo", !e.CanUndo()),
		edit("edit.redo", "redo", !e.CanRedo()),
		{separator: true},
		edit("edit.cut", "cut", e.Anchor == e.Cursor),
		edit("edit.copy", "copy", e.Anchor == e.Cursor),
		edit("edit.paste", "paste", false),
		edit("edit.selectAll", "selectAll", false),
		{separator: true},
		a.menuCommand("edit.find", a.openSearch),
		func() menuItem {
			item := a.menuCommand("edit.findInFiles", a.openProjectSearch)
			item.disabled = a.project.workspace == nil
			return item
		}(),
		a.menuCommand("edit.replace", a.openReplace),
	}
	if a.structure.active {
		for i := range items {
			if !items[i].separator && items[i].id != "edit.find" && items[i].id != "edit.findInFiles" {
				items[i].disabled = true
			}
		}
		if !includeUnavailable {
			return items
		}
	}
	available, loop, repeat := e.ChoiceToggles()
	available = available && !a.structure.active
	if available || includeUnavailable {
		loopItem := a.menuCommand("edit.choiceLoop", func() { a.toggleChoice(true) })
		loopItem.checked, loopItem.keepOpen, loopItem.disabled = loop, true, !available
		repeatItem := a.menuCommand("edit.repeatOption", func() { a.toggleChoice(false) })
		repeatItem.checked, repeatItem.keepOpen, repeatItem.disabled = repeat, true, !available
		deleteOption := a.menuCommand("edit.deleteOption", func() { a.deleteChoice(false) })
		deleteGroup := a.menuCommand("edit.deleteChoice", func() { a.deleteChoice(true) })
		deleteOption.disabled, deleteGroup.disabled = !available, !available
		items = append(items, menuItem{separator: true}, menuItem{heading: true, label: messages().MenuChoices()},
			loopItem, repeatItem, deleteOption, deleteGroup)
	}
	if e.Mode == ktory.Writing || includeUnavailable {
		items = append(items, menuItem{separator: true}, menuItem{heading: true, label: messages().MenuInsert()})
		items = append(items, a.insertionMenu(includeUnavailable)...)
	}
	return items
}

func (a *lab) insertionMenu(includeUnavailable bool) []menuItem {
	e := a.doc.Editor
	var hints [ktory.FlowBreak + 1]string
	var available [len(hints)]bool
	for _, candidate := range e.InsertionCandidates() {
		hints[candidate.Kind], available[candidate.Kind] = candidate.Hint, true
	}
	var items []menuItem
	for _, entry := range []struct {
		kind ktory.FlowKind
		id   string
	}{
		{ktory.FlowChoiceOption, "edit.insertOption"},
		{ktory.FlowRepeatOption, "edit.insertRepeatOption"},
		{ktory.FlowChoice, "edit.insertChoice"},
		{ktory.FlowLoopChoice, "edit.insertLoopChoice"},
		{ktory.FlowSection, "edit.insertSection"},
		{ktory.FlowBreak, "edit.insertBreak"},
		{ktory.FlowJump, "edit.insertJump"},
		{ktory.FlowCall, "edit.insertCall"},
	} {
		if !includeUnavailable && !available[entry.kind] {
			continue
		}
		item := a.menuCommand(entry.id, func() {
			e.BeginFlow(entry.kind)
			a.paperRef.Focus()
			a.paper.verticalSet = false
			a.paper.userAction(a.now, true)
		})
		item.detail, item.disabled = hints[entry.kind], !available[entry.kind]
		item.disabled = item.disabled || a.structure.active
		items = append(items, item)
	}
	return items
}

func (a *lab) navigationMenu() []menuItem {
	e := a.doc.Editor
	jump := a.menuCommand("nav.preview", func() { a.jumpToPreview(a.now) })
	jump.disabled = a.previewPosition().Block == 0
	items := []menuItem{
		jump,
		{separator: true},
		{heading: true, label: messages().MenuOutline()},
		a.menuCommand("nav.start", func() { a.goToSourceLine(outlineDestination(e.Script.Lines, -1)) }),
	}
	current, _ := e.CursorBlock()
	for _, section := range a.navigationSections() {
		items = append(items, menuItem{id: section.id, label: section.label, outlineSection: true,
			checked: current.Line.SectionStart == section.line && current.ID != 0,
			action:  a.trackPaletteAction(section.id, func() { a.goToSourceLine(outlineDestination(e.Script.Lines, section.line)) })})
	}
	return items
}

type navigationSection struct {
	id, label string
	line      int
}

type navigationOutline struct {
	editor   *ktory.Editor
	path     string
	revision uint64
	sections []navigationSection
}

func (a *lab) navigationSections() []navigationSection {
	e, path := a.doc.Editor, a.doc.Path
	outline := &a.chrome.outline
	revision := e.ProjectionRevision()
	// A projected edit confined to one ordinary beat cannot change the
	// section list. Reuse it while typing in long manuscripts.
	if outline.editor != e || outline.path != path ||
		(outline.revision != revision && e.SingleBlockChangeSince(outline.revision) == 0) {
		*outline = navigationOutline{editor: e, path: path}
		for i, line := range e.Script.Lines {
			if line.Kind == ktory.Section {
				outline.sections = append(outline.sections, navigationSection{
					id:    fmt.Sprintf("outline.%s:%d", path, e.SourceLineID(i)),
					label: strings.Clone(lineSlice(e, line.BodyStart, line.BodyEnd)), line: i,
				})
			}
		}
	}
	outline.revision = revision
	return outline.sections
}

const (
	helpDocsBaseURL = "https://ktory.ink"
	reportIssueURL  = "https://github.com/Kutinana/Ktorium/issues"
)

func helpLocalePrefix(language string) string {
	switch locale.Primary(language) {
	case "zh":
		return ""
	case "ja":
		return "/ja"
	default:
		return "/en"
	}
}

func helpDocsURL(language string) string {
	return helpDocsBaseURL + helpLocalePrefix(language) + "/01-overview/01-introduction/"
}

func helpSyntaxReferenceURL(language string) string {
	return helpDocsBaseURL + helpLocalePrefix(language) + "/02-syntax/01-anchor-decorator/"
}

func (a *lab) helpMenu() []menuItem {
	return []menuItem{
		a.menuCommand("app.commandPalette", a.openCommandPalette),
		{separator: true},
		a.menuCommand("app.docs", func() { a.ui.OpenURL(helpDocsURL(currentInterfaceLanguage())) }),
		a.menuCommand("app.syntaxReference", func() { a.ui.OpenURL(helpSyntaxReferenceURL(currentInterfaceLanguage())) }),
		a.menuCommand("app.reportIssue", func() { a.ui.OpenURL(reportIssueURL) }),
		{separator: true},
		a.menuCommand("app.about", func() { a.openSettingsPage("about", "") }),
	}
}

func (a *lab) deleteChoice(wholeGroup bool) {
	if a.doc.Editor.DeleteChoice(wholeGroup) {
		a.paperRef.Focus()
		a.paper.verticalSet = false
		a.paper.userAction(a.now, true)
	}
}

func outlineDestination(lines []ktory.Line, section int) int {
	for i := section + 1; i < len(lines); i++ {
		line := lines[i]
		if section >= 0 && line.Kind != ktory.Blank && line.SectionStart != section {
			break
		}
		if line.IsBeat() {
			return i
		}
	}
	return section
}

func (a *lab) goToSourceLine(line int) {
	a.positionSourceLine(line, true)
}

func (a *lab) positionSourceLine(line int, focus bool) {
	if a.client.marked != nil {
		return
	}
	pos := manuscriptPosition(a.doc.Editor, line)
	if pos.Block == 0 {
		return
	}
	a.doc.Editor.SetCursor(pos, false)
	if focus {
		a.paperRef.Focus()
	}
	a.paper.manual = time.Time{}
	a.paper.verticalSet = false
	a.paper.userAction(a.now, false)
}

func (a *lab) displayMenu() []menuItem {
	var items []menuItem
	toggle := func(id string, checked bool, action func()) menuItem {
		item := a.menuCommand(id, action)
		item.checked, item.keepOpen = checked, true
		return item
	}
	radio := func(id string, checked bool, action func()) menuItem {
		item := toggle(id, checked, action)
		item.radio = true
		return item
	}
	for _, option := range []struct {
		id   string
		mode ktory.Mode
	}{{"view.writing", ktory.Writing}, {"view.performance", ktory.Performance},
		{"view.translation", ktory.TranslationMode}, {"view.script", ktory.ScriptMode},
		{"view.structure", structureMode}} {
		items = append(items, radio(option.id, a.viewMode() == option.mode, func() { a.setMode(option.mode) }))
	}
	zoom := func(id string, percent int) menuItem {
		item := a.menuCommand(id, func() { a.setZoom(percent) })
		item.disabled = percent < 80 || percent > 150 || percent == a.zoomPercent
		return item
	}
	return append(items,
		menuItem{separator: true},
		toggle("view.preview", !a.previewClosed, a.togglePreview),
		radio("view.previewText", !a.stageMode, func() { a.setStageMode(false) }),
		radio("view.previewStage", a.stageMode, func() { a.setStageMode(true) }),
		menuItem{separator: true},
		toggle("view.typewriter", a.typewriter, a.toggleTypewriter),
		toggle("view.focus", a.focus, a.toggleFocus),
		menuItem{separator: true},
		menuItem{heading: true, label: messages().MenuZoom(fmt.Sprintf("%d%%", a.zoomPercent))},
		zoom("view.zoomIn", a.zoomPercent+10),
		zoom("view.zoomOut", a.zoomPercent-10),
		zoom("view.zoomReset", 100),
	)
}

func (a *lab) togglePreview() { a.previewClosed = !a.previewClosed }

func (a *lab) toggleTypewriter() {
	a.typewriter = !a.typewriter
	a.paper.manual = time.Time{}
	a.paper.userAction(a.now, false)
	a.persistFileState()
}

func (a *lab) toggleFocus() {
	a.focus = !a.focus
	a.persistFileState()
}

func (a *lab) setZoom(percent int) {
	if percent = min(150, max(80, percent)); percent != a.zoomPercent {
		a.zoomPercent = percent
		a.persistFileState()
	}
}
