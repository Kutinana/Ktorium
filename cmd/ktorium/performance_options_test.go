package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

func TestPerformanceOptionsDecorateAndEditRawSource(t *testing.T) {
	const source = `: 开始
#choice
  * [@zh: "第一项"] .voice(sound)
    [@ja: "一番目"]
    : 分支一
  + [@ja: "二番目"]
    [@zh: "第二项"]
    : 分支二
: 结束`
	a, tester := openTestLab(t, source, 1040)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	tester.Key(ui.Ctrl, ui.Key2)
	rowAt := func(line int) *paperRow {
		return a.paper.byID[positionAt(t, a, line, ktory.RawField, 0).Block]
	}
	command, option, alternate, second := rowAt(1), rowAt(2), rowAt(3), rowAt(5)
	if command.raw || command.texts[0].value != "#" || len(command.chips) != 1 {
		t.Fatal("#choice did not use the command presentation")
	}
	// With no baseline or bare label, each option follows its own source order.
	for _, entry := range []struct {
		row                    *paperRow
		marker, text, language string
	}{{option, "*", "第一项", "zh"}, {second, "+", "二番目", "ja"}} {
		marker, label := entry.row.texts[0], entry.row.texts[1]
		if marker.value != entry.marker || marker.font.Size != 12 || marker.color != command.texts[0].color || marker.x >= entry.row.body {
			t.Fatalf("option marker geometry or text: %+v", marker)
		}
		if label.value != entry.text || label.font.Lang != entry.language || !label.font.Italic || label.font.Size != 19 || label.color != a.paper.palette.text {
			t.Fatalf("option text presentation: %+v", label)
		}
	}
	if len(option.chips) != 1 || option.chips[0].offset != strings.Index(strings.Split(source, "\n")[2], ".voice") {
		t.Fatalf("option inline tag presentation: %+v", option.chips)
	}
	label := alternate.texts[0]
	if len(alternate.chips) != 1 || label.x <= alternate.body || label.value != "一番目" ||
		!label.font.Italic || label.font.Size != 16 || label.color != a.paper.palette.muted {
		t.Fatalf("option translation presentation: %+v", alternate.paperRowLayout)
	}
	for _, index := range []int{2, 3} {
		row := rowAt(index)
		label := row.texts[len(row.texts)-1]
		tester.ClickAt(label.x+1, toolbarHeight+row.y+label.lines[0].Rect.H/2-a.paper.scrollY())
		if cursor := a.doc.Editor.Cursor; cursor.Block != row.id || cursor.Field != ktory.RawField || cursor.Offset != label.origin {
			t.Fatalf("decorated line %d clicked into %+v, want raw offset %d", index+1, cursor, label.origin)
		}
		row = rowAt(index)
		if !row.raw || len(row.chips) != 0 || len(row.texts) != 1 || row.texts[0].value != strings.Split(source, "\n")[index] {
			t.Fatalf("line %d did not expose verbatim source: %+v", index+1, row.paperRowLayout)
		}
	}
	if rowAt(2).raw {
		t.Fatal("leaving the option did not restore its decoration")
	}
	place(t, a, tester, 3, ktory.RawField, -1)
	tester.Key(0, ui.KeyEnter)
	changed := strings.Replace(source, `    [@ja: "一番目"]`, "    [@ja: \"一番目\"]\n    ", 1)
	requireSource(t, a, changed)
	tester.Key(ui.Ctrl, ui.Key1)
	tester.Key(ui.Ctrl, ui.Key2)
	requireSource(t, a, changed)
}

func TestPerformanceChoiceBackgroundRange(t *testing.T) {
	const source = `: 开始
#choice

  * [@zh: "外"]
    #choice
      + [@zh: "内"]
        : 内分支
  + [@zh: "外二"]
    -> 结束

: 结束`
	a, tester := openTestLab(t, source, 1040)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	tester.Key(ui.Ctrl, ui.Key2)
	rowAt := func(line int, field ktory.Field) *paperRow {
		return a.paper.byID[positionAt(t, a, line, field, 0).Block]
	}
	if len(a.paper.choices) != 2 {
		t.Fatalf("got %d choice backgrounds, want two nested blocks", len(a.paper.choices))
	}
	for _, group := range []struct {
		box                                  ui.Rect
		opener, first, option, last, outside *paperRow
	}{
		{a.paper.choices[0].rect(), rowAt(1, ktory.RawField), rowAt(2, ktory.RawField), rowAt(3, ktory.RawField), rowAt(8, ktory.RawField), rowAt(9, ktory.RawField)},
		{a.paper.choices[1].rect(), rowAt(4, ktory.RawField), rowAt(5, ktory.RawField), rowAt(5, ktory.RawField), rowAt(6, ktory.BodyField), rowAt(7, ktory.RawField)},
	} {
		box := group.box
		if box.X != group.option.x-choiceInset || box.X+box.W != group.option.right+choiceInset ||
			box.Y-group.opener.y-group.opener.height != choiceMargin || group.first.y-box.Y != choicePad ||
			box.Y+box.H-group.last.y-group.last.height != choicePad || group.outside.y-box.Y-box.H != choiceMargin {
			t.Fatalf("choice background %+v does not match the source range from y=%v through y=%v", box, group.first.y, group.last.y)
		}
	}
}
