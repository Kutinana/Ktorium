package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

func TestV6WritingNameFieldPresentationAndCancellation(t *testing.T) {
	const source = ": 前一拍\n=== Watch ===\n  : 第一拍\n  : 第二拍"
	a, tt := openTestLab(t, source, 900)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	e := a.doc.Editor
	openName := func() {
		t.Helper()
		place(t, a, tt, 0, ktory.BodyField, -1)
		tt.Key(0, ui.KeyEnter)
		tt.Key(ui.Shift, ui.KeyTab)
		tt.Type("=")
		tt.Type("＝")
		requireSource(t, a, source)
		if a.doc.Dirty() {
			t.Fatal("partial prefix marked the file dirty")
		}
		tt.Type("=")
		row := a.paper.byID[e.Cursor.Block]
		if e.Cursor.Field != ktory.FlowNameField || a.client.InputScope() != ui.InputScopeDefault ||
			row.flowName.placeholder.value != "节名" || !row.section {
			t.Fatalf("new section name field: cursor %v, row %+v", e.Cursor, row.paperRowLayout)
		}
	}
	for _, invalid := range []struct{ name, message string }{
		{"中 文", "节名“中 文”无效：只能包含文字、数字、_ 和 -"},
		{"wAtCh", "已存在重名节"},
		{"Root", "root 不得用作节名"},
		{"end", "return、end、break 不得用作节名"},
	} {
		openName()
		tt.Type(invalid.name)
		tt.Key(0, ui.KeyEnter)
		row := a.paper.byID[e.Cursor.Block]
		if row.flowName.issue.value != invalid.message || row.flowName.issue.font.Size != 12 ||
			row.flowName.issue.color != errorInk(a.paper.palette.dark) || e.FlowRejected() == 0 {
			t.Fatalf("validation for %q: %+v", invalid.name, row.flowName.issue)
		}
		tt.Key(0, ui.KeyEscape)
		requireSource(t, a, source)
		if a.doc.Dirty() || e.Cursor.Field != ktory.SpeakerField {
			t.Fatal("escape did not restore the clean draft")
		}
	}

	for _, cancel := range []struct {
		name string
		run  func()
	}{
		{"outside", func() {
			pos := positionAt(t, a, 0, ktory.BodyField, 0)
			box, _ := a.paper.caret(pos)
			tt.ClickAt(box.X, box.Y+a.paper.viewportTop+box.H/2)
		}},
		{"save", func() { tt.Key(ui.Ctrl, ui.KeyS) }},
		{"switch", func() { tt.Key(ui.Ctrl, ui.Key4) }},
	} {
		t.Run(cancel.name, func(t *testing.T) {
			openName()
			tt.Type("LowerLadder")
			cancel.run()
			requireSource(t, a, source)
			if a.doc.Dirty() || e.Cursor.Field == ktory.FlowNameField || e.Undo() {
				t.Fatal("cancel left a name, dirty state, or undo entry")
			}
		})
	}
	tt.Key(ui.Ctrl, ui.Key1)
	place(t, a, tt, 2, ktory.BodyField, -1)
	tt.Key(0, ui.KeyEnter)
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Type("===")
	if a.files.toast.Text != "不可插入中间位置，请前往剧本末尾新建节。" || e.Cursor.Field != ktory.SpeakerField {
		t.Fatal("a middle insertion did not show the bottom notice and restore the draft")
	}
	lastBeat := manuscriptPosition(e, 3)
	lastBeat.Offset = len("第二拍")
	e.SetCursor(lastBeat, false)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Type("===")
	tt.Type("LowerLadder")
	tt.Key(0, ui.KeyEnter)
	requireSource(t, a, source+"\n\n=== LowerLadder ===")
	heading := positionAt(t, a, 5, ktory.StopField, 0)
	if rule := a.paper.sectionRules[heading.Block]; rule == nil || rule.lastEnd <= rule.start {
		t.Fatal("committing a section did not show its scope rule around the new draft")
	}
}

func TestV6InsertionPopupAndEditMenu(t *testing.T) {
	const source = ": 出发\n=== Watch ===\n  : 守望"
	a, tt := openTestLab(t, source, 940)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	e := a.doc.Editor
	place(t, a, tt, 0, ktory.BodyField, -1)
	tt.Key(0, ui.KeyEnter)
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Type("/")
	popup := &a.paper.popup
	if !popup.open || !popup.flow || len(popup.items) != 5 {
		t.Fatalf("slash insert popup: %+v", popup)
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyTab)
	row := a.paper.byID[e.Cursor.Block]
	if row.flowName.kind != ktory.FlowJump || row.flowName.placeholder.value != "目标节" || !popup.open {
		t.Fatalf("jump prompt and automatic popup: %+v, %+v", row.flowName, popup)
	}
	tt.Type("wAt")
	if len(popup.items) != 1 {
		t.Fatalf("jump candidates did not filter case-insensitively: %+v", popup.items)
	}
	tt.ClickAt(popup.box.X+18, a.paper.viewportTop+popup.box.Y+12)
	requireSource(t, a, ": 出发\n-> Watch\n=== Watch ===\n  : 守望")
	if e.Cursor.Field != ktory.SpeakerField {
		t.Fatal("mouse adoption didn't commit and produce a draft")
	}
	tt.Key(ui.Alt, ui.Key2)
	for i, entry := range a.menu.entries {
		if entry.label == "调用目标节" {
			if entry.detail != "=>" || a.menu.entries[i-5].label != "插入" {
				t.Fatalf("insert menu labels: %+v", a.menu.entries)
			}
			tt.ClickAt(a.menu.box.X+70, a.menu.box.Y+menuPadding+a.menu.tops[i]+menuRow/2-float32(a.menu.viewport.Value))
			row = a.paper.byID[e.Cursor.Block]
			if row.flowName.kind != ktory.FlowCall || row.flowName.placeholder.value != "目标节" {
				t.Fatalf("menu did not activate call name field: cursor %+v, field %+v, open %v", e.Cursor, row.flowName, a.menu.open)
			}
			return
		}
	}
	t.Fatal("Edit menu has no insert group")
}

func TestV6ScriptPaperWrapSyntaxLineNumbersAndFind(t *testing.T) {
	prose := strings.Repeat("走出门后又回头看了一眼。", 22)
	const tags = ".bg(a).playBgm(b).wait(1).choice.other"
	source := "// 页眉\n=== Watch ===\n  yue: " + prose + "\n    @en: hidden translation\n  #" + tags + "\n  => Watch"
	a, tt := openTestLab(t, source, 520)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.Key4)
	e := a.doc.Editor
	p := &a.paper
	if e.Mode != ktory.ScriptMode || a.chrome.nameVisible || p.width != manuscriptWidthFor(520, ktory.ScriptMode) ||
		len(p.rows) != len(e.Script.Lines) || len(p.sectionRules) != 0 || len(p.choices) != 0 {
		t.Fatalf("script paper at minimum width: mode %d, width %.1f, %d rows", e.Mode, p.width, len(p.rows))
	}
	for i, line := range e.Script.Lines {
		pos := positionAt(t, a, i, ktory.RawField, 0)
		row := p.byID[pos.Block]
		if len(row.texts) != 1 || row.texts[0].value != source[line.Start:line.End] || !row.raw ||
			row.lineNumber.font.Size != 12 || row.lineNumber.align != ui.End || row.lineNumber.x != p.left ||
			row.body-row.lineNumber.x-p.lineNumberWidth != 16 || row.lineNumber.color != p.palette.speaker.Alpha(.50) {
			t.Fatalf("raw source and line number %d: %+v", i+1, row.paperRowLayout)
		}
	}
	line := p.byID[positionAt(t, a, 2, ktory.RawField, 0).Block]
	run := line.texts[0]
	if run.font != sourceFont() || run.font.Size != 14 || run.font.LineHeight != 1.6 || len(run.wraps) < 2 {
		t.Fatalf("script typography and soft wraps: %+v, %+v", run.font, run.wraps)
	}
	indentCaret, _ := run.bound(2, ui.TextDownstream)
	for _, wrap := range run.wraps {
		box, _ := run.bound(wrap.at, ui.TextDownstream)
		hit, _ := run.position(line.id, ui.Point{X: box.X, Y: box.Y + box.H/2})
		if abs(indentCaret.X-box.X) > .1 || hit.Offset != wrap.at {
			t.Fatalf("wrapped caret lost its indentation or source byte offset: %+v, %+v", box, hit)
		}
	}
	a.preview.errorBar.set(coreError{Line: 4, Message: "试读测试"})
	tt.Frame()
	translation := p.byID[positionAt(t, a, 3, ktory.RawField, 0).Block]
	if translation.lineNumber.value != "4" || translation.lineNumber.color != errorInk(p.palette.dark) ||
		line.lineNumber.color == errorInk(p.palette.dark) {
		t.Fatal("the reported source row did not exclusively change its line number color")
	}
	tt.Key(ui.Ctrl, ui.KeyF)
	tt.Type("HIDDEN")
	if len(a.search.matches) != 1 {
		t.Fatalf("script find didn't include the raw translation: %+v", a.search.matches)
	}
	tt.Key(0, ui.KeyEscape)
	if e.Cursor.Block != translation.id || e.Cursor.Offset != len("    @en: ") {
		t.Fatalf("find did not land on the underlying raw source offset: %+v", e.Cursor)
	}
	tt.SetSize(1300, 640)
	tt.Key(ui.Ctrl, ui.KeyBackslash)
	if p.width != 880 || p.previewMarkerRect().X != p.left-30 {
		t.Fatalf("script maximum width or marker inset: %.1f, %+v", p.width, p.previewMarkerRect())
	}
}

func TestScriptWrapProbesDoNotRetainPreeditText(t *testing.T) {
	source := "=== Watch ===\n  : " + strings.Repeat("走出门后又回头看了一眼。", 22)
	a, tt := openTestLab(t, source, 520)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.Key4)
	place(t, a, tt, 1, ktory.RawField, -1)
	before := len(a.paper.layouts)
	for i := 1; i <= 8; i++ {
		tt.Compose(strings.Repeat("潮", i), i)
		if a.paper.composed == nil || len(a.paper.composed.wraps) == 0 {
			t.Fatal("expected a wrapped script preedit")
		}
	}
	if after := len(a.paper.layouts); after != before {
		t.Fatalf("wrap probes added %d temporary layouts to the manuscript cache", after-before)
	}
	requireSource(t, a, source)
}

func TestScriptSpanColors(t *testing.T) {
	const source = "// comment\n=== Watch ===\n  yue: 原文\n    @en: translation\n" +
		"  #.bg(cliff).bgPan(down, seconds=40).playBgm(b).wait(1).choice.other\n  -> return"
	lines := ktory.Parse(source).Lines
	for _, theme := range []struct {
		name    string
		dark    bool
		speaker string
		tags    [5]string
	}{
		{"light", false, "#A8492B", [5]string{"#3E7A3A", "#2F6496", "#93600F", "#7A4C9C", "#6E6259"}},
		{"dark", true, "#E79A78", [5]string{"#8FC287", "#86B2E3", "#E2B26A", "#C59BE3", "#BFB2A6"}},
	} {
		t.Run(theme.name, func(t *testing.T) {
			pal := colors(theme.dark)
			spans := make(map[string]ui.Span)
			for _, line := range lines {
				for _, span := range scriptSpans(source, line, pal) {
					spans[span.Text] = span
				}
			}
			check := func(text string, color ui.Color, weight int) {
				t.Helper()
				span, ok := spans[text]
				if span.Color == (ui.Color{}) {
					span.Color = pal.text
				}
				if !ok || span.Color != color || span.Weight != weight {
					t.Errorf("span %q: got %v weight %d (found %t), want %v weight %d", text, span.Color, span.Weight, ok, color, weight)
				}
			}
			flow, visual := ui.Hex(theme.tags[ktory.Flow]), ui.Hex(theme.tags[ktory.Visual])
			check("yue", ui.Hex(theme.speaker), 600)
			check(" 原文", pal.text, 0)
			check("translation", pal.text.Alpha(.66), 0)
			check("@en", pal.speaker.Alpha(.85), 0)
			check("Watch", flow, 600)
			check("return", flow, 600)
			check("===", flow.Alpha(.70), 0)
			check("->", flow.Alpha(.70), 0)
			check("#", pal.text.Alpha(.35), 0)
			check("(", pal.text.Alpha(.35), 0)
			check("=", pal.text.Alpha(.35), 0)
			check("// comment", pal.text.Alpha(.42), 0)
			for i, name := range []string{".bg", ".playBgm", ".wait", ".choice", ".other"} {
				check(name, ui.Hex(theme.tags[i]), 0)
			}
			check("cliff", visual.Alpha(.85), 0)
			check("seconds", visual.Alpha(.65), 0)
			check("40", visual.Alpha(.85), 0)
		})
	}
}

func TestV6ScriptSwitchPreviewAndIndentShortcuts(t *testing.T) {
	const source = ": 开头\n=== Watch ===\n  : 早晨\n    @en: morning\n    .voice(hello)\n  : 傍晚"
	a, tt := openTestLab(t, source, 1100)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	e := a.doc.Editor
	tt.Key(ui.Alt, ui.Key5)
	var scriptItem menuItem
	for _, item := range a.menu.entries {
		if item.label == "脚本" {
			scriptItem = item
			break
		}
	}
	if scriptItem.shortcut != a.shortcutText("view.script") || !scriptItem.radio {
		t.Fatal("display menu lacks its fourth view and shortcut")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Ctrl, ui.Key4)
	place(t, a, tt, 4, ktory.RawField, -1)
	request := coreRequestAt(e)
	if request.TargetLine != 3 || request.EntryBlock == nil || *request.EntryBlock != "Watch" {
		t.Fatalf("script preview didn't follow the parent beat: %+v", request)
	}
	tt.Key(ui.Ctrl, ui.Key1)
	block, _ := e.CursorBlock()
	if e.Mode != ktory.Writing || block.LineIndex != 2 {
		t.Fatalf("script attachment did not map to the writing beat: %+v", block)
	}
	tt.Key(ui.Ctrl, ui.Key2)
	tt.Key(ui.Ctrl, ui.Key3)
	tt.Key(ui.Ctrl, ui.Key4)
	block, _ = e.CursorBlock()
	if e.Mode != ktory.ScriptMode || block.LineIndex != 3 || e.Cursor.Field != ktory.RawField {
		t.Fatalf("the translation field did not map back to its physical line: %+v", block)
	}
	place(t, a, tt, 2, ktory.RawField, 0)
	tt.Key(ui.Ctrl, ui.KeyBracketRight)
	requireSource(t, a, strings.Replace(source, "  : 早晨\n    @en: morning\n    .voice(hello)",
		"    : 早晨\n      @en: morning\n      .voice(hello)", 1))
	tt.Key(ui.Ctrl, ui.KeyBracketLeft)
	requireSource(t, a, source)
	tt.Key(ui.Ctrl, ui.Key2)
	tt.Key(ui.Ctrl, ui.KeyZ)
	requireSource(t, a, source)
	tt.Key(ui.Ctrl, ui.Key4)
	tt.Key(ui.Ctrl, ui.KeyZ)
	if !strings.Contains(e.Text, "\n    : 早晨\n") {
		t.Fatal("script indent undo didn't stay scoped to the script view")
	}
}
