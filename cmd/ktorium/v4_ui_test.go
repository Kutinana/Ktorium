package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

func TestTransferDecorationAndRawEditing(t *testing.T) {
	const source = ": 第一拍\n-> Watch\n=> Watch\n-> return\n-> end\n-> break\n=== Watch ===\n  : 第二拍"
	a, tt := openTestLab(t, source, 1120)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	want := []struct {
		kind  ktory.Kind
		label string
		raw   string
	}{
		{ktory.Jump, "Watch", "-> Watch"},
		{ktory.Call, "Watch", "=> Watch"},
		{ktory.Return, messages().PaperReturn(), "-> return"},
		{ktory.EndJump, messages().PaperEnd(), "-> end"},
		{ktory.Break, messages().PaperExitLoop(), "-> break"},
	}
	check := func(mode ktory.Mode) {
		t.Helper()
		for i, example := range want {
			field := ktory.StopField
			if mode == ktory.Performance {
				field = ktory.RawField
			}
			pos := positionAt(t, a, i+1, field, 0)
			row := a.paper.byID[pos.Block]
			if row.flow.kind != example.kind || row.texts[len(row.texts)-1].value != example.label {
				t.Fatalf("mode %d, kind %d: %+v", mode, example.kind, row.paperRowLayout)
			}
			if example.kind == ktory.Call && (row.flow.ink.fill != a.paper.palette.tags[ktory.Flow].fill ||
				row.flow.description != messages().PaperCallDescription("Watch")) {
				t.Fatal("call lacks its flow chip and return hint")
			}
			if mode == ktory.Performance {
				if marker := row.texts[0].value; marker != example.raw[:2] {
					t.Fatalf("symbol = %q, want %q", marker, example.raw[:2])
				}
				a.doc.Editor.SetCursor(pos, false)
				tt.Frame()
				if row.flow.kind != 0 || !row.raw || row.texts[0].value != example.raw {
					t.Fatalf("active row did not expose raw %q", example.raw)
				}
				place(t, a, tt, 0, ktory.BodyField, 0)
			}
		}
	}
	check(ktory.Writing)
	tt.Key(ui.Ctrl, ui.Key2)
	check(ktory.Performance)
	tt.Key(ui.Ctrl, ui.Key3)
	check(ktory.TranslationMode)
}

func TestTranslationPaperShowsEditableCellsAndMultilineEscape(t *testing.T) {
	const source = "@defaultLang: zh\n@speaker yue: zh=月岛 | ja=月島\nyue: 早晨\n  @ja: おはよう\n\n: '''\n  第一行\n  第二行\n  '''\n: 傍晚"
	a, tt := openTestLab(t, source, 1120)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.Key3)
	if a.doc.Editor.Mode != ktory.TranslationMode || !tt.Focused("剧本") {
		t.Fatal("translation did not preserve paper focus")
	}
	if card := a.paper.speakersFirst; card == nil || card.texts[len(card.texts)-1].value != "说话人名" {
		t.Fatal("speaker card was not laid out")
	}
	place(t, a, tt, 2, ktory.TranslationField, -1)
	tt.Key(0, ui.KeyF8)
	multiline, _ := a.doc.Editor.CursorBlock()
	if multiline.LineIndex != 5 || a.doc.Editor.Cursor.Field != ktory.StopField {
		t.Fatalf("F8 should reach missing multiline without entering a writable cell: %+v", multiline)
	}
	tt.Key(0, ui.KeyF8)
	block, ok := a.doc.Editor.CursorBlock()
	if !ok || block.LineIndex != 9 || !block.Untranslated || a.paper.byID[block.ID].untranslated.Value != 1 {
		t.Fatalf("second F8 did not reach missing translation: %+v", block)
	}
	tt.Type("夕暮れ")
	if !strings.HasSuffix(a.doc.Editor.Text, ": 傍晚\n  @ja: 夕暮れ") || a.paper.byID[block.ID].untranslated.Value != 0 {
		t.Fatalf("the translation was not written and marked complete: %q", a.doc.Editor.Text)
	}
	place(t, a, tt, 5, ktory.StopField, 0)
	row := a.paper.byID[multiline.ID]
	var hint paperText
	for _, text := range row.texts {
		if text.field == multilineHintField {
			hint = text
		}
	}
	if hint.layout == nil {
		t.Fatal("multiline translation did not expose an edit-in-performance link")
	}
	x, y := hint.x+4, a.paper.viewportTop+row.y-a.paper.scrollY()+hint.y+5
	tt.Move(x, y)
	if tt.Cursor() != ui.CursorPointer {
		t.Fatal("multiline hint did not use the hand cursor")
	}
	tt.ClickAt(x, y)
	block, _ = a.doc.Editor.CursorBlock()
	if a.doc.Editor.Mode != ktory.Performance || block.LineIndex != 5 {
		t.Fatalf("multiline link reached mode %d, line %d", a.doc.Editor.Mode, block.LineIndex+1)
	}
}

func TestTranslationLanguageBarAndSpeakerCardLayout(t *testing.T) {
	const source = "@defaultLang: zh\n@speaker yue: zh=月岛 | ja=月島\n@speaker hai: zh=海 | ja=海\n" +
		"@speaker shan: zh=山 | ja=山\nyue: 早晨\n  @ja: おはよう"
	a, tt := openTestLab(t, source, 1120)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.Key3)

	var right, top float32
	for i, value := range []string{messages().TranslationFrom(), messages().TranslationOriginal(), messages().TranslationTo(), "日本語"} {
		box, ok := tt.Find(value)
		if !ok || box.H != 28 {
			t.Fatalf("language control %q = %+v, found %t", value, box, ok)
		}
		if i == 0 {
			top = box.Y
		} else if abs(box.X-right-8) > .01 || box.Y != top {
			t.Fatalf("language control %q does not align with the preceding control: %+v", value, box)
		}
		right = box.X + box.W
	}
	if err := tt.Click("原文"); err != nil || len(a.menu.entries) == 0 ||
		a.menu.entries[0].label != "原文" || !a.menu.entries[0].checked {
		t.Fatalf("source menu did not offer Original first and selected: %v", err)
	}
	tt.Key(0, ui.KeyEscape)
	if err := tt.Click("日本語"); err != nil || !a.menu.open || a.menu.id != "translate-to" {
		t.Fatalf("target language dropdown did not open: %v", err)
	}

	first := a.paper.speakersFirst
	heading := first.texts[len(first.texts)-1]
	if heading.font.Size != 12 || heading.font.Weight != 600 || heading.font.Family != interfaceFontFamily() ||
		heading.color != a.paper.palette.speaker {
		t.Fatalf("speaker card heading style = %+v", heading)
	}
	id := positionAt(t, a, 2, ktory.TranslationField, 0).Block
	row := a.paper.byID[id]
	content := a.paper.width - 32
	for i, column := range row.texts {
		x := a.paper.left + 16 + float32(i)*content*.30
		wantSize := []float32{13, 15, 19}[i]
		wantColor := []ui.Color{a.paper.palette.speaker.Alpha(.60), a.paper.palette.speaker, a.paper.palette.text}[i]
		if abs(column.x-x) > .01 || column.font.Size != wantSize || column.color != wantColor {
			t.Fatalf("speaker card column %d = %+v", i, column)
		}
	}
	if len(row.texts) != 3 || row.height != 38 {
		t.Fatalf("speaker card row has %d columns and height %.1f", len(row.texts), row.height)
	}
}

func TestTranslationParagraphHintsBadgesAndNavigation(t *testing.T) {
	const source = "@defaultLang: ja\n: 日本語\n=== Lyrics ===\n  @defaultLang: EN\n  : English lyrics\n: 終わり\n  @zh-Hans: 结尾"
	a, tt := openTestLab(t, source, 1120)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.Key3)
	if err := tt.Click("原文"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("简体中文"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	first, lyrics, last := a.doc.Editor.SourceLineID(1), a.doc.Editor.SourceLineID(4), a.doc.Editor.SourceLineID(5)
	for id, name := range map[int]string{first: "日本語", lyrics: "English"} {
		row := a.paper.byID[id]
		badge := row.sourceBadge
		original := row.texts[0]
		line := original.lines[len(original.lines)-1].Rect
		if badge == nil || badge.label.value != name || badge.label.font.Size != 11 ||
			badge.label.color != a.paper.palette.speaker.Alpha(.60) ||
			abs(badge.bounds.X-original.x-line.X-line.W-6) > .01 ||
			abs(badge.bounds.W-badge.label.width-10) > .01 {
			t.Fatalf("fallback badge for %q = %+v", name, badge)
		}
	}
	row := a.paper.byID[lyrics]
	if len(row.texts) != 2 || row.texts[1].value != messages().TranslationSameAsOriginal("English") ||
		row.texts[1].font.Size != 12 || row.texts[1].color != a.paper.palette.speaker.Alpha(.60) ||
		row.missing || row.untranslated.Value != 0 {
		t.Fatalf("English lyrics exposed translation controls: %+v", row)
	}
	place(t, a, tt, 1, ktory.TranslationField, 0)
	tt.Key(0, ui.KeyF8)
	if got := a.doc.Editor.Cursor; got.Block != last || got.Field != ktory.TranslationField {
		t.Fatalf("F8 selected %v instead of skipping the original-English lyrics", got)
	}
	if _, ok := tt.Find("已译 0 / 2"); !ok {
		t.Fatal("translation count included the original-English lyrics")
	}
}

func TestFileNameDrawsBesideFileButton(t *testing.T) {
	a, tt := openTestLab(t, ": alpha", 860)
	button, ok := tt.Find("文件")
	if !ok {
		t.Fatal("file button was not laid out")
	}
	name, ok := tt.Find(a.fileName())
	want := button.X + button.W + button.X
	if !ok || name.X != want {
		t.Fatalf("filename begins at x=%v, want x=%v", name.X, want)
	}

	// Find reports the clickable box. Check that the text itself starts there.
	frame := tt.Image()
	left := int(name.X)
	painted := false
	for x := left; x < left+6; x++ {
		for y := int(name.Y); y < int(name.Y+name.H); y++ {
			if frame.RGBAAt(x, y) != frame.RGBAAt(1, y) {
				painted = true
			}
		}
	}
	if !painted {
		t.Fatal("filename text was not drawn at the left of its clickable box")
	}

	tt.ClickAt(name.X+4, name.Y+name.H/2)
	if !a.menu.open || a.menu.chrome != 0 {
		t.Fatal("clicking the filename did not open the file menu")
	}
}

func TestWindowZoomAndChromeVisibility(t *testing.T) {
	source := strings.Repeat(": 拍一\n", 12) + ": 锚点\n" + strings.Repeat(": 下一拍\n", 12)
	a, tt := openTestLab(t, source, 1120)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	place(t, a, tt, 12, ktory.BodyField, 0)
	screenCaret := func() float32 {
		caret, ok := a.paper.caret(a.doc.Editor.Cursor)
		if !ok {
			t.Fatal("anchor caret was not laid out")
		}
		return a.paper.viewportTop + caret.Y + caret.H/2
	}
	initial := screenCaret()
	for i := 0; i < 7; i++ {
		tt.Key(ui.Ctrl, ui.KeyEqual)
	}
	if a.zoomPercent != 150 || a.preview.zoom != 1.5 || abs(screenCaret()-initial) > 1 {
		t.Fatalf("zoom to 150%% = %d, preview %.2f, caret at %.2f (was %.2f)", a.zoomPercent, a.preview.zoom, screenCaret(), initial)
	}
	for i := 0; i < 9; i++ {
		tt.Key(ui.Ctrl, ui.KeyMinus)
	}
	if a.zoomPercent != 80 || abs(screenCaret()-initial) > 1 {
		t.Fatalf("zoom to 80%% = %d, caret at %.2f (was %.2f)", a.zoomPercent, screenCaret(), initial)
	}
	tt.Key(ui.Ctrl, ui.Key0)
	if a.zoomPercent != 100 || abs(screenCaret()-initial) > 1 {
		t.Fatalf("zoom reset = %d, caret at %.2f (was %.2f)", a.zoomPercent, screenCaret(), initial)
	}
	tt.Move(330, 300)
	tt.Type("字")
	if a.chrome.opacity.Value != 0 {
		t.Fatal("typing did not hide the chrome")
	}
	tt.Advance(2 * time.Second)
	tt.Frame()
	if a.chrome.opacity.Value != .35 {
		t.Fatalf("idle chrome = %v, want 35%%", a.chrome.opacity.Value)
	}
	tt.Move(65, 230)
	if a.chrome.opacity.Value != 1 {
		t.Fatal("moving near the chrome did not reveal it")
	}
	tt.Move(330, 300)
	a.hideChrome = false
	tt.Frame()
	if a.chrome.opacity.Value != 1 {
		t.Fatal("disabled hiding still faded the chrome")
	}
}

func TestNavigationOutlineAndDarkChrome(t *testing.T) {
	const source = ": 开头\n=== Watch ===\n  #.wait(1)\n  : 第二拍\n=== Empty ==="
	a, tt := openTestLab(t, source, 1120)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	for _, destination := range []struct {
		label string
		line  int
	}{{"Watch", 3}, {"Empty", 4}, {"开头", 0}} {
		a.showChromeMenu(chromeNavigation)
		tt.Frame()
		if err := tt.Click(destination.label); err != nil {
			t.Fatal(err)
		}
		block, _ := a.doc.Editor.CursorBlock()
		if block.LineIndex != destination.line {
			t.Fatalf("%s took the cursor to %d", destination.label, block.LineIndex)
		}
	}
	a.setAppearance(mygo.ThemeDark)
	tt.Frame()
	if !a.paper.palette.dark {
		t.Fatal("dark appearance did not reach manuscript")
	}
	a.setAppearance(mygo.ThemeLight)
	tt.Frame()
	if a.paper.palette.dark {
		t.Fatal("light appearance did not reach manuscript")
	}
}
