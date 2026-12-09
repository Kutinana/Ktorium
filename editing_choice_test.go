package ktory

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func choiceDraft(t *testing.T, e *Editor, kind FlowKind, text string) Block {
	t.Helper()
	block := activeBlock(t, e)
	cell, editable := block.Cell(OptionField)
	if !block.Draft || block.Kind != Option || block.Flow != kind || !editable || !cell.Editable ||
		cell.Text != text || e.Cursor.Field != OptionField {
		t.Fatalf("choice draft = %#v, cursor = %#v, want %q (%d)", block, e.Cursor, text, kind)
	}
	return block
}

func TestWritingChoiceGroupAndBranches(t *testing.T) {
	e := NewEditor("")
	originalDraft := activeBlock(t, e)
	typed(e, "/")
	key(e, Enter)
	provisional := choiceDraft(t, e, FlowChoice, "")
	if provisional.ID != originalDraft.ID || provisional.LineIndex != originalDraft.LineIndex ||
		len(e.Blocks) != 3 || e.Blocks[0].Choice != ChoiceStart || e.Blocks[2].Choice != ChoiceEnd {
		t.Fatalf("in-place group projection = %#v", e.Blocks)
	}
	key(e, Enter)
	if e.FlowRejected() != 1 {
		t.Fatal("an empty choice did not trigger the rejection animation")
	}
	choiceDraft(t, e, FlowChoice, "")
	typed(e, "请他上来")
	wantText(t, e, "")
	if len(e.past) != 0 {
		t.Fatal("temporary editing created an undo step")
	}
	key(e, Enter)
	wantText(t, e, "#choice\n  * [请他上来]")
	branch := activeBlock(t, e)
	if !branch.Draft || e.Cursor.Field != SpeakerField || branch.Line.Indent != 4 || branch.Depth != 1 ||
		e.SourceLineIndex(provisional.ID) != 1 {
		t.Fatalf("first branch draft = %#v, cursor %#v", branch, e.Cursor)
	}
	key(e, Enter)
	if e.Cursor != (Position{Block: branch.ID, Field: BodyField}) {
		t.Fatalf("Enter in blank branch = %#v", e.Cursor)
	}
	typed(e, "让他登船。")
	key(e, Enter)
	e.Handle(KeyInput{Key: Tab, Shift: true})
	typed(e, "*")
	sibling := choiceDraft(t, e, FlowChoiceOption, "")
	if sibling.Line.Indent != 2 || sibling.Depth != 1 || e.Blocks[e.blockIndex[sibling.ID]-1].Choice != ChoiceGap {
		t.Fatalf("sibling draft = %#v, projection = %#v", sibling, e.Blocks)
	}
	typed(e, "说不用了")
	key(e, Enter)
	if block := activeBlock(t, e); !block.Draft || block.Line.Indent != 4 || e.Cursor.Field != SpeakerField {
		t.Fatalf("second branch draft = %#v, cursor %#v", block, e.Cursor)
	}
	key(e, Enter)
	typed(e, "我们离开。")
	key(e, Enter)
	key(e, Enter)
	if block := activeBlock(t, e); !block.Draft || block.Depth != 0 || block.Line.Indent != 0 || e.draft.option != -1 {
		t.Fatalf("exit at branch end = %#v", block)
	}
	const first = "#choice\n  * [请他上来]\n    : 让他登船。"
	const both = first + "\n  * [说不用了]\n    : 我们离开。"
	wantText(t, e, both)
	if len(e.structure.groups) != 1 || !slices.Equal(e.structure.groups[0].options, []int{1, 3}) {
		t.Fatalf("options = %#v", e.structure.groups)
	}
	if !e.Undo() || e.Text != first+"\n  * [说不用了]" || !e.Undo() || e.Text != first ||
		!e.Undo() || e.Text != "#choice\n  * [请他上来]" || !e.Undo() || e.Text != "" || e.Undo() {
		t.Fatalf("expected one undo for each option and each branch text, remaining source = %q", e.Text)
	}
}

func TestWritingChoiceShortcutsAndSharedInsertionList(t *testing.T) {
	for _, text := range []string{"*", "＊"} {
		t.Run(text, func(t *testing.T) {
			e := NewEditor("")
			e.CommitText(text, time.Time{})
			choiceDraft(t, e, FlowChoice, "")
		})
	}
	for _, text := range []string{"/", "／"} {
		t.Run(text, func(t *testing.T) {
			e := NewEditor("")
			e.CommitText(text, time.Time{})
			rows, selected := e.FlowCandidates()
			if selected != 0 || !slices.Equal(rows, e.InsertionCandidates()) || rows[0].Label != "新建选项组" || rows[0].Hint != "*" {
				t.Fatalf("insert rows = %#v, selected %d", rows, selected)
			}
			key(e, Enter)
			choiceDraft(t, e, FlowChoice, "")
		})
	}
	const source = "#choice\n  * [旧选项]\n    : 一\n    : 二\n  * [另一个选项]\n    : 三"
	e := NewEditor(source)
	gotoField(t, e, 2, BodyField, len("一"))
	key(e, Enter)
	e.Handle(KeyInput{Key: Tab, Shift: true})
	typed(e, "*")
	if e.choiceInput() || e.Cursor.Field != SpeakerField {
		t.Fatalf("star in the middle opened a choice: %#v", e.Cursor)
	}
	typed(e, "/")
	rows, _ := e.FlowCandidates()
	if len(rows) != 5 || rows[0].Kind != FlowChoice || rows[0].Hint != "*" {
		t.Fatalf("branch middle insert rows = %#v", rows)
	}
	key(e, Enter)
	choiceDraft(t, e, FlowChoice, "")
	typed(e, "嵌套")
	key(e, Enter)
	wantText(t, e, strings.Replace(source, "    : 二", "    #choice\n      * [嵌套]\n    : 二", 1))
	if len(e.structure.groups) != 2 {
		t.Fatalf("nested group projection = %#v", e.structure.groups)
	}
	e = NewEditor(source)
	gotoField(t, e, 2, BodyField, len("一"))
	key(e, Enter)
	e.Handle(KeyInput{Key: Tab, Shift: true})
	typed(e, "＊")
	if e.choiceInput() || activeBlock(t, e).Line.Speaker != "＊" {
		t.Fatalf("ordinary speaker input in the branch middle = %#v", activeBlock(t, e))
	}
	e = NewEditor(source)
	gotoField(t, e, 3, BodyField, len("二"))
	menu := e.InsertionCandidates()
	key(e, Enter)
	e.Handle(KeyInput{Key: Tab, Shift: true})
	typed(e, "/")
	popup, selected := e.FlowCandidates()
	if selected != 0 || !slices.Equal(menu, popup) || !slices.Equal(popup, []FlowCandidate{
		{Label: "添加新选项", Hint: "*", Kind: FlowChoiceOption},
		{Label: "添加新可重复选项", Hint: "+", Kind: FlowRepeatOption},
		{Label: "新建选项组", Kind: FlowChoice},
		{Label: "新建循环选项组", Kind: FlowLoopChoice},
		{Label: "新建节", Hint: "===", Kind: FlowSection},
		{Label: "跳转至目标节", Hint: "->", Kind: FlowJump},
		{Label: "调用目标节", Hint: "=>", Kind: FlowCall},
	}) {
		t.Fatalf("menu = %#v, popup = %#v, selected %d", menu, popup, selected)
	}
	key(e, Enter)
	choiceDraft(t, e, FlowChoiceOption, "")
	typed(e, "插在中间")
	key(e, Enter)
	wantText(t, e, strings.Replace(source, "  * [另一个选项]", "  * [插在中间]\n  * [另一个选项]", 1))
	e.Handle(KeyInput{Key: Tab, Shift: true})
	if e.draft == nil || e.draft.option != -1 || e.draft.atLine != len(e.Script.Lines) {
		t.Fatalf("Shift+Tab did not exit the empty branch: %#v", e.draft)
	}
}

func TestWritingChoiceFinishesOnLeaving(t *testing.T) {
	const source = ": 前\n: 后"
	const written = ": 前\n#choice\n  * [选一个]\n: 后"
	for _, leave := range []struct {
		name   string
		action func(*Editor)
		commit bool
	}{
		{"Escape", func(e *Editor) { key(e, Escape) }, false},
		{"Backspace when empty", func(e *Editor) { key(e, Backspace) }, false},
		{"click", func(e *Editor) { gotoField(t, e, 1, BodyField, 0) }, true},
		{"up", func(e *Editor) { key(e, Up) }, true},
		{"down", func(e *Editor) { key(e, Down) }, true},
		{"view", func(e *Editor) { e.SetMode(Performance) }, true},
		{"save or close", (*Editor).FinishWritingInput, true},
	} {
		for _, value := range []string{"", "选一个"} {
			if value != "" && leave.name == "Backspace when empty" {
				continue
			}
			t.Run(leave.name+value, func(t *testing.T) {
				e := NewEditor(source)
				gotoField(t, e, 0, BodyField, len("前"))
				e.BeginFlow(FlowChoice)
				typed(e, value)
				leave.action(e)
				if e.choiceInput() {
					t.Fatal("choice field stayed open")
				}
				if leave.commit && value != "" {
					wantText(t, e, written)
					if len(e.past) != 1 || e.draft != nil {
						t.Fatalf("pending draft = %#v, undo steps = %d", e.draft, len(e.past))
					}
				} else {
					wantText(t, e, source)
					if len(e.past) != 0 {
						t.Fatal("canceled choice created an undo step")
					}
				}
			})
		}
	}
}

func TestWritingChoiceUndoFinishesPendingValueBeforeOlderEdits(t *testing.T) {
	e := NewEditor("")
	key(e, Enter)
	typed(e, "先写一句")
	before := e.Text
	key(e, Enter)
	e.Handle(KeyInput{Key: Tab, Shift: true})
	typed(e, "*")
	typed(e, "再加选项")
	if !e.Undo() || e.Text != before {
		t.Fatalf("undo affected prior changes: %q, want %q", e.Text, before)
	}
	if !e.Redo() || !strings.Contains(e.Text, "#choice\n  * [再加选项]") {
		t.Fatalf("redo did not restore the pending option as one edit: %q", e.Text)
	}
}

func TestWritingChoicePairsAndBoundaryStayWithinPendingField(t *testing.T) {
	e := NewEditor(": 前\n: 后")
	e.BeginFlow(FlowChoice)
	key(e, Left)
	if e.Cursor.Field != OptionField || e.Cursor.Offset != 0 {
		t.Fatalf("left moved outside the empty option field: %#v", e.Cursor)
	}
	typed(e, "[")
	choiceDraft(t, e, FlowChoice, "[]")
	if e.Cursor.Offset != 1 {
		t.Fatalf("pair caret = %#v", e.Cursor)
	}
	typed(e, "正文")
	typed(e, "]")
	key(e, Right)
	choiceDraft(t, e, FlowChoice, "[正文]")
	if e.Cursor.Offset != len("[正文]") || len(e.past) != 0 {
		t.Fatalf("right left the pending field or created history: %#v, %d", e.Cursor, len(e.past))
	}
	key(e, Enter)
	wantText(t, e, ": 前\n#choice\n  *\n    [[正文]]\n: 后")
	gotoField(t, e, 2, OptionField, len("[正文]"))
	cell, _ := e.positionCell(e.Cursor)
	if cell.Text != "[正文]" {
		t.Fatalf("standalone option field = %q", cell.Text)
	}
	typed(e, "(")
	cell, _ = e.positionCell(e.Cursor)
	if cell.Text != "[正文]()" {
		t.Fatalf("committed standalone option did not preserve pair editing: %q", cell.Text)
	}
}

func TestWritingChoiceFollowsMajorityStyleAndSectionLanguage(t *testing.T) {
	for _, item := range []struct {
		name, options, expected string
	}{
		{"localized", `  * [@zh: "旧项"]`, `  * [@ja: "新しい"]`},
		{"tie", "  * [@zh: \"旧项\"]\r\n  * [普通]", `  * [新しい]`},
	} {
		t.Run(item.name, func(t *testing.T) {
			source := "@defaultLang: zh\r\n#choice\r\n" + item.options + "\r\n=== New ===\r\n  @defaultLang: ja\r\n  : 前"
			e := NewEditor(source)
			gotoField(t, e, len(e.Script.Lines)-1, BodyField, len("前"))
			key(e, Enter)
			e.Handle(KeyInput{Key: Tab, Shift: true})
			typed(e, "*")
			typed(e, "新しい")
			key(e, Enter)
			wantText(t, e, source+"\r\n  #choice\r\n  "+item.expected)
		})
	}
}

func TestWritingChoiceWithStandalonePlainLabelCanBeTranslated(t *testing.T) {
	e := NewEditor("")
	typed(e, "*")
	typed(e, "[请他]")
	key(e, Enter)
	wantText(t, e, "#choice\n  *\n    [[请他]]")
	e.SetMode(TranslationMode)
	e.SetTranslationLanguages("", "en")
	selectTranslation(t, e, translationRow(t, e, Option, "[请他]"))
	typed(e, "Invite him")
	wantText(t, e, "@defaultLang: zh\n#choice\n  *\n    [@zh: \"[请他]\"]\n    [@en: \"Invite him\"]")
}

func TestWritingChoiceQuotedCommentsDoNotExposeSourceSyntax(t *testing.T) {
	e := NewEditor(": 前\n: 后\n  @ja: 無事\n  .voice(keep)")
	e.BeginFlow(FlowChoice)
	const text = `"请他 // 上来"`
	typed(e, text)
	choiceDraft(t, e, FlowChoice, text)
	typed(e, `'''`)
	choiceDraft(t, e, FlowChoice, text)
	key(e, Enter)
	wantText(t, e, ": 前\n#choice\n  * ['\"请他 // 上来\"']\n: 后\n  @ja: 無事\n  .voice(keep)")
	gotoField(t, e, 2, OptionField, 0)
	if cell, ok := e.positionCell(e.Cursor); !ok || cell.Text != text {
		t.Fatalf("option text was truncated: %#v", cell)
	}
}

func TestWritingChoicePreservesInitialBOMAndMixedLineEndings(t *testing.T) {
	const src = "\ufeff: 一\r\n: 二\n"
	e := NewEditor(src)
	gotoField(t, e, 0, BodyField, 0)
	key(e, Enter)
	e.Handle(KeyInput{Key: Tab, Shift: true})
	typed(e, "*")
	typed(e, `"一"`)
	key(e, Enter)
	wantText(t, e, "\ufeff#choice\r\n  * [\"\"一\"\"]\r\n: 一\r\n: 二\n")
	if _, ok := e.block(1); !ok {
		t.Fatal("choice insertion changed the first existing source line ID")
	}
}
