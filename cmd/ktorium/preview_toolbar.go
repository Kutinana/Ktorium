package main

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"ktorium/motion"
)

const (
	previewControlY    float32 = previewBarHeight + (previewBarHeight-dropdownHeight)/2
	previewLanguageGap float32 = 8
	previewModeGap     float32 = 3
	previewModeDivider float32 = 1
	previewModePadding float32 = 8
)

const (
	noPreviewMenu previewMenu = iota
	previewMainMenu
	previewSecondaryMenu
)

type previewMenu uint8

var commonPreviewLocales = []string{"zh", "zh-Hant", "ja", "en", "ko", "fr", "de", "es"}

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
	segments                      []previewLanguage
	track                         ui.Rect
	slider                        rectangleMotion
	slideInitialized              bool
	visibility, height, closeFade motion.Spring
}

func previewLanguageName(locale string) string {
	switch strings.ToLower(locale) {
	case "zh":
		return messages().ScriptLanguageChinese()
	case "zh-hant":
		return messages().ScriptLanguageTraditionalChinese()
	case "ja":
		return messages().ScriptLanguageJapanese()
	case "en":
		return messages().ScriptLanguageEnglish()
	case "ko":
		return messages().ScriptLanguageKorean()
	case "fr":
		return messages().PreviewLanguageFrench()
	case "de":
		return messages().PreviewLanguageGerman()
	case "es":
		return messages().PreviewLanguageSpanish()
	default:
		return locale
	}
}

func (p *previewPane) activeLocale() string {
	if p.requested && (p.waiting || p.errorBar.active) {
		if p.request.Locale != nil {
			return *p.request.Locale
		}
		if len(p.languages) != 0 {
			return p.languages[0]
		}
	}
	return p.locale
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
	font := interfaceFont(12, 16, 400)
	right := max(0, p.width-max(previewSide, p.titleRightInset))
	title := messages().PreviewTitle()
	if section := previewSection(p.request.EntryBlock); section != "" {
		title = messages().PreviewSectionTitle(section)
	}
	// The text/stage switch sits at the right end of the title row.
	t := &p.toolbar
	var modeWidth float32
	for i, label := range previewModeLabels() {
		t.modeWidths[i] = max(40, newPreviewText(label, font, 0, 0, 0).box.W+2*previewModePadding)
		modeWidth += t.modeWidths[i]
	}
	const modeSpacing = 2*previewModeGap + previewModeDivider
	scale := min(1, max(0, right-modeSpacing)/modeWidth)
	for i := range t.modeWidths {
		t.modeWidths[i] *= scale
	}
	p.modeX = max(0, right-modeSpacing-modeWidth*scale)
	p.title = previewSingleLine(title, font, max(0, p.modeX-12-p.left), p.left, (previewBarHeight-16)/2)
	p.historyY = previewBarHeight

	if len(p.languages) < 2 {
		return
	}
	old := *t
	t.main, t.secondary = previewLanguage{}, previewLanguage{}
	t.segments, t.track = nil, ui.Rect{}
	p.historyY += previewBarHeight
	right = p.left + p.columnWidth
	secondary := p.activeSecondaryLocale()
	secondaryLabel := messages().PreviewSecondaryAdd()
	secondaryArrow := secondary != "" && len(p.languages) > 2
	closeSpace := float32(0)
	if secondary != "" {
		secondaryLabel = messages().PreviewSecondaryLanguage(previewLanguageName(secondary))
		closeSpace = 25
		hit := ui.Rect{X: right - closeSpace, Y: previewControlY + 3, W: 22, H: 22}
		label := newPreviewText("×", interfaceFont(10, 14, 400), 0, 0, 0)
		label.box.X, label.box.Y = hit.X+(hit.W-label.box.W)/2, hit.Y+(hit.H-label.box.H)/2
		t.close = previewLanguage{hit: hit, label: label, hover: old.close.hover}
	}
	activeMain := p.activeLocale()
	main := activeMain
	if main == "" {
		main = p.languages[0]
	}
	mainLabel := previewLanguageName(main)
	mainControl := newPreviewLanguage(mainLabel, main, true, p.left, 0, 0, dropdownPadding)
	label := newPreviewLanguage(secondaryLabel, secondary, secondaryArrow, 0, 0, 0, dropdownPadding)
	needed := mainControl.hit.W + label.hit.W + closeSpace + previewLanguageGap
	// Reclaim the two buttons' horizontal padding before truncating either label.
	padding := dropdownPadding
	if needed > p.columnWidth {
		padding = max(6, dropdownPadding-(needed-p.columnWidth+1)/4)
		mainControl = newPreviewLanguage(mainLabel, main, true, p.left, 0, 0, padding)
	}
	mainReserve := min(mainControl.hit.W, (p.columnWidth-previewLanguageGap)/2)
	secondaryLimit := max(1, p.columnWidth-mainReserve-previewLanguageGap-closeSpace)
	label = newPreviewLanguage(secondaryLabel, secondary, secondaryArrow, 0, 0, secondaryLimit, padding)
	label.hit.W += closeSpace
	label.hit.X = right - label.hit.W
	label.label.box.X += label.hit.X
	label.hover = old.secondary.hover
	t.secondary = label

	if len(p.languages) <= 3 && p.columnWidth >= 420 && slices.Contains(p.languages, activeMain) {
		x := p.left + 2
		for _, locale := range p.languages {
			segment := newPreviewLanguage(previewLanguageName(locale), locale, false, x, 48, 0, dropdownPadding)
			segment.hit.Y, segment.hit.H = previewControlY+2, dropdownHeight-4
			for _, previous := range old.segments {
				if previous.locale == locale {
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
	if len(p.languages) < 2 || y >= p.historyY {
		return previewAction{}
	}
	t := &p.toolbar
	if p.activeSecondaryLocale() != "" && t.close.hit.W != 0 && contains(t.close.hit, x, y) {
		return previewAction{changeSecondary: true}
	}
	if t.secondary.hit.W != 0 && contains(t.secondary.hit, x, y) {
		if secondary := p.activeSecondaryLocale(); len(p.languages) == 2 {
			if secondary == "" {
				for _, language := range p.languages {
					if language != p.activeLocale() {
						return previewAction{changeSecondary: true, secondaryLocale: language}
					}
				}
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
			return previewAction{locale: segment.locale}
		}
	}
	return previewAction{}
}

func (p *previewPane) animateToolbarLayout(dt time.Duration) bool {
	t := &p.toolbar
	shown := len(p.languages) >= 2
	target := 0.
	if shown {
		target = float64(previewBarHeight)
	}
	moving := stepVisibility(&t.visibility, shown, dt, p.reduced)
	moving = step(&t.height, target, dt, motion.Layout, false, p.reduced) || moving
	moving = stepVisibility(&t.closeFade, shown && p.activeSecondaryLocale() != "", dt, p.reduced) || moving
	p.historyY = previewBarHeight + float32(t.height.Value)
	if !shown && t.visibility.Value == 0 {
		t.main, t.secondary, t.close = previewLanguage{}, previewLanguage{}, previewLanguage{}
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
		hover := over && y < p.historyY && len(p.languages) >= 2 && enabled && control.hit.W > 0 && contains(control.hit, x, y)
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
	animateHover(&t.main, true)
	closeHovered := over && p.activeSecondaryLocale() != "" && t.close.hit.W > 0 && contains(t.close.hit, x, y)
	animateHover(&t.secondary, !closeHovered && (p.activeSecondaryLocale() == "" || len(p.languages) > 2))
	animateHover(&t.close, true)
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
	if t.secondary.hit.W == 0 {
		return
	}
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
		alpha *= float32(t.closeFade.Value)
		drawBox(t.close.hit, pal.text.Alpha(.10*float32(t.close.hover.Value)), 11, ui.Color{})
		paintPreviewText(out, t.close.label, viewport.X, viewport.Y, pal.speaker.Alpha(alpha))
	}
}

func (p *previewPane) localeEntries(kind previewMenu) []previewLocaleEntry {
	main, secondary := p.activeLocale(), p.activeSecondaryLocale()
	entries := make([]previewLocaleEntry, 0, len(p.languages))
	for _, locale := range p.languages {
		entry := previewLocaleEntry{locale: locale, label: previewLanguageName(locale)}
		if kind == previewMainMenu {
			entry.checked = locale == main
		} else {
			entry.checked, entry.disabled = locale == secondary, locale == main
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
		action := previewAction{locale: locale}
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

func previewModeLabels() [2]string {
	return [2]string{messages().PreviewTextMode(), messages().PreviewStageMode()}
}

func (p *previewPane) modeControls(c *ui.Context, dt time.Duration) {
	ui.Row(c).Absolute().Top(5).Left(p.modeX).Height(26).AlignItems(ui.Center).Gap(previewModeGap).Children(func() {
		for i, label := range previewModeLabels() {
			if i > 0 {
				ui.Box(c).Size(previewModeDivider, 11).Background(p.palette.rule)
			}
			stage := i == 1
			b := ui.ButtonBase(c).Label(label).KeepFocus().Size(p.toolbar.modeWidths[i], 26).Padding(0, previewModePadding).
				Radius(6).AlignItems(ui.Center).Justify(ui.Center)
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
				ui.Text(c, label).Font(interfaceFontFamily()).FontSize(12).TextColor(color).SingleLine().MinWidth(0)
			})
		}
	})
}
