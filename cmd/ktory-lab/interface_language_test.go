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
	previousChoice, _ := chosenInterfaceLanguage.Load().(string)
	t.Cleanup(func() {
		locales.Catalog = previousCatalog
		chosenInterfaceLanguage.Store(previousChoice)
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
	if got := interfaceLanguage("system", "en"); got != "en" {
		t.Fatalf("system preference resolved to %q", got)
	}
}

func TestChineseInterfaceTextDoesNotIncrease(t *testing.T) {
	// Existing literals include manuscript syntax and older interface wording.
	// Matched in decoded literals, so an escape cannot sidestep the guard.
	debt := map[string]int{
		"core_client.go": 2, "core_process.go": 1,
		"editor_bars.go": 9, "file_ops.go": 37, "lab.go": 8, "layout.go": 2,
		"main.go": 4, "paper.go": 1, "paper_flow.go": 6, "paper_translation.go": 5,
		"preview_badge.go": 1, "preview_error.go": 4, "preview_pane.go": 6,
		"preview_session.go": 1, "preview_toolbar.go": 9, "search.go": 6,
		"stage_assets.go": 2, "stage_config.go": 4, "stage_draw.go": 2,
		"stage_logic.go": 15, "stage_panel.go": 15, "stage_view.go": 4,
		"translation_table.go": 6,
	}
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
		var lines []int
		ast.Inspect(file, func(node ast.Node) bool {
			literal, ok := node.(*ast.BasicLit)
			if ok && literal.Kind == token.STRING {
				value, _ := strconv.Unquote(literal.Value)
				if strings.ContainsFunc(value, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
					lines = append(lines, positions.Position(literal.Pos()).Line)
				}
			}
			return true
		})
		if count, limit := len(lines), debt[filepath.ToSlash(path)]; count > limit {
			t.Errorf("%s 有 %d 处中文字符串（现有上限 %d），行号 %v。界面文字放进 locales/zh-Hans.json，用生成的函数取。", path, count, limit, lines)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
