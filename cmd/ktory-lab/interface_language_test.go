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
	"ktory-lab/locales"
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
		t.Fatal("unshipped language did not fall back to Chinese")
	}
	if got := locales.InterfaceLanguage("system", "en"); got != "en" {
		t.Fatalf("system preference resolved to %q", got)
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
	for language, want := range map[string]string{"ja-JP": "— 終 —", "en": "— The End —", "de": "— 完 —"} {
		if got := stageEndingTitle(language); got != want {
			t.Errorf("ending for %q = %q, want %q", language, got, want)
		}
	}
}
