package main

import (
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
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

func TestScriptSettingsUseDiagnosticsForTheCurrentSource(t *testing.T) {
	const source = "@speaker guide: zh=Pilot\n  .voice(soft)\n\nguide: hello"
	a, tt := openTestLab(t, source, 900)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("speakers", "")
	tt.Frame()
	clickSpeakerSetting(t, tt, "Pilot")
	issue := coreError{Line: 2, Message: "Invalid voice"}
	a.preview.follow(coreRequest{Text: source + "\n"})
	a.preview.apply(coreReply{Error: &issue})
	tt.Frame()
	if tt.HasText(issue.Message) || !tt.HasText(tr("scriptSpeakerDefaultPortrait")) {
		t.Fatal("an error on an earlier source snapshot hid the speaker form")
	}
	showTestAnalysis(t, a, tt, true, []coreError{issue})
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
	if len(groups) != 1 || groups[0].heading != "settingsAppearance" || len(groups[0].rows) != 11 ||
		!slices.ContainsFunc(groups[0].rows, func(row settingRow) bool { return row.id == "CustomPaperFont" }) {
		t.Fatalf("category search should include all eleven appearance rows, including the writing font, got %+v", groups)
	}
	if groups := searchSettings(catalog, "zyqpr"); len(groups) != 0 {
		t.Fatalf("unexpected settings matched: %+v", groups)
	}
	if groups := searchSettings(catalog, "自动保存已命名的剧本"); len(groups) != 0 {
		t.Fatalf("the former autosave description still matches: %+v", groups)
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
	sliderInfo, ok := tt.AccessByRole(ui.RoleSlider, tr("settingsZoom"))
	slider := sliderInfo.Bounds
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
	sliderInfo, ok = tt.AccessByRole(ui.RoleSlider, tr("settingsMusicVolume"))
	slider = sliderInfo.Bounds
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
	switchControl, ok := tt.AccessByRole(ui.RoleSwitch, tr("settingsSpeakerSuggestions"))
	if !ok {
		t.Fatal("speaker switch is absent")
	}
	r := switchControl.Bounds
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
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
	if got != messages().SettingsDevelopment()+" · 90aa175 · 2026-12-06 · "+messages().SettingsBuildModified() {
		t.Fatalf("about version = %q", got)
	}
	if got = formatSettingsBuildVersion(nil); got != messages().SettingsDevelopment() {
		t.Fatalf("about version without build info = %q", got)
	}
}

func TestSettingsAboutShowsUpdateStatusBelowVersion(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1000)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("about", "")
	tt.Frame()
	version, versionOK := tt.Find(settingsBuildVersion())
	label, labelOK := tt.Find(messages().SettingsUpdate())
	status, statusOK := tt.Find(messages().SettingsUpdateStatus())
	if !versionOK || !labelOK || !statusOK || label.Y < version.Y+version.H || status.X <= label.X {
		t.Fatalf("about update row: version=%+v, label=%+v, status=%+v", version, label, status)
	}
	if abs(label.Y+label.H/2-status.Y-status.H/2) > 1 {
		t.Fatalf("update label and status are not centered on the same row: %+v, %+v", label, status)
	}
}

func TestAboutLinksUseFullRowsAndTabOrder(t *testing.T) {
	a, tt := openTestLab(t, ": text", 760)
	tt.SetSize(760, 520)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("about", "")
	tt.Frame()

	docs := settingsButtonBounds(t, tt, messages().SettingsDocs())
	syntax := settingsButtonBounds(t, tt, messages().SettingsSyntaxReference())
	issue := settingsButtonBounds(t, tt, messages().SettingsReportIssue())
	update, ok := tt.Find(messages().SettingsUpdate())
	if !ok || docs.X != update.X || docs.W != a.settingsPage.catPaneBox.W-2*settingsContentInset || docs.Y < update.Y+update.H {
		t.Fatalf("link group does not fill the pane below Updates: %+v, %+v", update, docs)
	}
	previous := docs
	for _, row := range []ui.Rect{syntax, issue} {
		if row.X != previous.X || row.W != previous.W || row.H != previous.H || row.Y != previous.Y+previous.H {
			t.Fatalf("misaligned link rows: %+v and %+v", previous, row)
		}
		previous = row
	}

	// The trailing arrow and the whitespace before it belong to the button.
	tt.ClickAt(docs.X+docs.W-18, docs.Y+docs.H/2)
	tt.Key(0, ui.KeyTab)
	if !tt.Focused(messages().SettingsSyntaxReference()) {
		t.Fatal("Tab did not move from Documentation to Syntax Reference")
	}
	tt.Key(0, ui.KeyEnter)
	tt.ClickAt(issue.X+issue.W-48, issue.Y+issue.H/2)
	lang := currentInterfaceLanguage()
	if got := tt.OpenedURLs(); !slices.Equal(got, []string{helpDocsURL(lang), helpSyntaxReferenceURL(lang), reportIssueURL}) {
		t.Fatalf("About links opened %v", got)
	}
}

func TestSettingsSearchKeepsAboutLinksClickable(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1000)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("", "")
	tt.Frame()
	tt.Type(tr("settingsAbout"))
	syntax := settingsButtonBounds(t, tt, messages().SettingsSyntaxReference())
	row := settingsButtonBounds(t, tt, messages().SettingsReportIssue())
	if row.Y != syntax.Y+syntax.H || row.W != settingsRootWidth-2*settingsListInset-16 {
		t.Fatalf("search did not group About links: %+v, %+v", syntax, row)
	}
	tt.ClickAt(row.X+12, row.Y+row.H/2)
	if got := tt.OpenedURLs(); !slices.Equal(got, []string{reportIssueURL}) {
		t.Fatalf("Report Issue search result opened %v", got)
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
		trackInfo, trackOK := tt.AccessByRole(ui.RoleSlider, tr(test.label))
		track := trackInfo.Bounds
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
