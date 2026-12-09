package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

func TestScriptLanguageWritePreservesSourceAndUndo(t *testing.T) {
	const input = "\ufeff// keep this\r\n@DEFAULTLANG \t=  zh  // retain\r\n@tagCheck: off\r\n\r\n: words .unknown('text')\r\n=== Music ===\r\n\t@PrimaryLang = JA  // section note\r\n\t: lyrics\r\n"
	for _, tc := range []struct {
		name       string
		field      scriptLanguageField
		code, want string
		section    bool
	}{
		{"replace original", scriptOriginalLanguage, "fr", strings.Replace(input, "=  zh", "=  fr", 1), false},
		{"remove original but preserve comment", scriptOriginalLanguage, "", strings.Replace(input, "@DEFAULTLANG \t=  zh  // retain", "// retain", 1), false},
		{"insert primary in file header", scriptPrimaryLanguage, "ja", strings.Replace(input, "@tagCheck: off\r\n", "@tagCheck: off\r\n@primaryLang: ja\r\n", 1), false},
		{"disable secondary", scriptSecondaryLanguage, "off", strings.Replace(input, "@tagCheck: off\r\n", "@tagCheck: off\r\n@secondaryLang: off\r\n", 1), false},
		{"replace section primary", scriptPrimaryLanguage, "ko", strings.Replace(input, "= JA", "= ko", 1), true},
		{"inherit section primary", scriptPrimaryLanguage, "", strings.Replace(input, "\t@PrimaryLang = JA  // section note", "\t// section note", 1), true},
		{"override section original", scriptOriginalLanguage, "en", strings.Replace(input, "\t: lyrics", "\t@defaultLang: en\r\n\t: lyrics", 1), true},
		{"override section secondary", scriptSecondaryLanguage, "off", strings.Replace(input, "\t: lyrics", "\t@secondaryLang: off\r\n\t: lyrics", 1), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := ktory.NewEditor(input)
			model := readScriptLanguageModel(e, nil)
			scope := &model.file
			if tc.section {
				scope = &model.sections[0]
			}
			if !scope.write(e, tc.field, tc.code) || e.Text != tc.want {
				t.Fatalf("source = %q, want %q", e.Text, tc.want)
			}
			e.SetMode(ktory.ScriptMode)
			if !e.Undo() || e.Text != input || e.CanUndo() || !e.Redo() || e.Text != tc.want {
				t.Fatalf("language edit did not undo and redo as one source transaction: %q", e.Text)
			}
		})
	}
}

func TestScriptLanguageEditAndRestoreInheritedValues(t *testing.T) {
	const source = "// title\r\n@tagCheck: off\r\n: root\r\n=== Music ===\r\n\t: lyrics"
	e := ktory.NewEditor(source)
	model := readScriptLanguageModel(e, nil)
	if !model.file.write(e, scriptOriginalLanguage, "zh") || e.Text != "@defaultLang: zh\r\n"+source {
		t.Fatalf("new file language did not precede the existing heading: %q", e.Text)
	}
	for _, item := range []struct {
		field scriptLanguageField
		code  string
	}{
		{scriptOriginalLanguage, "en"}, {scriptPrimaryLanguage, "ko"}, {scriptSecondaryLanguage, "off"},
	} {
		before := e.Text
		model = readScriptLanguageModel(e, nil)
		if !model.sections[0].write(e, item.field, item.code) {
			t.Fatal("could not insert override")
		}
		model = readScriptLanguageModel(e, nil)
		if model.sections[0].value(item.field) != item.code || !model.sections[0].write(e, item.field, "") || e.Text != before {
			t.Fatalf("could not restore inheritance for %v: %q", item.field, e.Text)
		}
	}
}

func TestScriptLanguagePageWritesChineseAndShowsErrors(t *testing.T) {
	const source = ": words\r\n  @ja: translation"
	a, tt := openTestLab(t, source, 1150)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("languages", "")
	tt.Frame()
	clickLanguageSetting(t, tt, tr("scriptLanguageWriteChinese"))
	requireSource(t, a, "@defaultLang: zh\r\n"+source)
	if !a.doc.Dirty() {
		t.Fatal("the settings edit did not dirty the manuscript")
	}
	if data, err := os.ReadFile(a.doc.Path); err != nil || string(data) != source {
		t.Fatalf("the edit unexpectedly saved on disk: %q, %v", data, err)
	}
	clickLanguageSetting(t, tt, tr("chromeScript"))
	tt.Key(ui.Ctrl, ui.KeyZ)
	if a.doc.Editor.Text != source {
		t.Fatalf("undo left %q (paper focus=%v, CanUndo=%v, CanRedo=%v, active overlay=%v)", a.doc.Editor.Text,
			tt.Focused("剧本"), a.doc.Editor.CanUndo(), a.doc.Editor.CanRedo(), a.applicationOverlayOpen())
	}

	const broken = "@defaultLang = \"wrong\" // keep this"
	e := a.doc.Editor
	e.SetMode(ktory.ScriptMode)
	e.SetCursor(positionAt(t, a, 0, ktory.RawField, 0), false)
	e.ReplaceWithinCell(0, len(": words"), broken, time.Time{})
	a.openSettingsPage("languages", "")
	tt.Frame()
	errLabel := scriptLanguageMessage("scriptSpeakerGoToLine", map[string]any{"line": 1})
	if !tt.HasText(errLabel) {
		t.Fatalf("invalid declaration has no error card: %v", tt.Texts())
	}
	a.writeScriptLanguage(0, scriptOriginalLanguage, "en")
	requireSource(t, a, broken+"\r\n  @ja: translation")
	clickLanguageSetting(t, tt, errLabel)
	if a.settingsPage.open || e.Cursor.Block != e.SourceLineID(0) {
		t.Fatalf("error action did not return to its source line: %+v", e.Cursor)
	}
	e.ReplaceWithinCell(0, len(broken), "@defaultLang = ko // keep this", time.Time{})
	a.openSettingsPage("languages", "")
	tt.Frame()
	if !tt.HasText(scriptLanguageLabel("ko")) || tt.HasText(errLabel) {
		t.Fatalf("language page did not update after direct manuscript edit: %v", tt.Texts())
	}
}

func TestScriptLanguageDropdownCustomCode(t *testing.T) {
	a, tt := openTestLab(t, ": words", 1100)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("languages", "")
	tt.Frame()
	clickLanguageSetting(t, tt, tr("scriptLanguagePrimary")+" · "+tr("scriptLanguageUnfixed"))
	clickLanguageSetting(t, tt, tr("scriptLanguageOther"))
	tt.Type("en--US")
	clickLanguageSetting(t, tt, tr("scriptLanguageChoose"))
	if !tt.HasText(tr("scriptLanguageInvalidCode")) {
		t.Fatalf("the custom-code dialog accepted invalid input: %v", tt.Texts())
	}
	requireSource(t, a, ": words")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("zh_tw")
	clickLanguageSetting(t, tt, tr("scriptLanguageChoose"))
	requireSource(t, a, "@primaryLang: zh-TW\n: words")
}

func TestScriptLanguageSectionDropdownAndJump(t *testing.T) {
	const source = "@defaultLang: zh\n: root\n=== Credits ===\n\t: credits"
	a, tt := openTestLab(t, source, 1100)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("languages", "")
	tt.Frame()
	if !tt.HasText(tr("scriptLanguageInherit")) {
		t.Fatal("section summary did not show inheritance")
	}
	clickLanguageSetting(t, tt, "Credits")
	label := tr("scriptLanguageOriginal") + " · "
	inherited := scriptLanguageMessage("scriptLanguageInherited", map[string]any{"language": "zh"})
	clickLanguageSetting(t, tt, label+inherited)
	clickLanguageSetting(t, tt, scriptLanguageLabel("en"))
	requireSource(t, a, "@defaultLang: zh\n: root\n=== Credits ===\n\t@defaultLang: en\n\t: credits")
	tt.Key(ui.Alt, ui.KeyLeft)
	if !tt.HasText(scriptLanguageMessage("settingsSectionOverrides", map[string]any{"count": 1})) || !tt.Focused("Credits") {
		t.Fatal("section summary did not count its override")
	}
	clickLanguageSetting(t, tt, "Credits")
	clickLanguageSetting(t, tt, label+scriptLanguageLabel("en"))
	clickLanguageSetting(t, tt, inherited)
	requireSource(t, a, source)
	tt.Key(ui.Alt, ui.KeyLeft)
	if !tt.Focused("Credits") || !tt.HasText(tr("scriptLanguageInherit")) {
		t.Fatal("back did not restore the section row")
	}
	clickLanguageSetting(t, tt, "Credits")
	clickLanguageSetting(t, tt, tr("settingsGoToSection"))
	if a.settingsPage.open || a.doc.Editor.Cursor.Block != a.doc.Editor.SourceLineID(2) {
		t.Fatalf("section name did not jump to its heading: %+v", a.doc.Editor.Cursor)
	}
}

func TestScriptLanguageTranslationNavigationAndProgress(t *testing.T) {
	const source = "@defaultLang: zh\n: first\n  @en: first translation\n: still missing\n=== Credits ===\n  @defaultLang: en\n  : credits"
	a, tt := openTestLab(t, source, 1100)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("languages", "")
	tt.Frame()
	progress := scriptLanguageMessage("scriptLanguageProgress", map[string]any{"translated": 1, "total": 2})
	if !tt.HasText(progress) {
		t.Fatalf("settings progress differs from the translation bar: %v", tt.Texts())
	}
	clickLanguageSetting(t, tt, tr("scriptLanguageTranslate"))
	e := a.doc.Editor
	if a.settingsPage.open || e.Mode != ktory.TranslationMode || e.Cursor.Block != e.SourceLineID(3) || e.Cursor.Field != ktory.TranslationField {
		t.Fatalf("Go Translate did not select the missing beat: %v %+v", e.Mode, e.Cursor)
	}
	if from, to := e.TranslationLanguages(); from != "" || to != "en" {
		t.Fatalf("Go Translate selected %s -> %s", from, to)
	}
	if translated, total := e.TranslationProgress(); translated != 1 || total != 2 {
		t.Fatalf("translation progress is %d / %d", translated, total)
	}
	a.openSettingsPage("languages", "")
	tt.Frame()
	heading, ok := tt.AccessByRole(ui.RoleHeading, messages().SettingsScriptLanguages())
	if !ok {
		t.Fatal("language inspector did not open")
	}
	tt.Scroll(heading.Bounds.X+heading.Bounds.W/2, heading.Bounds.Y+heading.Bounds.H/2, 0, 640)
	clickLanguageSetting(t, tt, tr("scriptLanguageAddTranslation"))
	clickLanguageSetting(t, tt, scriptLanguageLabel("ko"))
	if _, to := e.TranslationLanguages(); a.settingsPage.open || to != "ko" || e.Cursor.Block != e.SourceLineID(1) {
		t.Fatalf("Add Translation did not select the unstarted language: %q, %+v", to, e.Cursor)
	}
	requireSource(t, a, source)
}

func TestScriptLanguageDeletePromptAndUndo(t *testing.T) {
	const source = "@defaultLang: zh\n: words\n  @en: translation\n: next"
	a, tt := openTestLab(t, source, 1100)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("languages", "")
	tt.Frame()
	clickLanguageSetting(t, tt, tr("scriptLanguageDeleteTranslations"))
	detail := scriptLanguageMessage("scriptLanguageDeleteDetail", map[string]any{"language": "English", "count": 1})
	if a.files.confirm == nil || a.files.confirm.Detail != detail {
		t.Fatalf("delete prompt did not count removable English variants: %+v", a.files.confirm)
	}
	clickLanguageSetting(t, tt, tr("settingsCancel"))
	requireSource(t, a, source)
	clickLanguageSetting(t, tt, tr("scriptLanguageDeleteTranslations"))
	clickLanguageSetting(t, tt, tr("scriptLanguageDelete"))
	requireSource(t, a, "@defaultLang: zh\n: words\n: next")
	clickLanguageSetting(t, tt, tr("chromeScript"))
	tt.Key(ui.Ctrl, ui.KeyZ)
	requireSource(t, a, source)
}

func clickLanguageSetting(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("click %q: %v, visible text: %v", label, err, tt.Texts())
	}
}

func TestLegacyLocaleUsesOneMenuItemAndRestoresTranslationPreferences(t *testing.T) {
	const source = "@defaultLang: zh-TW\n@speaker a: zh_tw=甲 | en=A\na: 原文"
	a, _ := openTestLab(t, source, 1100)
	e := a.doc.Editor
	restoreTranslationPreferences(e, "zh_tw", "en")
	if from, to := e.TranslationLanguages(); from != "zh-TW" || to != "en" {
		t.Fatalf("restored translation pair = %s → %s", from, to)
	}
	for _, item := range a.translationMenu("target", true) {
		if item.label == previewLanguageLabel("zh-TW") {
			t.Fatal("the source locale appeared in the target menu")
		}
	}

	assertOneChecked := func(items []menuItem, label string) {
		t.Helper()
		count := 0
		for _, item := range items {
			if item.label == label {
				count++
				if !item.checked {
					t.Fatalf("item %q was not checked", label)
				}
			}
		}
		if count != 1 {
			t.Fatalf("found %d items for %q", count, label)
		}
	}
	restoreTranslationPreferences(e, "en", "zh_tw")
	assertOneChecked(a.translationMenu("target", true), previewLanguageLabel("zh-TW"))
	assertOneChecked(a.scriptLanguageMenu(0, scriptPrimaryLanguage, "zh_tw", ""), scriptLanguageLabel("zh-TW"))
	assertOneChecked(a.speakerLanguageOptions(new(speakerSettingsState), "zh_tw", []string{"zh-TW"}, e.Script.Languages, func(string) {}), speakerLanguageLabel("zh-TW"))
}
