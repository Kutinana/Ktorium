package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"ktorium/locales"
)

func TestPopupMenuFitsLongCommandAndShortcut(t *testing.T) {
	a, tt := openTestLab(t, ": text", 860)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	const label = "Show the current script in its containing folder"
	const shortcut = "Ctrl+Shift+O"
	anchor := ui.Rect{X: 810, Y: 240, W: 28, H: 28}
	a.openDropdown("test-long-command", anchor, []menuItem{{label: label, shortcut: shortcut, action: func() {}}})
	tt.Frame()
	if box := a.menu.box; box.W <= 300 || box.X+box.W > 860-menuMargin {
		t.Fatalf("menu did not make room for a long command inside the window: %+v", box)
	}
	if box, ok := tt.Find(shortcut); !ok || box.W == 0 || box.X+box.W > a.menu.box.X+a.menu.box.W-menuPadding {
		t.Fatalf("shortcut did not fit inside the widened menu: %+v", box)
	}

	a.menu.entries[0].label = strings.Repeat(label+" ", 10)
	tt.SetSize(400, 640)
	if box := a.menu.box; box.W != 400-2*menuMargin || box.X != menuMargin {
		t.Fatalf("long command pushed the menu past its narrow-window margins: %+v", box)
	}
}

func TestEnglishPreviewToolbarFitsSecondaryLanguageAtMinimumWidth(t *testing.T) {
	previous := locales.InterfaceChoice()
	t.Cleanup(func() { locales.SetInterfaceChoice(previous) })
	locales.SetInterfaceChoice("en")
	var pane previewPane
	tt := previewTester(&pane)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.SetSize(int(previewMinimum), 640)
	pane.apply(coreReply{OK: true, CurrentIndex: -1, Locale: "en", SecondaryLocale: new("zh-Hant"),
		Languages: []string{"en", "zh-Hant", "ja", "de"}})
	tt.Frame()
	main, secondary, close := pane.toolbar.main, pane.toolbar.secondary, pane.toolbar.close
	full := messages().PreviewSecondaryLanguage(previewLanguageName("zh-Hant"))
	if want := languageLabel(full, 0).box.W; !nearStage(secondary.label.box.W, want) {
		t.Fatalf("the secondary language label was truncated despite enough room: got %.1f px, want %.1f px for %q", secondary.label.box.W, want, full)
	}
	if main.hit.X+main.hit.W+previewLanguageGap > secondary.hit.X+.01 || !nearStage(secondary.hit.X+secondary.hit.W, pane.left+pane.columnWidth) {
		t.Fatalf("language controls lost their gap or column alignment: main=%+v secondary=%+v", main.hit, secondary.hit)
	}
	if got := pane.toolbarAction(close.hit.X+close.hit.W/2, close.hit.Y+close.hit.H/2); !got.changeSecondary || got.secondaryLocale != "" {
		t.Fatalf("secondary language close action = %+v", got)
	}
}

func TestEnglishStageControlsFitTranslatedLabels(t *testing.T) {
	previous := locales.InterfaceChoice()
	t.Cleanup(func() { locales.SetInterfaceChoice(previous) })
	a, tt, _ := stageLab(t)
	a.files.state.Settings.Language = "en"
	a.refreshLanguage()
	tt.SetTitleBar(ui.TitleBar{Right: 132, Height: 32})
	rect := func(label string) ui.Rect {
		t.Helper()
		box, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		return box
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	stageMode := messages().PreviewStageMode()
	mode := rect(stageMode)
	if want := newPreviewText(stageMode, interfaceFont(12, 16, 400), 0, 0, 0).box.W + 2*previewModePadding; mode.W+.01 < want || !nearStage(mode.X+mode.W, 1200-132) {
		t.Fatalf("stage mode control is too narrow or shifted: %+v (require at least %.1f px)", mode, want)
	}
	click(stageMode)
	if got := rect(stageMode); !a.stageMode || got != mode {
		t.Fatalf("switching to the stage moved the mode control: %+v, want %+v", got, mode)
	}
	click(messages().StageAssetFolders())
	var fieldX float32
	for i, folder := range stageFolders {
		label := tr(folder.label)
		box, field := rect(label), rect(messages().StageFolderField(label))
		want := newPreviewText(label, interfaceFont(13, 18, 400), 0, 0, 0).box.W
		if box.W+.01 < want || box.X+box.W > field.X {
			t.Fatalf("folder label %q did not fit alongside its field: %+v vs %+v", label, box, field)
		}
		if i == 0 {
			fieldX = field.X
		} else if !nearStage(field.X, fieldX) {
			t.Fatalf("folder field %q shifted to %.1f, want %.1f", label, field.X, fieldX)
		}
	}
	hint, panel := rect(messages().StageFolderListHint()), a.menu.box
	if hint.H <= 16 || hint.Y+hint.H > panel.Y+panel.H-folderPadding {
		t.Fatalf("the translated folder hint did not wrap inside the popup: %+v vs %+v", hint, panel)
	}
}
