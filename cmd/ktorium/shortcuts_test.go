package main

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMenuShortcutsUseDispatchRegistry(t *testing.T) {
	a, _ := openTestLab(t, ": text\n=== scene\n: more", 860)
	found := make(map[string]bool)
	for _, entry := range a.commandMenuEntries() {
		cmd, ok := shortcutByID(entry.id)
		if !ok {
			if entry.shortcut != "" {
				t.Errorf("menu item %q displays an unregistered shortcut %q", entry.id, entry.shortcut)
			}
			continue
		}
		if found[cmd.ID] {
			t.Errorf("menu command %q is duplicated", cmd.ID)
		}
		found[cmd.ID] = true
		if entry.label != cmd.Name() || entry.shortcut != a.shortcutText(cmd.ID) {
			t.Errorf("menu command %q diverges from its registry entry: %+v", cmd.ID, entry)
		}
	}
	for _, cmd := range shortcutCommands {
		switch cmd.ID {
		case "app.settings", "edit.indent", "edit.outdent":
			// These commands have shortcuts without a corresponding menu item.
		default:
			if !found[cmd.ID] && !strings.HasPrefix(cmd.ID, "app.menu") {
				t.Errorf("registered menu command %q has no corresponding item", cmd.ID)
			}
		}
		for _, k := range cmd.Defaults {
			mod := k.Mods
			if mod&ui.Ctrl != 0 {
				mod = (mod &^ ui.Ctrl) | ui.Cmd
			}
			event := ui.InputEvent{Kind: ui.InputKeyDown, Key: k.Key, Mods: mod}
			if got := a.shortcutForEvent(event); got != cmd.ID {
				t.Errorf("%s dispatches %q, want %q", k.String(), got, cmd.ID)
			}
			if decoded, ok := parseShortcut(k.storageKey()); !ok || decoded != k {
				t.Errorf("cannot round-trip stored key %q", k.storageKey())
			}
		}
	}
}

func TestShortcutEditsDispatchAndPersist(t *testing.T) {
	a, tt := openTestLab(t, ": text", 860)
	a.files.location = filepath.Join(t.TempDir(), "state.json")
	id := "view.typewriter"
	first := shortcutChord{ui.Ctrl, ui.KeyU}
	second := shortcutChord{ui.Alt, ui.KeyU}
	a.setShortcut(id, 0, first)
	a.setShortcut(id, 1, second)
	tt.Frame()

	entry, ok := a.chromeCommand(id)
	if !ok || entry.shortcut != first.String()+tr("shortcutOr")+second.String() {
		t.Fatalf("menu shows %q for new bindings, found %t", entry.shortcut, ok)
	}
	before := a.typewriter
	tt.Key(ui.Cmd, ui.KeyT)
	if a.typewriter != before {
		t.Fatal("old binding still toggles typewriter scrolling")
	}
	tt.Key(ui.Cmd, ui.KeyU)
	if a.typewriter == before {
		t.Fatal("new primary binding did not toggle typewriter scrolling")
	}
	tt.Key(ui.Alt, ui.KeyU)
	if a.typewriter != before {
		t.Fatal("new secondary binding did not toggle typewriter scrolling")
	}

	previousFind := shortcutChord{ui.Ctrl, ui.KeyF}
	if cmd, conflict := a.shortcutConflict(id, previousFind); !conflict || cmd.ID != "edit.find" {
		t.Fatalf("Ctrl+F conflict = %q, %t", cmd.ID, conflict)
	}
	a.setShortcut(id, 1, previousFind)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	if a.search.open || a.typewriter == before || len(a.shortcutBindings("edit.find")) != 0 {
		t.Fatal("replaced binding didn't move from Find to typewriter scrolling")
	}

	state, err := loadFileState(a.files.location)
	if err != nil {
		t.Fatal(err)
	}
	if want := (map[string][]string{id: {"Ctrl+U", "Ctrl+F"}, "edit.find": {}}); !reflect.DeepEqual(state.Settings.Keybindings, want) {
		t.Fatalf("persisted bindings = %#v, want %#v", state.Settings.Keybindings, want)
	}
	a.files.state = state
	if bindings := a.shortcutBindings(id); !slices.Equal(bindings, []shortcutChord{first, previousFind}) {
		t.Fatalf("restored bindings = %v", bindings)
	}
	a.restoreShortcut("edit.find")
	if bindings := a.shortcutBindings(id); !slices.Equal(bindings, []shortcutChord{first}) || a.shortcutChanged("edit.find") {
		t.Fatalf("restoring Find failed to reclaim its default: %v", bindings)
	}
	a.clearShortcut(id, 0)
	if !a.shortcutChanged(id) || len(a.shortcutBindings(id)) != 0 {
		t.Fatal("clearing the final binding should store an explicit override")
	}
	a.restoreAllShortcuts()
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyT)
	if a.typewriter != before || len(a.files.state.Settings.Keybindings) != 0 {
		t.Fatal("reset shortcuts did not restore their defaults")
	}
}

func TestShortcutRecorderValidation(t *testing.T) {
	for _, event := range []ui.InputEvent{
		{Key: ui.KeyP}, {Key: ui.Key1}, {Key: ui.KeySpace}, {Key: ui.KeyEnter}, {Key: ui.KeyTab}, {Key: ui.KeyEscape},
	} {
		if _, reason := recordShortcut(event); !strings.HasPrefix(reason, "shortcutNeedsModifier") {
			t.Errorf("unmodified %v recorded with error key %q", event.Key, reason)
		}
	}
	for _, event := range []ui.InputEvent{
		{Mods: ui.Cmd, Key: ui.KeySpace}, {Mods: ui.Alt, Key: ui.KeyF4}, {Mods: ui.Cmd | ui.Alt, Key: ui.KeyDelete},
	} {
		if _, reason := recordShortcut(event); reason != "shortcutSystemReserved" {
			t.Errorf("reserved %+v recorded with error key %q", event, reason)
		}
	}
	for _, event := range []ui.InputEvent{
		{Key: ui.KeyF1}, {Key: ui.KeyF12}, {Mods: ui.Cmd, Key: ui.KeyP}, {Mods: ui.Alt, Key: ui.Key1},
	} {
		if chord, reason := recordShortcut(event); reason != "" || chord.storageKey() == "" {
			t.Errorf("valid %+v was rejected with error key %q", event, reason)
		}
	}
}

func TestSettingShortcutsWhileSettingsPageIsOpen(t *testing.T) {
	a, tt := openTestLab(t, ": text", 860)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Cmd, ui.KeyComma)
	if !a.settingsPage.open {
		t.Fatal("settings shortcut did not open settings")
	}
	tt.Key(ui.Cmd, ui.KeyEqual)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	tt.Key(ui.Cmd, ui.KeyT)
	if !a.settingsPage.open || a.zoomPercent != 110 || !a.focus || a.typewriter {
		t.Fatalf("settings shortcut state = open %t, zoom %d, focus %t, typewriter %t",
			a.settingsPage.open, a.zoomPercent, a.focus, a.typewriter)
	}
	tt.Key(ui.Cmd, ui.KeyP)
	if !a.commandPalette.open {
		t.Fatal("command palette did not open on settings")
	}
	tt.Key(ui.Cmd, ui.KeyComma)
	if a.commandPalette.open || a.settingsPage.open {
		t.Fatal("settings shortcut should close the overlay and settings")
	}
}
