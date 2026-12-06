package main

import (
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
	"ktory-lab/locales"
)

const (
	speakerListWidth  = 220
	speakerListGap    = 24
	speakerMinColumns = 560
	speakerRowHeight  = 48
)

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
	listScroll                        panelScroll
	reveal, focusID, rename           bool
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
	a.openSettingsPage("speakers", "")
	a.settingsPage.focusSearch = false
	s := a.speakerSettingsState()
	s.selectSpeaker(a.doc.Editor.NewSpeaker())
	s.query, s.queryPreedit = "", ""
	s.reveal, s.focusID = true, true
	a.settingsPage.scroll.reset()
	a.ui.Invalidate()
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
	if original == "" {
		original = "zh"
	}
	if name := entry.Names[strings.ToLower(original)]; name != "" {
		return name
	}
	if entry.ID == "" && len(entry.Names) > 0 {
		return entry.Names[slices.Sorted(maps.Keys(entry.Names))[0]]
	}
	return entry.ID
}

func speakerEditError(err error) string {
	switch {
	case errors.Is(err, ktory.ErrSpeakerID):
		return tr("scriptSpeakerInvalidID")
	case errors.Is(err, ktory.ErrSpeakerDuplicate):
		return tr("scriptSpeakerDuplicateID")
	case errors.Is(err, ktory.ErrSpeakerName), errors.Is(err, ktory.ErrSpeakerNameRequired), errors.Is(err, ktory.ErrSpeakerLanguage):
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

func (a *lab) speakerSettings(c *ui.Context, pal palette, width, viewportHeight float32, content *settingsContent) {
	s := a.speakerSettingsState()
	original, languages := a.scriptSettingsLanguages()
	if original == "" {
		original = "zh"
	}
	entries, uses := s.model()
	s.assets.frameStart = s.assets.tick + 1
	s.assets.trim()

	content.add("script-speaker-top", 34, func() {
		name := tr("scriptSpeakerNew")
		buttonWidth := settingButtonWidth(c, settingAction{name: name})
		ui.Row(c).Size(width, 34).Gap(8).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			pageSearch(c, "script-speaker-search", min(220, max(0, width-buttonWidth-8)), pal,
				&s.query, tr("scriptSpeakerSearch"), &s.queryInput, &s.queryPreedit, new(bool), func() {
					a.finishSpeakerSettingsInput()
					s.listScroll.reset()
				}, a.handleApplicationOverlayKey)
			a.settingButton(c, pal, "script-speaker-new", settingAction{name: name, run: a.newScriptSpeaker})
		})
	})

	if len(uses) != 0 {
		content.space(12)
		content.add("script-speaker-undeclared-notice", 32, func() {
			ink := ui.Hex("#B77A1C")
			if pal.dark {
				ink = ui.Hex("#E2A643")
			}
			ui.Row(c).Size(width, 32).Gap(8).PaddingX(8).AlignItems(ui.Center).Radius(8).
				Background(ink.Alpha(.12)).Children(func() {
				label := speakerNotice(uses)
				ui.Text(c, label).FontSize(13).TextColor(pal.text).SingleLine().MinWidth(0).Grow(1).
					Tooltip(label + "\n" + tr("scriptSpeakerUndeclaredHelp"))
				a.settingTextButton(c, pal, "script-speaker-fill", tr("scriptSpeakerFillDeclarations"), a.openDeclareSpeakers).AlignSelf(ui.Center)
			})
		})
	}
	content.space(12)
	query := strings.ToLower(strings.TrimSpace(searchQuery(s.query, s.queryPreedit)))
	shown := make([]ktory.ScriptSpeaker, 0, len(entries))
	var selected ktory.ScriptSpeaker
	selectedIndex := -1
	for _, entry := range entries {
		if speakerEntryMatches(entry, query) || (entry.ID == "" && query == "") {
			if entry.Key == s.selected {
				selected, selectedIndex = entry, len(shown)
			}
			shown = append(shown, entry)
		}
	}
	if selectedIndex < 0 && len(shown) != 0 {
		selected, selectedIndex = shown[0], 0
		s.selectSpeaker(selected.Key)
	}
	var shownUses []ktory.SpeakerUse
	for _, use := range uses {
		if speakerMatches(query, use.Name) {
			shownUses = append(shownUses, use)
		}
	}

	listWidth, listHeight := width, max(96, min(float32(6*speakerRowHeight), speakerListHeight(len(shown), len(shownUses))))
	stacked := width < speakerMinColumns
	detailWidth := width
	if !stacked {
		listWidth, detailWidth = speakerListWidth, width-speakerListWidth-speakerListGap
		listHeight = max(120, viewportHeight-content.height)
	}
	if s.reveal && selectedIndex >= 0 {
		top := float32(selectedIndex * speakerRowHeight)
		s.listScroll.wheel.Reset()
		s.listScroll.viewport.Snap(float64(max(0, top-listHeight+speakerRowHeight)))
		s.reveal = false
	}

	var detail settingsContent
	if selectedIndex >= 0 {
		a.speakerDetails(c, pal, s, detailWidth, &detail, selected, original, languages)
	}
	switch {
	case stacked:
		content.add("script-speaker-list", listHeight, func() {
			a.speakerList(c, pal, listWidth, listHeight, s, original, shown, shownUses)
		})
		if detail.height != 0 {
			content.space(speakerListGap)
			if s.focusID && content.height+56 > viewportHeight {
				a.settingsPage.scroll.viewport.Snap(float64(max(0, content.height-16)))
			}
			content.add("script-speaker-detail", detail.height, func() {
				drawSpeakerDetail(c, detail, detailWidth, 0)
			})
		}
	default:
		content.add("script-speaker-columns", max(listHeight, detail.height), func() {
			ui.Box(c).Absolute().Top(0).Left(0).Size(listWidth, listHeight).Children(func() {
				a.speakerList(c, pal, listWidth, listHeight, s, original, shown, shownUses)
			})
			drawSpeakerDetail(c, detail, detailWidth, listWidth+speakerListGap)
		})
	}
}

func drawSpeakerDetail(c *ui.Context, detail settingsContent, width, left float32) {
	for index, item := range detail.items {
		key := item.id
		if key == "" {
			key = "script-speaker-detail-" + strconv.Itoa(index)
		}
		ui.Column(c).Key(key).Absolute().Top(item.y).Left(left).Size(width, item.height).Children(item.draw)
	}
}

func speakerListHeight(declared, undeclared int) float32 {
	height := float32((declared + undeclared) * speakerRowHeight)
	if undeclared > 0 {
		height += 22
	}
	return height
}

func (a *lab) speakerList(c *ui.Context, pal palette, width, height float32, s *speakerSettingsState,
	original string, entries []ktory.ScriptSpeaker, uses []ktory.SpeakerUse) {
	listHeight := speakerListHeight(len(entries), len(uses))
	if listHeight == 0 {
		label := tr("scriptSpeakerEmpty")
		if searchQuery(s.query, s.queryPreedit) != "" {
			label = tr("scriptSpeakerNoResults")
		}
		ui.Column(c).Size(width, height).Center().PaddingX(8).Children(func() {
			ui.Text(c, label).FontSize(13).TextColor(pal.speaker).TextAlign(ui.Center).MaxWidth(max(1, width-16))
		})
		return
	}
	scroll := &s.listScroll
	scroll.height, scroll.limit = height, float64(max(0, listHeight-height))
	scroll.clampEdges = true
	scroll.update(c, a.now, a.frameDelta(), a.reduceMotion(c))
	offset := float32(scroll.viewport.Value)
	ui.Box(c).Key("script-speaker-scroll").Size(width, height).Clip().HandleInput(scroll.input).Children(func() {
		ui.Column(c).Absolute().Top(-offset).Left(0).Width(width).Height(listHeight).Children(func() {
			for index, entry := range entries {
				name := speakerDisplayName(entry, original)
				if name == "" {
					name = tr("scriptSpeakerInvalidDeclaration")
				}
				detail := speakerMessage("scriptSpeakerRowDetail", map[string]any{"id": entry.ID, "count": entry.Count})
				line, _ := a.speakerEntryError(entry)
				button := ui.ButtonBase(c).Key(entry.Key).Label(name).
					Size(width, speakerRowHeight).Radius(6).PaddingX(8).Row().AlignItems(ui.Center).
					AccessSelected(s.selected == entry.Key).Bind(a.settingsPage.control("speaker-list-" + strconv.Itoa(entry.Key))).
					HandleInput(a.handleApplicationOverlayKey)
				if s.selected == entry.Key {
					button.Background(pal.text.Alpha(.10))
				} else if button.Hovered() {
					button.Background(pal.text.Alpha(.06))
				}
				button.Children(func() {
					portrait := ""
					if line == 0 && float32(index*speakerRowHeight) >= offset-speakerRowHeight &&
						float32(index*speakerRowHeight) <= offset+height {
						portrait = entry.PortraitID
					}
					a.speakerAvatar(c, pal, name, portrait, 32, false)
					speakerListLabel(c, pal, name, detail, line != 0)
				}).OnClick(func() {
					a.finishSpeakerSettingsInput()
					if !s.rename || s.selected == entry.Key {
						s.selectSpeaker(entry.Key)
					}
				})
			}
			if len(uses) > 0 {
				ui.Text(c, tr("scriptSpeakerUndeclared")).Height(22).PaddingX(8).FontSize(11).TextColor(pal.speaker)
			}
			for _, use := range uses {
				row := ui.Row(c).Key(use.Name).Size(width, speakerRowHeight).PaddingX(8).Radius(6).AlignItems(ui.Center)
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
			}
		})
	})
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
	content.heading(c, pal, tr("scriptSpeakerID"))
	content.add("script-speaker-identifier", 30, func() {
		input := a.speakerInput(c, pal, "script-speaker-id-input", tr("scriptSpeakerID"), width, 30,
			&s.id, false, func() { a.submitSpeakerID(s, entry.Key) })
		if s.focusID {
			input.Focus()
			input.SetTextSelection(0, len(s.id.value))
			s.focusID = false
		}
	})
	speakerFieldError(c, pal, content, &s.id)
	if s.rename {
		content.add("script-speaker-rename", 30, func() {
			ui.Row(c).Width(width).Height(30).AlignItems(ui.Center).Gap(8).Children(func() {
				label := speakerMessage("scriptSpeakerRenameNotice", map[string]any{"count": entry.IDCount, "name": s.id.value})
				ui.Text(c, label).FontSize(12).TextColor(pal.speaker).MinWidth(0).Grow(1)
				a.settingButton(c, pal, "script-speaker-rename-confirm", settingAction{
					name: tr("scriptSpeakerRename"), run: func() { a.renameSpeaker(s, entry.Key) },
				})
				a.settingTextButton(c, pal, "script-speaker-rename-cancel", tr("settingsCancel"), func() {
					s.rename = false
					s.id.value, s.id.errorText = s.id.source, ""
				})
			})
		})
	}

	content.space(20)
	content.heading(c, pal, tr("scriptSpeakerDisplayName"))
	codes := appendSpeakerLanguages(nil, original)
	codes = appendSpeakerLanguages(codes, languages...)
	codes = appendSpeakerLanguages(codes, s.extraCodes...)
	for _, code := range codes {
		lang := strings.ToLower(code)
		draft := s.names[lang]
		if draft == nil {
			draft = new(speakerDraft)
			s.names[lang] = draft
		}
		draft.sync(entry.Names[lang])
		content.add("script-speaker-name-"+lang, 36, func() {
			ui.Row(c).Size(width, 30).Gap(8).AlignItems(ui.Center).Children(func() {
				label := scriptLanguageLabel(code)
				ui.Text(c, label).Width(min(120, width*.4)).Shrink(0).FontSize(13).
					TextColor(pal.text).MinWidth(0).SingleLine()
				a.speakerInput(c, pal, "script-speaker-name-input-"+lang,
					speakerMessage("scriptSpeakerNameForLanguage", map[string]any{"language": label}),
					max(1, width-min(120, width*.4)-8), 30, draft, false,
					func() {
						a.commitSpeakerDraft(entry.Key, draft, func(value string) error {
							return a.doc.Editor.SetScriptSpeakerName(entry.Key, code, value)
						})
					})
			})
		})
		speakerFieldError(c, pal, content, draft)
	}
	content.add("script-speaker-add-language", 24, func() {
		a.speakerLanguageMenu(c, pal, s, codes)
	})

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
	help := tr("scriptSpeakerModifiersHelp")
	helpHeight := max(18, newPreviewText(help, interfaceFont(12, 18, 400), max(1, width), 0, 0).box.H)
	content.space(5)
	content.add("script-speaker-modifiers-help", helpHeight, func() {
		ui.Text(c, help).FontSize(12).FixedLineHeight(18).TextColor(pal.speaker).Width(width)
	})

	content.space(20)
	content.heading(c, pal, tr("scriptSpeakerAppearances"))
	firstUseID := a.doc.Editor.SourceLineID(entry.FirstLine)
	content.add("script-speaker-appearances", 28, func() {
		label := tr("scriptSpeakerUnused")
		if entry.Count > 0 {
			label = speakerMessage("scriptSpeakerAppearancesCount",
				map[string]any{"count": entry.Count, "line": entry.FirstLine + 1})
		}
		ui.Row(c).Width(width).Height(24).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, label).FontSize(13).TextColor(pal.text).MinWidth(0).SingleLine()
			if entry.Count > 0 {
				a.settingTextButton(c, pal, "script-speaker-jump", tr("scriptSpeakerJump"), func() {
					a.jumpToSpeakerLine(firstUseID)
				})
			}
		})
	})

	content.space(20)
	content.heading(c, pal, tr("scriptSpeakerSource"))
	rawFont := sourceFont()
	rawFont.Size, rawFont.LineHeight = 12, 1.5
	rawHeight := max(18, newPreviewText(entry.Raw, rawFont, max(1, width-20), 0, 0).box.H) + 20
	content.add("script-speaker-source", rawHeight, func() {
		ui.Column(c).Size(width, rawHeight).Padding(10).Radius(8).Background(pal.text.Alpha(.04)).Children(func() {
			ui.Text(c, entry.Raw).Font(rawFont.Family).FontSize(rawFont.Size).FixedLineHeight(18).TextColor(pal.text).Selectable()
		})
	})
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
	return slices.ContainsFunc(codes, func(prior string) bool { return strings.EqualFold(prior, code) })
}

func (a *lab) speakerLanguageMenu(c *ui.Context, pal palette, s *speakerSettingsState, codes []string) {
	const id = "script-speaker-language-menu"
	label := tr("scriptSpeakerOtherLanguage")
	button := ui.ButtonBase(c).Key(id).Label(label).Height(24).AlignSelf(ui.Start).HasPopup(ui.PopupMenu).
		Bind(a.settingsPage.control(id)).HandleInput(a.handleApplicationOverlayKey)
	button.Children(func() {
		text := ui.Text(c, label).FontSize(12).TextColor(pal.speaker)
		if button.Hovered() {
			text.Underline()
		}
	})
	items := func() []menuItem {
		var entries []menuItem
		for _, code := range scriptCommonLanguages {
			entries = append(entries, menuItem{label: scriptLanguageLabel(code), disabled: speakerLanguageListed(codes, code), action: func() {
				s.extraCodes = appendSpeakerLanguages(s.extraCodes, code)
			}})
		}
		return append(entries, menuItem{label: tr("scriptSpeakerCustomLanguage"), action: func() {
			doc, key := a.doc, s.selected
			a.openScriptLanguageDialog(tr("scriptSpeakerLanguageCode"), "", func(code string) {
				if a.doc == doc && s.selected == key {
					s.extraCodes = appendSpeakerLanguages(s.extraCodes, code)
				}
			})
		}})
	}
	button.OnClick(func() { a.openDropdown(id, button.Bounds(), items()) })
	if a.menu.open && a.menu.id == id {
		a.refreshDropdown(id, items(), button.Bounds())
	}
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
		Bind(a.settingsPage.control(key)).HandleInput(a.handleApplicationOverlayKey).ObserveInput(func(event ui.InputEvent) {
		trackSearchPreedit(event, &s.fieldPreedit)
	}).OnChange(func() {
		draft.errorText = ""
		if draft == &s.id {
			s.rename = false
		}
	})
	outline := pal.text.Alpha(.12)
	if input.Focused() {
		outline = pal.text.Alpha(.40)
		s.commit = commit
	}
	if input.FocusLeft() {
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
