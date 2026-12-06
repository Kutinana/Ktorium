package main

import (
	"fmt"
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
	"ktory-lab/motion"
)

func TestSettingsCardBoundsAndColor(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1120)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	for _, dark := range []bool{false, true} {
		a.appearance = mygo.ThemeLight
		if dark {
			a.appearance = mygo.ThemeDark
		}
		pal := colors(dark)
		tt.Frame()
		before := tt.Image()
		clickSettingsCircle(t, tt)
		after := tt.Image()
		anchor := settingsButtonBounds(t, tt, tr("chromeSettings"))
		box := settingsCardBounds(anchor, 1120, 640)
		if box != (ui.Rect{X: 54, Y: 68, W: 380, H: 560}) {
			t.Fatalf("card bounds = %+v, anchor = %+v", box, anchor)
		}
		fill := popupFill(pal)
		pixel := color.RGBA{R: fill.R, G: fill.G, B: fill.B, A: fill.A}
		if got := after.RGBAAt(int(box.X+box.W-8), int(box.Y+26)); got != pixel {
			t.Fatalf("dark=%v card fill = %v, want %v", dark, got, pixel)
		}
		for _, x := range []int{4, 500, 800, 1090} {
			for _, y := range []int{35, 155, 320, 610} {
				if after.RGBAAt(x, y) != before.RGBAAt(x, y) {
					t.Fatalf("dark=%v outside pixel (%d,%d) changed", dark, x, y)
				}
			}
		}
		if !a.chrome.nameVisible || !tt.HasText(a.fileName()) || !tt.HasText(messages().ViewWriting()) {
			t.Fatal("settings covered the file name or view switcher")
		}
		clickSettingsCircle(t, tt)
	}
	for _, size := range []struct{ width, height, cardWidth, cardHeight int }{
		{431, 300, 355, 276}, {340, 230, 300, 206}, {1100, 820, 380, 560},
	} {
		tt.SetSize(size.width, size.height)
		if !a.settingsPage.open {
			clickSettingsCircle(t, tt)
		}
		anchor := settingsButtonBounds(t, tt, tr("chromeSettings"))
		box := settingsCardBounds(anchor, float32(size.width), float32(size.height))
		search, ok := tt.Find(tr("settingsSearch"))
		if box.X != anchor.X+anchor.W+8 || box.Y+box.H != anchor.Y+anchor.H || box.Y < 12 ||
			box.W != float32(size.cardWidth) || box.H != float32(size.cardHeight) ||
			!ok || search.W < box.W-80 || search.Y < box.Y+settingsHeaderHeight {
			t.Fatalf("resized card = %+v, anchor = %+v, search = %+v", box, anchor, search)
		}
	}
}

func TestSettingsCardOutsideWheelAndClick(t *testing.T) {
	a, tt := openTestLab(t, strings.Repeat(": long manuscript\n\n", 70), 1120)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	place(t, a, tt, 0, ktory.BodyField, 2)
	cursor := a.doc.Editor.Cursor
	clickSettingsCircle(t, tt)
	before := a.paper.viewport.Value
	tt.Wheel(520, 400, 0, 160)
	if !a.settingsPage.open || a.paper.viewport.Value <= before || !tt.Focused(tr("settingsSearch")) {
		t.Fatalf("outside wheel did not scroll the manuscript behind the card: %g -> %g", before, a.paper.viewport.Value)
	}
	tt.ClickAt(520, 400)
	if a.settingsPage.open || a.doc.Editor.Cursor != cursor || !tt.Focused(messages().EditorManuscript()) {
		t.Fatal("outside click changed the manuscript cursor or its restored focus")
	}
	for i := 0; i < chromeMenuCount; i++ {
		clickSettingsCircle(t, tt)
		box := a.chromeButtonRect(i)
		tt.ClickAt(box.X+box.W/2, box.Y+box.H/2)
		if a.settingsPage.open || !a.menu.open || a.menu.chrome != i {
			t.Fatalf("chrome button %d did not replace the card with its menu", i)
		}
	}
}

func TestSettingsCardNavigationAndTab(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1000)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.SetSize(1000, 300)
	tt.Key(ui.Ctrl, ui.KeyComma)
	for range scriptSettingsCategoryCount {
		tt.Key(0, ui.KeyDown)
	}
	tt.Key(0, ui.KeyRight)
	if a.settingsPage.category != "general" {
		t.Fatalf("arrow keys did not enter General: %q", a.settingsPage.category)
	}
	tt.Key(ui.Alt, ui.KeyLeft)
	if a.settingsPage.category != "" || !tt.Focused(tr("settingsGeneral")) {
		t.Fatal("Back did not restore focus to General")
	}
	tt.Key(ui.Ctrl, ui.KeyComma)
	tt.Key(ui.Ctrl, ui.KeyComma)
	if a.settingsPage.category != "" || !tt.Focused(tr("settingsSearch")) ||
		a.settingsPage.selected != (settingsTarget{category: "general"}).key() {
		t.Fatal("reopening did not restore the last category selection and clear search")
	}
	tt.Key(ui.Shift, ui.KeyTab)
	if !tt.Focused(tr("settingsAbout")) || a.settingsPage.scroll.viewport.Value <= 0 {
		t.Fatal("Shift+Tab from search did not wrap to and reveal the last category")
	}
	tt.Key(0, ui.KeyTab)
	if !tt.Focused(tr("settingsSearch")) {
		t.Fatal("Tab from the last category escaped the card")
	}
	tt.Key(0, ui.KeyEnter)
	if a.settingsPage.category != "general" {
		t.Fatal("Enter from search did not reopen the selected category")
	}
	tt.Key(0, ui.KeyBack)
	if !tt.Focused(tr("settingsGeneral")) {
		t.Fatal("mouse back key did not restore the category row")
	}
	tt.Key(ui.Ctrl, ui.KeyF)
	if !tt.Focused(tr("settingsSearch")) {
		t.Fatal("Find did not focus settings search")
	}
}

func TestSettingsCardSearchNavigationAndInlineActions(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1000)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.SetSize(1000, 340)
	tt.Key(ui.Ctrl, ui.KeyComma)
	tt.Type("paper width")
	tt.Key(0, ui.KeyLeft)
	tt.Key(0, ui.KeyRight)
	if a.settingsPage.category != "" || !tt.Focused(tr("settingsSearch")) {
		t.Fatal("horizontal keys in a nonempty search should stay in the text field")
	}
	tt.Key(0, ui.KeyEnter)
	if a.settingsPage.category != "appearance" || a.settingsPage.highlighted != "PaperWidth" ||
		a.settingsPage.scroll.viewport.Value <= 0 {
		t.Fatalf("search result did not jump and reveal PaperWidth: %q %q %g",
			a.settingsPage.category, a.settingsPage.highlighted, a.settingsPage.scroll.viewport.Value)
	}
	tt.Key(ui.Ctrl, ui.KeyF)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("reset all settings")
	if a.files.confirm != nil {
		t.Fatal("typing opened a confirmation")
	}
	for _, result := range a.settingsSearchResults(a.settingsCatalog()[8], a.settingsPage.query) {
		if result.target.item == "Reset" && !result.navigate {
			t.Fatal("reset is interactive in search results")
		}
	}
	tt.Key(0, ui.KeyEnter)
	if a.settingsPage.category != "about" || a.settingsPage.highlighted != "Reset" || a.files.confirm != nil {
		t.Fatalf("Enter on a dangerous result did not navigate: query=%q targets=%+v page=%q highlight=%q", a.settingsPage.query, a.settingsPage.targets, a.settingsPage.category, a.settingsPage.highlighted)
	}
	tt.Key(ui.Ctrl, ui.KeyF)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(tr("settingsAutoPair"))
	b, ok := tt.AccessByRole(ui.RoleSwitch, tr("settingsAutoPair"))
	if !ok {
		t.Fatal("search does not show the actual switch")
	}
	tt.ClickAt(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
	if a.files.state.Settings.AutoPair || a.settingsPage.category != "" {
		t.Fatal("clicking a result switch did not change it in place")
	}
}

func TestSettingsCardDropdownFitsAndFlips(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1000)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("appearance", "Theme")
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleRadio, messages().SettingsLight()); !ok {
		t.Fatal("theme options fit and should be segmented")
	}

	tt.SetSize(360, 240)
	a.openSettingsPage("files", "AutoSave")
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleRadio, tr("settingsAutosaveIdle")); ok {
		t.Fatal("narrow card kept overwide segments")
	}
	clickLanguageSetting(t, tt, tr("settingsAutoSave")+" · "+tr("settingsOff"))
	if !a.menu.open || !a.menu.settings || a.menu.box.Y+a.menu.box.H > a.menu.anchor.Y-6 {
		t.Fatalf("settings dropdown did not open above its low anchor: %+v vs %+v", a.menu.box, a.menu.anchor)
	}
	if !a.menu.entries[0].checked {
		t.Fatal("menu did not check the current option")
	}
	clickLanguageSetting(t, tt, tr("settingsAutosaveIdle"))
	if a.menu.open || a.files.state.Settings.AutoSave != "idle" || !a.settingsPage.open {
		t.Fatal("choosing an option did not apply it and close the dropdown")
	}
	tt.SetSize(1000, 640)
	a.openSettingsPage("stage", "StageSpeed")
	tt.Frame()
	clickLanguageSetting(t, tt, tr("settingsStageSpeed")+" · "+tr("settingsStandard"))
	if !a.menu.open || a.menu.box.Y != a.menu.anchor.Y+a.menu.anchor.H+6 {
		t.Fatalf("four options should use a dropdown below the button when space allows: %+v vs %+v", a.menu.box, a.menu.anchor)
	}
}

func TestSettingsCardEscapePriorityAndRecording(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1000)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("shortcuts", "binding-file.save")
	tt.Frame()
	tt.Type(tr("commandFileSave"))
	a.startSettingsRecording("file.save", 0)
	tt.Frame()
	for _, key := range []ui.Key{ui.KeyComma, ui.KeyF} {
		tt.Key(ui.Cmd, key)
		if !a.settingsPageRecording() || a.settingsPage.category != "shortcuts" ||
			a.settingsPage.recording.conflict == "" {
			t.Fatalf("Ctrl+%v did not go to recording: page=%q recording=%+v focus=%v", key, a.settingsPage.category, a.settingsPage.recording, tt.Focused(tr("settingsRecordingShortcut")))
		}
	}
	a.menu.start(-1, "test-settings-dropdown", ui.Rect{X: 270, Y: 290, W: 80, H: 28}, []menuItem{{label: "Test", action: func() {}}})
	a.menu.settings = true
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	if a.menu.open || !a.settingsPageRecording() {
		t.Fatal("Escape should dismiss the dropdown before recording")
	}
	tt.Key(0, ui.KeyEscape)
	if a.settingsPageRecording() || !a.settingsPage.open || a.settingsPage.shortcutQuery == "" {
		t.Fatal("second Escape should cancel recording without clearing search")
	}
	tt.Key(0, ui.KeyEscape)
	if !a.settingsPage.open || a.settingsPage.shortcutQuery != "" {
		t.Fatal("third Escape should clear search")
	}
	tt.Key(0, ui.KeyEscape)
	if a.settingsPage.open {
		t.Fatal("last Escape should close the card")
	}
	a.openSettingsPage("shortcuts", "")
	tt.Frame()
	a.startSettingsRecording("file.save", 0)
	tt.Frame()
	tt.Key(ui.Alt, ui.KeyLeft)
	if a.settingsPage.category != "shortcuts" ||
		a.settingsPage.recording.chord != (shortcutChord{ui.Alt, ui.KeyLeft}) &&
			a.shortcutBindings("file.save")[0] != (shortcutChord{ui.Alt, ui.KeyLeft}) {
		t.Fatal("Alt+Left went to card navigation instead of recording")
	}
}

func TestSettingsCardScrollAndSpeakerNavigation(t *testing.T) {
	var source strings.Builder
	source.WriteString("@defaultLang: zh\n")
	for i := range 24 {
		fmt.Fprintf(&source, "@speaker voice%d: zh=Voice%d\n", i, i)
	}
	a, tt := openTestLab(t, source.String(), 1050)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.SetSize(1050, 320)
	tt.Key(ui.Ctrl, ui.KeyComma)
	for _, category := range []string{"", "appearance", "speakers", "shortcuts"} {
		a.openSettingsPage(category, "")
		tt.Frame()
		scroll := &a.settingsPage.scroll
		if scroll.limit <= 0 {
			t.Fatalf("%q did not fill its viewport", category)
		}
		tt.Wheel(300, 220, 0, 100000)
		if scroll.viewport.Value != scroll.limit {
			t.Fatalf("%q wheel did not reach end: %g of %g", category, scroll.viewport.Value, scroll.limit)
		}
		tt.Wheel(300, 220, 0, -100000)
		if scroll.viewport.Value != 0 {
			t.Fatalf("%q wheel did not reach beginning", category)
		}
	}
	a.openSettingsPage("speakers", "")
	tt.Frame()
	if !tt.Focused(tr("scriptSpeakerSearch")) {
		t.Fatal("speaker list did not focus its search")
	}
	clickSpeakerSetting(t, tt, "Voice0")
	if a.settingsPage.child == 0 || !tt.Focused(tr("scriptSpeakerID")) {
		t.Fatalf("speaker detail %d did not focus the identifier (index %d, controls %d, search focused %v, reverse focused %v)", a.settingsPage.child, a.settingsPage.focusIndex, len(a.settingsPage.focusOrder), tt.Focused(tr("scriptSpeakerSearch")), tt.Focused(tr("settingsBack")))
	}
	tt.Key(ui.Alt, ui.KeyDown)
	if a.settingsPage.speakers.id.value != "voice1" {
		t.Fatal("next speaker did not follow declaration order")
	}
	clickSpeakerSetting(t, tt, tr("settingsPreviousSpeaker"))
	if a.settingsPage.speakers.id.value != "voice0" {
		t.Fatal("previous speaker did not go back one declaration")
	}
	tt.Key(ui.Alt, ui.KeyLeft)
	if a.settingsPage.child != 0 || !tt.Focused("Voice0") {
		t.Fatal("back did not focus the original speaker row")
	}
}

func TestSettingsCardAnimationAndReversal(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1000)
	s := a.settingsPage
	tt.Key(ui.Ctrl, ui.KeyComma)
	if s.transition.Value != 0 || s.offset.Value != 8 {
		t.Fatalf("open starts with opacity %g, offset %g", s.transition.Value, s.offset.Value)
	}
	tt.Advance(60 * time.Millisecond)
	alpha, y := s.transition.Value, s.offset.Value
	if alpha <= 0 || alpha >= 1 || y <= 0 || y >= 8 {
		t.Fatalf("open did not animate: opacity %g, offset %g", alpha, y)
	}
	tt.Key(ui.Ctrl, ui.KeyComma)
	if s.transition.Value != alpha || s.offset.Value != y {
		t.Fatal("reversing the card jumped")
	}
	for range 6 {
		tt.Advance(25 * time.Millisecond)
		if s.transition.Value > alpha || (s.offset.Value-y)*(4-y) < 0 {
			t.Fatal("closing moved away from its target")
		}
		alpha, y = s.transition.Value, s.offset.Value
	}
	tt.Advance(3 * motion.Control)
	if s.transition.Value != 0 || s.offset.Value != 4 {
		t.Fatal("close did not settle")
	}
	tt.Key(ui.Ctrl, ui.KeyComma)
	tt.Advance(3 * motion.Layout)
	clickLanguageSetting(t, tt, tr("settingsAppearance"))
	if s.outgoing == nil || s.change.Value != 0 {
		t.Fatal("page switch should start with the old page")
	}
	tt.Advance(60 * time.Millisecond)
	progress := s.pageProgress()
	if progress <= 0 || progress >= 1 {
		t.Fatal("page switch did not move between endpoints")
	}
	root := s.outgoing[0]
	rootX, rootAlpha := root.position(progress), root.fromAlpha*(1-progress)
	appearanceX, appearanceAlpha := s.pagePosition(progress)
	tt.Key(ui.Alt, ui.KeyLeft)
	if len(s.outgoing) != 1 || s.change.Value != 0 {
		t.Fatal("reversal did not retain the previous page")
	}
	x, opacity := s.pagePosition(s.pageProgress())
	if x != rootX || opacity != rootAlpha ||
		s.outgoing[0].fromX != appearanceX || s.outgoing[0].fromAlpha != appearanceAlpha {
		t.Fatal("reversing the page switch jumped")
	}
	for range 6 {
		tt.Advance(25 * time.Millisecond)
		next, _ := s.pagePosition(s.pageProgress())
		if next < x || next > 0 {
			t.Fatal("page transition went backwards")
		}
		x = next
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if s.outgoing != nil || s.offset.Value != 0 || s.transition.Value != 1 {
		t.Fatal("reduced motion did not settle the card and page instantly")
	}
	tt.Key(ui.Ctrl, ui.KeyComma)
	if s.transition.Value != 0 || s.offset.Value != 4 {
		t.Fatal("reduced-motion close did not finish instantly")
	}
}

func TestSettingsCardStaysOpenUnderOverlayActions(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1120)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("about", "")
	tt.Frame()
	tt.Key(ui.Ctrl, ui.KeyP)
	clickLanguageSetting(t, tt, tr("paletteTitle"))
	if !a.commandPalette.open || !a.settingsPage.open {
		t.Fatal("clicking the command palette dismissed settings")
	}
	tt.Key(0, ui.KeyEscape)
	clickLanguageSetting(t, tt, tr("settingsResetAll"))
	if a.files.confirm == nil || !a.settingsPage.open {
		t.Fatal("the confirmation did not open over settings")
	}
	clickLanguageSetting(t, tt, tr("settingsCancel"))
	if a.files.confirm != nil || !a.settingsPage.open {
		t.Fatal("clicking the confirmation dismissed settings")
	}
}

func TestSettingsCardSummaries(t *testing.T) {
	const source = "@defaultLang: zh\n@speaker guide: zh=Pilot\n\nguide: hello\n  @ja: translation\n  @en: translation\n  @ko: translation\nGuest: says hi"
	a, _ := openTestLab(t, source, 1120)
	if got := a.settingsCategorySummary("speakers"); got != "1 位 · 1 位未声明" {
		t.Fatalf("speaker summary = %q", got)
	}
	if got := a.settingsCategorySummary("languages"); got != "zh → 3 门译文" {
		t.Fatalf("language summary = %q", got)
	}
	a, _ = openTestLab(t, "@defaultLang: zh\n: original\n=== Credits ===\n  @defaultLang: en\n  : credits", 1120)
	if got := a.settingsCategorySummary("languages"); got != "zh" {
		t.Fatalf("a section language without translations appeared in the summary: %q", got)
	}
}

func TestShortcutCardWidthAndRightAlignedBindings(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1120)
	clickSettingsCircle(t, tt)
	tt.Advance(time.Second)
	if a.settingsPage.width.Value != 380 {
		t.Fatal(a.settingsPage.width)
	}
	a.navigateSettings(settingsTarget{category: "shortcuts"}, 1, "")
	tt.Frame()
	checkWidth := func(previous, target float64, decreasing bool) {
		t.Helper()
		for range 24 {
			tt.Advance(time.Second / 60)
			w := a.settingsPage.width.Value
			if !decreasing && (w < previous || w > target) || decreasing && (w > previous || w < target) {
				t.Fatalf("width did not approach %.0f monotonically: %f -> %f", target, previous, w)
			}
			previous = w
		}
		if previous != target {
			t.Fatalf("width settled at %f, wanted %f", previous, target)
		}
	}
	checkWidth(380, 520, false)
	anchor := a.chromeButtonRect(chromeSettings)
	right := anchor.X + anchor.W + 8 + 1 + 520 - 16
	parts := a.shortcutBindings("app.menuNavigation")[0].Parts()
	for _, test := range []struct{ query, binding string }{
		{tr("commandAppMenuNavigation"), messages().SettingsRecordShortcut() + " " + strings.Join(parts, " ")},
		{tr("commandScriptProblems"), messages().ShortcutUnbound()},
	} {
		a.settingsPage.shortcutQuery = test.query
		tt.Frame()
		box, found := tt.Find(test.binding)
		if !found || abs(box.X+box.W-right) > .5 {
			t.Fatalf("%q right edge at %.1f, expected %.1f (found=%v)", test.binding, box.X+box.W, right, found)
		}
	}
	a.backSettingsPage()
	tt.Frame()
	checkWidth(520, 380, true)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.navigateSettings(settingsTarget{category: "shortcuts"}, 1, "")
	tt.Frame()
	if a.settingsPage.width.Value != 520 {
		t.Fatal("reduced motion did not snap to 520")
	}
	tt.SetSize(376, 640)
	a.settingsPage.shortcutQuery = tr("shortcutEditSelect")
	tt.Frame()
	name, named := tt.Find(tr("shortcutEditSelect"))
	left, leftFound := tt.Find("←")
	down, downFound := tt.Find("↓")
	if a.settingsPage.width.Value != 300 || !named || name.W < 50 || !leftFound || !downFound || down.Y <= left.Y {
		t.Fatalf("long binding did not wrap while preserving its label: %v %v %v", name, left, down)
	}
}
