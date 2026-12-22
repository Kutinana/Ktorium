package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"unicode"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"ktorium/locales"
)

func TestInterfaceLanguageSelectionAndChineseFallback(t *testing.T) {
	catalog, err := i18n.NewCatalog(fstest.MapFS{
		"zh-Hans.json": &fstest.MapFile{Data: []byte(`{"settingsTitle":"设置","settingsSearch":"搜索设置"}`)},
		"en.json":      &fstest.MapFile{Data: []byte(`{"settingsTitle":"Settings"}`)},
	}, "zh-Hans")
	if err != nil {
		t.Fatal(err)
	}
	previousCatalog := locales.Catalog
	previousChoice := locales.InterfaceChoice()
	t.Cleanup(func() {
		locales.Catalog = previousCatalog
		locales.SetInterfaceChoice(previousChoice)
	})
	locales.Catalog = catalog
	a, tt := openTestLab(t, ": text", 900)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.files.state.Settings.Language = "zh-Hans"
	a.refreshLanguage()
	tt.Key(ui.Ctrl, ui.KeyComma)
	if !tt.HasText("设置") {
		t.Fatal("the setting title did not use Chinese")
	}
	a.files.state.Settings.Language = "en"
	a.programSettingsChanged()
	tt.Frame()
	if !tt.HasText("Settings") || !tt.Focused("搜索设置") {
		t.Fatal("changing the language did not update the open page with per-message fallback")
	}
	a.files.state.Settings.Language = "ja"
	a.programSettingsChanged()
	tt.Frame()
	if !tt.HasText("设置") {
		t.Fatal("language missing from the test catalog did not fall back to Chinese")
	}
	if got := locales.InterfaceLanguage("system", "en"); got != "en" {
		t.Fatalf("system preference resolved to %q", got)
	}
}

func TestInterfaceLanguageDropdownPersistsAndResets(t *testing.T) {
	previous := locales.InterfaceChoice()
	t.Cleanup(func() { locales.SetInterfaceChoice(previous) })
	a, tt := openTestLab(t, ": text", 1000)
	a.files.location = filepath.Join(t.TempDir(), "state.json")
	a.refreshLanguage()
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("general", "Language")
	tt.Frame()
	if !tt.HasText(messages().SettingsLanguageSection()) {
		t.Fatal("General did not show a heading for the interface language")
	}

	options := []struct{ language, key string }{
		{"system", "settingsSystem"},
		{"zh-Hans", "settingsLanguageSimplifiedChinese"},
		{"en", "settingsLanguageEnglish"},
		{"ja", "settingsLanguageJapanese"},
	}
	for i, option := range options[1:] {
		clickLanguageSetting(t, tt, tr("settingsLanguage")+" · "+tr(options[i].key))
		if !a.menu.open || a.menu.id != "setting-choice-Language" || len(a.menu.entries) != len(options) {
			t.Fatalf("language menu did not open with four options: %+v", a.menu.entries)
		}
		for j, entry := range a.menu.entries {
			if entry.label != tr(options[j].key) || entry.checked != (i == j) {
				t.Fatalf("language menu option %d = %q (checked %t)", j, entry.label, entry.checked)
			}
		}
		clickLanguageSetting(t, tt, tr(option.key))
		if a.menu.open || !a.settingsPage.open || currentInterfaceLanguage() != option.language {
			t.Fatalf("choosing %s did not apply it immediately in General", option.language)
		}
		state, err := loadFileState(a.files.location)
		if err != nil || state.Settings.Language != option.language {
			t.Fatalf("saved language = %q, want %q, error %v", state.Settings.Language, option.language, err)
		}
	}
	clickLanguageSetting(t, tt, messages().SettingsRestoreCategory())
	state, err := loadFileState(a.files.location)
	if err != nil || state.Settings.Language != "system" || locales.InterfaceChoice() != "system" {
		t.Fatalf("reset left active language %q and persisted language %q, error %v", locales.InterfaceChoice(), state.Settings.Language, err)
	}
}

func TestInterfaceLanguageFormatsStatusCount(t *testing.T) {
	previous := locales.InterfaceChoice()
	t.Cleanup(func() { locales.SetInterfaceChoice(previous) })
	for _, test := range []struct {
		language string
		count    int
		want     string
	}{
		{"en", 1, "1 character"},
		{"en", 1234, "1,234 characters"},
		{"ja", 1234, "1,234文字"},
		{"zh-Hans", 1234, "1,234 字"},
	} {
		locales.SetInterfaceChoice(test.language)
		if got := counted("statusWordCount", test.count); got != test.want {
			t.Errorf("%s count %d = %q, want %q", test.language, test.count, got, test.want)
		}
	}
}

func TestChineseInterfaceTextUsesCatalog(t *testing.T) {
	// Match decoded literals so escaped text is also checked.
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		positions := token.NewFileSet()
		file, err := parser.ParseFile(positions, path, nil, 0)
		if err != nil {
			return err
		}
		var stageTitles ast.Expr
		if path == "stage_draw.go" {
			for _, decl := range file.Decls {
				if g, ok := decl.(*ast.GenDecl); ok && g.Tok == token.VAR {
					for _, spec := range g.Specs {
						v := spec.(*ast.ValueSpec)
						if len(v.Names) == 1 && v.Names[0].Name == "stageEndingTitles" {
							// 舞台结尾字随剧本语言，不随界面语言。
							stageTitles = v.Values[0]
						}
					}
				}
			}
		}
		var lines []int
		ast.Inspect(file, func(node ast.Node) bool {
			if node != nil && node == stageTitles {
				return false
			}
			literal, ok := node.(*ast.BasicLit)
			if ok && literal.Kind == token.STRING {
				value, _ := strconv.Unquote(literal.Value)
				if strings.ContainsFunc(value, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
					lines = append(lines, positions.Position(literal.Pos()).Line)
				}
			}
			return true
		})
		if len(lines) > 0 {
			t.Errorf("%s 第 %v 行有中文字符串。界面文字放进 locales/zh-Hans.json，用生成的函数取。", path, lines)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestStageEndingTitleUsesScriptLanguage(t *testing.T) {
	previous := locales.InterfaceChoice()
	t.Cleanup(func() { locales.SetInterfaceChoice(previous) })
	a, tt := openTestLab(t, "@defaultLang: zh\n: text", 1120)
	a.files.state.Settings.Language = "en"
	a.refreshLanguage()
	tt.Frame()
	if got := stageEndingTitle(a.preview.scriptLanguage); got != "— 完 —" || currentInterfaceLanguage() != "en" {
		t.Fatalf("stage ending = %q for script %q and interface %q", got, a.preview.scriptLanguage, currentInterfaceLanguage())
	}
	for language, want := range map[string]string{"ja-JP": "— 終 —", "en": "— The End —", "de": "— The End —", "": "— The End —"} {
		if got := stageEndingTitle(language); got != want {
			t.Errorf("ending for %q = %q, want %q", language, got, want)
		}
	}
}

func TestRegionalInterfaceLanguagesFollowInstalledCatalogs(t *testing.T) {
	for tag, want := range map[string]string{
		"zh_TW": "zh-Hant", "zh-hk": "zh-Hant", "zh-Hant-TW": "zh-Hant",
		"zh_MO": "zh-Hant", "zh_CN": "zh-Hans", "zh": "zh-Hans",
		"ja_JP": "ja", "EN-gb": "en",
	} {
		if got := locales.MatchInterfaceLanguage(tag); got != want {
			t.Errorf("MatchInterfaceLanguage(%q) = %q, want %q", tag, got, want)
		}
	}

	previous := locales.Catalog
	t.Cleanup(func() { locales.Catalog = previous })
	for _, traditional := range []bool{false, true} {
		files := fstest.MapFS{
			"zh-Hans.json": &fstest.MapFile{Data: []byte(`{"settingsTitle":"设置"}`)},
			"en.json":      &fstest.MapFile{Data: []byte(`{"settingsTitle":"Settings"}`)},
		}
		want := "zh-Hans"
		if traditional {
			files["zh-Hant.json"] = &fstest.MapFile{Data: []byte(`{"settingsTitle":"設定"}`)}
			want = "zh-Hant"
		}
		catalog, err := i18n.NewCatalog(files, "zh-Hans")
		if err != nil {
			t.Fatal(err)
		}
		locales.Catalog = catalog
		if got := locales.InterfaceLanguage("system", "zh_TW"); got != want {
			t.Errorf("interface language with Traditional catalog %t = %q, want %q", traditional, got, want)
		}

		settings := programSettings{Language: "zh_HK"}
		settings.normalize()
		if !traditional {
			want = "system"
		}
		if settings.Language != want {
			t.Errorf("normalized preference = %q, want %q", settings.Language, want)
		}
	}
}

func TestTraditionalManuscriptFontsCarryNormalizedLocale(t *testing.T) {
	editorPaper := paper{settings: programSettings{PaperFont: "sans"}}
	for tag, want := range map[string]string{"zh_TW": "zh-TW", "zh-hk": "zh-HK", "zh-Hant-TW": "zh-Hant-TW", "zh_mo": "zh-MO"} {
		serif, sans := scriptFont(tag), editorPaper.manuscriptFont(tag)
		if serif.Lang != want || sans.Lang != want || !strings.HasPrefix(serif.Family, "Noto Serif TC,") ||
			!strings.HasPrefix(sans.Family, "Noto Sans TC,") {
			t.Errorf("%q selected serif %+v and sans %+v", tag, serif, sans)
		}
	}
	for _, tag := range []string{"zh_hans", "zh_CN", "zh_sg"} {
		if !strings.HasPrefix(scriptFont(tag).Family, "Noto Serif SC,") {
			t.Errorf("%q did not select the SC font stack", tag)
		}
	}
	if got := stageEndingTitle("ja_JP"); got != "— 終 —" {
		t.Errorf("Japanese stage ending = %q", got)
	}
	if untranslatedLocale("zh-Hant", "zh_TW") || !untranslatedLocale("zh-Hans", "zh_TW") {
		t.Error("preview did not distinguish a Traditional translation from baseline fallback")
	}
}
