package ktory

import (
	"fmt"
	"strings"
	"testing"
)

func wantCaret(t *testing.T, e *Editor, p Position) {
	t.Helper()
	if e.Cursor != p || e.Anchor != p {
		t.Fatalf("caret = %+v (anchor %+v), want %+v in %q", e.Cursor, e.Anchor, p, e.Text)
	}
}

// Exercise the actual key path and verify the whole splice and its history,
// even when character edits already precede the deletion in the undo stack.
func checkEmptyBeatDeletion(t *testing.T, e *Editor, command Key, framed bool, end int, want string, landing Position) {
	t.Helper()
	before, caret, history := e.Text, e.Cursor, len(e.past)
	block := activeBlock(t, e)
	if framed {
		confirmWritingDeletion(t, e, command, block.Kind, block.LineIndex, end)
	} else {
		key(e, command)
	}
	wantText(t, e, want)
	if landing.Block == 0 {
		draft := activeBlock(t, e)
		if !draft.Draft {
			t.Fatalf("expected a new draft in mode %d, got %+v", e.Mode, draft)
		}
		landing = Position{Block: draft.ID, Field: SpeakerField}
	}
	wantCaret(t, e, landing)
	if len(e.past) != history+1 || e.BlockDeletionHint().Key != 0 || !e.Undo() {
		t.Fatal("expected one deletion undo entry and no pending frame")
	}
	wantText(t, e, before)
	wantCaret(t, e, caret)
	if !e.Redo() {
		t.Fatal("missing redo")
	}
	wantText(t, e, want)
	wantCaret(t, e, landing)
}

func TestEmptyBeatAfterClearingDialogue(t *testing.T) {
	const prefix = "a: 甲\n"
	const owned = "  @ja: 乙ja\n  @en: 乙en\n"
	const suffix = "c: 丙\n"
	for _, mode := range []Mode{Writing, Performance} {
		e := NewEditor(prefix + "b: 乙\n" + owned + suffix)
		e.SetMode(mode)
		gotoField(t, e, 1, BodyField, len("乙"))
		key(e, Backspace)
		key(e, Backspace)
		key(e, Backspace)
		wantText(t, e, prefix+": \n"+owned+suffix)
		wantCaret(t, e, Position{Block: e.SourceLineID(1), Field: SpeakerField})
		checkEmptyBeatDeletion(t, e, Backspace, true, 4, prefix+suffix,
			Position{Block: e.SourceLineID(0), Field: BodyField, Offset: len("甲")})
	}
}

func TestPerformanceEraseTranslationToEmptyBeat(t *testing.T) {
	const head = "a: 甲\nb: 乙\n"
	const tail = "c: 丙\n"
	const ja = "  @ja: 乙ja"
	e := NewEditor(head + ja + "\n  @en: 乙en\n" + tail)
	e.SetMode(Performance)
	for _, test := range []struct {
		index       int
		raw, prefix string
		previous    Position
	}{
		{3, "  @en: 乙en", head + ja + "\n", Position{e.SourceLineID(2), RawField, len(ja)}},
		{2, ja, head, Position{e.SourceLineID(1), BodyField, len("乙")}},
	} {
		gotoField(t, e, test.index, RawField, len(test.raw))
		for range []rune(strings.TrimPrefix(test.raw, "  ")) {
			key(e, Backspace)
		}
		wantText(t, e, test.prefix+"  : \n"+tail)
		wantCaret(t, e, Position{Block: e.SourceLineID(test.index), Field: BodyField})
		key(e, Backspace)
		wantCaret(t, e, Position{Block: e.SourceLineID(test.index), Field: SpeakerField})
		checkEmptyBeatDeletion(t, e, Backspace, false, 0, test.prefix+tail, test.previous)
	}
	gotoField(t, e, 1, BodyField, len("乙"))
	for range 3 {
		key(e, Backspace)
	}
	wantText(t, e, "a: 甲\n: \n"+tail)
	checkEmptyBeatDeletion(t, e, Backspace, false, 0, "a: 甲\n"+tail,
		Position{e.SourceLineID(0), BodyField, len("甲")})
}

func TestEmptyBeatAfterPrecedingStop(t *testing.T) {
	for _, test := range []struct {
		name, prefix, indent string
		writingLine          int
		field                Field
		offset               int
	}{
		{"rhythm", "#.bg(x)\n", "", 0, StopField, 0},
		{"section", "=== S ===\n", "  ", 0, StopField, 0},
		{"jump", "-> S\n", "", 0, StopField, 0},
		{"option", "#choice\n  * [选项]\n", "    ", 1, OptionField, len("选项")},
		{"translated beat", "a: 甲\n  @en: first\n", "", 0, BodyField, len("甲")},
	} {
		for _, mode := range []Mode{Writing, Performance} {
			t.Run(fmt.Sprintf("%s/%d", test.name, mode), func(t *testing.T) {
				const tail = "c: 丙\n"
				e := NewEditor(test.prefix + test.indent + ": \n" + tail)
				e.SetMode(mode)
				index := strings.Count(test.prefix, "\n")
				gotoField(t, e, index, SpeakerField, 0)
				landing := Position{e.SourceLineID(test.writingLine), test.field, test.offset}
				if mode == Performance {
					line := e.Script.Lines[index-1]
					landing = Position{e.SourceLineID(index - 1), RawField, line.End - line.Start}
				}
				checkEmptyBeatDeletion(t, e, Backspace, false, 0, test.prefix+tail, landing)
			})
		}
	}
}

func TestEmptyBeatDeleteAndBlankLines(t *testing.T) {
	const head = "\ufeffa: 前\r\n\t \r\n\n"
	const tail = "\r\nc: 后"
	for _, mode := range []Mode{Writing, Performance} {
		for _, field := range []Field{SpeakerField, BodyField} {
			for _, owned := range []string{"", " .wait(1)", "\r\n  @ja: '''\n訳\n'''\r\n  .voice(x)"} {
				e := NewEditor(head + ":" + owned + "\r\n" + tail)
				e.SetMode(mode)
				gotoField(t, e, 3, field, 0)
				end := 4 + strings.Count(owned, "\n")
				checkEmptyBeatDeletion(t, e, Delete, owned != "", end, "\ufeffa: 前\r\n\t \r\nc: 后",
					Position{Block: e.SourceLineID(end + 1), Field: BodyField})
			}
		}
	}
}

func TestEmptyBeatFileEdges(t *testing.T) {
	for _, mode := range []Mode{Writing, Performance} {
		e := NewEditor("\ufeff:\r\na: 甲")
		e.SetMode(mode)
		gotoField(t, e, 0, SpeakerField, 0)
		checkEmptyBeatDeletion(t, e, Backspace, false, 0, "\ufeffa: 甲", Position{Block: e.SourceLineID(1), Field: BodyField})

		e = NewEditor("a: 甲\r\n \n: \r\n\n")
		e.SetMode(mode)
		gotoField(t, e, 2, BodyField, 0)
		checkEmptyBeatDeletion(t, e, Delete, false, 0, "a: 甲\r\n", Position{e.SourceLineID(0), BodyField, len("甲")})

		for _, command := range []Key{Delete, Backspace} {
			e = NewEditor("\ufeff: \r\n  @ja: 訳\n")
			e.SetMode(mode)
			gotoField(t, e, 0, SpeakerField, 0)
			checkEmptyBeatDeletion(t, e, command, true, 2, "\ufeff", Position{})
		}
	}
}

func TestEmptyBeatConfirmationCancellation(t *testing.T) {
	const source = "#.wait\n: \n  @en: text\nc: 丙"
	for _, mode := range []Mode{Writing, Performance} {
		for _, action := range []string{"escape", "left", "type", "click", "switch", "compose", "save"} {
			t.Run(fmt.Sprintf("%d/%s", mode, action), func(t *testing.T) {
				e := NewEditor(source)
				e.SetMode(mode)
				gotoField(t, e, 1, SpeakerField, 0)
				before := e.Cursor
				key(e, Backspace)
				for range 10 {
					e.Handle(KeyInput{Key: Backspace, Repeat: true})
				}
				wantText(t, e, source)
				wantCaret(t, e, before)
				if e.BlockDeletionHint().Key != Backspace {
					t.Fatal("held key lost the confirmation")
				}
				want := source
				switch action {
				case "escape":
					if !e.Handle(KeyInput{Key: Escape}) {
						t.Fatal("Escape should only cancel confirmation")
					}
					wantCaret(t, e, before)
				case "left":
					key(e, Left)
				case "type":
					typed(e, "x")
					want = strings.Replace(source, ": \n", "x: \n", 1)
				case "click":
					e.SetCursor(before, false)
				case "switch":
					e.SetMode(ScriptMode)
				case "compose":
					e.SetComposing("字")
				case "save":
					e.FinishWritingInput()
				}
				wantText(t, e, want)
				if e.BlockDeletionHint().Key != 0 {
					t.Fatal("frame survived cancellation")
				}
			})
		}
	}
}

func TestEmptyBeatDeletionRequiresPlainKeyAndCaret(t *testing.T) {
	const source = "#.wait\n: \n  @ja: 訳\nc: 丙"
	for _, mode := range []Mode{Writing, Performance} {
		for _, command := range []Key{Delete, Backspace} {
			for _, input := range []KeyInput{{Ctrl: true}, {Alt: true}, {Shift: true}, {Composing: true}} {
				e := NewEditor(source)
				e.SetMode(mode)
				gotoField(t, e, 1, SpeakerField, 0)
				input.Key = command
				e.Handle(input)
				if e.BlockDeletionHint().Key != 0 || e.Undo() {
					t.Fatalf("mode %d: unexpected deletion or frame for %+v", mode, input)
				}
				wantText(t, e, source)
			}
			e := NewEditor(source)
			e.SetMode(mode)
			gotoField(t, e, 1, BodyField, 0)
			e.SetCursor(Position{Block: e.Cursor.Block, Field: SpeakerField}, true)
			key(e, command)
			want := source
			if mode == Performance {
				// The raw source span between these two carets is the colon and space.
				want = "#.wait\n\n  @ja: 訳\nc: 丙"
			}
			wantText(t, e, want)
			if e.BlockDeletionHint().Key != 0 {
				t.Fatal("selection deletion framed the empty beat")
			}
		}
	}
}
