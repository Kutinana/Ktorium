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
		s.translations = append(s.translations, scriptTranslationSummary{code, translated, total, e.TranslationRemovalCount(code, line)})
	}
}

func (a *lab) scriptLanguageSettings(c *ui.Context, pal palette, width float32, content *settingsContent) {
	a.refreshScriptLanguagePage()
	s := &a.settingsPage.languages
	content.heading(c, pal, tr("scriptLanguageWhole"))
	for field := scriptOriginalLanguage; field < scriptLanguageFieldCount; field++ {
		a.scriptLanguageFileRow(c, pal, width, content, &s.model.file, field)
	}
	if len(s.model.sections) > 0 {
		content.space(28)
		content.heading(c, pal, tr("scriptLanguageSections"))
		a.scriptLanguageSectionTable(c, pal, width, content, &s.model)
	}
	content.space(28)
	content.heading(c, pal, tr("scriptLanguageTranslations"))
	for _, translation := range s.translations {
		a.scriptTranslationRow(c, pal, width, content, translation)
	}
	const buttonKey = "script-add-translation"
	label, help := tr("scriptLanguageAddTranslation"), tr("scriptLanguageAddHelp")
	buttonWidth := settingLabelWidth(c, label, 13) + 26
	stack := width < buttonWidth+16+settingLabelWidth(c, help, 12)
	height := float32(36)
	if stack {
		height = 58
	}
	content.add(buttonKey, height, func() {
		body := func() {
			button := a.scriptLanguageButton(c, pal, buttonKey, label, label, buttonWidth, false, false, false)
			if button.Clicked() {
				a.openDropdown(buttonKey, button.Bounds(), a.scriptAddTranslationMenu())
			}
			ui.Text(c, help).FontSize(12).TextColor(pal.speaker).MinWidth(0)
		}
		if stack {
			ui.Column(c).Width(width).PaddingTop(4).Gap(4).Children(body)
		} else {
			ui.Row(c).Width(width).Height(height).AlignItems(ui.Center).Gap(12).Children(body)
		}
	})
}

func (a *lab) scriptLanguageFileRow(c *ui.Context, pal palette, width float32, content *settingsContent, file *scriptLanguageScope, field scriptLanguageField) {
	name := tr(scriptLanguageFields[field].label)
	value := file.value(field)
	detail := tr("scriptLanguageOriginalDeclared")
	implicit := field == scriptOriginalLanguage && value == "" && !a.doc.Editor.Script.HasDefaultLanguage &&
		strings.EqualFold(a.doc.Editor.Script.Language, "zh")
	switch {
	case field == scriptPrimaryLanguage:
		detail = tr("scriptLanguagePrimaryHelp")
	case field == scriptSecondaryLanguage:
		detail = tr("scriptLanguageSecondaryHelp")
	case implicit:
		detail = tr("scriptLanguageOriginalImplicit")
	case value == "":
		detail = tr("scriptLanguageOriginalNone")
	}
	dropdownWidth := min(float32(174), width*.42)
	labelWidth := max(1, width-dropdownWidth-24)
	measurement := newPreviewText(detail, interfaceFont(12, 18, 400), labelWidth, 0, 0)
	height := max(56, 42+measurement.box.H)
	key := "script-language-file-" + scriptLanguageFields[field].name
	disabled := file.hasIssue(field)
	content.add(key, height, func() {
		row := ui.Row(c).Size(width, height).PaddingRight(1).AlignItems(ui.Center).Justify(ui.SpaceBetween)
		if field != scriptOriginalLanguage {
			row.BorderWidth(1, 0, 0, 0).BorderColor(pal.text.Alpha(.08))
		}
		row.Children(func() {
			ui.Column(c).Width(labelWidth).Children(func() {
				ui.Text(c, name).FontSize(14).TextColor(pal.text)
				ui.Text(c, detail).FontSize(12).FixedLineHeight(18).TextColor(pal.speaker)
			})
			a.scriptLanguageDropdown(c, pal, key, name, 0, field, value, "", dropdownWidth, disabled)
		})
	})
	if implicit && !disabled {
		content.add(key+"-chinese", 28, func() {
			a.settingTextButton(c, pal, key+"-chinese", tr("scriptLanguageWriteChinese"), func() {
				a.writeScriptLanguage(0, scriptOriginalLanguage, "zh")
			})
		})
	}
	a.scriptLanguageErrors(c, pal, width, content, file.declarations[field])
}

func (a *lab) scriptLanguageSectionTable(c *ui.Context, pal palette, width float32, content *settingsContent, model *scriptLanguageModel) {
	cellWidth := width / 4
	content.add("script-language-section-heading", 24, func() {
		ui.Row(c).Size(width, 24).AlignItems(ui.Center).Children(func() {
			headers := []string{tr("scriptLanguageSection"), tr("scriptLanguageOriginal"), tr("scriptLanguagePrimary"), tr("scriptLanguageSecondary")}
			for _, heading := range headers {
				ui.Text(c, heading).Width(cellWidth).FontSize(11).TextColor(pal.speaker).SingleLine()
			}
		})
	})
	var inherited [scriptLanguageFieldCount]string
	for field := scriptOriginalLanguage; field < scriptLanguageFieldCount; field++ {
		inherited[field] = model.file.value(field)
	}
	if inherited[scriptOriginalLanguage] == "" && !a.doc.Editor.Script.HasDefaultLanguage {
		inherited[scriptOriginalLanguage] = a.doc.Editor.Script.Language
	}
	for index := range model.sections {
		section := &model.sections[index]
		sectionID := a.doc.Editor.SourceLineID(section.line - 1)
		key := fmt.Sprintf("script-language-section-%d", sectionID)
		content.add(key, 40, func() {
			ui.Row(c).Size(width, 40).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(pal.text.Alpha(.08)).Children(func() {
				ui.Box(c).Width(cellWidth).Children(func() {
					ui.ButtonBase(c).Key(key + "-jump").Label(section.name).Width(max(1, cellWidth-8)).Height(28).
						Radius(6).Justify(ui.Start).Bind(a.settingsPage.control(key + "-jump")).HandleInput(a.handleApplicationOverlayKey).
						OnClick(func() { a.jumpToScriptLine(a.doc.Editor.SourceLineIndex(sectionID) + 1) }).Children(func() {
						ui.Text(c, section.name).FontSize(13).TextColor(pal.text).SingleLine().MinWidth(0)
					})
				})
				for field := scriptOriginalLanguage; field < scriptLanguageFieldCount; field++ {
					id := key + "-" + scriptLanguageFields[field].name
					ui.Box(c).Width(cellWidth).Children(func() {
						name := section.name + " · " + tr(scriptLanguageFields[field].label)
						a.scriptLanguageDropdown(c, pal, id, name, sectionID, field, section.value(field), inherited[field], max(1, cellWidth-8), section.hasIssue(field))
					})
				}
			})
		})
		for _, declarations := range section.declarations {
			a.scriptLanguageErrors(c, pal, width, content, declarations)
		}
	}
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
		return tr("scriptLanguageInherit")
	}
	if field == scriptOriginalLanguage {
		return tr("scriptLanguageNone")
	}
	return tr("scriptLanguageUnfixed")
}

func (a *lab) scriptLanguageDropdown(c *ui.Context, pal palette, key, name string, sectionID int, field scriptLanguageField, value, resolved string, width float32, disabled bool) {
	label := scriptLanguageLabel(value)
	inherited := sectionID != 0 && value == ""
	if value == "" {
		label = scriptLanguageUnset(sectionID != 0, field)
		if inherited && resolved != "" {
			label = scriptLanguageMessage("scriptLanguageInherited", map[string]any{"language": resolved})
		}
	}
	button := a.scriptLanguageButton(c, pal, key, name, label, width, true, inherited, disabled)
	if button.Clicked() {
		a.openDropdown(key, button.Bounds(), a.scriptLanguageMenu(sectionID, field, value))
	}
}

func (a *lab) scriptLanguageButton(c *ui.Context, pal palette, key, name, label string, width float32, arrow, italic, disabled bool) ui.Element {
	if arrow {
		name += " · " + label
	}
	button := ui.ButtonBase(c).Key(key).Label(name).Size(width, 28).PaddingX(12).Radius(8).Shrink(0).
		Border(1, pal.text.Alpha(.15)).AlignSelf(ui.Center).Disabled(disabled).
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

func (a *lab) scriptLanguageMenu(sectionID int, field scriptLanguageField, value string) []menuItem {
	choose := func(code string) { a.writeScriptLanguage(sectionID, field, code) }
	item := func(label, code string) menuItem {
		return menuItem{label: label, checked: strings.EqualFold(value, code), radio: true, action: func() { choose(code) }}
	}
	items := []menuItem{item(scriptLanguageUnset(sectionID != 0, field), "")}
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
	stack := width < 440
	height := float32(44)
	if stack {
		height = 66
	}
	content.add(key, height, func() {
		actions := func() {
			a.settingButton(c, pal, key+"-goto", settingAction{
				name: tr("scriptLanguageTranslate"), run: func() { a.goToScriptTranslation(summary.code) },
			}).AlignSelf(ui.Center)
			label := tr("scriptLanguageDeleteTranslations")
			button := ui.ButtonBase(c).Key(key + "-delete").Label(label).Height(24).Disabled(summary.removal == 0).
				Bind(a.settingsPage.control(key + "-delete")).HandleInput(a.handleApplicationOverlayKey)
			ink, hover := errorInk(pal.dark), button.Hovered()
			if summary.removal == 0 {
				ink = ink.Alpha(.45)
			}
			button.OnClick(func() { a.confirmScriptTranslationRemoval(summary.code) }).Children(func() {
				text := ui.Text(c, label).FontSize(12).TextColor(ink)
				if hover {
					text.Underline()
				}
			})
		}
		line := func() {
			ui.Text(c, scriptLanguageName(summary.code)).FontSize(13).TextColor(pal.text).SingleLine().MinWidth(0).Grow(1)
			fraction := float32(0)
			if summary.total > 0 {
				fraction = float32(summary.translated) / float32(summary.total)
			}
			ui.Box(c).Size(120, 4).Radius(2).Shrink(0).Role(ui.RoleNone).Background(pal.text.Alpha(.12)).Draw(func(out *ui.Painter, box ui.Rect) {
				if fraction > 0 {
					box.W *= fraction
					out.Fill(box, pal.text, 2)
				}
			})
			ui.Text(c, progress).FontSize(12).TextColor(pal.speaker).SingleLine().Shrink(0)
			if !stack {
				actions()
			}
		}
		ui.Column(c).Size(width, height).BorderWidth(1, 0, 0, 0).BorderColor(pal.text.Alpha(.08)).Children(func() {
			ui.Row(c).Size(width, 36).Gap(12).AlignItems(ui.Center).Children(line)
			if stack {
				ui.Row(c).Width(width).Height(28).Gap(12).AlignItems(ui.Center).Justify(ui.End).Children(actions)
			}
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
