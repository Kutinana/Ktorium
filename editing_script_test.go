package ktory

import (
	"strings"
	"testing"
	"time"
)

func TestScriptProjectsTheWholePhysicalSource(t *testing.T) {
	const source = "\ufeff// Test\r\n" +
		"@speaker yue: zh=月岛 | ja=月島\r\n" +
		"=== Watch ===\r\n" +
		"  yue: 台词 .bg(deck)\r\n" +
		"    @ja: 訳\r\n" +
		"    .wait(1)\r\n" +
		"  #choice\r\n" +
		"    * [@zh: \"离开\"]\r\n" +
		"    [@ja: \"帰る\"]\r\n" +
		"      -> return\r\n"
	e := NewEditor(source)
	gotoField(t, e, 3, BodyField, len("台"))
	e.SetMode(ScriptMode)
	if e.Cursor.Offset != len("  yue: 台") || activeBlock(t, e).LineIndex != 3 {
		t.Fatalf("script cursor = %+v on line %d", e.Cursor, activeBlock(t, e).LineIndex)
	}
	if blocks := e.PaperBlocks(); len(blocks) != len(e.Script.Lines) {
		t.Fatalf("script projection has %d blocks for %d physical lines", len(blocks), len(e.Script.Lines))
	}
	for i, block := range e.Blocks {
		if block.LineIndex != i || block.ID != e.SourceLineID(i) || block.Rule || block.Draft || len(block.Fields) != 1 {
			t.Fatalf("script block %d = %+v", i, block)
		}
		cell := block.Fields[0]
		line := e.Script.Lines[i]
		if cell.Field != RawField || !cell.Editable || cell.Start != line.Start || cell.End != line.End ||
			cell.Text != source[line.Start:line.End] || block.Kind != line.Kind {
			t.Fatalf("script line %d = %+v", i+1, cell)
		}
	}
	e.SelectAll()
	if got := e.Copy(); got != source {
		t.Fatalf("script select all = %q, want %q", got, source)
	}
}

func TestScriptEnterUsesPhysicalIndentation(t *testing.T) {
	tests := []struct {
		name, line, after, indent string
	}{
		{"section", "=== Watch ===", "    body", "  "},
		{"choice", "  #choice", "", "    "},
		{"tagged choice", "  #choice.wait(1)", "", "    "},
		{"option", "    * Stay", "", "      "},
		{"plus option", "    + Leave", "", "      "},
		{"dialogue", "\t yue: 台词", "", "\t "},
		{"translation", "    @ja: 訳", "", "    "},
		{"empty file", "", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source, eol := tt.line, "\n"
			if tt.after != "" {
				eol = "\r\n"
				source += eol + tt.after
			}
			e := NewEditor(source)
			e.SetMode(ScriptMode)
			gotoField(t, e, 0, RawField, len(tt.line))
			key(e, Enter)
			want := tt.line + eol + tt.indent
			if tt.after != "" {
				want += eol + tt.after
			}
			wantText(t, e, want)
			if cursor := e.Cursor; cursor.Field != RawField || cursor.Offset != len(tt.indent) || activeBlock(t, e).LineIndex != 1 {
				t.Fatalf("Enter cursor = %+v on line %d", cursor, activeBlock(t, e).LineIndex)
			}
			if !e.Undo() || e.Text != source || e.Undo() {
				t.Fatalf("Enter must use one undo step, source = %q", e.Text)
			}
		})
	}
	e := NewEditor("    * LeftRight")
	e.SetMode(ScriptMode)
	gotoField(t, e, 0, RawField, len("    * Left"))
	key(e, Enter)
	wantText(t, e, "    * Left\n    Right")
}

func TestScriptEditsSourceRangesAndKeepsPairs(t *testing.T) {
	const source = "a: 台词\r\n  @ja: 訳\r\n  .wait(1)\r\n: Bye"
	e := NewEditor(source)
	e.SetMode(ScriptMode)
	gotoField(t, e, 1, RawField, 0)
	e.SetCursor(Position{Block: e.SourceLineID(3), Field: RawField}, true)
	if got := e.Cut(); got != "  @ja: 訳\r\n  .wait(1)\r\n" {
		t.Fatalf("cut source = %q", got)
	}
	wantText(t, e, "a: 台词\r\n: Bye")
	if !e.Undo() {
		t.Fatal("source cut could not be undone")
	}
	wantText(t, e, source)
	key(e, Enter)
	wantText(t, e, "a: 台词\r\n\r\n  : Bye")
	if !e.Undo() || e.Undo() || e.Text != source {
		t.Fatalf("Enter with a selection must use one undo step, source = %q", e.Text)
	}
	gotoField(t, e, 0, RawField, 0)
	e.ReplaceWithinCell(0, len("a: 台词"), "", time.Time{})
	gotoField(t, e, 3, RawField, 0)
	wantText(t, e, strings.TrimPrefix(source, "a: 台词"))

	gotoField(t, e, 3, RawField, len(": Bye"))
	typed(e, "(")
	typed(e, "next")
	if !strings.HasSuffix(e.Text, ": Bye(next)") {
		t.Fatalf("script pairing = %q", e.Text)
	}
	key(e, Tab)
	if e.Cursor.Offset != len(": Bye(next)") {
		t.Fatalf("Tab did not exit the pair: %+v", e.Cursor)
	}
	wantText(t, e, "\r\n  @ja: 訳\r\n  .wait(1)\r\n: Bye(next)")
	key(e, Tab)
	wantText(t, e, "\r\n  @ja: 訳\r\n  .wait(1)\r\n: Bye(next)")
}

func TestScriptIndentationShortcutsAndUndoScope(t *testing.T) {
	const source = "=== Watch ===\n  a: 台词\n    @ja: 訳\n    .voice(a)"
	e := NewEditor(source)
	e.SetMode(ScriptMode)
	gotoField(t, e, 1, RawField, len("  "))
	key(e, Tab)
	const indented = "=== Watch ===\n    a: 台词\n      @ja: 訳\n      .voice(a)"
	wantText(t, e, indented)
	key(e, Outdent)
	wantText(t, e, source)
	key(e, Indent)
	wantText(t, e, indented)
	for _, mode := range []Mode{Writing, Performance, TranslationMode} {
		e.SetMode(mode)
		if e.Undo() {
			t.Fatalf("mode %d undid a script edit", mode)
		}
	}
	e.SetMode(ScriptMode)
	if !e.Undo() || e.Text != source {
		t.Fatalf("script indentation was not undone: %q", e.Text)
	}
	e.SetMode(Performance)
	if e.Redo() {
		t.Fatal("performance redid a script edit")
	}
	e.SetMode(ScriptMode)
	if !e.Redo() || e.Text != indented {
		t.Fatalf("script indentation was not redone: %q", e.Text)
	}
}

func TestScriptModeMapsOwnersAndDraftInsertions(t *testing.T) {
	const source = "defaultLang: zh\n// intro\n=== Watch ===\n  a: 台词\n\n    @ja: 訳\n    .voice(a)\n\n  -> return\n: End"
	e := NewEditor(source)
	e.SetMode(ScriptMode)
	for _, index := range []int{4, 5, 6} {
		for _, mode := range []Mode{Writing, TranslationMode} {
			gotoField(t, e, index, RawField, 0)
			e.SetMode(mode)
			if got := activeBlock(t, e).LineIndex; got != 3 {
				t.Fatalf("raw line %d mapped to line %d in mode %d, want owning beat 3", index, got, mode)
			}
			e.SetMode(ScriptMode)
		}
	}
	for _, index := range []int{0, 1, 7} {
		for _, mode := range []Mode{Writing, TranslationMode} {
			gotoField(t, e, index, RawField, 0)
			e.SetMode(mode)
			want := 2
			if index == 7 {
				want = 8
			}
			if got := activeBlock(t, e).LineIndex; got != want {
				t.Fatalf("raw line %d mapped to line %d in mode %d, want next stop %d", index, got, mode, want)
			}
			e.SetMode(ScriptMode)
		}
	}
	gotoField(t, e, 3, RawField, len("  a: 台"))
	e.SetMode(Performance)
	if e.Cursor.Field != BodyField || e.Cursor.Offset != len("台") || activeBlock(t, e).LineIndex != 3 {
		t.Fatalf("performance cursor mapped to %+v on line %d", e.Cursor, activeBlock(t, e).LineIndex)
	}
	e.SetMode(Writing)
	gotoField(t, e, 3, BodyField, len("台词"))
	key(e, Enter)
	draft := activeBlock(t, e)
	if !draft.Draft || draft.LineIndex != 7 {
		t.Fatalf("draft = %+v", draft)
	}
	e.SetMode(ScriptMode)
	if e.Cursor.Field != RawField || e.Cursor.Offset != len("    .voice(a)") || activeBlock(t, e).LineIndex != 6 {
		t.Fatalf("draft mapped to %+v on line %d", e.Cursor, activeBlock(t, e).LineIndex)
	}
	wantText(t, e, source)
}
