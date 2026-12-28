package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/locale"
	"ktorium/locales"
)

type scriptLanguagePage struct {
	editor                   *ktory.Editor
	text, language, original string
	coreRevision             uint64
	codes                    []string
	model                    scriptLanguageModel
	migrations               [2]ktory.ChineseMigration
	translations             []scriptTranslationSummary
	dialog                   scriptLanguageDialog
}

type scriptTranslationSummary struct {
	code                       string
	translated, total, removal int
}

type scriptLanguageDialog struct {
	open, invalid, focus        bool
	motion                      overlayMotion
	title, value, page, preedit string
	selected                    string
	choose                      func(string)
	editor                      *ktory.Editor
}

func scriptLanguageMessage(key string, args map[string]any) string {
	return locales.Catalog.Format(currentInterfaceLanguage(), key, args)
}

func (a *lab) scriptLanguageCoreIssueLine() int {
	line := 0
	for candidate := range a.diagnostics.errorsByLine {
		if line == 0 || candidate < line {
			line = candidate
		}
	}
	return line
}

func (a *lab) refreshScriptLanguagePage() {
	s := &a.settingsPage.languages
	e := a.doc.Editor
	text := e.SourceText()
	original, codes := a.scriptSettingsLanguages()
	if s.editor == e && s.text == text && s.language == currentInterfaceLanguage() && s.original == original &&
		s.coreRevision == a.diagnostics.revision && slices.Equal(codes, s.codes) {
		return
	}
	line := a.scriptLanguageCoreIssueLine()
	s.editor, s.text, s.language = e, text, currentInterfaceLanguage()
	s.coreRevision, s.codes, s.original = a.diagnostics.revision, codes, original
	s.model = readScriptLanguageModelText(e, text, a.scriptSettingsDiagnostic)
	s.migrations = [2]ktory.ChineseMigration{}
	if slices.ContainsFunc(codes, locale.LegacyChinese) {
		s.migrations = [2]ktory.ChineseMigration{e.PlanChineseMigration("zh-Hans"), e.PlanChineseMigration("zh-Hant")}
	}
	s.translations = s.translations[:0]
	for _, code := range codes {
		if locale.Equal(code, original) || locale.Equal(code, s.model.file.value(scriptOriginalLanguage)) {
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
	original, primary, secondary := a.project.headerLanguages()
	project := [scriptLanguageFieldCount]string{original, primary, secondary}
	if s.migrations[0].Count()+s.migrations[0].Conflicts > 0 {
		a.chineseMigrationNotice(c, pal, width, content, s)
	} else if slices.ContainsFunc(project[:], locale.LegacyChinese) {
		overviewNote(c, pal, width, content, tr("languageMigrationInherited"))
	}
	if page.child != 0 {
		section := a.settingsLanguageSection(page.child)
		if section == nil {
			return
		}
		for field := scriptOriginalLanguage; field < scriptLanguageFieldCount; field++ {
			resolved := s.model.file.value(field)
			if resolved == "" {
				resolved = project[field]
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
	a.scriptLanguageRow(c, pal, width, content, &s.model.file, 0, scriptOriginalLanguage, original)
	content.space(16)
	content.heading(c, pal, tr("scriptLanguageOverrideSection"))
	for field := scriptPrimaryLanguage; field < scriptLanguageFieldCount; field++ {
		a.scriptLanguageRow(c, pal, width, content, &s.model.file, 0, field, project[field])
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
	label := tr("scriptLanguageAddTranslation")
	content.add(buttonKey, 32, func() {
		button := a.scriptLanguageButton(c, pal, buttonKey, label, label, settingButtonWidth(c, settingAction{name: label}), false, false, false)
		button.AlignSelf(ui.End)
		a.bindSettingsMenu(buttonKey, button, a.scriptAddTranslationMenu())
	})
}

func (a *lab) openChineseMigration() {
	a.openSettingsPage("languages", "legacy-chinese-notice")
}

func (a *lab) chineseMigrationNotice(c *ui.Context, pal palette, width float32, content *settingsContent, page *scriptLanguagePage) {
	plans, editor := page.migrations, page.editor
	label := counted("languageMigrationNotice", plans[0].Count()+plans[0].Conflicts)
	text := newPreviewText(label, interfaceFont(12, 18, 400), max(1, width-38), 0, 0)
	height := text.box.H + 48
	content.add("legacy-chinese-notice", height, func() {
		ui.Column(c).Size(width, height).Padding(8).Gap(8).Background(pal.text.Alpha(.05)).Radius(8).Children(func() {
			ui.Row(c).Width(width - 16).Gap(8).AlignItems(ui.Start).Children(func() {
				ui.Box(c).Size(14, 14).MarginTop(2).Draw(func(p *ui.Painter, box ui.Rect) {
					drawProblemIcon(p, box, pal, problemWarning)
				})
				settingsFormText(c, label, text, width-38, pal.text)
			})
			ui.Row(c).Width(width - 16).Gap(8).Children(func() {
				for i, code := range []string{"zh-Hans", "zh-Hant"} {
					plan := plans[i]
					name := scriptLanguageName(code)
					key := "migrate-" + code
					button := ui.ButtonBase(c).Key(key).Label(name).Size((width-24)/2, 24).Radius(6).
						Disabled(plan.Count() == 0).Bind(a.settingsPage.focusControl(key, plan.Count() == 0)).
						HandleInput(a.handleApplicationOverlayKey).OnClick(func() { a.applyChineseMigration(editor, plan) })
					fill := float32(.075)
					if plan.Count() == 0 {
						button.Opacity(.45)
					} else if button.Hovered() {
						fill = .14
					}
					button.Background(pal.text.Alpha(fill)).Children(func() {
						ui.Text(c, name).FontSize(12).TextColor(pal.text).MinWidth(0).SingleLine().Ellipsis("…")
					})
				}
			})
		})
	})
	for i, code := range []string{"zh-Hans", "zh-Hant"} {
		plan := plans[i]
		if plan.Conflicts == 0 {
			continue
		}
		message := scriptLanguageMessage("languageMigrationConflict", map[string]any{"language": scriptLanguageName(code), "count": plan.Conflicts})
		content.space(6)
		overviewNote(c, pal, width, content, message)
		content.add("migration-conflict-"+code, 24, func() {
			label := speakerMessage("scriptSpeakerGoToLine", map[string]any{"line": plan.FirstConflict})
			a.settingTextButton(c, pal, "migration-line-"+code, label, func() { a.jumpToScriptLine(plan.FirstConflict) })
		})
	}
	content.space(10)
}

func (a *lab) applyChineseMigration(editor *ktory.Editor, plan ktory.ChineseMigration) {
	if a.doc.Editor != editor || a.client.marked != nil || !plan.Apply(editor) {
		return
	}
	label := counted("languageMigrationComplete", plan.Count())
	if plan.Conflicts > 0 {
		label = scriptLanguageMessage("languageMigrationPartial", map[string]any{"count": plan.Count(), "skipped": plan.Conflicts})
	}
	a.showFileToastFor(label, actionToastHold)
	a.files.toast.aboveSettings = true
	revision := editor.TextRevision()
	valid := func() bool { return a.doc.Editor == editor && editor.TextRevision() == revision }
	a.files.toast.Valid = valid
	a.files.toast.Actions = []fileNoticeAction{{messages().CommandEditUndo(), func() {
		if valid() {
			a.command("undo", a.now)
		}
	}}}
	a.problems.scanPending = true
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
	key := "script-language-file-" + scriptLanguageFields[field].name
	if sectionID != 0 {
		key = fmt.Sprintf("script-language-section-%d-%s", sectionID, scriptLanguageFields[field].name)
	}
	disabled := scope.hasIssue(field)
	inherited := value == "" && (sectionID != 0 || resolved != "")
	label := scriptLanguageName(value)
	if value == "" {
		label = scriptLanguageUnset(sectionID != 0, field, resolved)
	}
	// Long inherited names get a full row instead of losing the region suffix.
	dropdownWidth := min(width, settingLabelWidth(c, label, 13)+40)
	row := settingRow{id: key, name: name}
	dropdown := func() {
		a.settingsDropdown(c, pal, key, name, label, dropdownWidth, inherited, disabled,
			a.scriptLanguageMenu(sectionID, field, value, resolved))
	}
	if dropdownWidth > width*.7 {
		a.settingsFormRow(c, pal, width, content, row, 0, 0, field != scriptOriginalLanguage, func() {}, dropdown)
	} else {
		a.settingsFormRow(c, pal, width, content, row, dropdownWidth, 28, field != scriptOriginalLanguage, dropdown, nil)
	}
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

func scriptLanguageUnset(section bool, field scriptLanguageField, resolved string) string {
	if resolved != "" {
		resolved = scriptLanguageName(resolved)
		if section {
			return messages().ScriptLanguageInherited(resolved)
		}
		return messages().ScriptLanguageProjectInherited(resolved)
	}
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
		return menuItem{label: label, checked: locale.Equal(value, code), radio: true, action: func() { choose(code) }}
	}
	unset := scriptLanguageUnset(sectionID != 0, field, resolved)
	if locale.LegacyChinese(resolved) {
		unset = tr("scriptLanguageInherit")
	}
	items := []menuItem{item(unset, "")}
	if field == scriptSecondaryLanguage {
		items = append(items, item(tr("scriptLanguageOff"), "off"))
	}
	for _, code := range commonScriptLanguages {
		items = append(items, item(scriptLanguageName(code), code))
	}
	_, other := a.scriptSettingsLanguages()
	other = append(other, locale.Normalize(value), locale.Normalize(resolved))
	seen := slices.Clone(commonScriptLanguages)
	for _, code := range other {
		if !locale.LegacyChinese(code) && validScriptLanguage(code) && !slices.ContainsFunc(seen, func(known string) bool { return locale.Equal(known, code) }) {
			seen = append(seen, code)
			items = append(items, item(scriptLanguageName(code), code))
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
	for _, code := range commonScriptLanguages {
		if !locale.Equal(code, original) {
			items = append(items, menuItem{label: scriptLanguageName(code), action: func() { a.goToScriptTranslation(code) }})
		}
	}
	return append(items, menuItem{label: tr("scriptLanguageOther"), action: func() {
		a.openScriptLanguageDialog(tr("scriptLanguageCode"), "", a.goToScriptTranslation)
	}})
}

func (a *lab) goToScriptTranslation(code string) {
	code = locale.Normalize(code)
	if !validScriptLanguage(code) || a.client.marked != nil || locale.Equal(code, a.doc.Editor.Script.Language) {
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
	line := a.scriptLanguageCoreIssueLine()
	count := e.TranslationRemovalCount(code, line)
	if count == 0 || a.files.confirm != nil {
		return
	}
	titleArgs := map[string]any{"language": scriptLanguageName(code)}
	detailArgs := map[string]any{"language": scriptLanguageName(code), "count": count}
	original := e.SourceText()
	a.files.confirm = &fileConfirmation{
		Title:   scriptLanguageMessage("scriptLanguageDeleteTitle", titleArgs),
		Detail:  scriptLanguageMessage("scriptLanguageDeleteDetail", detailArgs),
		Primary: tr("scriptLanguageDelete"), run: func() {
			if a.doc.Editor == e && e.TextEquals(original) {
				line := a.scriptLanguageCoreIssueLine()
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
		value := dialog.selected
		if value == "" {
			value = resolveLanguageSearch(dialog.value)
		}
		if value == "" {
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
		chosen, submitted := languageSearch(c, pal, &dialog.value, &dialog.preedit, room, dialog.focus, false, func() {
			dialog.invalid, dialog.selected = false, ""
		})
		if chosen != "" {
			dialog.selected = chosen
		}
		dialog.focus = false
		if submitted {
			choose()
		}
		if dialog.invalid {
			message := tr("scriptLanguageInvalidCode")
			if locale.LegacyChinese(strings.TrimSpace(dialog.value)) {
				message = tr("problemLegacyChinese")
			}
			ui.Text(c, message).FontSize(12).TextColor(errorInk(pal.dark))
		}
		ui.Row(c).Height(30).Gap(6).Justify(ui.End).Children(func() {
			barButton(c, tr("settingsCancel"), pal, false, func() { dialog.open = false })
			barButton(c, tr("scriptLanguageChoose"), pal, true, choose)
		})
	})
}
