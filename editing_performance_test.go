package ktory

import (
	"math/rand"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPerformanceContinueChoice(t *testing.T) {
	const opener = "#choice.wait(1)"
	const option = `  + [@zh: "第一项"]`
	const source = opener + "\r\n" + option + "\r\n" + `    [@ja: "一番目"]` + "\r\n      : 分支\r\n: 外面"
	e := NewEditor(source)
	e.SetMode(Performance)
	gotoField(t, e, 0, RawField, len(opener))
	key(e, Enter)
	wantText(t, e, strings.Replace(source, "\r\n", "\r\n  * \r\n", 1))
	if block := activeBlock(t, e); block.Kind != Option || e.Cursor.Field != RawField || e.Cursor.Offset != 4 {
		t.Fatalf("choice did not open an editable option: %+v, cursor %+v", block, e.Cursor)
	}
	if !e.Undo() {
		t.Fatal("option insertion missing from undo history")
	}
	wantText(t, e, source)
	gotoField(t, e, 1, RawField, len(option))
	key(e, Enter)
	wantText(t, e, source)
	if draft := activeBlock(t, e); !draft.Draft || draft.Line.Indent != 6 || draft.LineIndex != 3 || e.Cursor.Field != SpeakerField {
		t.Fatalf("option did not open a draft after translated headings: %+v", draft)
	}
	if path := e.ChoicePath(activeBlock(t, e)); len(path) != 1 || path[0] != 1 {
		t.Fatalf("wrong branch ownership: %v", path)
	}
	gotoField(t, e, 3, BodyField, len("分支"))
	key(e, Enter)
	draftIndex, boundaryIndex := -1, -1
	for i, b := range e.PaperBlocks() {
		if b.ID == e.Cursor.Block {
			draftIndex = i
		}
		if b.Choice == ChoiceEnd {
			boundaryIndex = i
		}
	}
	if draftIndex < 0 || draftIndex >= boundaryIndex {
		t.Fatal("branch-end draft is outside its choice background")
	}
	e.Handle(KeyInput{Key: Tab, Shift: true})
	typed(e, "＊")
	wantText(t, e, strings.Replace(source, ": 外面", "  * \r\n: 外面", 1))
	if block := activeBlock(t, e); block.Kind != Option || block.Line.Indent != 2 || e.Cursor.Offset != 4 {
		t.Fatalf("sibling option: %+v, cursor %+v", block, e.Cursor)
	}

	e = NewEditor("#choice\n\t   + item\n: after")
	e.SetMode(Performance)
	gotoField(t, e, 1, RawField, len("\t   + item"))
	key(e, Enter)
	if draft := activeBlock(t, e); !draft.Draft || draft.Line.Indent != 7 {
		t.Fatalf("empty option branch should add two columns: %+v", draft)
	}
	typed(e, "+")
	wantText(t, e, "#choice\n\t   + item\n\t   + \n: after")
}

func TestPerformanceDraftStartsRawAndClassifiesWhenLeft(t *testing.T) {
	const source = "=== Watch ===\n  : Inside\n: Outside"
	for i, marker := range []rune("＃＊＋．＠／［＝－") {
		e := NewEditor(source)
		e.SetMode(Performance)
		gotoField(t, e, 0, RawField, len("=== Watch ==="))
		key(e, Enter)
		e.CommitText(string(marker), time.Unix(1, 0))
		block := activeBlock(t, e)
		want := "  " + string("#*+.@/[=-"[i])
		if cell, ok := block.Cell(RawField); !ok || cell.Text != want || block.Kind != Unknown || block.Draft {
			t.Fatalf("typing %q left %+v, want pinned raw row %q", marker, block, want)
		}
	}
	for _, marker := range []string{"?", "？"} {
		e := NewEditor(source)
		e.SetMode(Performance)
		gotoField(t, e, 0, RawField, len("=== Watch ==="))
		key(e, Enter)
		e.CommitText(marker, time.Unix(1, 0))
		if e.Cursor.Field != SpeakerField || e.performanceRaw != 0 {
			t.Fatalf("typing %q switched to raw editing: %+v", marker, e.Cursor)
		}
	}
	e := NewEditor(source)
	e.SetMode(Performance)
	gotoField(t, e, 0, RawField, len("=== Watch ==="))
	key(e, Enter)
	start := time.Unix(1, 0)
	for i, r := range "#.wait" {
		e.Type(string(r), start.Add(time.Duration(i)*time.Millisecond))
		if e.Cursor.Field != RawField || e.Script.Lines[1].Kind != Unknown {
			t.Fatalf("classified or changed columns while typing %q", e.Text)
		}
	}
	key(e, Down)
	if line := e.Script.Lines[1]; line.Kind != Command || len(line.Tags) != 1 || line.Tags[0].Name != "wait" || line.Section != "Watch" {
		t.Fatalf("raw line did not classify when left: %+v", line)
	}
	if !e.Undo() || e.Undo() {
		t.Fatal("consecutive raw input should undo in one step")
	}
	wantText(t, e, source)

	gotoField(t, e, 0, RawField, len("=== Watch ==="))
	key(e, Enter)
	typed(e, "=")
	if e.Cursor.Field != RawField {
		t.Fatalf("incomplete raw syntax was reclassified too early: %+v", e.Cursor)
	}
	e.SetMode(Writing)
	if e.Script.Lines[1].Kind != Narration {
		t.Fatal("switching views did not finish raw editing")
	}
}

func TestGroupedIndentAndSelection(t *testing.T) {
	const source = "=== Watch ===\n  #choice.next\n    * first\n      : beat\n        @ja: 訳\n        .wait(1)\n    + second\n      : another\n: outside"
	const increased = "=== Watch ===\n    #choice.next\n      * first\n        : beat\n          @ja: 訳\n          .wait(1)\n      + second\n        : another\n: outside"
	for _, mode := range []Mode{Performance, ScriptMode} {
		e := NewEditor(source)
		e.SetMode(mode)
		gotoField(t, e, 1, RawField, 2)
		start := e.Cursor
		gotoField(t, e, 6, RawField, len("    + second"))
		end := e.Cursor
		e.Anchor = start
		key(e, Tab)
		wantText(t, e, increased)
		if e.Anchor.Offset != start.Offset+2 || e.Cursor.Offset != end.Offset+2 || e.Anchor.Block != start.Block || e.Cursor.Block != end.Block {
			t.Fatalf("indent did not preserve the selection: %+v to %+v", e.Anchor, e.Cursor)
		}
		if !e.Undo() || e.Undo() {
			t.Fatal("one indent operation did not produce exactly one undo entry")
		}
		wantText(t, e, source)
		key(e, Outdent)
		wantText(t, e, "=== Watch ===\n#choice.next\n  * first\n    : beat\n      @ja: 訳\n      .wait(1)\n  + second\n    : another\n: outside")
		before := e.Text
		key(e, Outdent)
		wantText(t, e, before)
		gotoField(t, e, 0, RawField, 0)
		key(e, Indent)
		key(e, Tab)
		wantText(t, e, before)
	}
}

func TestPerformanceIndentBeatRawAndDraft(t *testing.T) {
	const source = "\ufeff=== Watch ===\r\n : beat\r\n\t @ja: 訳\r\n   .wait(1)\r\n: outside"
	e := NewEditor(source)
	e.SetMode(Performance)
	gotoField(t, e, 1, BodyField, len("beat"))
	key(e, Outdent)
	wantText(t, e, "\ufeff=== Watch ===\r\n: beat\r\n  @ja: 訳\r\n  .wait(1)\r\n: outside")
	if activeBlock(t, e).Line.SectionStart != -1 {
		t.Fatal("outdent did not update section ownership")
	}
	before := e.Text
	key(e, Outdent)
	wantText(t, e, before)
	key(e, Indent)
	wantText(t, e, "\ufeff=== Watch ===\r\n  : beat\r\n    @ja: 訳\r\n    .wait(1)\r\n: outside")
	if activeBlock(t, e).Line.SectionStart != 0 {
		t.Fatal("indent did not update section ownership")
	}

	e = NewEditor("\ufeff\t#.wait(123)\n: follow")
	e.SetMode(Performance)
	const bom = len("\ufeff")
	gotoField(t, e, 0, RawField, bom+1)
	key(e, Tab)
	wantText(t, e, "\ufeff  \t#.wait(123)\n: follow")
	if e.Cursor.Offset != bom+3 {
		t.Fatalf("caret did not follow indentation: %+v", e.Cursor)
	}
	e.Handle(KeyInput{Key: Tab, Shift: true})
	wantText(t, e, "\ufeff\t#.wait(123)\n: follow")
	gotoField(t, e, 0, RawField, bom+len("\t#.wait(1"))
	key(e, Tab)
	if e.Cursor.Offset != bom+len("\t#.wait(123)") {
		t.Fatalf("Tab inside parentheses did not jump out: %+v", e.Cursor)
	}

	e = NewEditor("=== Watch ===\n  : beat")
	e.SetMode(Performance)
	const draftSource = "=== Watch ===\n  : beat"
	gotoField(t, e, 1, BodyField, 4)
	key(e, Enter)
	key(e, Indent)
	if draft := activeBlock(t, e); !draft.Draft || draft.Line.Indent != 4 {
		t.Fatalf("draft indentation did not change: %+v", draft)
	}
	key(e, Outdent)
	if draft := activeBlock(t, e); draft.Line.Indent != 2 {
		t.Fatalf("draft indentation did not return to two spaces: %+v", draft)
	}
	wantText(t, e, draftSource)
	if e.Undo() {
		t.Fatal("an empty draft entered undo history")
	}
	if e.Cursor.Field != BodyField {
		t.Fatalf("draft indentation changed the body caret: %+v", e.Cursor)
	}
	e.Handle(KeyInput{Key: Tab, Shift: true})
	e.Handle(KeyInput{Key: Tab, Shift: true})
	if draft := activeBlock(t, e); !draft.Draft || draft.Line.Indent != 0 {
		t.Fatalf("Shift+Tab on an empty draft did not exit the section: %+v", draft)
	}
	wantText(t, e, draftSource)
}

func TestRandomSourceIndentAndEmptyBeatProtection(t *testing.T) {
	for _, name := range []string{"lab.ktr", "scarborough.ktr"} {
		raw, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		for _, mode := range []Mode{Performance, ScriptMode} {
			source := string(raw)
			if mode == Performance {
				source += randomEmptyBeats
			}
			e := NewEditor(source)
			e.SetMode(mode)
			random := rand.New(rand.NewSource(13))
			for step := 0; step < 150; step++ {
				if mode == Performance && random.Intn(4) == 0 {
					op := writingOperation{action: deleteEmptyBeat, a: random.Intn(997), b: random.Intn(997)}
					if err := op.checkEmptyBeatKey(e); err != "" {
						t.Fatalf("%s at step %d (%s): %s", name, step, op, err)
					}
					continue
				}
				before, baseline := e.Text, e.Script.Lines
				e.SetCursor(e.slots[random.Intn(len(e.slots))], false)
				if random.Intn(3) == 0 {
					e.SetCursor(e.atEnd(e.slots[random.Intn(len(e.slots))]), true)
				}
				key(e, []Key{Indent, Outdent}[random.Intn(2)])
				if len(e.Script.Lines) != len(baseline) {
					t.Fatalf("%s in mode %v at step %d changed the number of source lines", name, mode, step)
				}
				for i, line := range e.Script.Lines {
					old := baseline[i]
					if e.Text[line.ContentStart:line.Next] != before[old.ContentStart:old.Next] || old.Kind == Section && line.Indent != old.Indent {
						t.Fatalf("%s in mode %v at step %d changed protected source line %d", name, mode, step, i+1)
					}
				}
			}
			for e.Undo() {
			}
			wantText(t, e, source)
		}
	}
}

func TestInSelectionCoversBlocksBetweenAnchorAndCaret(t *testing.T) {
	e := NewEditor(": 甲\n  @en: A\n  @ja: 甲訳\n: 乙\n")
	e.SetMode(Performance)
	id := func(line int) int {
		for _, block := range e.Blocks {
			if block.LineIndex == line && !block.Draft {
				return block.ID
			}
		}
		t.Fatalf("no block on line %d", line)
		return 0
	}
	gotoField(t, e, 1, RawField, 0)
	if e.InSelection(id(1)) {
		t.Fatal("a caret without a selection is not a selection")
	}
	anchor := e.Cursor
	gotoField(t, e, 2, RawField, 3)
	e.Anchor = anchor
	for line, want := range []bool{false, true, true, false} {
		if got := e.InSelection(id(line)); got != want {
			t.Fatalf("line %d: InSelection = %v, want %v", line, got, want)
		}
	}
}
