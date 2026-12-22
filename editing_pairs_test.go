package ktory

import (
	"strings"
	"testing"
	"time"
)

func TestEditorPairActionsAndUndo(t *testing.T) {
	const source = ": 前 .voice(take)\r\n  @ja: 訳\r\n#.next"
	e := NewEditor(source)
	gotoField(t, e, 0, BodyField, len("前"))
	at := time.Unix(1, 0)
	e.Type("文", at)
	e.Type("（", at.Add(10*time.Millisecond))
	wantText(t, e, ": 前文（） .voice(take)\r\n  @ja: 訳\r\n#.next")
	if e.Cursor.Offset != len("前文（") || e.Anchor != e.Cursor {
		t.Fatalf("autocompletion caret = %+v, anchor = %+v", e.Cursor, e.Anchor)
	}
	e.Type(")", at.Add(20*time.Millisecond))
	if e.Cursor.Offset != len("前文（）") {
		t.Fatalf("skip caret = %+v", e.Cursor)
	}
	if !e.Undo() {
		t.Fatal("auto-completion did not produce an undo step")
	}
	wantText(t, e, strings.Replace(source, "前", "前文", 1))
	if !e.Redo() {
		t.Fatal("auto-completion could not be redone")
	}
	key(e, Left)
	e.Type("続", at.Add(30*time.Millisecond))
	wantText(t, e, ": 前文（続） .voice(take)\r\n  @ja: 訳\r\n#.next")
	key(e, Delete)
	if e.PairHints().Deletion == nil {
		t.Fatal("first Delete did not frame the two symbols")
	}
	e.ReleaseKey(Backspace)
	e.Handle(KeyInput{Key: Delete, Repeat: true})
	key(e, Delete)
	wantText(t, e, ": 前文（続） .voice(take)\r\n  @ja: 訳\r\n#.next")
	e.ReleaseKey(Delete)
	key(e, Delete)
	wantText(t, e, ": 前文続 .voice(take)\r\n  @ja: 訳\r\n#.next")
	if e.Cursor.Offset != len("前文続") {
		t.Fatalf("deletion caret = %+v", e.Cursor)
	}
	jumps, deletions := e.PairActions()
	if jumps != 0 || deletions != 1 {
		t.Fatalf("pair actions = %d, %d", jumps, deletions)
	}
	if !e.Undo() {
		t.Fatal("pair deletion did not produce an undo step")
	}
	wantText(t, e, ": 前文（続） .voice(take)\r\n  @ja: 訳\r\n#.next")
	if e.PairHints().Deletion != nil {
		t.Fatal("undo restored a transient deletion confirmation")
	}
}

func TestEditorPairCompositionAndCancellation(t *testing.T) {
	e := NewEditor(": 「文」\n: （別）")
	gotoField(t, e, 0, BodyField, len("「"))
	key(e, Backspace)
	if e.PairHints().Deletion == nil {
		t.Fatal("missing confirmation")
	}
	if !e.Handle(KeyInput{Key: Escape}) || e.PairHints().Deletion != nil || e.Cursor.Offset != len("「") {
		t.Fatal("Escape should only close the confirmation")
	}
	key(e, Backspace)
	key(e, Right)
	if e.PairHints().Deletion != nil || e.Cursor.Offset != len("「文") {
		t.Fatal("Right did not cancel the frame and move the caret")
	}
	key(e, Delete)
	e.SetCursor(e.Cursor, false)
	if e.PairHints().Deletion != nil {
		t.Fatal("clicking at the same caret location left the frame active")
	}
	key(e, Delete)
	gotoField(t, e, 1, BodyField, len("（"))
	if e.PairHints().Deletion != nil {
		t.Fatal("changing fields left the confirmation active")
	}
	gotoField(t, e, 0, BodyField, len("「文"))
	key(e, Delete)
	e.SetMode(Performance)
	if e.PairHints().Deletion != nil {
		t.Fatal("changing view left the confirmation active")
	}
	key(e, Delete)
	e.SetComposing("仮")
	if e.PairHints().Deletion != nil || e.PairHints().Tab != nil || e.Handle(KeyInput{Key: Tab, Composing: true}) {
		t.Fatal("composition left a hint or dispatched Tab")
	}
	wantText(t, e, ": 「文」\n: （別）")
	e.SetComposing("")
	gotoField(t, e, 0, BodyField, len("「文」"))
	e.ReplaceWithinCell(e.Cursor.Offset, e.Cursor.Offset, "《", time.Time{})
	wantText(t, e, ": 「文」《》\n: （別）")
	e.ReplaceWithinCell(e.Cursor.Offset, e.Cursor.Offset, "「文", time.Time{})
	wantText(t, e, ": 「文」《「文》\n: （別）")
}

func TestEditorPairDeletionOfUnmatchedSymbolAndSelection(t *testing.T) {
	e := NewEditor(": 「文")
	gotoField(t, e, 0, BodyField, len("「"))
	key(e, Backspace)
	wantText(t, e, ": 文")
	e = NewEditor(": 「文」")
	gotoField(t, e, 0, BodyField, len("「"))
	end := e.Cursor
	end.Offset = len("「文")
	e.SetCursor(end, true)
	key(e, Delete)
	wantText(t, e, ": 「」")
	if e.PairHints().Deletion != nil {
		t.Fatal("deleting an existing selection opened confirmation")
	}
}

func TestEditorPairDeletionOverridesAndEmptyUndo(t *testing.T) {
	for _, test := range []struct {
		name, body, prefix, after string
		key                       Key
		shift                     bool
	}{
		{"empty Backspace", "前「」後", "前「", "前後", Backspace, false},
		{"empty Delete", "前「」後", "前「", "前後", Delete, false},
		{"Shift Backspace", "前「文」後", "前「", "前文」後", Backspace, true},
		{"Shift Delete", "前「文」後", "前「文", "前「文後", Delete, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			e := NewEditor(": " + test.body)
			gotoField(t, e, 0, BodyField, len(test.prefix))
			e.Handle(KeyInput{Key: test.key, Shift: test.shift})
			wantText(t, e, ": "+test.after)
			if e.PairHints().Deletion != nil || !e.Undo() {
				t.Fatal("expected one immediate, undoable deletion")
			}
			wantText(t, e, ": "+test.body)
			if e.Undo() {
				t.Fatal("the delete created more than one undo step")
			}
		})
	}
}

func TestEditorPairSelectionIMECommit(t *testing.T) {
	for _, test := range []struct {
		input, after string
		wrap         bool
	}{
		{"「", ": 前「選択」後", true}, {"”", ": 前“選択”後", true}, {"確定", ": 前確定後", false},
	} {
		t.Run(test.input, func(t *testing.T) {
			const source = ": 前選択後"
			e := NewEditor(source)
			gotoField(t, e, 0, BodyField, len("前選択"))
			start := e.Cursor
			start.Offset = len("前")
			e.SetCursor(start, true)
			cursor, anchor := e.Cursor, e.Anchor
			e.SetComposing("仮")
			wantText(t, e, source)
			if e.Cursor != cursor || e.Anchor != anchor || e.Copy() != "選択" {
				t.Fatal("composition changed the original selection")
			}
			e.CommitWithinCell(cursor.Offset, anchor.Offset, test.input, time.Time{})
			wantText(t, e, test.after)
			if test.wrap {
				if e.Copy() != "選択" || e.Cursor.Offset >= e.Anchor.Offset {
					t.Fatal("the wrap did not keep the original reversed selection")
				}
			} else if e.Cursor != e.Anchor {
				t.Fatal("ordinary IME text did not replace the selection")
			}
			if !e.Undo() || e.Text != source || e.Undo() {
				t.Fatal("selection commit did not create exactly one undo step")
			}
		})
	}
}

func TestEditorPairIMECommitAndUndo(t *testing.T) {
	const source = ": 「前」"
	e := NewEditor(source)
	gotoField(t, e, 0, BodyField, len("「前"))
	e.SetComposing("こんにちは")
	e.CommitText("こんにちは」", time.Time{})
	wantText(t, e, ": 「前こんにちは」")
	if e.Cursor.Offset != len("「前こんにちは」") || !e.Undo() || e.Text != source || e.Undo() {
		t.Fatal("IME commit that skipped the closer must be one edit with the caret past the closer")
	}
	e.CommitText("」", time.Time{})
	if e.Cursor.Offset != len("「前」") || e.Undo() {
		t.Fatal("a one-symbol skip should move the caret without an undo entry")
	}
	for _, test := range []struct{ input, want, caret string }{
		{"「いつまでも", "「前」「いつまでも」", "「前」「いつまでも"},
		{"”", "「前」“”", "「前」“"},
	} {
		e.CommitText(test.input, time.Time{})
		wantText(t, e, ": "+test.want)
		if e.Cursor.Offset != len(test.caret) || !e.Undo() || e.Text != source || e.Undo() {
			t.Fatal("IME completion must be one undo step with the caret before the closer")
		}
	}
}

func TestEditorPairHintDistance(t *testing.T) {
	e := NewEditor(": 「一二三四五」")
	gotoField(t, e, 0, BodyField, len("「"))
	if e.PairHints().Tab != nil {
		t.Fatal("five characters from the closer showed a hint")
	}
	key(e, Right)
	if hint := e.PairHints(); hint.Tab == nil || hint.TabClose.Offset != len("「一二三四五") {
		t.Fatalf("four characters from the closer showed the wrong hint: %+v", hint)
	}
	key(e, Tab)
	if e.Cursor.Offset != len("「一二三四五」") {
		t.Fatal("jump did not land just past the closer")
	}
}

func TestEditorPairsUseOnlyTheActiveEditableField(t *testing.T) {
	const source = "actor: 一（ .voice(x)\n  @ja: 二）\n#.next"
	e := NewEditor(source)
	gotoField(t, e, 0, BodyField, len("一（"))
	if e.PairHints().Tab != nil {
		t.Fatal("the writing-body pair matched across fields or hidden text")
	}
	key(e, Backspace)
	wantText(t, e, "actor: 一 .voice(x)\n  @ja: 二）\n#.next")
	gotoField(t, e, 0, SpeakerField, 0)
	typed(e, "(")
	if strings.Contains(e.Text, "()") || e.PairHints().Tab != nil {
		t.Fatal("speaker entry triggered pairs")
	}
	e = NewEditor("#.wait")
	e.SetMode(Performance)
	gotoField(t, e, 0, RawField, len("#.wait"))
	typed(e, "(")
	wantText(t, e, "#.wait()")
	if e.PairHints().Tab != nil {
		t.Fatal("an empty pair showed a Tab hint")
	}
	typed(e, "字")
	if e.PairHints().Tab == nil || e.PairHints().TabOpen.Offset != len("#.wait") {
		t.Fatalf("performance raw Tab hint = %+v", e.PairHints())
	}
	key(e, Tab)
	if e.Cursor.Offset != len("#.wait(字)") || e.PairHints().Tab != nil {
		t.Fatal("performance raw Tab did not step over the closer")
	}
	key(e, Left)
	e.CommitText("笑）", time.Time{})
	wantText(t, e, "#.wait(字笑)")
	if e.Cursor.Offset != len("#.wait(字笑)") {
		t.Fatalf("performance raw IME commit did not cross the closer: %+v", e.Cursor)
	}
}

func TestEditorPairsInWritingOptions(t *testing.T) {
	const source = "@defaultLang: zh\n#choice\n  * [@zh: \"第一\"] .next\n    [@ja: \"別\"]\n  * [普通]\n  * [@ja: \"原文\"]\n    [@zh: \"第三\"]\n"
	e := NewEditor(source)
	gotoField(t, e, 2, OptionField, len("第一"))
	typed(e, `"`)
	// A straight quote immediately after a Unicode letter is ordinary input.
	escaped := strings.Replace(source, "第一", `第一\"`, 1)
	wantText(t, e, escaped)
	key(e, Backspace)
	wantText(t, e, source)
	typed(e, "[")
	safe := strings.Replace(source, "第一", "第一[", 1)
	wantText(t, e, safe)
	if failure := changedFragment(protectedFragments(source), protectedFragments(e.Text)); failure != "" {
		t.Fatal(failure)
	}
	gotoField(t, e, 2, OptionField, 0)
	p := e.Cursor
	p.Offset = len("第一")
	e.SetCursor(p, true)
	typed(e, "[")
	wantText(t, e, safe)
	if e.Copy() != "第一" {
		t.Fatal("an unsupported inline bracket wrap discarded its selection")
	}
	typed(e, "]")
	wantText(t, e, safe)
	if e.Copy() != "第一" {
		t.Fatal("a stray closing bracket discarded the inline option selection")
	}
	typed(e, `"`)
	quoted := strings.Replace(safe, "第一", `"第一"`, 1)
	wantText(t, e, quoted)
	if e.Copy() != "第一" {
		t.Fatalf("the localized option selection did not remain on the original text, copy = %q", e.Copy())
	}
	gotoField(t, e, 4, OptionField, 0)
	p = e.Cursor
	p.Offset = len("普通")
	e.SetCursor(p, true)
	typed(e, `"`)
	wantText(t, e, strings.Replace(quoted, "[普通]", `[""普通""]`, 1))
	if e.Copy() != "普通" {
		t.Fatalf("the option selection did not remain on the original text, copy = %q", e.Copy())
	}
	gotoField(t, e, 5, OptionField, len("第三"))
	typed(e, "[")
	cell, _ := e.positionCell(e.Cursor)
	if cell.Text != "第三[]" || e.PairHints().Tab != nil {
		t.Fatalf("standalone option cell = %q, hint = %+v", cell.Text, e.PairHints())
	}
	typed(e, "字")
	if hint := e.PairHints(); hint.Tab == nil || hint.TabClose.Offset != len("第三[字") {
		t.Fatalf("standalone nonempty option hint = %+v", hint)
	}
}

func TestEditorPairsInTranslationFields(t *testing.T) {
	const source = "@defaultLang: zh\n@speaker id: zh=主角\nid: 原文\n  @ja: （訳）\n: 終"
	e := translationEditor(source, "zh", "ja")
	name := translationRow(t, e, SpeakerDeclaration, "主角")
	beat := translationRow(t, e, Dialogue, "原文")
	last := translationRow(t, e, Narration, "終")
	selectTranslation(t, e, name)
	typed(e, `"`)
	cell, _ := e.positionCell(e.Cursor)
	if cell.Text != `""` || e.Cursor.Offset != 1 {
		t.Fatalf("translation name cell = %q, caret = %+v", cell.Text, e.Cursor)
	}
	typed(e, "名前")
	typed(e, `"`)
	wantText(t, e, strings.Replace(source, "zh=主角", `zh=主角 | ja=""名前""`, 1))
	e.CommitText("「別|名", time.Time{})
	cell, _ = e.positionCell(e.Cursor)
	if cell.Text != `"名前"「別名」` || e.Cursor.Offset != len(`"名前"「別名`) {
		t.Fatalf("translation name multi-symbol completion = %q, caret = %+v", cell.Text, e.Cursor)
	}
	selectTranslation(t, e, beat)
	p := e.Cursor
	p.Offset = len("（訳")
	e.SetCursor(p, false)
	key(e, Tab)
	if e.Cursor.Block != beat.ID || e.Cursor.Offset != len("（訳）") {
		t.Fatalf("translation Tab did not exit the pair first: %+v", e.Cursor)
	}
	key(e, Tab)
	if e.Cursor.Block != last.ID || e.Cursor.Offset != 0 {
		t.Fatalf("translation Tab did not advance to the next field: %+v", e.Cursor)
	}
	if jumps, _ := e.PairActions(); jumps != 1 {
		t.Fatalf("paired Tab jumps = %d", jumps)
	}
}
