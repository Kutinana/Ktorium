package main

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"ktory-lab/motion"
)

const (
	previewBarHeight float32 = 36
	previewSide      float32 = 28
	previewMaxWidth  float32 = 520
	previewSpacing   float32 = 18
	previewFade              = 140 * time.Millisecond
)

type previewAction struct {
	locale, secondaryLocale string
	changeSecondary         bool
	choiceLine              int
	advance, toggleError    bool
	copyError               bool
}

type previewText struct {
	layout *ui.TextLayout
	box    ui.Rect
}

type previewLanguage struct {
	locale string
	label  previewText
	hit    ui.Rect
}

type previewOption struct {
	previewText
	secondary previewText
	hover     motion.Spring
}

type previewRow struct {
	item                    coreItem
	name, line, secondary   previewText
	options                 []previewOption
	y, height               float32
	width                   float32
	locale, secondaryLocale string
	opacity, rise, dim      motion.Spring
}

type previewPane struct {
	request, appliedRequest     coreRequest
	waiting                     bool
	rows, leaving               []*previewRow
	pending                     *previewRow
	current                     int
	locale                      string
	secondaryLocale             *string
	languages                   []string
	ended, limitHit             bool
	errorBar                    previewErrorBar
	historyDim                  motion.Spring
	lastFrame, wheelUntil       time.Time
	scroll                      motion.Viewport
	wheel                       motion.Wheel
	edge                        motion.Spring
	limit                       float64
	manual, reduced             bool
	reflow, transition          bool
	pointerDown                 previewAction
	palette                     palette
	width, height               float32
	left, columnWidth           float32
	historyY, historyBottom     float32
	title                       previewText
	secondaryLabel              previewText
	hint, footer                previewText
	languageHits, secondaryHits []previewLanguage
	choiceFill                  float32
}

func (p *previewPane) follow(request coreRequest) {
	before := p.request
	section := previewSection(before.EntryBlock)
	if section != previewSection(request.EntryBlock) ||
		before.TargetLine != request.TargetLine ||
		!slices.Equal(before.ChoicePath, request.ChoicePath) ||
		before.ExtraSteps != request.ExtraSteps {
		p.manual = false
		p.wheel.Reset()
		p.edge.Snap(0)
	}
	p.reflow = p.reflow || section != previewSection(request.EntryBlock)
	p.request, p.waiting = request, true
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
		issue := coreError{Message: "试读失败"}
		if reply.Error != nil && reply.Error.Message != "" {
			issue = *reply.Error
		}
		p.showError(issue)
		return
	}
	p.errorBar.dismiss()
	p.appliedRequest = p.request
	p.current = reply.CurrentIndex
	if p.request.ExtraSteps > 0 && len(reply.Items) > 0 {
		p.current = len(reply.Items) - 1
	}
	p.ended, p.limitHit = reply.Ended, reply.StepLimitHit
	p.locale, p.secondaryLocale, p.languages = reply.Locale, reply.SecondaryLocale, reply.Languages
	p.reflow = true

	common := 0
	for common < min(len(p.rows), len(reply.Items)) && sameCoreItem(p.rows[common].item, reply.Items[common]) {
		common++
	}
	p.leaving = append(p.leaving, p.rows[common:]...)
	clear(p.rows[common:])
	p.rows = p.rows[:common]
	for _, item := range reply.Items[common:] {
		row := &previewRow{item: item}
		row.rise.Snap(8)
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

func (p *previewPane) unavailable(message string) {
	p.showError(coreError{Message: message})
}

func (p *previewPane) showError(issue coreError) {
	p.waiting = false
	p.reflow, p.transition = true, true
	p.errorBar.set(issue)
}

func (p *previewPane) canAdvance() bool {
	return !p.waiting && p.showHint()
}

func (p *previewPane) showHint() bool {
	return !p.errorBar.active && !p.ended && !p.limitHit && p.pending == nil &&
		p.current >= 0 && p.current < len(p.rows)
}

func newPreviewText(value string, font ui.Font, width, x, y float32) previewText {
	layout := ui.ShapeText(value, font, width)
	w, h := layout.Size()
	return previewText{layout: layout, box: ui.Rect{X: x, Y: y, W: w, H: h}}
}

func previewSingleLine(value string, font ui.Font, width, x, y float32) previewText {
	value = strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' {
			return ' '
		}
		return r
	}, value)
	runes := []rune(value)
	text := newPreviewText(value, font, 0, x, y)
	if text.box.W <= width {
		return text
	}
	// Trim the label to fit on one row.
	lo, hi := 0, len(runes)
	for lo < hi {
		mid := (lo + hi) / 2
		if newPreviewText(string(runes[:mid])+"…", font, 0, x, y).box.W <= width {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return newPreviewText(string(runes[:max(0, lo-1)])+"…", font, 0, x, y)
}

func previewLanguageName(locale string) string {
	switch locale {
	case "":
		return "无"
	case "zh":
		return "中"
	case "ja":
		return "日"
	case "en":
		return "英"
	default:
		return locale
	}
}

func (p *previewPane) activeLocale() string {
	if p.waiting && p.request.Locale != nil {
		return *p.request.Locale
	}
	return p.locale
}

func (p *previewPane) activeSecondaryLocale() string {
	locale := p.secondaryLocale
	if p.waiting {
		locale = p.request.SecondaryLocale
	}
	if locale != nil {
		return *locale
	}
	return ""
}

const previewLanguageGap float32 = 16

func previewLanguagesWidth(group []previewLanguage) float32 {
	width := previewLanguageGap * float32(max(0, len(group)-1))
	for _, language := range group {
		width += language.label.box.W
	}
	return width
}

func placePreviewLanguages(group []previewLanguage, right, budget float32) ([]previewLanguage, float32) {
	width := -previewLanguageGap
	for i, language := range group {
		next := width + previewLanguageGap + language.label.box.W
		if next > budget {
			group = group[:i]
			break
		}
		width = next
	}
	left := right - max(0, width)
	x := left
	for i := range group {
		label := &group[i].label.box
		label.X = x
		group[i].hit = ui.Rect{X: x - 5, Y: 0, W: label.W + 10, H: previewBarHeight}
		x += label.W + previewLanguageGap
	}
	return group, left
}

func (p *previewPane) layoutToolbar() {
	font := styled(scriptFont("zh"), 12, 16, 400)
	p.languageHits = p.languageHits[:0]
	p.secondaryHits = p.secondaryHits[:0]
	p.secondaryLabel = previewText{}
	right := p.left + p.columnWidth
	if len(p.languages) > 0 {
		none := previewLanguage{label: newPreviewText(previewLanguageName(""), font, 0, 0, 10)}
		p.secondaryHits = append(p.secondaryHits, none)
		for _, locale := range p.languages {
			language := previewLanguage{locale: locale, label: newPreviewText(previewLanguageName(locale), font, 0, 0, 10)}
			p.languageHits = append(p.languageHits, language)
			p.secondaryHits = append(p.secondaryHits, language)
		}
		label := newPreviewText("副", font, 0, 0, 10)
		const separator, labelGap = 12, 8
		budget := p.columnWidth - 42
		groupsBudget := budget - label.box.W - separator - labelGap
		mainBudget := min(previewLanguagesWidth(p.languageHits), max(groupsBudget/2, groupsBudget-previewLanguagesWidth(p.secondaryHits)))
		var left float32
		p.secondaryHits, left = placePreviewLanguages(p.secondaryHits, right, groupsBudget-mainBudget)
		if len(p.secondaryHits) > 0 {
			label.box.X = left - labelGap - label.box.W
			p.secondaryLabel = label
			right = label.box.X - separator
		}
		p.languageHits, left = placePreviewLanguages(p.languageHits, right, right-p.left-42)
		if len(p.languageHits) > 0 || len(p.secondaryHits) > 0 {
			right = left - 12
		}
	}
	title := "试读"
	if section := previewSection(p.request.EntryBlock); section != "" {
		title += " · " + section
	}
	p.title = previewSingleLine(title, font, right-p.left, p.left, 10)
	p.historyY = previewBarHeight
}

func (p *previewPane) layoutRow(row *previewRow, font ui.Font) {
	secondaryLocale := ""
	if p.secondaryLocale != nil {
		secondaryLocale = *p.secondaryLocale
	}
	if row.width == p.columnWidth && row.locale == p.locale && row.secondaryLocale == secondaryLocale {
		return
	}
	row.width, row.locale, row.secondaryLocale = p.columnWidth, p.locale, secondaryLocale
	secondaryFont := scriptFont(secondaryLocale)
	if row.item.Kind == "choice" {
		font = italic(styled(font, 15, 24, 400))
		secondaryFont = italic(styled(secondaryFont, 13, 13*1.7, 400))
		if row.options == nil {
			row.options = make([]previewOption, len(row.item.Options))
		}
		width := max(1, p.columnWidth-42)
		y := float32(12)
		for i, option := range row.item.Options {
			if i != 0 {
				y += 6
			}
			label := &row.options[i]
			label.previewText = newPreviewText(option.Text, font, width, 28, y)
			y += label.box.H
			if option.SecondaryText != nil {
				label.secondary = newPreviewText(*option.SecondaryText, secondaryFont, width, 28, y)
				y += label.secondary.box.H
			}
		}
		row.height = y + 12
		return
	}
	y := float32(0)
	if row.item.SpeakerName != nil && *row.item.SpeakerName != "" {
		row.name = newPreviewText(*row.item.SpeakerName, styled(font, 13, 18, 500), p.columnWidth, 0, 0)
		y = row.name.box.H
	}
	row.line = newPreviewText(row.item.Text, styled(font, 17, 17*1.8, 400), p.columnWidth, 0, y)
	row.height = y + row.line.box.H
	if row.item.SecondaryText != nil {
		row.secondary = newPreviewText(*row.item.SecondaryText, styled(secondaryFont, 14, 14*1.7, 400), p.columnWidth, 0, row.height)
		row.height += row.secondary.box.H
	}
}

func (p *previewPane) layoutHistory() {
	p.hint, p.footer = previewText{}, previewText{}
	font := scriptFont(p.locale)
	for _, row := range p.rows {
		p.layoutRow(row, font)
	}
	y := float32(0)
	if len(p.rows) != 0 {
		// Reserve space for the first row to reach the reading position.
		y = max(0, p.historyBottom*.6-p.historyY-p.rows[0].height/2)
	}
	labelFont := styled(scriptFont("zh"), 12, 16, 400)
	for i, row := range p.rows {
		row.y = y
		y += row.height
		if i == p.current && p.showHint() {
			p.hint = newPreviewText("点击或按空格继续", labelFont, p.columnWidth, p.left, y+5)
			y += 5 + p.hint.box.H
		}
		y += previewSpacing
	}
	if p.ended || p.limitHit {
		label := "— 完 —"
		if p.limitHit {
			label = "已达到试读步数上限"
		}
		p.footer = newPreviewText(label, labelFont, p.columnWidth, 0, y+8)
		p.footer.box.X = p.left + (p.columnWidth-p.footer.box.W)/2
		y = p.footer.box.Y + p.footer.box.H + previewSpacing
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
	dt := min(50*time.Millisecond, max(0, now.Sub(p.lastFrame)))
	if p.lastFrame.IsZero() {
		p.historyDim.Snap(1)
		dt = 0
	}
	p.lastFrame = now
	p.reduced = c.Preferences().ReduceMotion
	dark := c.Theme().Dark
	p.palette = colors(dark)
	p.choiceFill = .04
	if dark {
		p.choiceFill = .05
	}
	reflow := p.reflow || width != p.width || height != p.height
	if reflow {
		p.width, p.height = width, height
		p.columnWidth = max(1, min(previewMaxWidth, width-2*previewSide))
		p.left = (width - p.columnWidth) / 2
		p.layoutToolbar()
		if p.errorBar.active {
			p.errorBar.layout(p.left, p.columnWidth)
		}
		p.reflow = false
	}
	if p.transition {
		dt = min(dt, time.Second/60)
		p.transition = false
	}
	moving := p.errorBar.animate(c, height, dt, p.reduced)
	if bottom := p.errorBar.rect(width, height).Y; bottom != p.historyBottom || reflow {
		p.historyBottom = bottom
		p.layoutHistory()
	}
	moving = p.animateRows(dt) || moving
	moving = p.animateScroll(c, now, dt) || moving
	hovered := 0
	if interactive && p.pending != nil {
		if x, y, over := surface.PointerPosition(); over {
			hovered = p.choiceAt(x, y)
		}
		if hovered != 0 {
			surface.Cursor(ui.CursorPointer)
		}
	}
	moving = p.animateChoiceHover(dt, hovered) || moving
	if moving {
		c.AnimationFrame()
	}
	surface.Draw(p.draw)
}

func (p *previewPane) animateRows(dt time.Duration) bool {
	dim := 1.0
	if p.errorBar.active {
		dim = .4
	}
	moving := step(&p.historyDim, dim, dt, previewFade, true, p.reduced)
	for i, row := range p.rows {
		dim = 1
		if i < p.current {
			dim = .55
		}
		moving = step(&row.dim, dim, dt, previewFade, true, p.reduced) || moving
		moving = step(&row.opacity, 1, dt, motion.Control, true, p.reduced) || moving
		moving = step(&row.rise, 0, dt, motion.Control, false, p.reduced) || moving
	}
	keep := p.leaving[:0]
	for _, row := range p.leaving {
		if step(&row.opacity, 0, dt, previewFade, true, p.reduced) {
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
		if hovered != 0 && p.pending.item.Options[i].LineNumber == hovered {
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

func (p *previewPane) animateScroll(c *ui.Context, now time.Time, dt time.Duration) bool {
	if !p.waiting && !p.manual && p.current >= 0 && p.current < len(p.rows) {
		target := min(p.limit, max(0, p.offsetFor(p.rows[p.current])))
		if p.reduced {
			p.scroll.Snap(target)
		} else {
			p.scroll.Retarget(target)
		}
	}
	if p.wheel.Active() {
		wheelDT := dt
		if p.reduced {
			wheelDT = motion.ViewportLimit
		}
		p.scrollBy(p.wheel.Step(wheelDT), true)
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
		case p.reduced:
			p.edge.Snap(0)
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
		paintPreviewText(out, p.secondaryLabel, viewport.X, viewport.Y, p.palette.speaker.Alpha(.55))
		p.drawLanguages(out, viewport, p.languageHits, p.activeLocale(), false)
		p.drawLanguages(out, viewport, p.secondaryHits, p.activeSecondaryLocale(), true)
		p.errorBar.draw(out, viewport, p.palette.dark)
		history := ui.Rect{X: viewport.X, Y: viewport.Y + p.historyY, W: viewport.W, H: p.historyBottom - p.historyY}
		if history.W <= 0 || history.H <= 0 {
			return
		}
		out.Clip(history, 0, func() {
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

func (p *previewPane) drawLanguages(out *ui.Painter, viewport ui.Rect, group []previewLanguage, selected string, secondary bool) {
	for i, language := range group {
		color := p.palette.speaker.Alpha(.55)
		switch {
		case secondary && language.locale == p.activeLocale():
			color = p.palette.speaker.Alpha(.30)
		case language.locale == selected:
			color = p.palette.text
		}
		paintPreviewText(out, language.label, viewport.X, viewport.Y, color)
		if i+1 < len(group) {
			x := viewport.X + language.label.box.X + language.label.box.W + (previewLanguageGap-2)/2
			out.Fill(ui.Rect{X: x, Y: viewport.Y + 17, W: 2, H: 2}, p.palette.speaker.Alpha(.45), 1)
		}
	}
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
		out.Fill(ui.Rect{X: x, Y: y, W: p.columnWidth, H: row.height}, p.palette.text.Alpha(p.choiceFill*opacity), 10)
		for i, label := range row.options {
			color := p.palette.text.Alpha(.4 * opacity)
			switch {
			case row.item.Pending:
				color = p.palette.speaker.Alpha(.6*opacity).Mix(p.palette.text.Alpha(opacity), float32(label.hover.Value))
			case row.item.Options[i].Chosen:
				color = p.palette.text.Alpha(opacity)
				dotY := y + label.box.Y + min(label.box.H, 24)/2 - 2
				out.Fill(ui.Rect{X: x + 15, Y: dotY, W: 4, H: 4}, color, 2)
			}
			paintPreviewText(out, label.previewText, x, y, color)
			paintPreviewText(out, label.secondary, x, y, color)
		}
		return
	}
	color := p.palette.text
	if row.name.layout == nil {
		color = p.palette.speaker
	}
	paintPreviewText(out, row.name, x, y, p.palette.speaker.Alpha(opacity))
	paintPreviewText(out, row.line, x, y, color.Alpha(opacity))
	paintPreviewText(out, row.secondary, x, y, p.palette.speaker.Alpha(.8*opacity))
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
		if option := row.item.Options[i]; option.CanSelect && y >= label.box.Y-3 && y < bottom+3 {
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
		if p.errorBar.expanded && contains(p.errorBar.copyBox, x, y-p.historyBottom) {
			return previewAction{copyError: true}
		}
		return previewAction{toggleError: true}
	}
	for _, language := range p.languageHits {
		if contains(language.hit, x, y) {
			return previewAction{locale: language.locale}
		}
	}
	for _, language := range p.secondaryHits {
		if contains(language.hit, x, y) {
			if language.locale == p.activeLocale() {
				return previewAction{}
			}
			return previewAction{changeSecondary: true, secondaryLocale: language.locale}
		}
	}
	if choiceLine := p.choiceAt(x, y); choiceLine > 0 {
		return previewAction{choiceLine: choiceLine}
	}
	return previewAction{advance: p.canAdvance()}
}

func (p *previewPane) input(ev ui.InputEvent) (previewAction, bool) {
	switch ev.Kind {
	case ui.InputScroll:
		if ev.Y >= p.historyBottom {
			if p.errorBar.active && p.errorBar.expanded {
				p.errorBar.scrollBy(ev.DY, p.height-p.historyBottom)
			}
			return previewAction{}, true
		}
		if ev.DY != 0 && len(p.rows) != 0 {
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
					p.errorBar.scroll = 0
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
			return previewAction{advance: p.canAdvance()}, true
		case ev.Key >= ui.Key1 && ev.Key <= ui.Key9:
			index := int(ev.Key - ui.Key1)
			if p.pending != nil && !p.waiting && !p.errorBar.active && index < len(p.pending.item.Options) {
				if option := p.pending.item.Options[index]; option.CanSelect {
					return previewAction{choiceLine: option.LineNumber}, true
				}
			}
			return previewAction{}, true
		}
	}
	return previewAction{}, false
}
