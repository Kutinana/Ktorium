package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
)

func TestPaperChoiceLayoutAndRhythmStop(t *testing.T) {
	const source = "#.stopBgm(fade=3).wait(seconds=3).next\n: 外面的拍\n#choice\n  * [@zh: \"第一项\"]\n    : 分支\n  * [@zh: \"第二项\"]\n    -> Watch\n=== Watch ==="
	a, tester := openTestLab(t, source, 1040)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	outer := a.paper.byID[positionAt(t, a, 1, ktory.BodyField, 0).Block]
	marker := a.paper.byID[positionAt(t, a, 0, ktory.StopField, 0).Block]
	if marker.height != 20 || marker.texts[0].value != "#" || marker.texts[1].value != "stopBgm · wait · next" {
		t.Fatalf("rhythm marker geometry or text: %+v", marker.paperRowLayout)
	}
	for _, spec := range []struct {
		line  int
		field ktory.Field
	}{{3, ktory.OptionField}, {4, ktory.BodyField}, {6, ktory.StopField}} {
		row := a.paper.byID[positionAt(t, a, spec.line, spec.field, 0).Block]
		if row.x-outer.x != 40 || row.body-outer.body != 40 {
			t.Fatalf("choice row at source line %d shifted left/right by %.1f/%.1f", spec.line+1, row.x-outer.x, row.body-outer.body)
		}
	}
	rules := 0
	for _, row := range a.paper.rows {
		if row.rule {
			rules++
			if row.x-outer.x != 40 || row.height != 17 || row.right != outer.right {
				t.Fatalf("choice rule geometry: %+v", row.paperRowLayout)
			}
		}
	}
	if rules != 3 {
		t.Fatalf("choice has %d rules, want top, separator and bottom", rules)
	}
	tester.SetSize(1200, 640)
	if a.paper.byID[outer.id].x != 140 {
		t.Fatalf("920 px paper moved to %.1f after resizing; want 140", a.paper.byID[outer.id].x)
	}
}

func TestPaperInlineTagsOnlyExpandWhenEntered(t *testing.T) {
	const source = "yue: 远处的光。 .bg(lighthouse_fog).wait(seconds=3)\n: 另一拍"
	a, tester := openTestLab(t, source, 1040)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	tester.Key(ui.Ctrl, ui.Key2)
	place(t, a, tester, 0, ktory.BodyField, 0)
	id := a.doc.Editor.Cursor.Block
	row := a.paper.byID[id]
	if row.raw || len(row.chips) != 2 {
		t.Fatal("editing body expanded the inline tags")
	}
	chip := row.chips[0].box
	pos, ok := a.paper.hit(chip.X+chip.W/2, row.y+chip.Y+chip.H/2-a.paper.scrollY())
	if !ok || pos.Block != id || pos.Field != ktory.TagField {
		t.Fatalf("inline tag hit produced %+v, %v", pos, ok)
	}
	a.doc.Editor.SetCursor(pos, false)
	tester.Frame()
	row = a.paper.byID[id]
	if !row.raw || len(row.chips) != 0 || !strings.Contains(row.texts[1].value, ".bg(") {
		t.Fatal("entering a tag did not expose its original text")
	}
	tester.Key(0, ui.KeyLeft)
	tester.Key(0, ui.KeyLeft)
	if a.doc.Editor.Cursor.Field != ktory.BodyField || len(a.paper.byID[id].chips) != 2 {
		t.Fatal("leaving the tag cell did not restore the chips")
	}
	requireSource(t, a, source)
}

func TestPaperVerticalNavigationSkipsVisualRowsOfTagChips(t *testing.T) {
	source := "yue: 远处。 .voice(\"" + strings.Repeat("voice-id-", 30) + "\")\n: 另一拍"
	a, tester := openTestLab(t, source, 496)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	tester.Key(ui.Ctrl, ui.Key2)
	place(t, a, tester, 0, ktory.BodyField, -1)
	row := a.paper.byID[a.doc.Editor.Cursor.Block]
	if len(row.texts[1].lines) < 2 {
		t.Fatal("fixture did not put the tag chip past the body line")
	}
	tester.Key(0, ui.KeyDown)
	want := positionAt(t, a, 1, ktory.BodyField, 0)
	if got := a.doc.Editor.Cursor; got.Block != want.Block || got.Field != want.Field {
		t.Fatalf("vertical navigation ended in %+v, want the next body's block %d", got, want.Block)
	}
}

func TestPaperManualScrollRequiresTimeAndTyping(t *testing.T) {
	a, tester := openTestLab(t, strings.Repeat(": 我在灯塔上。\n", 30), 1040)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	viewportHeight := a.paper.viewportHeight
	tester.Scroll(500, toolbarHeight+100, 0, 155)
	manual := a.paper.scrollY()
	if manual < 150 {
		t.Fatalf("precise scroll moved only %.1f px", manual)
	}
	tester.Key(0, ui.KeyRight)
	tester.Advance(700 * time.Millisecond)
	if a.paper.scrollY() != manual {
		t.Fatal("typewriter took the viewport before new typing")
	}
	tester.Type("海")
	_, mid, ok := a.paper.documentGeometry(a.doc.Editor.Cursor)
	if !ok || abs(mid-a.paper.scrollY()-viewportHeight/2) > 1 {
		t.Fatal("typing did not return the current line to viewport centre")
	}

	tester.Scroll(500, toolbarHeight+100, 0, 120)
	manual = a.paper.scrollY()
	tester.Type("风")
	tester.Advance(500 * time.Millisecond)
	if a.paper.scrollY() != manual {
		t.Fatal("typing took the viewport before the 650 ms grace")
	}
	tester.Advance(160 * time.Millisecond)
	_, mid, ok = a.paper.documentGeometry(a.doc.Editor.Cursor)
	if !ok || abs(mid-a.paper.scrollY()-viewportHeight/2) > 1 {
		t.Fatal("elapsed grace did not reveal the typed line")
	}
}
