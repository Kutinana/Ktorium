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
	full := messages().PreviewSecondaryLanguage(scriptLanguageName("zh-Hant"))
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
	if want := newPreviewText(stageMode, interfaceFont(modeLabelSize, 18, 400), 0, 0, 0).box.W + 2*modeButtonInset; mode.W+.01 < want || !nearStage(mode.X+mode.W, 1200-132) {
		t.Fatalf("stage mode control is too narrow or shifted: %+v (require at least %.1f px)", mode, want)
	}
	click(stageMode)
	if got := rect(stageMode); !a.stageMode || got != mode {
		t.Fatalf("switching to the stage moved the mode control: %+v, want %+v", got, mode)
	}
	a.openSettingsPage("assets", "")
	tt.Frame()
	switchLabel := messages().AssetsManageFolders()
	before := rect(switchLabel)
	click(switchLabel)
	if after := rect(switchLabel); !a.settingsPage.assetManaging || before != after {
		t.Fatalf("management changed the toolbar position: %+v vs %+v", before, after)
	}
	click(tr("assetsFolders"))
	rect(messages().AssetsAddFolder())
}

func TestPreviewAndEditorTitleRowsAlign(t *testing.T) {
	a, tt, _ := stageLab(t)
	tt.SetTitleBar(ui.TitleBar{Left: 72, Height: 32})
	for _, width := range []int{1457, 980} {
		tt.SetSize(width, 640)
		writing, ok := tt.Find(messages().ViewWriting())
		if !ok || writing.Y*2+writing.H != a.paper.viewportTop {
			t.Fatalf("writing control %+v is not centered above the manuscript at %g", writing, a.paper.viewportTop)
		}
		for _, label := range previewModeLabels() {
			button, ok := tt.Find(label)
			if !ok || button.Y != writing.Y || button.H != writing.H {
				t.Fatalf("%s control %+v does not align with writing %+v", label, button, writing)
			}
		}
		p := &a.preview
		if p.historyY != a.paper.viewportTop || !nearStage(p.title.box.Y+p.title.box.H/2, p.historyY/2) {
			t.Fatalf("title %+v, preview top %g, manuscript top %g", p.title.box, p.historyY, a.paper.viewportTop)
		}
	}
}

func TestEditorTitlebarKeepsSpaceAfterNativeWindowControls(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1600)
	t.Cleanup(a.closePreview)
	previous := locales.InterfaceChoice()
	t.Cleanup(func() { locales.SetInterfaceChoice(previous) })
	a.files.state.Settings.Language = "en"
	a.refreshLanguage()
	tt.Frame()
	label := messages().ViewWriting()
	before, ok := tt.Find(label)
	if !ok {
		t.Fatal("view switcher is missing")
	}
	const inset = 72
	tt.SetTitleBar(ui.TitleBar{Left: inset, Bottom: 30, Height: 32})
	tt.Frame()
	after, ok := tt.Find(label)
	name := a.menu.fileAnchor
	if !ok || after.X <= before.X || name.X < inset+12 || name.X+name.W > after.X {
		t.Fatalf("title bar did not clear the controls: filename=%+v, switcher=%+v (was %+v)", name, after, before)
	}
	tt.SetSize(1020, 640)
	tt.Frame()
	if compact, ok := tt.Find(label); !ok || compact.X < inset+12 {
		t.Fatalf("compact view switcher overlaps native controls: %+v", compact)
	}
}
