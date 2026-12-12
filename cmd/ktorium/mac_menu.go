package main

import (
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	ktory "ktorium"
)

type macMenuInput struct {
	editor         *ktory.Editor
	revision       uint64
	cursor         ktory.Position
	path, language string
	recent         [6]string
	zoom           int

	workspace, sidebar                    bool
	selection, undo, redo                 bool
	preview, stage, previewTarget         bool
	typewriter, focus, structure, blocked bool
}

type macMenuGroup struct {
	title string
	items []menuItem
}

type macMenuState struct {
	input  macMenuInput
	valid  bool
	menu   *mygo.Menu
	groups []macMenuGroup
}

func (a *lab) macMenuBlocked() bool {
	return a.client.marked != nil || a.search.marked || a.search.replaceMarked || a.overlayComposing() ||
		a.files.confirm != nil || a.files.selecting || a.webExport.dialog.open
}

func (a *lab) macMenuInput() macMenuInput {
	editor := a.doc.Editor
	input := macMenuInput{
		editor: editor, revision: editor.ProjectionRevision(), cursor: editor.Cursor,
		path: a.doc.Path, language: currentInterfaceLanguage(), zoom: a.zoomPercent,
		workspace: a.project.workspace != nil, sidebar: a.project.sidebar,
		selection: editor.Cursor != editor.Anchor, undo: editor.CanUndo(), redo: editor.CanRedo(),
		preview: !a.previewClosed, stage: a.stageMode, previewTarget: a.previewPosition().Block != 0,
		typewriter: a.typewriter, focus: a.focus, structure: a.structure.active, blocked: a.macMenuBlocked(),
	}
	for i, entry := range a.files.state.Recent[:min(len(input.recent), len(a.files.state.Recent))] {
		input.recent[i] = entry.Path
	}
	return input
}

func (a *lab) macMenuItems(group int) []menuItem {
	switch group {
	case chromeScript:
		return append([]menuItem{
			a.menuCommand("app.menuScript", func() { a.openSettingsRoot(true, true) }),
			{separator: true},
		}, a.scriptCommands()...)
	case chromeSettings:
		return []menuItem{a.menuCommand("app.settings", func() { a.toggleSettingsPanel(false) })}
	default:
		return a.chromeMenu(group)
	}
}

func (a *lab) syncMacMenu() {
	if runtime.GOOS != "darwin" || a.window == nil {
		return
	}
	if menu := a.updateMacMenu(); menu != nil {
		mygo.App.SetMenu(menu)
	}
}

// updateMacMenu returns a new menu only when the item structure changes.
// Keep existing native items when only their labels or state change.
func (a *lab) updateMacMenu() *mygo.Menu {
	state := &a.macMenu
	input := a.macMenuInput()
	if state.valid && state.input == input {
		return nil
	}
	state.input, state.valid = input, true
	groups := make([]macMenuGroup, chromeCount)
	for group, title := range chromeLabels {
		groups[group] = macMenuGroup{tr(title), a.macMenuItems(group)}
	}

	rebuild := state.menu == nil
	for group, next := range groups {
		if rebuild || len(next.items) != len(state.groups[group].items) {
			rebuild = true
			break
		}
		old := state.groups[group]
		for row, item := range next.items {
			previous := old.items[row]
			if item.id != previous.id || item.separator != previous.separator || item.heading != previous.heading {
				rebuild = true
				break
			}
		}
		if rebuild {
			break
		}
	}
	state.groups = groups
	if rebuild {
		bar := make([]*mygo.MenuItem, 0, chromeCount)
		order := [...]int{chromeSettings, chromeFile, chromeEdit, chromeNavigation, chromeScript, chromeDisplay, chromeHelp}
		for _, group := range order {
			view := groups[group]
			parent := &mygo.MenuItem{Label: view.title, ID: chromeLabels[group]}
			for _, row := range view.items {
				if row.separator {
					parent.Submenu = append(parent.Submenu, mygo.Separator())
					continue
				}
				item := &mygo.MenuItem{ID: row.id, Label: row.label, Subtitle: row.detail, Badge: row.shortcut,
					Disabled: !row.available() || input.blocked, Checked: row.checked || row.dot}
				// Show the shortcut in the system menu while the editor's existing
				// keyboard dispatcher handles focus, contextual keys and IME.
				switch {
				case row.radio:
					item.Type = mygo.MenuItemRadio
				case row.keepOpen || row.outlineSection || row.id == "file.projectFiles" || strings.HasPrefix(row.id, "recent."):
					item.Type = mygo.MenuItemCheckbox
				}
				if !row.heading {
					item.Click = func(*mygo.MenuItem, *mygo.Window) { a.invokeMacMenu(group, row.id) }
				}
				parent.Submenu = append(parent.Submenu, item)
			}
			if group == chromeSettings {
				parent.Label, parent.Role = "Ktorium", mygo.RoleAppMenu
				parent.Submenu = append(parent.Submenu, mygo.Separator(), &mygo.MenuItem{Role: mygo.RoleHide},
					&mygo.MenuItem{Role: mygo.RoleHideOthers}, &mygo.MenuItem{Role: mygo.RoleUnhide},
					mygo.Separator(), &mygo.MenuItem{Role: mygo.RoleQuit})
			}
			bar = append(bar, parent)
		}
		state.menu = mygo.NewMenu(bar)
		return state.menu
	}
	for group, next := range groups {
		parent := state.menu.ItemByID(chromeLabels[group])
		if group != chromeSettings && parent.Label != next.title {
			parent.SetLabel(next.title)
		}
		for row, entry := range next.items {
			if entry.separator {
				continue
			}
			item := parent.Submenu[row]
			if item.Label != entry.label {
				item.SetLabel(entry.label)
			}
			if item.Subtitle != entry.detail {
				item.SetSubtitle(entry.detail)
			}
			if item.Badge != entry.shortcut {
				item.SetBadge(entry.shortcut)
			}
			if enabled := entry.available() && !input.blocked; item.IsEnabled() != enabled {
				item.SetEnabled(enabled)
			}
			if checked := entry.checked || entry.dot; item.IsChecked() != checked {
				item.SetChecked(checked)
			}
		}
	}
	return nil
}

func (a *lab) invokeMacMenu(group int, id string) {
	a.macMenu.valid = false
	if a.macMenuBlocked() || a.window != nil && a.window.IsDestroyed() {
		return
	}
	if a.commandPalette.open {
		a.closeCommandPalette()
	}
	a.menu.open = false
	if group != chromeSettings && group != chromeScript {
		a.prepareChromeMenu(group)
	}
	for _, entry := range a.macMenuItems(group) {
		if entry.id == id && entry.available() {
			entry.action()
			a.ui.Invalidate()
			return
		}
	}
}
