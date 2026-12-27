package main

import (
	"fmt"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/locale"
	"ktorium/motion"
)

func (a *lab) renderEditorBars(c *ui.Context, width float32, pal palette) float32 {
	var bars float32
	reduced := a.reduceMotion(c)
	translation := a.viewMode() == ktory.TranslationMode
	translationTarget := 0.
	if translation {
		translationTarget = 42
	}
	if step(&a.chrome.translationHeight, translationTarget, a.frameDelta(), motion.Layout, false,
		reduced || a.previousFrame.IsZero()) {
		c.AnimationFrame()
	}
	if stepVisibility(&a.chrome.translationFade, translation, a.frameDelta(), reduced || a.previousFrame.IsZero()) {
		c.AnimationFrame()
	}
	if h := float32(a.chrome.translationHeight.Value); h > 0 {
		ui.Box(c).Key("translation-bar").Width(width).Height(h).Shrink(0).Clip().
			Opacity(float32(a.chrome.translationFade.Value)).IgnoreInput(!translation).AccessHidden(!translation).
			Children(func() { a.renderTranslationBar(c, width, pal) })
		bars += h
	}
	if a.webExport.previewURL != "" && !a.webExport.dialog.open {
		a.renderWebPreviewStatus(c, pal, width)
		bars += 40
	}
	if a.files.translationRecovery.needsRecovery() && !a.files.translationReport.open {
		a.renderTranslationRecoveryStatus(c, pal, width)
		bars += 40
	}
	noticeTarget := 0.
	if a.files.notice != nil {
		a.chrome.notice = a.files.notice
		noticeTarget = 40
	}
	if step(&a.chrome.noticeHeight, noticeTarget, a.frameDelta(), motion.Layout, false, reduced) {
		c.AnimationFrame()
	}
	if stepVisibility(&a.chrome.noticeFade, a.files.notice != nil, a.frameDelta(), reduced) {
		c.AnimationFrame()
	}
	if h := float32(a.chrome.noticeHeight.Value); h > 0 {

		a.renderFileNotice(c, width, h, pal)
		bars += h
	} else if a.files.notice == nil {
		a.chrome.notice = nil
	}
	if h := a.search.height(c, a.frameDelta(), reduced); h > 0 {
		ui.Box(c).Width(width).Height(h).Shrink(0).Clip().Children(func() {
			a.searchBar(c, width, pal)
		})
		bars += h
	}
	return bars
}

func (a *lab) renderFileNotice(c *ui.Context, width, height float32, pal palette) {
	n := a.chrome.notice
	barWidth := max(float32(0), width-32)
	row := ui.Row(c).Size(barWidth, height).Shrink(0).Clip().Opacity(float32(a.chrome.noticeFade.Value)).
		IgnoreInput(a.files.notice == nil).AccessHidden(a.files.notice == nil)
	if n == nil {
		return
	}
	fill := untranslatedColor(pal.dark).Alpha(.12)
	if n.Error {
		fill = errorInk(pal.dark).Alpha(.10)
	}
	row.Children(func() {
		ui.Row(c).Size(barWidth, 32).Radius(8).Padding(0, 8).Gap(4).Background(fill).AlignItems(ui.Center).Children(func() {
			ui.Text(c, n.Text).FontSize(13).TextColor(pal.text).MinWidth(0).SingleLine().Grow(1)
			for _, action := range n.Actions {
				barButton(c, action.Label, pal, false, action.Run)
			}
			if n.Dismissible {
				barButton(c, "×", pal, false, func() {
					if n.onDismiss != nil {
						n.onDismiss()
					}
					a.files.notice = nil
				})
			}
		})
	})
}

func barButton(c *ui.Context, label string, pal palette, primary bool, action func()) ui.Element {
	b := ui.ButtonBase(c).Label(label).KeepFocus().Height(30).Padding(0, 8).Radius(8).Shrink(0).
		Row().AlignItems(ui.Center).Justify(ui.Center)
	color := pal.text
	if primary {
		color = pal.paper
		b.Background(pal.text)
	} else if b.Hovered() {
		b.Background(pal.text.Alpha(.08))
	}
	b.OnClick(action)
	b.Children(func() { ui.Text(c, label).FontSize(13).TextColor(color).SingleLine() })
	return b
}

const actionToastHold = 5 * time.Second

func (a *lab) renderToast(c *ui.Context, height float32, pal palette) {
	a.renderToastAt(c, a.editorWidth, height, pal)
}

func (a *lab) renderToastAt(c *ui.Context, width, height float32, pal palette) {
	toast := &a.files.toast
	if toast.Text == "" {
		a.chrome.toastMotion = overlayMotion{}
		return
	}
	if toast.Valid != nil && !toast.Valid() {
		toast.Actions, toast.Valid = nil, nil
	}
	open := toast.Until.IsZero() || a.now.Before(toast.Until)
	opacity, slide := a.animateOverlay(c, &a.chrome.toastMotion, open, 6)
	if opacity == 1 && toast.Until.IsZero() {
		toast.Until = a.now.Add(toast.Hold)
	}
	if wait := toast.Until.Sub(a.now); wait > 0 {
		c.After(wait)
	}
	if !open && opacity == 0 {
		a.files.toast = fileToast{}
		return
	}

	ui.Row(c).Absolute().Top(height - statusHeight - 12 - 30 + float32(slide)).Left(a.projectSidebarWidth()).Width(width).
		Height(30).Justify(ui.Center).PassThrough().Role(ui.RoleNone).Children(func() {
		ui.Row(c).Height(30).MaxWidth(max(0, width-32)).Padding(0, 12).Gap(6).Radius(8).AlignItems(ui.Center).
			Background(popupFill(pal)).Border(1, pal.text.Alpha(.10)).Opacity(float32(opacity)).Children(func() {
			ui.Text(c, toast.Text).FontSize(13).TextColor(pal.text).SingleLine().MinWidth(0).Tooltip(toast.Text)
			if open {
				for _, action := range toast.Actions {
					barButton(c, action.Label, pal, false, action.Run)
				}
			}
		})
	})
}

func (a *lab) renderFileConfirmation(c *ui.Context, width, height float32, pal palette) {
	n := a.files.confirm
	if n != nil {
		a.chrome.dialog = n
	}
	alpha, offset := a.animateOverlay(c, &a.chrome.dialogMotion, n != nil, -8)
	if a.chrome.dialog == nil || n == nil && alpha == 0 {
		a.chrome.dialog = nil
		return
	}
	model := a.chrome.dialog
	veil := float32(.20)
	if pal.dark {
		veil = .30
	}
	ui.Overlay(c, func() {
		applicationBackdrop(c, width, height, ui.RGBA(0, 0, 0, veil*alpha), n != nil, func() {}).Children(func() {
			w := min(float32(360), width-20)
			inner := max(1, w-32)
			titleText := newPreviewText(model.Title, interfaceFont(15, 21, 400), inner, 0, 0)
			bodyHeight := titleText.box.H
			if model.Detail != "" {
				detailText := newPreviewText(model.Detail, interfaceFont(13, 18, 400), inner, 0, 0)
				bodyHeight += 8 + detailText.box.H
			}
			h := min(height-24, max(float32(138), 16+bodyHeight+20+30+16))
			ui.Column(c).Key("file-confirmation").Absolute().Left((width-w)/2).Top((height-h)/2).Size(w, h).
				Translate(0, offset).Opacity(alpha).IgnoreInput(n == nil).AccessHidden(n == nil).Radius(12).Background(popupFill(pal)).
				Shadow(0, 2, 24, 0, ui.RGBA(0, 0, 0, .14)).Padding(16).Gap(8).
				Role(ui.RoleDialog).Focusable().AutoFocus().FocusRing(false).Label(model.Title).HandleInput(a.overlayKey).Children(func() {
				ui.Text(c, model.Title).FontSize(15).TextColor(pal.text).MinWidth(0)
				if model.Detail != "" {
					ui.Text(c, model.Detail).FontSize(13).TextColor(pal.speaker).MinWidth(0)
				}
				ui.Box(c).Grow(1)
				ui.Row(c).Height(30).Gap(6).Children(func() {
					if model.recoveryDiscard != nil {
						barButton(c, messages().RecoveryDiscard(), pal, false, func() { a.answerFileConfirmation(fileDiscard) })
					} else if model.Discard {
						barButton(c, messages().FileDiscard(), pal, false, func() { a.answerFileConfirmation(fileDiscard) })
					}
					ui.Box(c).Grow(1)
					if model.recoveryDiscard == nil {
						barButton(c, messages().SettingsCancel(), pal, false, func() { a.answerFileConfirmation(fileCancel) })
					}
					barButton(c, model.Primary, pal, true, func() { a.answerFileConfirmation(fileProceed) })
				})
			})
		})
	})
}

type manuscriptCounts struct {
	editor            *ktory.Editor
	revision          uint64
	language, words   string
	translated, total int
}

func (a *lab) currentManuscriptCounts() *manuscriptCounts {
	e, counts := a.doc.Editor, &a.manuscriptCounts
	revision, language := e.ProjectionRevision(), currentInterfaceLanguage()
	if counts.editor != e || counts.revision != revision || counts.language != language {
		translated, total := e.TranslationProgress()
		*counts = manuscriptCounts{editor: e, revision: revision, language: language,
			words: counted("statusWordCount", e.WordCount()), translated: translated, total: total}
	}
	return counts
}

func (a *lab) renderTranslationBar(c *ui.Context, width float32, pal palette) {
	content := manuscriptWidthFor(width, ktory.TranslationMode, a.files.state.Settings.PaperWidth)
	from, to := a.doc.Editor.TranslationLanguages()
	counts := a.currentManuscriptCounts()
	progress, total := counts.translated, counts.total
	color := pal.speaker
	ui.Box(c).Size(width, 42).Shrink(0).Children(func() {
		ui.Row(c).Absolute().Left(manuscriptLeft(width, content)).Top(0).Size(content, 34).
			Gap(8).AlignItems(ui.Center).Children(func() {
			languageBarLabel(c, messages().TranslationFrom(), color)
			a.translationDropdown(c, false, from, content*.25, pal)
			languageBarLabel(c, messages().TranslationTo(), color)
			a.translationDropdown(c, true, to, content*.25, pal)
			ui.Box(c).Grow(1)
			if to == "" {
				a.translationSettingsButton(c, pal)
				return
			}
			label := messages().ScriptLanguageProgress(strconv.Itoa(progress), strconv.Itoa(total))
			if progress == total {
				label = messages().TranslationComplete()
			} else if content < 400 {
				label = fmt.Sprintf("%d/%d", progress, total)
			}
			ui.Text(c, label).FontSize(13).TextColor(color).SingleLine().MinWidth(0)
			if content >= 400 {
				button, hint := messages().ShortcutTranslationNextUntranslated(), "F8"
				if content < 490 {
					button, hint = "↓", messages().TranslationNextHint()
				}
				barButton(c, button, pal, false, func() { a.moveUntranslated(false) }).
					Disabled(progress == total).Tooltip(hint)
			}
			a.translationSettingsButton(c, pal)
		})
	})
}

func (a *lab) translationSettingsButton(c *ui.Context, pal palette) {
	barButton(c, messages().ScriptTranslationSettings(), pal, false, func() {
		a.rememberPaletteCommand("script.languages")
		a.openSettingsPage("languages", "")
	})
}

func languageBarLabel(c *ui.Context, value string, color ui.Color) {
	label := languageLabel(value, 0)
	ui.Box(c).Size(label.box.W, dropdownHeight).Shrink(0).Role(ui.RoleText).Label(value).
		Draw(func(out *ui.Painter, box ui.Rect) { paintLanguageLabel(out, box, label, false, color) })
}

func (a *lab) translationDropdown(c *ui.Context, target bool, locale string, limit float32, pal palette) {
	label, id := translationLanguageName(locale, target), "translate-from"
	if target {
		id = "translate-to"
	}
	text, width := languageButtonLabel(label, true, 0, limit, dropdownPadding)
	b := ui.ButtonBase(c).Label(label).KeepFocus().Size(width, dropdownHeight).Shrink(0)
	hover := float32(0)
	if b.Hovered() {
		hover = 1
		if languageLabel(label, 0).box.W > text.box.W {
			b.Tooltip(label)
		}
	}
	b.Draw(func(out *ui.Painter, box ui.Rect) {
		paintLanguageDropdown(out, box, text, hover, 1, pal)
	})
	if b.Clicked() {
		a.openDropdown(id, b.Bounds(), a.translationMenu(id, target))
	}
}

func (a *lab) translationMenu(id string, target bool) []menuItem {
	e := a.doc.Editor
	from, to := e.TranslationLanguages()
	items := make([]menuItem, 0, len(e.Script.Languages)+len(commonLanguages)+1)
	if !target {
		items = append(items, a.translationMenuItem(id, false, "", from, to))
	}
	seen := make(map[string]bool)
	for _, tag := range e.Script.Languages {
		code := locale.Normalize(tag)
		if seen[code] || locale.LegacyChinese(code) {
			continue
		}
		seen[code] = true
		if !target || !locale.Equal(code, from) {
			items = append(items, a.translationMenuItem(id, target, code, from, to))
		}
	}
	if target {
		hasCommon := false
		for _, code := range commonLanguages {
			if seen[code] {
				continue
			}
			if !hasCommon && len(items) > 0 {
				items = append(items, menuItem{separator: true})
			}
			hasCommon = true
			items = append(items, a.translationMenuItem(id, true, code, from, to))
		}
	}
	return items
}

func (a *lab) translationMenuItem(id string, target bool, code, from, to string) menuItem {
	current := from
	if target {
		current = to
	}
	return menuItem{label: translationLanguageName(code, target), checked: locale.Equal(current, code), keepOpen: true, radio: true, action: func() {
		switch {
		case code != "" && (target && locale.Equal(code, from) || !target && locale.Equal(code, to)):
			from, to = to, from
		case target:
			to = code
		default:
			from = code
		}
		a.doc.Editor.SetTranslationLanguages(from, to)
		from, to = a.doc.Editor.TranslationLanguages()
		a.setTranslationPreview(true, from, to, a.now)
		a.refreshDropdown(id, a.translationMenu(id, target))
	}}
}

func translationLanguageName(locale string, target bool) string {
	if locale != "" {
		return scriptLanguageName(locale)
	}
	if target {
		return messages().TranslationChooseLanguage()
	}
	return messages().TranslationOriginal()
}

func (a *lab) moveUntranslated(backward bool) {
	if a.doc.Editor.NextUntranslated(backward) {
		a.paperRef.Focus()
		a.paper.manual = time.Time{}
		a.paper.verticalSet = false
		a.paper.userAction(a.now, false)
	}
}
