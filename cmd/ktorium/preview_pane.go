package main

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/locale"
	"ktorium/internal/stage"
	"ktorium/motion"
)

const (
	previewBarHeight float32 = 36
	previewSide      float32 = 28
	previewMaxWidth  float32 = 520
	previewSpacing   float32 = 18
)

type previewAction struct {
	stageControl                  string
	locale, secondaryLocale       string
	followScript, changeSecondary bool
	toggleCondition               string
	setUnknownDefault             bool
	unknownDefault                bool
	resetConditions               bool
	menu                          previewMenu
	choiceLine                    int
	advance, stepBack, activate   bool
	automatic                     bool
	toggleError                   bool
	copyError                     bool
	jumpError                     bool
	retryError                    bool
}

type previewText struct {
	layout *ui.TextLayout
	box    ui.Rect
}

type previewOption struct {
	previewText
	secondary previewText
	badge     previewBadge
	hover     motion.Spring
}

type previewRow struct {
	item                  coreItem
	name, line, secondary previewText
	loopCaption           previewText
	badge                 previewBadge
	options               []previewOption
	y, height             float32
	width                 float32
	unwrappedWidth        float32
	unwrappedLTR          bool
	zoom                  float32
	secondaryLocale       string
	markUntranslated      bool
	opacity, rise, dim    motion.Spring
}

type previewPane struct {
	scriptLanguage             string
	settings                   *programSettings
	speakers                   []ktory.Speaker // declarations paired with the last successful reply
	modeX                      float32
	readingStart               int
	readingStartKnown          bool
	lastReply                  *coreReply
	stageReply                 *coreReply
	stageTarget                stageTarget
	backgroundAt               time.Time
	cgAt, stageUntil           time.Time
	endingAt                   time.Time
	playBackground             bool
	stage                      *stageView
	selectMode                 func(bool)
	request, appliedRequest    coreRequest
	waiting, requested         bool
	rows, leaving              []*previewRow
	pending                    *previewRow
	current                    int
	locale                     string
	secondaryLocale            *string
	languages                  []string
	conditions                 []string
	ended, limitHit            bool
	errorBar                   previewErrorBar
	canJumpExternal            func(string) bool
	errorSource                string
	historyDim                 motion.Spring
	lastFrame, wheelUntil      time.Time
	scroll                     motion.Viewport
	wheel                      motion.Wheel
	edge                       motion.Spring
	limit                      float64
	manual, reduced            bool
	markUntranslated           bool
	focused, hintFocused       bool
	active                     bool
	splitResizing              bool
	historyWidthPending        bool
	reflow, transition         bool
	pointerDown                previewAction
	palette                    palette
	width, height              float32
	left, columnWidth          float32
	zoom, lastZoom             float32
	titleRightInset, lastInset float32
	onTitleDoubleClick         func()
	historyY, historyBottom    float32
	title                      previewText
	toolbar                    previewToolbar
	hint, footer               previewText
	choiceFill                 float32
	stageCatalog               stage.Catalog
}

func (p *previewPane) follow(request coreRequest) {
	before := p.request
	conditionsChanged := !maps.Equal(before.Variables, request.Variables) ||
		!sameOptionalBool(before.UnknownConditionMode, request.UnknownConditionMode)
	if p.stage != nil && (!sameOptionalString(before.Locale, request.Locale) || !sameOptionalString(before.SecondaryLocale, request.SecondaryLocale) || conditionsChanged) {
		p.stage.baseline = stageBaseline{}
		p.stage.stopTyping()
	}
	section := previewSection(before.EntryBlock)
	if section != previewSection(request.EntryBlock) ||
		before.TargetLine != request.TargetLine ||
		!slices.Equal(before.ChoicePath, request.ChoicePath) ||
		before.ExtraSteps != request.ExtraSteps ||
		conditionsChanged {
		p.manual = false
		p.wheel.Reset()
		p.edge.Snap(0)
		if request.ExtraSteps == 0 && (before.ExtraSteps > 0 || len(before.ChoicePath) > 0) {
			p.pending = nil
			if p.stage != nil {
				p.stage.choice = nil
			}
		}
	}
	p.reflow = p.reflow || section != previewSection(request.EntryBlock) ||
		!sameOptionalString(before.Locale, request.Locale) || !sameOptionalString(before.SecondaryLocale, request.SecondaryLocale) ||
		conditionsChanged
	p.request, p.waiting, p.requested = request, true, true
}

func previewSection(entry *string) string {
	if entry != nil {
		return *entry
	}
	return ""
}

func (p *previewPane) apply(reply coreReply) {
	p.waiting = false
	p.transition = true
	if !reply.OK {
		issue := coreError{}
		if reply.Error != nil {
			issue = *reply.Error
		}
		p.errorSource = p.request.Text
		p.showError(issue)
		return
	}
	p.errorBar.dismiss()
	p.errorSource = ""
	// The loop lookahead is present both when the last requested step landed
	// on dialogue and when the reader explicitly continued to the choice.
	// Count from the cursor result, before any extra steps were requested.
	steps := p.request.ExtraSteps
	if p.active && (p.lastReply == nil || !samePreviewTarget(p.appliedRequest, p.request) ||
		p.appliedRequest.ExtraSteps != steps ||
		stageBeatAt(p.lastReply, p.lastReply.CurrentIndex) != stageBeatAt(&reply, reply.CurrentIndex)) {
		p.clearStageTransitions()
		p.playBackground = true
	}
	if steps == 0 {
		p.readingStart, p.readingStartKnown = reply.CurrentIndex, true
	} else if p.appliedRequest.Text != p.request.Text || p.appliedRequest.TargetLine != p.request.TargetLine ||
		!sameOptionalString(p.appliedRequest.EntryBlock, p.request.EntryBlock) {
		p.readingStartKnown = false
	}
	p.lastReply = &reply
	p.appliedRequest = p.request
	p.current = reply.CurrentIndex
	items := reply.Items
	lookahead := p.current >= 0 && p.current+2 == len(items) && items[p.current+1].Loop && items[p.current+1].Pending
	if lookahead && (steps == 0 || p.readingStartKnown && steps <= p.current-p.readingStart) {
		items = items[:p.current+1]
	} else if steps > 0 && len(items) > 0 && reply.StopLine == nil {
		p.current = len(items) - 1
	}
	p.ended, p.limitHit = reply.Ended, reply.StepLimitHit
	p.locale, p.secondaryLocale, p.conditions = reply.Locale, reply.SecondaryLocale, reply.Conditions
	p.languages = slices.DeleteFunc(slices.Clone(reply.Languages), locale.LegacyChinese)
	p.reflow = true

	common := 0
	for common < min(len(p.rows), len(items)) && sameCoreItem(p.rows[common].item, items[common]) {
		common++
	}
	if p.stage == nil {
		p.leaving = append(p.leaving, p.rows[common:]...)
	} else {
		p.leaving = nil
	}
	clear(p.rows[common:])
	p.rows = p.rows[:common]
	for _, item := range items[common:] {
		row := &previewRow{item: item}
		row.rise.Snap(float64(8 * p.contentZoom()))
		row.dim.Snap(1)
		if len(p.rows) < p.current {
			row.dim.Snap(.55)
		}
		p.rows = append(p.rows, row)
	}
	p.pending = nil
	for _, row := range p.rows {
		if row.item.Kind == "choice" && row.item.Pending {
			p.pending = row
		}
	}
}

func (p *previewPane) stageState() stageTarget {
	if p.stageReply != p.lastReply {
		p.stageReply = p.lastReply
		p.stageTarget = stageTarget{}
		if p.lastReply != nil {
			p.stageTarget = stage.ReduceWithCatalog(p.lastReply, p.lastReply.CurrentIndex, p.stageCatalog)
		}
	}
	return p.stageTarget
}

func (p *previewPane) clearStageTransitions() {
	p.backgroundAt, p.cgAt, p.stageUntil = time.Time{}, time.Time{}, time.Time{}
	p.playBackground = false
}

func (p *previewPane) updateBackground(now time.Time) {
	if !p.active {
		p.clearStageTransitions()
		return
	}
	if p.reduced {
		p.backgroundAt, p.cgAt = time.Time{}, time.Time{}
		if p.stageUntil.After(now) {
			p.stageUntil = now
		}
	}
	if p.playBackground && !p.waiting && !p.errorBar.active && p.lastReply != nil {
		p.playBackground = false
		target := p.stageState()
		if target.DirectiveSeconds > 0 {
			p.stageUntil = now
			if !p.reduced {
				p.stageUntil = now.Add(time.Duration(target.DirectiveSeconds * float64(time.Second)))
			}
		}
		if !p.reduced {
			if target.BackgroundChange && target.BackgroundSeconds > 0 {
				p.backgroundAt = now
			}
			if target.CGChange && target.CGSeconds > 0 {
				p.cgAt = now
			}
		}
	}
}

func (p *previewPane) updateEnding(now time.Time) bool {
	if !p.ended {
		p.endingAt = time.Time{}
		return false
	}
	if !p.active || p.reduced {
		p.endingAt = now.Add(-stageEndingDuration)
	} else if p.endingAt.IsZero() {
		p.endingAt = now
	}
	return now.Sub(p.endingAt) < stageEndingDuration
}

func (p *previewPane) showError(issue coreError) {
	if p.stage != nil {
		p.stage.stopTyping()
	}
	p.waiting = false
	p.reflow, p.transition = true, true
	p.errorBar.set(issue)
}

func (p *previewPane) canAdvance() bool {
	return !p.waiting && p.showHint()
}

func (p *previewPane) showHint() bool {
	return !p.errorBar.active && !p.ended && !p.limitHit && p.pending == nil &&
		(p.current >= 0 && p.current < len(p.rows) || p.lastReply != nil && (p.lastReply.StopLine != nil || p.stage != nil))
}

func (p *previewPane) contentZoom() float32 {
	if p.zoom <= 0 {
		return 1
	}
	return p.zoom
}

func newPreviewText(value string, font ui.Font, width, x, y float32) previewText {
	return positionPreviewText(ui.ShapeText(value, font, width), x, y)
}

func newPreviewProse(value string, font ui.Font, width, x, y float32) previewText {
	gaps := autospaceOffsets(nil, value, 0)
	if len(gaps) == 0 {
		return newPreviewText(value, font, width, x, y)
	}
	return positionPreviewText(shapeProse([]ui.Span{{Text: value}}, font, width, ui.Start, gaps), x, y)
}

func positionPreviewText(layout *ui.TextLayout, x, y float32) previewText {
	w, h := layout.Size()
	return previewText{layout: layout, box: ui.Rect{X: x, Y: y, W: w, H: h}}
}

func previewSingleLine(value string, font ui.Font, width, x, y float32) previewText {
	return fitPreviewLine(newPreviewText, value, font, width, x, y)
}

func fitPreviewLine(shape func(string, ui.Font, float32, float32, float32) previewText, value string, font ui.Font, width, x, y float32) previewText {
	value = strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' {
			return ' '
		}
		return r
	}, value)
	runes := []rune(value)
	text := shape(value, font, 0, x, y)
	if text.box.W <= width {
		return text
	}
	if shape("…", font, 0, 0, 0).box.W > width {
		return previewText{}
	}
	// Trim the label to fit on one row.
	lo, hi := 0, len(runes)
	for lo < hi {
		mid := (lo + hi) / 2
		if shape(string(runes[:mid])+"…", font, 0, x, y).box.W <= width {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return shape(string(runes[:max(0, lo-1)])+"…", font, 0, x, y)
}

func (p *previewPane) layoutRow(row *previewRow, font ui.Font) {
	secondaryLocale := ""
	if p.secondaryLocale != nil {
		secondaryLocale = *p.secondaryLocale
	}
	zoom := p.contentZoom()
	mark := p.settings.showUntranslated()
	if row.secondaryLocale == secondaryLocale && row.zoom == zoom && row.markUntranslated == mark &&
		(row.width == p.columnWidth || row.unwrappedLTR && row.unwrappedWidth <= p.columnWidth) {
		row.width = p.columnWidth
		return
	}
	row.width, row.secondaryLocale = p.columnWidth, secondaryLocale
	row.zoom = zoom
	row.markUntranslated = mark
	secondaryFont := scriptFont(secondaryLocale)
	if row.item.Kind == "choice" {
		secondaryFont = italic(styled(secondaryFont, 13*zoom, 13*1.7*zoom, 400))
		if row.options == nil {
			row.options = make([]previewOption, len(row.item.Options))
		}
		width := max(1, p.columnWidth-42*zoom)
		y := 12 * zoom
		if row.item.Loop {
			limit := 0
			if row.item.LoopLimit != nil {
				limit = *row.item.LoopLimit
			}
			row.loopCaption = previewSingleLine(choiceLoopLabel(limit), interfaceFont(12*zoom, 16*zoom, 400), width, 0, 4*zoom)
			row.loopCaption.box.X = p.columnWidth - 14*zoom - row.loopCaption.box.W
			y = 24 * zoom
		}
		for i, option := range row.item.Options {
			if i != 0 {
				y += 6 * zoom
			}
			label := &row.options[i]
			optionFont := font
			untranslated := mark && untranslatedLocale(option.ActualLocale, option.RequestedLocale)
			if option.ActualLocale != "" {
				optionFont = scriptFont(option.ActualLocale)
			}
			label.previewText, label.badge = previewTextWithBadge(option.Text, italic(styled(optionFont, 15*zoom, 24*zoom, 400)),
				width, 28*zoom, y, zoom, untranslated)
			y += label.box.H
			if option.SecondaryText != nil {
				font := secondaryFont
				if option.SecondaryLocale != "" {
					font = italic(styled(scriptFont(option.SecondaryLocale), 13*zoom, 13*1.7*zoom, 400))
				}
				label.secondary = newPreviewProse(*option.SecondaryText, font, width, 28*zoom, y)
				y += label.secondary.box.H
			}
		}
		row.height = y + 12*zoom
		return
	}
	y := float32(0)
	if row.item.SpeakerName != nil && *row.item.SpeakerName != "" {
		nameFont := scriptFont(row.item.SpeakerLocale)
		row.name = newPreviewText(*row.item.SpeakerName, styled(nameFont, 13*zoom, 18*zoom, 500), p.columnWidth, 0, 0)
		y = row.name.box.H
	}
	untranslated := mark && untranslatedLocale(row.item.ActualLocale, row.item.RequestedLocale)
	if row.item.ActualLocale != "" {
		font = scriptFont(row.item.ActualLocale)
	}
	row.line, row.badge = previewTextWithBadge(row.item.Text, styled(font, 17*zoom, 17*1.8*zoom, 400),
		p.columnWidth, 0, y, zoom, untranslated)
	row.height = y + row.line.box.H
	if row.item.SecondaryText != nil {
		if row.item.SecondaryLocale != "" {
			secondaryFont = scriptFont(row.item.SecondaryLocale)
		}
		row.secondary = newPreviewProse(*row.item.SecondaryText, styled(secondaryFont, 14*zoom, 14*1.7*zoom, 400), p.columnWidth, 0, row.height)
		row.height += row.secondary.box.H
	}
	// Left-aligned history text that fits on a line keeps its geometry as
	// the column resizes. Keep the usual layout path for badges and choices.
	row.unwrappedLTR = !untranslated
	row.unwrappedWidth = 0
	if row.unwrappedLTR {
		for _, text := range [...]previewText{row.name, row.line, row.secondary} {
			if text.layout == nil {
				continue
			}
			lines := text.layout.Lines()
			if len(lines) != 1 || lines[0].RTL || text.box.W > p.columnWidth {
				row.unwrappedLTR = false
				break
			}
			row.unwrappedWidth = max(row.unwrappedWidth, text.box.W)
		}
	}
}

func (p *previewPane) layoutHistory(deferWidth bool) {
	p.hint, p.footer = previewText{}, previewText{}
	// Only each item's actual language describes the text on screen.
	font := scriptFont("")
	zoom := p.contentZoom()
	p.historyWidthPending = false
	if deferWidth {
		// The reading row stays at the reading anchor. Lay out enough
		// neighbours on both sides to cover the viewport, regardless of
		// the as yet unknown heights of distant history.
		p.layoutRow(p.rows[0], font)
		p.layoutRow(p.rows[p.current], font)
		margin := 2 * previewSpacing * zoom
		above := max(0, .6*p.historyBottom-p.historyY) + margin
		below := .4*p.historyBottom + margin
		for i, y := p.current-1, float32(0); i >= 0 && y < above; i-- {
			row := p.rows[i]
			p.layoutRow(row, font)
			y += row.height + previewSpacing*zoom
		}
		for i, y := p.current+1, float32(0); i < len(p.rows) && y < below; i++ {
			row := p.rows[i]
			p.layoutRow(row, font)
			y += row.height + previewSpacing*zoom
		}
		// Finish distant history in small slices after the size settles.
		// Until then, the reader's visible text and choices have their
		// exact new wrapping; only the distant scroll extent is provisional.
		deadline := time.Now().Add(paperWidthBudget)
		for _, row := range p.rows {
			if row.width != p.columnWidth {
				if !p.splitResizing && time.Now().Before(deadline) {
					p.layoutRow(row, font)
				} else {
					p.historyWidthPending = true
				}
			}
		}
	} else {
		for _, row := range p.rows {
			p.layoutRow(row, font)
		}
	}
	y := float32(0)
	if len(p.rows) != 0 {
		// Reserve space for the first row to reach the reading position.
		y = max(0, p.historyBottom*.6-p.historyY-p.rows[0].height/2)
	}
	labelFont := interfaceFont(12*zoom, 16*zoom, 400)
	for i, row := range p.rows {
		row.y = y
		y += row.height
		if i == p.current && (p.showHint() || p.pending != nil && !p.errorBar.active) {
			hint := messages().PreviewClickContinue()
			switch {
			case p.pending != nil:
				hint = messages().PreviewChooseOption()
			case p.focused:
				hint = messages().PreviewContinueHint()
			}
			p.hint = newPreviewText(hint, labelFont, p.columnWidth, p.left, y+5*zoom)
			y += 5*zoom + p.hint.box.H
		}
		y += previewSpacing * zoom
	}
	if p.ended || p.limitHit {
		label := messages().PreviewEnd()
		if p.limitHit {
			label = messages().PreviewStepLimit()
		}
		p.footer = newPreviewText(label, labelFont, p.columnWidth, 0, y+8*zoom)
		p.footer.box.X = p.left + (p.columnWidth-p.footer.box.W)/2
		y = p.footer.box.Y + p.footer.box.H + previewSpacing*zoom
	}
	p.limit = max(0, float64(p.historyY+y-p.historyBottom))
	if len(p.rows) != 0 {
		last := p.rows[len(p.rows)-1]
		p.limit = max(p.limit, p.offsetFor(last))
	}
}

func (p *previewPane) offsetFor(row *previewRow) float64 {
	return float64(p.historyY + row.y + row.height/2 - p.historyBottom*.6)
}

func (p *previewPane) render(c *ui.Context, surface ui.Element, width, height float32, interactive bool) {
	now := c.Now()
	dt := animationDelta(now, p.lastFrame)
	if p.lastFrame.IsZero() {
		p.historyDim.Snap(1)
		dt = 0
	}
	p.lastFrame = now
	motionChoice := ""
	if p.settings != nil {
		motionChoice = p.settings.ReduceMotion
	}
	p.reduced = reduceMotion(c, motionChoice)
	p.updateBackground(now)
	endingMoving := p.updateEnding(now)
	dark := c.Theme().Dark
	p.palette = colors(dark)
	p.choiceFill = .04
	if dark {
		p.choiceFill = .05
	}
	zoom := p.contentZoom()
	oldColumn, requested := p.columnWidth, p.reflow
	canJump := p.errorBar.active && p.errorBar.canJumpIssue(p.canJumpExternal)
	reflow := p.reflow || width != p.width || height != p.height || p.lastInset != p.titleRightInset ||
		p.errorBar.active && p.errorBar.canJump != canJump
	if reflow {
		p.width, p.height = width, height
		p.lastInset = p.titleRightInset
		p.columnWidth = max(1, width-2*previewSide)
		if p.stage == nil {
			p.columnWidth = min(previewMaxWidth, p.columnWidth)
		}
		p.left = (width - p.columnWidth) / 2
		p.layoutToolbar()
		if p.errorBar.active {
			p.errorBar.layout(p.left, p.columnWidth, canJump)
		}
		p.reflow = false
	}
	if p.transition {
		dt = min(dt, time.Second/60)
		p.transition = false
	}
	toolbarHeight := p.toolbar.height.Value
	moving := p.animateToolbarLayout(dt)
	moving = p.errorBar.animate(c, height, dt, p.reduced) || moving
	mark := p.settings.showUntranslated()
	// Only pure geometry changes in auto-follow can defer history. A
	// reply, changed text settings or manual navigation needs a complete
	// layout immediately.
	deferWidth := !requested && p.lastZoom == zoom && p.markUntranslated == mark &&
		!p.manual && !p.waiting && !p.errorBar.active && !p.wheel.Active() && p.edge.Value == 0 &&
		p.current >= 0 && p.current < len(p.rows) &&
		(p.historyWidthPending || p.splitResizing && oldColumn != p.columnWidth)
	historyWidthFrame := false
	if bottom := p.errorBar.rect(width, height).Y; bottom != p.historyBottom || reflow ||
		p.lastZoom != zoom || p.hintFocused != p.focused || p.markUntranslated != mark || toolbarHeight != p.toolbar.height.Value ||
		p.historyWidthPending && (!p.splitResizing || !deferWidth) {
		p.historyBottom = bottom
		p.lastZoom, p.hintFocused = zoom, p.focused
		p.markUntranslated = mark
		if p.stage == nil {
			p.layoutHistory(deferWidth)
			if p.historyWidthPending && !p.splitResizing {
				c.After(time.Second / 60)
			}
			historyWidthFrame = deferWidth
		} else {
			p.historyWidthPending = false
		}
	}
	if p.stage == nil {
		moving = p.animateRows(dt) || moving
		moving = p.animateScroll(c, now, dt, historyWidthFrame) || moving
	}
	x, y, over := surface.PointerPosition()
	over = over && interactive
	if p.stage != nil {
		moving = p.stage.update(c, p, x, y, over, dt) || endingMoving || moving
		moving = p.stage.animateOptions(p, dt) || moving
		if over && (p.stage.action(p, x, y) != (previewAction{}) || p.toolbarAction(x, y) != (previewAction{})) {
			surface.Cursor(ui.CursorPointer)
		}
	} else {
		hovered := 0
		if over {
			hovered = p.choiceAt(x, y)
			if hovered != 0 || p.toolbarAction(x, y) != (previewAction{}) {
				surface.Cursor(ui.CursorPointer)
			}
		}
		moving = p.animateChoiceHover(dt, hovered) || moving
	}
	moving = p.animateToolbar(dt, x, y, over) || moving
	if moving {
		c.AnimationFrame()
	}
	if interactive {
		surface.Children(func() {
			// Toolbar presses keep the current focus. History presses still focus the pane.
			ui.Box(c).Key("preview-toolbar").Absolute().Top(0).Left(0).Size(width, p.historyY).Role(ui.RoleNone).KeepFocus()
			dragHandle := func(id string, x, width float32) {
				handle := ui.Box(c).Key(id).Absolute().Top(0).Left(x).Size(width, previewBarHeight).
					Role(ui.RoleNone).KeepFocus().DragWindow()
				if p.onTitleDoubleClick != nil && handle.WindowDoubleClicked() {
					p.onTitleDoubleClick()
				}
			}
			dragLimit := max(0, width-p.titleRightInset)
			titleStart, titleEnd := min(p.left, dragLimit), p.title.box.X+p.title.box.W
			dragHandle("preview-drag-left", 0, titleStart)
			if titleEnd < dragLimit {
				dragHandle("preview-drag-right", titleEnd, dragLimit-titleEnd)
			}
			p.modeControls(c, dt)
		})
	}
	if p.stage != nil {
		p.stage.assets.trim()
	}
	surface.Draw(p.draw)
}

func (p *previewPane) animateRows(dt time.Duration) bool {
	dim := 1.0
	if p.errorBar.active {
		dim = .4
	}
	moving := step(&p.historyDim, dim, dt, motion.Control, true, p.reduced)
	for i, row := range p.rows {
		dim = 1
		if i < p.current {
			dim = .55
		}
		moving = step(&row.dim, dim, dt, motion.Control, true, p.reduced) || moving
		moving = stepVisibility(&row.opacity, true, dt, p.reduced) || moving
		moving = step(&row.rise, 0, dt, motion.Layout, false, p.reduced) || moving
	}
	keep := p.leaving[:0]
	for _, row := range p.leaving {
		if step(&row.opacity, 0, dt, motion.Control, true, p.reduced) {
			keep = append(keep, row)
			moving = true
		}
	}
	clear(p.leaving[len(keep):])
	p.leaving = keep
	return moving
}

func (p *previewPane) animateChoiceHover(dt time.Duration, hovered int) bool {
	if p.pending == nil {
		return false
	}
	moving := false
	for i := range p.pending.options {
		target, period := 0.0, motion.Control
		option := p.pending.item.Options[i]
		if option.CanSelect && hovered != 0 && option.LineNumber == hovered {
			target, period = 1, motion.Press
		}
		hover, elapsed := &p.pending.options[i].hover, dt
		if target != hover.Target {
			elapsed = min(elapsed, time.Second/60)
		}
		moving = step(hover, target, elapsed, period, true, p.reduced) || moving
	}
	return moving
}

func (p *previewPane) animateScroll(c *ui.Context, now time.Time, dt time.Duration, historyWidthFrame bool) bool {
	if !p.waiting && !p.manual && p.current >= 0 && p.current < len(p.rows) {
		target := min(p.limit, max(0, p.offsetFor(p.rows[p.current])))
		if p.reduced || p.splitResizing || historyWidthFrame {
			p.scroll.Snap(target)
		} else {
			p.scroll.Retarget(target)
		}
	}
	if p.reduced {
		p.edge.Snap(0)
		if p.wheel.Active() {
			p.scrollBy(p.wheel.Finish(), false)
		}
	}
	if p.wheel.Active() {
		p.scrollBy(p.wheel.Step(dt), true)
	}
	if p.reduced && p.scroll.Active() {
		p.scroll.Step(motion.ViewportLimit)
	}
	moving := p.scroll.Step(dt) || p.wheel.Active()
	if p.scroll.Value < 0 || p.scroll.Value > p.limit {
		p.scroll.Snap(min(p.limit, max(0, p.scroll.Value)))
	}
	if p.edge.Value != 0 && !p.wheel.Active() {
		switch {
		case now.Before(p.wheelUntil):
			c.After(p.wheelUntil.Sub(now))
		default:
			moving = step(&p.edge, 0, dt, motion.EdgeReturn, false, false) || moving
		}
	}
	return moving
}

func (p *previewPane) scrollBy(delta float64, wheel bool) {
	band := motion.Band(float64(max(0, p.historyBottom-p.historyY)))
	if edge := p.edge.Value; edge*delta < 0 {
		pulled := motion.Pull(edge, delta, band, wheel)
		p.edge.Snap(pulled)
		delta -= pulled - edge
	}
	want := p.scroll.Value + delta
	value := min(p.limit, max(0, want))
	p.scroll.Snap(value)
	if !p.reduced && want != value {
		p.edge.Snap(motion.Pull(p.edge.Value, want-value, band, wheel))
	}
}

func (p *previewPane) scrollY() float32 {
	return float32(p.scroll.Value + p.edge.Value)
}

func (p *previewPane) draw(out *ui.Painter, viewport ui.Rect) {
	background := ui.Hex("#EFEBE3")
	if p.palette.dark {
		background = ui.Hex("#171614")
	}
	out.Fill(viewport, background, 0)
	out.Clip(viewport, 0, func() {
		paintPreviewText(out, p.title, viewport.X, viewport.Y, p.palette.speaker)
		if p.historyY > previewBarHeight {
			out.Clip(ui.Rect{X: viewport.X, Y: viewport.Y + previewBarHeight, W: viewport.W, H: p.historyY - previewBarHeight}, 0, func() {
				p.drawToolbar(out, viewport)
			})
		}
		p.errorBar.draw(out, viewport, p.palette.dark)
		history := ui.Rect{X: viewport.X, Y: viewport.Y + p.historyY, W: viewport.W, H: p.historyBottom - p.historyY}
		if history.W <= 0 || history.H <= 0 {
			return
		}
		out.Clip(history, 0, func() {
			if p.stage != nil {
				p.stage.draw(out, p, viewport)
				return
			}
			originY := history.Y - p.scrollY()
			for _, row := range p.leaving {
				p.drawRow(out, row, history, originY)
			}
			for _, row := range p.rows {
				p.drawRow(out, row, history, originY)
			}
			paintPreviewText(out, p.hint, viewport.X, originY, p.palette.speaker.Alpha(.6))
			paintPreviewText(out, p.footer, viewport.X, originY, p.palette.speaker.Alpha(.6*float32(p.historyDim.Value)))
		})
	})
}

func paintPreviewText(out *ui.Painter, text previewText, x, y float32, color ui.Color) {
	if text.layout != nil {
		out.TextLayout(text.layout, x+text.box.X, y+text.box.Y, color)
	}
}

func (p *previewPane) drawRow(out *ui.Painter, row *previewRow, clip ui.Rect, originY float32) {
	x, y := clip.X+p.left, originY+row.y+float32(row.rise.Value)
	opacity := float32(row.opacity.Value * row.dim.Value * p.historyDim.Value)
	if opacity <= 0 || y+row.height <= clip.Y || y >= clip.Y+clip.H {
		return
	}
	if row.item.Kind == "choice" {
		zoom := row.zoom
		out.Fill(ui.Rect{X: x, Y: y, W: p.columnWidth, H: row.height}, p.palette.text.Alpha(p.choiceFill*opacity), 10*zoom)
		paintPreviewText(out, row.loopCaption, x, y, p.palette.speaker.Alpha(.6*opacity))
		for i, label := range row.options {
			color := p.palette.text.Alpha(.4 * opacity)
			switch {
			case row.item.Pending:
				color = p.pendingOptionColor(row.item.Options[i].CanSelect, opacity, float32(label.hover.Value))
			case row.item.Options[i].Chosen:
				color = p.palette.text.Alpha(opacity)
				dotY := y + label.box.Y + min(label.box.H, 24*zoom)/2 - 2*zoom
				out.Fill(ui.Rect{X: x + 15*zoom, Y: dotY, W: 4 * zoom, H: 4 * zoom}, color, 2*zoom)
			}
			paintPreviewText(out, label.previewText, x, y, color)
			paintPreviewText(out, label.secondary, x, y, color)
			label.badge.draw(out, x, y, float32(color.A)/255, p.palette.dark)
		}
		return
	}
	color := p.palette.text
	if row.name.layout == nil {
		color = p.palette.speaker
	}
	paintPreviewText(out, row.name, x, y, p.palette.speaker.Alpha(opacity))
	paintPreviewText(out, row.line, x, y, color.Alpha(opacity))
	row.badge.draw(out, x, y, opacity, p.palette.dark)
	paintPreviewText(out, row.secondary, x, y, p.palette.speaker.Alpha(.8*opacity))
}

func (p *previewPane) pendingOptionColor(canSelect bool, opacity, hover float32) ui.Color {
	if !canSelect {
		return p.palette.speaker.Alpha(.3 * opacity)
	}
	return p.palette.speaker.Alpha(.6*opacity).Mix(p.palette.text.Alpha(opacity), hover)
}

func (p *previewPane) choiceAt(x, y float32) int {
	if p.pending == nil || p.waiting || p.errorBar.active ||
		y < p.historyY || y >= p.historyBottom || x < p.left || x >= p.left+p.columnWidth {
		return 0
	}
	row := p.pending
	y -= p.historyY + row.y + float32(row.rise.Value) - p.scrollY()
	for i, label := range row.options {
		bottom := label.box.Y + label.box.H + label.secondary.box.H
		if option := row.item.Options[i]; option.CanSelect && y >= label.box.Y-3*row.zoom && y < bottom+3*row.zoom {
			return option.LineNumber
		}
	}
	return 0
}

func (p *previewPane) clickAction(x, y float32) previewAction {
	if x < 0 || x >= p.width || y < 0 || y >= p.height {
		return previewAction{}
	}
	if y >= p.historyBottom {
		if !p.errorBar.active {
			return previewAction{}
		}
		localY := y - p.historyBottom
		if p.errorBar.canJump && contains(p.errorBar.jumpBox, x, localY) {
			return previewAction{jumpError: true}
		}
		if contains(p.errorBar.retryBox, x, localY) {
			return previewAction{retryError: true}
		}
		if p.errorBar.expanded && contains(p.errorBar.copyBox, x, localY) {
			return previewAction{copyError: true}
		}
		return previewAction{toggleError: true}
	}
	if y < p.historyY {
		return p.toolbarAction(x, y)
	}
	if p.stage != nil {
		return p.stage.action(p, x, y)
	}
	if p.pending != nil {
		return previewAction{choiceLine: p.choiceAt(x, y)}
	}
	return previewAction{advance: p.canAdvance(), activate: !p.active}
}

func (p *previewPane) input(ev ui.InputEvent) (previewAction, bool) {
	switch ev.Kind {
	case ui.InputScroll:
		if ev.Y >= p.historyBottom {
			if p.errorBar.active && p.errorBar.expanded {
				p.errorBar.scroll.input(ev)
			}
			return previewAction{}, true
		}
		if p.stage != nil {
			p.stage.inputScroll(ev)
			return previewAction{}, true
		}
		if ev.DY != 0 && len(p.rows) != 0 {
			if p.historyWidthPending {
				// A scroll can expose distant rows immediately. Finish
				// them first and preserve the reading anchor before the
				// user's delta is applied to the final scroll extent.
				var anchor *previewRow
				var before float64
				if !p.reflow && p.current >= 0 && p.current < len(p.rows) {
					anchor = p.rows[p.current]
					before = p.offsetFor(anchor)
				}
				p.layoutHistory(false)
				if anchor != nil {
					p.scroll.Snap(min(p.limit, max(0, p.scroll.Value+p.offsetFor(anchor)-before)))
				}
			}
			p.manual = true
			p.transition = true
			p.scroll.Snap(p.scroll.Value)
			if ev.Precise || p.reduced {
				p.wheel.Reset()
				p.scrollBy(float64(ev.DY), false)
				p.wheelUntil = ev.Time.Add(60 * time.Millisecond)
			} else {
				p.wheel.Add(float64(ev.DY))
			}
		}
		return previewAction{}, true
	case ui.InputPointerDown:
		if ev.Button == 0 {
			if ev.Y < previewBarHeight {
				return previewAction{}, false
			}
			p.pointerDown = p.clickAction(ev.X, ev.Y)
			return previewAction{}, true
		}
	case ui.InputPointerUp:
		if ev.Button == 0 {
			action := p.clickAction(ev.X, ev.Y)
			pressed := p.pointerDown
			p.pointerDown = previewAction{}
			if !ev.Canceled && action == pressed {
				if action.toggleError {
					p.errorBar.expanded = !p.errorBar.expanded
					if p.errorBar.expanded {
						p.errorBar.scroll.reset()
					}
					p.transition = true
					return previewAction{}, true
				}
				if action.copyError {
					p.errorBar.copiedUntil = ev.Time.Add(previewCopiedFor)
				}
				return action, true
			}
			return previewAction{}, true
		}
	case ui.InputKeyDown:
		if ev.Mods != 0 {
			break
		}
		switch {
		case ev.Key == ui.KeySpace || ev.Key == ui.KeyEnter:
			if p.stage != nil && p.stage.typing {
				return previewAction{stageControl: "reveal"}, true
			}
			return previewAction{advance: p.canAdvance(), activate: !p.active}, true
		case ev.Key == ui.KeyBackspace || ev.Key == ui.KeyLeft:
			return previewAction{stepBack: true}, true
		case ev.Key >= ui.Key1 && ev.Key <= ui.Key9:
			index := int(ev.Key - ui.Key1)
			if p.pending != nil && !p.waiting && !p.errorBar.active && index < len(p.pending.item.Options) {
				if option := p.pending.item.Options[index]; option.CanSelect {
					replayLine := option.PlaybackLine
					if replayLine == 0 {
						replayLine = option.LineNumber
					}
					return previewAction{choiceLine: replayLine}, true
				}
			}
			return previewAction{}, true
		}
	}
	return previewAction{}, false
}
