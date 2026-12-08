package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"ktorium/motion"
)

type shortcutRecording struct {
	id, message, conflict string
	slot                  int
	chord                 shortcutChord
}

func (a *lab) startSettingsRecording(id string, slot int) {
	s := a.settingsPage
	s.recording = shortcutRecording{id: id, slot: slot}
	s.pendingFocus = &s.recordInput
	a.ui.Invalidate()
}

func (a *lab) endSettingsRecording() {
	s := a.settingsPage
	record := s.recording
	s.recording = shortcutRecording{}
	bindings := a.shortcutBindings(record.id)
	command, _ := shortcutByID(record.id)
	if shortcutMatches(s.shortcutQuery, command.Name(), command.Group(), menuCommandKeywords(command.ID), shortcutBindingParts(bindings)) {
		slot := min(record.slot, max(0, len(bindings)-1))
		s.pendingFocus = s.control(settingsBindingKey(record.id, slot))
	} else {
		s.pendingFocus = &s.shortcutInput
	}
	a.ui.Invalidate()
}

func (a *lab) recordSettingsShortcut(ev ui.InputEvent) bool {
	s := a.settingsPage
	record := &s.recording
	if ev.Key == ui.KeyEscape && ev.Mods == 0 {
		a.endSettingsRecording()
		return true
	}
	if ev.Mods == 0 && (ev.Key == ui.KeyBackspace || ev.Key == ui.KeyDelete) {
		a.clearShortcut(record.id, record.slot)
		a.endSettingsRecording()
		return true
	}
	if ev.Key == ui.KeyUnknown {
		return true
	}
	chord, message := recordShortcut(ev)
	record.message, record.conflict, record.chord = message, "", chord
	if message == "" {
		if owner, conflict := a.shortcutConflict(record.id, chord); conflict {
			record.conflict = owner.Name()
		} else {
			a.setShortcut(record.id, record.slot, chord)
			a.endSettingsRecording()
		}
	}
	a.ui.Invalidate()
	return true
}

func settingsBindingKey(id string, slot int) string {
	return fmt.Sprintf("%s.binding.%d", id, slot)
}

var commonShortcutIDs = map[string]bool{
	"file.new": true, "file.open": true, "file.save": true,
	"edit.undo": true, "edit.redo": true, "edit.find": true, "edit.replace": true,
	"view.writing": true, "view.performance": true, "view.translation": true, "view.script": true, "view.structure": true,
	"view.preview": true, "view.previewStage": true, "view.typewriter": true, "view.focus": true,
	"nav.preview": true, "app.commandPalette": true, "app.settings": true,
}

func (a *lab) shortcutSettings(c *ui.Context, pal palette, width float32, content *settingsContent) {
	s := a.settingsPage
	query := searchQuery(s.shortcutQuery, s.shortcutPreedit)
	if s.reveal != "" && s.shortcutTier == 0 {
		id := strings.TrimPrefix(s.reveal, "binding-")
		if strings.HasPrefix(s.reveal, "fixed-") || !commonShortcutIDs[id] {
			s.shortcutTier = 1
			s.shortcutExpandInit = false
		}
	}
	if query == "" {
		tier := settingRow{id: "shortcut-tier"}
		for i, key := range []string{"settingsShortcutCommon", "settingsShortcutAll"} {
			index := i
			tier.options = append(tier.options, settingChoice{key, s.shortcutTier == index, func() {
				if s.shortcutTier != index {
					s.shortcutTier = index
					a.ui.Invalidate()
				}
			}})
		}
		content.add("shortcut-tier", 36, func() {
			ui.Row(c).Width(width).Height(28).AlignItems(ui.Center).Children(func() {
				a.settingControl(c, pal, tier, measureSettingControl(c, tier), false)
			})
		})
	}
	target := 0.
	if query != "" || s.shortcutTier == 1 {
		target = 1
	}
	if !s.shortcutExpandInit || query != "" {
		s.shortcutExpand.Snap(target)
		s.shortcutExpandInit = true
	} else if !s.paintingOutgoing {
		if advanceSettingsSpring(&s.shortcutExpand, target, a.frameDelta(), motion.Layout, true, a.reduceMotion(c)) {
			c.AnimationFrame()
		}
	}
	expand := float32(max(0, min(1, s.shortcutExpand.Value)))
	name := ""
	for _, command := range shortcutCommands {
		common := commonShortcutIDs[command.ID]
		scale := float32(1)
		if !common {
			if expand <= 0.001 {
				continue
			}
			scale = expand
		}
		bindings := a.shortcutBindings(command.ID)
		if !shortcutMatches(query, command.Name(), command.Group(), menuCommandKeywords(command.ID), shortcutBindingParts(bindings)) {
			continue
		}
		if name == "" {
			name = messages().SettingsShortcutCommands()
			content.heading(c, pal, name)
		}
		a.addShortcutRow(c, pal, width, content, "binding-"+command.ID, command.Name(), command.ID, shortcutBindingParts(bindings), scale)
	}
	fixed := false
	if expand > 0.001 {
		for i, item := range fixedShortcuts {
			bindings := item.Bindings()
			if !shortcutMatches(query, item.Name(), item.Group(), "", bindings) {
				continue
			}
			if !fixed {
				if name != "" {
					content.space(28 * expand)
				}
				if expand >= 0.999 {
					content.heading(c, pal, messages().SettingsShortcutFixed())
				} else {
					content.add("", 18*expand, func() {
						ui.Box(c).Size(width, 18*expand).Clip().Opacity(expand).IgnoreInput(true).AccessHidden(true).Children(func() {
							ui.Text(c, messages().SettingsShortcutFixed()).FontSize(12).TextColor(pal.speaker).Role(ui.RoleHeading).Level(3)
						})
					})
					content.space(4 * expand)
				}
				fixed = true
			}
			a.addShortcutRow(c, pal, width, content, fmt.Sprintf("fixed-%d", i), item.Name(), "", bindings, expand)
		}
	}
	if name == "" && !fixed {
		content.add("", 32, func() {
			ui.Text(c, messages().SettingsNoResults()).FontSize(13).TextColor(pal.speaker)
		})
	}
	content.space(24)
	content.add("RestoreShortcuts", 24, func() {
		a.settingTextButton(c, pal, "restore-all-bindings", messages().SettingsRestoreShortcuts(), a.confirmRestoreShortcuts).AlignSelf(ui.End)
	})
}

func shortcutBindingParts(bindings []shortcutChord) [][]string {
	parts := make([][]string, len(bindings))
	for i, binding := range bindings {
		parts[i] = binding.Parts()
	}
	return parts
}

func shortcutPartsMatch(query string, bindings [][]string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	query = strings.NewReplacer(" ", "", "+", "", "ctrl", "⌘", "cmd", "⌘", "alt", "⌥", "option", "⌥", "shift", "⇧").Replace(query)
	for _, parts := range bindings {
		text := strings.ToLower(strings.Join(parts, ""))
		text = strings.NewReplacer(" ", "", "+", "", "ctrl", "⌘", "cmd", "⌘", "alt", "⌥", "option", "⌥", "shift", "⇧").Replace(text)
		if strings.Contains(text, query) {
			return true
		}
	}
	return false
}

type shortcutBindingLine struct {
	start, end int
	width      float32
}

func wrapShortcutBindings(width, separator float32, bindings []float32) []shortcutBindingLine {
	var lines []shortcutBindingLine
	line := shortcutBindingLine{}
	for i, w := range bindings {
		if i > 0 {
			w += separator
		}
		if line.end > line.start && line.width+w > width {
			lines = append(lines, line)
			line = shortcutBindingLine{start: i}
		}
		line.end, line.width = i+1, line.width+w
	}
	return append(lines, line)
}

func shortcutBindingWidth(c *ui.Context, parts []string) float32 {
	if len(parts) == 0 {
		return settingLabelWidth(c, messages().ShortcutUnbound(), 11)
	}
	width := float32(4 * (len(parts) - 1))
	for _, part := range parts {
		width += settingLabelWidth(c, part, 11) + 14
	}
	return width
}

func (a *lab) addShortcutRow(c *ui.Context, pal palette, width float32, content *settingsContent, key, name, id string, bindings [][]string, scale float32) {
	s := a.settingsPage
	recording := id != "" && s.recording.id == id
	if len(bindings) == 0 {
		bindings = [][]string{nil}
	}
	separator := settingLabelWidth(c, messages().ShortcutAlternative(), 12) + 8
	widths := make([]float32, len(bindings))
	for i, parts := range bindings {
		widths[i] = shortcutBindingWidth(c, parts)
	}
	nameFull := settingLabelWidth(c, name, 13)
	available := max(1, width-min(nameFull, 140)-16)
	// A very long individual chord still stays intact in a narrow card.
	stacked := false
	for i, w := range widths {
		if i > 0 {
			w += separator
		}
		stacked = stacked || w > available
	}
	if stacked {
		available = width
	}
	lines := wrapShortcutBindings(available, separator, widths)
	bindingWidth := float32(0)
	for _, line := range lines {
		bindingWidth = max(bindingWidth, line.width)
	}
	if recording {
		bindingWidth = min(available, settingLabelWidth(c, messages().SettingsRecordingShortcut(), 13)+18)
	}
	addable := id != "" && len(bindings) == 1 && len(bindings[0]) > 0
	changed := id != "" && a.shortcutChanged(id)
	actionsWidth := float32(0)
	if !recording {
		if addable {
			actionsWidth += 24
		}
		if changed {
			if addable {
				actionsWidth += 8
			}
			actionsWidth += settingLabelWidth(c, messages().SettingsRestoreDefault(), 12)
		}
	}
	nameWidth := max(1, width-bindingWidth-16)
	inlineActions := len(lines) == 1 && !stacked && actionsWidth > 0 && nameFull+actionsWidth+8 <= nameWidth
	if inlineActions {
		nameWidth -= actionsWidth + 8
	}
	if stacked {
		nameWidth = width
	}
	truncated := nameFull > width-16
	font := interfaceFont(13, 18, 400)
	label := newPreviewText(name, font, nameWidth, 0, 0)
	if truncated {
		label = previewSingleLine(name, font, nameWidth, 0, 0)
	}
	bindingHeight := float32(len(lines) * 28)
	if recording {
		bindingHeight = 28
	}
	mainHeight := max(32, label.box.H+4, bindingHeight)
	nameY, bindingY := (mainHeight-label.box.H)/2, (mainHeight-bindingHeight)/2
	if stacked && !recording {
		nameY = 3
		bindingY = label.box.H + 4
		mainHeight = bindingY + bindingHeight
	}
	height := mainHeight
	if actionsWidth > 0 && !inlineActions {
		height += 24
	}
	if recording && (s.recording.message != "" || s.recording.conflict != "") {
		height += 52
	}
	scaledHeight := height * scale
	content.add(key, scaledHeight, func() {
		drawRow := func() {
			row := ui.Column(c).Size(width, height)
		over := row.Hovered()
		actions := func() { a.shortcutRowActions(c, pal, id, addable, changed, over) }
		row.Children(func() {
			ui.Box(c).Size(width, mainHeight).Children(func() {
				title := settingsFormText(c, name, label, nameWidth, pal.text).
					Absolute().Left(0).Top(nameY)
				if truncated {
					title.Tooltip(name)
				}
				if recording {
					prompt := messages().SettingsRecordingShortcut()
					ui.Row(c).Key("recorder").Label(prompt).Absolute().Right(0).Top((mainHeight-28)/2).
						Size(bindingWidth, 28).PaddingX(8).Radius(6).Border(1, pal.text.Alpha(.30)).
						Focusable().FocusRing(false).AlignItems(ui.Center).Bind(s.registerFocus(&s.recordInput)).
						HandleInput(a.handleApplicationOverlayKey).Children(func() {
						ui.Text(c, prompt).FontSize(13).TextColor(pal.speaker).SingleLine().MinWidth(0)
					})
					return
				}
				if inlineActions {
					ui.Row(c).Absolute().Right(bindingWidth+8).Top((mainHeight-24)/2).
						Size(actionsWidth, 24).AlignItems(ui.Center).Justify(ui.End).Gap(8).Children(actions)
				}
				for i, line := range lines {
					ui.Row(c).Absolute().Right(0).Top(bindingY+float32(i*28)).
						Size(line.width, 28).AlignItems(ui.Center).Children(func() {
						for slot := line.start; slot < line.end; slot++ {
							if slot > 0 {
								ui.Text(c, messages().ShortcutAlternative()).Width(separator).TextAlign(ui.Center).
									FontSize(12).TextColor(pal.speaker).Shrink(0)
							}
							parts := bindings[slot]
							if id == "" {
								shortcutKeycaps(c, pal, parts)
							} else {
								a.shortcutBindingButton(c, pal, id, slot, parts, widths[slot])
							}
						}
					})
				}
			})
			if recording {
				a.settingsRecordingDetails(c, pal, width)
			} else if actionsWidth > 0 && !inlineActions {
				ui.Row(c).Width(width).Height(24).Justify(ui.End).AlignItems(ui.Center).Gap(8).Children(actions)
			}
		})
		}
		if scale >= 0.999 {
			drawRow()
			return
		}
		ui.Box(c).Size(width, scaledHeight).Clip().Opacity(scale).IgnoreInput(true).AccessHidden(true).Children(drawRow)
	})
}

func (a *lab) shortcutRowActions(c *ui.Context, pal palette, id string, addable, changed, hovered bool) {
	s := a.settingsPage
	first := s.control(settingsBindingKey(id, 0))
	add, restore := id+".add", id+".restore"
	if !hovered && !first.Focused(c) && !s.control(settingsBindingKey(id, 1)).Focused(c) &&
		!s.control(add).Focused(c) && !s.control(restore).Focused(c) {
		return
	}
	if addable {
		label := messages().SettingsAddShortcut()
		button := ui.ButtonBase(c).Key("add").Label(label).Tooltip(label).Size(24, 24).Radius(6).
			Bind(s.focusControl(add)).HandleInput(a.handleApplicationOverlayKey)
		if button.Hovered() {
			button.Background(pal.text.Alpha(.08))
		}
		button.Draw(func(p *ui.Painter, box ui.Rect) {
			x, y := box.X+box.W/2, box.Y+box.H/2
			p.StrokePolyline([][2]float32{{x - 4, y}, {x + 4, y}}, 1.5, pal.speaker)
			p.StrokePolyline([][2]float32{{x, y - 4}, {x, y + 4}}, 1.5, pal.speaker)
		}).
			OnClick(func() { a.startSettingsRecording(id, 1) })
	}
	if changed {
		a.settingTextButton(c, pal, restore, messages().SettingsRestoreDefault(), func() {
			a.restoreShortcut(id)
			first.Focus()
		})
	}
}

func (a *lab) settingsRecordingDetails(c *ui.Context, pal palette, width float32) {
	record := &a.settingsPage.recording
	if record.message == "" && record.conflict == "" {
		return
	}
	ui.Column(c).Width(width).PaddingTop(4).Children(func() {
		if record.message != "" {
			ui.Text(c, tr(record.message)).FontSize(12).TextColor(pal.speaker)
			return
		}
		ui.Text(c, messages().SettingsShortcutConflict(record.conflict)).
			FontSize(12).FixedLineHeight(18).TextColor(pal.speaker)
		ui.Row(c).Width(width).Height(24).Justify(ui.End).Gap(8).Children(func() {
			a.settingTextButton(c, pal, "recording-replace", messages().SettingsShortcutReplace(), func() {
				a.setShortcut(record.id, record.slot, record.chord)
				a.endSettingsRecording()
			})
			a.settingTextButton(c, pal, "recording-cancel", messages().SettingsCancel(), a.endSettingsRecording)
		})
	})
}

func (a *lab) shortcutBindingButton(c *ui.Context, pal palette, id string, slot int, parts []string, width float32) {
	key := settingsBindingKey(id, slot)
	label := messages().SettingsRecordShortcut()
	if len(parts) > 0 {
		label += " " + strings.Join(parts, " ")
	}
	b := ui.ButtonBase(c).Key(key).Label(label).Size(width, 28).Shrink(0).Radius(6).Row().AlignItems(ui.Center).Justify(ui.End).
		Bind(a.settingsPage.focusControl(key)).HandleInput(a.handleApplicationOverlayKey)
	if b.Hovered() {
		b.Background(pal.text.Alpha(.08))
	}
	b.Children(func() { shortcutKeycaps(c, pal, parts) }).
		OnClick(func() { a.startSettingsRecording(id, slot) })
}

func shortcutMatches(query, name, group, keywords string, parts [][]string) bool {
	return matchesSettingsText(query, name, group, keywords) || shortcutPartsMatch(query, parts) ||
		len(parts) == 0 && matchesSettingsText(query, messages().ShortcutUnbound())
}

func shortcutKeycaps(c *ui.Context, pal palette, parts []string) {
	if len(parts) == 0 {
		ui.Text(c, messages().ShortcutUnbound()).FontSize(11).TextColor(pal.speaker.Alpha(.60)).Shrink(0)
		return
	}
	ui.Row(c).Width(shortcutBindingWidth(c, parts)).Gap(4).Shrink(0).AlignItems(ui.Center).Children(func() {
		for _, part := range parts {
			ui.Row(c).Size(settingLabelWidth(c, part, 11)+14, 20).Shrink(0).PaddingX(6).
				Radius(4).Border(1, pal.text.Alpha(.15)).AlignItems(ui.Center).Children(func() {
				ui.Text(c, part).FontSize(11).TextColor(pal.text).SingleLine().Shrink(0)
			})
		}
	})
}
