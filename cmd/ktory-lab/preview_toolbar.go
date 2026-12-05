package main

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"ktory-lab/motion"
)

const (
	previewControlY    float32 = previewBarHeight + (previewBarHeight-dropdownHeight)/2
	previewSlidePeriod         = 120 * time.Millisecond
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
	modes                  [2]motion.Spring
	main, secondary, close previewLanguage
	segments               []previewLanguage
	track                  ui.Rect
	slider                 rectangleMotion
	slideInitialized       bool
}

func previewLanguageName(locale string) string {
	switch strings.ToLower(locale) {
	case "zh":
		return "中文"
	case "zh-hant":
		return "繁體中文"
	case "ja":
		return "日本語"
	case "en":
		return "English"
	case "ko":
		return "한국어"
	case "fr":
		return "Français"
	case "de":
		return "Deutsch"
	case "es":
		return "Español"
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
	right := min(p.left+p.columnWidth, p.width-p.titleRightInset)
	title := "试读"
	if section := previewSection(p.request.EntryBlock); section != "" {
		title += " · " + section
	}
	// The text/stage switch sits at the right end of the title row.
	p.modeX = max(p.left, right-83)
	p.title = previewSingleLine(title, font, max(0, p.modeX-12-p.left), p.left, (previewBarHeight-16)/2)
	p.historyY = previewBarHeight

	t := &p.toolbar
	old := *t
	t.main, t.secondary, t.close = previewLanguage{}, previewLanguage{}, previewLanguage{}
	t.segments, t.track = nil, ui.Rect{}
	if len(p.languages) < 2 {
		t.slideInitialized = false
		return
	}
	p.historyY += previewBarHeight
	right = p.left + p.columnWidth
	secondary := p.activeSecondaryLocale()
	secondaryLabel := "+ 对照"
	secondaryArrow := secondary != "" && len(p.languages) > 2
	closeSpace := float32(0)
	if secondary != "" {
		secondaryLabel = "对照 · " + previewLanguageName(secondary)
		closeSpace = 25
		hit := ui.Rect{X: right - closeSpace, Y: previewControlY + 3, W: 22, H: 22}
		label := newPreviewText("×", interfaceFont(10, 14, 400), 0, 0, 0)
		label.box.X, label.box.Y = hit.X+(hit.W-label.box.W)/2, hit.Y+(hit.H-label.box.H)/2
		t.close = previewLanguage{hit: hit, label: label, hover: old.close.hover}
	}
	label := newPreviewLanguage(secondaryLabel, secondary, secondaryArrow, 0, 0, p.columnWidth/2-closeSpace)
	label.hit.W += closeSpace
	label.hit.X = right - label.hit.W
	label.label.box.X += label.hit.X
	label.hover = old.secondary.hover
	t.secondary = label

	main := p.activeLocale()
	if len(p.languages) <= 3 && p.columnWidth >= 420 && slices.Contains(p.languages, main) {
		x := p.left + 2
		for _, locale := range p.languages {
			segment := newPreviewLanguage(previewLanguageName(locale), locale, false, x, 48, 0)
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
		if x+2+8 <= label.hit.X {
			t.track = ui.Rect{X: p.left, Y: previewControlY, W: x + 2 - p.left, H: dropdownHeight}
			return
		}
		t.segments = nil
	}
	t.slideInitialized = false
	if main == "" {
		main = p.languages[0]
	}
	t.main = newPreviewLanguage(previewLanguageName(main), main, true, p.left, 0, label.hit.X-p.left-8)
	t.main.hover = old.main.hover
}

func newPreviewLanguage(value, locale string, arrow bool, x, minimum, limit float32) previewLanguage {
	label, width := languageButtonLabel(value, arrow, minimum, limit)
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
	t := &p.toolbar
	if t.close.hit.W != 0 && contains(t.close.hit, x, y) {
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

func (p *previewPane) animateToolbar(dt time.Duration, x, y float32, over bool) bool {
	t := &p.toolbar
	moving := false
	animateHover := func(control *previewLanguage, enabled bool) {
		hover := over && enabled && control.hit.W > 0 && contains(control.hit, x, y)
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
	closeHovered := over && t.close.hit.W > 0 && contains(t.close.hit, x, y)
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
		moving = step(&t.slider.left, float64(segment.hit.X), elapsed, previewSlidePeriod, false, snap) || moving
		moving = step(&t.slider.top, float64(segment.hit.Y), elapsed, previewSlidePeriod, false, snap) || moving
		moving = step(&t.slider.right, float64(segment.hit.X+segment.hit.W), elapsed, previewSlidePeriod, false, snap) || moving
		moving = step(&t.slider.bottom, float64(segment.hit.Y+segment.hit.H), elapsed, previewSlidePeriod, false, snap) || moving
	}
	return moving
}

func (p *previewPane) drawToolbar(out *ui.Painter, viewport ui.Rect) {
	t, pal := &p.toolbar, p.palette
	drawBox := func(rect ui.Rect, fill ui.Color, radius float32, border ui.Color) {
		rect = offsetRect(rect, viewport.X, viewport.Y)
		out.Fill(rect, fill, radius)
		if border != (ui.Color{}) {
			out.Stroke(rect, border, radius, 1)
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
			paintPreviewText(out, segment.label, viewport.X, viewport.Y, color)
		}
	}
	if t.main.hit.W > 0 {
		paintLanguageDropdown(out, offsetRect(t.main.hit, viewport.X, viewport.Y), t.main.relativeLabel(), float32(t.main.hover.Value), pal)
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
	paintLanguageLabel(out, offsetRect(t.secondary.hit, viewport.X, viewport.Y), t.secondary.relativeLabel(), t.secondary.arrow, color)
	if t.close.hit.W != 0 {
		drawBox(t.close.hit, pal.text.Alpha(.10*float32(t.close.hover.Value)), 11, ui.Color{})
		paintPreviewText(out, t.close.label, viewport.X, viewport.Y, pal.speaker)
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
				entry.detail = "主语言"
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
		return offsetRect(control, a.editorWidth+dividerWidth, 0)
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

func (p *previewPane) modeControls(c *ui.Context, dt time.Duration) {
	ui.Row(c).Absolute().Top(5).Left(p.modeX).Height(26).AlignItems(ui.Center).Gap(3).Children(func() {
		for i, label := range []string{"文字", "舞台"} {
			if i > 0 {
				ui.Box(c).Size(1, 11).Background(p.palette.rule)
			}
			stage := i == 1
			b := ui.ButtonBase(c).Label(label).KeepFocus().Size(40, 26).Radius(6).AlignItems(ui.Center).Justify(ui.Center)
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
			b.Children(func() { ui.Text(c, label).FontSize(12).TextColor(color) })
		}
	})
}
