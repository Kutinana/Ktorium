package ktory

import (
	"strings"
	"testing"
)

func TestSearchTextRangesAndReplaceInScriptMode(t *testing.T) {
	const source = "@speaker ash: zh=Ash\nash: Ash walked past wash .bg(ash) // ash\n=== ash ===\n"
	e := NewEditor(source)
	e.SetMode(ScriptMode)

	// Speaker declaration line separates speaker ID/value from prose.
	prose0, speakers0 := e.SearchTextRanges(e.Blocks[0], RawField)
	if len(speakers0) != 2 {
		t.Fatalf("declaration speakers = %+v, want 2 ranges (id and value)", speakers0)
	}
	if e.Text[speakers0[0].Start:speakers0[0].End] != "ash" || e.Text[speakers0[1].Start:speakers0[1].End] != "Ash" {
		t.Fatalf("unexpected declaration speaker texts: %q, %q",
			e.Text[speakers0[0].Start:speakers0[0].End], e.Text[speakers0[1].Start:speakers0[1].End])
	}
	if len(prose0) == 0 {
		t.Fatalf("declaration prose = %+v, want non-speaker ranges", prose0)
	}

	// Dialogue line puts speaker prefix in speakers and the rest in prose.
	prose1, speakers1 := e.SearchTextRanges(e.Blocks[1], RawField)
	if len(speakers1) != 1 || e.Text[speakers1[0].Start:speakers1[0].End] != "ash" {
		t.Fatalf("dialogue speakers = %+v, want 'ash'", speakers1)
	}
	if len(prose1) != 1 || e.Text[prose1[0].Start:prose1[0].End] != ": Ash walked past wash .bg(ash) // ash" {
		t.Fatalf("dialogue prose = %+v", prose1)
	}

	// Section line has no speakers; entire line is prose.
	prose2, speakers2 := e.SearchTextRanges(e.Blocks[2], RawField)
	if len(speakers2) != 0 || len(prose2) != 1 || e.Text[prose2[0].Start:prose2[0].End] != "=== ash ===" {
		t.Fatalf("section ranges = prose:%+v speakers:%+v", prose2, speakers2)
	}

	// Per-match replacement in ScriptMode applies all edits in a single undo step.
	first := strings.Index(source, ": Ash") + 2
	second := strings.Index(source, ".bg(ash)") + 4
	ranges := []TextRange{
		{Start: first, End: first + 3},
		{Start: second, End: second + 3},
	}
	if !e.ReplaceSearchText(e.Text, ranges, "Kai", "kai") {
		t.Fatal("ReplaceSearchText failed in ScriptMode")
	}
	want := "@speaker ash: zh=Ash\nash: Kai walked past wash .bg(kai) // ash\n=== ash ===\n"
	if e.Text != want {
		t.Fatalf("after ReplaceSearchText:\n%q\nwant:\n%q", e.Text, want)
	}
	e.Undo()
	if e.Text != source {
		t.Fatalf("single Undo did not restore original source:\n%q", e.Text)
	}
	if e.CanUndo() {
		t.Fatal("ReplaceSearchText recorded more than one undo step")
	}
}
