package ktory

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"unicode/utf8"

	"github.com/egoist/mygo/i18n"
	"ktorium/locales"
)

func assertFlow(t *testing.T, e *Editor, kind FlowKind, text string) Block {
	t.Helper()
	block := activeBlock(t, e)
	cell, ok := block.Cell(FlowNameField)
	if !ok || !cell.Editable || block.Flow != kind || cell.Text != text || e.Cursor.Field != FlowNameField {
		t.Fatalf("flow kind %v with name %q: block %#v, cursor %#v", kind, text, block, e.Cursor)
	}
	return block
}

func TestWritingCreatesSectionAndKeepsBeatsInside(t *testing.T) {
	const source = ": 前一拍"
	d := NewDocument()
	e := NewEditor(source)
	d.Editor = e
	path := filepath.Join(t.TempDir(), "section.ktr")
	if err := d.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	gotoField(t, e, 0, BodyField, len("前一拍"))
	key(e, Enter)
	e.Handle(KeyInput{Key: Tab, Shift: true})
	draftID := e.Cursor.Block
	for _, prefix := range []string{"＝", "=", "＝"} {
		typed(e, prefix)
		if d.Dirty() || len(e.past) != 0 {
			t.Fatalf("prefix %q wrote the document or history", prefix)
		}
	}
	block := assertFlow(t, e, FlowSection, "")
	if block.ID != draftID || block.Line.Indent != 0 {
		t.Fatalf("root draft moved: %#v", block)
	}
	typed(e, "LowerLadder")
	if d.Dirty() || len(e.past) != 0 {
		t.Fatal("name was visible in the document or history before Enter")
	}
	key(e, Enter)
	const heading = source + "\n\n=== LowerLadder ==="
	wantText(t, e, heading)
	block = activeBlock(t, e)
	if !block.Draft || block.Line.Indent != 2 || block.Line.Section != "LowerLadder" || e.Cursor.Field != SpeakerField {
		t.Fatalf("section's next draft: %#v / %#v", block, e.Cursor)
	}
	if !e.Undo() || e.Undo() {
		t.Fatal("section creation must be one undo step")
	}
	wantText(t, e, source)
	if !e.Redo() {
		t.Fatal("section creation could not be redone")
	}
	wantText(t, e, heading)
	gotoField(t, e, 2, StopField, 0)
	key(e, Enter)
	key(e, Tab)
	typed(e, "第一句。")
	key(e, Enter)
	typed(e, "第二句。")
	if err := d.Save(); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := heading + "\n  : 第一句。\n  : 第二句。"
	if string(saved) != want || d.Dirty() {
		t.Fatalf("saved source = %q, want %q", saved, want)
	}
	for _, line := range Parse(string(saved)).Lines[3:] {
		if !line.IsBeat() || line.Section != "LowerLadder" || line.SectionStart != 2 {
			t.Errorf("beat is outside LowerLadder: %#v", line)
		}
	}
}

func TestWritingFlowValidatesNamesAndCancels(t *testing.T) {
	const source = "=== Watch ===\n  : 你好\n: 根"
	for _, test := range []struct {
		name, message string
	}{
		{"", "节名“”无效：只能包含文字、数字、_ 和 -"},
		{"第 二 章", "节名“第 二 章”无效：只能包含文字、数字、_ 和 -"},
		{"序章！", "节名“序章！”无效：只能包含文字、数字、_ 和 -"},
		{"chapter.2", "节名“chapter.2”无效：只能包含文字、数字、_ 和 -"},
		{"wAtCh", "已存在重名节"},
		{"ROOT", "root 不得用作节名"},
		{"Return", "return、end、break 不得用作节名"},
		{"END", "return、end、break 不得用作节名"},
		{"Break", "return、end、break 不得用作节名"},
	} {
		t.Run(test.name, func(t *testing.T) {
			e := NewEditor(source)
			gotoField(t, e, 2, BodyField, len("根"))
			key(e, Enter)
			e.Handle(KeyInput{Key: Tab, Shift: true})
			typed(e, "===")
			typed(e, test.name)
			assertFlow(t, e, FlowSection, test.name)
			key(e, Enter)
			if got := e.FlowError(); got != test.message {
				t.Fatalf("validation = %q, want %q", got, test.message)
			}
			if e.FlowRejected() != 1 {
				t.Fatal("invalid Enter did not request the rejection animation")
			}
			assertFlow(t, e, FlowSection, test.name)
			key(e, Escape)
			if block := activeBlock(t, e); !block.Draft || block.Flow != 0 || e.Cursor.Field != SpeakerField {
				t.Fatalf("Esc did not restore the blank draft: %#v", block)
			}
			wantText(t, e, source)
			if e.Undo() {
				t.Fatal("cancel added an undo step")
			}
		})
	}
	for _, name := range []string{"月亮", "ストーリー", "프롤로그", "Café", "Cafe\u0301_Ⅳ-２"} {
		t.Run(name, func(t *testing.T) {
			e := NewEditor("")
			typed(e, "===")
			typed(e, name)
			if got := e.FlowError(); got != "" {
				t.Fatalf("valid section name: %q", got)
			}
			key(e, Enter)
			wantText(t, e, "=== "+name+" ===")
		})
	}
	t.Run("transfer uses the same character validation", func(t *testing.T) {
		e := NewEditor("")
		typed(e, "=>")
		typed(e, "前、后")
		key(e, Enter)
		assertFlow(t, e, FlowCall, "前、后")
		if got := e.FlowError(); got != locales.Interface().ProblemInvalidSectionName("前、后") || e.FlowRejected() != 1 {
			t.Errorf("invalid call target: %q, rejection count %d", got, e.FlowRejected())
		}
	})
	for _, action := range []string{"escape", "click", "direction", "mode", "backspace", "save", "save as"} {
		t.Run(action, func(t *testing.T) {
			d := NewDocument()
			e := NewEditor(source)
			d.Editor = e
			path := filepath.Join(t.TempDir(), "script.ktr")
			if err := d.SaveAs(path); err != nil {
				t.Fatal(err)
			}
			gotoField(t, e, 1, BodyField, len("你好"))
			key(e, Enter)
			e.Handle(KeyInput{Key: Tab, Shift: true})
			draftID := e.Cursor.Block
			typed(e, "===")
			if action != "backspace" {
				typed(e, "NewName")
			}
			switch action {
			case "escape":
				key(e, Escape)
			case "click":
				gotoField(t, e, 2, BodyField, 0)
			case "direction":
				key(e, Down)
			case "mode":
				e.SetMode(Performance)
			case "backspace":
				key(e, Backspace)
			case "save":
				if err := d.Save(); err != nil {
					t.Fatal(err)
				}
			case "save as":
				if err := d.SaveAs(path); err != nil {
					t.Fatal(err)
				}
			}
			if e.flow != nil || d.Dirty() || e.Undo() {
				t.Fatalf("cancellation wrote document or history: %q", e.Text)
			}
			if action == "escape" || action == "backspace" || action == "save" || action == "save as" {
				block := activeBlock(t, e)
				if !block.Draft || block.ID != draftID || block.Line.Section != "Watch" || block.Line.Indent != 2 {
					t.Errorf("draft was not restored to Watch: %#v", block)
				}
			}
		})
	}
}

func TestWritingSectionHoistsOnlyAtTheEndOfEveryScope(t *testing.T) {
	base := "=== Watch ===\n  #choice\n    * first\n      : before"
	for _, test := range []struct {
		name, source    string
		bodyLine        int
		hoist           bool
		destinationLine int
	}{
		{"section tail", "=== Watch ===\n  : before\n: root", 1, true, 2},
		{"section middle", "=== Watch ===\n  : before\n  : after\n: root", 1, false, 0},
		{"final branch", base + "\n: root", 3, true, 4},
		{"branch middle", base + "\n      : after\n: root", 3, false, 0},
		{"before another option", base + "\n    * second\n: root", 3, false, 0},
		{"before another beat in section", base + "\n  #.wait(1)\n: root", 3, false, 0},
		{"nested final branch", "=== Watch ===\n  #choice\n    * outer\n      #choice\n        * inner\n          : before\n: root", 5, true, 6},
	} {
		t.Run(test.name, func(t *testing.T) {
			e := NewEditor(test.source)
			gotoField(t, e, test.bodyLine, BodyField, len("before"))
			key(e, Enter)
			e.Handle(KeyInput{Key: Tab, Shift: true})
			before := activeBlock(t, e)
			typed(e, "===")
			wantText(t, e, test.source)
			if test.hoist {
				after := assertFlow(t, e, FlowSection, "")
				if after.ID != before.ID || after.LineIndex != test.destinationLine || after.Line.Indent != 0 || after.Depth != 0 || after.Line.Section != "" {
					t.Fatalf("name field did not move to the root: %#v", after)
				}
				key(e, Escape)
				if block := activeBlock(t, e); block.LineIndex != before.LineIndex || block.Line.Indent != before.Line.Indent || block.Depth != before.Depth {
					t.Fatalf("cancel did not restore draft: %#v", block)
				}
			} else if block := activeBlock(t, e); !block.Draft || block.Flow != 0 || e.FlowNotice() != locales.Interface().FlowInMiddle() {
				t.Fatalf("section insertion was not blocked: %#v, %q", block, e.FlowNotice())
			}
		})
	}
}

func TestWritingMenuLeavesUnmatchedOptionLabelsWithTheirOwner(t *testing.T) {
	const source = "* [@zh: \"继续\"]\n  [@ja: \"続く\"]\n  : 分支\n: 根"
	e := NewEditor(source)
	gotoField(t, e, 0, OptionField, 0)
	e.BeginFlow(FlowSection)
	if e.flow != nil || e.FlowNotice() != locales.Interface().FlowInMiddle() {
		t.Fatal("new section could capture an existing unmatched branch")
	}
	e.BeginFlow(FlowJump)
	if block := assertFlow(t, e, FlowJump, ""); block.LineIndex != 2 || block.Line.Indent != 2 {
		t.Fatalf("new jump splits the option's labels: %#v", block)
	}
	typed(e, "Next")
	key(e, Enter)
	wantText(t, e, strings.Replace(source, "  : 分支", "  -> Next\n  : 分支", 1))
	if got := e.Script.Lines[1]; got.Kind != OptionTranslation || got.Owner != 0 {
		t.Fatalf("hidden label lost its option: %#v", got)
	}
}

func TestWritingFlowListInputsAndAdoption(t *testing.T) {
	const source = ": 根\n=== Watch ===\n  : 一\n=== Another ===\n  : 二"
	newDraft := func(t *testing.T) *Editor {
		t.Helper()
		e := NewEditor(source)
		gotoField(t, e, 0, BodyField, len("根"))
		key(e, Enter)
		e.Handle(KeyInput{Key: Tab, Shift: true})
		return e
	}
	e := newDraft(t)
	typed(e, "/")
	options, selected := e.FlowCandidates()
	if selected != 0 || len(options) != 5 {
		t.Fatalf("slash suggestions = %#v, selected %d", options, selected)
	}
	for i, want := range [][2]string{{"新建选项组", "*"}, {"新建循环选项组", ""}, {"新建节", "==="}, {"跳转至目标节", "->"}, {"调用目标节", "=>"}} {
		if options[i].Label != want[0] || options[i].Hint != want[1] {
			t.Errorf("slash row %d = %#v, want %q", i, options[i], want)
		}
	}
	key(e, Up)
	key(e, Tab)
	assertFlow(t, e, FlowCall, "")
	typed(e, "wAt")
	options, selected = e.FlowCandidates()
	if len(options) != 1 || selected != 0 || options[0].Label != "Watch" {
		t.Fatalf("case-insensitive filter = %#v, selected %d", options, selected)
	}
	key(e, Enter)
	wantText(t, e, strings.Replace(source, "=== Watch", "=> Watch\n=== Watch", 1))
	if block := activeBlock(t, e); !block.Draft || e.Cursor.Field != SpeakerField || block.Line.Indent != 0 || !e.Undo() {
		t.Fatalf("adoption did not commit and leave a same-level draft: %#v", block)
	}
	wantText(t, e, source)
	if e.Undo() {
		t.Fatal("adoption added more than one undo step")
	}
	for _, prefix := range []string{"-》", "ー>", "ー＞", "ー》", "－＞"} {
		e := newDraft(t)
		typed(e, prefix)
		assertFlow(t, e, FlowJump, "")
		rows, selected := e.FlowCandidates()
		if labels := flowLabels(rows); !slices.Equal(labels, []string{"Watch", "Another", "↩ 返回", "■ 剧本终止"}) || selected != 0 {
			t.Errorf("jump candidates = %v / %d", labels, selected)
		}
		key(e, Escape)
		if block := activeBlock(t, e); !block.Draft || block.Flow != 0 {
			t.Fatalf("Esc did not immediately restore untouched draft: %#v", block)
		}
	}
	for filter, target := range map[string]string{"ret": "return", "返回": "return", "end": "end", "结束": "end"} {
		e := newDraft(t)
		typed(e, "->")
		typed(e, filter)
		rows, selected := e.FlowCandidates()
		if len(rows) != 1 || selected != 0 || rows[0].value != target {
			t.Fatalf("filter %q got %v / %d, want %s", filter, rows, selected, target)
		}
		e.AcceptFlowCandidate(selected)
		wantText(t, e, strings.Replace(source, "=== Watch", "-> "+target+"\n=== Watch", 1))
	}
	e = newDraft(t)
	typed(e, "->")
	key(e, Down)
	key(e, Escape)
	assertFlow(t, e, FlowJump, "")
	if rows, _ := e.FlowCandidates(); len(rows) != 0 {
		t.Fatal("first Esc did not close the moved list")
	}
	key(e, Escape)
	if e.flow != nil {
		t.Fatal("second Esc did not cancel the name")
	}
	e = NewEditor(": 根 .wait(1)\n  @ja: 訳\n  .voice(x)\n=== Watch ===")
	gotoField(t, e, 0, BodyField, 0)
	e.BeginFlow(FlowJump)
	if block := assertFlow(t, e, FlowJump, ""); block.LineIndex != 3 {
		t.Fatalf("menu insertion splits a protected beat: %#v", block)
	}
	typed(e, "Missing_2-X")
	key(e, Enter)
	wantText(t, e, ": 根 .wait(1)\n  @ja: 訳\n  .voice(x)\n-> Missing_2-X\n=== Watch ===")
}

func TestWritingFlowTargetsMatchLocalizedLabels(t *testing.T) {
	catalog, err := i18n.NewCatalog(fstest.MapFS{
		"en.json": &fstest.MapFile{Data: []byte(`{
			"flowReturnCandidate":"↩ Go Back",
			"flowEndCandidate":"■ Finish the Story",
			"flowEndCandidateAlias":"Stop",
			"flowBreakCandidate":"⤴ Leave the Loop"
		}`)},
	}, "en")
	if err != nil {
		t.Fatal(err)
	}
	previousCatalog, previousChoice := locales.Catalog, locales.InterfaceChoice()
	t.Cleanup(func() {
		locales.Catalog = previousCatalog
		locales.SetInterfaceChoice(previousChoice)
	})
	locales.Catalog = catalog
	locales.SetInterfaceChoice("en")

	const source = "#choice.loop\n  * [Look]\n    : Before"
	for _, test := range []struct{ filter, label, target string }{
		{"GO BACK", "↩ Go Back", "return"},
		{"finish", "■ Finish the Story", "end"},
		{"STOP", "■ Finish the Story", "end"},
		{"leave", "⤴ Leave the Loop", "break"},
	} {
		e := NewEditor(source)
		gotoField(t, e, 2, BodyField, len("Before"))
		e.BeginFlow(FlowJump)
		typed(e, test.filter)
		rows, selected := e.FlowCandidates()
		if len(rows) != 1 || selected != 0 || rows[0].Label != test.label {
			t.Fatalf("filter %q expected %q, got %v / %d", test.filter, test.label, rows, selected)
		}
		e.AcceptFlowCandidate(selected)
		wantText(t, e, source+"\n    -> "+test.target)
	}
}

func flowLabels(rows []FlowCandidate) []string {
	var labels []string
	for _, row := range rows {
		labels = append(labels, row.Label)
	}
	return labels
}

func TestWritingPrefixFallsBackToOrdinarySpeaker(t *testing.T) {
	for _, test := range []struct {
		name, input string
		finish      func(*Editor)
		expected    string
	}{
		{"another letter", "=name", func(e *Editor) {}, "=name: "},
		{"colon", "ー", func(e *Editor) { typed(e, ": 字") }, "ー:  字"},
		{"tab", "＝", func(e *Editor) { key(e, Tab) }, "＝: "},
		{"enter", "==", func(e *Editor) { key(e, Enter) }, "==: "},
		{"leave field", "-", func(e *Editor) { key(e, Right) }, "-: "},
	} {
		t.Run(test.name, func(t *testing.T) {
			e := NewEditor("")
			_, width := utf8.DecodeRuneInString(test.input)
			typed(e, test.input[:width])
			if e.Text != "" || len(e.past) != 0 {
				t.Fatalf("partial prefix leaked: %q, history %d", e.Text, len(e.past))
			}
			typed(e, test.input[width:])
			test.finish(e)
			wantText(t, e, test.expected)
		})
	}
	e := NewEditor("")
	key(e, Tab)
	typed(e, "===")
	wantText(t, e, ": ===")
	if e.flow != nil {
		t.Fatal("body text triggered the section shortcut")
	}
}

func TestWritingEditsAndDeletesExistingTransfer(t *testing.T) {
	const source = "=== One ===\n  ->  Old  \n  => Old\n  : 后\n=== Two ==="
	e := NewEditor(source)
	gotoField(t, e, 1, StopField, 0)
	key(e, Rename)
	assertFlow(t, e, FlowJump, "Old")
	if copied := e.Copy(); copied != "Old" {
		t.Fatalf("name buffer copy = %q", copied)
	}
	if rows, _ := e.FlowCandidates(); !slices.Equal(flowLabels(rows), []string{"One", "Two", "↩ 返回", "■ 剧本终止"}) {
		t.Fatalf("F2 filtered on the previous target: %v", flowLabels(rows))
	}
	typed(e, "tWo")
	key(e, Tab)
	want := strings.Replace(source, "->  Old  ", "->  Two  ", 1)
	wantText(t, e, want)
	if block := activeBlock(t, e); !block.Draft || block.Line.Indent != 2 || block.Line.Section != "One" {
		t.Fatalf("editing jump did not stay in scope: %#v", block)
	}
	gotoField(t, e, 2, StopField, 0)
	key(e, Backspace)
	assertFlow(t, e, FlowCall, "")
	if rows, selected := e.FlowCandidates(); selected != -1 || !slices.Equal(flowLabels(rows), []string{"One", "Two"}) {
		t.Fatalf("clear candidates = %v / %d", flowLabels(rows), selected)
	}
	key(e, Enter)
	wantText(t, e, strings.Replace(want, "  => Old\n", "", 1))
	if !e.Undo() {
		t.Fatal("deletion was not undoable")
	}
	wantText(t, e, want)
	if !e.Undo() || e.Undo() {
		t.Fatal("target replacement should be one undo step")
	}
	wantText(t, e, source)
	gotoField(t, e, 1, StopField, 0)
	key(e, Rename)
	key(e, Escape)
	wantText(t, e, source)
}

func TestWritingDeletesExistingTransferWithEraseKeys(t *testing.T) {
	const before = ": 上一拍\r\n  @ja: 前の台詞\r\n"
	const after = "\r\n: 下一拍\r\n#.stopBgm()\r\n=== Target ==="
	for _, test := range []struct {
		name, before, transfer, after string
		line, landing, offset         int
		kind                          FlowKind
		field                         Field
		clear                         []Key
		erase                         Key
	}{
		{"Backspace to previous body end", before, "->  Target  \r\n", after,
			2, 0, len("上一拍"), FlowJump, BodyField, []Key{Backspace}, Backspace},
		{"Delete call to next body start", before, "=> Target\r\n", after,
			2, 4, 0, FlowCall, BodyField, []Key{Delete}, Delete},
		{"F2 and clear return to previous rhythm stop", "#.next\n", "-> return\n", ": Next",
			1, 0, 0, FlowJump, StopField, []Key{Rename, Delete}, Backspace},
		{"Erase target one character at a time", ": Before\n", "-> Go\n", "#.next\n: After",
			1, 2, 0, FlowJump, StopField, []Key{Rename, Right, Backspace, Backspace}, Delete},
		{"Backspace at start with BOM", "\ufeff", "-> Target\r\n", ": Next",
			0, 1, 0, FlowJump, BodyField, []Key{Backspace}, Backspace},
		{"Delete at end without trailing newline", ": Before\n", "-> Target", "",
			1, 0, len("Before"), FlowJump, BodyField, []Key{Delete}, Delete},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := test.before + test.transfer + test.after
			e := NewEditor(source)
			gotoField(t, e, test.line, StopField, 0)
			originalCursor := e.Cursor
			wantCursor := Position{Block: e.SourceLineID(test.landing), Field: test.field, Offset: test.offset}
			for _, input := range test.clear {
				key(e, input)
			}
			assertFlow(t, e, test.kind, "")
			wantText(t, e, source)

			key(e, test.erase)
			wantText(t, e, test.before+test.after)
			if e.flow != nil || e.Cursor != wantCursor || e.Anchor != wantCursor {
				t.Fatalf("after deletion: flow %v, cursor %v, anchor %v, want %v", e.flow, e.Cursor, e.Anchor, wantCursor)
			}
			if !e.Undo() {
				t.Fatal("transfer deletion was not undoable")
			}
			wantText(t, e, source)
			if e.Cursor != originalCursor || e.Undo() {
				t.Fatal("deleting the transfer should take exactly one undo step")
			}
		})
	}
}

func TestWritingTransferIgnoresAutoRepeatInEmptyName(t *testing.T) {
	const source = ": Before\n-> Target\n=== Target ==="
	for _, test := range []struct {
		name string
		key  Key
	}{{"Backspace", Backspace}, {"Delete", Delete}} {
		t.Run(test.name, func(t *testing.T) {
			e := NewEditor(source)
			gotoField(t, e, 1, StopField, 0)
			key(e, test.key)
			for range 12 {
				e.Handle(KeyInput{Key: test.key, Repeat: true})
				assertFlow(t, e, FlowJump, "")
				wantText(t, e, source)
			}
			key(e, Escape)
			if e.flow != nil || e.Cursor.Field != StopField || e.Undo() {
				t.Fatal("Esc should restore the transfer marker without creating history")
			}
			wantText(t, e, source)
		})
	}
}

func TestWritingBackspaceCancelsNewEmptyJump(t *testing.T) {
	const source = ": Before\n=== Target ==="
	for _, prefix := range []string{"->", "/"} {
		t.Run(prefix, func(t *testing.T) {
			e := NewEditor(source)
			gotoField(t, e, 0, BodyField, len("Before"))
			key(e, Enter)
			e.Handle(KeyInput{Key: Tab, Shift: true})
			draft := e.Cursor
			typed(e, prefix)
			if prefix == "/" {
				rows, _ := e.FlowCandidates()
				jump := slices.IndexFunc(rows, func(row FlowCandidate) bool { return row.Kind == FlowJump })
				e.AcceptFlowCandidate(jump)
			}
			assertFlow(t, e, FlowJump, "")
			key(e, Backspace)
			wantText(t, e, source)
			if block := activeBlock(t, e); e.flow != nil || !block.Draft || e.Cursor != draft || e.Undo() {
				t.Fatal("Backspace should restore the empty draft without creating history")
			}
		})
	}
}

func TestWritingTransferEnterAndDirectEdits(t *testing.T) {
	for _, marker := range []string{"-> Old", "=> Old", "-> return", "-> end", "-> break"} {
		t.Run(marker, func(t *testing.T) {
			source := "=== One ===\n  #choice\n    * [条件]\n      " + marker + "\n=== Two ===\n  : 目标"
			e := NewEditor(source)
			for _, shift := range []bool{false, true} {
				gotoField(t, e, 3, StopField, 0)
				e.Handle(KeyInput{Key: Enter, Shift: shift})
				wantLine := 4
				if shift {
					wantLine = 3
				}
				if draft := activeBlock(t, e); !draft.Draft || draft.LineIndex != wantLine || draft.Line.Indent != 6 || e.Cursor.Field != SpeakerField {
					t.Fatalf("Shift=%v: draft %#v, cursor %v", shift, draft, e.Cursor)
				}
				wantText(t, e, source)
			}

			kind := FlowJump
			prefix := "->"
			if strings.HasPrefix(marker, "=>") {
				kind, prefix = FlowCall, "=>"
			}
			gotoField(t, e, 3, StopField, 0)
			typed(e, "Tw")
			assertFlow(t, e, kind, "Tw")
			if rows, _ := e.FlowCandidates(); !slices.Equal(flowLabels(rows), []string{"Two"}) {
				t.Fatalf("typed target did not filter the list: %v", flowLabels(rows))
			}
			key(e, Enter)
			wantText(t, e, strings.Replace(source, marker, prefix+" Two", 1))
			if !e.Undo() {
				t.Fatal("target replacement did not create an undo step")
			}

			gotoField(t, e, 3, StopField, 0)
			key(e, Delete)
			assertFlow(t, e, kind, "")
			rows, selected := e.FlowCandidates()
			if selected != -1 || slices.Contains(flowLabels(rows), "⤴ 退出循环") != (marker == "-> break") {
				t.Fatalf("unselected candidates = %v / %d", flowLabels(rows), selected)
			}
			key(e, Down)
			key(e, Tab)
			wantText(t, e, strings.Replace(source, marker, prefix+" One", 1))
		})
	}
}

func TestWritingFlowKeepsBOMAndLineEndings(t *testing.T) {
	const source = "\ufeff: Before\r\n\r\n: After\r\n"
	e := NewEditor(source)
	beforeID, afterID := e.SourceLineID(0), e.SourceLineID(2)
	gotoField(t, e, 0, BodyField, len("Before"))
	key(e, Enter)
	e.Handle(KeyInput{Key: Tab, Shift: true})
	typed(e, "===")
	typed(e, "Between")
	key(e, Enter)
	wantText(t, e, "\ufeff: Before\r\n\r\n=== Between ===\r\n\r\n: After\r\n")
	if e.SourceLineIndex(beforeID) != 0 || e.SourceLineIndex(afterID) != 4 {
		t.Fatalf("insertion changed protected line identities: %v", e.ids)
	}
	e = NewEditor("\ufeff-> One\r\n: Next")
	nextID := e.SourceLineID(1)
	gotoField(t, e, 0, StopField, 0)
	key(e, Backspace)
	key(e, Enter)
	wantText(t, e, "\ufeff: Next")
	if e.SourceLineID(0) != nextID {
		t.Fatal("deleting first jump changed the next line's identity")
	}
}

func TestWritingDraftStructuresPreserveBlankSpacing(t *testing.T) {
	const header = "@defaultLang: zh\n"
	const branch = "#choice.loop\n  * [旧选项]\n"
	const beat = ": 进了房间。"
	for _, site := range []struct {
		name, before, following, leading, trailing string
	}{
		{"end after blank", header + "\n", "", "\n\n", ""},
		{"end without blank", header, "", "\n", ""},
		{"end with final newline", header + "\n", "\n", "\n\n", "\n"},
		{"middle with blank after", header, "\n\n: 下一拍。", "\n\n", "\n\n: 下一拍。"},
		{"middle with blank before", header + "\n", "\n: 下一拍。", "\n\n", "\n\n: 下一拍。"},
		{"middle without blank", header, "\n: 下一拍。", "\n", "\n: 下一拍。"},
	} {
		for _, insertion := range []struct {
			kind   FlowKind
			source string
			branch bool
		}{
			{0, ": desk", false},
			{FlowChoice, "#choice\n  * [desk]", false},
			{FlowLoopChoice, "#choice.loop\n  * [desk]", false},
			{FlowSection, "=== desk ===", false},
			{FlowJump, "-> desk", false},
			{FlowCall, "=> desk", false},
			{0, "    : desk", true},
			{FlowBreak, "    -> break", true},
			{FlowChoiceOption, "  * [desk]", true},
			{FlowRepeatOption, "  + [desk]", true},
		} {
			label := insertion.kind.Label()
			if insertion.kind == 0 {
				label = insertion.source
			}
			t.Run(site.name+"/"+label, func(t *testing.T) {
				before, following, trailing := site.before, site.following, site.trailing
				if insertion.branch {
					before = header + branch + strings.TrimPrefix(before, header) + "    "
				}
				if insertion.kind == FlowBreak {
					following = strings.Replace(following, ": 下一拍。", "    : 下一拍。", 1)
					trailing = strings.Replace(trailing, ": 下一拍。", "    : 下一拍。", 1)
				}
				original := before + beat + following
				e := NewEditor(original)
				gotoField(t, e, strings.Count(before, "\n"), BodyField, len("进了房间。"))
				key(e, Enter)
				if insertion.kind == 0 {
					typed(e, "desk")
				} else {
					e.Handle(KeyInput{Key: Tab, Shift: true})
					typed(e, "/")
					rows, _ := e.FlowCandidates()
					index := slices.IndexFunc(rows, func(row FlowCandidate) bool { return row.Kind == insertion.kind })
					if index < 0 {
						t.Fatalf("%s is missing from the slash list: %#v", label, rows)
					}
					e.AcceptFlowCandidate(index)
					if insertion.kind != FlowBreak {
						typed(e, "desk")
						key(e, Enter)
					}
				}
				leading := site.leading
				if insertion.kind == FlowSection {
					leading = "\n\n" // §13.1 requires a blank line before a new section.
				}
				wantText(t, e, before+beat+leading+insertion.source+trailing)
				if !e.Undo() || e.Undo() {
					t.Fatal("insertion must be one undo step")
				}
				wantText(t, e, original)
			})
		}
	}
}

func TestWritingHoistedSectionPreservesBlankSpacing(t *testing.T) {
	const before = "#choice\r\n  * [旧选项]\r\n\r\n    : 前一拍"
	const heading = "\r\n\r\n=== Desk ==="
	for _, site := range []struct {
		name, following, trailing string
	}{
		{"end with final newline", "\r\n", "\r\n"},
		{"middle with blank before", "\r\n: 下一拍", "\r\n\r\n: 下一拍"},
		{"middle with blank after", "\r\n\r\n: 下一拍", "\r\n: 下一拍"},
	} {
		t.Run(site.name, func(t *testing.T) {
			e := NewEditor(before + site.following)
			gotoField(t, e, 3, BodyField, len("前一拍"))
			key(e, Enter)
			e.Handle(KeyInput{Key: Tab, Shift: true})
			typed(e, "===")
			typed(e, "Desk")
			key(e, Enter)
			wantText(t, e, before+heading+site.trailing)
		})
	}
}
