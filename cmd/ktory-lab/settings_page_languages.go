package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
	"ktory-lab/locales"
)

type scriptLanguagePage struct {
	editor         *ktory.Editor
	text, language string
	coreLine       int
	coreReason     string
	codes          []string
	model          scriptLanguageModel
	translations   []scriptTranslationSummary
	dialog         scriptLanguageDialog
}

type scriptTranslationSummary struct {
	code                       string
	translated, total, removal int
}

type scriptLanguageDialog struct {
	open, invalid, focus        bool
	motion                      overlayMotion
	title, value, page, preedit string
	choose                      func(string)
	editor                      *ktory.Editor
}

func scriptLanguageMessage(key string, args map[string]any) string {
	return locales.Catalog.Format(currentInterfaceLanguage(), key, args)
}

func (a *lab) scriptLanguageCoreIssue() (int, string) {
	if line := a.preview.errorBar.issue.Line; line > 0 {
		if reason := a.scriptSettingsDiagnostic(line); reason != "" {
			return line, reason
		}
	}
	return 0, ""
}

func (a *lab) refreshScriptLanguagePage() {
	s := &a.settingsPage.languages
	e := a.doc.Editor
	original, codes := a.scriptSettingsLanguages()
	line, reason := a.scriptLanguageCoreIssue()
	if s.editor == e && s.text == e.Text && s.language == currentInterfaceLanguage() &&
		s.coreLine == line && s.coreReason == reason && slices.Equal(codes, s.codes) {
		return
	}
	s.editor, s.text, s.language = e, e.Text, currentInterfaceLanguage()
	s.coreLine, s.coreReason, s.codes = line, reason, codes
	s.model = readScriptLanguageModel(e, a.scriptSettingsDiagnostic)
	s.translations = s.translations[:0]
	for _, code := range codes {
		if strings.EqualFold(code, original) || strings.EqualFold(code, s.model.file.value(scriptOriginalLanguage)) {
			continue
		}
		translated, total := e.TranslationProgressFor(code)
		removal := e.TranslationRemovalCount(code, line)
		if translated != 0 || removal != 0 {
			s.translations = append(s.translations, scriptTranslationSummary{code, translated, total, removal})
		}
	}
}

func (a *lab) scriptLanguageSettings(c *ui.Context, pal palette, width float32, content *settingsContent) {
	a.refreshScriptLanguagePage()
	page := a.settingsPage
	s := &page.languages
	if page.child != 0 {
		section := a.settingsLanguageSection(page.child)
		if section == nil {
			return
		}
		for field := scriptOriginalLanguage; field < scriptLanguageFieldCount; field++ {
			resolved := s.model.file.value(field)
			if resolved == "" && field == scriptOriginalLanguage && !a.doc.Editor.Script.HasDefaultLanguage {
				resolved = a.doc.Editor.Script.Language
			}
			a.scriptLanguageRow(c, pal, width, content, section, page.child, field, resolved)
		}
		id := page.child
		content.space(16)
		content.add("script-language-section-jump", 24, func() {
			a.settingTextButton(c, pal, "script-language-section-jump", tr("settingsGoToSection"), func() {
				a.jumpToScriptLine(a.doc.Editor.SourceLineIndex(id) + 1)
			})
		})
		return
	}
	content.heading(c, pal, tr("scriptLanguageWhole"))
	for field := scriptOriginalLanguage; field < scriptLanguageFieldCount; field++ {
		a.scriptLanguageRow(c, pal, width, content, &s.model.file, 0, field, "")
	}
	if len(s.model.sections) > 0 {
		content.space(20)
		content.heading(c, pal, tr("scriptLanguageSections"))
		for i := range s.model.sections {
			section := &s.model.sections[i]
			id := a.doc.Editor.SourceLineID(section.line - 1)
			key := fmt.Sprintf("script-language-section-%d", id)
			summary := tr("scriptLanguageInherit")
			if count := sectionLanguageOverrideCount(section); count > 0 {
				summary = scriptLanguageMessage("settingsSectionOverrides", map[string]any{"count": count})
			}
			content.add(key, 36, func() {
				a.settingsNavigationRow(c, pal, width, key, section.name, summary, false, func() {
					a.navigateSettings(settingsTarget{category: "languages", child: id}, 1, key)
				})
			})
		}
	}
	content.space(20)
	content.heading(c, pal, tr("scriptLanguageTranslations"))
	for _, translation := range s.translations {
		a.scriptTranslationRow(c, pal, width, content, translation)
	}
	const buttonKey = "script-add-translation"
	label, help := tr("scriptLanguageAddTranslation"), tr("scriptLanguageAddHelp")
	text := newPreviewText(help, interfaceFont(12, 18, 400), width, 0, 0)
	content.add(buttonKey, 38+text.box.H, func() {
		button := a.scriptLanguageButton(c, pal, buttonKey, label, label, settingButtonWidth(c, settingAction{name: label}), false, false, false)
		button.AlignSelf(ui.End)
		a.bindSettingsMenu(buttonKey, button, a.scriptAddTranslationMenu())
		ui.Box(c).Height(6)
		settingsFormText(c, help, text, width, pal.speaker.Alpha(.75))
	})
}

func sectionLanguageOverrideCount(section *scriptLanguageScope) int {
	count := 0
	for field := scriptOriginalLanguage; field < scriptLanguageFieldCount; field++ {
		if section.value(field) != "" {
			count++
		}
	}
	return count
}

func (a *lab) settingsLanguageSection(id int) *scriptLanguageScope {
	a.refreshScriptLanguagePage()
	sections := a.settingsPage.languages.model.sections
	line := a.doc.Editor.SourceLineIndex(id) + 1
	for i := range sections {
		if sections[i].line == line {
			return &sections[i]
		}
	}
	return nil
}

func (a *lab) scriptLanguageRow(c *ui.Context, pal palette, width float32, content *settingsContent,
	scope *scriptLanguageScope, sectionID int, field scriptLanguageField, resolved string) {
	name := tr(scriptLanguageFields[field].label)
	value := scope.value(field)
	detail := ""
	key := "script-language-file-" + scriptLanguageFields[field].name
	implicit := sectionID == 0 && field == scriptOriginalLanguage && value == "" && !a.doc.Editor.Script.HasDefaultLanguage &&
		strings.EqualFold(a.doc.Editor.Script.Language, "zh")
	if sectionID != 0 {
		key = fmt.Sprintf("script-language-section-%d-%s", sectionID, scriptLanguageFields[field].name)
	} else {
		switch {
		case field == scriptPrimaryLanguage:
			detail = tr("scriptLanguagePrimaryHelp")
		case field == scriptSecondaryLanguage:
			detail = tr("scriptLanguageSecondaryHelp")
		case implicit:
			detail = tr("scriptLanguageOriginalImplicit")
		case value == "":
			detail = tr("scriptLanguageOriginalNone")
		default:
			detail = tr("scriptLanguageOriginalDeclared")
		}
	}
	disabled := scope.hasIssue(field)
	inherited := sectionID != 0 && value == ""
	label := scriptLanguageLabel(value)
	if value == "" {
		label = scriptLanguageUnset(sectionID != 0, field)
		if inherited && resolved != "" {
			label = scriptLanguageMessage("scriptLanguageInherited", map[string]any{"language": resolved})
		}
	}
	dropdownWidth := settingsDropdownWidth(c, label)
	var footer func()
	if implicit && !disabled {
		footer = func() {
			a.settingTextButton(c, pal, key+"-chinese", tr("scriptLanguageWriteChinese"), func() {
				a.writeScriptLanguage(0, scriptOriginalLanguage, "zh")
			})
		}
	}
	a.settingsFormRow(c, pal, width, content, settingRow{id: key, name: name, detail: detail}, dropdownWidth, 28,
		width < 320, false, field != scriptOriginalLanguage, func() {
			a.settingsDropdown(c, pal, key, name, label, dropdownWidth, inherited, disabled,
				a.scriptLanguageMenu(sectionID, field, value, resolved))
		}, footer)
	a.scriptLanguageErrors(c, pal, width, content, scope.declarations[field])
}

func (a *lab) scriptLanguageErrors(c *ui.Context, pal palette, width float32, content *settingsContent, declarations []scriptLanguageDeclaration) {
	for _, declaration := range declarations {
		if declaration.issue == "" {
			continue
		}
		id := a.doc.Editor.SourceLineID(declaration.line - 1)
		label := scriptLanguageMessage("scriptSpeakerGoToLine", map[string]any{"line": declaration.line})
		message := scriptLanguageMessage("scriptSpeakerLineError", map[string]any{"line": declaration.line, "reason": declaration.issue})
		measure := newPreviewText(message, interfaceFont(13, 18, 400), max(1, width-20), 0, 0)
		height := measure.box.H + 44
		key := fmt.Sprintf("script-language-error-%d", id)
		content.add(key, height+6, func() {
			ink := errorInk(pal.dark)
			ui.Column(c).Size(width, height).Radius(8).Padding(8, 10).Gap(4).Background(ink.Alpha(.08)).Children(func() {
				ui.Text(c, message).FontSize(13).FixedLineHeight(18).TextColor(ink)
				a.settingTextButton(c, pal, key+"-jump", label, func() { a.jumpToScriptLine(a.doc.Editor.SourceLineIndex(id) + 1) })
			})
		})
	}
}

func scriptLanguageUnset(section bool, field scriptLanguageField) string {
	if section {
		return tr("settingsInheritScript")
	}
	if field == scriptOriginalLanguage {
		return tr("scriptLanguageNone")
	}
	return tr("scriptLanguageUnfixed")
}

func (a *lab) scriptLanguageButton(c *ui.Context, pal palette, key, name, label string, width float32, arrow, italic, disabled bool) ui.Element {
	if arrow {
		name += " · " + label
	}
	button := ui.ButtonBase(c).Key(key).Label(name).Size(width, 28).PaddingX(12).Radius(8).Shrink(0).
		Border(1, pal.text.Alpha(.15)).AlignSelf(ui.Start).Disabled(disabled).
		Bind(a.settingsPage.control(key)).HandleInput(a.handleApplicationOverlayKey)
	if button.Hovered() {
		button.Background(pal.text.Alpha(.08))
	}
	if arrow {
		settingDropdownChevron(button, pal.speaker)
	}
	ink := pal.text
	if italic || disabled {
		ink = pal.speaker
	}
	button.Row().Gap(4).AlignItems(ui.Center).Children(func() {
		text := ui.Text(c, label).FontSize(13).TextColor(ink).MinWidth(0).SingleLine()
		if italic {
			text.Italic()
		}
		if arrow {
			text.Grow(1)
		}
	})
	return button
}

func (a *lab) scriptLanguageMenu(sectionID int, field scriptLanguageField, value, resolved string) []menuItem {
	choose := func(code string) { a.writeScriptLanguage(sectionID, field, code) }
	item := func(label, code string) menuItem {
		return menuItem{label: label, checked: strings.EqualFold(value, code), radio: true, action: func() { choose(code) }}
	}
	unset := scriptLanguageUnset(sectionID != 0, field)
	if sectionID != 0 && resolved != "" {
		unset = scriptLanguageMessage("scriptLanguageInherited", map[string]any{"language": resolved})
	}
	items := []menuItem{item(unset, "")}
	if field == scriptSecondaryLanguage {
		items = append(items, item(tr("scriptLanguageOff"), "off"))
	}
	for _, code := range scriptCommonLanguages {
		items = append(items, item(scriptLanguageLabel(code), code))
	}
	_, other := a.scriptSettingsLanguages()
	other = append(other, value)
	seen := slices.Clone(scriptCommonLanguages)
	for _, code := range other {
		if validScriptLanguage(code) && !slices.ContainsFunc(seen, func(known string) bool { return strings.EqualFold(known, code) }) {
			seen = append(seen, code)
			items = append(items, item(scriptLanguageLabel(code), code))
		}
	}
	items = append(items, menuItem{label: tr("scriptLanguageOther"), action: func() {
		a.openScriptLanguageDialog(tr("scriptLanguageCode"), "", choose)
	}})
	return items
}

func (a *lab) scriptTranslationRow(c *ui.Context, pal palette, width float32, content *settingsContent, summary scriptTranslationSummary) {
	key := "script-translation-" + strings.ToLower(summary.code)
	progress := scriptLanguageMessage("scriptLanguageProgress", map[string]any{"translated": summary.translated, "total": summary.total})
	content.add(key, 84, func() {
		ui.Column(c).Size(width, 84).PaddingY(6).Gap(6).
			BorderWidth(1, 0, 0, 0).BorderColor(pal.text.Alpha(.08)).Children(func() {
			ui.Row(c).Width(width).Height(24).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, scriptLanguageName(summary.code)).FontSize(13).TextColor(pal.text).SingleLine().MinWidth(0).Grow(1)
				ui.Text(c, progress).FontSize(12).TextColor(pal.speaker).SingleLine().TextAlign(ui.End).Shrink(0)
			})
			fraction := float32(0)
			if summary.total > 0 {
				fraction = float32(summary.translated) / float32(summary.total)
			}
			ui.Box(c).Size(width, 4).Radius(2).Role(ui.RoleNone).Background(pal.text.Alpha(.12)).Draw(func(out *ui.Painter, box ui.Rect) {
				if fraction > 0 {
					box.W *= fraction
					out.Fill(box, pal.text, 2)
				}
			})
			ui.Row(c).Width(width).Height(28).Gap(8).AlignItems(ui.Center).Justify(ui.End).Children(func() {
				a.settingButton(c, pal, key+"-goto", settingAction{
					name: tr("scriptLanguageTranslate"), run: func() { a.goToScriptTranslation(summary.code) },
				})
				disabled := summary.removal == 0
				label := tr("scriptLanguageDeleteTranslations")
				button := ui.ButtonBase(c).Key(key + "-delete").Label(label).Height(24).Disabled(disabled).
					Bind(a.settingsPage.focusControl(key+"-delete", disabled)).HandleInput(a.handleApplicationOverlayKey)
				ink, hover := errorInk(pal.dark), button.Hovered()
				if disabled {
					ink = ink.Alpha(.45)
				}
				button.OnClick(func() { a.confirmScriptTranslationRemoval(summary.code) }).Children(func() {
					text := ui.Text(c, label).FontSize(12).TextColor(ink)
					if hover {
						text.Underline()
					}
				})
			})
		})
	})
}

func (a *lab) scriptAddTranslationMenu() []menuItem {
	original, _ := a.scriptSettingsLanguages()
	var items []menuItem
	for _, code := range scriptCommonLanguages {
		if !strings.EqualFold(code, original) {
			items = append(items, menuItem{label: scriptLanguageLabel(code), action: func() { a.goToScriptTranslation(code) }})
		}
	}
	return append(items, menuItem{label: tr("scriptLanguageOther"), action: func() {
		a.openScriptLanguageDialog(tr("scriptLanguageCode"), "", a.goToScriptTranslation)
	}})
}

func (a *lab) goToScriptTranslation(code string) {
	if !validScriptLanguage(code) || a.client.marked != nil || strings.EqualFold(code, a.doc.Editor.Script.Language) {
		return
	}
	a.closeSettingsPage()
	e := a.doc.Editor
	e.SetTranslationLanguages("", code)
	a.setMode(ktory.TranslationMode)
	from, to := e.TranslationLanguages()
	a.setTranslationPreview(true, from, to, a.now)
	if line := e.FirstTranslationLine(); line >= 0 {
		a.goToSourceLine(line)
	}
}

func (a *lab) confirmScriptTranslationRemoval(code string) {
	e := a.doc.Editor
	line, _ := a.scriptLanguageCoreIssue()
	count := e.TranslationRemovalCount(code, line)
	if count == 0 || a.files.confirm != nil {
		return
	}
	titleArgs := map[string]any{"language": scriptLanguageName(code)}
	detailArgs := map[string]any{"language": scriptLanguageName(code), "count": count}
	original := e.Text
	a.files.confirm = &fileConfirmation{
		Title:   scriptLanguageMessage("scriptLanguageDeleteTitle", titleArgs),
		Detail:  scriptLanguageMessage("scriptLanguageDeleteDetail", detailArgs),
		Primary: tr("scriptLanguageDelete"), run: func() {
			if a.doc.Editor == e && e.Text == original {
				line, _ := a.scriptLanguageCoreIssue()
				if e.DeleteTranslationLanguage(code, line) {
					a.ui.Invalidate()
				}
			}
		},
	}
	a.ui.Invalidate()
}

func (a *lab) openScriptLanguageDialog(title, initial string, choose func(string)) {
	a.settingsPage.languages.dialog = scriptLanguageDialog{open: true, focus: true, title: title, value: initial,
		page: a.settingsPage.category, choose: choose, editor: a.doc.Editor}
	a.ui.Invalidate()
}

func (a *lab) renderScriptLanguageDialog(c *ui.Context, _, _ float32, pal palette) {
	dialog := &a.settingsPage.languages.dialog
	if !a.settingsPage.open || dialog.editor != a.doc.Editor || dialog.page != a.settingsPage.category {
		dialog.open, dialog.focus = false, false
	}
	if !dialog.open && dialog.motion.fade.Value == 0 {
		*dialog = scriptLanguageDialog{}
		return
	}
	choose := func() {
		if !dialog.open || dialog.preedit != "" {
			return
		}
		value := strings.TrimSpace(dialog.value)
		if !validScriptLanguage(value) {
			dialog.invalid = true
			a.ui.Invalidate()
			return
		}
		action := dialog.choose
		dialog.open = false
		action(value)
		a.ui.Invalidate()
	}
	a.scriptSettingsDialogLook(c, pal, &dialog.open, &dialog.motion, "script-language-code-dialog", dialog.title, 360, func(room float32) {
		label := tr("scriptLanguageCode")
		input := ui.TextInputBase(c, &dialog.value).Label(label).Size(room, 30).Radius(6).PaddingX(8).FontSize(13).
			Background(popupFill(pal)).Border(1, pal.text.Alpha(.40)).FocusRing(false).
			TextColor(pal.text).CaretColor(pal.text).OnChange(func() { dialog.invalid = false }).
			ObserveInput(func(ev ui.InputEvent) { trackSearchPreedit(ev, &dialog.preedit) }).HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputKeyDown && ev.Mods == 0 && ev.Key == ui.KeyEnter && dialog.preedit == "" {
				choose()
				return true
			}
			return false
		})
		if dialog.focus {
			input.Focus()
			dialog.focus = false
		}
		if dialog.invalid {
			ui.Text(c, tr("scriptLanguageInvalidCode")).FontSize(12).TextColor(errorInk(pal.dark))
		}
		ui.Row(c).Height(30).Gap(6).Justify(ui.End).Children(func() {
			barButton(c, tr("settingsCancel"), pal, false, func() { dialog.open = false })
			barButton(c, tr("scriptLanguageChoose"), pal, true, choose)
		})
	})
}
