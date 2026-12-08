package main

import (
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"unicode/utf8"

	ktory "ktorium"
)

func TestProblemsMatchFullParseAfterEditing(t *testing.T) {
	const source = ": Opening\nUnknown: Dialogue .wait(no)\n-> Missing\n=== Unreachable ===\n  : A beat"
	e := ktory.NewEditor(source)
	e.UseLiveProjection()
	e.Type("先", time.Unix(1, 0))
	if compareManuscriptProblems(t, "type before a tag and a missing target", e) == 0 {
		t.Fatal("fixture did not produce diagnostics")
	}
	e.Paste(": More\n: lines")
	compareManuscriptProblems(t, "paste two lines", e)
	if !e.Undo() {
		t.Fatal("paste could not be undone")
	}
	compareManuscriptProblems(t, "undo", e)
	if !e.Redo() {
		t.Fatal("paste could not be redone")
	}
	compareManuscriptProblems(t, "redo", e)
}

func compareManuscriptProblems(t *testing.T, label string, e *ktory.Editor) int {
	t.Helper()
	problems := func(editor *ktory.Editor) []scriptProblem {
		issues := scanScriptProblemsWithAssets(editor, projectContext{}, nil, nil)
		return appendStructureProblems(editor, buildStructureGraphForEditor(editor), issues)
	}
	full := ktory.NewEditor(e.Text)
	got, want := problems(e), problems(full)
	for i := range got {
		if got[i].lineID != e.SourceLineID(got[i].line) {
			t.Fatalf("%s: wrong diagnostic source identity for %+v", label, got[i])
		}
		// A freshly opened script numbers lines in their current physical order.
		got[i].lineID = full.SourceLineID(got[i].line)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("%s: diagnostics differ after full parse\ngot  %+v\nwant %+v", label, got, want)
	}
	return len(want)
}

func TestRandomManuscriptProblemsMatchFullParse(t *testing.T) {
	root := filepath.Join("..", "..")
	fixtures := []string{"testdata/benchmarks/5000.ktr", "testdata/benchmarks/10000.ktr"}
	if err := fs.WalkDir(os.DirFS(root), "samples", func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && filepath.Ext(path) == ".ktr" {
			fixtures = append(fixtures, path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			raw, err := os.ReadFile(filepath.Join(root, fixture))
			if err != nil {
				t.Fatal(err)
			}
			e := ktory.NewEditor(string(raw))
			e.UseLiveProjection()
			e.SetMode(ktory.ScriptMode)
			rng := rand.New(rand.NewSource(20261208))
			for step := range 2000 {
				switch step % 10 {
				case 8:
					if !e.Undo() {
						t.Fatalf("step %d: undo failed", step)
					}
				case 9:
					if !e.Redo() {
						t.Fatalf("step %d: redo failed", step)
					}
				default:
					index := rng.Intn(len(e.Script.Lines))
					line := e.Script.Lines[index]
					start := line.Start + rng.Intn(line.End-line.Start+1)
					for start < line.End && !utf8.RuneStart(e.Text[start]) {
						start++
					}
					end := start
					text := [...]string{"文", "名", "字", "", "*", "@", "#", "\n-> Missing\n: 新行"}[step%10]
					switch step % 10 {
					case 2, 3:
						_, width := utf8.DecodeRuneInString(e.Text[start:line.Next])
						end += width
						if start == end {
							text = "。"
						}
					case 4, 5, 6:
						start, end = line.ContentStart, line.ContentStart
					}
					pos := ktory.Position{Block: e.SourceLineID(index), Field: ktory.RawField, Offset: start - line.Start}
					e.SetCursor(pos, false)
					if end > line.End {
						e.SetCursor(ktory.Position{Block: e.SourceLineID(index + 1), Field: ktory.RawField}, true)
					} else {
						pos.Offset = end - line.Start
						e.SetCursor(pos, true)
					}
					if text == "" {
						e.Handle(ktory.KeyInput{Key: ktory.Backspace})
					} else {
						e.Paste(text)
					}
				}
				compareManuscriptProblems(t, fmt.Sprintf("edit %d", step), e)
			}
		})
	}
}
