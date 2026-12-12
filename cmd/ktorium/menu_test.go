package main

import (
	"fmt"
	"image/color"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

func TestDisplayMenuSelectsStructureFromWorkspaceFocus(t *testing.T) {
	a, tt := openTestLab(t, "@defaultLang: zh\n: 你好\n  @en: Hello", 1140)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	for _, item := range a.navigationMenu() {
		if item.id == "view.structure" {
			t.Fatal("Navigation still lists Structure")
		}
	}
	command, _ := shortcutByID("view.structure")
	if command.Group() != tr("chromeDisplay") {
		t.Fatalf("Structure shortcut group is %q", command.Group())
	}
	for i, focus := range []struct {
		name string
		set  func()
	}{
		{"manuscript", func() { a.paperRef.Focus() }},
		{"preview", func() { a.previewRef.Focus() }},
		{"find", func() { tt.Key(ui.Ctrl, ui.KeyF) }},
		{"settings search", func() { tt.Key(ui.Ctrl, ui.KeyComma) }},
		{"command palette", func() { a.toggleCommandPalette() }},
	} {
		focus.set()
		tt.Frame()
		tt.Key(ui.Ctrl, ui.Key5)
		items := a.displayMenu()
		if a.viewMode() != structureMode || items[4].id != "view.structure" || !items[4].radio || !items[4].checked {
			t.Fatalf("%s: Ctrl+5 did not select Structure", focus.name)
		}
		back := i % 4
		tt.Key(ui.Ctrl, []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4}[back])
		if a.viewMode() != []ktory.Mode{ktory.Writing, ktory.Performance, ktory.TranslationMode, ktory.ScriptMode}[back] {
			t.Fatalf("%s: could not return from Structure to view %d", focus.name, back+1)
		}
	}
}

func TestChromeMenuKeysClicksAndFocusRestoration(t *testing.T) {
	a, tt := openTestLab(t, ": alpha\n: omega", 860)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	place(t, a, tt, 0, ktory.BodyField, 2)
	cursor := a.doc.Editor.Cursor

	for index, key := range []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5} {
		if index == chromeScript {
			continue
		}
		tt.Key(ui.Alt, key)
		if !a.menu.open || a.menu.chrome != index {
			t.Fatalf("Alt+%d opened menu %d, open = %t", index+1, a.menu.chrome, a.menu.open)
		}
	}
	tt.Key(0, ui.KeyRight)
	if a.menu.chrome != chromeHelp {
		t.Fatalf("Right opened menu %d, want help", a.menu.chrome)
	}
	anchor := a.chromeButtonRect(chromeHelp)
	if box := a.menu.box; box.X != anchor.X+anchor.W+8 || box.Y+box.H != anchor.Y+anchor.H {
		t.Fatalf("help menu %+v is not right-aligned with the bottom of its button %+v", box, anchor)
	}
	tt.Key(0, ui.KeyRight)
	if a.menu.chrome != chromeFile {
		t.Fatalf("Right opened menu %d, want file", a.menu.chrome)
	}
	tt.Key(0, ui.KeyLeft)
	if a.menu.chrome != chromeHelp {
		t.Fatalf("Left opened menu %d, want help", a.menu.chrome)
	}
	requireFill := func(want color.RGBA) {
		t.Helper()
		box := a.menu.box
		got := tt.Image().RGBAAt(int(box.X+box.W/2), int(box.Y+3))
		if got != want {
			t.Fatalf("help menu fill = %v, want %v", got, want)
		}
	}
	a.setAppearance(mygo.ThemeLight)
	tt.Frame()
	requireFill(color.RGBA{R: 0xff, G: 0xfc, B: 0xf6, A: 0xff})
	a.setAppearance(mygo.ThemeDark)
	tt.Frame()
	requireFill(color.RGBA{R: 0x2c, G: 0x29, B: 0x25, A: 0xff})
	tt.Key(0, ui.KeyEscape)
	if a.menu.open || a.doc.Editor.Cursor != cursor {
		t.Fatal("Escape should close help without changing the manuscript caret")
	}
	tt.Type("!")
	requireSource(t, a, ": al!pha\n: omega")

	clickChrome := func(index int) {
		r := a.chromeButtonRect(index)
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	}
	clickChrome(chromeHelp)
	if !a.menu.open || a.menu.chrome != chromeHelp {
		t.Fatal("clicking Help did not open its menu")
	}
	if err := tt.Click("关于 Ktorium"); err != nil {
		t.Fatal(err)
	}
	if a.menu.open || !a.settingsPage.open || a.settingsPage.category != "about" {
		t.Fatal("About did not open its category in the settings page")
	}
	tt.Key(0, ui.KeyEscape)
	clickChrome(chromeSettings)
	if a.menu.open || !a.settingsPage.open {
		t.Fatal("Settings did not open the page directly")
	}
	tt.Key(0, ui.KeyEscape)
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

func TestScriptInspectorAndEditorEntrances(t *testing.T) {
	const source = "@defaultLang: en\n@speaker Ada: en=\"Ada\"\n\nAda: hello\n  @fr: bonjour"
	a, tt := openTestLab(t, source, 900)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Alt, ui.Key3)
	tt.Key(0, ui.KeyRight)
	if !a.menu.open || a.menu.chrome != chromeDisplay {
		t.Fatal("Right from Navigation should go to the next popup menu")
	}
	tt.Key(0, ui.KeyEscape)
	anchor := a.chromeButtonRect(chromeScript)
	tt.ClickAt(anchor.X+16, anchor.Y+16)
	if a.menu.open || !a.settingsPage.open || !a.settingsPage.inspector || a.settingsPage.category != "" ||
		len(a.settingsPage.targets) != scriptSettingsCategoryCount || tt.HasText(tr("settingsGeneral")) {
		t.Fatalf("Script did not open only the inspector categories: %+v", a.settingsPage.targets)
	}
	tt.Key(0, ui.KeyEnter)
	if !a.settingsPage.open || a.settingsPage.category != "speakers" {
		t.Fatal("inspector did not open speaker settings")
	}
	tt.Key(ui.Ctrl, ui.KeyComma)
	if !a.settingsPage.open || a.settingsPage.inspector || a.settingsPage.category != "" || tt.HasText(tr("settingsScriptSpeakers")) {
		t.Fatal("Settings did not switch to the program preferences")
	}
	tt.Key(ui.Alt, ui.Key4)
	if !a.settingsPage.open || !a.settingsPage.inspector || a.settingsPage.category != "" || !tt.HasText(tr("commandFileHistory")) {
		t.Fatal("Alt+4 did not switch to the inspector and show history")
	}
	a.closeSettingsPage()
	tt.Frame()
	place(t, a, tt, 3, ktory.SpeakerField, 0)
	tt.Key(ui.Alt, ui.KeyDown)
	popup := a.paper.popup
	if !popup.open || popup.manage.layout == nil || len(popup.items) != 1 {
		t.Fatalf("missing management row after speaker candidates: %+v", popup)
	}
	y := popup.box.Y + 5 + float32(len(popup.items))*popupHeight + popupManageGap + 2
	if index, ok := a.paper.candidateAt(popup.box.X+10, y); !ok || index != manageSpeakersCandidate {
		t.Fatal("management entry is not the final row in the suggestion popup")
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if !a.settingsPage.open || a.settingsPage.category != "speakers" {
		t.Fatal("keyboard could not activate the final suggestion entry")
	}
	a.closeSettingsPage()
	tt.Frame()
	tt.Key(ui.Ctrl, ui.Key3)
	if err := tt.Click("语言设置…"); err != nil {
		t.Fatal(err)
	}
	if !a.settingsPage.open || a.settingsPage.category != "languages" || a.doc.Editor.Text != source {
		t.Fatal("translation bar did not open language settings without editing the script")
	}
}

func TestChromeButtonLocationsAndMenuGroups(t *testing.T) {
	const source = "#choice\n  * [第一项]\n    : 分支"
	a, tt := openTestLab(t, source, 860)
	place(t, a, tt, 2, ktory.BodyField, 0)
	top := float32(12)
	if runtime.GOOS == "darwin" {
		top = 52
	}
	for index, want := range []struct {
		label string
		y     float32
	}{
		{"文件", top}, {"编辑", top + 40}, {"导航", top + 80}, {"剧本", top + 120}, {"显示", top + 160},
		{"帮助", 640 - 84}, {"设置", 640 - 44},
	} {
		box := a.chromeButtonRect(index)
		if got := tr(chromeLabels[index]); got != want.label || box != (ui.Rect{X: 14, Y: want.y, W: 32, H: 32}) {
			t.Fatalf("button %d = %s %+v, want %s at y=%v", index, got, box, want.label, want.y)
		}
	}
	tt.SetSize(900, 520)
	if got := a.chromeButtonRect(chromeSettings); got.Y+got.H != 508 {
		t.Fatalf("settings button did not stay 12 px above the bottom: %+v", got)
	}
	for _, group := range []string{"选项组", "插入"} {
		has := func(items []menuItem) bool {
			return slices.ContainsFunc(items, func(item menuItem) bool { return item.heading && item.label == group })
		}
		if !has(a.chromeMenu(chromeEdit)) || has(a.chromeMenu(chromeNavigation)) {
			t.Fatalf("group %q should only appear in the Edit menu", group)
		}
	}
}

func TestEditMenuClipboardAndUndoReturnFocusToPaper(t *testing.T) {
	a, tt := openTestLab(t, ": alpha", 860)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	place(t, a, tt, 0, ktory.BodyField, 1)
	a.doc.Editor.SetCursor(positionAt(t, a, 0, ktory.BodyField, 3), true)
	tt.Frame()
	invoke := func(label string) {
		t.Helper()
		tt.Key(ui.Alt, ui.Key2)
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		if a.menu.open || !a.paper.focused {
			t.Fatalf("%s did not return focus to the manuscript", label)
		}
	}
	invoke("复制")
	if got := tt.Clipboard(); got != "lp" {
		t.Fatalf("copy wrote %q, want lp", got)
	}
	invoke("剪切")
	requireSource(t, a, ": aha")
	invoke("粘贴")
	requireSource(t, a, ": alpha")
	invoke("撤销")
	requireSource(t, a, ": aha")
	invoke("重做")
	requireSource(t, a, ": alpha")
	invoke("全选")
	if a.doc.Editor.Anchor == a.doc.Editor.Cursor {
		t.Fatal("Select All did not select manuscript text")
	}
}

func TestCommandMenuEntriesKeepOutlineAndRecentOrder(t *testing.T) {
	const source = ": Start\n=== One ===\n  : First\n=== One ===\n  : Second\n=== End ==="
	a, _ := openTestLab(t, source, 860)
	for i := range 8 {
		a.files.state.Recent = append(a.files.state.Recent, recentFile{Path: fmt.Sprintf("script-%d.ktr", i)})
	}
	var recent, sections []string
	sectionIDs := make(map[string]bool)
	for _, entry := range a.commandMenuEntries() {
		if entry.outlineSection {
			sections = append(sections, entry.label)
			if sectionIDs[entry.id] {
				t.Fatalf("outline commands shared an identity: %+v", entry)
			}
			sectionIDs[entry.id] = true
		}
		if strings.HasPrefix(entry.id, "recent.") {
			recent = append(recent, entry.label)
		}
	}
	if want := []string{"One", "One", "End"}; !slices.Equal(sections, want) {
		t.Fatalf("outline commands = %v, want %v", sections, want)
	}
	if len(recent) != 6 || recent[0] != "script-0.ktr" || recent[5] != "script-5.ktr" {
		t.Fatalf("expected the first six recent files in menu order, got %v", recent)
	}
	item, ok := a.chromeCommand("edit.insertBreak")
	if !ok || !item.disabled || item.available() {
		t.Fatalf("unavailable insertion was missing or enabled: %+v", item)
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
	tt.Advance(400 * time.Millisecond)
	if a.menu.open || a.menu.fade.Value != 0 {
		t.Fatal("file menu did not fade away after Escape")
	}
}

func TestChromePopupsFadeAcrossSwitches(t *testing.T) {
	for _, pair := range [][2]int{
		{chromeFile, chromeEdit},
		{chromeFile, chromeScript},
		{chromeScript, chromeDisplay},
		{chromeScript, chromeSettings},
		{chromeSettings, chromeScript},
	} {
		t.Run(fmt.Sprintf("%d to %d", pair[0], pair[1]), func(t *testing.T) {
			a, tt := openTestLab(t, ": text", 1120)
			t.Cleanup(a.closePreview)
			a.hoverOpenChrome(pair[0], true)
			tt.Advance(600 * time.Millisecond)
			a.hoverOpenChrome(pair[1], true)
			tt.Frame()
			tt.Advance(35 * time.Millisecond)

			var incoming float64
			switch pair[1] {
			case chromeScript, chromeSettings:
				incoming = a.settingsPage.transition.Value
			default:
				incoming = a.menu.fade.Value
			}
			var outgoing float64
			switch {
			case a.closingSettingsPage != nil:
				outgoing = a.closingSettingsPage.transition.Value
			case len(a.menu.closing) != 0:
				outgoing = a.menu.closing[0].fade.Value
			case pair[0] == chromeScript:
				outgoing = a.settingsPage.transition.Value
			default:
				outgoing = a.menu.fade.Value
			}
			if incoming <= 0 || incoming >= 1 || outgoing <= 0 || outgoing >= 1 {
				t.Fatalf("switch did not cross-fade: incoming %g, outgoing %g", incoming, outgoing)
			}
			tt.Advance(600 * time.Millisecond)
			if a.closingSettingsPage != nil || len(a.menu.closing) != 0 ||
				!a.menu.open && a.menu.fade.Value != 0 ||
				!a.settingsPage.open && a.settingsPage.transition.Value != 0 {
				t.Fatal("outgoing popup remained after the fade")
			}
		})
	}
}

func TestScriptInspectorSlidesFromLeft(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1120)
	t.Cleanup(a.closePreview)
	tt.Key(ui.Alt, ui.Key4)
	if x, y := a.settingsPage.cardOffset(); x >= 0 || y != 0 || a.settingsPage.transition.Value != 0 {
		t.Fatalf("inspector should start transparent and left of its anchor: (%g, %g)", x, y)
	}
	start, _ := a.settingsPage.cardOffset()
	tt.Advance(60 * time.Millisecond)
	if x, y := a.settingsPage.cardOffset(); x <= start || x >= 0 || y != 0 {
		t.Fatalf("inspector did not move horizontally towards its anchor: (%g, %g)", x, y)
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if x, y := a.settingsPage.cardOffset(); x != 0 || y != 0 || a.settingsPage.transition.Value != 1 {
		t.Fatalf("reduced motion did not settle the inspector: (%g, %g)", x, y)
	}
}

func TestChromeHoverSwitchesPinnedPopups(t *testing.T) {
	for _, tc := range []struct {
		name      string
		from, to  int
		clickItem string
	}{
		{name: "click button", from: chromeFile, to: chromeEdit},
		{name: "click checkbox", from: chromeDisplay, to: chromeSettings, clickItem: "view.focus"},
		{name: "click category", from: chromeScript, to: chromeDisplay, clickItem: "settingsScriptSpeakers"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := openTestLab(t, ": text", 1120)
			t.Cleanup(a.closePreview)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			button := func(index int) (float32, float32) {
				r := a.chromeButtonRect(index)
				return r.X + r.W/2, r.Y + r.H/2
			}
			active := func(index int, pinned bool) bool {
				if index == chromeScript || index == chromeSettings {
					return a.settingsPage.open && a.settingsPage.pinned == pinned &&
						a.settingsPage.chromeButton() == index && !a.menu.open
				}
				return a.menu.open && a.menu.pinned == pinned && a.menu.chrome == index && !a.settingsPage.open
			}
			if tc.clickItem == "" {
				tt.ClickAt(button(tc.from))
			} else {
				tt.Move(button(tc.from))
				tt.Advance(hoverOpenDelay + 20*time.Millisecond)
				if !active(tc.from, false) {
					t.Fatal("hover did not open the first popup")
				}
				label := tr(tc.clickItem)
				if tc.from == chromeDisplay {
					label = a.menuCommand(tc.clickItem, nil).label
				}
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			if !active(tc.from, true) {
				t.Fatal("click did not pin the first popup")
			}
			tt.Move(button(tc.from))
			tt.Advance(hoverSwitchDelay + 20*time.Millisecond)
			if !active(tc.from, true) || tc.from == chromeScript && a.settingsPage.category != "speakers" {
				t.Fatal("hovering the active button changed its popup")
			}
			tt.Move(button(tc.to))
			tt.Advance(hoverSwitchDelay / 2)
			if !active(tc.from, true) {
				t.Fatal("hover switched before the delay")
			}
			tt.Advance(hoverSwitchDelay/2 + 20*time.Millisecond)
			if !active(tc.to, true) {
				t.Fatal("hover did not switch to the next pinned popup")
			}
			tt.Move(1040, 300)
			tt.Advance(hoverCloseDelay + 20*time.Millisecond)
			if !active(tc.to, true) {
				t.Fatal("the switched popup closed when the pointer left")
			}
		})
	}
}
