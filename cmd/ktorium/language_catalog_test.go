package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"ktorium/internal/locale"
	"ktorium/locales"
)

func TestLanguagePickerDisplayNames(t *testing.T) {
	previous := locales.InterfaceChoice()
	t.Cleanup(func() { locales.SetInterfaceChoice(previous) })
	for _, uiTag := range locales.SupportedInterfaceLanguages() {
		locales.SetInterfaceChoice(uiTag)
		seen := map[string]string{}
		for _, tag := range []string{"zh", "zh-Hans", "zh-Hant", "zh-TW", "zh-HK", "zh-MO", "en", "en-US", "en-GB", "ja", "ko", "pt-BR", "pt-PT", "fr-CA"} {
			name := scriptLanguageName(tag)
			if name == "" || name == tr("scriptLanguageCustom") || slices.Contains(strings.Fields(name), tag) || seen[name] != "" {
				t.Errorf("%s: bad or ambiguous name %q for %s (also %s)", uiTag, name, tag, seen[name])
			}
			seen[name] = tag
		}
		if scriptLanguageName("zh_tw") != scriptLanguageName("zh-TW") {
			t.Fatal("legacy separators changed the name")
		}
		if slices.ContainsFunc(languageChoices(), func(choice languageChoice) bool { return locale.LegacyChinese(choice.code) }) {
			t.Fatal("language search suggests generic Chinese")
		}
	}
}

func TestLegacyChineseWarningAndMenus(t *testing.T) {
	const source = "// zh\n@defaultLang: ZH\n@speaker a: zh=名字 | ja=名前\na: hello\n  @zh: 你好\n#choice\n  * [Yes] [@zh: 好]"
	a, tt := openTestLab(t, source, 1080)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	e := a.doc.Editor
	hits := scanScriptProblems(e, "", a.stageConfig)
	if len(hits) != 1 || hits[0].level != problemWarning || e.SourceLineIndex(hits[0].lineID) != 1 ||
		hits[0].reason != messages().ProblemOccurrences(tr("problemLegacyChinese"), 4) {
		t.Fatalf("expected one warning at the first legacy language key: %+v", hits)
	}
	a.openSettingsPage("languages", "")
	tt.Frame()
	if !tt.HasText(tr("scriptLanguageChinese")) {
		t.Fatal("existing Chinese value should stay visible", tt.Texts())
	}
	for _, entries := range [][]menuItem{
		a.scriptLanguageMenu(0, scriptOriginalLanguage, "zh", ""),
		a.scriptLanguageMenu(1, scriptPrimaryLanguage, "", "zh"),
		a.scriptAddTranslationMenu(),
		a.translationMenu("translate-from", false),
		a.translationMenu("translate-to", true),
		a.speakerLanguageOptions(new(speakerSettingsState), "zh", []string{"zh"}, e.Script.Languages, func(string) {}),
	} {
		for _, item := range entries {
			if strings.Contains(item.label, tr("scriptLanguageChinese")) || item.label == "zh" {
				t.Fatalf("legacy option escaped into %q", item.label)
			}
		}
	}
	a.preview.apply(coreReply{OK: true, CurrentIndex: -1, Locale: "zh", Languages: []string{"ZH", "ja"}})
	if only, n := a.preview.secondaryChoices(); n != 1 || only != "ja" || !a.preview.showLanguages() {
		t.Fatalf("legacy preview offered %q, %d languages", only, n)
	}
	if speakerNameLanguage("zh") != "und" || resolveLanguageSearch("ZH") != "" {
		t.Fatal("legacy Chinese became a new language choice")
	}
	requireSource(t, a, source)
	a.writeScriptLanguage(0, scriptOriginalLanguage, "zh-Hant")
	if e.Script.Language != "zh-Hant" || !e.Undo() {
		t.Fatal("a warning must not prevent choosing an explicit script and undoing")
	}
	requireSource(t, a, source)
}

func TestLegacyChineseWarningIgnoresTextAndQualifiedTags(t *testing.T) {
	const source = "@defaultLang: zh-Hans\n@primaryLang: zh_tw\n@speaker zh: zh-HK=zh\nzh: @zh: quoted\n  @zh-Hant: 中文\n// @zh: comment\n#choice\n  * [@zh-MO: 好]"
	a, _ := openTestLab(t, source, 1100)
	if problems := scanScriptProblems(a.doc.Editor, "", a.stageConfig); len(problems) != 0 {
		t.Fatalf("unexpected language warning: %+v", problems)
	}
}
