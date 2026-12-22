package main

import (
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

type speakerDeclarationDraft struct {
	use     ktory.SpeakerUse
	id      string
	checked bool
}

const (
	speakerReplacementMenu         = "script-speaker-replacement"
	speakerDeclarationLanguageMenu = "script-speaker-declaration-language"
)

type speakerSettingsDialog struct {
	open                bool
	motion              overlayMotion
	scroll              panelScroll
	entry               ktory.ScriptSpeaker
	deleteKey           int
	reassign            bool
	replacement         string
	declarations        []speakerDeclarationDraft
	language, errorText string
}

func (a *lab) openDeclareSpeakers() {
	a.openDeclareSpeakerUses("")
}

func (a *lab) openDeclareSpeakerUses(name string) {
	a.finishSpeakerSettingsInput()
	s := a.speakerSettingsState()
	_, uses := s.model()
	if name != "" {
		index := slices.IndexFunc(uses, func(use ktory.SpeakerUse) bool { return use.Name == name })
		if index < 0 {
			return
		}
		uses = uses[index : index+1]
	}
	if len(uses) == 0 {
		return
	}
	a.openSettingsPage("speakers", "")
	a.settingsPage.focusSearch = false
	original, _ := a.scriptSettingsLanguages()
	dialog := speakerSettingsDialog{open: true, language: speakerNameLanguage(original)}
	var assigned []string
	for _, use := range uses {
		id := a.doc.Editor.SpeakerIDSuggestion(use.Name, assigned)
		assigned = append(assigned, id)
		dialog.declarations = append(dialog.declarations, speakerDeclarationDraft{use: use, id: id, checked: true})
	}
	s.dialog = dialog
	a.ui.Invalidate()
}

func (a *lab) openDeleteSpeaker(key int) {
	a.finishSpeakerSettingsInput()
	entry, ok := a.editableSpeaker(key)
	if !ok {
		return
	}
	a.speakerSettingsState().dialog = speakerSettingsDialog{open: true, deleteKey: key, entry: entry}
	a.ui.Invalidate()
}

func (a *lab) renderSpeakerSettingsDialog(c *ui.Context, pal palette) {
	s := a.speakerSettingsState()
	dialog := &s.dialog
	if !a.settingsPage.open || a.settingsPage.category != "speakers" {
		dialog.open = false
	}
	if !dialog.open && dialog.motion.fade.Value == 0 {
		return
	}
	if dialog.deleteKey == 0 {
		a.renderDeclareSpeakers(c, pal, s)
		return
	}
	if dialog.open {
		if entry, valid := a.editableSpeaker(dialog.deleteKey); valid {
			dialog.entry = entry
		} else {
			dialog.open = false
		}
	}
	a.renderDeleteSpeaker(c, pal, s, dialog.entry)
}

type scriptDialogStyle struct {
	pad, gap, maxHeight float32
	dismiss             func()
}

func (a *lab) scriptSettingsDialogLook(c *ui.Context, pal palette, open *bool, motion *overlayMotion, key, title string, width float32,
	body func(float32), styles ...scriptDialogStyle) {
	style := scriptDialogStyle{pad: 16, gap: 8}
	if len(styles) != 0 {
		style = styles[0]
	}
	windowWidth, _ := c.Size()
	width = min(width, max(1, windowWidth-20))
	alpha, offset := a.animateOverlay(c, motion, *open, -8)
	draw := func(backdrop, panel ui.Element) {
		veil := float32(.20)
		if pal.dark {
			veil = .30
		}
		backdrop.Background(ui.RGBA(0, 0, 0, veil*alpha))
		shape := panel.Key(key).Label(title).Width(width).Radius(12).Background(popupFill(pal)).
			Translate(0, offset).Opacity(alpha).
			Shadow(0, 2, 24, 0, ui.RGBA(0, 0, 0, .14)).Padding(style.pad).Gap(style.gap)
		if style.maxHeight > 0 {
			shape.MaxHeight(style.maxHeight)
		}
		shape.Children(func() {
			ui.Text(c, title).FontSize(15).TextColor(pal.text).MinWidth(0).Shrink(0)
			body(max(1, width-2*style.pad))
		})
	}
	c.Key(key)
	if *open {
		visible := true
		ui.DialogBase(c, &visible, draw)
		if !visible {
			if a.menu.open && (a.menu.id == speakerReplacementMenu && key == "script-speaker-delete-dialog" ||
				a.menu.id == speakerDeclarationLanguageMenu && key == "script-speaker-declare-dialog") {
				a.menu.open = false
			} else if style.dismiss != nil {
				style.dismiss()
			} else {
				*open = false
			}
			c.AnimationFrame()
		}
	} else if alpha > 0 {
		ui.Overlay(c, func() {
			backdrop := ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Center().IgnoreInput(true).AccessHidden(true)
			backdrop.Children(func() { draw(backdrop, ui.Box(c)) })
		})
	}
}

func speakerDialogActions(c *ui.Context, pal palette, dialog *speakerSettingsDialog, label string, disabled bool, run func()) {
	ui.Row(c).Height(30).Gap(6).Justify(ui.End).Children(func() {
		barButton(c, tr("settingsCancel"), pal, false, func() { dialog.open = false })
		barButton(c, label, pal, true, run).Disabled(disabled)
	})
	if dialog.errorText != "" {
		ui.Text(c, dialog.errorText).FontSize(12).TextColor(errorInk(pal.dark))
	}
}

func (a *lab) renderDeclareSpeakers(c *ui.Context, pal palette, s *speakerSettingsState) {
	dialog := &s.dialog
	title := tr("scriptSpeakerFillTitle")
	a.scriptSettingsDialogLook(c, pal, &dialog.open, &dialog.motion, "script-speaker-declare-dialog", title, 520, func(width float32) {
		_, windowHeight := c.Size()
		ui.Row(c).Size(width, 28).AlignItems(ui.Center).Gap(8).Children(func() {
			name := tr("scriptSpeakerNameLanguage")
			ui.Text(c, name).FontSize(13).TextColor(pal.text).SingleLine().MinWidth(0).Grow(1)
			label := speakerLanguageLabel(dialog.language)
			button := speakerDropdown(c, pal, speakerDeclarationLanguageMenu, label, min(width, max(144, settingsDropdownWidth(c, label)))).
				Label(name + " · " + label).HasPopup(ui.PopupMenu)
			button.OnClick(func() {
				_, languages := a.scriptSettingsLanguages()
				items := a.speakerLanguageOptions(s, dialog.language, []string{dialog.language}, languages, func(code string) {
					dialog.language, dialog.errorText = code, ""
				})
				a.openDropdown(speakerDeclarationLanguageMenu, button.Bounds(), items)
			})
		})
		height := min(max(36, windowHeight-188), float32(len(dialog.declarations)*38))
		scroll := &dialog.scroll
		scroll.height, scroll.limit = height, float64(max(0, float32(len(dialog.declarations)*38)-height))
		scroll.clampEdges = true
		scroll.update(c, a.now, a.frameDelta(), a.reduceMotion(c))
		ui.Box(c).Size(width, height).Clip().HandleInput(scroll.input).Children(func() {
			ui.Column(c).Absolute().Top(-float32(scroll.viewport.Value)).Left(0).Width(width).Children(func() {
				for i := range dialog.declarations {
					row := &dialog.declarations[i]
					ui.Row(c).Key(row.use.Name).Size(width, 38).AlignItems(ui.Center).Gap(8).Children(func() {
						checkbox := ui.CheckboxBase(c, &row.checked).Label(row.use.Name).Size(18, 18).Shrink(0).
							Radius(4).Border(1, pal.text.Alpha(.20))
						if row.checked {
							checkbox.Background(pal.text).Draw(func(out *ui.Painter, box ui.Rect) {
								out.StrokePolyline([][2]float32{
									{box.X + 4, box.Y + 9}, {box.X + 7, box.Y + 12}, {box.X + 14, box.Y + 5},
								}, 1.5, pal.paper)
							})
						}
						ui.Text(c, row.use.Name).FontSize(13).TextColor(pal.text).SingleLine().MinWidth(0).Grow(1)
						ui.Text(c, speakerCount(row.use.Count)).FontSize(11).TextColor(pal.speaker).Shrink(0)
						c.Key("declare-id-" + strconv.Itoa(i))
						draftLabel := speakerMessage("scriptSpeakerIDForName", map[string]any{"name": row.use.Name})
						input := ui.TextInputBase(c, &row.id).Label(draftLabel).FontSize(13).TextColor(pal.text).
							Size(min(174, width*.38), 30).Radius(6).PaddingX(8).Background(popupFill(pal)).
							CaretColor(pal.text).FocusRing(false).Disabled(!row.checked).OnChange(func() { dialog.errorText = "" })
						outline := pal.text.Alpha(.12)
						if input.Focused() {
							outline = pal.text.Alpha(.40)
						}
						input.Border(1, outline)
					})
				}
			})
		})
		ui.Text(c, tr("scriptSpeakerFillHelp")).FontSize(12).TextColor(pal.speaker)
		checked := slices.ContainsFunc(dialog.declarations, func(row speakerDeclarationDraft) bool { return row.checked })
		speakerDialogActions(c, pal, dialog, tr("scriptSpeakerFillConfirm"), !checked, func() {
			a.applySpeakerDeclarations(s)
		})
	})
}

func (a *lab) applySpeakerDeclarations(s *speakerSettingsState) {
	if s.document != a.doc {
		s.dialog.open = false
		return
	}
	dialog := &s.dialog
	add := make([]ktory.SpeakerAddition, 0, len(dialog.declarations))
	for _, row := range dialog.declarations {
		if row.checked {
			add = append(add, ktory.SpeakerAddition{ID: row.id, Language: dialog.language, Name: row.use.Name})
		}
	}
	if len(add) == 0 {
		return
	}
	if err := a.doc.Editor.DeclareSpeakers(add); err != nil {
		dialog.errorText = speakerEditError(err)
		return
	}
	entries, _ := s.model()
	for _, entry := range entries {
		if entry.ID == add[0].ID {
			s.selectSpeaker(entry.Key)
			break
		}
	}
	s.query, s.queryPreedit = "", ""
	dialog.open = false
	a.settingsPage.scroll.reset()
	a.ui.Invalidate()
}

func (a *lab) renderDeleteSpeaker(c *ui.Context, pal palette, s *speakerSettingsState, entry ktory.ScriptSpeaker) {
	dialog := &s.dialog
	original, _ := a.scriptSettingsLanguages()
	name := speakerDisplayName(entry, original)
	title := speakerMessage("scriptSpeakerDeleteTitle", map[string]any{"name": name})
	a.scriptSettingsDialogLook(c, pal, &dialog.open, &dialog.motion, "script-speaker-delete-dialog", title, 520, func(width float32) {
		detail := tr("scriptSpeakerDeleteDeclarationOnly")
		if entry.Count > 0 {
			detail = speakerMessage("scriptSpeakerDeleteCount", map[string]any{"count": entry.Count})
		}
		ui.Text(c, detail).FontSize(13).TextColor(pal.speaker)
		if entry.Count > 0 {
			var other []ktory.ScriptSpeaker
			entries, _ := s.model()
			for _, candidate := range entries {
				if line, _ := a.speakerEntryError(candidate); line == 0 && candidate.Key != entry.Key && candidate.Reference != "" {
					other = append(other, candidate)
				}
			}
			ui.RadioGroup(c, func() {
				ui.Column(c).Width(width).Gap(6).Children(func() {
					ui.Radio(c, &dialog.reassign, false, tr("scriptSpeakerRetainLines")).FontSize(13)
					ui.Row(c).Width(width).AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Radio(c, &dialog.reassign, true, tr("scriptSpeakerReassignLines")).
							FontSize(13).Disabled(len(other) == 0).MinWidth(0)
						label := tr("scriptSpeakerSelectReplacement")
						for _, candidate := range other {
							if candidate.Reference == dialog.replacement {
								label = speakerDisplayName(candidate, original)
								break
							}
						}
						button := speakerDropdown(c, pal, speakerReplacementMenu, label, 145).Disabled(len(other) == 0).HasPopup(ui.PopupMenu)
						button.OnClick(func() {
							var items []menuItem
							for _, candidate := range other {
								items = append(items, menuItem{label: speakerDisplayName(candidate, original), action: func() {
									dialog.replacement, dialog.reassign = candidate.Reference, true
								}})
							}
							a.openDropdown(speakerReplacementMenu, button.Bounds(), items)
						})
					})
				})
			})
		}
		speakerDialogActions(c, pal, dialog, tr("scriptSpeakerDeleteConfirm"), dialog.reassign && dialog.replacement == "", func() {
			a.deleteSpeaker(s)
		})
	})
}

func (a *lab) deleteSpeaker(s *speakerSettingsState) {
	dialog := &s.dialog
	if _, ok := a.editableSpeaker(dialog.deleteKey); s.document != a.doc || !ok {
		dialog.open = false
		return
	}
	replacement := ""
	if dialog.reassign {
		replacement = dialog.replacement
		if replacement == "" {
			return
		}
	}
	if err := a.doc.Editor.DeleteScriptSpeaker(dialog.deleteKey, replacement); err != nil {
		dialog.errorText = speakerEditError(err)
		return
	}
	dialog.open = false
	s.selectSpeaker(0)
	a.backSettingsPage()
	a.ui.Invalidate()
}
