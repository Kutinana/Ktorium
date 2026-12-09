package ktory

import (
	"fmt"
	"testing"
)

func TestBeatEnterMatrix(t *testing.T) {
	for _, mode := range []Mode{Writing, Performance} {
		for _, tc := range []struct {
			name, source, want string
			offset, line       int
			ctrl, draft        bool
			field              Field
		}{
			{"narration/start", ": 甲乙", ": 甲乙", 0, 0, false, true, BodyField},
			{"narration/middle", ": 甲乙", ": 甲\n: 乙", len("甲"), 1, false, false, BodyField},
			{"narration/end", ": 甲乙", ": 甲乙", len("甲乙"), 1, false, true, BodyField},
			{"narration/control/start", ": 甲乙", ": 甲乙", 0, 0, true, true, BodyField},
			{"narration/control/middle", ": 甲乙", ": 甲\n: 乙", len("甲"), 1, true, false, BodyField},
			{"narration/control/end", ": 甲乙", ": 甲乙", len("甲乙"), 1, true, true, BodyField},
			{"dialogue/start", "a: 甲乙", "a: 甲乙", 0, 0, false, true, SpeakerField},
			{"dialogue/middle", "a: 甲乙", "a: 甲\n: 乙", len("甲"), 1, false, false, SpeakerField},
			{"dialogue/end", "a: 甲乙", "a: 甲乙", len("甲乙"), 1, false, true, SpeakerField},
			{"dialogue/control/start", "a: 甲乙", "a: \na: 甲乙", 0, 0, true, false, BodyField},
			{"dialogue/control/middle", "a: 甲乙", "a: 甲\na: 乙", len("甲"), 1, true, false, BodyField},
			{"dialogue/control/end", "a: 甲乙", "a: 甲乙\na: ", len("甲乙"), 1, true, false, BodyField},
			{"empty narration", ": ", ": ", 0, 1, false, true, BodyField},
			{"empty dialogue/control", "a: ", "a: \na: ", 0, 1, true, false, BodyField},
		} {
			t.Run(fmt.Sprintf("%d/%s", mode, tc.name), func(t *testing.T) {
				e := NewEditor(tc.source)
				e.SetMode(mode)
				gotoField(t, e, 0, BodyField, tc.offset)
				origin := e.Cursor
				e.Handle(KeyInput{Key: Enter, Ctrl: tc.ctrl})
				wantText(t, e, tc.want)
				block := activeBlock(t, e)
				if block.Draft != tc.draft || block.LineIndex != tc.line || e.Cursor.Field != tc.field || e.Cursor.Offset != 0 {
					t.Fatalf("wrong new beat or cursor: %+v, %+v", block, e.Cursor)
				}
				if tc.draft {
					if e.CanUndo() {
						t.Fatal("unwritten draft entered undo history")
					}
				} else {
					result := e.Cursor
					if !e.Undo() || e.CanUndo() {
						t.Fatal("split or insertion must be one undo step")
					}
					wantText(t, e, tc.source)
					wantCaret(t, e, origin)
					if !e.Redo() {
						t.Fatal("redo did not bring back the new beat")
					}
					wantText(t, e, tc.want)
					wantCaret(t, e, result)
				}
			})
		}
	}
}

func TestBeatEnterErasesSelectionInTheSameUndoStep(t *testing.T) {
	for _, mode := range []Mode{Writing, Performance} {
		for _, ctrl := range []bool{false, true} {
			e := NewEditor("a: 甲删乙 .voice(x)\r\n  @ja: 訳")
			e.SetMode(mode)
			gotoField(t, e, 0, BodyField, len("甲删"))
			e.SetCursor(Position{Block: e.Cursor.Block, Field: BodyField, Offset: len("甲")}, true)
			cursor, anchor := e.Cursor, e.Anchor
			e.Handle(KeyInput{Key: Enter, Ctrl: ctrl})
			want, field := "a: 甲 .voice(x)\r\n  @ja: 訳\r\n: 乙", SpeakerField
			if ctrl {
				want, field = "a: 甲 .voice(x)\r\n  @ja: 訳\r\na: 乙", BodyField
			}
			wantText(t, e, want)
			if e.Cursor.Field != field || e.Cursor.Offset != 0 {
				t.Fatalf("mode %d, Ctrl=%t: wrong split cursor %+v", mode, ctrl, e.Cursor)
			}
			if !e.Undo() || e.CanUndo() {
				t.Fatal("selection replacement must be one undo step")
			}
			wantText(t, e, "a: 甲删乙 .voice(x)\r\n  @ja: 訳")
			if e.Anchor != anchor || e.Cursor != cursor {
				t.Fatalf("undo did not restore the selection: %+v to %+v", e.Anchor, e.Cursor)
			}
		}
	}
}

func TestNarrationDraftNavigationAndBranchExit(t *testing.T) {
	const source = "#choice\n  * [前へ]\n    : 続き\n: 外"
	for _, mode := range []Mode{Writing, Performance} {
		for _, back := range []KeyInput{{Key: Tab, Shift: true}, {Key: Backspace}} {
			for _, exit := range []KeyInput{{Key: Enter}, {Key: Tab, Shift: true}} {
				e := NewEditor(source)
				e.SetMode(mode)
				gotoField(t, e, 2, BodyField, len("続き"))
				key(e, Enter)
				draft := activeBlock(t, e)
				e.Handle(KeyInput{Key: Enter, Ctrl: true})
				if activeBlock(t, e).ID != draft.ID || e.Cursor.Field != BodyField || e.draft.option != 1 {
					t.Fatalf("mode %d: Ctrl+Enter left the draft body or branch", mode)
				}
				e.Handle(back)
				if e.Cursor.Field != SpeakerField || e.draft.option != 1 || e.Cursor.Block != draft.ID {
					t.Fatalf("mode %d: %+v did not go to the speaker in the same draft", mode, back)
				}
				e.Handle(exit)
				if e.draft == nil || e.draft.option != -1 || e.draft.id != draft.ID {
					t.Fatalf("mode %d: %+v did not exit from the draft speaker field", mode, exit)
				}
				wantText(t, e, source)
			}
		}
		e := NewEditor(source)
		e.SetMode(mode)
		gotoField(t, e, 2, BodyField, len("続き"))
		key(e, Enter)
		key(e, Enter)
		if e.draft == nil || e.draft.option != -1 {
			t.Fatalf("mode %d: Enter from the draft body did not exit", mode)
		}
		wantText(t, e, source)
	}
}

func TestGhostSpeakerEnterTabAndCandidates(t *testing.T) {
	const source = "@speaker a: zh=甲\n@speaker b: zh=乙\na: 台词"
	for _, mode := range []Mode{Writing, Performance} {
		for _, command := range []Key{Tab, Enter} {
			for _, candidates := range []bool{false, true} {
				e := NewEditor(source)
				e.SetMode(mode)
				gotoField(t, e, 2, BodyField, len("台词"))
				key(e, Enter)
				if e.GhostSpeaker() != "a" || e.CanUndo() {
					t.Fatal("the draft did not offer its source speaker ID")
				}
				if candidates {
					e.Handle(KeyInput{Key: Down, Alt: true})
					key(e, Down)
					if e.GhostSpeaker() != "" || e.Candidates[e.Candidate].ID != "b" {
						t.Fatal("open candidate list did not take priority")
					}
				}
				key(e, command)
				if e.Cursor.Field != BodyField || e.Cursor.Offset != 0 {
					t.Fatalf("mode %d: %+v did not enter the body", mode, command)
				}
				switch {
				case candidates:
					wantText(t, e, source+"\nb: ")
				case command == Tab:
					wantText(t, e, source+"\na: ")
				default:
					wantText(t, e, source)
					if !activeBlock(t, e).Draft || e.CanUndo() {
						t.Fatal("Enter materialized a draft or added an undo step")
					}
					continue
				}
				if !e.Undo() || e.CanUndo() {
					t.Fatal("speaker acceptance must undo in one step")
				}
				wantText(t, e, source)
			}
		}
	}
}

func TestGhostSpeakerScopeAndExistingNarration(t *testing.T) {
	for _, tc := range []struct {
		source string
		line   int
		want   string
	}{
		{"=== 节 ===\n  actor: 台词\n// 说明\n\n  #.wait(1)\n  : 接着", 5, "actor"},
		{"actor: 台词\n: 动作\n#.wait(1)\n: 接着", 3, ""},
		{"actor: 台词\n=== 节 ===\n  : 动作", 2, ""},
		{"=== 节 ===\n  actor: 台词\n: 根", 2, ""},
		{"#choice\n  * [甲]\n    actor: 台词\n  * [乙]\n    : 动作", 4, ""},
		{"#choice\n  * [甲]\n    actor: 台词\n: 分支之后", 3, ""},
		{"  actor: 台词\n: 动作\n  : 接着", 2, ""},
	} {
		for _, mode := range []Mode{Writing, Performance} {
			e := NewEditor(tc.source)
			e.SetMode(mode)
			gotoField(t, e, tc.line, SpeakerField, 0)
			if ghost := e.GhostSpeaker(); ghost != tc.want {
				t.Fatalf("mode %d, %q: ghost = %q, want %q", mode, tc.source, ghost, tc.want)
			}
		}
	}
	for _, command := range []Key{Enter, Tab} {
		const source = "actor：台词\r\n动作 .voice(x)\r\n  @ja: 訳"
		e := NewEditor(source)
		gotoField(t, e, 1, SpeakerField, 0)
		key(e, command)
		if e.Cursor.Field != BodyField || e.Cursor.Offset != 0 {
			t.Fatalf("wrong position in existing beat: %+v", e.Cursor)
		}
		if command == Tab {
			wantText(t, e, "actor：台词\r\nactor: 动作 .voice(x)\r\n  @ja: 訳")
			if !e.Undo() || e.CanUndo() {
				t.Fatal("converting narration must undo in one step")
			}
		}
		wantText(t, e, source)
	}
}

func TestBeatKeyModifiersAndCompositionPreserveTheSelection(t *testing.T) {
	for _, mode := range []Mode{Writing, Performance} {
		for _, field := range []Field{BodyField, SpeakerField} {
			const source = "actor: 甲乙"
			e := NewEditor(source)
			e.SetMode(mode)
			gotoField(t, e, 0, field, 0)
			end := e.atEnd(e.Cursor)
			e.SetCursor(end, true)
			cursor, anchor := e.Cursor, e.Anchor
			for _, input := range []KeyInput{
				{Key: Enter, Shift: true}, {Key: Enter, Alt: true},
				{Key: Enter, Ctrl: true, Shift: true}, {Key: Tab, Ctrl: true},
				{Key: Enter, Composing: true}, {Key: Enter, Ctrl: true, Composing: true}, {Key: Tab, Composing: true},
			} {
				if handled := e.Handle(input); handled == input.Composing {
					t.Fatalf("mode %d: unexpected handling of %+v", mode, input)
				}
				if e.Cursor != cursor || e.Anchor != anchor || e.draft != nil || e.CanUndo() {
					t.Fatalf("mode %d: %+v changed the selection or history", mode, input)
				}
				wantText(t, e, source)
			}
		}
	}
}

func TestPerformanceShiftTabFromBodyKeepsIndentation(t *testing.T) {
	const source = "=== 节 ===\n  a: 甲\n  b: 乙"
	e := NewEditor(source)
	e.SetMode(Performance)
	gotoField(t, e, 1, BodyField, 0)
	e.SetCursor(Position{Block: e.SourceLineID(2), Field: BodyField, Offset: len("乙")}, true)
	e.Handle(KeyInput{Key: Tab, Shift: true})
	wantText(t, e, source)
	wantCaret(t, e, Position{Block: e.SourceLineID(2), Field: SpeakerField, Offset: len("b")})
	if e.CanUndo() {
		t.Fatal("Shift+Tab rewrote the selected beats")
	}
}

func TestErasingSpeakerTreatsEmptyFieldLikeArrival(t *testing.T) {
	const source = "@speaker alice: zh=爱丽丝\n@speaker bob: zh=鲍勃\nalice: 前一句\nbob: 现在"
	for _, mode := range []Mode{Writing, Performance} {
		for _, selection := range []bool{false, true} {
			e := NewEditor(source)
			e.SetMode(mode)
			gotoField(t, e, 3, SpeakerField, 0)
			if selection {
				typed(e, "ali")
				key(e, Backspace)
				if !e.SpeakerTyping || e.Candidate < 0 {
					t.Fatal("partially deleting the name should keep matching")
				}
				e.SetCursor(Position{Block: e.Cursor.Block, Field: SpeakerField}, true)
			}
			key(e, Delete)
			if e.SpeakerTyping || e.Candidate >= 0 || len(e.Candidates) != 0 || e.GhostSpeaker() != "alice" {
				t.Fatalf("mode %d, selection %v: cleared speaker stayed in typing mode", mode, selection)
			}
			wantText(t, e, "@speaker alice: zh=爱丽丝\n@speaker bob: zh=鲍勃\nalice: 前一句\n: 现在")
			key(e, Tab)
			wantText(t, e, "@speaker alice: zh=爱丽丝\n@speaker bob: zh=鲍勃\nalice: 前一句\nalice: 现在")
		}
	}
}
