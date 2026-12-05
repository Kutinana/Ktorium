package ktory

import (
	"slices"
	"strings"
	"testing"
)

func confirmWritingDeletion(t *testing.T, e *Editor, key Key, kind Kind, start, end int) {
	t.Helper()
	before, cursor := e.Text, e.Cursor
	e.Handle(KeyInput{Key: key})
	hint := e.BlockDeletionHint()
	if hint.Key != key || hint.Kind != kind || hint.StartLine != start || hint.EndLine != end ||
		e.Text != before || e.Cursor != cursor {
		t.Fatalf("first press changed the editor or framed the wrong block: %+v", hint)
	}
	e.ReleaseKey(key)
	e.Handle(KeyInput{Key: key})
	if e.BlockDeletionHint().Key != 0 || e.Text == before {
		t.Fatalf("confirmation did not delete the block: %q", e.Text)
	}
}

func checkDeletionUndo(t *testing.T, e *Editor, source string, cursor Position) {
	t.Helper()
	if !e.Undo() || e.Text != source || e.Cursor != cursor || e.BlockDeletionHint().Key != 0 || e.Undo() {
		t.Fatalf("expected one undo to restore bytes and caret, got %q at %+v", e.Text, e.Cursor)
	}
}

func TestWritingBlockDeletionLabOption(t *testing.T) {
	source := loadSample(t, "lab")
	e := NewEditor(source)
	index := slices.IndexFunc(e.Script.Lines, func(line Line) bool {
		return line.Kind == Option && strings.Contains(source[line.Start:line.End], "请他上来")
	})
	next := slices.IndexFunc(e.Script.Lines, func(line Line) bool {
		return line.Kind == Option && strings.Contains(source[line.Start:line.End], "说不用了")
	})
	gotoField(t, e, index, OptionField, 0)
	cursor := e.Cursor
	previous := e.SourceLineID(index - 4)
	confirmWritingDeletion(t, e, Backspace, Option, index, next-1)
	wantText(t, e, source[:strings.Index(source, "  * [@zh: \"请他上来\"]")]+source[strings.Index(source, "  * [@zh: \"说不用了\"]"):])
	if e.Cursor != e.atEnd(Position{Block: previous, Field: BodyField}) {
		t.Fatalf("Backspace landing = %+v, want the preceding beat's end", e.Cursor)
	}
	checkDeletionUndo(t, e, source, cursor)
}

func TestWritingBlockDeletionFirstOptionBlankLines(t *testing.T) {
	for _, test := range []struct {
		name, before, wantBefore string
		line                     int
	}{
		{"adjacent option", "", "", 1},
		{"blank before option", "\n", "", 2},
		{"comment before option", "  // keep\n", "  // keep\n", 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			const header = "#choice\n"
			const remaining = "  * [B]\n    : b"
			source := header + test.before + "  * [A]\n    : a\n\n" + remaining
			e := NewEditor(source)
			gotoField(t, e, test.line, OptionField, 0)
			cursor := e.Cursor
			confirmWritingDeletion(t, e, Backspace, Option, test.line, test.line+2)
			wantText(t, e, header+test.wantBefore+remaining)
			checkDeletionUndo(t, e, source, cursor)
		})
	}
}

func TestWritingBlockDeletionEmptyOptionAndSingleton(t *testing.T) {
	const source = "#choice\n  + [@zh: \"\"]\n    [@ja: \"訳\"]\n    #.wait(1)\n\n  * [留着]\n    : 正文\n: 外面"
	e := NewEditor(source)
	next := Position{Block: e.SourceLineID(5), Field: OptionField}
	gotoField(t, e, 1, OptionField, 0)
	cursor := e.Cursor
	confirmWritingDeletion(t, e, Delete, Option, 1, 4)
	wantText(t, e, "#choice\n  * [留着]\n    : 正文\n: 外面")
	if e.Cursor != next {
		t.Fatalf("Delete landed at %+v, want %+v", e.Cursor, next)
	}
	checkDeletionUndo(t, e, source, cursor)

	e = NewEditor("#choice.loop\n  + [唯一]\n    : 分支\n: 外面")
	next = Position{Block: e.SourceLineID(3), Field: BodyField}
	gotoField(t, e, 1, OptionField, 0)
	confirmWritingDeletion(t, e, Backspace, Command, 0, 3)
	wantText(t, e, ": 外面")
	if e.Cursor != next {
		t.Fatalf("fallback should land at the beginning of the next beat, got %+v", e.Cursor)
	}
}

func TestWritingBlockDeletionSectionOwnership(t *testing.T) {
	const prefix = "-> Gone\r\n=> Gone\r\n#.next\r\n\t \r\n\r\n"
	const section = "=== Gone ===\r\n  @defaultLang: ja\r\n  #.wait(1)\r\n  #choice\r\n    * [残る？]\r\n      : 台詞 .wait(1)\r\n        @zh: 台词\r\n        .voice(x)\r\n  : '''\r\n未缩进的原文\r\n'''\r\n"
	const suffix = "根部\r\n=== Kept ===\r\n  : 保留"
	const bom = "\ufeff"
	source := bom + prefix + section + "\r\n \r\n" + suffix
	e := NewEditor(source)
	previous := Position{Block: e.SourceLineID(2), Field: StopField}
	gotoField(t, e, 5, StopField, 0)
	cursor := e.Cursor
	confirmWritingDeletion(t, e, Backspace, Section, 5, 16)
	wantText(t, e, bom+"-> Gone\r\n=> Gone\r\n#.next\r\n\t \r\n"+suffix)
	if e.Cursor != previous {
		t.Fatalf("section deletion landed at %+v, want preceding rhythm marker %+v", e.Cursor, previous)
	}
	checkDeletionUndo(t, e, source, cursor)
}

func TestWritingBlockDeletionConfirmation(t *testing.T) {
	const source = "=== Cut ===\n  : 节内\n: 外面"
	for _, test := range []struct {
		name string
		act  func(*Editor)
	}{
		{"Escape", func(e *Editor) {
			if !e.Handle(KeyInput{Key: Escape}) {
				t.Error("Escape was not consumed")
			}
		}},
		{"arrow", func(e *Editor) { key(e, Down) }},
		{"type on a stop", func(e *Editor) { typed(e, "字") }},
		{"click the same stop", func(e *Editor) { e.SetCursor(e.Cursor, false) }},
		{"change view", func(e *Editor) { e.SetMode(Performance) }},
		{"start composition", func(e *Editor) { e.SetComposing("字") }},
		{"finish input before save", func(e *Editor) { e.FinishWritingInput() }},
	} {
		t.Run(test.name, func(t *testing.T) {
			e := NewEditor(source)
			gotoField(t, e, 0, StopField, 0)
			e.Handle(KeyInput{Key: Backspace})
			test.act(e)
			if e.BlockDeletionHint().Key != 0 || e.Text != source || e.Undo() {
				t.Fatalf("cancelling changed source or history: %q", e.Text)
			}
		})
	}
	e := NewEditor(source)
	gotoField(t, e, 0, StopField, 0)
	e.Handle(KeyInput{Key: Backspace})
	for range 50 {
		e.Handle(KeyInput{Key: Backspace, Repeat: true})
		e.Handle(KeyInput{Key: Backspace})
	}
	e.ReleaseKey(Backspace)
	e.Handle(KeyInput{Key: Backspace, Repeat: true})
	if e.Text != source || e.BlockDeletionHint().Key != Backspace {
		t.Fatal("automatic repeat should leave the frame and source intact")
	}
	e.Handle(KeyInput{Key: Delete})
	if e.Text != source || e.BlockDeletionHint().Key != Delete {
		t.Fatal("a different deletion key should act on its own first press")
	}
	e.ReleaseKey(Delete)
	e.Handle(KeyInput{Key: Delete})
	if e.Cursor.Field != BodyField || e.Cursor.Offset != 0 {
		t.Fatalf("Delete did not land at the start of the next beat: %+v", e.Cursor)
	}
}

func TestWritingBlockDeletionLeavesOrdinaryTextEdits(t *testing.T) {
	const source = "#choice\n  * [甲乙]\n    : 分支\n  * [保留]\n=== Keep ===\n  : 尾"
	for _, test := range []struct {
		key    Key
		offset int
		want   string
	}{
		{Backspace, len("甲"), "乙"},
		{Delete, len("甲"), "甲"},
		{Delete, 0, "乙"},
		{Backspace, len("甲乙"), "甲"},
		{Delete, len("甲乙"), "甲乙"},
	} {
		e := NewEditor(source)
		gotoField(t, e, 1, OptionField, test.offset)
		key(e, test.key)
		wantText(t, e, strings.Replace(source, "甲乙", test.want, 1))
		if e.BlockDeletionHint().Key != 0 {
			t.Fatalf("ordinary character edit produced a block frame: %+v", test)
		}
	}
	e := NewEditor(source)
	gotoField(t, e, 1, OptionField, 0)
	e.SetCursor(Position{Block: e.SourceLineID(5), Field: BodyField, Offset: len("尾")}, true)
	key(e, Backspace)
	if e.BlockDeletionHint().Key != 0 || !strings.Contains(e.Text, "#choice\n  * [") ||
		!strings.Contains(e.Text, "  * [") || !strings.Contains(e.Text, "=== Keep ===") {
		t.Fatalf("selection deleted a structural boundary: %q", e.Text)
	}
}

func TestWritingBlockDeletionAtFileEdges(t *testing.T) {
	for _, test := range []struct {
		name, source, want string
		line               int
	}{
		{"whole file with BOM", "\ufeff\r\n=== End ===\r\n  : 末\r\n\r\n", "\ufeff", 1},
		{"tail blanks", ": 首\r\n \r\n\r\n=== End ===\n  : 末\n\n ", ": 首\r\n", 3},
		{"tail after a stop", "-> Elsewhere\n\n=== End ===", "-> Elsewhere\n", 2},
		{"only preceding blanks", ": 首\n\n\n=== End ===\n: 根", ": 首\n\n\n: 根", 3},
		{"preserve outside comment", "=== End ===\n  // 节内\n// 根部注释\n: 根", "// 根部注释\n: 根", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			e := NewEditor(test.source)
			gotoField(t, e, test.line, StopField, 0)
			cursor := e.Cursor
			key(e, Delete)
			e.ReleaseKey(Delete)
			key(e, Delete)
			wantText(t, e, test.want)
			if test.name == "whole file with BOM" {
				if block := activeBlock(t, e); !block.Draft || e.Cursor.Field != SpeakerField {
					t.Fatalf("empty document has no fresh draft: %+v", block)
				}
			} else if test.name == "tail after a stop" && e.Cursor.Field != StopField {
				t.Fatalf("expected fallback to the preceding stop: %+v", e.Cursor)
			}
			checkDeletionUndo(t, e, test.source, cursor)
			if !e.Redo() || e.Text != test.want {
				t.Fatal("redo did not reapply the block deletion")
			}
		})
	}
}

func TestBlockDeletionKeysOutsideWriting(t *testing.T) {
	const source = "#choice\n  * [甲乙]\n    : 分支\n=== Keep ===\n  : 尾\n    @en: tail"
	for _, mode := range []Mode{Performance, ScriptMode, TranslationMode} {
		for _, command := range []Key{Backspace, Delete} {
			e := NewEditor(source)
			e.SetMode(mode)
			switch mode {
			case Performance, ScriptMode:
				gotoField(t, e, 1, RawField, len("  * [甲"))
				key(e, command)
				if e.Text == source || !strings.Contains(e.Text, "#choice") || !strings.Contains(e.Text, "=== Keep ===") {
					t.Fatalf("mode %d did not edit the source field as usual: %q", mode, e.Text)
				}
			case TranslationMode:
				gotoField(t, e, 3, StopField, 0)
				key(e, command)
				key(e, command)
				wantText(t, e, source)
			}
			if e.BlockDeletionHint().Key != 0 || e.DeleteChoice(true) {
				t.Fatalf("mode %d exposed writing block deletion", mode)
			}
		}
	}
}

func TestWritingBlockDeletionMenuRestoresDraftCursor(t *testing.T) {
	const source = "#choice\n  * [已有]\n    : 分支\n: 外面"
	for _, wholeGroup := range []bool{false, true} {
		e := NewEditor(source)
		gotoField(t, e, 2, BodyField, len("分支"))
		key(e, Enter)
		e.BeginFlow(FlowChoiceOption)
		typed(e, "待提交")
		before := e.Cursor
		if !e.DeleteChoice(wholeGroup) {
			t.Fatal("menu deletion was unavailable in the pending option")
		}
		want := source
		if wholeGroup {
			want = ": 外面"
		}
		wantText(t, e, want)
		if !e.Undo() || e.Text != source || e.Cursor != before ||
			!e.choiceInput() || e.flow.text != "待提交" || len(e.past) != 0 {
			t.Fatalf("undo did not restore pending option, source and caret: %q, %+v", e.Text, e.Cursor)
		}
		if !e.Redo() || e.Text != want || e.choiceInput() {
			t.Fatalf("redo did not restore the result of the menu deletion: %q", e.Text)
		}
	}
}

func TestWritingBlockDeletionMenuRestoresSpeakerCaret(t *testing.T) {
	e := NewEditor("#choice\n  * [已有]\n    old: 分支\n: 外面")
	gotoField(t, e, 2, SpeakerField, 0)
	typed(e, "new")
	key(e, Left)
	before, source := e.Cursor, e.Text
	if !e.SpeakerTyping || before.Offset != len("ne") {
		t.Fatalf("test needs a caret inside the speaker field, got %+v", before)
	}
	if !e.DeleteChoice(true) || !e.Undo() || e.Text != source || e.Cursor != before {
		t.Fatalf("undo did not restore the interior caret: %q, %+v", e.Text, e.Cursor)
	}
}
