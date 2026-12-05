package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
)

func TestPerformanceKeyboardContinuesSectionAndAdjustsDraft(t *testing.T) {
	const source = "=== Watch ===\n  : Inside\n: Root"
	a, tester := openTestLab(t, source, 1040)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	tester.Key(ui.Ctrl, ui.Key2)
	place(t, a, tester, 0, ktory.RawField, -1)
	e := a.doc.Editor
	section := e.Cursor.Block
	tester.Key(0, ui.KeyEnter)
	requireSource(t, a, source)
	draft := e.Cursor.Block
	row := a.paper.byID[draft]
	if e.Cursor.Field != ktory.SpeakerField || row == nil || row.raw || row.sectionID != section || len(row.texts) != 2 {
		t.Fatalf("section Enter should open a two-column draft inside the section: %+v", row)
	}
	tester.Key(ui.Ctrl, ui.KeyBracketLeft)
	if row := a.paper.byID[draft]; row == nil || row.sectionID != 0 {
		t.Fatalf("draft outdent should update its section without writing to source: %+v", row)
	}
	tester.Key(ui.Ctrl, ui.KeyBracketRight)
	if row := a.paper.byID[draft]; row == nil || row.sectionID != section {
		t.Fatalf("draft indent should restore its section: %+v", row)
	}
	requireSource(t, a, source)
	if a.doc.Dirty() {
		t.Fatal("entering and adjusting the empty draft dirtied the document")
	}
	tester.Type("＝")
	requireSource(t, a, "=== Watch ===\n  =\n  : Inside\n: Root")
	if row := a.paper.byID[draft]; e.Cursor.Field != ktory.RawField || row == nil || !row.raw || len(row.texts) != 1 {
		t.Fatalf("leading punctuation should open one raw text cell: %+v", row)
	}
	tester.Key(0, ui.KeyDown)
	if row := a.paper.byID[draft]; e.Cursor.Block == draft || row == nil || row.raw || len(row.texts) != 2 {
		t.Fatalf("leaving the raw line should classify '=' as shorthand narration: %+v", row)
	}
}

func TestPerformanceKeyboardIndentsChoiceGroup(t *testing.T) {
	const source = "#choice.next\n  * First\n    : Branch\n      @ja: 訳\n: After"
	const indented = "  #choice.next\n    * First\n      : Branch\n        @ja: 訳\n: After"
	a, tester := openTestLab(t, source, 1040)
	tester.Key(ui.Ctrl, ui.Key2)
	place(t, a, tester, 0, ktory.RawField, 0)
	tester.Key(ui.Ctrl, ui.KeyBracketRight)
	requireSource(t, a, indented)
	tester.Key(ui.Ctrl, ui.KeyBracketLeft)
	requireSource(t, a, source)
	tester.Key(0, ui.KeyTab)
	requireSource(t, a, indented)
	tester.Key(ui.Ctrl, ui.KeyZ)
	requireSource(t, a, source)
	place(t, a, tester, 2, ktory.BodyField, 0)
	id := a.doc.Editor.Cursor.Block
	if size := a.paper.byID[id].texts[1].font.Size; size != branchSize {
		t.Fatalf("branch beat font size = %v, want %v", size, branchSize)
	}
	tester.Key(ui.Ctrl, ui.KeyBracketLeft)
	if size := a.paper.byID[id].texts[1].font.Size; size != paperFontSize {
		t.Fatalf("outdented beat font size = %v, want %v", size, paperFontSize)
	}
}
