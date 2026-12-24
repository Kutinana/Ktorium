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

func TestClassifySearchRangeInScriptMode(t *testing.T) {
	const source = "// ash comment\n@speaker ash: zh=Ash\n=== ash ===\nash: Ash walked .bg(ash) // ash\n#choice\n  * [ash option] -> ash\n"
	e := NewEditor(source)
	e.SetMode(ScriptMode)

	spanOf := func(blockIdx int, substr string, occurrence int) TextRange {
		line := e.Blocks[blockIdx].Line
		lineText := e.Text[line.Start:line.End]
		offset := 0
		for i := 0; i <= occurrence; i++ {
			pos := strings.Index(lineText[offset:], substr)
			if pos < 0 {
				t.Fatalf("line %d (%q) missing occurrence %d of %q", blockIdx, lineText, i, substr)
			}
			if i == occurrence {
				start := line.Start + offset + pos
				return TextRange{Start: start, End: start + len(substr)}
			}
			offset += pos + len(substr)
		}
		return TextRange{}
	}

	cases := []struct {
		name       string
		blockIdx   int
		substr     string
		occurrence int
		want       SearchRangeKind
		structural bool
	}{
		{"standalone comment", 0, "ash", 0, SearchRangeComment, true},
		{"speaker directive keyword", 1, "@speaker", 0, SearchRangeSyntax, true},
		{"speaker declaration id", 1, "ash", 0, SearchRangeSpeaker, false},
		{"speaker declaration display name", 1, "Ash", 0, SearchRangeSpeaker, false},
		{"section header", 2, "ash", 0, SearchRangeSyntax, true},
		{"dialogue speaker prefix", 3, "ash", 0, SearchRangeSpeaker, false},
		{"dialogue prose", 3, "Ash", 0, SearchRangeProse, false},
		{"dialogue tag", 3, "ash", 1, SearchRangeTag, true},
		{"dialogue inline comment", 3, "ash", 2, SearchRangeComment, true},
		{"choice keyword", 4, "#choice", 0, SearchRangeSyntax, true},
		{"option prose label", 5, "ash", 0, SearchRangeProse, false},
		{"option jump target", 5, "ash", 1, SearchRangeSyntax, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			span := spanOf(tc.blockIdx, tc.substr, tc.occurrence)
			got := e.ClassifySearchRange(e.Blocks[tc.blockIdx], span)
			if got != tc.want || got.Structural() != tc.structural {
				t.Fatalf("ClassifySearchRange(%q) = %v (structural=%v), want %v (structural=%v)",
					tc.name, got, got.Structural(), tc.want, tc.structural)
			}
		})
	}
}
