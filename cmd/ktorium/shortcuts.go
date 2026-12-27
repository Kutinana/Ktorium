package main

import (
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

// Ctrl denotes the platform's primary shortcut modifier in storage. The
// native event uses Command on macOS and Control on other systems.
type shortcutChord struct {
	Mods ui.Modifiers
	Key  ui.Key
}

var shortcutKeyNames = map[ui.Key]string{
	ui.KeyEnter: "Enter", ui.KeyEscape: "Esc", ui.KeyBackspace: "Backspace",
	ui.KeyTab: "Tab", ui.KeySpace: "Space", ui.KeyDelete: "Delete",
	ui.KeyInsert: "Insert", ui.KeyHome: "Home", ui.KeyEnd: "End",
	ui.KeyPageUp: "Page Up", ui.KeyPageDown: "Page Down",
	ui.KeyLeft: "←", ui.KeyRight: "→", ui.KeyUp: "↑", ui.KeyDown: "↓",
	ui.KeyMinus: "-", ui.KeyEqual: "=", ui.KeyComma: ",", ui.KeyPeriod: ".",
	ui.KeySlash: "/", ui.KeySemicolon: ";", ui.KeyQuote: "'",
	ui.KeyBracketLeft: "[", ui.KeyBracketRight: "]", ui.KeyBackslash: "\\",
	ui.KeyBackquote: "`",
}

func shortcutKeyName(key ui.Key) string {
	switch {
	case key >= ui.KeyA && key <= ui.KeyZ:
		return string('A' + rune(key-ui.KeyA))
	case key >= ui.Key0 && key <= ui.Key9:
		return string('0' + rune(key-ui.Key0))
	case key >= ui.KeyF1 && key <= ui.KeyF12:
		return "F" + strconv.Itoa(int(key-ui.KeyF1)+1)
	default:
		return shortcutKeyNames[key]
	}
}

func (ch shortcutChord) parts(mac, localized bool) []string {
	key := shortcutKeyName(ch.Key)
	if key == "" {
		return nil
	}
	parts := make([]string, 0, 4)
	ctrl, alt, shift := "Ctrl", "Alt", "Shift"
	if mac {
		ctrl, alt, shift = "⌘", "⌥", "⇧"
	}
	if ch.Mods&ui.Ctrl != 0 {
		parts = append(parts, ctrl)
	}
	if ch.Mods&ui.Alt != 0 {
		parts = append(parts, alt)
	}
	if ch.Mods&ui.Shift != 0 {
		parts = append(parts, shift)
	}
	if localized && ch.Key == ui.KeySpace {
		key = messages().ShortcutKeySpace()
	}
	return append(parts, key)
}

func (ch shortcutChord) Parts() []string { return ch.parts(runtime.GOOS == "darwin", true) }

func (ch shortcutChord) String() string {
	separator := "+"
	if runtime.GOOS == "darwin" {
		separator = ""
	}
	return strings.Join(ch.Parts(), separator)
}

func (ch shortcutChord) storageKey() string { return strings.Join(ch.parts(false, false), "+") }

func parseShortcut(s string) (shortcutChord, bool) {
	parts := strings.Split(s, "+")
	var chord shortcutChord
	for _, part := range parts[:len(parts)-1] {
		switch part {
		case "Ctrl":
			chord.Mods |= ui.Ctrl
		case "Alt":
			chord.Mods |= ui.Alt
		case "Shift":
			chord.Mods |= ui.Shift
		default:
			return shortcutChord{}, false
		}
	}
	for key := ui.KeyEnter; key <= ui.KeyZ; key++ {
		if shortcutKeyName(key) == parts[len(parts)-1] {
			chord.Key = key
			break
		}
	}
	if chord.storageKey() != s || shortcutValidation(chord) != "" {
		return shortcutChord{}, false
	}
	return chord, true
}

func shortcutValidation(chord shortcutChord) string {
	mods, key := chord.Mods, chord.Key
	switch {
	case mods&ui.Super != 0,
		mods == ui.Ctrl && key == ui.KeySpace,
		mods == ui.Ctrl && key == ui.KeyEscape,
		mods&ui.Alt != 0 && (key == ui.KeyTab || key == ui.KeyEscape || key == ui.KeyF4),
		mods&ui.Ctrl != 0 && mods&ui.Alt != 0 && key == ui.KeyDelete,
		runtime.GOOS == "darwin" && mods == ui.Ctrl && (key == ui.KeyTab || key == ui.KeyQ || key == ui.KeyW):
		return "shortcutSystemReserved"
	case mods & ^(ui.Ctrl|ui.Alt|ui.Shift) != 0,
		shortcutKeyName(key) == "",
		mods&(ui.Ctrl|ui.Alt) == 0 && (key < ui.KeyF1 || key > ui.KeyF12):
		if runtime.GOOS == "darwin" {
			return "shortcutNeedsModifierMac"
		}
		return "shortcutNeedsModifier"
	}
	return ""
}

func recordShortcut(ev ui.InputEvent) (shortcutChord, string) {
	chord := shortcutChord{ev.Mods, ev.Key}
	if runtime.GOOS == "darwin" {
		if ev.Mods&ui.Super != 0 {
			chord.Mods = (ev.Mods &^ ui.Super) | ui.Ctrl
		} else if ev.Mods == ui.Ctrl && ev.Key == ui.KeySpace {
			return chord, "shortcutSystemReserved"
		} else if ev.Mods&ui.Ctrl != 0 {
			return chord, "shortcutNeedsModifierMac"
		}
	}
	return chord, shortcutValidation(chord)
}

func shortcutByID(id string) (shortcutCommand, bool) {
	for _, cmd := range shortcutCommands {
		if cmd.ID == id {
			return cmd, true
		}
	}
	return shortcutCommand{}, false
}

func (a *lab) shortcutBindings(id string) []shortcutChord {
	cmd, ok := shortcutByID(id)
	if !ok {
		return nil
	}
	return a.commandBindings(cmd)
}

func (a *lab) commandBindings(cmd shortcutCommand) []shortcutChord {
	stored, custom := a.files.state.Settings.Keybindings[cmd.ID]
	if !custom {
		return cmd.Defaults
	}
	chords := make([]shortcutChord, 0, min(2, len(stored)))
	for _, s := range stored {
		if chord, ok := parseShortcut(s); ok && !slices.Contains(chords, chord) {
			chords = append(chords, chord)
			if len(chords) == 2 {
				break
			}
		}
	}
	return chords
}

func (a *lab) shortcutText(id string) string {
	bindings := a.shortcutBindings(id)
	parts := make([]string, 0, len(bindings))
	for _, binding := range bindings {
		parts = append(parts, binding.String())
	}
	return strings.Join(parts, messages().ShortcutOr())
}

func (a *lab) shortcutChanged(id string) bool {
	_, changed := a.files.state.Settings.Keybindings[id]
	return changed
}

func (a *lab) shortcutConflict(id string, chord shortcutChord) (shortcutCommand, bool) {
	for _, cmd := range shortcutCommands {
		if id != cmd.ID && slices.Contains(a.commandBindings(cmd), chord) {
			return cmd, true
		}
	}
	return shortcutCommand{}, false
}

func (a *lab) storeShortcuts(id string, chords []shortcutChord) {
	cmd, ok := shortcutByID(id)
	if !ok {
		return
	}
	settings := &a.files.state.Settings
	if slices.Equal(chords, cmd.Defaults) {
		delete(settings.Keybindings, id)
		return
	}
	if settings.Keybindings == nil {
		settings.Keybindings = make(map[string][]string)
	}
	stored := make([]string, 0, len(chords))
	for _, chord := range chords {
		stored = append(stored, chord.storageKey())
	}
	settings.Keybindings[id] = stored
}

func (a *lab) unbindShortcutConflicts(id string, chord shortcutChord) {
	// The UI asks for approval before calling setShortcut. Remove every owner
	// to handle manually edited settings with more than one conflicting entry.
	for _, cmd := range shortcutCommands {
		if cmd.ID == id {
			continue
		}
		bindings := a.commandBindings(cmd)
		if i := slices.Index(bindings, chord); i >= 0 {
			a.storeShortcuts(cmd.ID, slices.Delete(slices.Clone(bindings), i, i+1))
		}
	}
}

func (a *lab) setShortcut(id string, slot int, chord shortcutChord) {
	if _, ok := shortcutByID(id); !ok || slot < 0 || slot > 1 || shortcutValidation(chord) != "" {
		return
	}
	bindings := slices.Clone(a.shortcutBindings(id))
	if previous := slices.Index(bindings, chord); previous >= 0 {
		if slot < len(bindings) {
			bindings[previous], bindings[slot] = bindings[slot], bindings[previous]
		}
	} else if slot >= len(bindings) {
		bindings = append(bindings, chord)
	} else {
		bindings[slot] = chord
	}
	a.unbindShortcutConflicts(id, chord)
	a.storeShortcuts(id, bindings)
	a.programSettingsChanged()
}

func (a *lab) clearShortcut(id string, slot int) {
	bindings := slices.Clone(a.shortcutBindings(id))
	if slot < 0 || slot >= len(bindings) {
		return
	}
	a.storeShortcuts(id, slices.Delete(bindings, slot, slot+1))
	a.programSettingsChanged()
}

func (a *lab) restoreShortcut(id string) {
	cmd, ok := shortcutByID(id)
	if !ok || !a.shortcutChanged(id) {
		return
	}
	for _, chord := range cmd.Defaults {
		a.unbindShortcutConflicts(id, chord)
	}
	a.storeShortcuts(id, cmd.Defaults)
	a.programSettingsChanged()
}

func (a *lab) restoreAllShortcuts() {
	a.files.state.Settings.Keybindings = nil
	a.programSettingsChanged()
}

func (a *lab) eventShortcut(ev ui.InputEvent) shortcutChord {
	mods := ev.Mods
	if runtime.GOOS == "darwin" {
		switch {
		case mods&ui.Super != 0:
			mods = (mods &^ ui.Super) | ui.Ctrl
		case mods&ui.Ctrl != 0 && a.window != nil &&
			!(mods == ui.Ctrl|ui.Shift && ev.Key == ui.KeyBackslash &&
				slices.Contains(a.shortcutBindings("view.previewStage"), shortcutChord{mods, ev.Key})):
			// Physical Control is not Command. Preserve the existing stage
			// shortcut for keyboards which can't send Command+Shift+backslash.
			mods |= ui.Super
		}
	}
	return shortcutChord{mods, ev.Key}
}

func (a *lab) matchesShortcut(ev ui.InputEvent, id string) bool {
	return ev.Kind == ui.InputKeyDown && slices.Contains(a.shortcutBindings(id), a.eventShortcut(ev))
}

func (a *lab) shortcutForEvent(ev ui.InputEvent) string {
	if ev.Kind != ui.InputKeyDown {
		return ""
	}
	chord := a.eventShortcut(ev)
	if chord.Mods&(ui.Ctrl|ui.Alt) == 0 && (chord.Key < ui.KeyF1 || chord.Key > ui.KeyF12) {
		return ""
	}
	for _, cmd := range shortcutCommands {
		if slices.Contains(a.commandBindings(cmd), chord) {
			return cmd.ID
		}
	}
	return ""
}

func (a *lab) applicationOverlayOpen() bool {
	return a.settingsPage.open || a.commandPalette.open || a.files.transfer.open || a.files.newProject.open
}

func (a *lab) applicationShortcut(ev ui.InputEvent) bool {
	if ev.Kind != ui.InputKeyDown || a.client.marked != nil || a.search.marked || a.search.replaceMarked || a.project.search.marked ||
		a.overlayComposing() || a.files.confirm != nil || a.files.selecting || a.search.review.open {
		return false
	}
	id := a.shortcutForEvent(ev)
	if id == "" {
		if runtime.GOOS == "darwin" && ev.Mods == ui.Super {
			switch ev.Key {
			case ui.KeyQ:
				mygo.App.Quit()
				return true
			case ui.KeyW:
				if a.window != nil {
					a.window.Close()
				}
				return true
			}
		}
		return false
	}
	return a.invokeShortcut(id, ev.Repeat)
}

func (a *lab) invokeShortcut(id string, repeat bool) bool {
	if a.client.marked != nil || a.search.marked || a.search.replaceMarked || a.project.search.marked || a.overlayComposing() ||
		a.files.confirm != nil || a.files.selecting || a.files.transfer.open || a.search.review.open {
		return false
	}
	if a.files.newProject.open {
		if a.files.newProject.mode == wizardModeStart && a.files.newProject.pending == nil && id == "file.new" {
			a.startUntitledScript()
			return true
		}
		return false
	}
	if a.structure.active && structureReadOnlyShortcut(id) {
		return true
	}
	if a.applicationOverlayOpen() {
		switch id {
		case "app.settings", "app.menuScript", "app.commandPalette":
		case "view.writing", "view.performance", "view.translation", "view.script", "view.structure":
			if a.commandPalette.open {
				a.closeCommandPalette()
			}
			if a.settingsPage.open {
				a.closeSettingsPage()
			}
		case "script.speakers", "script.languages", "script.problems", "script.assets", "script.statistics", "script.tags", "file.history", "script.newSpeaker", "script.declareSpeakers":
			if a.commandPalette.open {
				return false
			}
		case "view.zoomIn", "view.zoomOut", "view.zoomReset", "view.typewriter", "view.focus":
			if a.commandPalette.open {
				return false
			}
		default:
			return false
		}
	}
	switch id {
	case "app.settings", "app.menuScript", "app.commandPalette", "script.newSpeaker", "script.declareSpeakers":
		if repeat {
			return true
		}
	}
	switch id {
	case "app.menuFile":
		a.showChromeMenu(chromeFile)
	case "app.menuEdit":
		a.showChromeMenu(chromeEdit)
	case "app.menuNavigation":
		a.showChromeMenu(chromeNavigation)
	case "app.menuDisplay":
		a.showChromeMenu(chromeDisplay)
	case "app.menuHelp":
		a.showChromeMenu(chromeHelp)
	case "edit.indent":
		a.menu.open = false
		a.indent(ktory.Indent)
	case "edit.outdent":
		a.menu.open = false
		a.indent(ktory.Outdent)
	case "app.settings", "app.menuScript":
		a.menu.open = false
		if a.commandPalette.open {
			a.closeCommandPalette()
		}
		a.toggleSettingsPanel(id == "app.menuScript")
	case "app.commandPalette":
		a.menu.open = false
		a.toggleCommandPalette()
	default:
		item, ok := a.chromeCommand(id)
		// Undo and Redo also finish pending editor input with an empty
		// history, as they did before they appeared in the menu.
		if !ok || !item.available() && id != "edit.undo" && id != "edit.redo" {
			return true
		}
		if id != "edit.choiceLoop" && id != "edit.repeatOption" {
			a.menu.open = false
		}
		// The keyboard keeps the existing stage toggle. The menu's two
		// radio items explicitly select text or stage respectively.
		if id == "view.previewStage" {
			a.rememberPaletteCommand(id)
			a.setStageMode(!a.stageMode)
		} else {
			item.action()
		}
	}
	return true
}

func structureReadOnlyShortcut(id string) bool {
	return id != "edit.find" && id != "edit.findInFiles" && strings.HasPrefix(id, "edit.")
}

// Let a search text field process its normal text editing gestures. New
// shortcuts and the remaining application commands still work from search.
func (a *lab) searchApplicationShortcut(ev ui.InputEvent) bool {
	if a.overlayKey(ev) {
		return true
	}
	id := a.shortcutForEvent(ev)
	switch id {
	case "edit.undo", "edit.redo", "edit.cut", "edit.copy", "edit.paste", "edit.selectAll":
		cmd, _ := shortcutByID(id)
		if slices.Contains(cmd.Defaults, a.eventShortcut(ev)) {
			return false
		}
	}
	return a.applicationShortcut(ev)
}
