package ktory

import (
	"fmt"
	"io/fs"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestIncrementalManuscriptEditing(t *testing.T) {
	fixtures := []string{"testdata/benchmarks/5000.ktr", "testdata/benchmarks/10000.ktr"}
	if err := filepath.WalkDir("samples", func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && filepath.Ext(path) == ".ktr" {
			fixtures = append(fixtures, path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	t.Run("ordinary typing", func(t *testing.T) {
		e := NewEditor("@defaultLang: zh\na: 你好 .wait(1)\n  @ja: こんにちは\n: End")
		ids := e.ids
		e.Type("x", time.Unix(1, 0))
		if &ids[0] != &e.ids[0] {
			t.Fatal("ordinary typing rebuilt the manuscript")
		}
	})
	for _, path := range fixtures {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			e, full := NewEditor(string(raw)), NewEditor(string(raw))
			e.UseLiveProjection()
			random := rand.New(rand.NewSource(20261208))
			const iterations = 2000
			const editsPerMode = iterations / 4
			applied, hits, prose, proseHits, undos, redos := 0, 0, 0, 0, 0, 0
			for i := 0; applied+undos+redos < iterations; i++ {
				mode := [...]Mode{Writing, Performance, TranslationMode, ScriptMode}[(applied+undos+redos)/editsPerMode]
				if e.Mode != mode {
					e.SetMode(mode)
					full.SetMode(mode)
				}
				var action string
				switch i % 20 {
				case 18:
					action = "undo"
					want := full.Undo()
					if e.Undo() != want {
						t.Fatalf("edit %d: undo availability differs", i)
					}
					if want {
						undos++
					}
				case 19:
					action = "redo"
					want := full.Redo()
					if e.Redo() != want {
						t.Fatalf("edit %d: redo availability differs", i)
					}
					if want {
						redos++
					}
				default:
					edit, ordinary := randomizedSourceEdit(random, full, i%18)
					action = fmt.Sprintf("[%d,%d) → %q", edit.start, edit.end, edit.text)
					if e.Text[edit.start:edit.end] == edit.text {
						continue
					}
					before := e.ids
					e.record(0, time.Time{}, false)
					full.record(0, time.Time{}, false)
					e.apply(edit)
					fullSourceEdit(full, edit)
					applied++
					incremental := &before[0] == &e.ids[0]
					if incremental {
						hits++
					}
					if ordinary && e.Mode == Writing {
						prose++
						if incremental {
							proseHits++
						}
					}
				}
				assertEquivalentManuscript(t, i, action, e, full)
			}
			t.Logf("%d of %d source edits reused the line projection (%d of %d ordinary writing edits, %d undos, %d redos)", hits, applied, proseHits, prose, undos, redos)
			if prose == 0 || proseHits*2 < prose || undos == 0 || redos == 0 {
				t.Fatal("random sequence did not cover incremental writing and history")
			}
			if !reflect.DeepEqual(e.Statistics(), full.Statistics()) {
				t.Fatal("manuscript, speaker or section statistics differ")
			}
		})
	}
}

func TestLiveProjectionRetainsEarlierSnapshots(t *testing.T) {
	const source = ": first\n: second .wait(1)\n: third"
	e := NewEditor(source)
	want := NewEditor(source)
	script, blocks := e.Script, e.Blocks
	e.UseLiveProjection()
	e.UseLiveProjection()
	lines := e.Script.Lines
	cells := e.Blocks[1].Fields
	tags := lines[1].Tags
	if len(cells) == 0 || len(tags) == 0 {
		t.Fatal("fixture needs an editable and tagged following beat")
	}
	for _, value := range []string{"文", "x"} {
		e.Type(value, time.Unix(1, 0))
		if &lines[0] != &e.Script.Lines[0] || &cells[0] != &e.Blocks[1].Fields[0] ||
			&tags[0] != &e.Script.Lines[1].Tags[0] {
			t.Fatal("ordinary input replaced the live line, field or tag storage")
		}
		if !reflect.DeepEqual(script, want.Script) || !reflect.DeepEqual(blocks, want.Blocks) {
			t.Fatal("an edit changed a snapshot taken before the window acquired the projection")
		}
		full := NewEditor(e.SourceText())
		if !reflect.DeepEqual(e.Script, full.Script) || !reflect.DeepEqual(e.Blocks, full.Blocks) {
			t.Fatal("the live source ranges differ from a complete parse and projection")
		}
	}
	if !e.Undo() || e.Text != source || !e.Redo() || !reflect.DeepEqual(blocks, want.Blocks) {
		t.Fatal("restoring history changed an earlier snapshot")
	}
}

func TestTypingBeforeChoicesKeepsOptionStructure(t *testing.T) {
	const source = "@defaultLang: ja\n: 一\n#choice\n* [@en: \"A long label\"]\n  [@ja: \"はい\"]\n  : 後"
	e := NewEditor(source)
	e.UseLiveProjection()
	options := maps.Clone(e.structure.options)
	if got := e.WordCount(); got != 4 || len(options) != 1 {
		t.Fatalf("fixture has %d words and %d options", got, len(options))
	}
	e.Type("変更", time.Unix(1, 0))
	if !maps.Equal(e.structure.options, options) {
		t.Fatal("inserting text before a choice rewrote its structure")
	}
	b, _ := e.block(e.SourceLineID(3))
	label, start, end := e.OriginalOption(b)
	if got := e.WordCount(); got != 6 || label != "はい" || e.Text[start:end] != label {
		t.Fatalf("after typing: %d words, original option %q at [%d,%d)", got, label, start, end)
	}
}

func TestLongBeatEditsShiftAllSourceRanges(t *testing.T) {
	source, err := os.ReadFile("testdata/benchmarks/10000.ktr")
	if err != nil {
		t.Fatal(err)
	}
	for _, live := range []bool{false, true} {
		e, full := NewEditor(string(source)), NewEditor(string(source))
		if live {
			e.UseLiveProjection()
		}
		for _, from := range []int{0, 2500, 5000, 7500, 9900} {
			index := from
			for !full.Script.Lines[index].IsBeat() {
				index++
			}
			at := full.Script.Lines[index].BodyStart
			edit := sourceEdit{start: at, end: at, text: "変更"}
			previous, expected := e.Script, full.Script
			e.apply(edit)
			if !live && !reflect.DeepEqual(previous, expected) {
				t.Fatalf("edit on line %d changed an earlier standalone Script", index)
			}
			fullSourceEdit(full, edit)
			assertEquivalentManuscript(t, index, "shift following ranges", e, full)
		}
	}
}

func randomizedSourceEdit(random *rand.Rand, e *Editor, action int) (sourceEdit, bool) {
	lines := e.Script.Lines
	index := random.Intn(len(lines))
	ordinary := action < 6
	for n := range len(lines) {
		i := (index + n) % len(lines)
		line := lines[i]
		if ordinary && line.IsBeat() && !line.Multiline && line.BodyStart < line.BodyEnd ||
			action == 14 && line.Kind == SpeakerDeclaration || action == 15 && len(line.Tags) > 0 ||
			action == 7 && line.Next > line.End {
			index = i
			break
		}
	}
	line := lines[index]
	var boundaries []int
	for offset := range e.Text[line.BodyStart:line.BodyEnd] {
		boundaries = append(boundaries, line.BodyStart+offset)
	}
	boundaries = append(boundaries, line.BodyEnd)
	point := random.Intn(len(boundaries))
	start, end := boundaries[point], boundaries[min(point+1, len(boundaries)-1)]
	switch action {
	case 0, 1, 2:
		return sourceEdit{start: start, end: start, text: "文"}, true
	case 3:
		return sourceEdit{start: start, end: end}, true
	case 4, 5:
		return sourceEdit{start: start, end: end, text: "字"}, true
	case 6:
		return sourceEdit{start: start, end: start, text: "\n"}, false
	case 7:
		return sourceEdit{start: line.End, end: line.Next}, false
	case 8, 9, 10, 11:
		return sourceEdit{start: line.ContentStart, end: line.ContentStart, text: [...]string{"*", "@", "#", "\t"}[action-8]}, false
	case 12:
		return sourceEdit{start: start, end: start, text: "文\r\n  @ja: ことば\n: Text"}, false
	case 13:
		return sourceEdit{start: line.Start, end: line.Next, dropID: e.ids[index]}, false
	case 14:
		at := line.BodyStart
		if line.Kind == SpeakerDeclaration {
			if eq := strings.IndexByte(e.Text[line.Start:line.End], '='); eq >= 0 {
				at = line.Start + eq + 1
			}
		}
		return sourceEdit{start: at, end: at, text: "名"}, false
	case 15:
		at := line.BodyEnd
		if len(line.Tags) != 0 {
			at = line.Tags[0].Start + 1
		}
		return sourceEdit{start: at, end: at, text: "x"}, false
	case 16:
		return sourceEdit{start: line.Start, end: line.Start, text: ": A new line\n", beforeLine: true}, false
	default:
		return sourceEdit{start: start, end: end, text: "'''"}, false
	}
}

// Use the old ID remapping followed by a complete parse and projection as the
// oracle for both classification and source identity.
func fullSourceEdit(e *Editor, edit sourceEdit) {
	starts := make(map[int]int, len(e.ids))
	shift := len(edit.text) - (edit.end - edit.start)
	afterBOM := edit.start == len("\ufeff") && strings.HasPrefix(e.Text, "\ufeff")
	for i := len(e.Script.Lines) - 1; i >= 0; i-- {
		line := e.Script.Lines[i]
		start, id := line.Start, e.ids[i]
		switch {
		case id == edit.dropID || edit.start < start && start < edit.end,
			start == edit.start && start < edit.end && edit.dropID != 0:
			delete(e.separators, id)
		case afterBOM && start == 0 && edit.beforeLine:
			starts[edit.start+shift] = id
		case afterBOM && start == edit.end && edit.dropID != 0 && start+shift == edit.start:
			starts[0] = id
		case start > edit.start || start == edit.start && edit.beforeLine:
			starts[start+shift] = id
		default:
			starts[start] = id
		}
	}
	if edit.newID != 0 {
		starts[edit.newStart] = edit.newID
	}
	e.setText(e.Text[:edit.start] + edit.text + e.Text[edit.end:])
	// Rebuild all editor analysis from its source, without calling apply.
	e.Script = Parse(e.Text)
	e.ids = make([]int, len(e.Script.Lines))
	for i, line := range e.Script.Lines {
		id := starts[line.Start]
		if id == 0 {
			id = e.allocateID()
		}
		e.ids[i] = id
	}
	e.structure = buildStructure(e.Text, e.Script)
	e.project()
}

func TestActiveBeatOverlayDefersCopiesAndShifts(t *testing.T) {
	const source = ": first beat\n: second beat .wait(1)\n: third beat"
	e := NewEditor(source)
	e.UseLiveProjection()

	initialTrailingLineStart := e.Script.Lines[1].Start
	initialTrailingBlockStart := e.Blocks[1].Line.Start
	initialTrailingCellStart := e.Blocks[1].Fields[1].Start
	initialRev := e.ProjectionRevision()

	// Consecutive typing in the first beat must stay in the overlay without
	// copying Editor.Text or shifting trailing line/block offsets.
	e.Type("A", time.Unix(1, 0))
	e.Type("B", time.Unix(1, 100*int64(time.Millisecond)))
	e.Type("文", time.Unix(1, 200*int64(time.Millisecond)))

	if e.overlay == nil {
		t.Fatal("expected active-beat overlay during consecutive typing")
	}
	if e.Text != source {
		t.Fatalf("Editor.Text was copied prematurely: got %q, want original %q", e.Text, source)
	}
	if e.Script.Lines[1].Start != initialTrailingLineStart ||
		e.Blocks[1].Line.Start != initialTrailingBlockStart ||
		e.Blocks[1].Fields[1].Start != initialTrailingCellStart {
		t.Fatal("trailing offsets were shifted before a flush boundary")
	}
	wantFull := ": AB文first beat\n: second beat .wait(1)\n: third beat"
	if e.TextLen() != len(wantFull) {
		t.Fatalf("TextLen() = %d, want %d", e.TextLen(), len(wantFull))
	}
	if !e.TextEquals(wantFull) || e.TextEquals(source) {
		t.Fatal("TextEquals did not match logical overlaid text")
	}
	if e.WordCount() != NewEditor(wantFull).WordCount() {
		t.Fatalf("WordCount() = %d, want %d", e.WordCount(), NewEditor(wantFull).WordCount())
	}
	if e.ProjectionRevision() != initialRev+3 {
		t.Fatalf("ProjectionRevision() = %d, want %d", e.ProjectionRevision(), initialRev+3)
	}
	if e.SingleBlockChangeSince(e.ProjectionRevision()-1) != e.Blocks[0].ID {
		t.Fatal("SingleBlockChangeSince did not report the active beat")
	}
	if body, ok := e.Blocks[0].Cell(BodyField); !ok || body.Text != "AB文first beat" {
		t.Fatalf("active beat body cell = %+v, ok=%v", body, ok)
	}

	// Switching from typing to Backspace starts a new undo group (materializing
	// the typing run for undo), and consecutive Backspaces then stay in the overlay.
	e.Handle(KeyInput{Key: Backspace, At: time.Unix(1, 300*int64(time.Millisecond))})
	if e.overlay == nil || e.Text != wantFull {
		t.Fatalf("first Backspace should materialize previous undo group and open overlay; overlay=%v, text=%q", e.overlay != nil, e.Text)
	}
	e.Handle(KeyInput{Key: Backspace, At: time.Unix(1, 400*int64(time.Millisecond))})
	if e.overlay == nil || e.Text != wantFull {
		t.Fatal("consecutive Backspace inside active beat prematurely copied Editor.Text")
	}
	wantAfterBackspace := ": Afirst beat\n: second beat .wait(1)\n: third beat"
	if !e.TextEquals(wantAfterBackspace) {
		t.Fatal("TextEquals did not reflect Backspace in overlay")
	}

	// Moving cursor to another beat flushes the overlay and shifts trailing offsets once.
	e.SetCursor(Position{Block: e.Blocks[1].ID, Field: BodyField}, false)
	if e.overlay != nil {
		t.Fatal("moving cursor to another beat did not flush overlay")
	}
	if e.Text != wantAfterBackspace {
		t.Fatalf("flushed Editor.Text = %q, want %q", e.Text, wantAfterBackspace)
	}
	fresh := NewEditor(wantAfterBackspace)
	if !reflect.DeepEqual(e.Script, fresh.Script) || !reflect.DeepEqual(e.Blocks, fresh.Blocks) {
		t.Fatal("flushed Script or Blocks differ from fresh NewEditor parse")
	}

	// Verify FinishWritingInput also flushes cleanly.
	e.Type("Z", time.Unix(2, 0))
	if e.overlay == nil {
		t.Fatal("expected overlay on second beat")
	}
	e.FinishWritingInput()
	if e.overlay != nil {
		t.Fatal("FinishWritingInput did not flush overlay")
	}
	wantSecond := ": Afirst beat\n: Zsecond beat .wait(1)\n: third beat"
	if e.Text != wantSecond {
		t.Fatalf("after FinishWritingInput, Editor.Text = %q, want %q", e.Text, wantSecond)
	}
	freshSecond := NewEditor(wantSecond)
	if !reflect.DeepEqual(e.Script, freshSecond.Script) || !reflect.DeepEqual(e.Blocks, freshSecond.Blocks) {
		t.Fatal("Script or Blocks after FinishWritingInput differ from fresh NewEditor parse")
	}
}

func assertEquivalentManuscript(t *testing.T, edit int, action string, e, full *Editor) {
	t.Helper()
	if e.SourceText() != full.SourceText() {
		t.Fatalf("edit %d (%s): source differs", edit, action)
	}
	speakers, undeclared := e.ScriptSpeakerManagement()
	fullSpeakers, fullUndeclared := full.ScriptSpeakerManagement()
	for _, check := range []struct {
		name      string
		got, want any
	}{
		{"Script", e.Script, full.Script},
		{"ids", e.ids, full.ids},
		{"structure", e.structure, full.structure},
		{"Blocks", e.Blocks, full.Blocks},
		{"blockIndex", e.blockIndex, full.blockIndex},
		{"slots", e.slots, full.slots},
		{"translationSlots", e.translationSlots, full.translationSlots},
		{"speaker diagnostics and usage", speakers, fullSpeakers},
		{"undeclared speakers", undeclared, fullUndeclared},
	} {
		if !reflect.DeepEqual(check.got, check.want) {
			t.Fatalf("edit %d (%s): %s differs", edit, action, check.name)
		}
	}
}
