package main

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/motion"
)

func TestIdleCaretRepaintsWithoutRebuildingTheView(t *testing.T) {
	a := newLab(&ktory.Document{Editor: ktory.NewEditor(": A quiet page")})
	builds := 0
	tester := ui.NewTesterWith(func(c *ui.Context) {
		builds++
		a.view(c)
	}, 780, 480, ui.TesterOptions{Now: time.Unix(1, 0)})
	tester.Advance(3 * time.Second)
	settled, frame := builds, a.paper.lastFrame
	if !a.paper.caretVisible {
		t.Fatal("fixture has no caret")
	}
	before := tester.Image()
	pixels := bytes.Clone(before.Pix)
	tester.Advance(motion.BreathPeriod / 2)
	after := tester.Image()
	if builds != settled || !a.paper.lastFrame.After(frame) {
		t.Fatalf("breathing caret advanced from %v to %v with %d view builds", frame, a.paper.lastFrame, builds-settled)
	}
	if got, want := a.paper.caretAlpha, float32(motion.Breath(a.paper.lastFrame.Sub(a.paper.lastAction))); got != want {
		t.Fatalf("painted caret opacity %v, want %v", got, want)
	}
	changed := 0
	x := int(a.paper.caretX.Value)
	y := int(a.paper.viewportTop + float32(a.paper.caretY.Value) - a.paper.scrollY())
	for row := range after.Rect.Dy() {
		for col := range after.Rect.Dx() {
			at := after.PixOffset(col, row)
			if !bytes.Equal(pixels[at:at+4], after.Pix[at:at+4]) {
				if col < x-1 || col > x+3 || row < y-1 || row > y+int(a.paper.caretH.Value)+1 {
					t.Fatalf("idle paint changed pixel (%d,%d) outside the caret", col, row)
				}
				changed++
			}
		}
	}
	if changed == 0 {
		t.Fatal("the caret did not change opacity on screen")
	}
	tester.Type("文")
	if builds == settled || a.doc.Editor.SourceText() != ": 文A quiet page" {
		t.Fatal("typing after idle did not update the manuscript")
	}
}

func TestPaperPlaceRowsMatchesFullPass(t *testing.T) {
	const source = "@defaultLang: zh\n@languages: zh, ja\n: 起点\n  @ja: 始まり\n" +
		"=== Tower ===\n  : 山\n  #choice.loop\n    + [再去] -> Tower\n    * [继续]\n      : 选中\n" +
		"=== Home ===\n  : 家\n  : 删除\n"
	editor := ktory.NewEditor(source + strings.Repeat("  : 离得很远\n", 32))
	editor.UseLiveProjection()
	paperView := func() *paper {
		width := manuscriptWidth(780)
		return &paper{width: width, left: manuscriptLeft(780, width), viewportHeight: 480, zoom: 1}
	}
	fast, reference := paperView(), paperView()
	var focus, typewriter, reduced bool
	var previewLine = -1
	var groupStart, groupEnd int
	var sawEntering, sawExiting, sawMissing, sawDim, sawHighlight bool
	springs := func(r *paperRow) [10]motion.Spring {
		return [10]motion.Spring{r.heightSpring, r.opacity, r.dim, r.highlight, r.slide, r.flowSlide,
			r.loopStyle, r.repeatStyle, r.untranslated, r.swap}
	}
	ids := func(rows []*paperRow) []int {
		ids := make([]int, len(rows))
		for i, row := range rows {
			ids[i] = row.id
		}
		return ids
	}
	advance := func(label string, frames int) {
		t.Helper()
		for frame := range frames {
			place := func(p *paper, run func(*paperRow, *paperRow, int, int, bool, bool, time.Duration) (bool, bool)) (bool, bool) {
				p.reduced = reduced
				key := p.makeLayoutKey(editor, false)
				if !p.ready || key != p.layoutKey {
					p.updateLayout(editor, key)
				}
				current := p.byID[editor.Cursor.Block]
				target := current
				if previewLine >= 0 {
					target = p.byID[editor.SourceLineID(previewLine)]
				}
				moving, structural := run(current, target, groupStart, groupEnd, focus, typewriter, 16*time.Millisecond)
				p.ready = true
				if p.wheel.Active() {
					p.applyScroll(p.wheel.Step(16*time.Millisecond), true)
				}
				return moving, structural
			}
			fastMoving, fastStructural := place(fast, fast.placeRows)
			fullMoving, fullStructural := place(reference, reference.placeAllRows)
			if fast.limit != reference.limit || fast.scrollY() != reference.scrollY() || len(fast.rows) != len(reference.rows) ||
				fastMoving != fullMoving || fastStructural != fullStructural {
				t.Fatalf("%s frame %d: limit %v/%v, scroll %v/%v, rows %d/%d, moving %v/%v, structural %v/%v",
					label, frame, fast.limit, reference.limit, fast.scrollY(), reference.scrollY(), len(fast.rows), len(reference.rows),
					fastMoving, fullMoving, fastStructural, fullStructural)
			}
			if !slices.Equal(ids(fast.pointerRows), ids(reference.pointerRows)) ||
				!slices.Equal(ids(fast.slidingPointerRows), ids(reference.slidingPointerRows)) {
				t.Fatalf("%s frame %d: pointer rows differ", label, frame)
			}
			for i, row := range fast.rows {
				want := reference.rows[i]
				if row.id != want.id || row.y != want.y || row.exiting != want.exiting || springs(row) != springs(want) ||
					row.widthSpring != want.widthSpring || row.nameSwap != want.nameSwap ||
					(row.old != nil) != (want.old != nil) || (row.oldName != nil) != (want.oldName != nil) {
					t.Fatalf("%s frame %d row %d: id %d/%d, y %v/%v, springs %v/%v",
						label, frame, i, row.id, want.id, row.y, want.y, springs(row), springs(want))
				}
				sawEntering = sawEntering || !row.exiting && row.opacity.Value < 1
				sawExiting = sawExiting || row.exiting
				sawMissing = sawMissing || row.untranslated.Value > 0
				sawDim = sawDim || row.dim.Value < 1
				sawHighlight = sawHighlight || row.highlight.Value > 0
			}
		}
	}
	cursor := func(line int, field ktory.Field, off int) {
		t.Helper()
		id := editor.SourceLineID(line)
		editor.SetCursor(ktory.Position{Block: id, Field: field, Offset: off}, false)
		if editor.Cursor.Block != id || editor.Cursor.Field != field || editor.Cursor.Offset != off {
			t.Fatalf("line %d, requested field %v at %d, got %+v", line, field, off, editor.Cursor)
		}
	}

	advance("initial", 30)
	cursor(2, ktory.BodyField, len("起点"))
	editor.Type("加字", time.Unix(1, 0))
	advance("type", 30)
	editor.Type(strings.Repeat("海边的灯光", 50), time.Unix(1, 0).Add(time.Second))
	advance("wrap a typing line", 30)
	cursor(12, ktory.BodyField, len("删除"))
	editor.Paste(": 新行\n: 下行")
	advance("insert lines", 6)
	if !editor.Undo() {
		t.Fatal("undo did not remove the inserted line")
	}
	advance("delete line", 40)
	cursor(4, ktory.StopField, 0)
	focus, typewriter = true, true
	advance("focus and typewriter on", 25)
	previewLine, groupStart, groupEnd = 7, 6, 10
	advance("focus on a pending choice group", 25)
	focus, typewriter, previewLine = false, false, -1
	advance("focus and typewriter off", 25)
	for _, p := range []*paper{fast, reference} {
		p.inputScroll(ui.InputEvent{DY: 490, Time: time.Unix(2, 0)})
	}
	advance("scroll", 45)
	editor.SetMode(ktory.Performance)
	advance("expand source around choices", 40)
	editor.SetMode(ktory.Writing)
	advance("collapse source around choices", 40)
	editor.BeginFlow(ktory.FlowLoopChoice)
	advance("expand a choice draft", 10)
	editor.Handle(ktory.KeyInput{Key: ktory.Escape})
	advance("collapse a choice draft", 40)
	editor.SetTranslationLanguages("zh", "ja")
	editor.SetMode(ktory.TranslationMode)
	advance("missing translations", 10)
	reduced = true
	advance("reduce motion mid-transition", 4)
	reduced = false
	advance("restore motion", 30)
	if len(fast.rowMotion.active) != 0 {
		t.Fatalf("%d rows remain active after their springs settle", len(fast.rowMotion.active))
	}
	if !sawEntering || !sawExiting || !sawMissing || !sawDim || !sawHighlight {
		t.Fatalf("fixture missed entering=%v, exiting=%v, missing=%v, dim=%v, highlight=%v",
			sawEntering, sawExiting, sawMissing, sawDim, sawHighlight)
	}
}

// Keep the pre-optimization placement loop as the frame-by-frame reference.
func (p *paper) placeAllRows(current, focusRow *paperRow, groupStart, groupEnd int, focus, typewriter bool, dt time.Duration) (moving, structural bool) {
	top := float32(0)
	if typewriter {
		top = p.viewportHeight / 2
	}
	y := top
	rows := p.rows[:0]
	previousPointerRows, previousSliding := p.pointerRows, p.slidingPointerRows
	p.pointerRows, p.slidingPointerRows = p.pointerRows[:0], p.slidingPointerRows[:0]
	for _, row := range p.rows {
		height := float64(row.height)
		if row.exiting {
			height = 0
		}
		structural = step(&row.heightSpring, height, dt, motion.Layout, false, p.reduced) || structural
		moving = stepVisibility(&row.loopStyle, row.loop, dt, p.reduced || !p.ready) || moving
		moving = stepVisibility(&row.repeatStyle, row.repeat, dt, p.reduced || !p.ready) || moving
		moving = step(&row.slide, 0, dt, motion.Layout, false, p.reduced) || moving
		moving = stepVisibility(&row.opacity, !row.exiting, dt, p.reduced) || moving
		moving = stepVisibility(&row.untranslated, row.missing, dt, p.reduced || !p.ready) || moving
		if row.exiting && row.heightSpring.Value == 0 && row.opacity.Value == 0 {
			continue
		}
		if row.flowSlidePending {
			row.flowSlide.Snap(float64(row.y - y))
			row.flowSlidePending = false
		}
		moving = step(&row.flowSlide, 0, dt, motion.Layout, false, p.reduced) || moving
		row.y = y + float32(row.flowSlide.Value)
		y += float32(max(0, row.heightSpring.Value))
		if !row.exiting && row.heightSpring.Value > 0 &&
			(row.transfer.valid() || row.flow.description != "" || row.multilineLink.W > 0 || row.repeat) {
			if row.flowSlide.Value == 0 {
				p.pointerRows = append(p.pointerRows, row)
			} else {
				p.slidingPointerRows = append(p.slidingPointerRows, row)
			}
		}
		dim := float64(1)
		inGroup := row.lineIndex >= groupStart && row.lineIndex < groupEnd
		if focus && focusRow != nil && row.owner != focusRow.owner && !inGroup {
			dim = .35
		}
		dimDT := dt
		if row.dim.Target != dim {
			dimDT = min(dt, time.Second/60)
		}
		moving = step(&row.dim, dim, dimDT, motion.Control, true, p.reduced) || moving
		highlight, phase := float64(0), motion.Control
		if row.stop && current == row {
			highlight, phase = 1, motion.Press
		}
		moving = step(&row.highlight, highlight, dt, phase, true, p.reduced) || moving
		if row.old != nil {
			moving = step(&row.widthSpring, float64(row.contentWidth()), dt, motion.Layout, false, p.reduced) || moving
			if step(&row.swap, 1, dt, motion.Control, true, p.reduced) {
				moving = true
			} else {
				row.old = nil
			}
		}
		if row.oldName != nil {
			if step(&row.nameSwap, 1, dt, motion.Press, true, p.reduced) {
				moving = true
			} else {
				row.oldName = nil
			}
		}
		rows = append(rows, row)
	}
	clear(previousPointerRows[min(len(previousPointerRows), len(p.pointerRows)):])
	clear(previousSliding[min(len(previousSliding), len(p.slidingPointerRows)):])
	p.rows = rows
	if typewriter {
		y += p.viewportHeight / 2
	}
	p.limit = float64(max(0, y-p.viewportHeight))
	return moving || structural, structural
}
