package ktory

import (
	"slices"
	"strings"
	"testing"
)

func TestLoopChoiceAndRepeatOptionInsertion(t *testing.T) {
	for _, prefix := range []string{"+", "＋"} {
		t.Run(prefix, func(t *testing.T) {
			e := NewEditor("")
			typed(e, prefix)
			block := choiceDraft(t, e, FlowChoice, "")
			if !block.RepeatOption {
				t.Fatal("repeat icon metadata missing before commit")
			}
			typed(e, "再次")
			key(e, Enter)
			wantText(t, e, "#choice\n  + [再次]")
			if !e.Undo() || e.Undo() {
				t.Fatal("adding the first option should be one undo")
			}
			wantText(t, e, "")
		})
	}

	const source = "#choice\n  * [第一项]\n    : 分支"
	for _, entry := range []string{"+", "＋", "/"} {
		t.Run("sibling "+entry, func(t *testing.T) {
			e := NewEditor(source)
			gotoField(t, e, 2, BodyField, len("分支"))
			key(e, Enter)
			e.Handle(KeyInput{Key: Tab, Shift: true})
			typed(e, entry)
			if entry == "/" {
				key(e, Down)
				key(e, Enter)
			}
			if block := choiceDraft(t, e, FlowRepeatOption, ""); !block.RepeatOption {
				t.Fatal("new sibling is missing the repeat icon")
			}
			typed(e, "再次")
			key(e, Enter)
			wantText(t, e, source+"\n  + [再次]")
			if !e.Undo() || e.Undo() {
				t.Fatal("adding a sibling should be one undo")
			}
			wantText(t, e, source)
		})
	}
	for _, prefix := range []string{"+", "＋"} {
		e := NewEditor(source + "\n    : 还有一拍")
		gotoField(t, e, 2, BodyField, len("分支"))
		key(e, Enter)
		e.Handle(KeyInput{Key: Tab, Shift: true})
		typed(e, prefix)
		if e.choiceInput() || e.Cursor.Field != SpeakerField {
			t.Fatal("a plus in the middle must follow the normal speaker rules")
		}
	}
}

func TestChoiceLoopTagsAndToggleUndo(t *testing.T) {
	for _, test := range []struct {
		tag   string
		limit int
	}{{".loop", 0}, {".loop()", 0}, {".loop(3)", 3}, {".loop(count=3)", 3}, {".LOOP(0)", 1}} {
		t.Run(test.tag, func(t *testing.T) {
			const rest = ".bar(\".loop\")  // keep\r\n  * [离开] -> break\r\n"
			before := "\ufeff#choice.foo" + test.tag + rest
			e := NewEditor(before)
			gotoField(t, e, 1, OptionField, 0)
			if group := e.structure.groups[0]; !group.loop || group.loopLimit != test.limit {
				t.Fatalf("loop tags = %+v", group)
			}
			if !e.ToggleChoiceLoop() {
				t.Fatal("missing loop toggle")
			}
			wantText(t, e, "\ufeff#choice.foo"+rest)
			if !e.ToggleRepeatOption() {
				t.Fatal("missing repeat toggle")
			}
			wantText(t, e, "\ufeff#choice.foo"+strings.Replace(rest, "*", "+", 1))
			if !e.Undo() {
				t.Fatal("missing option undo")
			}
			wantText(t, e, "\ufeff#choice.foo"+rest)
			if !e.Undo() || e.Undo() {
				t.Fatal("missing one-step loop undo")
			}
			wantText(t, e, before)
		})
	}
}

func TestChoiceTogglesOnUncommittedOptions(t *testing.T) {
	e := NewEditor("")
	typed(e, "/")
	key(e, Down)
	key(e, Enter)
	choiceDraft(t, e, FlowLoopChoice, "")
	if marker := e.Blocks[0]; marker.Choice != ChoiceStart || !marker.ChoiceLoop {
		t.Fatalf("loop draft not projected: %+v", marker)
	}
	if !e.ToggleChoiceLoop() || !e.ToggleRepeatOption() {
		t.Fatal("new choice has no toggles")
	}
	typed(e, "未提交")
	if !e.Undo() || activeBlock(t, e).RepeatOption || !e.Undo() || !e.Blocks[0].ChoiceLoop || !e.Redo() || !e.Redo() {
		t.Fatal("pending toggles did not undo and redo in order")
	}
	choiceDraft(t, e, FlowLoopChoice, "未提交")
	wantText(t, e, "")
	key(e, Enter)
	wantText(t, e, "#choice\n  + [未提交]")
	if !e.Undo() || e.Undo() {
		t.Fatal("committing the option should be one source edit")
	}

	const original = "#choice.foo\n  * [已有]\n    : 分支"
	e = NewEditor(original)
	gotoField(t, e, 2, BodyField, len("分支"))
	key(e, Enter)
	e.Handle(KeyInput{Key: Tab, Shift: true})
	typed(e, "*")
	typed(e, "新选项")
	if !e.ToggleRepeatOption() || !e.ToggleChoiceLoop() {
		t.Fatal("sibling draft does not expose both toggles")
	}
	wantText(t, e, strings.Replace(original, "#choice.foo", "#choice.foo.loop", 1))
	if !e.Undo() || !activeBlock(t, e).RepeatOption || !e.Undo() || activeBlock(t, e).RepeatOption ||
		!e.Redo() || !e.Redo() {
		t.Fatal("source and pending changes did not undo and redo in order")
	}
	key(e, Enter)
	wantText(t, e, "#choice.foo.loop\n  * [已有]\n    : 分支\n  + [新选项]")
	if !e.Undo() || !e.Undo() || e.Undo() {
		t.Fatal("expect one undo for the insertion and one for the existing header")
	}
	wantText(t, e, original)
}

func TestBreakInsideOrdinaryChoiceNestedInLoop(t *testing.T) {
	const source = "#choice.loop\n  + [外]\n    #choice.foo\n      * [内]\n        : 内容\n        -> Other\n=== Other ===\n  : 末尾"
	e := NewEditor(source)
	gotoField(t, e, 4, BodyField, len("内容"))
	if !e.ToggleChoiceLoop() {
		t.Fatal("nested choice has no toggle")
	}
	wantText(t, e, strings.Replace(source, "#choice.foo", "#choice.foo.loop", 1))
	if !e.Undo() {
		t.Fatal("cannot restore the ordinary inner choice")
	}
	gotoField(t, e, 5, StopField, 0)
	key(e, Enter)
	typed(e, "/")
	rows, _ := e.FlowCandidates()
	want := []FlowKind{FlowChoiceOption, FlowRepeatOption, FlowChoice, FlowLoopChoice, FlowSection, FlowBreak, FlowJump, FlowCall}
	got := make([]FlowKind, len(rows))
	for i, row := range rows {
		got[i] = row.Kind
	}
	if !slices.Equal(got, want) || rows[5].Label != "退出循环" || rows[5].Hint != "-> break" {
		t.Fatalf("loop branch insert list = %+v", rows)
	}
	e.AcceptFlowCandidate(5)
	wantText(t, e, strings.Replace(source, "=== Other", "        -> break\n=== Other", 1))
	if block := activeBlock(t, e); !block.Draft || e.Cursor.Field != SpeakerField || block.Line.Indent != 8 {
		t.Fatalf("exit does not strand a name field and should leave a draft: %+v", block)
	}
	if !e.Undo() || e.Undo() {
		t.Fatal("exit should undo once")
	}
	wantText(t, e, source)

	for _, filter := range []string{"", "break", "br", "退出"} {
		for _, editing := range []bool{false, true} {
			e = NewEditor(source)
			gotoField(t, e, 5, StopField, 0)
			if editing {
				key(e, Rename)
			} else {
				key(e, Enter)
				typed(e, "->")
			}
			if filter != "" {
				typed(e, filter)
			}
			rows, _ := e.FlowCandidates()
			if len(rows) == 0 || rows[len(rows)-1].Label != "⤴ 退出循环" {
				t.Fatalf("filter %q (editing %v) = %+v", filter, editing, rows)
			}
		}
	}
}
