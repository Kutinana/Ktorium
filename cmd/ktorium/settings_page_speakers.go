package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/locale"
	"ktorium/locales"
)

const speakerRowHeight = 48

type speakerDraft struct {
	value, source, errorText string
}

type speakerSettingsState struct {
	document                          *ktory.Document
	modelText                         string
	modelFirstLine                    *ktory.Line
	entries                           []ktory.ScriptSpeaker
	uses                              []ktory.SpeakerUse
	selected                          int
	query, queryPreedit, fieldPreedit string
	queryInput                        ui.Handle
	rename                            bool
	id, modifiers                     speakerDraft
	names                             map[string]*speakerDraft
	extraCodes                        []string
	commit                            func()
	portraitOpen, portraitFolder      bool
	portraitChoices                   []speakerPortraitChoice
	portraitScroll                    panelScroll
	portraitMotion                    overlayMotion
	assets                            stageAssets
	dialog                            speakerSettingsDialog
}

func (s *speakerSettingsState) model() ([]ktory.ScriptSpeaker, []ktory.SpeakerUse) {
	editor := s.document.Editor
	var first *ktory.Line
	if len(editor.Script.Lines) != 0 {
		first = &editor.Script.Lines[0]
	}
	if s.modelFirstLine != first || s.modelText != editor.Text {
		s.modelFirstLine, s.modelText = first, editor.Text
		s.entries, s.uses = editor.ScriptSpeakerManagement()
	}
	return s.entries, s.uses
}

func (a *lab) speakerSettingsState() *speakerSettingsState {
	s := &a.settingsPage.speakers
	if s.document != a.doc {
		if s.assets.cancel != nil {
			s.assets.cancel()
		}
		*s = speakerSettingsState{document: a.doc}
	}
	return s
}

func (s *speakerSettingsState) selectSpeaker(key int) {
	if key == s.selected {
		return
	}
	s.selected = key
	s.id, s.modifiers = speakerDraft{}, speakerDraft{}
	s.names = make(map[string]*speakerDraft)
	s.extraCodes = nil
	s.rename, s.portraitOpen = false, false
	s.fieldPreedit = ""
	s.commit = nil
}

func (d *speakerDraft) sync(value string) {
	if d.source != value {
		*d = speakerDraft{value: value, source: value}
	}
}

func (a *lab) finishSpeakerSettingsInput() {
	s := &a.settingsPage.speakers
	if commit := s.commit; commit != nil {
		s.commit = nil
		commit()
	}
}

func (a *lab) newScriptSpeaker() {
	a.finishSpeakerSettingsInput()
	if !a.settingsPage.open || a.settingsPage.category != "speakers" {
		a.openSettingsPage("speakers", "")
	}
	s := a.speakerSettingsState()
	key := a.doc.Editor.NewSpeaker()
	s.query, s.queryPreedit = "", ""
	a.navigateSettings(settingsTarget{category: "speakers", child: key}, 1, speakerListKey(key))
	original := speakerNameLanguage(a.doc.Editor.Script.Language)
	a.settingsPage.pendingFocus = a.settingsPage.control("script-speaker-name-input-" + strings.ToLower(original))
}

func speakerMessage(key string, params map[string]any) string {
	return locales.Catalog.Format(currentInterfaceLanguage(), key, params)
}

func speakerCount(count int) string {
	return speakerMessage("scriptSpeakerCount", map[string]any{"count": count})
}

func speakerNotice(uses []ktory.SpeakerUse) string {
	names := make([]string, 0, min(3, len(uses)))
	for _, use := range uses[:min(3, len(uses))] {
		names = append(names, use.Name)
	}
	namesText := strings.Join(names, tr("scriptSpeakerListSeparator"))
	if len(uses) > len(names) {
		namesText = speakerMessage("scriptSpeakerMoreNames", map[string]any{"names": namesText})
	}
	return speakerMessage("scriptSpeakerUndeclaredNotice", map[string]any{"count": len(uses), "names": namesText})
}

func speakerMatches(query string, parts ...string) bool {
	for _, part := range parts {
		if strings.Contains(strings.ToLower(part), query) || ktory.PhoneticPrefix(part, query) {
			return true
		}
	}
	return false
}

func speakerEntryMatches(entry ktory.ScriptSpeaker, query string) bool {
	if speakerMatches(query, entry.ID, entry.Group) {
		return true
	}
	for _, name := range entry.Names {
		if speakerMatches(query, name) {
			return true
		}
	}
	return false
}

func speakerDisplayName(entry ktory.ScriptSpeaker, original string) string {
	name, _ := entry.DisplayName(original, "")
	return name
}

// A speaker mapping requires a language tag even when the script has no baseline.
func speakerNameLanguage(original string) string {
	if original == "" || locale.LegacyChinese(original) {
		return "und"
	}
	return original
}

func speakerEditError(err error) string {
	switch {
	case errors.Is(err, ktory.ErrSpeakerID):
		return tr("scriptSpeakerInvalidID")
	case errors.Is(err, ktory.ErrSpeakerDuplicate):
		return tr("scriptSpeakerDuplicateID")
	case errors.Is(err, ktory.ErrSpeakerNameRequired):
		return tr("scriptSpeakerNameRequired")
	case errors.Is(err, ktory.ErrSpeakerReference):
		return tr("scriptSpeakerReferenceRequired")
	case errors.Is(err, ktory.ErrSpeakerLocaleExists):
		return tr("scriptSpeakerLanguageUsed")
	case errors.Is(err, ktory.ErrSpeakerName), errors.Is(err, ktory.ErrSpeakerLanguage):
		return tr("scriptSpeakerInvalidName")
	case errors.Is(err, ktory.ErrSpeakerModifiers):
		return tr("scriptSpeakerInvalidModifiers")
	case errors.Is(err, ktory.ErrSpeakerDeclaration):
		return tr("scriptSpeakerInvalidDeclaration")
	default:
		return tr("scriptSpeakerInvalidEdit")
	}
}

func (a *lab) speakerEntryError(entry ktory.ScriptSpeaker) (int, string) {
	if entry.Error != "" {
		if issue := a.scriptSettingsDiagnostic(entry.ErrorLine + 1); issue != "" {
			return entry.ErrorLine + 1, issue
		}
		if entry.Problem != nil {
			return entry.ErrorLine + 1, speakerEditError(entry.Problem)
		}
		return entry.ErrorLine + 1, tr("scriptSpeakerInvalidDeclaration")
	}
	for index := entry.Line; index <= entry.LastLine; index++ {
		if issue := a.scriptSettingsDiagnostic(index + 1); issue != "" {
			return index + 1, issue
		}
	}
	return 0, ""
}

func (a *lab) editableSpeaker(key int) (ktory.ScriptSpeaker, bool) {
	entries, _ := a.speakerSettingsState().model()
	for _, entry := range entries {
		if entry.Key == key {
			line, _ := a.speakerEntryError(entry)
			return entry, line == 0
		}
	}
	return ktory.ScriptSpeaker{}, false
}

func speakerListKey(key int) string { return fmt.Sprintf("speaker-list-%d", key) }

func speakerUseKey(name string) string { return "speaker-use-" + name }

func (a *lab) moveSettingsSpeaker(delta int) {
	s := a.settingsPage
	entries, _ := a.speakerSettingsState().model()
	index := slices.IndexFunc(entries, func(entry ktory.ScriptSpeaker) bool { return entry.Key == s.child })
	if index >= 0 && index+delta >= 0 && index+delta < len(entries) {
		a.navigateSettings(settingsTarget{category: "speakers", child: entries[index+delta].Key}, float32(delta), "")
	}
}

func (a *lab) speakerSettings(c *ui.Context, pal palette, width float32, content *settingsContent) {
	page := a.settingsPage
	s := a.speakerSettingsState()
	original, languages := a.scriptSettingsLanguages()
	entries, uses := s.model()
	s.assets.frameStart = s.assets.tick + 1
	s.assets.trim()
	if page.child != 0 {
		for _, entry := range entries {
			if entry.Key == page.child {
				a.speakerDetails(c, pal, s, width, content, entry, original, languages)
				return
			}
		}
		return
	}

	content.add("script-speaker-top", 32, func() {
		name := tr("scriptSpeakerNew")
		buttonWidth := settingButtonWidth(c, settingAction{name: name})
		ui.Row(c).Size(width, 32).Gap(8).AlignItems(ui.Center).Children(func() {
			pageSearch(c, "script-speaker-search", max(1, width-buttonWidth-8), pal,
				&s.query, tr("scriptSpeakerSearch"), page.registerFocus(&s.queryInput), &s.queryPreedit, new(bool), func() {
					page.scroll.reset()
				}, a.handleApplicationOverlayKey)
			a.settingActionButton(c, pal, "script-speaker-new", settingAction{name: name, run: a.newScriptSpeaker}, 32, 12, 13)
		})
	})

	if len(uses) != 0 {
		content.space(12)
		label := speakerNotice(uses)
		text := newPreviewText(label, interfaceFont(13, 18, 400), width-16, 0, 0)
		height := text.box.H + 36
		content.add("script-speaker-undeclared-notice", height, func() {
			ink := ui.Hex("#B77A1C")
			if pal.dark {
				ink = ui.Hex("#E2A643")
			}
			ui.Column(c).Size(width, height).Padding(6, 8).Radius(8).Background(ink.Alpha(.12)).Children(func() {
				settingsFormText(c, label, text, width-16, pal.text)
				ui.Row(c).Width(width - 16).Height(24).Justify(ui.End).Children(func() {
					a.settingTextButton(c, pal, "script-speaker-fill", tr("scriptSpeakerFillDeclarations"), a.openDeclareSpeakers)
				})
			})
		})
	}
	content.space(12)
	query := strings.ToLower(strings.TrimSpace(searchQuery(s.query, s.queryPreedit)))
	shown := false
	for _, entry := range entries {
		if !speakerEntryMatches(entry, query) {
			continue
		}
		shown = true
		key := speakerListKey(entry.Key)
		y := content.height
		content.add(key, speakerRowHeight, func() {
			name := speakerDisplayName(entry, original)
			if name == "" {
				name = tr("scriptSpeakerInvalidDeclaration")
			}
			detail := speakerCount(entry.Count)
			if entry.ID != "" {
				detail = speakerMessage("scriptSpeakerRowDetail", map[string]any{"id": entry.ID, "count": entry.Count})
			}
			line, _ := a.speakerEntryError(entry)
			button := ui.ButtonBase(c).Key(key).Label(name).
				Size(width, speakerRowHeight).Radius(6).PaddingX(8).Row().AlignItems(ui.Center).
				Bind(page.focusControl(key)).HandleInput(a.handleApplicationOverlayKey)
			if button.Hovered() {
				button.Background(pal.text.Alpha(.06))
			}
			button.Children(func() {
				portrait := ""
				offset := float32(page.scroll.viewport.Value)
				if line == 0 && y >= offset-speakerRowHeight && y <= offset+page.scroll.height {
					portrait = entry.PortraitID
				}
				a.speakerAvatar(c, pal, name, portrait, 32, false)
				speakerListLabel(c, pal, name, detail, line != 0)
				ui.Box(c).Size(10, 12).Shrink(0).Draw(func(p *ui.Painter, box ui.Rect) {
					drawSettingsChevron(p, box.X+5, box.Y+6, ui.KeyRight, pal.speaker)
				})
			}).OnClick(func() { a.navigateSettings(settingsTarget{category: "speakers", child: entry.Key}, 1, key) })
		})
	}
	shared := false
	for _, entry := range a.project.speakerIndex.SharedSpeakerDeclarations(a.doc.Path) {
		speaker := ktory.ScriptSpeaker{ID: entry.Speaker.ID, Names: entry.Speaker.Names, NameLanguages: entry.Speaker.NameLanguages}
		if !speakerEntryMatches(speaker, query) && !speakerMatches(query, entry.Speaker.Aliases...) {
			continue
		}
		shown = true
		if !shared {
			shared = true
			content.add("", 22, func() {
				ui.Text(c, tr("projectSharedSpeakers")).Height(22).PaddingX(8).FontSize(11).TextColor(pal.speaker)
			})
		}
		name := speakerDisplayName(speaker, original)
		key := fmt.Sprintf("shared-speaker-%s-%d", entry.Path, entry.Line)
		content.add(key, speakerRowHeight, func() {
			button := ui.ButtonBase(c).Key(key).Label(name).Size(width, speakerRowHeight).
				Radius(6).PaddingX(8).Row().AlignItems(ui.Center).
				Bind(page.focusControl(key)).HandleInput(a.handleApplicationOverlayKey)
			if button.Hovered() {
				button.Background(pal.text.Alpha(.06))
			}
			button.Children(func() {
				speakerListLabel(c, pal, name, a.relativeProjectPath(entry.Path), false)
			}).OnClick(func() { a.requestProjectLocation(entry.Path, entry.Line+1) })
		})
	}
	undeclared := false
	for _, use := range uses {
		if !speakerMatches(query, use.Name) {
			continue
		}
		shown = true
		if !undeclared {
			undeclared = true
			content.add("", 22, func() {
				ui.Text(c, tr("scriptSpeakerUndeclared")).Height(22).PaddingX(8).FontSize(11).TextColor(pal.speaker)
			})
		}
		content.add(speakerUseKey(use.Name), speakerRowHeight, func() {
			row := ui.Row(c).Size(width, speakerRowHeight).PaddingX(8).Radius(6).AlignItems(ui.Center)
			if row.Hovered() {
				row.Background(pal.text.Alpha(.06))
			}
			row.Children(func() {
				a.speakerAvatar(c, pal, use.Name, "", 32, false)
				speakerListLabel(c, pal, use.Name, speakerCount(use.Count), false)
				a.settingActionButton(c, pal, "script-speaker-declare-"+use.Name, settingAction{
					name: tr("scriptSpeakerDeclare"), run: func() { a.openDeclareSpeakerUses(use.Name) },
				}, 24, 10, 12)
			})
		})
	}
	if !shown {
		label := tr("scriptSpeakerEmpty")
		if query != "" {
			label = tr("scriptSpeakerNoResults")
		}
		content.add("", 64, func() {
			ui.Column(c).Size(width, 64).Center().Children(func() {
				ui.Text(c, label).FontSize(13).TextColor(pal.speaker).TextAlign(ui.Center).MaxWidth(width)
			})
		})
	}
}

func speakerListLabel(c *ui.Context, pal palette, name, detail string, invalid bool) {
	ink := pal.text
	if invalid {
		ink = errorInk(pal.dark)
	}
	ui.Column(c).MarginLeft(10).MinWidth(0).Grow(1).Children(func() {
		ui.Text(c, name).FontSize(13).FixedLineHeight(17).TextColor(ink).SingleLine().MinWidth(0)
		ui.Text(c, detail).FontSize(11).FixedLineHeight(15).TextColor(pal.speaker).SingleLine().MinWidth(0)
	})
}

func (a *lab) speakerDetails(c *ui.Context, pal palette, s *speakerSettingsState, width float32,
	content *settingsContent, entry ktory.ScriptSpeaker, original string, languages []string) {
	if line, issue := a.speakerEntryError(entry); line > 0 {
		sourceID := a.doc.Editor.SourceLineID(line - 1)
		label := speakerMessage("scriptSpeakerLineError", map[string]any{"line": line, "reason": issue})
		button := speakerMessage("scriptSpeakerGoToLine", map[string]any{"line": line})
		messageHeight := max(18, newPreviewText(label, interfaceFont(13, 18, 400), max(1, width-20), 0, 0).box.H)
		content.add("script-speaker-error-card", messageHeight+44, func() {
			ui.Column(c).Width(width).Padding(10).Radius(8).Background(errorInk(pal.dark).Alpha(.10)).Children(func() {
				ui.Text(c, label).FontSize(13).FixedLineHeight(18).TextColor(errorInk(pal.dark))
				a.settingTextButton(c, pal, "script-speaker-error-jump", button, func() { a.jumpToSpeakerLine(sourceID) })
			})
		})
		return
	}

	s.id.sync(entry.ID)
	s.modifiers.sync(entry.Modifiers)
	content.heading(c, pal, tr("scriptSpeakerDisplayName")).id = "script-speaker-display-names"
	codes := appendSpeakerLanguages(slices.Clone(entry.NameLanguages), s.extraCodes...)
	if len(codes) == 0 {
		codes = []string{speakerNameLanguage(original)}
	}
	langWidth := float32(136)
	for _, code := range codes {
		langWidth = max(langWidth, settingLabelWidth(c, scriptLanguageName(code), 13)+42)
	}
	for _, code := range codes {
		a.speakerNameRow(c, pal, s, width, langWidth, content, entry, code, codes, languages)
	}
	content.add("script-speaker-add-language", 24, func() {
		a.speakerLanguageMenu(c, pal, s, codes, languages)
	})

	if slices.ContainsFunc(codes, locale.LegacyChinese) {
		overviewNote(c, pal, width, content, tr("problemLegacyChinese"))
		content.add("speaker-migrate", 30, func() {
			a.settingTextButton(c, pal, "speaker-migrate", tr("languageMigrate"), a.openChineseMigration)
		})
	}
	content.space(20)
	content.heading(c, pal, tr("scriptSpeakerIDOptional"))
	content.add("script-speaker-identifier", 30, func() {
		a.speakerInput(c, pal, "script-speaker-id-input", tr("scriptSpeakerID"), width, 30,
			&s.id, false, func() { a.submitSpeakerID(s, entry.Key) })
	})
	speakerFieldError(c, pal, content, &s.id)
	if s.rename {
		action, reference := tr("scriptSpeakerRename"), s.id.value
		if reference == "" {
			action, reference = tr("scriptSpeakerRemoveID"), entry.NameReference
		}
		label := speakerMessage("scriptSpeakerRenameNotice", map[string]any{"count": entry.IDCount, "name": reference})
		text := newPreviewText(label, interfaceFont(12, 18, 400), width, 0, 0)
		content.add("script-speaker-rename", text.box.H+34, func() {
			settingsFormText(c, label, text, width, pal.speaker)
			ui.Box(c).Height(6)
			ui.Row(c).Width(width).Height(28).AlignItems(ui.Center).Justify(ui.End).Gap(8).Children(func() {
				a.settingButton(c, pal, "script-speaker-rename-confirm", settingAction{
					name: action, run: func() { a.renameSpeaker(s, entry.Key) },
				})
				a.settingTextButton(c, pal, "script-speaker-rename-cancel", tr("settingsCancel"), func() {
					s.rename = false
					s.id.value, s.id.errorText = s.id.source, ""
					a.settingsPage.pendingFocus = a.settingsPage.control("script-speaker-id-input")
				})
			})
		})
	}

	content.space(20)
	content.heading(c, pal, tr("scriptSpeakerDefaultPortrait"))
	content.add("script-speaker-portrait", 56, func() {
		a.speakerPortraitControls(c, pal, s, width, entry)
	})
	content.space(8)
	content.add("script-speaker-portrait-side", 32, func() {
		a.speakerPortraitSide(c, pal, entry)
	})

	content.space(20)
	content.heading(c, pal, tr("scriptSpeakerModifiers"))
	editHeight := float32(max(2, min(6, strings.Count(s.modifiers.value, "\n")+1))*20 + 10)
	content.add("script-speaker-modifiers", editHeight, func() {
		a.speakerInput(c, pal, "script-speaker-modifiers-input", tr("scriptSpeakerModifiers"),
			width, editHeight, &s.modifiers, true, func() {
				a.commitSpeakerDraft(entry.Key, &s.modifiers, func(value string) error {
					return a.doc.Editor.SetScriptSpeakerModifiers(entry.Key, value)
				})
			})
	})
	speakerFieldError(c, pal, content, &s.modifiers)
	content.space(20)
	content.add("script-speaker-delete", 28, func() {
		a.settingButton(c, pal, "script-speaker-delete-button", settingAction{
			name: tr("scriptSpeakerDelete"), risk: true, run: func() { a.openDeleteSpeaker(entry.Key) },
		})
	})
	content.space(12)
}

func (a *lab) jumpToSpeakerLine(sourceID int) {
	a.finishSpeakerSettingsInput()
	if sourceID != 0 {
		a.jumpToScriptLine(a.doc.Editor.SourceLineIndex(sourceID) + 1)
	}
}

func appendSpeakerLanguages(codes []string, add ...string) []string {
	for _, code := range add {
		code = locale.Normalize(code)
		if code == "" {
			continue
		}
		if !speakerLanguageListed(codes, code) {
			codes = append(codes, code)
		}
	}
	return codes
}

func speakerLanguageListed(codes []string, code string) bool {
	return slices.ContainsFunc(codes, func(prior string) bool { return locale.Equal(prior, code) })
}

func (a *lab) speakerNameRow(c *ui.Context, pal palette, s *speakerSettingsState, width, langWidth float32, content *settingsContent,
	entry ktory.ScriptSpeaker, code string, codes, languages []string) {
	lang := strings.ToLower(code)
	draft := s.names[lang]
	if draft == nil {
		draft = new(speakerDraft)
		s.names[lang] = draft
	}
	draft.sync(entry.Names[locale.Normalize(code)])
	label := scriptLanguageName(code)
	stacked := width < max(320, langWidth+128)
	height := float32(36)
	if stacked {
		height = 66
	}
	content.add("script-speaker-name-"+lang, height, func() {
		field := func(fieldWidth float32) {
			a.speakerInput(c, pal, "script-speaker-name-input-"+lang,
				speakerMessage("scriptSpeakerNameForLanguage", map[string]any{"language": label}),
				fieldWidth, 30, draft, false, func() {
					a.commitSpeakerDraft(entry.Key, draft, func(value string) error {
						err := a.doc.Editor.SetScriptSpeakerName(entry.Key, code, value)
						if err == nil && strings.TrimSpace(value) != "" {
							s.extraCodes = slices.DeleteFunc(s.extraCodes, func(extra string) bool { return locale.Equal(extra, code) })
						}
						return err
					})
				})
		}
		dropdown := func(room float32) {
			key := "script-speaker-name-language-" + lang
			a.settingsPage.registerFocus(a.settingsPage.control(key))
			button := a.scriptLanguageButton(c, pal, key, tr("scriptSpeakerNameLanguage"), label, room, true, false, false).
				HasPopup(ui.PopupMenu).Tooltip(label)
			if button.Clicked() || (a.menu.open && a.menu.id == key) {
				items := a.speakerLanguageOptions(s, code, codes, languages, func(next string) {
					a.changeSpeakerNameLanguage(s, entry.Key, code, next, draft)
				})
				a.bindSettingsMenu(key, button, items)
			}
		}
		if stacked {
			ui.Column(c).Gap(4).Children(func() {
				dropdown(width)
				field(width)
			})
		} else {
			ui.Row(c).Size(width, 30).Gap(8).AlignItems(ui.Center).Children(func() {
				dropdown(langWidth)
				field(width - langWidth - 8)
			})
		}
	})
	speakerFieldError(c, pal, content, draft)
}

func (a *lab) changeSpeakerNameLanguage(s *speakerSettingsState, key int, from, to string, draft *speakerDraft) {
	if locale.Equal(from, to) {
		return
	}
	a.finishSpeakerSettingsInput()
	entry, valid := a.editableSpeaker(key)
	if !valid {
		return
	}
	if err := a.doc.Editor.RenameScriptSpeakerLanguage(key, from, to); err != nil {
		draft.errorText = speakerEditError(err)
		return
	}
	s.extraCodes = slices.DeleteFunc(s.extraCodes, func(code string) bool { return locale.Equal(code, from) })
	if entry.Names[locale.Normalize(from)] == "" {
		s.extraCodes = appendSpeakerLanguages(s.extraCodes, to)
	}
	a.settingsPage.pendingFocus = a.settingsPage.control("script-speaker-name-language-" + strings.ToLower(to))
	a.ui.Invalidate()
}

func (a *lab) speakerLanguageOptions(s *speakerSettingsState, current string, codes, languages []string, choose func(string)) []menuItem {
	options := appendSpeakerLanguages([]string{"und"}, commonLanguages...)
	options = appendSpeakerLanguages(options, languages...)
	options = appendSpeakerLanguages(options, codes...)
	var entries []menuItem
	for _, code := range options {
		if locale.LegacyChinese(code) {
			continue
		}
		checked := locale.Equal(code, current)
		entries = append(entries, menuItem{label: scriptLanguageName(code), radio: current != "", checked: checked,
			disabled: !checked && speakerLanguageListed(codes, code), action: func() { choose(code) }})
	}
	return append(entries, menuItem{label: tr("scriptSpeakerCustomLanguage"), action: func() {
		doc, key := a.doc, s.selected
		a.openScriptLanguageDialog(tr("scriptSpeakerLanguageCode"), "", func(code string) {
			if a.doc == doc && s.selected == key {
				choose(code)
			}
		})
	}})
}

func (a *lab) speakerLanguageMenu(c *ui.Context, pal palette, s *speakerSettingsState, codes, languages []string) {
	const id = "script-speaker-language-menu"
	label := tr("scriptSpeakerOtherLanguage")
	button := ui.ButtonBase(c).Key(id).Label(label).Height(24).AlignSelf(ui.Start).HasPopup(ui.PopupMenu).
		Bind(a.settingsPage.focusControl(id)).HandleInput(a.handleApplicationOverlayKey)
	button.Children(func() {
		text := ui.Text(c, label).FontSize(12).TextColor(pal.speaker)
		if button.Hovered() {
			text.Underline()
		}
	})
	a.bindSettingsMenu(id, button, a.speakerLanguageOptions(s, "", codes, languages, func(code string) {
		s.extraCodes = appendSpeakerLanguages(s.extraCodes, code)
	}))
}

func (a *lab) speakerInput(c *ui.Context, pal palette, key, label string, width, height float32,
	draft *speakerDraft, multiline bool, commit func()) ui.Element {
	s := &a.settingsPage.speakers
	c.Key(key)
	var input ui.Element
	if multiline {
		input = ui.TextAreaBase(c, &draft.value).Font(sourceFont().Family).FontSize(12.5).FixedLineHeight(20).PaddingY(4)
	} else {
		input = ui.TextInputBase(c, &draft.value).FontSize(13).
			OnTextKey(func(event ui.TextKey) bool {
				if event.Key != ui.KeyEnter || event.Mods != 0 || s.fieldPreedit != "" {
					return false
				}
				draft.value = event.Text()
				commit()
				return true
			})
	}
	input = input.Label(label).Size(width, height).MinWidth(0).Radius(6).PaddingX(8).
		Background(popupFill(pal)).TextColor(pal.text).CaretColor(pal.text).FocusRing(false).
		Bind(a.settingsPage.focusControl(key)).HandleInput(a.handleApplicationOverlayKey).ObserveInput(func(event ui.InputEvent) {
		trackSearchPreedit(event, &s.fieldPreedit)
	}).OnChange(func() {
		draft.errorText = ""
		if draft == &s.id {
			s.rename = false
		}
	})
	outline := pal.text.Alpha(.12)
	if !a.settingsPage.paintingOutgoing && input.Focused() {
		outline = pal.text.Alpha(.40)
		s.commit = commit
	}
	if !a.settingsPage.paintingOutgoing && input.FocusLeft() {
		s.fieldPreedit = ""
		commit()
		c.AnimationFrame()
	}
	return input.Border(1, outline)
}

func speakerFieldError(c *ui.Context, pal palette, content *settingsContent, draft *speakerDraft) {
	if draft.errorText != "" {
		content.add("", 20, func() {
			ui.Text(c, draft.errorText).FontSize(12).TextColor(errorInk(pal.dark)).FixedLineHeight(18)
		})
	}
}

func (a *lab) submitSpeakerID(s *speakerSettingsState, key int) {
	entry, valid := a.editableSpeaker(key)
	if !valid || s.id.value == s.id.source || entry.ID != s.id.source {
		return
	}
	if err := a.doc.Editor.ValidateSpeakerID(key, s.id.value); err != nil {
		s.id.errorText = speakerEditError(err)
		return
	}
	s.id.errorText = ""
	if entry.IDCount > 0 {
		s.rename = true
		return
	}
	a.renameSpeaker(s, key)
}

func (a *lab) renameSpeaker(s *speakerSettingsState, key int) {
	entry, valid := a.editableSpeaker(key)
	if !valid || entry.ID != s.id.source {
		return
	}
	wanted := s.id.value
	if err := a.doc.Editor.RenameScriptSpeaker(key, wanted); err != nil {
		s.id.errorText = speakerEditError(err)
		return
	}
	s.id.sync(wanted)
	s.rename = false
	a.settingsPage.pendingFocus = a.settingsPage.control("script-speaker-id-input")
	a.ui.Invalidate()
}

func (a *lab) commitSpeakerDraft(key int, draft *speakerDraft, edit func(string) error) {
	if draft.value == draft.source {
		return
	}
	if _, editable := a.editableSpeaker(key); editable {
		if err := edit(draft.value); err != nil {
			draft.errorText = speakerEditError(err)
			return
		}
		draft.sync(draft.value)
		a.ui.Invalidate()
	}
}

func speakerInitial(name string) string {
	if name == "" {
		return ""
	}
	_, size := utf8.DecodeRuneInString(name)
	return name[:size]
}
