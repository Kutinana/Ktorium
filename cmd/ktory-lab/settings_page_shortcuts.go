package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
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

func (a *lab) shortcutSettings(c *ui.Context, pal palette, width float32, content *settingsContent) {
	s := a.settingsPage
	query := searchQuery(s.shortcutQuery, s.shortcutPreedit)
	name := ""
	for _, command := range shortcutCommands {
		bindings := a.shortcutBindings(command.ID)
		if !shortcutMatches(query, command.Name(), command.Group(), menuCommandKeywords(command.ID), shortcutBindingParts(bindings)) {
			continue
		}
		if name == "" {
			name = messages().SettingsShortcutCommands()
			content.heading(c, pal, name)
		}
		recording := s.recording.id == command.ID
		height := float32(32)
		if recording {
			height += 34
			if s.recording.message != "" || s.recording.conflict != "" {
				height += 52
			}
		}
		content.add("binding-"+command.ID, height, func() {
			a.shortcutSettingRow(c, pal, width, command, bindings, recording, height)
		})
	}
	fixed := false
	for i, item := range fixedShortcuts {
		bindings := item.Bindings()
		if !shortcutMatches(query, item.Name(), item.Group(), "", bindings) {
			continue
		}
		if !fixed {
			if name != "" {
				content.space(28)
			}
			content.heading(c, pal, messages().SettingsShortcutFixed())
			fixed = true
		}
		content.add(fmt.Sprintf("fixed-%d", i), 32, func() {
			ui.Row(c).Width(width).Height(32).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, item.Name()).Tooltip(item.Name()).FontSize(13).TextColor(pal.text).SingleLine().MinWidth(0).Grow(1)
				shortcutKeycaps(c, pal, bindings)
			})
		})
	}
	if name == "" && !fixed {
		content.add("", 32, func() {
			ui.Text(c, messages().SettingsNoResults()).FontSize(13).TextColor(pal.speaker)
		})
	}
	content.space(24)
	content.add("RestoreShortcuts", 24, func() {
		a.settingTextButton(c, pal, "restore-all-bindings", messages().SettingsRestoreShortcuts(), a.confirmRestoreShortcuts)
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

func (a *lab) shortcutSettingRow(c *ui.Context, pal palette, width float32, command shortcutCommand,
	bindings []shortcutChord, recording bool, height float32) {
	s := a.settingsPage
	row := ui.Column(c).Width(width).Height(height)
	over := row.Hovered()
	row.Children(func() {
		ui.Row(c).Width(width).Height(32).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, command.Name()).Tooltip(command.Name()).FontSize(13).TextColor(pal.text).SingleLine().MinWidth(0).Grow(1)
			if recording {
				return
			}
			if len(bindings) == 0 {
				a.shortcutBindingButton(c, pal, command.ID, 0, nil)
			} else {
				for slot, chord := range bindings {
					if slot > 0 {
						ui.Text(c, messages().ShortcutAlternative()).FontSize(11).TextColor(pal.speaker)
					}
					a.shortcutBindingButton(c, pal, command.ID, slot, [][]string{chord.Parts()})
				}
			}
			first, second := s.control(settingsBindingKey(command.ID, 0)), s.control(settingsBindingKey(command.ID, 1))
			add, restore := command.ID+".add", command.ID+".restore"
			if len(bindings) == 1 && (over || first.Focused(c) || s.control(add).Focused(c)) {
				label := messages().SettingsAddShortcut()
				button := ui.ButtonBase(c).Key("add").Label(label).Tooltip(label).Size(24, 24).Radius(6).
					Bind(s.focusControl(add)).HandleInput(a.handleApplicationOverlayKey)
				if button.Hovered() {
					button.Background(pal.text.Alpha(.08))
				}
				button.Children(func() { ui.Text(c, "+").FontSize(15).TextColor(pal.speaker) }).
					OnClick(func() { a.startSettingsRecording(command.ID, 1) })
			} else {
				ui.Box(c).Size(24, 24).Shrink(0)
			}
			label := messages().SettingsRestoreDefault()
			if a.shortcutChanged(command.ID) && (over || s.control(restore).Focused(c) || first.Focused(c) || second.Focused(c)) {
				a.settingTextButton(c, pal, restore, label, func() {
					a.restoreShortcut(command.ID)
					first.Focus()
				})
			} else {
				ui.Box(c).Size(settingLabelWidth(c, label, 12), 24).Shrink(0)
			}
		})
		if recording {
			label := messages().SettingsRecordingShortcut()
			ui.Row(c).Key("recorder").Label(label).Size(width, 28).PaddingX(8).Radius(6).
				Border(1, pal.text.Alpha(.30)).Focusable().FocusRing(false).AlignItems(ui.Center).
				Bind(s.registerFocus(&s.recordInput)).HandleInput(a.handleApplicationOverlayKey).Children(func() {
				ui.Text(c, label).FontSize(13).TextColor(pal.speaker)
			})
			a.settingsRecordingDetails(c, pal, width)
		}
	})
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

func (a *lab) shortcutBindingButton(c *ui.Context, pal palette, id string, slot int, bindings [][]string) {
	key := settingsBindingKey(id, slot)
	label := messages().SettingsRecordShortcut()
	if len(bindings) > 0 {
		label += " " + strings.Join(bindings[0], " ")
	}
	b := ui.ButtonBase(c).Key(key).Label(label).Height(28).Radius(6).PaddingX(4).
		Bind(a.settingsPage.focusControl(key)).HandleInput(a.handleApplicationOverlayKey)
	if b.Hovered() {
		b.Background(pal.text.Alpha(.08))
	}
	b.Children(func() { shortcutKeycaps(c, pal, bindings) }).
		OnClick(func() { a.startSettingsRecording(id, slot) })
}

func shortcutMatches(query, name, group, keywords string, parts [][]string) bool {
	return matchesSettingsText(query, name, group, keywords) || shortcutPartsMatch(query, parts) ||
		len(parts) == 0 && matchesSettingsText(query, messages().ShortcutUnbound())
}

func shortcutKeycaps(c *ui.Context, pal palette, bindings [][]string) {
	if len(bindings) == 0 {
		ui.Text(c, messages().ShortcutUnbound()).FontSize(11).TextColor(pal.speaker.Alpha(.60)).Shrink(0)
		return
	}
	ui.Row(c).Gap(4).Shrink(0).AlignItems(ui.Center).Children(func() {
		for i, chord := range bindings {
			if i > 0 {
				ui.Text(c, messages().ShortcutAlternative()).FontSize(11).TextColor(pal.speaker).Margin(0, 3).Shrink(0)
			}
			for _, part := range chord {
				ui.Row(c).Height(20).PaddingX(6).Radius(4).Border(1, pal.text.Alpha(.15)).AlignItems(ui.Center).Children(func() {
					ui.Text(c, part).FontSize(11).TextColor(pal.text).SingleLine().Shrink(0)
				})
			}
		}
	})
}
