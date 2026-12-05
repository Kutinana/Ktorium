package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
)

func TestPaperPairHintFollowsCaretAndDisappearsOnTab(t *testing.T) {
	const source = ": （甲「乙」）"
	a, tt := openTestLab(t, source, 860)
	place(t, a, tt, 0, ktory.BodyField, len("（"))
	tab := &a.paper.pairCues.tab
	tt.Advance(200 * time.Millisecond)
	outer := positionAt(t, a, 0, ktory.BodyField, -1)
	want, _, _ := a.paper.documentGeometry(outer)
	if tab.opacity.Value != 1 || float32(tab.x.Value) != want.X || float32(tab.height.Value) != want.H {
		t.Fatalf("outer hint opacity, x, height = %v, %v, %v; caret = %+v", tab.opacity.Value, tab.x.Value, tab.height.Value, want)
	}

	place(t, a, tt, 0, ktory.BodyField, len("（甲「"))
	inner := positionAt(t, a, 0, ktory.BodyField, len("（甲「乙」"))
	want, _, _ = a.paper.documentGeometry(inner)
	if tab.open != positionAt(t, a, 0, ktory.BodyField, len("（甲")) || float32(tab.x.Value) == want.X {
		t.Fatal("the hint did not start a slide to the inner pair")
	}
	tt.Advance(200 * time.Millisecond)
	if float32(tab.x.Value) != want.X {
		t.Fatal("the hint did not reach the inner pair")
	}

	tt.Key(0, ui.KeyTab)
	if a.doc.Editor.Cursor != inner || tab.open != positionAt(t, a, 0, ktory.BodyField, 0) || tab.sliding {
		t.Fatal("Tab did not jump past the inner pair and replace its hint")
	}
	tt.Key(0, ui.KeyTab)
	if a.doc.Editor.Cursor != outer || tab.opacity.Value != 0 {
		t.Fatal("the last Tab did not immediately clear the hint at its destination")
	}
	requireSource(t, a, source)
}

func TestPaperPairDeletionAndComposition(t *testing.T) {
	const source = ": 「甲」"
	a, tt := openTestLab(t, source, 860)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	place(t, a, tt, 0, ktory.BodyField, 0)
	cues := &a.paper.pairCues
	tt.KeyDown(ui.KeyDelete)
	tt.KeyRepeat(0, ui.KeyDelete)
	tt.KeyUp(ui.KeyDelete)
	if cues.deletion.opacity.Value != 1 || cues.deletion.key != ktory.Delete ||
		cues.deletion.frames[0].W <= 2 || cues.deletion.frames[1].X <= cues.deletion.frames[0].X ||
		cues.tab.opacity.Value != 0 || !cues.deletion.anchor.atOpen ||
		cues.deletion.anchor.x != cues.deletion.frames[0].X {
		t.Fatal("Delete did not leave two visible frames and a Del keycap")
	}
	requireSource(t, a, source)

	tt.Click("文件")
	if !a.menu.open || cues.deletion.opacity.Value != 0 {
		t.Fatal("clicking outside the paper did not cancel confirmation")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeyDelete)
	tt.Key(0, ui.KeyDelete)
	requireSource(t, a, ": 甲")
	if cues.deletion.opacity.Value != 0 {
		t.Fatal("the frames outlived their deleted symbols")
	}
	tt.Key(ui.Ctrl, ui.KeyZ)
	requireSource(t, a, source)

	place(t, a, tt, 0, ktory.BodyField, len("「"))
	tt.Key(0, ui.KeyBackspace)
	if cues.deletion.opacity.Value != 1 || cues.deletion.key != ktory.Backspace || !cues.deletion.anchor.atOpen {
		t.Fatal("Backspace did not show its own keycap")
	}
	tt.Compose("(", 1)
	tt.Key(0, ui.KeyTab)
	if a.client.marked == nil || cues.deletion.opacity.Value != 0 || cues.tab.opacity.Value != 0 {
		t.Fatal("the native composition did not take precedence over pair hints")
	}
	requireSource(t, a, source)
	tt.Type("（甲")
	requireSource(t, a, ": 「（甲甲」")
	place(t, a, tt, 0, ktory.BodyField, -1)
	tt.Compose("(", 1)
	tt.Type("（")
	requireSource(t, a, ": 「（甲甲」（）")
}

func TestPaperPairTabHintWaitsForIdleButRevealsOnMotion(t *testing.T) {
	a, tt := openTestLab(t, ": （甲乙丙丁戊）", 860)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tab := &a.paper.pairCues.tab
	place(t, a, tt, 0, ktory.BodyField, len("（"))
	if tab.opacity.Value != 0 {
		t.Fatal("five characters from the closer should not show a hint")
	}
	tt.Key(0, ui.KeyRight)
	if tab.opacity.Value != 1 {
		t.Fatal("moving to four characters from the closer did not reveal the hint immediately")
	}
	tt.Type("一")
	tt.Advance(300 * time.Millisecond)
	tt.Type("二")
	tt.Advance(499 * time.Millisecond)
	if tab.opacity.Value != 0 {
		t.Fatal("the hint came back before 500 ms after the last input")
	}
	tt.Advance(time.Millisecond)
	if tab.opacity.Value != 1 {
		t.Fatal("the hint did not come back after 500 ms")
	}

	tt.Type("三")
	if tab.opacity.Value != 0 {
		t.Fatal("typing did not hide the hint")
	}
	cursor := positionAt(t, a, 0, ktory.BodyField, len("（甲一二三乙"))
	caret, ok := a.paper.caret(cursor)
	if !ok {
		t.Fatal("no caret to click")
	}
	tt.ClickAt(caret.X, a.paper.viewportTop+caret.Y+caret.H/2)
	if a.doc.Editor.Cursor != cursor || tab.opacity.Value != 1 {
		t.Fatalf("clicking in the pair gave cursor %+v and hint opacity %v, want %+v and 1",
			a.doc.Editor.Cursor, tab.opacity.Value, cursor)
	}
}

func TestPaperPairTabHintSkipsEmptyPairs(t *testing.T) {
	a, tt := openTestLab(t, ": 「」", 860)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	place(t, a, tt, 0, ktory.BodyField, 0)
	tt.Key(0, ui.KeyRight)
	tt.Advance(time.Second)
	if a.paper.pairCues.tab.opacity.Value != 0 {
		t.Fatal("an empty pair showed a hint")
	}
	tt.Key(0, ui.KeyTab)
	if a.doc.Editor.Cursor != positionAt(t, a, 0, ktory.BodyField, -1) {
		t.Fatal("Tab did not jump from an empty pair")
	}
}

func TestPaperPairTabHintUsesVisualLine(t *testing.T) {
	const prefix, suffix = "(a ", "b)"
	const value = prefix + suffix
	p := paper{layouts: make(map[textSpec]shapedText)}
	font := ui.Font{Size: 20}
	room := max(p.shape(prefix, font, 0, ui.Start).width, p.shape(suffix, font, 0, ui.Start).width) + 1
	item := p.text(value, font, room, 0, 0, ui.Start, ui.Color{}, ktory.BodyField)
	if len(item.lines) != 2 {
		t.Fatalf("fixture should soft-wrap, got %d lines", len(item.lines))
	}
	p.byID = map[int]*paperRow{1: {paperRowLayout: paperRowLayout{texts: []paperText{item}}}}
	open := ktory.Position{Block: 1, Field: ktory.BodyField}
	close, after, before := open, open, open
	close.Offset, after.Offset, before.Offset = len(value)-1, len(value), 1
	hints := ktory.PairHints{Tab: &after, TabOpen: open, TabClose: close}
	if _, _, ok := p.pairTabTarget(before, hints); ok {
		t.Fatal("a nearby closer on the next visual line showed a hint")
	}
	before.Offset = len(prefix)
	if _, _, ok := p.pairTabTarget(before, hints); !ok {
		t.Fatal("the closer on the cursor's visual line did not show a hint")
	}
}

func TestPairKeycapPlacement(t *testing.T) {
	base := pairKeycapAnchor{x: 40, lineTop: 40, lineBottom: 74, lineEnd: true}
	for _, tt := range []struct {
		name         string
		modify       func(*pairKeycapAnchor)
		right, top   float32
		wantX, wantY float32
	}{
		{name: "after the last character", right: 100, wantX: 46, wantY: 49},
		{name: "closer before other text", modify: func(a *pairKeycapAnchor) { a.lineEnd = false }, right: 100, wantX: 46, wantY: 30},
		{name: "opener straddles the top", modify: func(a *pairKeycapAnchor) { a.atOpen = true }, right: 100, wantX: 40, wantY: 30},
		{name: "content above forces below", modify: func(a *pairKeycapAnchor) { a.atOpen, a.blockAbove = true, true }, right: 100, wantX: 40, wantY: 76},
		{name: "viewport top forces below", modify: func(a *pairKeycapAnchor) { a.lineEnd = false }, right: 100, top: 31, wantX: 46, wantY: 76},
		{name: "right overflow aligns to the edge", right: 60, wantX: 38, wantY: 30},
		{name: "right overflow and viewport top force below", right: 60, top: 31, wantX: 38, wantY: 76},
	} {
		t.Run(tt.name, func(t *testing.T) {
			anchor := base
			if tt.modify != nil {
				tt.modify(&anchor)
			}
			want := ui.Rect{X: tt.wantX, Y: tt.wantY, W: 22, H: 16}
			if got := keycapBox(anchor, 22, tt.right, tt.top); got != want {
				t.Fatalf("keycap = %+v, want %+v", got, want)
			}
		})
	}
}

func TestPaperPairDeletionKeycapAvoidsOriginalTranslationLine(t *testing.T) {
	const source = "@defaultLang: zh\n: 正文\n  @ja: 「訳文」"
	a, tt := openTestLab(t, source, 860)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.Key3)
	place(t, a, tt, 1, ktory.TranslationField, 0)
	tt.Key(0, ui.KeyDelete)
	mark := &a.paper.pairCues.deletion
	caret, _, ok := a.paper.documentGeometry(a.doc.Editor.Cursor)
	if !ok || mark.frames[0].H != caret.H || mark.frames[0].Y != caret.Y || mark.frames[0].W < 10 {
		t.Fatalf("open frame = %+v, caret = %+v", mark.frames[0], caret)
	}
	if mark.opacity.Value != 1 || !mark.anchor.blockAbove || !mark.anchor.atOpen {
		t.Fatal("the opener's keycap did not detect the original text directly above")
	}
	cap := keycapBox(mark.anchor, 22, a.paper.left+a.paper.width-8, mark.anchor.lineTop-100)
	if cap.Y != mark.anchor.lineBottom+2 {
		t.Fatalf("keycap = %+v, translation line bottom = %v", cap, mark.anchor.lineBottom)
	}
	requireSource(t, a, source)
}
