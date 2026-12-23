package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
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
			row.choiceOutside != full.choiceOutside || len(row.texts) != len(full.texts) || len(row.chips) != len(full.chips) {
			t.Fatalf("row %d does not match the complete layout", i)
		}
		for j, text := range row.texts {
			expected := full.texts[j]
			if text.value != expected.value || text.font != expected.font || text.color != expected.color ||
				text.field != expected.field || text.x != expected.x || text.y != expected.y ||
				text.inlineObjects != expected.inlineObjects || text.suffix != expected.suffix || text.hasSuffix != expected.hasSuffix ||
				!slices.Equal(text.lines, expected.lines) {
				t.Fatalf("row %d text %d does not match the complete layout", i, j)
			}
		}
		for j, chip := range row.chips {
			expected := full.chips[j]
			if chip.box != expected.box || chip.ink != expected.ink || chip.field != expected.field ||
				chip.offset != expected.offset || chip.label.width != expected.label.width ||
				chip.label.height != expected.label.height || !slices.Equal(chip.label.lines, expected.label.lines) {
				t.Fatalf("row %d chip %d does not match the complete layout", i, j)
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

const paperPerformanceIncrementalSource = `@defaultLang: zh
@speaker mei: zh=小美

#.bgm(rain)
mei: 到站。 .bgm(train).mood(calm)
  .cg(station)
  @ja: 着いた。
#choice
  * [先停一下] .mood(wait)
    : 等待。 .sfx(wind)
  * [继续]
    : 前进。
: 回来了。 .bgm(home)`

func performanceTestEditor(t *testing.T, source string, cursorLine int) *ktory.Editor {
	t.Helper()
	e := ktory.NewEditor(source)
	e.SetMode(ktory.Performance)
	e.SetCursor(ktory.Position{Block: e.SourceLineID(cursorLine), Field: ktory.BodyField}, false)
	if e.Cursor.Block != e.SourceLineID(cursorLine) || e.Cursor.Field != ktory.BodyField {
		t.Fatalf("fixture has no body at source line %d", cursorLine)
	}
	return e
}

func TestPaperCursorMovementReusesPerformanceLayout(t *testing.T) {
	e := performanceTestEditor(t, paperPerformanceIncrementalSource, 4)
	p := incrementalTestPaper(e)
	p.updateLayout(e, p.makeLayoutKey(e, false))
	p.ready = true
	p.placeRows(nil, nil, 0, 0, false, false, 0)
	before := &p.rows[0]
	for _, line := range []int{9, 11, 12, 4} {
		e.SetCursor(ktory.Position{Block: e.SourceLineID(line), Field: ktory.BodyField}, false)
		if e.Cursor.Block != e.SourceLineID(line) || e.Cursor.Field != ktory.BodyField {
			t.Fatalf("fixture has no body at source line %d", line)
		}
		p.updateLayout(e, p.makeLayoutKey(e, false))
		p.placeRows(nil, nil, 0, 0, false, false, 0)
		if &p.rows[0] != before {
			t.Fatalf("moving the performance cursor to line %d rebuilt the row layout", line)
		}
		requirePaperMatchesFull(t, p, e, false)
	}
}

func TestPaperPerformanceIncrementalTaggedBeatWrapAndUndo(t *testing.T) {
	e := performanceTestEditor(t, paperPerformanceIncrementalSource, 4)
	p := incrementalTestPaper(e)
	p.updateLayout(e, p.makeLayoutKey(e, false))
	p.ready = true
	p.placeRows(nil, nil, 0, 0, false, false, 0)

	beat := p.byID[e.Cursor.Block]
	if beat == nil || len(beat.chips) != 2 || len(p.choices) != 1 {
		t.Fatal("fixture must start in a tagged beat above a choice")
	}
	untouched := p.byID[e.SourceLineID(12)]
	if untouched == nil || len(untouched.chips) != 1 {
		t.Fatal("fixture must contain an untouched tagged beat")
	}
	untouchedShape := untouched.texts[1].layout
	beforeList, beforeChoice, beforeHeight := &p.rows[0], p.choices[0], beat.height
	beforeChipCacheSize := len(p.chipLayouts)
	beforeCaret, _, _ := p.documentGeometry(e.Cursor)

	e.Type(strings.Repeat("舞台灯光慢慢亮起来，海风穿过了站台。", 10), time.Unix(1, 0))
	p.updateLayout(e, p.makeLayoutKey(e, false))
	p.placeRows(nil, nil, 0, 0, false, false, 0)

	if &p.rows[0] != beforeList || p.choices[0] != beforeChoice {
		t.Fatal("performance body edit replaced untouched row or choice indexes")
	}
	if p.byID[e.Cursor.Block] != beat || beat.height <= beforeHeight {
		t.Fatal("edited tagged beat was not updated in place to wrap its text")
	}
	if untouched.texts[1].layout != untouchedShape {
		t.Fatal("unrelated tagged beat lost its existing text shape")
	}
	if len(p.chipLayouts) != beforeChipCacheSize {
		t.Fatalf("incremental beat edit clobbered full chip cache: got %d, want %d", len(p.chipLayouts), beforeChipCacheSize)
	}
	curBlock, _ := e.CursorBlock()
	if got := p.widthLayout.projection.blocks[beat.order]; got.ID != beat.id || got.Line.BodyEnd != curBlock.Line.BodyEnd {
		t.Fatal("performance projection block was not synchronized after incremental edit")
	}
	requirePaperMatchesFull(t, p, e, false)

	if !e.Undo() || e.Text != paperPerformanceIncrementalSource {
		t.Fatal("could not undo the performance wrapping edit")
	}
	p.updateLayout(e, p.makeLayoutKey(e, false))
	p.placeRows(nil, nil, 0, 0, false, false, 0)
	if &p.rows[0] != beforeList {
		t.Fatal("undoing a performance beat edit rebuilt the full row layout")
	}
	if caret, _, ok := p.documentGeometry(e.Cursor); !ok || caret != beforeCaret ||
		p.byID[e.Cursor.Block].height != beforeHeight {
		t.Fatal("undo did not restore the original caret and row height")
	}
	requirePaperMatchesFull(t, p, e, false)
}

func TestPaperPerformanceIncrementalFallsBack(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*testing.T, *ktory.Editor, *paper)
		edit  func(*testing.T, *ktory.Editor, *paper)
	}{
		{
			name: "edit tags on beat",
			edit: func(_ *testing.T, e *ktory.Editor, _ *paper) {
				e.SetCursor(ktory.Position{Block: e.Cursor.Block, Field: ktory.BodyField, Offset: len("到站。")}, false)
				e.Type(" .sfx(bell)", time.Unix(1, 0))
			},
		},
		{
			name: "enter selection across beats",
			edit: func(_ *testing.T, e *ktory.Editor, _ *paper) {
				e.SetCursor(ktory.Position{Block: e.SourceLineID(9), Field: ktory.BodyField}, true)
			},
		},
		{
			name: "exit selection to another beat",
			setup: func(_ *testing.T, e *ktory.Editor, _ *paper) {
				e.SetCursor(ktory.Position{Block: e.SourceLineID(9), Field: ktory.BodyField}, true)
			},
			edit: func(_ *testing.T, e *ktory.Editor, _ *paper) {
				e.SetCursor(ktory.Position{Block: e.SourceLineID(11), Field: ktory.BodyField}, false)
			},
		},
		{
			name: "activate raw tag field",
			edit: func(_ *testing.T, e *ktory.Editor, _ *paper) {
				e.SetCursor(ktory.Position{Block: e.Cursor.Block, Field: ktory.TagField}, false)
			},
		},
		{
			name: "leave raw tag field",
			setup: func(_ *testing.T, e *ktory.Editor, _ *paper) {
				e.SetCursor(ktory.Position{Block: e.Cursor.Block, Field: ktory.TagField}, false)
			},
			edit: func(_ *testing.T, e *ktory.Editor, _ *paper) {
				e.SetCursor(ktory.Position{Block: e.Cursor.Block, Field: ktory.BodyField}, false)
			},
		},
		{
			name: "activate search raw row",
			edit: func(_ *testing.T, e *ktory.Editor, p *paper) {
				block, _ := e.CursorBlock()
				p.search = &searchState{open: true, revision: 1, lines: map[int]ktory.Block{block.ID: block}}
			},
		},
		{
			name: "move to non-beat raw row",
			edit: func(_ *testing.T, e *ktory.Editor, _ *paper) {
				e.SetCursor(ktory.Position{Block: e.SourceLineID(3), Field: ktory.RawField}, false)
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			e := performanceTestEditor(t, paperPerformanceIncrementalSource, 4)
			p := incrementalTestPaper(e)
			if test.setup != nil {
				test.setup(t, e, p)
			}
			p.updateLayout(e, p.makeLayoutKey(e, false))
			p.ready = true
			p.placeRows(nil, nil, 0, 0, false, false, 0)
			before := &p.rows[0]

			test.edit(t, e, p)
			p.updateLayout(e, p.makeLayoutKey(e, false))
			p.placeRows(nil, nil, 0, 0, false, false, 0)
			if &p.rows[0] == before {
				t.Fatal("performance incremental path was reused across a raw, tag, or selection transition")
			}
			if p.search == nil {
				requirePaperMatchesFull(t, p, e, false)
			}
		})
	}
}

func TestPaperAddChipsReusesCacheAndSkipsPlainBodyShaping(t *testing.T) {
	e := performanceTestEditor(t, paperPerformanceIncrementalSource, 11)
	p := incrementalTestPaper(e)
	p.reconcile(e, false)

	beatRow := p.byID[e.SourceLineID(4)]
	optionRow := p.byID[e.SourceLineID(8)]
	commandRow := p.byID[e.SourceLineID(3)]
	attachmentRow := p.byID[e.SourceLineID(5)]
	if beatRow == nil || optionRow == nil || commandRow == nil || attachmentRow == nil {
		t.Fatal("fixture missing tagged beat, option, command, or attachment row")
	}
	if len(beatRow.chips) == 0 || len(optionRow.chips) == 0 || len(commandRow.chips) == 0 || len(attachmentRow.chips) == 0 {
		t.Fatal("expected chips on beat, option, command, and attachment rows")
	}

	// Tagged beats and tagged options must not invoke plain-body p.manuscript shaping.
	for spec := range p.layouts {
		if spec.text == "到站。" || spec.text == "先停一下" {
			t.Fatalf("plain-body layout was shaped and cached for tagged text %q", spec.text)
		}
	}

	beatLayout := beatRow.texts[1].layout
	optionLayout := optionRow.texts[1].layout
	if beatLayout == nil || optionLayout == nil {
		t.Fatal("expected non-nil shaped layouts for tagged beat and option")
	}
	firstPassChips := make(map[chipLayoutSpec]*ui.TextLayout, len(p.chipLayouts))
	for spec, cached := range p.chipLayouts {
		if cached.shape.layout == nil {
			t.Fatalf("chip cache entry has nil layout: %+v", spec)
		}
		firstPassChips[spec] = cached.shape.layout
	}
	if len(firstPassChips) < 4 {
		t.Fatalf("expected at least 4 cached chip layouts (beat, option, command, attachment), got %d", len(firstPassChips))
	}

	p.reconcile(e, false)
	if p.byID[e.SourceLineID(4)].texts[1].layout != beatLayout {
		t.Fatal("tagged beat did not reuse cached shapedText pointer across reconcile")
	}
	if p.byID[e.SourceLineID(8)].texts[1].layout != optionLayout {
		t.Fatal("tagged option did not reuse cached shapedText pointer across reconcile")
	}
	if len(p.chipLayouts) != len(firstPassChips) {
		t.Fatalf("chip cache size changed across identical reconcile: got %d, want %d", len(p.chipLayouts), len(firstPassChips))
	}
	for spec, wantLayout := range firstPassChips {
		got, ok := p.chipLayouts[spec]
		if !ok || got.shape.layout != wantLayout {
			t.Fatalf("chip cache did not reuse shapedText pointer for spec %+v", spec)
		}
	}
	p.placeRows(nil, nil, 0, 0, false, false, 0)
	requirePaperMatchesFull(t, p, e, false)
}
