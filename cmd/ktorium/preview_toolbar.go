package main

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"ktorium/internal/locale"
	"ktorium/motion"
)

const (
	previewControlsHeight float32 = 36
	previewControlY               = toolbarHeight + (previewControlsHeight-dropdownHeight)/2
	previewLanguageGap    float32 = 8
	previewModeDivider    float32 = 1
)

const (
	noPreviewMenu previewMenu = iota
	previewMainMenu
	previewSecondaryMenu
	previewConditionsMenu
)

type previewMenu uint8

type previewLocaleEntry struct {
	locale, label, detail string
	checked, disabled     bool
}

type previewLanguage struct {
	locale string
	label  previewText
	hit    ui.Rect
	hover  motion.Spring
	arrow  bool
}

type previewToolbar struct {
	modes                         [2]motion.Spring
	modeWidths                    [2]float32
	main, secondary, close        previewLanguage
	conditions                    previewLanguage
	segments                      []previewLanguage
	track                         ui.Rect
	slider                        rectangleMotion
	slideInitialized              bool
	visibility, height, closeFade motion.Spring
}

func (p *previewPane) activeLocale() string {
	// The reply may report a script default. Only the request distinguishes
	// following each section from explicitly pinning that language.
	if p.request.Locale != nil {
		return *p.request.Locale
	}
	return ""
}

func (p *previewPane) showLanguages() bool {
	return len(p.languages) > 1 || p.activeLocale() != "" || p.activeSecondaryLocale() != "" ||
		len(p.languages) == 1 && (!locale.Equal(p.locale, p.languages[0]) || p.lastReply != nil && p.lastReply.HasUnlabeledText)
}

func (p *previewPane) activeVariables() map[string]bool {
	return p.request.Variables
}

func (p *previewPane) activeUnknownFalse() bool {
	return p.request.UnknownConditionMode != nil && !*p.request.UnknownConditionMode
}

func (p *previewPane) showConditions() bool {
	return len(p.conditions) > 0 || len(p.activeVariables()) > 0 || p.activeUnknownFalse()
}

func (p *previewPane) showToolbarRow() bool {
	return p.showLanguages() || p.showConditions()
}

func (p *previewPane) conditionsButtonLabel() string {
	if count := len(p.activeVariables()); count > 0 {
		return messages().PreviewConditionsCount(strconv.Itoa(count))
	}
	if p.activeUnknownFalse() {
		return messages().PreviewConditionsUnknownFalseButton()
	}
	return messages().PreviewConditions()
}

func (p *previewPane) conditionNames() []string {
	overrides := p.activeVariables()
	names := make([]string, 0, len(p.conditions)+len(overrides))
	names = append(names, p.conditions...)
	for name := range overrides {
		if !slices.ContainsFunc(names, func(existing string) bool { return strings.EqualFold(existing, name) }) {
			names = append(names, name)
		}
	}
	slices.SortFunc(names, func(a, b string) int {
		if cmp := strings.Compare(strings.ToLower(a), strings.ToLower(b)); cmp != 0 {
			return cmp
		}
		return strings.Compare(a, b)
	})
	return names
}

func (p *previewPane) conditionValue(name string) bool {
	if value, ok := p.activeVariables()[name]; ok {
		return value
	}
	return !p.activeUnknownFalse()
}

// Only a concrete primary selection excludes a language from the secondary
// menu. While following the script, Core suppresses duplicates per beat.
func (p *previewPane) secondaryChoices() (only string, count int) {
	main := p.activeLocale()
	for _, language := range p.languages {
		if !locale.Equal(language, main) {
			only = language
			count++
			if count == 2 {
				break
			}
		}
	}
	return only, count
}

func previewPrimaryAction(language string) previewAction {
	return previewAction{locale: language, followScript: language == ""}
}

func (p *previewPane) activeSecondaryLocale() string {
	locale := p.secondaryLocale
	if p.requested && (p.waiting || p.errorBar.active) {
		locale = p.request.SecondaryLocale
	}
	if locale != nil {
		return *locale
	}
	return ""
}

func (p *previewPane) layoutToolbar() {
	font := interfaceFont(modeLabelSize, 18, 400)
	right := max(0, p.width-max(previewSide, p.titleRightInset))
	title := messages().PreviewTitle()
	if section := previewSection(p.request.EntryBlock); section != "" {
		title = messages().PreviewSectionTitle(section)
	}
	// The text/stage switch sits at the right end of the title row.
	t := &p.toolbar
	var modeWidth float32
	for i, label := range previewModeLabels() {
		t.modeWidths[i] = modeButtonWidth(newPreviewText(label, font, 0, 0, 0).box.W)
		modeWidth += t.modeWidths[i]
	}
	const modeSpacing = 2*modeButtonGap + previewModeDivider
	scale := min(1, max(0, right-modeSpacing)/modeWidth)
	for i := range t.modeWidths {
		t.modeWidths[i] *= scale
	}
	p.modeX = max(0, right-modeSpacing-modeWidth*scale)
	p.title = previewSingleLine(title, interfaceFont(12, 16, 400), max(0, p.modeX-12-p.left), p.left, 0)
	p.title.box.Y = (toolbarHeight - p.title.box.H) / 2
	p.historyY = toolbarHeight

	old := *t
	t.main, t.secondary, t.close, t.conditions = previewLanguage{}, previewLanguage{}, previewLanguage{}, previewLanguage{}
	t.segments, t.track = nil, ui.Rect{}
	if !p.showToolbarRow() {
		return
	}
	p.historyY += previewControlsHeight
	right = p.left + p.columnWidth
	showLanguages := p.showLanguages()
	showConditions := p.showConditions()
	if showConditions {
		condLimit := p.columnWidth
		if showLanguages {
			condLimit = max(1, (p.columnWidth-previewLanguageGap)/2)
		}
		condControl := newPreviewLanguage(p.conditionsButtonLabel(), "", true, 0, 0, condLimit, dropdownPadding)
		condControl.hit.X = right - condControl.hit.W
		condControl.label.box.X += condControl.hit.X
		condControl.hover = old.conditions.hover
		t.conditions = condControl
		right = condControl.hit.X - previewLanguageGap
	}
	if !showLanguages {
		t.slideInitialized = false
		return
	}
	langWidth := max(1, right-p.left)
	secondary := p.activeSecondaryLocale()
	_, choices := p.secondaryChoices()
	secondaryLabel := messages().PreviewSecondaryAdd()
	secondaryArrow := secondary != "" && choices > 1
	closeSpace := float32(0)
	if secondary != "" {
		secondaryLabel = messages().PreviewSecondaryLanguage(scriptLanguageName(secondary))
		closeSpace = 25
		hit := ui.Rect{X: right - closeSpace, Y: previewControlY + 3, W: 22, H: 22}
		label := newPreviewText("×", interfaceFont(10, 14, 400), 0, 0, 0)
		label.box.X, label.box.Y = hit.X+(hit.W-label.box.W)/2, hit.Y+(hit.H-label.box.H)/2
		t.close = previewLanguage{hit: hit, label: label, hover: old.close.hover}
	}
	main := p.activeLocale()
	mainLabel := scriptLanguageName(main)
	if main == "" {
		mainLabel = tr("previewFollowScript")
	}
	mainControl := newPreviewLanguage(mainLabel, main, true, p.left, 0, 0, dropdownPadding)
	label := newPreviewLanguage(secondaryLabel, secondary, secondaryArrow, 0, 0, 0, dropdownPadding)
	needed := mainControl.hit.W + label.hit.W + closeSpace + previewLanguageGap
	// Reclaim the two buttons' horizontal padding before truncating either label.
	padding := dropdownPadding
	if needed > langWidth {
		if main == "" {
			mainLabel = tr("previewFollowScriptCompact")
			compact := newPreviewLanguage(mainLabel, main, true, p.left, 0, 0, dropdownPadding)
			needed -= mainControl.hit.W - compact.hit.W
		}
		padding = max(6, dropdownPadding-max(0, needed-langWidth+1)/4)
		mainControl = newPreviewLanguage(mainLabel, main, true, p.left, 0, 0, padding)
	}
	mainReserve := min(mainControl.hit.W, (langWidth-previewLanguageGap)/2)
	secondaryLimit := max(1, langWidth-mainReserve-previewLanguageGap-closeSpace)
	label = newPreviewLanguage(secondaryLabel, secondary, secondaryArrow, 0, 0, secondaryLimit, padding)
	label.hit.W += closeSpace
	label.hit.X = right - label.hit.W
	label.label.box.X += label.hit.X
	label.hover = old.secondary.hover
	if choices == 0 && secondary == "" {
		label.hit.X = right
	} else {
		t.secondary = label
	}

	if len(p.languages) <= 3 && langWidth >= 420 && (main == "" || slices.Contains(p.languages, main)) {
		x := p.left + 2
		for _, entry := range p.localeEntries(previewMainMenu) {
			segment := newPreviewLanguage(entry.label, entry.locale, false, x, 48, 0, dropdownPadding)
			segment.hit.Y, segment.hit.H = previewControlY+2, dropdownHeight-4
			for _, previous := range old.segments {
				if previous.locale == entry.locale {
					segment.hover = previous.hover
					break
				}
			}
			t.segments = append(t.segments, segment)
			x += segment.hit.W
		}
		if x+2+previewLanguageGap <= label.hit.X {
			t.track = ui.Rect{X: p.left, Y: previewControlY, W: x + 2 - p.left, H: dropdownHeight}
			return
		}
		t.segments = nil
	}
	t.slideInitialized = false
	if mainLimit := max(1, label.hit.X-p.left-previewLanguageGap); mainControl.hit.W > mainLimit {
		mainControl = newPreviewLanguage(mainLabel, main, true, p.left, 0, mainLimit, padding)
	}
	t.main = mainControl
	t.main.hover = old.main.hover
}

func newPreviewLanguage(value, locale string, arrow bool, x, minimum, limit, padding float32) previewLanguage {
	label, width := languageButtonLabel(value, arrow, minimum, limit, padding)
	label.box = offsetRect(label.box, x, previewControlY)
	return previewLanguage{locale: locale, label: label, arrow: arrow,
		hit: ui.Rect{X: x, Y: previewControlY, W: width, H: dropdownHeight}}
}

func (l previewLanguage) relativeLabel() previewText {
	label := l.label
	label.box = offsetRect(label.box, -l.hit.X, -l.hit.Y)
	return label
}

func (p *previewPane) toolbarAction(x, y float32) previewAction {
	if !p.showToolbarRow() || y >= p.historyY {
		return previewAction{}
	}
	t := &p.toolbar
	if t.conditions.hit.W != 0 && contains(t.conditions.hit, x, y) {
		return previewAction{menu: previewConditionsMenu}
	}
	if !p.showLanguages() {
		return previewAction{}
	}
	if p.activeSecondaryLocale() != "" && t.close.hit.W != 0 && contains(t.close.hit, x, y) {
		return previewAction{changeSecondary: true}
	}
	if t.secondary.hit.W != 0 && contains(t.secondary.hit, x, y) {
		if language, choices := p.secondaryChoices(); choices <= 1 {
			if choices == 1 && p.activeSecondaryLocale() == "" {
				return previewAction{changeSecondary: true, secondaryLocale: language}
			}
			return previewAction{}
		}
		return previewAction{menu: previewSecondaryMenu}
	}
	if t.main.hit.W != 0 && contains(t.main.hit, x, y) {
		return previewAction{menu: previewMainMenu}
	}
	for i := range t.segments {
		segment := &t.segments[i]
		if contains(segment.hit, x, y) {
			return previewPrimaryAction(segment.locale)
		}
	}
	return previewAction{}
}

func (p *previewPane) animateToolbarLayout(dt time.Duration) bool {
	t := &p.toolbar
	shown := p.showToolbarRow()
	target := 0.
	if shown {
		target = float64(previewControlsHeight)
	}
	moving := stepVisibility(&t.visibility, shown, dt, p.reduced)
	moving = step(&t.height, target, dt, motion.Layout, false, p.reduced) || moving
	moving = stepVisibility(&t.closeFade, p.showLanguages() && p.activeSecondaryLocale() != "", dt, p.reduced) || moving
	p.historyY = toolbarHeight + float32(t.height.Value)
	if !shown && t.visibility.Value == 0 {
		t.main, t.secondary, t.close, t.conditions = previewLanguage{}, previewLanguage{}, previewLanguage{}, previewLanguage{}
		t.segments, t.track, t.slideInitialized = nil, ui.Rect{}, false
	} else if t.closeFade.Value == 0 && p.activeSecondaryLocale() == "" {
		t.close = previewLanguage{}
	}
	return moving
}

func (p *previewPane) animateToolbar(dt time.Duration, x, y float32, over bool) bool {
	t := &p.toolbar
	moving := false
	animateHover := func(control *previewLanguage, enabled bool) {
		hover := over && y < p.historyY && p.showToolbarRow() && enabled && control.hit.W > 0 && contains(control.hit, x, y)
		target, period := 0.0, motion.Control
		if hover {
			target, period = 1, motion.Press
		}
		elapsed := dt
		if target != control.hover.Target {
			elapsed = min(elapsed, time.Second/60)
		}
		moving = step(&control.hover, target, elapsed, period, true, p.reduced) || moving
	}
	animateHover(&t.main, p.showLanguages())
	closeHovered := over && p.activeSecondaryLocale() != "" && t.close.hit.W > 0 && contains(t.close.hit, x, y)
	animateHover(&t.secondary, p.showLanguages() && !closeHovered && (p.activeSecondaryLocale() == "" || t.secondary.arrow))
	animateHover(&t.close, p.showLanguages())
	animateHover(&t.conditions, p.showConditions())
	for i := range t.segments {
		segment := &t.segments[i]
		animateHover(segment, true)
		if segment.locale != p.activeLocale() {
			continue
		}
		snap := !t.slideInitialized || p.reduced
		t.slideInitialized = true
		elapsed := dt
		if float64(segment.hit.X) != t.slider.left.Target || float64(segment.hit.X+segment.hit.W) != t.slider.right.Target {
			elapsed = min(elapsed, time.Second/60)
		}
		moving = step(&t.slider.left, float64(segment.hit.X), elapsed, motion.Layout, false, snap) || moving
		moving = step(&t.slider.top, float64(segment.hit.Y), elapsed, motion.Layout, false, snap) || moving
		moving = step(&t.slider.right, float64(segment.hit.X+segment.hit.W), elapsed, motion.Layout, false, snap) || moving
		moving = step(&t.slider.bottom, float64(segment.hit.Y+segment.hit.H), elapsed, motion.Layout, false, snap) || moving
	}
	return moving
}

func (p *previewPane) drawToolbar(out *ui.Painter, viewport ui.Rect) {
	t, pal := &p.toolbar, p.palette
	alpha := float32(t.visibility.Value)
	if alpha == 0 {
		return
	}
	drawBox := func(rect ui.Rect, fill ui.Color, radius float32, border ui.Color) {
		rect = offsetRect(rect, viewport.X, viewport.Y)
		out.Fill(rect, fill.Alpha(alpha), radius)
		if border != (ui.Color{}) {
			out.Stroke(rect, border.Alpha(alpha), radius, 1)
		}
	}
	if len(t.segments) != 0 {
		drawBox(t.track, pal.text.Alpha(.05), 8, ui.Color{})
		slider := ui.Hex("#FBF9F5")
		if pal.dark {
			slider = ui.Hex("#2A2825")
		}
		drawBox(t.slider.rect(), slider, 6, pal.text.Alpha(.08))
		for _, segment := range t.segments {
			color := pal.speaker.Mix(pal.text, float32(segment.hover.Value))
			if segment.locale == p.activeLocale() {
				color = pal.text
			}
			paintPreviewText(out, segment.label, viewport.X, viewport.Y, color.Alpha(alpha))
		}
	}
	if t.main.hit.W > 0 {
		paintLanguageDropdown(out, offsetRect(t.main.hit, viewport.X, viewport.Y), t.main.relativeLabel(), float32(t.main.hover.Value), alpha, pal)
	}
	if t.secondary.hit.W != 0 {
		hover := float32(t.secondary.hover.Value)
		color := pal.speaker.Mix(pal.text, hover)
		if p.activeSecondaryLocale() == "" {
			drawBox(t.secondary.hit, pal.text.Alpha(.05*hover), 8, pal.text.Alpha(.15))
		} else {
			drawBox(t.secondary.hit, pal.text.Alpha(.07+.02*hover), 8, ui.Color{})
			color = pal.text
		}
		paintLanguageLabel(out, offsetRect(t.secondary.hit, viewport.X, viewport.Y), t.secondary.relativeLabel(), t.secondary.arrow, color.Alpha(alpha))
		if t.close.hit.W != 0 {
			closeAlpha := alpha * float32(t.closeFade.Value)
			closeRect := offsetRect(t.close.hit, viewport.X, viewport.Y)
			out.Fill(closeRect, pal.text.Alpha(.10*float32(t.close.hover.Value)*closeAlpha), 11)
			paintPreviewText(out, t.close.label, viewport.X, viewport.Y, pal.speaker.Alpha(closeAlpha))
		}
	}
	if t.conditions.hit.W > 0 {
		box := offsetRect(t.conditions.hit, viewport.X, viewport.Y)
		hover := float32(t.conditions.hover.Value)
		active := len(p.activeVariables()) > 0 || p.activeUnknownFalse()
		if active {
			fill := pal.text.Alpha((.88 + .12*hover) * alpha)
			out.Fill(box, fill, dropdownRadius)
			paintLanguageLabel(out, box, t.conditions.relativeLabel(), true, popupFill(pal).Alpha(alpha))
		} else {
			paintLanguageDropdown(out, box, t.conditions.relativeLabel(), hover, alpha, pal)
		}
	}
}

func (p *previewPane) localeEntries(kind previewMenu) []previewLocaleEntry {
	main, secondary := p.activeLocale(), p.activeSecondaryLocale()
	entries := make([]previewLocaleEntry, 0, len(p.languages)+1)
	if kind == previewMainMenu {
		entries = append(entries, previewLocaleEntry{label: tr("previewFollowScript"), checked: main == ""})
	}
	for _, tag := range p.languages {
		entry := previewLocaleEntry{locale: tag, label: scriptLanguageName(tag)}
		if kind == previewMainMenu {
			entry.checked = locale.Equal(tag, main)
		} else {
			entry.checked, entry.disabled = locale.Equal(tag, secondary), locale.Equal(tag, main)
			if entry.disabled {
				entry.detail = messages().PreviewMainLanguage()
			}
		}
		entries = append(entries, entry)
	}
	return entries
}

func (a *lab) previewLocaleMenu(kind previewMenu) {
	id := "preview-main"
	if kind == previewSecondaryMenu {
		id = "preview-secondary"
	}
	controlRect := func() ui.Rect {
		control := a.preview.toolbar.main.hit
		if kind == previewSecondaryMenu {
			control = a.preview.toolbar.secondary.hit
		}
		return offsetRect(control, a.previewOrigin(), 0)
	}
	anchor := controlRect()
	var selectLocale func(string)
	selectLocale = func(locale string) {
		action := previewPrimaryAction(locale)
		if kind == previewSecondaryMenu {
			action = previewAction{changeSecondary: true, secondaryLocale: locale}
		}
		a.applyPreviewAction(action, a.now)
		a.preview.layoutToolbar()
		if latest := controlRect(); latest.W > 0 {
			anchor = latest
		}
		a.refreshDropdown(id, previewLocaleMenuItems(a.preview.localeEntries(kind), selectLocale), anchor)
	}
	a.openLocaleMenu(id, anchor, a.preview.localeEntries(kind), selectLocale)
}

func (a *lab) openLocaleMenu(id string, anchor ui.Rect, options []previewLocaleEntry, selectLocale func(string)) {
	a.openDropdown(id, anchor, previewLocaleMenuItems(options, selectLocale))
}

func previewLocaleMenuItems(options []previewLocaleEntry, selectLocale func(string)) []menuItem {
	items := make([]menuItem, 0, len(options))
	for _, option := range options {
		items = append(items, menuItem{
			label: option.label, detail: option.detail, checked: option.checked, disabled: option.disabled,
			keepOpen: true, radio: true,
			action: func() { selectLocale(option.locale) },
		})
	}
	return items
}

func (a *lab) previewConditionsMenu() {
	const id = "preview-conditions"
	controlRect := func() ui.Rect {
		return offsetRect(a.preview.toolbar.conditions.hit, a.previewOrigin(), 0)
	}
	anchor := controlRect()
	var refresh func()
	refresh = func() {
		a.preview.layoutToolbar()
		if latest := controlRect(); latest.W > 0 {
			anchor = latest
		}
		a.refreshDropdown(id, a.previewConditionsMenuItems(refresh), anchor)
	}
	a.openDropdown(id, anchor, a.previewConditionsMenuItems(refresh))
}

func (a *lab) previewConditionsMenuItems(refresh func()) []menuItem {
	p := &a.preview
	unknownFalse := p.activeUnknownFalse()
	overrides := p.activeVariables()
	names := p.conditionNames()
	items := make([]menuItem, 0, len(names)+6)
	items = append(items,
		menuItem{label: messages().PreviewConditionsUnknownHeading(), heading: true},
		menuItem{
			label:    messages().PreviewConditionsUnknownTrue(),
			checked:  !unknownFalse,
			keepOpen: true,
			radio:    true,
			action: func() {
				a.applyPreviewAction(previewAction{setUnknownDefault: true, unknownDefault: true}, a.now)
				refresh()
			},
		},
		menuItem{
			label:    messages().PreviewConditionsUnknownFalse(),
			checked:  unknownFalse,
			keepOpen: true,
			radio:    true,
			action: func() {
				a.applyPreviewAction(previewAction{setUnknownDefault: true, unknownDefault: false}, a.now)
				refresh()
			},
		},
	)
	if len(names) > 0 {
		items = append(items, menuItem{separator: true})
		for _, name := range names {
			value := p.conditionValue(name)
			_, overridden := overrides[name]
			var detail string
			switch {
			case overridden && value:
				detail = messages().PreviewConditionsTrueOverride()
			case overridden:
				detail = messages().PreviewConditionsFalseOverride()
			case value:
				detail = messages().PreviewConditionsTrue()
			default:
				detail = messages().PreviewConditionsFalse()
			}
			items = append(items, menuItem{
				label:    name,
				detail:   detail,
				checked:  value,
				keepOpen: true,
				action: func() {
					a.applyPreviewAction(previewAction{toggleCondition: name}, a.now)
					refresh()
				},
			})
		}
	}
	items = append(items,
		menuItem{separator: true},
		menuItem{
			label:    messages().PreviewConditionsResetAll(),
			disabled: len(overrides) == 0 && !unknownFalse,
			action: func() {
				a.applyPreviewAction(previewAction{resetConditions: true}, a.now)
			},
		},
	)
	return items
}

func previewModeLabels() [2]string {
	return [2]string{messages().PreviewTextMode(), messages().PreviewStageMode()}
}

func (p *previewPane) modeControls(c *ui.Context, dt time.Duration) {
	ui.Row(c).Absolute().Top(modeButtonY).Left(p.modeX).Height(modeButtonHeight).AlignItems(ui.Center).Gap(modeButtonGap).Children(func() {
		for i, label := range previewModeLabels() {
			if i > 0 {
				ui.Box(c).Size(previewModeDivider, modeLabelSize).Background(p.palette.rule)
			}
			stage := i == 1
			b := ui.ButtonBase(c).Label(label).KeepFocus().Size(p.toolbar.modeWidths[i], modeButtonHeight).
				Radius(6).Row().AlignItems(ui.Center).Justify(ui.Center)
			active := stage == (p.stage != nil)
			target, period := 0., motion.Control
			switch {
			case active:
				target = 1
			case b.Pressed():
				target, period = .85, motion.Press
			case b.Hovered():
				target, period = .55, motion.Press
			}
			spring := &p.toolbar.modes[i]
			if step(spring, target, dt, period, true, p.reduced || dt == 0) {
				c.AnimationFrame()
			}
			amount := float32(spring.Value)
			b.Background(p.palette.text.Alpha(.10 * amount))
			color := p.palette.text.Alpha(.62 + .38*amount)
			if b.Clicked() && p.selectMode != nil {
				p.selectMode(stage)
			}
			b.Children(func() {
				ui.Text(c, label).Font(interfaceFontFamily()).FontSize(modeLabelSize).TextColor(color).SingleLine().MinWidth(0).Ellipsis("…")
			})
		}
	})
}
