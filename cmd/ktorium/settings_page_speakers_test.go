package main

import (
	"image"
	"os"
	"path/filepath"
	"reflect"
	"strconv"

	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

func clickSpeakerSetting(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("click %q: %v, visible text: %v", label, err, tt.Texts())
	}
}

func TestSpeakerLocaleShapesNamesAndGhostIndependentlyFromBody(t *testing.T) {
	const source = "@speaker a: zh-Hant=說明 | en=Guide\na: Open"
	a, tt := openTestLab(t, source, 1100)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	e := a.doc.Editor
	place(t, a, tt, 1, ktory.BodyField, -1)
	checkName := func() {
		t.Helper()
		row := a.paper.byID[e.SourceLineID(1)]
		if row == nil || len(row.texts) < 2 {
			t.Fatalf("missing speaker and body in mode %v", e.Mode)
		}
		name, body := row.texts[0], row.texts[1]
		if name.value != "說明" || name.font.Lang != "zh-Hant" || body.font.Lang != "" {
			t.Fatalf("mode %v: speaker %q (%q), body %q (%q)", e.Mode, name.value, name.font.Lang, body.value, body.font.Lang)
		}
	}
	checkName()
	tt.Key(ui.Ctrl, ui.Key2)
	checkName()
	tt.Key(0, ui.KeyEnter)
	if ghost := a.paper.placeholderText; ghost.value != "說明" || ghost.font.Lang != "zh-Hant" {
		t.Fatalf("ghost %q (%q)", ghost.value, ghost.font.Lang)
	}
	e.SetTranslationLanguages("", "fr")
	tt.Key(ui.Ctrl, ui.Key3)
	if e.Mode != ktory.TranslationMode {
		t.Fatal("the manuscript did not switch to translation mode")
	}
	checkName()
	requireSource(t, a, source)
}

func TestSpeakerSettingsNoticeAndBatchDeclaration(t *testing.T) {
	const source = "@defaultLang: zh\n\n\u8584\u660e: hello\n\u5e97\u4e3b: welcome\n\u65c5\u4eba: thanks\n\u307f\u304d: bye\n\u8584\u660e: later\n"
	a, tt := openTestLab(t, source, 1350)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("speakers", "")
	tt.Frame()
	notice := speakerNotice(a.doc.Editor.UndeclaredSpeakers())
	if !tt.HasText(notice) || !strings.Contains(notice, "\u8584\u660e\u3001\u5e97\u4e3b\u3001\u65c5\u4eba\u7b49") ||
		strings.Contains(notice, "\u307f\u304d") {
		t.Fatalf("unexpected undeclared speaker notice: %q, labels: %v", notice, tt.Texts())
	}
	clickSpeakerSetting(t, tt, tr("scriptSpeakerFillDeclarations"))
	if !tt.HasText(tr("scriptSpeakerFillTitle")) || len(a.settingsPage.speakers.dialog.declarations) != 4 {
		t.Fatal("the declaration dialog did not include all four speakers")
	}
	clickSpeakerSetting(t, tt, tr("scriptSpeakerFillConfirm"))
	if a.settingsPage.speakers.dialog.open || len(a.doc.Editor.UndeclaredSpeakers()) != 0 ||
		!strings.Contains(a.doc.Editor.Text, "miki: zh=\u307f\u304d") || !a.doc.Dirty() {
		t.Fatalf("applying the dialog should declare the literal speakers: %q", a.doc.Editor.Text)
	}
	clickLanguageSetting(t, tt, tr("chromeScript"))
	tt.Key(ui.Ctrl, ui.KeyZ)
	if a.doc.Editor.Text != source || a.doc.Dirty() {
		t.Fatalf("one undo shortcut should undo the entire batch: %q (focus %v)", a.doc.Editor.Text, tt.Focused(tr("chromeScript")))
	}
}

func TestSpeakerSettingsErrorCardAndLiveSource(t *testing.T) {
	const broken = "@speaker guide: zh=\n\nguide: hello"
	const fixed = "@speaker guide: zh=Pilot"
	a, tt := openTestLab(t, broken, 900)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("speakers", "")
	tt.Frame()
	guide := settingsButtonBounds(t, tt, "guide")
	tt.ClickAt(guide.X+guide.W/2, guide.Y+guide.H/2)
	jump := speakerMessage("scriptSpeakerGoToLine", map[string]any{"line": 1})
	if !tt.HasText(jump) || tt.HasText(tr("scriptSpeakerDefaultPortrait")) || a.doc.Editor.Text != broken {
		t.Fatalf("a broken declaration should show only its error card: %v, %q", tt.Texts(), a.doc.Editor.Text)
	}
	clickSpeakerSetting(t, tt, jump)
	e := a.doc.Editor
	if a.settingsPage.open || e.Mode != ktory.ScriptMode || a.doc.Editor.Cursor.Block != e.SourceLineID(0) {
		t.Fatalf("error card did not jump to the script line: mode %v, cursor %+v", e.Mode, e.Cursor)
	}
	line, _, _ := strings.Cut(broken, "\n")
	e.ReplaceWithinCell(0, len(line), fixed, time.Time{})
	if !strings.HasPrefix(e.Text, fixed+"\n") {
		t.Fatal("could not update the declaration in the manuscript")
	}
	a.openSettingsPage("speakers", "")
	tt.Frame()
	clickSpeakerSetting(t, tt, "Pilot")
	if tt.HasText(jump) || !tt.HasText("Pilot") || !tt.HasText(tr("scriptSpeakerDefaultPortrait")) {
		t.Fatalf("speaker settings did not pick up the corrected source: %v", tt.Texts())
	}
}

func TestSpeakerSettingsDeclarationLanguageWithoutBaseline(t *testing.T) {
	const source = "みき: Hello\n薄明: Welcome"
	for _, code := range []string{"und", "ja", "pt-BR"} {
		t.Run(code, func(t *testing.T) {
			a, tt := openTestLab(t, source, 1250)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			a.openSettingsPage("speakers", "")
			tt.Frame()
			clickSpeakerSetting(t, tt, tr("scriptSpeakerFillDeclarations"))
			picker := tr("scriptSpeakerNameLanguage") + " · " + speakerLanguageLabel("und")
			clickSpeakerSetting(t, tt, picker)
			tt.Key(0, ui.KeyEscape)
			if a.menu.open || !a.settingsPage.speakers.dialog.open {
				t.Fatal("Escape should dismiss only the language menu")
			}
			if code != "und" {
				clickSpeakerSetting(t, tt, picker)
				if code == "pt-BR" {
					clickSpeakerSetting(t, tt, tr("scriptSpeakerCustomLanguage"))
					tt.Type("pt_br")
					clickSpeakerSetting(t, tt, tr("scriptLanguageChoose"))
				} else {
					clickSpeakerSetting(t, tt, speakerLanguageLabel(code))
				}
			}
			requireSource(t, a, source)
			clickSpeakerSetting(t, tt, tr("scriptSpeakerFillConfirm"))
			e := a.doc.Editor
			entries := e.ScriptSpeakers()
			if len(entries) != 2 || entries[0].Names[code] != "みき" || entries[1].Names[code] != "薄明" || e.Script.Language != "" {
				t.Fatalf("unexpected declaration language: %s", e.Text)
			}
			if !e.Undo() || e.Text != source || e.CanUndo() {
				t.Fatalf("declarations should be one undo step: %s", e.Text)
			}
		})
	}
}

func TestSpeakerSettingsUsesDeclarationOrderAndNewNamesStartUnspecified(t *testing.T) {
	const source = "@speaker saki: en=Sakiko | zh=丰川 祥子\n@speaker: ja=ミキ | en=Miki\nsaki: hello"
	a, tt := openTestLab(t, source, 1250)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("speakers", "")
	tt.Frame()
	if !tt.HasText("Sakiko") || !tt.HasText("ミキ") {
		t.Fatalf("missing first available names: %v", tt.Texts())
	}
	clickSpeakerSetting(t, tt, tr("scriptSpeakerNew"))
	if !tt.Focused(messages().ScriptSpeakerNameForLanguage(speakerLanguageLabel("und"))) {
		t.Fatalf("new name field did not start at the unspecified language: %v", tt.Texts())
	}
	clickSpeakerSetting(t, tt, tr("scriptSpeakerNameLanguage")+" · "+speakerLanguageLabel("und"))
	clickSpeakerSetting(t, tt, speakerLanguageLabel("ja"))
	clickSpeakerSetting(t, tt, messages().ScriptSpeakerNameForLanguage(speakerLanguageLabel("ja")))
	tt.Type("サキ")
	tt.Key(0, ui.KeyEnter)
	e := a.doc.Editor
	if !strings.Contains(e.Text, "@speaker speaker: ja=サキ") || strings.Contains(e.Text, "und=speaker") || e.Script.Language != "" {
		t.Fatalf("new name must replace the placeholder without changing the file language: %s", e.Text)
	}
}

func TestSpeakerSettingsSharesOnlyNamesInProjectHeader(t *testing.T) {
	folder := t.TempDir()
	writeOverviewFile(t, folder, "_project.ktr", "@speaker guide: en=Guide | zh=向导")
	writeOverviewFile(t, folder, "other.ktr", "@speaker guide: en=Someone\n@speaker private: en=Private")
	path := writeOverviewFile(t, folder, "main.ktr", "guide: Welcome")
	a, tt := openTestLab(t, ": standalone", 1250)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.requestProjectPath(folder)
	a.requestProjectFile(path)
	tt.Frame()
	a.openSettingsPage("speakers", "")
	tt.Frame()
	if tt.HasText("Private") || tt.HasText("Someone") || !tt.HasText("Guide") {
		t.Fatalf("speaker settings did not use the shared declaration order and scope: %v", tt.Texts())
	}
	clickSpeakerSetting(t, tt, "Guide")
	if !sameFilePath(a.doc.Path, filepath.Join(a.project.workspace.Root(), "_project.ktr")) {
		t.Fatalf("expected speaker declaration in the project header, got %q", a.doc.Path)
	}
}

func TestSpeakerSettingsRenameAndNewFocus(t *testing.T) {
	const source = "@defaultLang: zh\n@speaker guide: zh=Pilot\n\nguide: hello\nPilot: guide"
	a, tt := openTestLab(t, source, 1350)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("speakers", "")
	tt.Frame()
	clickSpeakerSetting(t, tt, "Pilot")
	id, ok := tt.AccessByRole(ui.RoleTextField, tr("scriptSpeakerID"))
	if !ok {
		t.Fatal("identifier field is absent")
	}
	tt.ClickAt(id.Bounds.X+id.Bounds.W/2, id.Bounds.Y+id.Bounds.H/2)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("ranger")
	tt.Key(0, ui.KeyEnter)
	if !a.settingsPage.speakers.rename || a.doc.Editor.Text != source {
		t.Fatalf("enter should request rename confirmation before changing text: %q, draft %+v, focused %v, text %v", a.doc.Editor.Text, a.settingsPage.speakers.id, tt.Focused(tr("scriptSpeakerID")), tt.Texts())
	}
	clickSpeakerSetting(t, tt, tr("scriptSpeakerRename"))
	if got := a.doc.Editor.Text; !strings.Contains(got, "@speaker ranger: zh=Pilot") ||
		!strings.Contains(got, "\nranger: hello\nPilot: guide") {
		t.Fatalf("rename confirmation did not update only ID uses: %q", got)
	}
	tt.Key(ui.Alt, ui.KeyLeft)
	clickSpeakerSetting(t, tt, tr("scriptSpeakerNew"))
	if list := a.doc.Editor.ScriptSpeakers(); len(list) != 2 || list[1].ID != "speaker" ||
		!tt.Focused(speakerMessage("scriptSpeakerNameForLanguage", map[string]any{"language": speakerLanguageLabel("zh")})) {
		t.Fatalf("new speaker must be inserted and focus its name: %+v, %v", list, tt.Texts())
	}
}

func TestSpeakerPortraitDiscoveryUsesStagePrecedence(t *testing.T) {
	base := t.TempDir()
	folders := []string{"portraits", "alternate"}
	for _, folder := range folders {
		if err := os.MkdirAll(filepath.Join(base, folder, "sub"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"portraits/guide.png", "alternate/guide.webp", "alternate/sub/new.png", "portraits/ignored.txt", "portraits/name.with.dot.jpg"} {
		if err := os.WriteFile(filepath.Join(base, filepath.FromSlash(path)), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := defaultStageConfig()
	cfg.Folders["portrait"] = folders
	choices, found := speakerPortraitFiles(base, cfg)
	var ids []string
	for _, choice := range choices {
		ids = append(ids, choice.id)
	}
	if !found || !reflect.DeepEqual(ids, []string{"guide", "name.with.dot.jpg", "sub/new"}) ||
		choices[0].file.path != filepath.Join(base, "portraits", "guide.png") {
		t.Fatalf("wrong portrait assets: found=%v, %+v", found, choices)
	}
	if got := speakerAvatarBounds(image.Rect(10, 20, 110, 220)); got != image.Rect(30, 36, 90, 96) {
		t.Fatalf("wrong portrait crop: %v", got)
	}
}

func TestSpeakerSettingsPortraitPickerWriteback(t *testing.T) {
	const source = "@speaker guide: zh=Pilot\n  .voice(soft) // keep this\n\nguide: hello"
	a, tt := openTestLab(t, source, 1350)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("speakers", "")
	tt.Frame()
	clickSpeakerSetting(t, tt, "Pilot")
	portraitLabel := tr("scriptSpeakerUnsetPortrait")
	picker, hasPicker := tt.Find(portraitLabel)
	nameLabel := speakerMessage("scriptSpeakerNameForLanguage", map[string]any{"language": speakerLanguageLabel("zh")})
	name, hasName := tt.Find(nameLabel)
	right := name.X + name.W
	if edge := picker.X + picker.W; !hasPicker || !hasName || edge < right-.5 || edge > right+.5 {
		t.Fatalf("portrait dropdown right edge = %.1f, want %.1f", picker.X+picker.W, right)
	}
	clickSpeakerSetting(t, tt, portraitLabel)
	if !tt.HasText(tr("scriptSpeakerMissingPortraitFolder")) {
		t.Fatalf("the picker did not explain the missing portraits folder: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if !a.settingsPage.open || a.settingsPage.speakers.portraitOpen {
		t.Fatal("Escape should close the portrait picker and leave settings open")
	}
	folder := filepath.Join(filepath.Dir(a.doc.Path), "portraits")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "traveler.png"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	clickSpeakerSetting(t, tt, tr("scriptSpeakerUnsetPortrait"))
	clickSpeakerSetting(t, tt, "traveler")
	if got := a.doc.Editor.Text; !strings.Contains(got, "  .voice(soft) .portrait(traveler, left) // keep this\n") {
		t.Fatalf("picking a portrait should append a tag while keeping the comment: %q", got)
	}
	clickSpeakerSetting(t, tt, tr("scriptSpeakerPositionRight"))
	if got := a.doc.Editor.Text; !strings.Contains(got, ".portrait(traveler, right) // keep this") {
		t.Fatalf("choosing a position did not update the portrait: %q", got)
	}
}

func TestSpeakerSettingsSearchFindsPinyinAndGroups(t *testing.T) {
	const source = "@defaultLang: zh\n@speaker dawn: zh=\u8584\u660e | en=Twilight\n  .group(Dusk)\n@speaker guide: zh=Pilot\n\ndawn: hello"
	a, tt := openTestLab(t, source, 1350)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("speakers", "")
	tt.Frame()
	for _, query := range []string{"dawn", "twilight", "boming", "bm", "dusk"} {
		clickSpeakerSetting(t, tt, tr("scriptSpeakerSearch"))
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(query)
		if !tt.HasText("\u8584\u660e") || tt.HasText("Pilot") {
			t.Fatalf("search %q should find only the matching profile: %v", query, tt.Texts())
		}
	}
}

func TestSpeakerSettingsDeleteDialogOptions(t *testing.T) {
	const source = "@speaker guide: zh=Pilot\n@speaker friend: zh=Buddy\n\nguide: hello\nPilot: welcome"
	for _, reassign := range []bool{false, true} {
		name := "keep source prefixes"
		if reassign {
			name = "reassign source prefixes"
		}
		t.Run(name, func(t *testing.T) {
			a, tt := openTestLab(t, source, 1350)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			a.openSettingsPage("speakers", "")
			tt.Frame()
			clickSpeakerSetting(t, tt, "Pilot")
			heading, ok := tt.AccessByRole(ui.RoleHeading, "Pilot")
			if !ok {
				t.Fatal("speaker detail did not open")
			}
			tt.Scroll(heading.Bounds.X+heading.Bounds.W/2, heading.Bounds.Y+heading.Bounds.H/2, 0, 650)
			clickSpeakerSetting(t, tt, tr("scriptSpeakerDelete"))
			if !tt.HasText(tr("scriptSpeakerRetainLines")) || !tt.HasText(tr("scriptSpeakerReassignLines")) {
				t.Fatalf("the deletion dialog should present both ways to handle dialogue: %v", tt.Texts())
			}
			want := "@speaker friend: zh=Buddy\n\nguide: hello\nPilot: welcome"
			if reassign {
				clickSpeakerSetting(t, tt, tr("scriptSpeakerSelectReplacement"))
				tt.Key(0, ui.KeyEscape)
				if a.menu.open || !a.settingsPage.speakers.dialog.open {
					t.Fatalf("Escape should close only the replacement menu (menu=%t dialog=%t)", a.menu.open, a.settingsPage.speakers.dialog.open)
				}
				clickSpeakerSetting(t, tt, tr("scriptSpeakerSelectReplacement"))
				clickSpeakerSetting(t, tt, "Buddy")
				want = "@speaker friend: zh=Buddy\n\nfriend: hello\nfriend: welcome"
			}
			clickSpeakerSetting(t, tt, tr("scriptSpeakerDeleteConfirm"))
			if got := a.doc.Editor.Text; got != want {
				t.Fatalf("deletion wrote %q, want %q", got, want)
			}
		})
	}
}

func TestSpeakerPortraitWheelStaysInPicker(t *testing.T) {
	a, tt := openTestLab(t, "@speaker guide: zh=Pilot\n\nguide: hello", 1350)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("speakers", "")
	tt.Frame()
	clickSpeakerSetting(t, tt, "Pilot")
	clickSpeakerSetting(t, tt, tr("scriptSpeakerUnsetPortrait"))
	s := &a.settingsPage.speakers
	s.portraitFolder = true
	for i := range 36 {
		s.portraitChoices = append(s.portraitChoices, speakerPortraitChoice{id: "portrait-" + strconv.Itoa(i)})
	}
	tt.Frame()
	tile, ok := tt.Find("portrait-0")
	if !ok || s.portraitScroll.limit <= 0 {
		t.Fatal("test needs a visible tile in an overflowing picker")
	}
	settingsOffset := a.settingsPage.scroll.viewport.Value
	tt.Wheel(tile.X+tile.W/2, tile.Y+tile.H/2, 0, 100000)
	if s.portraitScroll.viewport.Value != s.portraitScroll.limit || a.settingsPage.scroll.viewport.Value != settingsOffset {
		t.Fatal("wheel did not reach the bottom of the picker independently")
	}
	tt.Key(0, ui.KeyEscape)
	if s.portraitOpen || !a.settingsPage.open || a.settingsPage.child == 0 {
		t.Fatal("Escape should close the portrait picker and keep the detail page")
	}
}

func TestSpeakerDetailsLanguagePickerAndOptionalID(t *testing.T) {
	const source = "@defaultLang: zh\n@speaker pilot: zh='领航员' | en=Pilot\n\npilot: 你好"
	a, tt := openTestLab(t, source, 980)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("speakers", "")
	tt.Frame()
	clickSpeakerSetting(t, tt, "领航员")
	locale := speakerLanguageLabel("zh")
	menuLabel := tr("scriptSpeakerNameLanguage") + " · " + locale
	language, hasLanguage := tt.Find(menuLabel)
	id, hasID := tt.AccessByRole(ui.RoleTextField, tr("scriptSpeakerID"))
	if !hasLanguage || !hasID || id.Bounds.Y <= language.Y ||
		!tt.HasText("zh · "+tr("scriptSpeakerSimplifiedChinese")) || !tt.HasText(tr("scriptSpeakerIDOptional")) {
		t.Fatalf("wrong order or labels in speaker details: %v", tt.Texts())
	}
	clickSpeakerSetting(t, tt, menuLabel)
	for _, item := range a.menu.entries {
		if item.label == speakerLanguageLabel("en") && !item.disabled {
			t.Fatal("picker can overwrite an existing display name")
		}
	}
	clickSpeakerSetting(t, tt, speakerLanguageLabel("ja"))
	const retagged = "@defaultLang: zh\n@speaker pilot: ja='领航员' | en=Pilot\n\npilot: 你好"
	requireSource(t, a, retagged)
	if _, found := tt.Find(tr("scriptSpeakerNameLanguage") + " · " + speakerLanguageLabel("ja")); !found {
		t.Fatal("retagging did not replace the picker in the edited row")
	}

	clickSpeakerSetting(t, tt, tr("scriptSpeakerID"))
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Key(0, ui.KeyEnter)
	clickSpeakerSetting(t, tt, tr("scriptSpeakerRemoveID"))
	requireSource(t, a, "@defaultLang: zh\n@speaker: ja='领航员' | en=Pilot\n\n领航员: 你好")
	if !a.doc.Editor.Undo() {
		t.Fatal("clearing the ID and updating references should be undoable")
	}
	requireSource(t, a, retagged)
}
