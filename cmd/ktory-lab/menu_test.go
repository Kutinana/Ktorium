package main

import (
	"fmt"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
)

func TestChromeMenuKeysClicksAndFocusRestoration(t *testing.T) {
	a, tt := openTestLab(t, ": alpha\n: omega", 860)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	place(t, a, tt, 0, ktory.BodyField, 2)
	cursor := a.doc.Editor.Cursor

	tt.Key(ui.Alt, ui.Key3)
	if !a.menu.open || a.menu.chrome != 2 {
		t.Fatalf("Alt+3 opened menu %d, open = %t", a.menu.chrome, a.menu.open)
	}
	tt.Key(0, ui.KeyRight)
	if a.menu.chrome != 3 {
		t.Fatalf("Right opened menu %d, want settings", a.menu.chrome)
	}
	requireFill := func(want color.RGBA) {
		t.Helper()
		box := a.menu.box
		got := tt.Image().RGBAAt(int(box.X+box.W/2), int(box.Y+3))
		if got != want {
			t.Fatalf("settings menu fill = %v, want %v", got, want)
		}
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeySpace)
	if a.appearance != mygo.ThemeLight || !a.menu.open {
		t.Fatalf("selecting light appearance closed the settings menu or didn't change the theme: %v", a.appearance)
	}
	requireFill(color.RGBA{R: 0xff, G: 0xfc, B: 0xf6, A: 0xff})
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if a.appearance != mygo.ThemeDark || !a.menu.open {
		t.Fatalf("selecting dark appearance closed the settings menu or didn't change the theme: %v", a.appearance)
	}
	requireFill(color.RGBA{R: 0x2c, G: 0x29, B: 0x25, A: 0xff})
	tt.Key(0, ui.KeyEscape)
	if a.menu.open || a.doc.Editor.Cursor != cursor {
		t.Fatal("Escape should close settings without changing the manuscript caret")
	}
	tt.Type("!")
	requireSource(t, a, ": al!pha\n: omega")

	clickChrome := func(index int) {
		r := a.chromeButtonRect(index)
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	}
	clickChrome(0)
	clickChrome(1)
	if !a.menu.open || a.menu.chrome != 1 {
		t.Fatal("clicking another round button should switch directly to its menu")
	}
	clickChrome(1)
	if a.menu.open {
		t.Fatal("clicking the same round button should close its menu")
	}
	clickChrome(0)
	before := a.doc.Editor.Cursor
	tt.ClickAt(700, 300)
	if a.menu.open || a.doc.Editor.Cursor != before {
		t.Fatal("clicking outside should close the menu and preserve the manuscript caret")
	}
}

func TestPopupDropdownSelectionAndScroll(t *testing.T) {
	a, tt := openTestLab(t, ": alpha", 860)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	var chosen string
	entries := []menuItem{
		{label: "Title", heading: true},
		{label: "Unavailable", disabled: true, action: func() { t.Fatal("disabled item was invoked") }},
		{separator: true},
		{label: "Choice", radio: true, keepOpen: true, action: func() { chosen = "Choice" }},
	}
	for i := 0; i < 40; i++ {
		label := fmt.Sprintf("Entry %02d", i)
		entries = append(entries, menuItem{label: label, action: func() { chosen = label }})
	}
	anchor := ui.Rect{X: 832, Y: 504, W: 25, H: 28}
	a.openDropdown("test-menu", anchor, entries)
	tt.Frame()
	box := a.menu.box
	if box.W < 220 || box.W > 300 || box.H != 640-24 || box.X+box.W > 860-12 || box.Y+box.H > 640-12 {
		t.Fatalf("menu should fit inside window margins, got %+v", box)
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if chosen != "Choice" || !a.menu.open {
		t.Fatalf("Down should skip heading, disabled item and separator, and invoke the radio item: %q, open = %t", chosen, a.menu.open)
	}
	tt.Key(0, ui.KeyUp)
	if a.menu.viewport.Value != a.menu.limit || a.menu.limit == 0 {
		t.Fatal("keyboard wrapping to the last row should scroll the menu to the bottom")
	}
	tt.Scroll(box.X+box.W/2, box.Y+box.H/2, 0, -180)
	if a.menu.viewport.Value >= a.menu.limit {
		t.Fatal("mouse wheel should scroll a tall menu")
	}
	tt.Move(8, 300)
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyEnter)
	if chosen != "Entry 39" || a.menu.open {
		t.Fatalf("invoking the last ordinary item should close the menu: %q, open = %t", chosen, a.menu.open)
	}
}

func TestChromeMenuReturnsFocusToFind(t *testing.T) {
	a, tt := openTestLab(t, ": alpha", 860)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.KeyF)
	tt.Type("a")
	tt.Key(ui.Alt, ui.Key1)
	if !a.menu.open {
		t.Fatal("the file menu shortcut should work while Find has focus")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Type("l")
	if a.menu.open || a.search.query != "al" {
		t.Fatalf("menu should give focus back to Find, query is %q", a.search.query)
	}
	requireSource(t, a, ": alpha")
}

func TestChromeMenuWaitsForComposition(t *testing.T) {
	a, tt := openTestLab(t, ": alpha", 860)
	place(t, a, tt, 0, ktory.BodyField, 0)
	tt.Compose("かな", 2)
	if a.client.marked == nil {
		t.Fatal("test didn't begin composition")
	}
	tt.Key(ui.Alt, ui.Key1)
	if a.menu.open || a.client.marked == nil {
		t.Fatal("menu shortcut must leave an active composition alone")
	}
	tt.Compose("", 0)
	tt.Key(ui.Alt, ui.Key1)
	tt.Advance(240 * time.Millisecond)
	if !a.menu.open || a.menu.fade.Value < .99 {
		t.Fatal("file menu did not fade into view after ending composition")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(180 * time.Millisecond)
	if a.menu.open || a.menu.fade.Value != 0 {
		t.Fatal("file menu did not fade away after Escape")
	}
}
