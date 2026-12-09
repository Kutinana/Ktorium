package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

func TestPaperChoiceLayoutAndRhythmStop(t *testing.T) {
	const source = "#.stopBgm(fade=3).wait(seconds=3).next\n: 外面的拍\n#choice\n  * [@zh: \"第一项\"]\n    : 分支一\n    : 分支二\n  * [@zh: \"第二项\"]\n    -> Watch\n#.next\n=== Watch ==="
	a, tester := openTestLab(t, source, 1040)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	outer := a.paper.byID[positionAt(t, a, 1, ktory.BodyField, 0).Block]
	marker := a.paper.byID[positionAt(t, a, 0, ktory.StopField, 0).Block]
	if marker.height != rhythmLine+2*rhythmPadding || marker.texts[0].y != rhythmPadding ||
		marker.texts[1].y != rhythmPadding || marker.texts[0].value != "#" || marker.texts[1].value != "stopBgm · wait · next" {
		t.Fatalf("rhythm marker geometry or text: %+v", marker.paperRowLayout)
	}
	for _, spec := range []struct {
		line  int
		field ktory.Field
	}{{3, ktory.OptionField}, {4, ktory.BodyField}, {7, ktory.StopField}} {
		row := a.paper.byID[positionAt(t, a, spec.line, spec.field, 0).Block]
		if row.x-outer.x != 32 || row.body-outer.body != 32 {
			t.Fatalf("choice row at source line %d shifted left/right by %.1f/%.1f", spec.line+1, row.x-outer.x, row.body-outer.body)
		}
	}
	if len(a.paper.choices) != 1 {
		t.Fatalf("got %d choice blocks, want 1", len(a.paper.choices))
	}
	choice := a.paper.choices[0]
	option := a.paper.byID[positionAt(t, a, 3, ktory.OptionField, 0).Block]
	branch := a.paper.byID[positionAt(t, a, 4, ktory.BodyField, 0).Block]
	lastBranch := a.paper.byID[positionAt(t, a, 5, ktory.BodyField, 0).Block]
	otherOption := a.paper.byID[positionAt(t, a, 6, ktory.OptionField, 0).Block]
	jump := a.paper.byID[positionAt(t, a, 7, ktory.StopField, 0).Block]
	after := a.paper.byID[positionAt(t, a, 8, ktory.StopField, 0).Block]
	box := choice.rect()
	if box.X != option.x-14 || box.X+box.W != outer.right+14 || option.y-box.Y != 16 || box.Y+box.H-jump.y-jump.height != 16 {
		t.Fatalf("choice block geometry: %+v", box)
	}
	if above, below := box.Y-(outer.y+outer.height), after.y-(box.Y+box.H); above != 10+18 || below != 18 {
		t.Fatalf("choice outer spacing above/below = %.1f/%.1f, want 28/18", above, below)
	}
	if first, second := otherOption.y, lastBranch.y+lastBranch.height; first-second != 14 {
		t.Fatalf("space between options = %.1f, want 14", first-second)
	}
	if option.texts[0].font.Size != 19 || !option.texts[0].font.Italic || branch.height != 28+6 {
		t.Fatal("option or branch typography does not match the choice block layout")
	}
	for _, text := range branch.texts {
		if text.font.Size != 16 || text.font.LineHeight != 1.75 {
			t.Fatalf("branch font: %+v", text.font)
		}
	}
	branchPos := positionAt(t, a, 4, ktory.BodyField, len("分"))
	caret, _ := a.paper.caret(branchPos)
	hit, ok := a.paper.hit(caret.X, caret.Y+caret.H/2)
	if !ok || hit != branchPos || abs(caret.H-25*16.0/19) > .01 {
		t.Fatalf("caret or hit in the smaller branch: %+v, %+v", caret, hit)
	}
	if _, ok := a.paper.vertical(branchPos, -1); !ok || a.paper.verticalX != caret.X {
		t.Fatal("vertical navigation did not keep the horizontal caret position")
	}
	if next, ok := a.paper.vertical(ktory.Position{Block: option.id, Field: ktory.OptionField}, 1); !ok || next != branchPos {
		t.Fatalf("return from option to branch: %+v, want %+v", next, branchPos)
	}
	a.doc.Editor.SetCursor(ktory.Position{Block: jump.id, Field: ktory.StopField}, false)
	tester.Frame()
	tester.Key(0, ui.KeyDown)
	markerPosition := ktory.Position{Block: after.id, Field: ktory.StopField}
	_, mid, _ := a.paper.documentGeometry(markerPosition)
	if a.doc.Editor.Cursor != markerPosition || abs(mid-a.paper.scrollY()-a.paper.viewportHeight/2) > .01 {
		t.Fatal("Down across choice padding did not reach and center the rhythm marker")
	}
	tester.SetSize(1200, 640)
	tester.Key(ui.Ctrl, ui.KeyBackslash)
	if a.paper.width != 680 || a.paper.byID[outer.id].x != 260 {
		t.Fatalf("paper after closing preview: width %.1f, x %.1f", a.paper.width, a.paper.byID[outer.id].x)
	}
}

func TestLabSplitFocusAndEditorViewport(t *testing.T) {
	a, tester := openTestLab(t, ": 外面的拍", 1000)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	rail := a.chromeButtonRect(chromeFile)
	if a.editorWidth != 559 || a.paper.viewportWidth != 559 || a.paper.width != a.editorWidth-2*paperMargin ||
		a.paper.previewMarkerRect().X-(rail.X+rail.W) != rail.X {
		t.Fatalf("editor viewport %.1f / %.1f, manuscript %.1f", a.editorWidth, a.paper.viewportWidth, a.paper.width)
	}
	tester.Press(a.editorWidth-2, 100)
	tester.Move(150, 100)
	tester.Release(150, 100)
	if a.editorWidth != 520 {
		t.Fatalf("divider drag minimum editor width = %.1f", a.editorWidth)
	}
	tester.Press(a.editorWidth+3, 100)
	tester.Move(900, 100)
	tester.Release(900, 100)
	if a.editorWidth != 619 {
		t.Fatalf("divider drag minimum preview width = %.1f", 1000-a.editorWidth-dividerWidth)
	}
	cursor := a.doc.Editor.Cursor
	tester.ClickAt(830, 230)
	if a.paper.focused || a.doc.Editor.Cursor != cursor {
		t.Fatal("clicking preview did not transfer focus while retaining the manuscript cursor")
	}
	end, ok := a.paper.caret(positionAt(t, a, 0, ktory.BodyField, -1))
	if !ok || end.X == 0 {
		t.Fatal("fixture did not lay out the manuscript caret")
	}
	tester.ClickAt(end.X, toolbarHeight+end.Y+end.H/2)
	if !a.paper.focused || a.doc.Editor.Cursor != cursor {
		t.Fatal("clicking back into the manuscript did not preserve the manuscript cursor")
	}
	tester.ClickAt(830, 230)
	tester.Key(ui.Ctrl, ui.Key2)
	if a.doc.Editor.Mode != ktory.Performance {
		t.Fatal("Ctrl+2 did not change mode with preview focused")
	}
	tester.Key(0, ui.KeyEscape)
	if !a.paper.focused {
		t.Fatal("Escape did not restore manuscript focus")
	}
	tester.SetSize(979, 640)
	if a.editorWidth != 979 || a.splitShown {
		t.Fatal("preview did not hide below 980 px")
	}
	tester.SetSize(980, 640)
	if !a.splitShown || a.editorWidth >= 980 {
		t.Fatal("preview did not return at 980 px")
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
