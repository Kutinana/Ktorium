package ktory

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNewBeatAfterSectionLanguageDeclarations(t *testing.T) {
	const source = "@defaultLang: ja\n=== English ===\n  @defaultLang: en\n\n  // fixed reading language\n  @primaryLang: en\n  : Old beat"
	for _, mode := range []Mode{Writing, Performance} {
		e := NewEditor(source)
		e.SetMode(mode)
		for _, block := range e.Blocks {
			if block.Kind == Section {
				field := StopField
				if mode == Performance {
					field = RawField
				}
				e.SetCursor(e.atEnd(Position{Block: block.ID, Field: field}), false)
				break
			}
		}
		key(e, Enter)
		block, _ := e.CursorBlock()
		if !block.Draft || block.Line.OriginalLocale != "en" {
			t.Fatalf("mode %d: draft has no English section language: %+v", mode, block)
		}
		e.SetCursor(Position{Block: block.ID, Field: BodyField}, false)
		e.Type("New beat", time.Time{})
		if !strings.HasPrefix(e.Text, "@defaultLang: ja\n=== English ===\n  @defaultLang: en\n\n  // fixed reading language\n  @primaryLang: en\n  ") ||
			e.Script.Lines[6].OriginalLocale != "en" || !e.Script.Lines[6].IsBeat() {
			t.Fatalf("mode %d: beat was not inserted after the declarations:\n%s", mode, e.Text)
		}
	}
}

func gotoField(t *testing.T, e *Editor, line int, field Field, offset int) {
	t.Helper()
	for _, block := range e.Blocks {
		if block.LineIndex == line && !block.Draft && !block.Rule {
			if _, ok := block.Cell(field); ok {
				e.SetCursor(Position{Block: block.ID, Field: field, Offset: offset}, false)
				return
			}
		}
	}
	t.Fatalf("no field %v on line %d", field, line)
}

func activeBlock(t *testing.T, e *Editor) Block {
	t.Helper()
	block, ok := e.block(e.Cursor.Block)
	if !ok {
		t.Fatalf("cursor %+v has no block", e.Cursor)
	}
	return block
}

func key(e *Editor, value Key) {
	e.Handle(KeyInput{Key: value})
}

func typed(e *Editor, text string) {
	e.Type(text, time.Time{})
}

func wantText(t *testing.T, e *Editor, want string) {
	t.Helper()
	if e.Text != want {
		t.Fatalf("source = %q, want %q", e.Text, want)
	}
}

func TestEnterOnBeat(t *testing.T) {
	const text = "a: 甲乙 .voice(聲)\r\n  @ja: 訳\r\n  .wait(1)\r\n#.next\r\nb: 終"
	tests := []struct {
		name       string
		offset     int
		draft      bool
		want       string
		afterInput string
	}{
		{"middle", len("甲"), false, "a: 甲 .voice(聲)\r\n  @ja: 訳\r\n  .wait(1)\r\n: 乙\r\n#.next\r\nb: 終", ""},
		{"end", len("甲乙"), true, text, "a: 甲乙 .voice(聲)\r\n  @ja: 訳\r\n  .wait(1)\r\n: 新\r\n#.next\r\nb: 終"},
		{"start", 0, true, text, ": 新\r\n" + text},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			e := NewEditor(text)
			gotoField(t, e, 0, BodyField, test.offset)
			key(e, Enter)
			wantText(t, e, test.want)
			if block := activeBlock(t, e); block.Draft != test.draft || e.Cursor.Field != SpeakerField {
				t.Fatalf("unexpected new beat %+v and cursor %+v", block, e.Cursor)
			}
			if test.draft {
				if e.Undo() {
					t.Fatal("empty draft entered undo history")
				}
				key(e, Enter)
				typed(e, "新")
				wantText(t, e, test.afterInput)
			}
			if !e.Undo() {
				t.Fatal("edit missing from undo history")
			}
			wantText(t, e, text)
		})
	}
}

func TestEditShorthandNarration(t *testing.T) {
	const head = "=== LowerLadder ===\r\n\t"
	const tail = " .wait(1)\r\n\t  @ja: 訳\r\n\t  .voice(x)"
	const before = head + "你好" + tail
	for _, mode := range []Mode{Writing, Performance} {
		for _, replacement := range []struct{ body, prefix string }{
			{"再见", ""}, {"这是: 台词", ": "}, {"这是：台词", ": "}, {"# 开头", ": "},
			{"* 开头", ": "}, {"+ 开头", ": "}, {"-> 开头", ": "}, {"=> 开头", ": "},
			{"=== 开头", ": "}, {". 开头", ": "}, {"[@ 开头", ": "}, {"@ 开头", ": "}, {"// 开头", ": "},
			{"defaultLang=zh", ": "},
		} {
			e := NewEditor(before)
			e.SetMode(mode)
			gotoField(t, e, 1, BodyField, 0)
			e.ReplaceWithinCell(0, len("你好"), replacement.body, time.Time{})
			wantText(t, e, head+replacement.prefix+replacement.body+tail)
			block := activeBlock(t, e)
			body, ok := block.Cell(BodyField)
			if !ok || body.Text != replacement.body || block.Kind != Narration || e.Cursor.Offset != len(body.Text) {
				t.Fatalf("mode %v, %q: body = %+v, cursor = %+v", mode, replacement.body, body, e.Cursor)
			}
			if !e.Undo() {
				t.Fatal("body edit missing from undo history")
			}
			wantText(t, e, before)
		}

		e := NewEditor(before)
		e.SetMode(mode)
		gotoField(t, e, 1, BodyField, 0)
		typed(e, "    ")
		wantText(t, e, before)
		gotoField(t, e, 1, SpeakerField, 0)
		key(e, Delete)
		wantText(t, e, before)
		typed(e, "id")
		wantText(t, e, head+"id: 你好"+tail)
		if line := activeBlock(t, e).Line; line.Kind != Dialogue || line.Speaker != "id" {
			t.Fatalf("speaker edit produced %+v", line)
		}
		if !e.Undo() {
			t.Fatal("speaker edit missing from undo history")
		}
		wantText(t, e, before)
	}
}

func TestSplitMergeAndClearShorthandNarration(t *testing.T) {
	const before = "=== Watch ===\n  甲#乙\n    @ja: 訳\n  丙"
	e := NewEditor(before)
	gotoField(t, e, 1, BodyField, len("甲"))
	key(e, Enter)
	wantText(t, e, "=== Watch ===\n  甲\n    @ja: 訳\n  : #乙\n  丙")
	if e.Cursor.Field != BodyField || e.Cursor.Offset != 0 || activeBlock(t, e).LineIndex != 3 {
		t.Fatalf("wrong split cursor: %+v", e.Cursor)
	}
	key(e, Backspace)
	key(e, Backspace)
	wantText(t, e, before)
	key(e, End)
	key(e, Delete)
	wantText(t, e, "=== Watch ===\n  甲#乙丙\n    @ja: 訳\n")

	e = NewEditor("甲\n乙 .wait(1)\n  @ja: 訳\n丙\n: 丁")
	gotoField(t, e, 0, BodyField, 0)
	anchor := e.Cursor
	gotoField(t, e, 3, BodyField, len("丙"))
	e.Anchor = anchor
	confirmWritingDeletion(t, e, Delete, 0, 4)
	wantText(t, e, ": 丁")
	if !e.Undo() {
		t.Fatal("cross-beat deletion missing from undo history")
	}
	wantText(t, e, "甲\n乙 .wait(1)\n  @ja: 訳\n丙\n: 丁")

	e = NewEditor("甲\n: 丁")
	gotoField(t, e, 0, BodyField, len("甲"))
	key(e, Backspace)
	wantText(t, e, ": \n: 丁")
	gotoField(t, e, 1, BodyField, 0)
	wantText(t, e, ": 丁")
}

func TestPerformanceEnterOnSection(t *testing.T) {
	for _, test := range []struct {
		name, source, indent string
		at                   int
	}{
		{"empty section", "=== LowerLadder ===", "  ", len("=== LowerLadder ===")},
		{"existing body", " === LowerLadder ===\r\n\r\n// 注释\r\n\t\t灯亮了。", "\t\t", len(" === LowerLadder ===")},
		{"middle of section header", "=== LowerLadder ===\n    灯亮了。", "    ", len("=== Lower")},
		{"ordinary raw row", "  #.wait(1)", "  ", len("  #.wait(1)")},
	} {
		t.Run(test.name, func(t *testing.T) {
			e := NewEditor(test.source)
			e.SetMode(Performance)
			gotoField(t, e, 0, RawField, test.at)
			key(e, Enter)
			eol := "\n"
			if strings.Contains(test.source, "\r\n") {
				eol = "\r\n"
			}
			if test.name == "empty section" || test.name == "existing body" {
				wantText(t, e, test.source)
				if draft := activeBlock(t, e); !draft.Draft || draft.LineIndex != 1 || draft.Line.Indent != indentColumns(test.indent) || e.Cursor.Field != SpeakerField {
					t.Fatalf("wrong section draft after Enter: %+v, cursor %+v", draft, e.Cursor)
				}
				if e.Undo() {
					t.Fatal("an empty section draft entered undo history")
				}
				key(e, Tab)
				typed(e, "脚步声近了。")
				wantText(t, e, test.source[:test.at]+eol+test.indent+"脚步声近了。"+test.source[test.at:])
				line := activeBlock(t, e).Line
				if !line.shorthandNarration() || line.SectionStart != 0 || line.Section != "LowerLadder" {
					t.Fatalf("new line outside section: %+v", line)
				}
				return
			}
			wantText(t, e, test.source[:test.at]+eol+test.indent+test.source[test.at:])
			cell, _ := activeBlock(t, e).Cell(e.Cursor.Field)
			if activeBlock(t, e).LineIndex != 1 || cell.Start+e.Cursor.Offset != test.at+len(eol+test.indent) {
				t.Fatalf("wrong position after Enter: %+v", e.Cursor)
			}
		})
	}
}

func TestDraftAndStops(t *testing.T) {
	const text = "\ufeffa: 字\n\n#.next\r\n=== Watch ===\n  -> End\n  : 続"
	for _, test := range []struct {
		name      string
		line      int
		shift     bool
		insertion string
		anchor    string
	}{
		{"after rhythm", 2, false, ": 新\r\n", "=== Watch ==="},
		{"before rhythm", 2, true, ": 新\n", "#.next"},
		{"after section", 3, false, "  : 新\n", "  -> End"},
	} {
		t.Run(test.name, func(t *testing.T) {
			e := NewEditor(text)
			gotoField(t, e, test.line, StopField, 0)
			typed(e, "ignored")
			e.Paste("ignored")
			key(e, Delete)
			key(e, Backspace)
			wantText(t, e, text)
			e.Handle(KeyInput{Key: Enter, Shift: test.shift})
			wantText(t, e, text)
			key(e, Enter)
			typed(e, "新")
			wantText(t, e, strings.Replace(text, test.anchor, test.insertion+test.anchor, 1))
		})
	}
	e := NewEditor("\ufeffa: 字\n\nb: 次")
	gotoField(t, e, 0, BodyField, 0)
	key(e, Enter)
	key(e, Left)
	wantText(t, e, "\ufeffa: 字\n\nb: 次")
	gotoField(t, e, 0, BodyField, 0)
	key(e, Enter)
	key(e, Tab)
	typed(e, "新")
	wantText(t, e, "\ufeff: 新\n\na: 字\n\nb: 次")
}

func TestSpeakerNavigationAndEditing(t *testing.T) {
	const declarations = "@speaker yue: zh=月岛 | ja=月島\n@speaker yuan: zh=远\n"
	const text = declarations + "yue： 你好\n: 旁白"
	e := NewEditor(text)
	gotoField(t, e, 2, BodyField, 0)
	key(e, Left)
	if e.Cursor.Field != SpeakerField || e.Cursor.Offset != len("yue") {
		t.Fatalf("enter speaker via left: %+v", e.Cursor)
	}
	key(e, Left)
	if e.Cursor.Offset != 0 {
		t.Fatalf("did not move across the atomic speaker: %+v", e.Cursor)
	}
	key(e, Right)
	key(e, Right)
	if e.Cursor.Field != BodyField || e.Cursor.Offset != 0 {
		t.Fatalf("right did not cross to body: %+v", e.Cursor)
	}
	e.Handle(KeyInput{Key: Tab, Shift: true})
	if e.Cursor.Field != SpeakerField || e.Candidate >= 0 {
		t.Fatalf("passing into speaker opened suggestions: %+v", e.Cursor)
	}
	typed(e, " y ")
	wantText(t, e, declarations+"y： 你好\n: 旁白")
	if !e.SpeakerTyping || len(e.Candidates) != 2 {
		t.Fatalf("expected typing and two candidates: %+v", e.Candidates)
	}
	key(e, Down)
	key(e, Tab)
	wantText(t, e, declarations+"yuan： 你好\n: 旁白")
	if e.Cursor.Field != BodyField || e.Cursor.Offset != 0 {
		t.Fatal("candidate did not place caret in body")
	}
	e.Undo()
	wantText(t, e, declarations+"y： 你好\n: 旁白")

	gotoField(t, e, 2, SpeakerField, 0)
	key(e, Delete)
	wantText(t, e, declarations+"： 你好\n: 旁白")
	gotoField(t, e, 3, SpeakerField, 0)
	typed(e, "月島：")
	wantText(t, e, declarations+"： 你好\nyue: 旁白")
	gotoField(t, e, 3, SpeakerField, 0)
	typed(e, "yu:")
	wantText(t, e, declarations+"： 你好\nyu: 旁白")
	gotoField(t, e, 3, SpeakerField, 0)
	typed(e, "月岛")
	key(e, Escape)
	key(e, Enter)
	wantText(t, e, declarations+"： 你好\nyue: 旁白")

	gotoField(t, e, 3, SpeakerField, 0)
	e.Handle(KeyInput{Key: Down, Alt: true})
	if len(e.Candidates) != 2 {
		t.Fatalf("alt+down candidates %+v", e.Candidates)
	}
	key(e, Escape)
	if e.Candidate != -1 {
		t.Fatal("Escape did not close the list")
	}
}

func TestBothMergeDirectionsAndBarriers(t *testing.T) {
	for _, test := range []struct {
		name    string
		source  string
		line    int
		want    string
		forward bool
	}{
		{"backwards", "a: 前\n: 后", 1, "a: 前后", false},
		{"forwards", "a: 前\n: 后", 0, "a: 前后", true},
		{"left annotations stay", "a: 前 .bg(x)\n  @ja: 前\n: 后", 2, "a: 前后 .bg(x)\n  @ja: 前\n", false},
		{"right tags move", "a: 前\n: 后 .voice(a)", 1, "a: 前后 .voice(a)", false},
		{"tags keep order", "a: 前 .bg(x)\n: 后 .voice(a)", 1, "a: 前后 .bg(x) .voice(a)\n", false},
		{"translations join", "a: 前\n  @ja: 前訳\n  @en: Before.\n\n: 后\n  @ja: 後訳\n  @en: After.\n\nb: 下", 4,
			"a: 前后\n  @ja: 前訳後訳\n  @en: Before. After.\n\nb: 下", false},
		{"translations join forward", "a: 前\n  @ja: 前訳\n: 后\n  @ja: 後訳", 0, "a: 前后\n  @ja: 前訳後訳\n", true},
		{"missing translation added", "a: 前 .bg(x)\n: 后\n  @en: After.\n", 1, "a: 前后 .bg(x)\n  @en: After.\n", false},
		{"crlf translations", "a: 前\r\n  @ja: 前訳\r\n: 后\r\n  @ja: 後訳\r\n  @en: After.\r\n", 2,
			"a: 前后\r\n  @ja: 前訳後訳\r\n  @en: After.\r\n", false},
		{"right attachment protects", "a: 前\n: 后\n  .portrait(x)", 1, "a: 前\n: 后\n  .portrait(x)", false},
		{"speaker protects forward", "a: 前\nb: 后", 0, "a: 前\nb: 后", true},
		{"command", "a: 前\n#.next\n: 后", 2, "a: 前\n#.next\n: 后", false},
		{"jump", "a: 前\n-> End\n: 后", 0, "a: 前\n-> End\n: 后", true},
		{"section", "a: 前\n=== Part ===\n: 后", 2, "a: 前\n=== Part ===\n: 后", false},
		{"option separator", "#choice\n  * [@zh: \"A\"]\n    a: 前\n  * [@zh: \"B\"]\n    : 后", 2, "#choice\n  * [@zh: \"A\"]\n    a: 前\n  * [@zh: \"B\"]\n    : 后", true},
		{"first speaker start", ": 后", 0, ": 后", false},
		{"last body end", "a: 前", 0, "a: 前", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			e := NewEditor(test.source)
			if test.forward {
				gotoField(t, e, test.line, BodyField, len("前"))
				key(e, Delete)
			} else {
				gotoField(t, e, test.line, SpeakerField, 0)
				key(e, Backspace)
			}
			wantText(t, e, test.want)
			if e.Text != test.source {
				if e.Cursor.Field != BodyField || e.Cursor.Offset != len("前") {
					t.Fatalf("no caret at seam: %+v", e.Cursor)
				}
				if !e.Undo() {
					t.Fatal("merge missing undo step")
				}
				wantText(t, e, test.source)
			}
		})
	}
	e := NewEditor(": 前\n")
	gotoField(t, e, 0, BodyField, len("前"))
	key(e, Enter)
	key(e, Backspace)
	key(e, Backspace)
	wantText(t, e, ": 前\n")
	if e.Cursor.Field != BodyField || e.Cursor.Offset != len("前") {
		t.Fatalf("draft did not return to previous body: %+v", e.Cursor)
	}
}

func TestLeaveErasedBeat(t *testing.T) {
	for _, test := range []struct{ a, b string }{
		{": 甲\n: 乙", ": 乙"},
		{": 甲\n  @ja: 訳\n: 乙", ": \n  @ja: 訳\n: 乙"},
		{": 甲 .voice(x)\n: 乙", ":  .voice(x)\n: 乙"},
	} {
		e := NewEditor(test.a)
		gotoField(t, e, 0, BodyField, 0)
		key(e, Delete)
		key(e, Down)
		wantText(t, e, test.b)
		if !e.Undo() {
			t.Fatal("deletion missing undo step")
		}
		wantText(t, e, test.a)
	}
}

func TestChoiceBranchAndDefaultLanguage(t *testing.T) {
	const text = "@defaultLang: ja\n#choice\n  * [@zh: \"甲\"]\n    [@ja: \"一\"]\n    : 前後\n  + [@ja: \"二\"]\n    : 次\n=== Out ===\n: 終"
	e := NewEditor(text)
	gotoField(t, e, 2, OptionField, 0)
	key(e, Backspace)
	wantText(t, e, text)
	typed(e, "新")
	wantText(t, e, strings.Replace(text, "\"一\"", "\"新一\"", 1))
	key(e, End)
	key(e, Enter)
	if block := activeBlock(t, e); !block.Draft || block.LineIndex != 4 || block.Depth != 1 {
		t.Fatalf("wrong branch beginning: %+v", block)
	}
	key(e, Tab)
	typed(e, "入")
	wantText(t, e, strings.Replace(strings.Replace(text, "\"一\"", "\"新一\"", 1), "    : 前後", "    : 入\n    : 前後", 1))

	for _, command := range []KeyInput{{Key: Enter}, {Key: Tab, Shift: true}} {
		e = NewEditor(text)
		gotoField(t, e, 6, BodyField, len("次"))
		key(e, Enter)
		if command.Shift {
			e.Handle(command)
		}
		e.Handle(command)
		block := activeBlock(t, e)
		if !block.Draft || block.Depth != 0 || block.LineIndex != 7 {
			t.Fatalf("did not exit choice: %+v", block)
		}
		key(e, Tab)
		typed(e, "外")
		wantText(t, e, strings.Replace(text, "=== Out", ": 外\n=== Out", 1))
	}
	e = NewEditor(text)
	gotoField(t, e, 4, BodyField, len("前"))
	key(e, Enter)
	wantText(t, e, strings.Replace(text, "    : 前後", "    : 前\n    : 後", 1))
}

func TestCompositionAndPerformanceRawEditing(t *testing.T) {
	const text = "// Header\r\n: 台詞 .voice(x)\r\n  @ja: 文\r\n  -> End\r\n"
	e := NewEditor(text)
	for _, command := range []Key{Enter, Tab, Backspace, Delete, Escape, Up, Down, Left, Right} {
		position := e.Cursor
		if e.Handle(KeyInput{Key: command, Composing: true}) || e.Cursor != position {
			t.Fatalf("composition command %v reached editor", command)
		}
	}
	e.SetMode(Performance)
	gotoField(t, e, 3, RawField, len("  -> End"))
	key(e, Enter)
	typed(e, " : text")
	want := strings.Replace(text, "  -> End\r\n", "  -> End\r\n   : text\r\n", 1)
	wantText(t, e, want)
	e.SetMode(Writing)
	e.SetMode(Performance)
	wantText(t, e, want)
	gotoField(t, e, 1, BodyField, len("台詞"))
	key(e, Right)
	if e.Cursor.Field != TagField {
		t.Fatalf("Right did not enter inline tags: %+v", e.Cursor)
	}
}

func TestTypingHistoryGroupsByTimeAndField(t *testing.T) {
	e := NewEditor(": ")
	then := time.Unix(1, 0)
	e.Type("甲", then)
	e.Type("乙", then.Add(499*time.Millisecond))
	e.Type("丙", then.Add(999*time.Millisecond))
	e.Undo()
	wantText(t, e, ": 甲乙")
	e.Undo()
	wantText(t, e, ": ")
	e.Redo()
	wantText(t, e, ": 甲乙")
	e.Redo()
	wantText(t, e, ": 甲乙丙")
}

func TestOptionEscapePairIsAtomic(t *testing.T) {
	e := NewEditor("#choice\n  * [@zh: \"甲\"]\n    [@ja: \"一\"]")
	gotoField(t, e, 1, OptionField, 0)
	typed(e, "\"\\")
	wantText(t, e, "#choice\n  * [@zh: \"\\\"\\\\甲\"]\n    [@ja: \"一\"]")
	key(e, Left)
	key(e, Delete)
	wantText(t, e, "#choice\n  * [@zh: \"\\\"甲\"]\n    [@ja: \"一\"]")
	key(e, Backspace)
	wantText(t, e, "#choice\n  * [@zh: \"甲\"]\n    [@ja: \"一\"]")
}

func TestSplitPreservesBlankSpacingAndMergeRemovesTheNewGap(t *testing.T) {
	const text = "a: 甲乙\r\n\r\n: 丙"
	e := NewEditor(text)
	gotoField(t, e, 0, BodyField, len("甲"))
	key(e, Enter)
	wantText(t, e, "a: 甲\r\n\r\n: 乙\r\n\r\n: 丙")
	key(e, Backspace)
	wantText(t, e, text)
}

func TestWordCountUsesDefaultOptionLanguage(t *testing.T) {
	e := NewEditor("@defaultLang: ja\n#choice\n* [@en: \"A long option\"]\n  [@ja: \"はい\"]\n  : あのね")
	if got := e.WordCount(); got != 5 {
		t.Fatalf("word count = %d, want 5", got)
	}
	gotoField(t, e, 2, OptionField, 0)
}

func TestReplaceSelectionKeepsActiveBeatAndPartialSpeaker(t *testing.T) {
	e := NewEditor(": 前\n: 后")
	e.ReplaceWithinCell(0, len("前"), "替", time.Time{})
	wantText(t, e, ": 替\n: 后")
	e.Undo()
	wantText(t, e, ": 前\n: 后")

	e = NewEditor(": 内容")
	gotoField(t, e, 0, SpeakerField, 0)
	typed(e, "abcd")
	e.ReplaceWithinCell(1, 2, "X", time.Time{})
	wantText(t, e, "aXcd: 内容")
}

func TestDraftBeforeBOMKeepsExistingBeatIdentity(t *testing.T) {
	e := NewEditor("\ufeffa: 字")
	first := e.Cursor.Block
	key(e, Enter)
	key(e, Tab)
	typed(e, "新")
	wantText(t, e, "\ufeff: 新\na: 字")
	if old, ok := e.block(first); !ok || old.LineIndex != 1 {
		t.Fatalf("old beat did not keep its identity: %+v", old)
	}
}

func TestUnsafeDeletionMovesCaretWithoutReclassifyingVisibleText(t *testing.T) {
	e := NewEditor(": .bg(x)z")
	gotoField(t, e, 0, BodyField, len(".bg(x)z"))
	key(e, Backspace)
	wantText(t, e, ": .bg(x)z")
	if e.Cursor.Offset != len(".bg(x)") {
		t.Fatalf("rejected body deletion left caret at %d", e.Cursor.Offset)
	}
	e = NewEditor(": 内容")
	gotoField(t, e, 0, SpeakerField, 0)
	typed(e, "x#who")
	gotoField(t, e, 0, SpeakerField, 1)
	key(e, Backspace)
	wantText(t, e, "x#who: 内容")
	if e.Cursor.Offset != 0 {
		t.Fatalf("rejected speaker deletion left caret at %d", e.Cursor.Offset)
	}
}

func TestOrphanOptionsStillProtectNonDefaultLanguage(t *testing.T) {
	const raw = "@defaultLang: zh\n* [@ja: \"保持\"]\n+ [@ja: \"保持\"]\n  [@zh: \"可改\"]"
	e := NewEditor(raw)
	gotoField(t, e, 1, StopField, 0)
	typed(e, "ignored")
	key(e, Delete)
	wantText(t, e, raw)
	gotoField(t, e, 2, OptionField, 0)
	typed(e, "新")
	wantText(t, e, "@defaultLang: zh\n* [@ja: \"保持\"]\n+ [@ja: \"保持\"]\n  [@zh: \"新可改\"]")
}

func TestWritingOptionKeepsTrailingTagsProtected(t *testing.T) {
	const source = "#choice\n  * [@zh: \"甲\"] .voice(sound)\n    [@ja: \"一番\"]"
	e := NewEditor(source)
	gotoField(t, e, 1, OptionField, 0)
	key(e, Delete)
	key(e, Delete)
	typed(e, "乙")
	wantText(t, e, "#choice\n  * [@zh: \"乙\"] .voice(sound)\n    [@ja: \"一番\"]")
}

func TestNestedChoiceExitsOneIndentLevel(t *testing.T) {
	const raw = "#choice\n  * [@zh: \"外一\"]\n    : 外拍\n    #choice\n      * [@zh: \"内一\"]\n        : 一二\n      + [@zh: \"内二\"]\n        : 三\n  + [@zh: \"外二\"]\n    : 四\n=== End ==="
	e := NewEditor(raw)
	rules := map[int]int{}
	for _, block := range e.Blocks {
		if block.Rule {
			rules[block.Depth]++
		}
	}
	if rules[1] != 3 || rules[2] != 3 {
		t.Fatalf("unexpected choice rules by depth: %+v", rules)
	}

	gotoField(t, e, 5, BodyField, len("一"))
	key(e, Enter)
	wantText(t, e, strings.Replace(raw, "        : 一二", "        : 一\n        : 二", 1))
	e.Undo()
	gotoField(t, e, 7, BodyField, len("三"))
	key(e, Enter)
	key(e, Enter)
	block := activeBlock(t, e)
	if !block.Draft || block.Depth != 1 || block.LineIndex != 8 {
		t.Fatalf("draft exited the wrong choice depth: %+v", block)
	}
	key(e, Tab)
	typed(e, "内组后")
	wantText(t, e, strings.Replace(raw, "  + [@zh: \"外二\"]", "    : 内组后\n  + [@zh: \"外二\"]", 1))
}

func TestSectionOwnershipUsesDeclarationIndent(t *testing.T) {
	const source = "  === Watch ===\n \t: inside\n\n// ignored by Core\n   : still inside\n  : root\n    : also root\n=== Empty ===\n: root again"
	e := NewEditor(source)
	want := []int{0, 0, -1, -1, 0, -1, -1, 7, -1}
	for i, line := range e.Script.Lines {
		if line.SectionStart != want[i] {
			t.Errorf("line %d belongs to section at %d, want %d", i+1, line.SectionStart, want[i])
		}
	}
	for _, mode := range []Mode{Writing, Performance} {
		e.SetMode(mode)
		for _, block := range e.Blocks {
			if block.Line.SectionStart != want[block.LineIndex] {
				t.Errorf("mode %d, block on line %d has wrong section %+v", mode, block.LineIndex+1, block.Line)
			}
		}
	}
	e.SetMode(Writing)
	gotoField(t, e, 7, StopField, 0)
	key(e, Enter)
	if draft := activeBlock(t, e); !draft.Draft || draft.Line.Section != "Empty" || draft.Line.Indent != 2 {
		t.Fatalf("empty section draft has wrong ownership or indent: %+v", draft)
	}
	key(e, Tab)
	typed(e, "entered")
	wantText(t, e, strings.Replace(source, "=== Empty ===\n", "=== Empty ===\n  : entered\n", 1))
}

func TestExitSectionDraftAtEnd(t *testing.T) {
	const source = " \t=== Watch ===\r\n     : inside\r\n       @ja: 訳\r\n\r\n   : root"
	for _, exit := range []struct {
		name string
		key  KeyInput
	}{
		{"Enter", KeyInput{Key: Enter}},
		{"Shift+Tab", KeyInput{Key: Tab, Shift: true}},
	} {
		t.Run(exit.name, func(t *testing.T) {
			e := NewEditor(source)
			gotoField(t, e, 1, BodyField, len("inside"))
			key(e, Enter)
			inside := activeBlock(t, e)
			if !inside.Draft || inside.Line.Section != "Watch" || inside.LineIndex != 3 {
				t.Fatalf("draft should follow the translation inside the section: %+v", inside)
			}
			if exit.key.Shift {
				e.Handle(exit.key)
			}
			e.Handle(exit.key)
			outside := activeBlock(t, e)
			if !outside.Draft || outside.ID != inside.ID || outside.Line.SectionStart != -1 || outside.Line.Indent != 3 {
				t.Fatalf("draft should retain identity and move to root: %+v", outside)
			}
			wantText(t, e, source)
			key(e, Tab)
			typed(e, "outside")
			want := strings.Replace(source, "\r\n\r\n", "\r\n \t: outside\r\n\r\n", 1)
			wantText(t, e, want)
			reopened := NewEditor(want)
			gotoField(t, reopened, 3, BodyField, 0)
			if beat := activeBlock(t, reopened); beat.Line.SectionStart != -1 {
				t.Fatalf("persisted draft belongs to a section: %+v", beat)
			}
			if !e.Undo() {
				t.Fatal("typing in the draft did not create an undo step")
			}
			wantText(t, e, source)
		})
	}
}

func TestDraftExitsOneChoiceOrSectionAtATime(t *testing.T) {
	const source = "=== Watch ===\n  #choice\n    * [@zh: \"外\"]\n      #choice\n        * [@zh: \"内\"]\n          : inside\n\n: root"
	e := NewEditor(source)
	gotoField(t, e, 5, BodyField, len("inside"))
	key(e, Enter)
	id := e.Cursor.Block
	e.Handle(KeyInput{Key: Tab, Shift: true})
	path := []int{2, 4}
	for depth := 2; depth >= 0; depth-- {
		draft := activeBlock(t, e)
		if !draft.Draft || draft.ID != id || draft.Depth != depth || draft.Line.Section != "Watch" {
			t.Fatalf("draft should be at choice depth %d inside Watch: %+v", depth, draft)
		}
		if got := e.ChoicePath(draft); !slices.Equal(got, path[:depth]) {
			t.Fatalf("choice path = %v, want %v", got, path[:depth])
		}
		e.Handle(KeyInput{Key: Tab, Shift: true})
	}
	if draft := activeBlock(t, e); !draft.Draft || draft.ID != id || draft.Line.SectionStart != -1 || draft.LineIndex != 6 {
		t.Fatalf("draft should follow the last section line at root: %+v", draft)
	}
	key(e, Tab)
	typed(e, "outside")
	wantText(t, e, strings.Replace(source, "\n\n: root", "\n: outside\n\n: root", 1))
}

func TestNonterminalDraftStaysInSection(t *testing.T) {
	const source = "=== Watch ===\n  : earlier\n  #.next\n: root"
	e := NewEditor(source)
	gotoField(t, e, 1, BodyField, len("earlier"))
	key(e, Enter)
	before := activeBlock(t, e)
	key(e, Enter)
	e.Handle(KeyInput{Key: Tab, Shift: true})
	after := activeBlock(t, e)
	if !after.Draft || after.ID != before.ID || after.LineIndex != 2 || after.Line.Section != "Watch" {
		t.Fatalf("draft moved before the section end: %+v", after)
	}
	wantText(t, e, source)
}

func TestSectionBoundaryPreventsBeatMerge(t *testing.T) {
	const source = "=== Watch ===\n  : inside\n: root"
	e := NewEditor(source)
	gotoField(t, e, 2, SpeakerField, 0)
	key(e, Backspace)
	wantText(t, e, source)
	gotoField(t, e, 1, BodyField, len("inside"))
	key(e, Delete)
	wantText(t, e, source)
}
