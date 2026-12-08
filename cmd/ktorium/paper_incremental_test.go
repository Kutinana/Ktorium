package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	ktory "ktorium"
)

const paperIncrementalSource = `@defaultLang: zh
@speaker mei: zh=小美

mei: 到站。
  @ja: 着いた。
#choice
  * [先停一下]
    : 等待。
  * [继续]
    : 前进。
: 回来了。`

func incrementalTestPaper(e *ktory.Editor) *paper {
	const viewport = 540
	width := manuscriptWidthFor(viewport, e.Mode)
	return &paper{
		width: width, left: manuscriptLeft(viewport, width),
		viewportWidth: viewport, viewportHeight: 270,
		font: scriptFont(e.Script.Language), palette: colors(false), reduced: true,
	}
}

func TestPaperCursorMovementReusesWritingLayout(t *testing.T) {
	e := ktory.NewEditor(paperIncrementalSource)
	p := incrementalTestPaper(e)
	p.updateLayout(e, p.makeLayoutKey(e, false))
	p.ready = true
	p.placeRows(nil, nil, 0, 0, false, false, 0)
	before := &p.rows[0]
	for _, line := range []int{9, 7, 3} {
		e.SetCursor(ktory.Position{Block: e.SourceLineID(line), Field: ktory.BodyField}, false)
		if e.Cursor.Block != e.SourceLineID(line) || e.Cursor.Field != ktory.BodyField {
			t.Fatalf("fixture has no body at source line %d", line)
		}
		p.updateLayout(e, p.makeLayoutKey(e, false))
		p.placeRows(nil, nil, 0, 0, false, false, 0)
		if &p.rows[0] != before {
			t.Fatalf("moving the writing cursor to line %d rebuilt the row layout", line)
		}
		requirePaperMatchesFull(t, p, e, false)
	}
}

func TestPaperIncrementalWrapAndUndoMatchFullLayout(t *testing.T) {
	e := ktory.NewEditor(paperIncrementalSource)
	p := incrementalTestPaper(e)
	p.updateLayout(e, p.makeLayoutKey(e, false))
	p.ready = true
	p.placeRows(nil, nil, 0, 0, false, false, 0)

	beat := p.byID[e.Cursor.Block]
	if beat == nil || len(p.choices) != 1 {
		t.Fatal("fixture must start in a beat above a choice")
	}
	untouched := p.rows[len(p.rows)-1]
	untouchedShape := untouched.texts[len(untouched.texts)-1].layout
	beforeList, beforeChoice, beforeHeight := &p.rows[0], p.choices[0], beat.height
	beforeCaret, _, _ := p.documentGeometry(e.Cursor)
	e.Type(strings.Repeat("舞台灯光慢慢亮起来，海风穿过了站台。", 12), time.Unix(1, 0))
	p.updateLayout(e, p.makeLayoutKey(e, false))
	p.placeRows(nil, nil, 0, 0, false, false, 0)
	if &p.rows[0] != beforeList || p.choices[0] != beforeChoice {
		t.Fatal("ordinary body edit replaced untouched row or choice indexes")
	}
	if p.byID[e.Cursor.Block] != beat || beat.height <= beforeHeight {
		t.Fatal("edited beat was not updated in place to wrap its text")
	}
	if current := untouched.texts[len(untouched.texts)-1].layout; current != untouchedShape {
		t.Fatal("unrelated beat lost its existing text shape")
	}
	requirePaperMatchesFull(t, p, e, false)

	if !e.Undo() || e.Text != paperIncrementalSource {
		t.Fatal("could not undo the wrapping edit")
	}
	p.updateLayout(e, p.makeLayoutKey(e, false))
	p.placeRows(nil, nil, 0, 0, false, false, 0)
	if caret, _, ok := p.documentGeometry(e.Cursor); !ok || caret != beforeCaret ||
		p.byID[e.Cursor.Block].height != beforeHeight {
		t.Fatal("undo did not restore the original caret and row height")
	}
	requirePaperMatchesFull(t, p, e, false)
}

func TestPaperIncrementalFallsBackForStructureAndContextChanges(t *testing.T) {
	tests := []struct {
		name string
		edit func(*testing.T, *ktory.Editor, *paper) bool
	}{
		{"insert a row", func(t *testing.T, e *ktory.Editor, _ *paper) bool {
			replaceIncrementalTestSource(t, e, "mei: 到站。\n  @ja: 着いた。", "mei: 到站。\n  @ja: 着いた。\n: 新增。")
			return false
		}},
		{"change local indentation", func(t *testing.T, e *ktory.Editor, _ *paper) bool {
			replaceIncrementalTestSource(t, e, "mei: 到站。", "  mei: 到站。")
			return false
		}},
		{"change a speaker declaration", func(t *testing.T, e *ktory.Editor, _ *paper) bool {
			replaceIncrementalTestSource(t, e, "zh=小美", "zh=美玲")
			return false
		}},
		{"change the view", func(_ *testing.T, e *ktory.Editor, _ *paper) bool {
			e.SetMode(ktory.Performance)
			return false
		}},
		{"resize while typing", func(_ *testing.T, e *ktory.Editor, p *paper) bool {
			p.viewportWidth -= 100
			p.width = manuscriptWidthFor(p.viewportWidth, e.Mode)
			p.left = manuscriptLeft(p.viewportWidth, p.width)
			e.Type("窗", time.Unix(1, 0))
			return false
		}},
		{"change theme while typing", func(_ *testing.T, e *ktory.Editor, _ *paper) bool {
			e.Type("灯", time.Unix(1, 0))
			return true
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			e := ktory.NewEditor(paperIncrementalSource)
			p := incrementalTestPaper(e)
			p.updateLayout(e, p.makeLayoutKey(e, false))
			p.ready = true
			before := &p.rows[0]
			dark := test.edit(t, e, p)
			p.updateLayout(e, p.makeLayoutKey(e, dark))
			p.placeRows(nil, nil, 0, 0, false, false, 0)
			if &p.rows[0] == before {
				t.Fatal("layout indexes were reused across a structural or presentation change")
			}
			requirePaperMatchesFull(t, p, e, dark)
		})
	}
}

func replaceIncrementalTestSource(t *testing.T, e *ktory.Editor, old, replacement string) {
	t.Helper()
	start := strings.Index(e.Text, old)
	if start < 0 || !e.ApplyScriptSettingsEdits(ktory.ScriptSettingsEdit{Start: start, End: start + len(old), Text: replacement}) {
		t.Fatalf("could not replace %q in fixture", old)
	}
}

func requirePaperMatchesFull(t *testing.T, got *paper, e *ktory.Editor, dark bool) {
	t.Helper()
	want := incrementalTestPaper(e)
	want.width, want.left, want.viewportWidth = got.width, got.left, got.viewportWidth
	want.palette = colors(dark)
	want.reconcile(e, false)
	want.placeRows(nil, nil, 0, 0, false, false, 0)
	if len(got.rows) != len(want.rows) || len(got.choices) != len(want.choices) || got.limit != want.limit {
		t.Fatalf("rows, choice bounds or scroll limit differ from full layout, got %d/%d/%v, want %d/%d/%v",
			len(got.rows), len(got.choices), got.limit, len(want.rows), len(want.choices), want.limit)
	}
	for i, row := range got.rows {
		full := want.rows[i]
		if row.id != full.id || row.owner != full.owner || row.lineIndex != full.lineIndex ||
			row.sectionID != full.sectionID || row.kind != full.kind || row.raw != full.raw ||
			row.x != full.x || row.y != full.y || row.height != full.height || row.trailing != full.trailing ||
			row.choiceOutside != full.choiceOutside || len(row.texts) != len(full.texts) {
			t.Fatalf("row %d does not match the complete layout", i)
		}
		for j, text := range row.texts {
			expected := full.texts[j]
			if text.value != expected.value || text.font != expected.font || text.color != expected.color ||
				text.field != expected.field || text.x != expected.x || text.y != expected.y ||
				!slices.Equal(text.lines, expected.lines) {
				t.Fatalf("row %d text %d does not match the complete layout", i, j)
			}
		}
	}
	for i, choice := range got.choices {
		if choice.rect() != want.choices[i].rect() {
			t.Fatalf("choice %d bounds differ from full layout", i)
		}
	}
	geom, middle, ok := got.documentGeometry(e.Cursor)
	wantGeom, wantMiddle, wantOK := want.documentGeometry(e.Cursor)
	if geom != wantGeom || middle != wantMiddle || ok != wantOK {
		t.Fatal("caret geometry differs from full layout")
	}
}
