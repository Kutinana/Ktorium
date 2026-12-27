package main

import (
	"fmt"
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/motion"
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
		box := settingsCardBounds(anchor, 1120, 640, false)
		if box != (ui.Rect{X: 54, Y: 68, W: 300, H: 560}) {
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
		{431, 300, 300, 276}, {340, 230, 264, 206}, {1100, 820, 300, 560},
	} {
		tt.SetSize(size.width, size.height)
		if !a.settingsPage.open {
			clickSettingsCircle(t, tt)
		}
		anchor := settingsButtonBounds(t, tt, tr("chromeSettings"))
		box := settingsCardBounds(anchor, float32(size.width), float32(size.height), false)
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
		if i == chromeScript {
			continue
		}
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
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyRight)
	if a.settingsPage.category != "general" {
		t.Fatalf("arrow keys did not enter General: %q", a.settingsPage.category)
	}
	tt.Key(ui.Alt, ui.KeyLeft)
	if a.settingsPage.category != "" || !tt.Focused(tr("settingsGeneral")) || a.settingsPage.selected != "" {
		t.Fatal("Back did not restore keyboard focus and clear the category selection")
	}
	tt.Key(ui.Ctrl, ui.KeyComma)
	tt.Key(ui.Ctrl, ui.KeyComma)
	if a.settingsPage.category != "" || !tt.Focused(tr("settingsSearch")) || a.settingsPage.selected != "" {
		t.Fatal("reopening did not clear the previous category selection")
	}
	tt.Key(ui.Shift, ui.KeyTab)
	if !tt.Focused(tr("settingsAbout")) || a.settingsPage.scroll.viewport.Value <= 0 {
		t.Fatal("Shift+Tab from search did not wrap to and reveal the last category")
	}
	tt.Key(0, ui.KeyTab)
	if !tt.Focused(tr("settingsSearch")) {
		t.Fatal("Tab from the last category escaped the card")
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if a.settingsPage.category != "general" {
		t.Fatal("Enter from search did not open the selected category")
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
	if _, ok := tt.AccessByRole(ui.RoleButton, tr("settingsResetAll")); ok {
		t.Fatal("reset is interactive in search results")
	}
	tt.Key(0, ui.KeyEnter)
	if a.settingsPage.category != "general" || a.settingsPage.highlighted != "Reset" || a.files.confirm != nil {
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
	a.openSettingsPage("general", "Startup")
	tt.Frame()
	clickLanguageSetting(t, tt, tr("settingsStartup")+" · "+tr("settingsLastScript"))
	if !a.menu.open || a.menu.box.Y != a.menu.anchor.Y+a.menu.anchor.H+6 {
		t.Fatalf("dropdown setting should open below its button when space allows: %+v vs %+v", a.menu.box, a.menu.anchor)
	}
	a.openSettingsPage("stage", "StageSpeed")
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleSlider, tr("settingsStageSpeed")); !ok {
		t.Fatal("stage speed should render as a stepped slider")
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
	for _, page := range []struct{ category, title string }{
		{"", "settingsTitle"}, {"appearance", "settingsAppearance"},
		{"speakers", "settingsScriptSpeakers"}, {"shortcuts", "settingsShortcuts"},
	} {
		a.openSettingsPage(page.category, "")
		tt.Frame()
		heading, ok := tt.AccessByRole(ui.RoleHeading, tr(page.title))
		if !ok {
			t.Fatalf("missing page heading for %q", page.category)
		}
		x := heading.Bounds.X + heading.Bounds.W/2
		scroll := &a.settingsPage.scroll
		if scroll.limit <= 0 {
			t.Fatalf("%q did not fill its viewport", page.category)
		}
		tt.Wheel(x, 220, 0, 100000)
		if scroll.viewport.Value != scroll.limit {
			t.Fatalf("%q wheel did not reach end: %g of %g", page.category, scroll.viewport.Value, scroll.limit)
		}
		tt.Wheel(x, 220, 0, -100000)
		if scroll.viewport.Value != 0 {
			t.Fatalf("%q wheel did not reach beginning", page.category)
		}
	}
	a.openSettingsPage("speakers", "")
	tt.Frame()
	if !tt.Focused(tr("scriptSpeakerSearch")) {
		t.Fatal("speaker list did not focus its search")
	}
	clickSpeakerSetting(t, tt, "Voice0")
	if a.settingsPage.child == 0 || !tt.Focused(tr("scriptSpeakerNameLanguage")+" · "+scriptLanguageName("zh")) {
		t.Fatalf("speaker detail %d did not focus the display name language (index %d, controls %d, search focused %v, reverse focused %v)", a.settingsPage.child, a.settingsPage.focusIndex, len(a.settingsPage.focusOrder), tt.Focused(tr("scriptSpeakerSearch")), tt.Focused(tr("settingsBack")))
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
	if s.catPane.Value != 0 {
		t.Fatalf("cascading category pane should start closed: %g", s.catPane.Value)
	}
	tt.Advance(60 * time.Millisecond)
	progress := s.catPane.Value
	if progress <= 0 || progress >= 1 {
		t.Fatalf("cascading category pane did not animate: %g", progress)
	}
	tt.Advance(3 * motion.Layout)
	clickLanguageSetting(t, tt, tr("settingsEditing"))
	if s.outgoing == nil || s.change.Value != 0 {
		t.Fatal("same-level category switch should cross-fade from the old category")
	}
	tt.Advance(60 * time.Millisecond)
	cross := s.pageProgress()
	if cross <= 0 || cross >= 1 {
		t.Fatal("category cross-fade did not move between endpoints")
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

func TestSettingsCategoryCloseReversesFromItsCurrentPosition(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1120)
	s := a.settingsPage
	clickSettingsCircle(t, tt)
	tt.Advance(3 * motion.Layout)
	clickLanguageSetting(t, tt, tr("settingsAppearance"))
	tt.Advance(motion.Layout / 3)
	opening := s.catPane.Value
	if opening <= 0 || opening >= 1 {
		t.Fatalf("category did not start opening: %g", opening)
	}

	tt.Key(ui.Alt, ui.KeyLeft)
	if s.closingCatPane.page == nil || s.closingCatPane.progress.Value != opening || s.width.Value != settingsRootWidth {
		t.Fatal("closing did not keep the current position or the parent width")
	}
	if _, ok := tt.AccessByRole(ui.RoleHeading, tr("settingsAppearance")); ok {
		t.Fatal("closing category is still accessible")
	}
	tt.Advance(motion.Layout / 4)
	closing := s.closingCatPane.progress.Value
	if closing <= 0 || closing >= opening {
		t.Fatalf("category did not reverse toward its parent: %g -> %g", opening, closing)
	}
	row := settingsButtonBounds(t, tt, tr("settingsAppearance"))
	x, y := row.X+row.W/2, row.Y+row.H/2
	tt.Press(x, y)
	closing = s.closingCatPane.progress.Value
	tt.Release(x, y)
	if s.closingCatPane.page != nil || s.catPane.Value != closing {
		t.Fatalf("reopening restarted the animation or left a duplicate visible: category=%q closing=%v progress=%g previous=%g",
			s.category, s.closingCatPane.page != nil, s.catPane.Value, closing)
	}
	tt.Advance(3 * motion.Layout)
	tt.Key(ui.Alt, ui.KeyLeft)
	tt.Advance(3 * motion.Layout)
	if s.closingCatPane.page != nil || s.category != "" || s.width.Value != settingsRootWidth {
		t.Fatal("category did not disappear after closing")
	}
}

func TestSettingsDetailCloseHonorsReduceMotion(t *testing.T) {
	a, tt := openTestLab(t, "@speaker narrator: zh=Narrator\n\nnarrator: Text", 1320)
	s := a.settingsPage
	a.openSettingsPage("speakers", "")
	tt.Frame()
	tt.Advance(3 * motion.Layout)
	clickSpeakerSetting(t, tt, "Narrator")
	tt.Advance(3 * motion.Layout)
	if s.child == 0 || s.childPane.Value != 1 {
		t.Fatal("speaker detail did not finish opening")
	}
	tt.Key(ui.Alt, ui.KeyLeft)
	if s.child != 0 || s.closingChildPane.page == nil || s.closingChildPane.progress.Value != 1 {
		t.Fatal("speaker detail did not start closing beside its parent")
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if s.closingChildPane.page != nil || s.childPane.Value != 0 {
		t.Fatal("reduced motion did not remove the closing detail immediately")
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
	if a.commandPalette.open || !a.settingsPage.open || a.settingsPage.category != "about" {
		t.Fatal("closing the command palette did not return to About")
	}
	tt.Key(ui.Alt, ui.KeyLeft)
	clickLanguageSetting(t, tt, tr("settingsGeneral"))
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
	if got := a.settingsCategorySummary("languages"); got != "中文（未区分简繁） → 3 门译文" {
		t.Fatalf("language summary = %q", got)
	}
	a, _ = openTestLab(t, "@defaultLang: zh\n: original\n=== Credits ===\n  @defaultLang: en\n  : credits", 1120)
	if got := a.settingsCategorySummary("languages"); got != "中文（未区分简繁）" {
		t.Fatalf("a section language without translations appeared in the summary: %q", got)
	}
}

func TestShortcutCardWidthAndRightAlignedBindings(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1120)
	clickSettingsCircle(t, tt)
	tt.Advance(time.Second)
	if a.settingsPage.width.Value != settingsRootWidth {
		t.Fatal(a.settingsPage.width)
	}
	a.navigateSettings(settingsTarget{category: "shortcuts"}, 1, "")
	tt.Frame()
	checkWidth := func(previous, target float64, decreasing bool) {
		t.Helper()
		for range 2 * motion.Layout / (time.Second / 60) {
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
	checkWidth(settingsRootWidth, 520, false)
	tt.Advance(time.Second)
	anchor := a.chromeButtonRect(chromeSettings)
	right := anchor.X + anchor.W + 8 + settingsRootWidth + settingsPaneGap + 1 + 520 - 16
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
	checkWidth(520, settingsRootWidth, true)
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
	if a.settingsPage.width.Value != 310 || !named || name.W < 50 || !leftFound || !downFound || down.Y <= left.Y {
		t.Fatalf("long binding did not wrap while preserving its label: width=%v %v %v %v", a.settingsPage.width.Value, name, left, down)
	}
}

func TestChromeHoverToOpenAndClickToPin(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1120)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	btn := settingsButtonBounds(t, tt, tr("chromeSettings"))
	tt.Move(btn.X+btn.W/2, btn.Y+btn.H/2)
	tt.Advance(hoverOpenDelay + 20*time.Millisecond)
	if !a.settingsPage.open || a.settingsPage.pinned {
		t.Fatalf("hovering settings button should open unpinned: open=%v pinned=%v", a.settingsPage.open, a.settingsPage.pinned)
	}
	tt.Move(900, 300)
	tt.Advance(hoverCloseDelay + 20*time.Millisecond)
	if a.settingsPage.open {
		t.Fatal("moving away from unpinned settings card should auto-close it")
	}
	tt.Move(btn.X+btn.W/2, btn.Y+btn.H/2)
	tt.Advance(hoverOpenDelay + 20*time.Millisecond)
	if !a.settingsPage.open || a.settingsPage.pinned {
		t.Fatal("re-hovering settings button did not open unpinned")
	}
	tt.ClickAt(btn.X+btn.W/2, btn.Y+btn.H/2)
	if !a.settingsPage.open || !a.settingsPage.pinned {
		t.Fatalf("clicking hover-opened settings button should pin it: open=%v pinned=%v", a.settingsPage.open, a.settingsPage.pinned)
	}
	tt.Move(900, 300)
	tt.Advance(hoverCloseDelay + 20*time.Millisecond)
	if !a.settingsPage.open {
		t.Fatal("moving away should not close a pinned settings card")
	}
}

func TestSettingsParentViewKeepsSynchronousNavigation(t *testing.T) {
	a, _ := openTestLab(t, ": text", 1120)
	a.openSettingsPage("general", "Startup")
	s := a.settingsPage
	s.withParentView("", "general", &s.rootScroll, func() {
		a.navigateSettings(settingsTarget{category: "about", item: "Update"}, 1, "category.about")
	})
	if s.category != "about" || s.reveal != "Update" || s.paintingParent {
		t.Fatalf("parent rendering restored stale navigation: category=%q reveal=%q", s.category, s.reveal)
	}
}

func TestScriptInspectorOpensDownwardFromScriptButton(t *testing.T) {
	for _, height := range []int{440, 820} {
		t.Run(fmt.Sprint(height), func(t *testing.T) {
			a, tt := openTestLab(t, ": text", 1120)
			tt.SetSize(1120, height)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			button := settingsButtonBounds(t, tt, messages().ChromeScript())
			tt.ClickAt(button.X+button.W/2, button.Y+button.H/2)
			search, ok := tt.AccessByRole(ui.RoleTextField, messages().ScriptInspectorSearch())
			box := settingsCardBounds(button, 1120, float32(height), true)
			if !ok || search.Bounds.Y < box.Y+settingsListInset || search.Bounds.Y > box.Y+settingsListInset+4 ||
				search.Bounds.Y+search.Bounds.H+a.settingsPage.scroll.height > float32(height-12) {
				t.Fatalf("inspector viewport extends below a %d px window: search=%+v viewport=%g", height, search.Bounds, a.settingsPage.scroll.height)
			}
			if height == 440 && a.settingsPage.scroll.limit <= 0 {
				t.Fatal("shortening the panel did not make its overflowing categories scrollable")
			}
		})
	}
}

func TestSettingsHoverSwitchesPanesAfterClick(t *testing.T) {
	for _, inspector := range []bool{false, true} {
		t.Run(fmt.Sprint(inspector), func(t *testing.T) {
			a, tt := openTestLab(t, "@speaker actor: zh=角色\nactor: text", 1120)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			button, first, second := "chromeSettings", "settingsGeneral", "settingsAppearance"
			category := "appearance"
			if inspector {
				button, first, second = "chromeScript", "settingsScriptSpeakers", "settingsScriptLanguages"
				category = "languages"
			}
			anchor := settingsButtonBounds(t, tt, tr(button))
			tt.ClickAt(anchor.X+anchor.W/2, anchor.Y+anchor.H/2)
			clickLanguageSetting(t, tt, tr(first))
			firstCategory := a.settingsPage.category
			hover := func(label string) {
				row := settingsButtonBounds(t, tt, tr(label))
				tt.Move(row.X+row.W/2, row.Y+row.H/2)
				tt.Advance(settingsHoverCatDelay + 20*time.Millisecond)
			}
			hover(second)
			if s := a.settingsPage; !s.pinned || s.category != category || !s.categoryPreview {
				t.Fatalf("hover after clicking a root row did not switch to %s", category)
			}
			child := a.settingsPage.catPaneBox
			tt.ClickAt(child.X+24, child.Y+child.H-12)
			hover(first)
			if s := a.settingsPage; !s.pinned || s.category != firstCategory || !s.categoryPreview {
				t.Fatalf("hover after clicking the second pane did not switch to %s", firstCategory)
			}
		})
	}
}

func TestHoverSettingsPanesScrollUnderPointerAndCollapse(t *testing.T) {
	var source strings.Builder
	source.WriteString("@defaultLang: zh\n")
	for i := range 30 {
		fmt.Fprintf(&source, "@speaker actor%d: zh=\"Actor %d\"\n", i, i)
	}
	source.WriteString("\nactor0: text")
	a, tt := openTestLab(t, source.String(), 1120)
	tt.SetSize(1120, 340)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	s := a.settingsPage
	button := settingsButtonBounds(t, tt, tr("chromeScript"))
	tt.Move(button.X+button.W/2, button.Y+button.H/2)
	tt.Advance(hoverOpenDelay + 20*time.Millisecond)
	if !s.open || s.pinned {
		t.Fatalf("settings did not open on hover: open=%v pinned=%v", s.open, s.pinned)
	}
	speakers := settingsButtonBounds(t, tt, tr("settingsScriptSpeakers"))
	tt.Move(speakers.X+speakers.W/2, speakers.Y+speakers.H/2)
	tt.Advance(settingsHoverCatDelay + 20*time.Millisecond)
	if s.category != "speakers" || s.pinned {
		t.Fatalf("hover should open Speakers without pinning it: category=%q pinned=%v", s.category, s.pinned)
	}

	root := settingsCardBounds(button, 1120, 340, true)
	childX := root.X + root.W + settingsPaneGap + 24
	childY := root.Y + root.H/2
	childBefore := s.scroll.viewport.Value
	tt.Scroll(root.X+24, childY, 0, 64)
	rootScrolled := s.rootScroll.viewport.Value
	if rootScrolled <= 0 || s.scroll.viewport.Value != childBefore {
		t.Fatalf("scrolling the root moved the wrong pane: root=%g child=%g", rootScrolled, s.scroll.viewport.Value)
	}
	tt.Scroll(childX, childY, 0, 64)
	if s.scroll.viewport.Value <= childBefore || s.rootScroll.viewport.Value != rootScrolled {
		t.Fatalf("scrolling the child moved the wrong pane: root=%g child=%g", s.rootScroll.viewport.Value, s.scroll.viewport.Value)
	}

	tt.Move(root.X+20, root.Y+20)
	tt.Advance(hoverCloseDelay / 2)
	tt.Move(childX, childY)
	tt.Advance(hoverCloseDelay)
	if s.category != "speakers" {
		t.Fatal("moving across to the child closed it")
	}
	tt.Move(root.X+20, root.Y+20)
	tt.Advance(hoverCloseDelay)
	if !s.open || s.category != "" || s.selected != "" || s.scroll.viewport.Value != rootScrolled {
		t.Fatalf("leaving the row did not collapse only the child: open=%v category=%q selection=%q scroll=%g", s.open, s.category, s.selected, s.scroll.viewport.Value)
	}
}

func TestSettingsParentBlankClickAndBackRestoreHover(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1120)
	s := a.settingsPage
	button := settingsButtonBounds(t, tt, tr("chromeScript"))
	tt.ClickAt(button.X+button.W/2, button.Y+button.H/2)
	tt.Advance(time.Second)
	root := settingsCardBounds(button, 1120, 640, true)
	clickLanguageSetting(t, tt, tr("settingsScriptSpeakers"))
	tt.Advance(time.Second)
	if s.category != "speakers" || !s.pinned || s.categoryPreview {
		t.Fatal("clicking Speakers did not keep it open")
	}
	tt.ClickAt(root.X+root.W-20, root.Y+root.H-20)
	if !s.open || s.category != "" || s.selected != "" || s.width.Value != float64(root.W) {
		t.Fatalf("root blank click left the wrong settings state: open=%v category=%q selection=%q width=%g", s.open, s.category, s.selected, s.width.Value)
	}

	languages := settingsButtonBounds(t, tt, tr("settingsScriptLanguages"))
	tt.Move(languages.X+languages.W/2, languages.Y+languages.H/2)
	tt.Advance(settingsHoverCatDelay + motion.Layout)
	if s.category != "languages" || !s.categoryPreview {
		t.Fatal("hover did not open Languages after clicking the parent")
	}
	back := settingsButtonBounds(t, tt, tr("settingsBack"))
	tt.ClickAt(back.X+back.W/2, back.Y+back.H/2)
	if !s.open || s.category != "" || s.selected != "" || s.width.Value != float64(root.W) {
		t.Fatalf("Back left the wrong settings state: open=%v category=%q selection=%q width=%g", s.open, s.category, s.selected, s.width.Value)
	}
	speakers := settingsButtonBounds(t, tt, tr("settingsScriptSpeakers"))
	tt.Move(speakers.X+speakers.W/2, speakers.Y+speakers.H/2)
	tt.Advance(settingsHoverCatDelay + motion.Layout)
	if s.category != "speakers" || !s.pinned || !s.categoryPreview {
		t.Fatal("hover after Back did not open a different category on the pinned root")
	}
	tt.Move(root.X+root.W-20, root.Y+20)
	tt.Advance(hoverCloseDelay + motion.Layout)
	if !s.open || s.category != "" {
		t.Fatal("leaving the preview did not return to the pinned root")
	}
}

func TestSettingsRootSearchGap(t *testing.T) {
	for _, tc := range []struct {
		button        int
		search, first string
	}{
		{chromeSettings, "settingsSearch", "settingsGeneral"},
		{chromeScript, "scriptInspectorSearch", "settingsScriptSpeakers"},
	} {
		t.Run(chromeLabels[tc.button], func(t *testing.T) {
			a, tt := openTestLab(t, ": text", 1120)
			t.Cleanup(a.closePreview)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			button := a.chromeButtonRect(tc.button)
			tt.ClickAt(button.X+button.W/2, button.Y+button.H/2)
			search, found := tt.AccessByRole(ui.RoleTextField, tr(tc.search))
			if !found {
				t.Fatalf("missing search field %q", tr(tc.search))
			}
			first := settingsButtonBounds(t, tt, tr(tc.first))
			searchBottom := search.Bounds.Y + search.Bounds.H + (settingsSearchHeight-search.Bounds.H)/2
			if gap := first.Y - searchBottom; !nearStage(gap, settingsListInset) {
				t.Fatalf("gap from search box to first row = %g DIP, want %g DIP", gap, float32(settingsListInset))
			}
		})
	}
}
