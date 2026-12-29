package main

import (
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/stagingux"
	"ktorium/motion"
)

// The editor and preview share one title row above their scrolling content.
const (
	toolbarHeight    float32 = 52
	modeButtonHeight float32 = 30
	modeButtonY              = (toolbarHeight - modeButtonHeight) / 2
	modeButtonGap    float32 = 8
	modeButtonInset  float32 = 12
	modeLabelSize    float32 = 13
	statusHeight     float32 = 30
)

const windowResizeQuiet = 120 * time.Millisecond

const (
	previewThreshold float32 = 980
	editorMinimum    float32 = 520
	previewMinimum   float32 = 380
	dividerWidth     float32 = 1
	dividerGrip      float32 = 8
)

type lab struct {
	doc                   *ktory.Document
	window                *mygo.Window
	paper                 paper
	client                textClient
	ui                    ui.Services
	preview               previewPane
	previewSession        previewSession
	previewSource         previewSourcePosition
	manuscriptCounts      manuscriptCounts
	paperRef, previewRef  ui.Handle
	files                 fileController
	fileDropHint          motion.Spring
	webExport             webExportState
	project               projectSession
	closingProjectSidebar *projectSession
	recovery              *draftRecovery
	menu                  popupMenu
	macMenu               macMenuState
	search                searchState
	problems              problemState
	diagnostics           coreDiagnosticSession
	structure             structureViewState
	statistics            scriptStatisticsState
	assetBrowser          assetBrowser
	tagCatalog            tagCatalogState
	tagCatalogs           map[string]tagCatalogState
	tagPoll               time.Time
	overviewJumpEditor    *ktory.Editor
	overviewJumpText      string
	overviewJumps         map[string]int
	appearance            mygo.ThemeSource
	hideChrome            bool
	zoomPercent           int
	chrome                editorChrome
	settingsPage          *settingsPage
	closingSettingsPage   *settingsPage
	update                editorUpdate
	commandPalette        commandPaletteState
	overlayFocus          *ui.Handle

	split                          motion.Spring
	previewFraction, projectWidth  float32
	windowWidth, editorWidth       float32
	windowHeight                   float32
	windowResizeUntil              time.Time
	previewClosed, splitShown      bool
	sidebarMoving                  bool
	previewFocused                 bool
	projectDivider, previewDivider workspaceDivider

	stageMode, stageMuted bool
	previewAutoPlay       bool
	stageConfig           *stageConfig
	fonts                 customFonts

	now, previousFrame time.Time
	textEventTime      time.Time
	focus, typewriter  bool
	dragging           bool
	lastTitle          string
	switcher           [5]motion.Spring
	stageManifest      stageManifest
	staging            stagingPanel
}

func newLab(doc *ktory.Document) *lab {
	doc.Editor.UseLiveProjection()
	defaults := defaultFileState()
	a := &lab{
		doc: doc, settingsPage: new(settingsPage), stageConfig: defaultStageConfig(),
		appearance: defaults.Appearance, typewriter: defaults.Typewriter,
		previewFraction: defaults.PreviewFraction, projectWidth: defaults.ProjectWidth,
		hideChrome: defaults.HideChrome, zoomPercent: defaults.Zoom,
	}
	a.files.state = defaults
	a.applyEditingSettings()
	a.client.lab = a
	a.paper.search = &a.search
	a.chrome.opacity.Snap(1)
	a.chrome.previewOpacity.Snap(1)
	a.switcher[0].Snap(1)
	return a
}

func (a *lab) title() string {
	name := a.fileName()
	if a.doc.Dirty() {
		name = "●" + name
	}
	return messages().WindowTitle(name)
}

func (a *lab) setMode(mode ktory.Mode) {
	a.closeStaging(false)
	a.search.review.open = false
	if a.client.marked != nil || mode == a.viewMode() {
		return
	}
	if mode == structureMode {
		a.openStructureView()
		return
	}
	if a.structure.active {
		a.leaveStructureView(true)
	}
	if mode == a.doc.Editor.Mode {
		return
	}
	a.doc.Editor.SetMode(mode)
	from, to := a.doc.Editor.TranslationLanguages()
	a.setTranslationPreview(mode == ktory.TranslationMode, from, to, a.now)
}

func (a *lab) view(c *ui.Context) {
	defer a.recovery.recoverPanic("editor view")
	a.previousFrame, a.now = a.now, c.Now()
	a.ui = c.Services()
	a.syncTransfer()
	a.syncNewProject()
	a.finishHistoryEdits(false)
	a.applyEditingSettings()
	a.rememberOverlayFocus(c)
	if a.window != nil {
		if title := a.title(); title != a.lastTitle {
			a.lastTitle = title
			a.window.SetTitle(title)
		}
	}
	width, height := c.Size()
	// A native resize has no divider press/release. Snap the split to the
	// new size as before, but give continuous changes the same incremental
	// layout path as a divider drag. Wake once they stop so offscreen rows
	// can finish wrapping, even if the window is otherwise idle.
	if a.windowWidth > 0 && (a.windowWidth != width || a.windowHeight != height) {
		a.windowResizeUntil = a.now.Add(windowResizeQuiet)
	}
	if a.now.Before(a.windowResizeUntil) {
		c.After(a.windowResizeUntil.Sub(a.now))
	}
	a.windowHeight = height
	a.layoutSplit(c, width)
	a.previewFocused = a.splitShown && a.previewRef.Focused(c)
	mods := ui.Ctrl
	if runtime.GOOS == "darwin" {
		mods = ui.Super
	}
	a.windowShortcuts(c, mods)
	// Headless event tests and Windows use the physical Ctrl modifier.
	if runtime.GOOS == "darwin" && a.window == nil {
		a.windowShortcuts(c, ui.Ctrl)
	}
	a.syncProjectFiles(c)
	a.syncProjectSymbols()
	a.syncStructure(c)
	a.syncSearch()
	a.syncStageVisibility()
	a.syncCustomFonts(c)
	if a.doc.Editor.Mode == ktory.Performance || a.preview.stage != nil {
		a.refreshStageManifest(c.Now())
	}
	a.preview.settings = &a.files.state.Settings
	a.preview.scriptLanguage = a.doc.Editor.Script.Language
	a.syncPreview(c, a.splitShown || a.previewSession.client != nil)
	a.syncScriptOverview(c)
	a.syncProblems(c)
	if stage := a.preview.stage; stage != nil {
		stage.scriptIssues = a.problems.stageIssues
	}
	dark := c.Theme().Dark
	switch a.appearance {
	case mygo.ThemeLight:
		dark = false
	case mygo.ThemeDark:
		dark = true
	}
	theme := *c.Theme()
	if dark != theme.Dark {
		if dark {
			theme = *ui.DarkTheme()
		} else {
			theme = *ui.LightTheme()
		}
	}
	theme.Font = interfaceFontFamily()
	c.SetTheme(&theme)
	pal := colors(dark)
	root := ui.Row(c).Fill().Background(pal.paper).Clip().ObserveInput(a.observeDeletionConfirmation)
	// FileDragOver makes this element the destination. Only unclaimed
	// drops reach Window.OnFileDrop, so both paths use the same queue.
	if paths := root.DroppedFiles(); len(paths) != 0 {
		a.queueOpenFiles(paths...)
	}
	filesOver := root.FileDragOver()
	x, y, over := root.PointerPosition()
	a.updateChrome(c, over && x <= 96)
	if a.splitShown {
		left := a.previewOrigin()
		nearJump := x >= left && x <= left+96 && y >= a.preview.historyBottom-96
		a.chromeOpacity(c, &a.chrome.previewOpacity, over && (x >= width-96 || nearJump))
	}
	root.Children(func() {
		a.renderWorkspace(c, width, height, pal)
		a.renderSettingsPage(c, width, height, pal, ui.Point{X: x, Y: y}, over)
		if a.files.toast.aboveSettings {
			a.renderToast(c, height, pal)
		}
		a.renderChrome(c, width, height, pal)
		a.renderSpeakerSettingsDialog(c, pal)
		a.renderScriptLanguageDialog(c, width, height, pal)
		a.renderHistoryNameDialog(c, pal)
		a.renderCommandPalette(c, width, height, pal)
		a.renderFileDropHint(c, width, height, pal, filesOver)
		a.renderWebExportDialog(c, pal)
		a.renderReplaceReviewDialog(c, pal)
		a.renderTransfer(c, pal)
		a.renderTranslationImportPreview(c, pal)
		a.renderTranslationImportReport(c, pal)
		a.renderNewProject(c, pal)
		a.renderMenu(c, width, height, pal)
		a.renderFileConfirmation(c, width, height, pal)
	})
	a.tickPreviewTiming(c)
	a.tickAutoSave(c)
	a.syncMacMenu()
}

func (a *lab) renderWorkspace(c *ui.Context, width, height float32, pal palette) {
	ui.Row(c).Size(width, height).Children(func() {
		sidebar := a.projectSidebarWidth()
		if sidebar > 0 {
			a.renderProjectSidebar(c, sidebar, height, pal)
		}
		ui.Row(c).Size(width-sidebar, height).Shrink(0).Children(func() {
			a.renderDocumentWorkspace(c, width-sidebar, height, pal)
		})
		if sidebar > chromeWorkspaceInset {
			a.renderDivider(c, &a.projectDivider, sidebar-dividerWidth/2, height, pal)
		}
		if a.splitShown {
			a.renderDivider(c, &a.previewDivider, sidebar+a.editorWidth+dividerWidth/2, height, pal)
		}
		a.renderWorkspaceHints(c, width, height, pal)
		a.renderPreviewButtons(c, width, pal)
	})
}

func (a *lab) renderDocumentWorkspace(c *ui.Context, width, height float32, pal palette) {
	ui.Column(c).Size(a.editorWidth, height).Shrink(0).AlignItems(ui.Center).Clip().Children(func() {
		a.editorView(c, a.editorWidth, height, pal)
	})
	if paneWidth := width - a.editorWidth; paneWidth > dividerWidth {
		ui.Box(c).Size(dividerWidth, height).Shrink(0)
		paneWidth -= dividerWidth
		surface := ui.Box(c).Size(paneWidth, height).Shrink(0).Clip().Label(messages().PreviewTitle()).
			Focusable().FocusRing(false).Bind(&a.previewRef).Disabled(!a.splitShown).HandleInput(a.previewInput)
		a.preview.zoom = float32(a.zoomPercent) / 100
		a.preview.titleRightInset = c.TitleBar().Right
		a.preview.focused = a.previewFocused
		a.preview.splitResizing = a.splitResizing()
		a.preview.onTitleDoubleClick = a.toggleWindowMaximize
		a.preview.selectMode = a.setStageMode
		a.preview.canJumpExternal = a.canOpenProjectScript
		a.preview.render(c, surface, paneWidth, height, a.splitShown)
	}
}

// splitResizing reports frames where the editor width changes continuously:
// a window resize, a divider drag, or the split animating after a pane is shown or hidden.
func (a *lab) splitResizing() bool {
	return a.now.Before(a.windowResizeUntil) || a.sidebarMoving || a.projectDivider.dragging || a.previewDivider.dragging || a.split.Value != a.split.Target
}

func (a *lab) layoutSplit(c *ui.Context, width float32) {
	resized := a.windowWidth != width
	a.windowWidth = width
	reduced := a.reduceMotion(c) || a.previousFrame.IsZero()
	dt := a.frameDelta()
	a.sidebarMoving = false
	sidebarProject := a.visibleProjectSidebar()
	if sidebarProject != nil {
		slide := &sidebarProject.sidebarSlide
		before := slide.Value
		target := 0.
		if sidebarProject.sidebar {
			target = 1
		}
		moving := advanceSettingsSpring(slide, target, dt, motion.Layout, true, reduced)
		a.sidebarMoving = moving || before != slide.Value
		if a.sidebarMoving {
			c.AnimationFrame()
		}
	}
	sidebar := a.projectSidebarWidth()
	contentWidth := width - sidebar
	target, shown := a.editorSplitTarget(width, sidebar)
	if a.sidebarMoving {
		// All three widths use the sidebar's current progress. Interpolating
		// the endpoints also handles a preview that only fits at one end.
		fullSidebar := a.clampProjectWidth(a.projectWidth)
		closedEditor, _ := a.editorSplitTarget(width, 0)
		openEditor, _ := a.editorSplitTarget(width, fullSidebar)
		target = closedEditor + (openEditor-closedEditor)*float32(sidebarProject.sidebarSlide.Value)
		shown = contentWidth-target > dividerWidth
	}
	changed := a.splitShown != shown
	a.paper.splitWidthChanged = !resized && a.split.Target != float64(target)
	if changed && !shown && a.previewRef.Focused(c) {
		a.paperRef.Focus(c)
	}
	if changed {
		dt = min(dt, time.Second/60)
	}
	resized = resized && !changed && a.split.Value == a.split.Target
	if step(&a.split, float64(target), dt, motion.Layout, false,
		reduced || a.sidebarMoving || a.projectDivider.dragging || a.previewDivider.dragging || resized) {
		c.AnimationFrame()
	}
	a.editorWidth, a.splitShown = min(contentWidth, float32(a.split.Value)), shown
	if a.closingProjectSidebar != nil && a.closingProjectSidebar.sidebarSlide.Value == 0 {
		a.closingProjectSidebar = nil
	}
}

func (a *lab) editorSplitTarget(width, sidebar float32) (float32, bool) {
	contentWidth := width - sidebar
	threshold := previewThreshold
	if sidebar > 0 {
		threshold = editorMinimum + previewMinimum + dividerWidth
	}
	if contentWidth < threshold || a.previewClosed {
		return contentWidth, false
	}
	return min(contentWidth-previewMinimum-dividerWidth, max(editorMinimum, contentWidth*(1-a.previewFraction)-dividerWidth)), true
}

func modeButtonWidth(labelWidth float32) float32 {
	return max(52, labelWidth+2*modeButtonInset)
}

func (a *lab) modeSwitcherLayout(c *ui.Context, available float32) (total, gap float32, widths [5]float32) {
	labels := [5]string{
		messages().ViewWriting(),
		messages().ViewPerformance(),
		messages().CommandViewTranslation(),
		messages().ViewScript(),
		messages().ViewStructure(),
	}
	for i, label := range labels {
		widths[i] = modeButtonWidth(settingLabelWidth(c, label, modeLabelSize))
		total += widths[i]
	}
	// Four 1px dividers and eight gaps between the nine row children.
	gap = min(modeButtonGap, max(3, (available-total-4)/8))
	if room := max(0, available-4-8*gap); room < total {
		for i := range widths {
			widths[i] *= room / total
		}
		total = room
	}
	return total + 4 + 8*gap, gap, widths
}

func (a *lab) editorView(c *ui.Context, width, height float32, pal palette) {
	contentWidth := manuscriptWidthFor(width, a.doc.Editor.Mode, a.files.state.Settings.PaperWidth)
	top := ui.Box(c).Width(width).Height(toolbarHeight).Shrink(0)
	top.Children(func() {
		bar := c.TitleBar()
		right := max(0, bar.Right-(a.windowWidth-a.projectSidebarWidth()-width))
		left := float32(0)
		if bar.Left > 0 {
			left = max(0, bar.Left+12-a.projectSidebarWidth())
		}
		if ui.Box(c).Absolute().Top(0).Left(left).Size(max(0, width-left-right), toolbarHeight).DragWindow().WindowDoubleClicked() {
			a.toggleWindowMaximize()
		}
		available := max(0, width-left-right)
		switcherWidth, gap, buttonWidths := a.modeSwitcherLayout(c, available)
		switcherX := left + max(0, (available-switcherWidth)/2)
		a.renderFileName(c, left, switcherX, pal)
		ui.Row(c).Absolute().Left(switcherX).Top(modeButtonY).
			Size(switcherWidth, modeButtonHeight).AlignItems(ui.Center).Justify(ui.Center).Gap(gap).Children(func() {
			a.modeButton(c, messages().ViewWriting(), ktory.Writing, 0, buttonWidths[0], pal.text)
			ui.Box(c).Size(1, 13).Background(pal.rule)
			a.modeButton(c, messages().ViewPerformance(), ktory.Performance, 1, buttonWidths[1], pal.text)
			ui.Box(c).Size(1, 13).Background(pal.rule)
			a.modeButton(c, messages().CommandViewTranslation(), ktory.TranslationMode, 2, buttonWidths[2], pal.text)
			ui.Box(c).Size(1, 13).Background(pal.rule)
			a.modeButton(c, messages().ViewScript(), ktory.ScriptMode, 3, buttonWidths[3], pal.text)
			ui.Box(c).Size(1, 14).Background(pal.text.Alpha(.12))
			a.modeButton(c, messages().ViewStructure(), structureMode, 4, buttonWidths[4], pal.text)
		})
	})

	bars := a.renderEditorBars(c, width, pal)
	viewportHeight := max(0, height-toolbarHeight-bars-statusHeight)
	if a.structure.active {
		a.renderStructureView(c, width, viewportHeight, pal)
	} else {
		a.renderManuscript(c, width, viewportHeight, toolbarHeight+bars, pal)
	}
	a.renderManuscriptStatus(c, contentWidth, pal)
}

func (a *lab) renderManuscript(c *ui.Context, width, viewportHeight, top float32, pal palette) {
	surface := ui.Box(c).Key("manuscript-surface").Size(width, viewportHeight).Shrink(0).Clip().
		Role(ui.RoleTextField).Label(messages().EditorManuscript()).
		HandleTextInput(&a.client).HandleInput(a.input).ObserveInput(a.observeInput).AutoFocus().FocusRing(false).Bind(&a.paperRef)
	active := (surface.Focused() || a.previousFrame.IsZero()) && c.WindowActive() && !c.WindowHidden()
	if !active || a.menu.open || a.files.confirm != nil {
		a.doc.Editor.CancelDeletionConfirmation()
	}
	navigating := c.WindowActive() && a.menu.open && (a.menu.chrome == chromeEdit || a.menu.chrome == chromeHelp) && a.pendingOption()
	if !active && a.paper.focused && a.client.marked == nil && !navigating && !a.applicationOverlayOpen() {
		a.doc.Editor.FinishWritingInput()
	}
	a.paper.zoom, a.paper.search = float32(a.zoomPercent)/100, &a.search
	a.paper.projectSymbols, a.paper.projectPath = a.project.symbols, a.doc.Path
	a.paper.projectLinks, a.paper.projectRevision = a.diagnostics.projectLinks, a.diagnostics.revision
	a.paper.invalidSections = a.diagnostics.invalidSections
	a.paper.errorLine = -1
	if a.doc.Editor.Mode == ktory.ScriptMode && a.preview.errorBar.active {
		a.paper.errorLine = a.preview.errorBar.issue.Line - 1
	}
	a.paper.viewportTop = top
	a.paper.topMoving = a.chrome.translationHeight.Value != a.chrome.translationHeight.Target
	a.paper.splitResizing = a.splitResizing()
	a.paper.settings = a.files.state.Settings
	target := a.previewTarget()
	target.follow = a.paper.settings.FollowPreview && a.splitShown && a.preview.active && !a.preview.errorBar.active &&
		!a.dragging && a.client.marked == nil && a.doc.Editor.TextEquals(a.preview.appliedRequest.Text) &&
		(!a.preview.waiting || a.paper.previewMarker.followed.Block != 0)
	a.paper.render(c, width, viewportHeight, a.doc.Editor, a.focus, a.typewriter, active, a.client.preedit(), target)
	a.paper.revealSearch(c)
	if a.staging.Phase != stagingux.Closed {
		if !active || a.staging.editor != a.doc.Editor || !a.doc.Editor.TextEquals(a.staging.text) {
			a.closeStaging(false)
		} else if a.staging.pending && a.client.marked == nil {
			a.refreshStaging(c.Now())
		}
	}
	if remaining := a.paper.problemUntil.Sub(a.now); remaining > 0 {
		switch {
		case a.reduceMotion(c):
			a.paper.problemAlpha.Snap(1)
			c.After(remaining)
		case remaining > motion.Layout:
			c.After(remaining - motion.Layout)
		case advanceSettingsSpring(&a.paper.problemAlpha, 0, a.frameDelta(), motion.Selection, true, false):
			c.AnimationFrame()
		}
	} else {
		a.paper.problemAlpha.Snap(0)
	}
	surface.Draw(a.paper.draw).DrawOver(a.drawManuscriptOverlay)
	a.renderFirstLineHint(c, surface, active, pal)
	x, y, over := surface.PointerPosition()
	pointer, hit := a.paperPointer(x, y, over, c.Modifiers())
	if pointer != ui.CursorText {
		surface.Cursor(pointer)
	}
	a.chrome.paperHover, a.chrome.paperHoverY = hit, y
	transfer := 0
	if hit.transfer {
		transfer = hit.row.id
	}
	if a.paper.updateTransferHover(transfer, a.frameDelta()) {
		c.AnimationFrame()
	}
}

func (a *lab) renderFirstLineHint(c *ui.Context, surface ui.Element, active bool, pal palette) {
	e := a.doc.Editor
	if !active || e.Mode != ktory.Writing || !e.TextEmpty() || e.SpeakerTyping || a.client.marked != nil ||
		a.search.open || a.menu.open || a.applicationOverlayOpen() {
		return
	}
	row := a.paper.byID[e.Cursor.Block]
	if row == nil {
		return
	}
	var hint string
	switch e.Cursor.Field {
	case ktory.SpeakerField:
		hint = messages().PaperFirstSpeaker()
	case ktory.BodyField:
		hint = messages().PaperFirstLine()
	default:
		return
	}
	surface.Children(func() {
		ui.Text(c, hint).Absolute().Left(row.body + row.shiftX()).Top(row.y - a.paper.scrollY() + row.height + 4).
			Width(max(0, row.right-row.body)).FontSize(12).TextColor(pal.speaker).IgnoreInput(true)
	})
}

func (a *lab) renderManuscriptStatus(c *ui.Context, contentWidth float32, pal palette) {
	ui.Row(c).Key("manuscript-status").Width(contentWidth).Height(statusHeight).Shrink(0).AlignItems(ui.Center).Justify(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.rule).Children(func() {
		editor := a.doc.Editor
		count := a.currentManuscriptCounts().words
		var status string
		if block, ok := editor.CursorBlock(); ok && block.Line.Section != "" {
			status = block.Line.Section + " · "
		}
		if !a.chrome.nameVisible {
			status = a.fileName() + " · " + status
			if a.doc.Dirty() {
				status = "● " + status
			}
		}
		if status != "" {
			ui.Text(c, status).FontSize(12).TextColor(pal.text.Alpha(.56)).MinWidth(0).MaxLines(1)
		}
		words := ui.ButtonBase(c).Key("statistics-status").Label(count).KeepFocus().Height(statusHeight).Shrink(0).
			Cursor(ui.CursorPointer).OnClick(func() { a.openSettingsPage("statistics", "") })
		words.Children(func() {
			label := ui.Text(c, count).FontSize(12).TextColor(pal.text.Alpha(.56))
			if words.Hovered() {
				label.Underline()
			}
		})
		errors, warnings, _ := a.problems.counts()
		if count := errors + warnings; count > 0 {
			label := messages().ProblemStatus(count)
			ink := pal.speaker
			if errors > 0 {
				ink = errorInk(pal.dark)
			}
			ui.ButtonBase(c).Key("problems-status").Label(label).KeepFocus().Height(statusHeight).Shrink(0).
				Children(func() { ui.Text(c, " · "+label).FontSize(12).TextColor(ink) }).OnClick(a.openProblems)
		}
	})
}

func (a *lab) toggleWindowMaximize() {
	if a.window != nil {
		a.window.ToggleMaximize()
	}
}

func (a *lab) modeButton(c *ui.Context, label string, mode ktory.Mode, index int, buttonWidth float32, color ui.Color) {
	b := ui.ButtonBase(c).Label(label).KeepFocus().Size(buttonWidth, modeButtonHeight).Radius(6).
		Row().AlignItems(ui.Center).Justify(ui.Center)
	if b.Clicked() {
		a.setMode(mode)
	}
	target, period := 0.0, motion.Control
	if a.viewMode() == mode {
		target = 1
	} else if b.Pressed() {
		target, period = .85, motion.Press
	} else if b.Hovered() {
		target, period = .55, motion.Press
	}
	m := &a.switcher[index]
	if a.reduceMotion(c) {
		m.Snap(target)
	} else {
		m.Target = target
		if m.Step(a.frameDelta(), period, true) {
			c.AnimationFrame()
		}
	}
	if m.Value > 0 {
		b.Background(color.Alpha(float32(m.Value) * .10))
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(modeLabelSize).TextColor(color.Alpha(.62 + .38*float32(m.Value))).
			MinWidth(0).SingleLine().Ellipsis("…")
	})
}

func (a *lab) currentCell() (ktory.Cell, bool) {
	editor := a.doc.Editor
	if block, ok := editor.CursorBlock(); ok {
		return block.Cell(editor.Cursor.Field)
	}
	return ktory.Cell{}, false
}
