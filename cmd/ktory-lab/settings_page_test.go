package main

import (
	"fmt"
	"image/color"
	"math"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
	"ktory-lab/motion"
)

func clickSettingsCircle(t *testing.T, tt *ui.Tester) {
	t.Helper()
	box := settingsButtonBounds(t, tt, tr("chromeSettings"))
	tt.ClickAt(box.X+box.W/2, box.Y+box.H/2)
}

func settingsButtonBounds(t *testing.T, tt *ui.Tester, label string) ui.Rect {
	t.Helper()
	button, ok := tt.AccessByRole(ui.RoleButton, label)
	if !ok {
		t.Fatalf("missing button %q", label)
	}
	return button.Bounds
}

func TestSettingsPageKeepsCursorAndSearchFocus(t *testing.T) {
	a, tt := openTestLab(t, ": first beat\n: second beat", 1120)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	place(t, a, tt, 1, ktory.BodyField, 3)
	oldCursor := a.doc.Editor.Cursor

	tt.Key(ui.Cmd, ui.KeyComma)
	if !a.settingsPage.open || !tt.Focused(tr("settingsSearch")) {
		t.Fatal("opening settings should focus its search field")
	}
	if tt.HasText(tr("settingsBack")) || !tt.HasText("试读") || !a.splitShown {
		t.Fatal("settings should keep the workspace drawn and omit the former back button")
	}
	tt.Type("AUTOSAVE")
	if a.settingsPage.query != "AUTOSAVE" || !tt.HasText(tr("settingsAutoSave")) {
		t.Fatalf("settings search did not render the autosave row: %q, %v", a.settingsPage.query, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if !a.settingsPage.open || a.settingsPage.query != "" {
		t.Fatal("first Escape should clear the search and leave settings open")
	}
	tt.ClickAt(1050, 575)
	tt.Key(0, ui.KeyEscape)
	if a.settingsPage.open || a.doc.Editor.Cursor != oldCursor || !tt.Focused("剧本") {
		t.Fatalf("return to manuscript changed its cursor or focus: cursor=%+v visible settings=%v", a.doc.Editor.Cursor, a.settingsPage.open)
	}
}

func TestSettingsPanelBoundsAndToolbar(t *testing.T) {
	const width, height = 1120, 640
	a, tt := openTestLab(t, ": text", width)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.SetTitleBar(ui.TitleBar{Right: 138, Height: 32})
	a.hideChrome = true
	a.paper.lastTyping = tt.Now()
	tt.Move(400, 400)
	tt.Frame()
	if a.chrome.opacity.Value != 0 {
		t.Fatal("test must start with the toolbar faded out")
	}
	baseline := tt.Image()
	tt.Key(ui.Cmd, ui.KeyComma)
	if !a.settingsPage.open || a.settingsPage.transition.Value != 1 {
		t.Fatal("opening with reduced motion should settle immediately")
	}
	pal := colors(false)
	pixel := func(c ui.Color) color.RGBA { return color.RGBA{R: c.R, G: c.G, B: c.B, A: c.A} }
	frame := tt.Image()
	if frame.RGBAAt(59, 360) == pixel(pal.paper) || frame.RGBAAt(60, 360) != pixel(pal.text.Alpha(.10).Over(pal.paper)) ||
		frame.RGBAAt(61, 360) != pixel(pal.paper) || frame.RGBAAt(width-1, 0) != pixel(pal.paper) ||
		frame.RGBAAt(width-1, height-1) != pixel(pal.paper) {
		t.Fatal("panel did not begin at x=60 and reach the right, top and bottom edges")
	}
	if frame.RGBAAt(4, 360) == baseline.RGBAAt(4, 360) || frame.RGBAAt(60, 0) == pixel(pal.paper) {
		t.Fatal("mask or rounded left corner was not painted")
	}
	for i, key := range chromeLabels {
		box := a.chromeButtonRect(i)
		if !slices.ContainsFunc(tt.AccessAll(), func(button ui.AccessInfo) bool {
			return button.Role == ui.RoleButton && button.Name == tr(key) && button.Bounds == box
		}) {
			t.Errorf("toolbar button %s is missing at %v", key, box)
		}
		fill := pal.paper
		if i == chromeSettings {
			fill = pal.text
		}
		if got := frame.RGBAAt(int(box.X+box.W/2), int(box.Y+26)); got != pixel(fill) {
			t.Errorf("button %s fill = %v, want %v", key, got, pixel(fill))
		}
	}
	for i := 0; i < chromeMenuCount; i++ {
		box := a.chromeButtonRect(i)
		tt.ClickAt(box.X+box.W/2, box.Y+box.H/2)
		if a.settingsPage.open || a.settingsPage.transition.Value != 0 || !a.menu.open || a.menu.chrome != i {
			t.Fatalf("clicking %s should close settings and open its menu", chromeLabels[i])
		}
		clickSettingsCircle(t, tt)
		if !a.settingsPage.open || a.menu.open {
			t.Fatalf("settings button should close the menu and reopen settings from %s", chromeLabels[i])
		}
	}
	tt.ClickAt(59, 20)
	if a.settingsPage.open || a.settingsPage.transition.Value != 0 || a.menu.open {
		t.Fatal("clicking the exposed mask should close settings immediately")
	}
}

func TestSettingsPanelSlidesAsOneSurface(t *testing.T) {
	const width = 1120
	const travel = width - settingsPanelLeft
	a, tt := openTestLab(t, ": text", width)
	tt.Key(ui.Cmd, ui.KeyComma)
	if !a.settingsPage.open || a.settingsPage.transition.Value != 0 {
		t.Fatal("panel should start outside the right edge")
	}
	var searchY, searchWidth float32
	checkTranslation := func(offset float32) {
		t.Helper()
		search, ok := tt.Find(tr("settingsSearch"))
		layout := layoutSettingsPage(travel)
		// The input begins after the search box border, padding, icon and gap.
		wantX := settingsPanelLeft + layout.left + 1 + 10 + 14 + 8 + offset
		if searchWidth == 0 {
			searchY, searchWidth = search.Y, search.W
		}
		if !ok || math.Abs(float64(search.X-wantX)) > 1 || search.Y != searchY || search.W != searchWidth {
			t.Fatalf("search translated to %v, want x=%.1f, y=%.1f, width=%.1f", search, wantX, searchY, searchWidth)
		}
	}
	last := float32(travel)
	for range 3 {
		tt.Advance(70 * time.Millisecond)
		tt.Frame()
		offset := travel * (1 - float32(a.settingsPage.transition.Value))
		if offset <= 0 || offset >= last {
			t.Fatalf("opening offset = %v, previous = %v", offset, last)
		}
		checkTranslation(offset)
		last = offset
	}
	tt.Advance(2 * motion.Layout)
	tt.Frame()
	if a.settingsPage.transition.Value != 1 {
		t.Fatal("opening spring did not settle")
	}
	checkTranslation(0)
	tt.Key(0, ui.KeyEscape)
	if a.settingsPage.open || a.settingsPage.transition.Value != 1 {
		t.Fatal("Escape should start closing from the current position")
	}
	tt.Advance(motion.Control / 4)
	tt.Frame()
	before := a.settingsPage.transition
	if before.Value <= 0 || before.Value >= 1 || before.Velocity >= 0 {
		t.Fatalf("closing spring = %+v", before)
	}
	checkTranslation(travel * (1 - float32(before.Value)))
	tt.Key(ui.Cmd, ui.KeyComma)
	if after := a.settingsPage.transition; !a.settingsPage.open || after.Value != before.Value || after.Velocity != before.Velocity {
		t.Fatalf("reopening jumped from %+v to %+v", before, after)
	}
	checkTranslation(travel * (1 - float32(before.Value)))
	tt.Advance(2 * motion.Layout)
	if a.settingsPage.transition.Value != 1 {
		t.Fatal("reopened panel did not settle")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(2 * motion.Control)
	if a.settingsPage.transition.Value != 0 || !tt.Focused("剧本") {
		t.Fatal("closed panel did not settle with manuscript focus restored")
	}
}

func TestSettingsCategoriesShareSidebar(t *testing.T) {
	a, tt := openTestLab(t, "@speaker guide: zh=Pilot\n\nguide: hello", 1440)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	for _, width := range []int{1440, 1040, 760} {
		tt.SetSize(width, 640)
		a.openSettingsPage("general", "")
		tt.Frame()
		want, ok := tt.Find(tr("settingsSearch"))
		if !ok || want.W == 0 {
			t.Fatal("settings sidebar is missing")
		}
		for _, key := range []string{"settingsScriptSpeakers", "settingsScriptLanguages", "settingsAppearance"} {
			if err := tt.Click(tr(key)); err != nil {
				t.Fatal(err)
			}
			if got, ok := tt.Find(tr("settingsSearch")); !ok || got != want {
				t.Errorf("width %d, category %s: search moved from %v to %v", width, key, want, got)
			}
			if key == "settingsScriptSpeakers" {
				listWidth := layoutSettingsPage(float32(width) - settingsPanelLeft).rightWidth
				if listWidth >= 560 {
					listWidth = 220
				}
				if got := settingsButtonBounds(t, tt, "Pilot").W; got != listWidth {
					t.Errorf("width %d: speaker list width = %v, want %v", width, got, listWidth)
				}
			}
		}
	}
}

func TestSettingsScriptControlsPaintAndAlign(t *testing.T) {
	const source = "@defaultLang: zh\n@speaker guide: zh=Pilot\n\nTraveler: hello\n  @en: translation"
	a, tt := openTestLab(t, source, 1440)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("speakers", "")
	tt.Frame()
	find := func(label string) ui.Rect {
		t.Helper()
		box, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing text %q", label)
		}
		return box
	}
	checkChevron := func(label string) {
		t.Helper()
		if labels := tt.Texts(); slices.Contains(labels, "v") || slices.Contains(labels, "⌄") {
			t.Fatalf("%q paints a text glyph instead of a line chevron", label)
		}
		box := settingsButtonBounds(t, tt, label)
		img := tt.Image()
		x, y := int(box.X+box.W-15), int(box.Y+box.H/2)
		bg := img.RGBAAt(x, y-5)
		for _, point := range [][2]int{{x - 4, y - 2}, {x, y + 2}, {x + 4, y - 2}} {
			if img.RGBAAt(point[0], point[1]) == bg {
				t.Errorf("%q chevron is missing ink at %v", label, point)
			}
		}
	}
	checkChevron(tr("scriptSpeakerUnsetPortrait"))
	declare := settingsButtonBounds(t, tt, tr("scriptSpeakerDeclare"))
	name := find("Traveler")
	// The centered label block has lines of 17 and 15 px.
	if declare.H != 24 || math.Abs(float64(declare.Y+declare.H/2-name.Y-16)) > 1 {
		t.Errorf("declaration button %v is misaligned with speaker row text %v", declare, name)
	}
	fill := settingsButtonBounds(t, tt, tr("scriptSpeakerFillDeclarations"))
	notice := find(speakerNotice(a.doc.Editor.UndeclaredSpeakers()))
	if math.Abs(float64(fill.Y+fill.H/2-notice.Y-notice.H/2)) > 1 {
		t.Errorf("fill button %v is misaligned with notice text %v", fill, notice)
	}
	a.openSettingsPage("languages", "")
	tt.Frame()
	checkChevron(tr("scriptLanguageOriginal") + " · " + scriptLanguageLabel("zh"))
	translate := settingsButtonBounds(t, tt, tr("scriptLanguageTranslate"))
	progress := find(scriptLanguageName("en"))
	if translate.H != 28 || math.Abs(float64(translate.Y+translate.H/2-progress.Y-progress.H/2)) > 1 {
		t.Errorf("translate button %v is misaligned with progress text %v", translate, progress)
	}
}

func TestScriptSettingsUseDiagnosticsForTheCurrentSource(t *testing.T) {
	const source = "@speaker guide: zh=Pilot\n  .voice(soft)\n\nguide: hello"
	a, tt := openTestLab(t, source, 900)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("speakers", "")
	tt.Frame()
	issue := coreError{Line: 2, Message: "Invalid voice"}
	a.preview.follow(coreRequest{Text: source + "\n"})
	a.preview.apply(coreReply{Error: &issue})
	tt.Frame()
	if tt.HasText(issue.Message) || !tt.HasText(tr("scriptSpeakerDefaultPortrait")) {
		t.Fatal("an error on an earlier source snapshot hid the speaker form")
	}
	a.preview.follow(coreRequest{Text: source})
	a.preview.apply(coreReply{Error: &issue})
	tt.Frame()
	if !tt.HasText(issue.Message) || tt.HasText(tr("scriptSpeakerDefaultPortrait")) {
		t.Fatal("a Core error on a speaker's modifier should replace the form with its error card")
	}
	if err := tt.Click(messages().ScriptSpeakerGoToLine("2")); err != nil {
		t.Fatal(err)
	}
	if a.settingsPage.open || a.doc.Editor.Cursor.Block != a.doc.Editor.SourceLineID(1) || a.doc.Editor.Text != source {
		t.Fatal("the error card did not reach the source line without changing the manuscript")
	}
}

func TestSettingsSearchMatchesNamesPinyinAndKeywords(t *testing.T) {
	a := newLab(ktory.NewDocument())
	catalog := a.settingsCatalog()
	for _, query := range []string{"自动保存", "zdbc", "zidongbao", "AUTOSAVE"} {
		var matches []string
		for _, group := range searchSettings(catalog, query) {
			for _, row := range group.rows {
				matches = append(matches, row.id)
			}
		}
		if !slices.Contains(matches, "AutoSave") {
			t.Errorf("%q did not find autosave: %v", query, matches)
		}
	}
	groups := searchSettings(catalog, "外观")
	if len(groups) != 1 || groups[0].heading != "settingsAppearance" || len(groups[0].rows) != 7 {
		t.Fatalf("category search should include all seven appearance rows, got %+v", groups)
	}
	if groups := searchSettings(catalog, "zyqpr"); len(groups) != 0 {
		t.Fatalf("unexpected settings matched: %+v", groups)
	}
}

func TestSettingsCanChangeControlsAndRevealItems(t *testing.T) {
	a, tt := openTestLab(t, ": example", 880)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("appearance", "Zoom")
	tt.Frame()
	if a.settingsPage.highlighted != "Zoom" {
		t.Fatal("opening a setting item did not reveal its row")
	}
	slider, ok := tt.Find(tr("settingsZoom"))
	if !ok {
		t.Fatal("no font size slider")
	}
	tt.ClickAt(slider.X+slider.W*.6, slider.Y+slider.H/2)
	if a.zoomPercent != 120 {
		t.Fatalf("font-size track changed zoom to %d%%, want 120%%", a.zoomPercent)
	}
	tt.Key(0, ui.KeyRight)
	if a.zoomPercent != 130 {
		t.Fatal("font-size slider did not accept arrow keys")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	if !tt.Focused(tr("settingsSearch")) {
		t.Fatal("Find should return to settings search")
	}
	tt.Advance(1300 * time.Millisecond)
	if a.settingsPage.highlighted != "" {
		t.Fatal("jump highlight outlasted its fade")
	}
	a.openSettingsPage("stage", "MusicVolume")
	tt.Frame()
	slider, ok = tt.Find(tr("settingsMusicVolume"))
	if !ok {
		t.Fatal("no music volume slider")
	}
	tt.ClickAt(slider.X+7+(slider.W-14)*.63, slider.Y+slider.H/2)
	if a.files.state.Settings.MusicVolume != 63 {
		t.Fatal("volume did not follow a track click at 63 percent")
	}
	tt.Key(0, ui.KeyLeft)
	if a.files.state.Settings.MusicVolume != 58 {
		t.Fatal("volume did not decrease by five percent")
	}
	a.openSettingsPage("editing", "SpeakerSuggestions")
	tt.Frame()
	if err := tt.Click(tr("settingsSpeakerSuggestions")); err != nil {
		t.Fatal(err)
	}
	if a.files.state.Settings.SpeakerSuggestions {
		t.Fatal("speaker switch did not change its setting")
	}
	if err := tt.Click(tr("settingsPhoneticSpeakers")); err == nil && !a.files.state.Settings.PhoneticSpeakers {
		t.Fatal("disabled phonetic switch changed its value")
	}
}

func TestSettingsShortcutRecorder(t *testing.T) {
	a, tt := openTestLab(t, ": example", 1120)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("shortcuts", "binding-file.save")
	tt.Frame()
	clickBinding := func(slot int) {
		t.Helper()
		label := tr("settingsRecordShortcut")
		if keys := a.shortcutBindings("file.save"); slot < len(keys) {
			label += " " + strings.Join(keys[slot].Parts(), " ")
		}
		if err := tt.Click(label); err != nil {
			t.Fatalf("cannot click binding %d: %v", slot, err)
		}
	}
	clickBinding(0)
	if !a.settingsPageRecording() || !tt.Focused(tr("settingsRecordingShortcut")) {
		t.Fatal("clicking a binding did not focus the recorder")
	}
	tt.Key(0, ui.KeyG)
	if a.settingsPage.recording.message == "" || !a.settingsPageRecording() {
		t.Fatal("a letter without a modifier must leave the recorder open with a message")
	}
	tt.Key(ui.Alt, ui.KeyF4)
	if a.settingsPage.recording.message != "shortcutSystemReserved" {
		t.Fatal("a system chord must be rejected")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	if a.settingsPage.recording.conflict == "" {
		t.Fatal("binding Find to Save should prompt to replace")
	}
	if err := tt.Click(tr("settingsShortcutReplace")); err != nil {
		t.Fatal(err)
	}
	want := shortcutChord{ui.Ctrl, ui.KeyF}
	if !slices.Equal(a.shortcutBindings("file.save"), []shortcutChord{want}) || len(a.shortcutBindings("edit.find")) != 0 {
		t.Fatal("replacing a conflict must take the shortcut from its previous command")
	}
	if err := tt.Click(tr("settingsAddShortcut")); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyF2)
	if got := a.shortcutBindings("file.save"); len(got) != 2 || got[1].Key != ui.KeyF2 {
		t.Fatalf("second direct binding was not recorded: %v", got)
	}
	clickBinding(1)
	tt.Key(0, ui.KeyBackspace)
	if !slices.Equal(a.shortcutBindings("file.save"), []shortcutChord{want}) {
		t.Fatal("Backspace did not clear the binding being edited")
	}
	clickBinding(0)
	tt.Key(0, ui.KeyEscape)
	if a.settingsPageRecording() || !a.settingsPage.open || !slices.Equal(a.shortcutBindings("file.save"), []shortcutChord{want}) {
		t.Fatal("Escape should cancel only recording")
	}
	a.confirmRestoreShortcuts()
	if a.files.confirm == nil || a.files.confirm.Title != tr("settingsConfirmRestoreShortcuts") {
		t.Fatal("restoring all shortcuts must ask first")
	}
	a.answerFileConfirmation(fileProceed)
	if len(a.files.state.Settings.Keybindings) != 0 {
		t.Fatal("restore all shortcuts left an override")
	}
}

func TestSettingsAboutVersion(t *testing.T) {
	got := formatSettingsBuildVersion([]debug.BuildSetting{
		{Key: "vcs.revision", Value: "90aa17532ab"},
		{Key: "vcs.time", Value: "2026-12-06T09:00:00Z"},
		{Key: "vcs.modified", Value: "true"},
	})
	if got != "开发版 · 90aa175 · 2026-12-06 · 有未提交的改动" {
		t.Fatalf("about version = %q", got)
	}
	if got = formatSettingsBuildVersion(nil); got != "开发版" {
		t.Fatalf("about version without build info = %q", got)
	}
}

func TestSettingsLicenseExpandsAndCanBeCopied(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1120)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("about", "")
	tt.Frame()
	label := tr("settingsLicenseMyGo")
	license, ok := tt.Find(label)
	if !ok {
		t.Fatal("MyGo license entry is absent")
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	if !a.settingsPage.licenses["license.settingsLicenseMyGo"].open {
		t.Fatal("MyGo license entry did not expand")
	}
	tt.ClickAt(license.X+20, license.Y+license.H+20)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); !strings.HasPrefix(got, "MIT License\n") || !strings.Contains(got, "MyGo contributors") {
		t.Fatalf("expanded license could not be copied: %q", got)
	}
}

func TestSettingsControlRightEdgeIsPainted(t *testing.T) {
	const width = 760
	a, tt := openTestLab(t, ": text", width)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.files.state.Recent = []recentFile{{Path: a.doc.Path}}
	layout := layoutSettingsPage(width - settingsPanelLeft)
	right := settingsPanelLeft + layout.left + layout.leftWidth + layout.gap + layout.rightWidth
	type edgeCase struct {
		category, item, label, query string
		segment, leftAligned         bool
	}
	tests := []edgeCase{
		{category: "general", item: "Startup", label: "settingsBlankScript", segment: true},
		{category: "appearance", item: "Theme", label: "settingsDark", segment: true},
		{category: "editing", item: "AutoPair", label: "settingsAutoPair"},
		{category: "stage", item: "StageSpeed", label: "settingsInstant", segment: true},
		{category: "files", item: "AutoSave", label: "settingsAutosaveBlur", segment: true},
		{category: "files", item: "Recent", label: "settingsClearRecent"},
		{category: "about", item: "Reset", label: "settingsResetAll", leftAligned: true},
		{category: "general", item: "Startup", label: "settingsBlankScript", query: tr("settingsStartup"), segment: true},
		{category: "files", item: "Recent", label: "settingsClearRecent", query: tr("settingsRecent")},
		{category: "shortcuts", item: "RestoreShortcuts", label: "settingsRestoreShortcuts", query: tr("settingsRestoreShortcuts")},
		{category: "about", item: "Reset", label: "settingsResetAll", query: tr("settingsReset")},
	}
	if runtime.GOOS == "windows" {
		tests = append(tests,
			edgeCase{category: "general", item: "Association", label: "settingsOpenSystemSettings"},
			edgeCase{category: "general", item: "Association", label: "settingsOpenSystemSettings", query: tr("settingsAssociation")},
		)
	}
	for _, test := range tests {
		a.openSettingsPage(test.category, test.item)
		a.settingsPage.query = test.query
		tt.Frame()
		box, ok := tt.Find(tr(test.label))
		if !ok {
			t.Fatalf("missing %s in %s, query %q", test.label, test.category, test.query)
		}
		edge := box.X + box.W
		if test.segment {
			edge += 2 // The segmented control has 2 px of padding around its buttons.
		}
		x := int(math.Round(float64(edge)))
		y := int(box.Y + box.H/2)
		if edge > right || !test.leftAligned && x < int(right)-1 {
			t.Errorf("%s ends at %v, content column ends at %v", test.label, edge, right)
		}
		img := tt.Image()
		if img.RGBAAt(x-1, y) == img.RGBAAt(x+2, y) {
			t.Errorf("%s has no painted right edge at (%d,%d), query %q", test.label, x-1, y, test.query)
		}
	}
}

func TestSettingsSliderThumbClearsValue(t *testing.T) {
	a, tt := openTestLab(t, ": text", 880)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.files.state.Settings.MusicVolume = 100
	a.files.state.Settings.EffectsVolume = 0
	a.openSettingsPage("stage", "MusicVolume")
	tt.Frame()
	for _, test := range []struct {
		label, percent string
		atMaximum      bool
	}{
		{"settingsMusicVolume", "100%", true},
		{"settingsEffectsVolume", "0%", false},
	} {
		track, trackOK := tt.Find(tr(test.label))
		value, valueOK := tt.Find(test.percent)
		if !trackOK || !valueOK {
			t.Fatalf("missing slider or value for %s", test.label)
		}
		left, right := int(track.X), int(track.X+track.W)
		if track.X+track.W+8 > value.X {
			t.Errorf("value starts at %v, want at least %v", value.X, track.X+track.W+8)
		}

		// Above the rail, the thumb is the only painted part of the track.
		img := tt.Image()
		y := int(track.Y+track.H/2) - 5
		first, last := -1, -1
		bg := img.RGBAAt(left-11, y)
		for x := left - 8; x < right+8; x++ {
			if img.RGBAAt(x, y) != bg {
				if first < 0 {
					first = x
				}
				last = x
			}
		}
		if first < left || last >= right || (test.atMaximum && last < right-4) || (!test.atMaximum && first > left+3) {
			t.Errorf("%s thumb pixels [%d,%d] outside the expected end of track [%d,%d)", test.percent, first, last, left, right)
		}
		if float32(last+1)+8 > value.X {
			t.Errorf("%s thumb right edge %d is too close to value at %v", test.percent, last+1, value.X)
		}
	}
}

func TestSettingsWheelRoutesToSidebarContentAndLists(t *testing.T) {
	var source strings.Builder
	source.WriteString("@defaultLang: zh\n")
	for i := range 24 {
		fmt.Fprintf(&source, "@speaker voice%d: zh=Voice%d\n", i, i)
	}
	for i := range 24 {
		fmt.Fprintf(&source, "\n=== Section%d ===\n  @primaryLang: en-A%c\n  : words\n", i, 'A'+i)
	}

	const width = 1260
	a, tt := openTestLab(t, source.String(), width)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.SetSize(width, 360)
	layout := layoutSettingsPage(width - settingsPanelLeft)
	y := float32(192)
	left := settingsPanelLeft + layout.left
	right := left + layout.leftWidth + layout.gap
	for _, category := range []string{"general", "appearance", "editing", "stage", "files", "about", "shortcuts", "languages", "speakers"} {
		t.Run(category, func(t *testing.T) {
			if category == "general" {
				tt.SetSize(width, 230)
				defer tt.SetSize(width, 360)
			}
			a.openSettingsPage(category, "")
			tt.Frame()
			scroll := &a.settingsPage.scroll
			if scroll.limit <= 0 {
				t.Fatalf("test needs an overflowing category, got limit %g", scroll.limit)
			}
			x := right + layout.rightWidth - 12
			tt.Wheel(x, y, 0, 100000)
			if offset := scroll.viewport.Value; offset != scroll.limit {
				t.Fatalf("wheel offset = %g, want end %g", offset, scroll.limit)
			}
			tt.Wheel(x, y, 0, -100000)
			if offset := scroll.viewport.Value; offset != 0 {
				t.Fatalf("wheel offset = %g, want top", offset)
			}
		})
	}

	s := &a.settingsPage
	tt.Wheel(left+16, y, 0, 40)
	if s.sidebar.viewport.Value <= 0 || s.scroll.viewport.Value != 0 {
		t.Fatal("wheel did not scroll the sidebar independently")
	}
	tt.Wheel(right+16, 222, 0, 40)
	if s.speakers.listScroll.viewport.Value <= 0 || s.scroll.viewport.Value != 0 {
		t.Fatal("wheel did not scroll the speaker list independently")
	}

	a.openSettingsPage("languages", "")
	tt.Frame()
	clickLanguageSetting(t, tt, tr("scriptLanguagePrimary")+" · "+tr("scriptLanguageUnfixed"))
	menu := &a.menu
	if !menu.open || menu.limit <= 0 {
		t.Fatalf("test needs an overflowing language dropdown (open = %t, %d entries, limit = %g)", menu.open, len(menu.entries), menu.limit)
	}
	x, y := menu.box.X+menu.box.W/2, menu.box.Y+menu.box.H/2
	tt.Wheel(x, y, 0, 100000)
	if menu.viewport.Value != menu.limit || s.scroll.viewport.Value != 0 {
		t.Fatal("dropdown did not consume the wheel independently")
	}
}
