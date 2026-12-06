package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
	"ktory-lab/motion"
)

func transferPoint(t *testing.T, a *lab, line int, field ktory.Field) (float32, float32) {
	t.Helper()
	row := a.paper.byID[positionAt(t, a, line, field, 0).Block]
	box := row.flow.box
	return row.shiftX() + box.X + box.W/2, a.paper.viewportTop + row.y - a.paper.scrollY() + box.Y + box.H/2
}

func TestWritingTransferNavigationAndPointers(t *testing.T) {
	const preamble = ": start\n-> wAtCh\n=> Watch\n-> return\n-> end\n-> break\n-> Missing\n"
	source := preamble + strings.Repeat(": filler\n", 20) + "=== Watch ===\n  : destination"
	a, tt := openTestLab(t, source, 950)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Move(a.paper.left+8, a.paper.viewportTop+8)
	if tt.Cursor() != ui.CursorText {
		t.Errorf("manuscript whitespace uses cursor %v", tt.Cursor())
	}
	for i := 1; i <= 6; i++ {
		x, y := transferPoint(t, a, i, ktory.StopField)
		tt.Move(x, y)
		want := ui.CursorText
		if i <= 2 {
			want = ui.CursorPointer
		}
		if tt.Cursor() != want {
			t.Errorf("transfer on line %d uses cursor %v, want %v", i, tt.Cursor(), want)
		}
		if i > 2 {
			tt.ClickAt(x, y)
			if a.doc.Editor.Cursor != positionAt(t, a, i, ktory.StopField, 0) {
				t.Errorf("non-link on line %d did not keep its ordinary stop", i)
			}
		}
	}
	section := positionAt(t, a, 27, ktory.StopField, 0)
	x, y := transferPoint(t, a, 1, ktory.StopField)
	// Other parts of the same line still place a normal writing stop.
	tt.ClickAt(a.paper.left+8, y)
	if a.doc.Editor.Cursor != positionAt(t, a, 1, ktory.StopField, 0) {
		t.Fatal("click outside the marker did not place a transfer stop")
	}
	tt.ClickAt(x, y)
	if a.doc.Editor.Cursor != section {
		t.Fatalf("writing click landed at %+v, want section %+v", a.doc.Editor.Cursor, section)
	}
	_, middle, _ := a.paper.documentGeometry(section)
	if offset := middle - a.paper.scrollY() - a.paper.viewportHeight/2; abs(offset) > 1 {
		t.Fatalf("typewriter did not center the section, delta %v", offset)
	}
	requireSource(t, a, source)
}

func TestWritingTransferWithoutTypewriterSlidesIntoView(t *testing.T) {
	source := ": start\n-> Watch\n" + strings.Repeat(": filler\n", 20) + "=== Watch ===\n  : destination"
	a, tt := openTestLab(t, source, 950)
	tt.Key(ui.Cmd, ui.KeyT)
	tt.Advance(time.Second)
	section := positionAt(t, a, 22, ktory.StopField, 0)
	if box, _ := a.paper.caret(section); box.Y <= a.paper.viewportHeight {
		t.Fatal("target must start outside the viewport")
	}
	x, y := transferPoint(t, a, 1, ktory.StopField)
	tt.ClickAt(x, y)
	if a.doc.Editor.Cursor != section || !a.paper.viewport.Active() {
		t.Fatalf("ordinary writing click did not start a viewport slide to the section: %+v", a.doc.Editor.Cursor)
	}
	tt.Advance(2 * motion.ViewportLimit)
	tt.Frame()
	if box, _ := a.paper.caret(section); a.paper.viewport.Active() || box.Y < 0 || box.Y+box.H > a.paper.viewportHeight {
		t.Fatalf("section slide did not settle inside the viewport: box %+v, viewport height %v", box, a.paper.viewportHeight)
	}
}

func TestWritingTransferHoverDrawsUnderlineAndKeepsCallTooltip(t *testing.T) {
	a, tt := openTestLab(t, ": start\n=> Watch\n=== Watch ===\n  : destination", 950)
	id := positionAt(t, a, 1, ktory.StopField, 0).Block
	row := a.paper.byID[id]
	line := row.transfer.fragments[0]
	targetX := int(row.shiftX() + line.hit.X + 4)
	targetY := int(a.paper.viewportTop + row.y - a.paper.scrollY() + line.underlineY + .5)
	before := tt.Image().RGBAAt(targetX, targetY)
	x, y := transferPoint(t, a, 1, ktory.StopField)
	tt.Move(x, y)
	tt.Advance(motion.Press / 2)
	if hover := a.paper.transferHovers[id]; hover.Target != 1 || hover.Value <= 0 || hover.Value >= 1 {
		t.Fatalf("underline did not fade in: %+v", hover)
	}
	tt.Advance(2*motion.Press - motion.Press/2)
	tt.Frame()
	if a.paper.transferHovers[id].Value != 1 || tt.Image().RGBAAt(targetX, targetY) == before {
		t.Fatal("underline was not drawn at full hover")
	}
	if _, ok := tt.Find(messages().PaperCallDescription("Watch")); ok {
		t.Fatal("call tooltip appeared before 600 ms")
	}
	tt.Advance(600*time.Millisecond - 2*motion.Press)
	if _, ok := tt.Find(messages().PaperCallDescription("Watch")); !ok {
		t.Fatal("call tooltip was missing after 600 ms")
	}
	tt.Move(a.paper.left+8, y)
	tt.Advance(motion.Control / 2)
	if hover := a.paper.transferHovers[id]; hover.Target != 0 || hover.Value <= 0 || hover.Value >= 1 || tt.Cursor() != ui.CursorText {
		t.Fatalf("underline did not fade out after leaving: %+v, cursor %v", hover, tt.Cursor())
	}
	tt.Advance(2*motion.Control - motion.Control/2)
	tt.Frame()
	if a.paper.transferHovers[id].Value != 0 || tt.Image().RGBAAt(targetX, targetY) != before {
		t.Fatal("underline remained after the fade-out")
	}
}

func TestCallTooltipIgnoresPointerOverSuggestions(t *testing.T) {
	a, tt := openTestLab(t, ": start\n-> Watch\n=> Watch\n=== Watch ===\n  : destination", 950)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	place(t, a, tt, 1, ktory.StopField, 0)
	tt.Key(0, ui.KeyF2)
	popup := a.paper.popup.box
	callID := positionAt(t, a, 2, ktory.StopField, 0).Block
	call := a.paper.byID[callID]
	callBox := offsetRect(call.flow.box, call.shiftX(), call.y-a.paper.scrollY())
	x := max(popup.X, callBox.X) + 2
	y := max(popup.Y+5, callBox.Y) + 2
	if !a.paper.popup.open || !contains(popup, x, y) || !contains(callBox, x, y) || !a.paper.pointerTargetAt(x, y).call {
		t.Fatalf("suggestions and call do not overlap at the probe (%v, %v): %+v / %+v", x, y, popup, callBox)
	}
	tt.Move(x, a.paper.viewportTop+y)
	tt.Advance(650 * time.Millisecond)
	if a.chrome.call.block != 0 || a.paper.transferHovers[callID].Value != 0 {
		t.Fatal("covered call showed a link or tooltip through suggestions")
	}
	if _, ok := tt.Find(messages().PaperCallDescription("Watch")); ok {
		t.Fatal("call tooltip was drawn above suggestions")
	}
}

func TestPerformanceTransferRequiresModifier(t *testing.T) {
	const source = ": start\n=> Watch\n=== Watch ===\n  : destination"
	a, tt := openTestLab(t, source, 950)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Cmd, ui.Key2)
	x, y := transferPoint(t, a, 1, ktory.RawField)
	tt.Move(x, y)
	if tt.Cursor() != ui.CursorText {
		t.Errorf("plain performance hover uses cursor %v", tt.Cursor())
	}
	tt.HoldModifiers(ui.Cmd)
	if tt.Cursor() != ui.CursorPointer {
		t.Errorf("modified performance hover uses cursor %v", tt.Cursor())
	}
	tt.HoldModifiers(0)
	if tt.Cursor() != ui.CursorText {
		t.Errorf("releasing the modifier leaves cursor %v", tt.Cursor())
	}
	tt.ClickAt(x, y)
	transfer := positionAt(t, a, 1, ktory.RawField, 0)
	if a.doc.Editor.Cursor.Block != transfer.Block || !a.paper.byID[transfer.Block].raw {
		t.Fatal("plain performance click did not reveal the raw transfer")
	}
	row := a.paper.byID[transfer.Block]
	rawLink := row.transfer.fragments[0].hit
	x, y = row.shiftX()+rawLink.X+rawLink.W/2, a.paper.viewportTop+row.y-a.paper.scrollY()+rawLink.Y+rawLink.H/2
	tt.ClickAtWith(ui.Cmd, x, y)
	if want := positionAt(t, a, 2, ktory.RawField, 0); a.doc.Editor.Cursor != want {
		t.Fatalf("modified click landed at %+v, want %+v", a.doc.Editor.Cursor, want)
	}
	requireSource(t, a, source)
}

func TestTranslationTransferRevealsTarget(t *testing.T) {
	const preamble = "@defaultLang: zh\n: 开头\n  @ja: はじめ\n-> Watch\n-> Empty\n"
	const destination = "=== Watch ===\n  : '''\n    多行\n    '''\n  : 要翻译\n=== Empty ===\n: 根层级文本"
	source := preamble + strings.Repeat(": filler\n", 24) + destination
	a, tt := openTestLab(t, source, 950)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Cmd, ui.KeyT)
	tt.Key(ui.Cmd, ui.Key3)
	place(t, a, tt, 1, ktory.TranslationField, 0)
	x, y := transferPoint(t, a, 4, ktory.StopField)
	before := a.doc.Editor.Cursor
	tt.ClickAt(x, y)
	if a.doc.Editor.Cursor != before {
		t.Errorf("section with no translation field moved the cursor to %+v", a.doc.Editor.Cursor)
	}
	if box, ok := a.paper.caret(positionAt(t, a, 34, ktory.StopField, 0)); !ok || box.Y < 0 || box.Y+box.H > a.paper.viewportHeight {
		t.Errorf("empty section did not slide into view: %+v", box)
	}
	// Click the first link again after scrolling back to the source.
	tt.Scroll(a.paper.left, a.paper.viewportTop+10, 0, -1800)
	tt.Advance(600 * time.Millisecond)
	x, y = transferPoint(t, a, 3, ktory.StopField)
	tt.ClickAt(x, y)
	if want := positionAt(t, a, 33, ktory.TranslationField, 0); a.doc.Editor.Cursor != want {
		t.Fatalf("translation link landed at %+v, want %+v", a.doc.Editor.Cursor, want)
	}
	requireSource(t, a, source)
}

func TestPaperPopupPointerExceptions(t *testing.T) {
	a, tt := openTestLab(t, "@speaker yue: zh=月岛\n: start", 950)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	place(t, a, tt, 1, ktory.SpeakerField, 0)
	tt.Type("y")
	check := func() {
		t.Helper()
		box := a.paper.popup.box
		if !a.paper.popup.open {
			t.Fatal("popup did not open")
		}
		x := box.X + box.W/2
		tt.Move(x, a.paper.viewportTop+box.Y+1)
		if tt.Cursor() != ui.CursorDefault {
			t.Errorf("popup margin uses cursor %v", tt.Cursor())
		}
		tt.Move(x, a.paper.viewportTop+box.Y+6)
		if tt.Cursor() != ui.CursorPointer {
			t.Errorf("popup item uses cursor %v", tt.Cursor())
		}
	}
	check()
	place(t, a, tt, 1, ktory.BodyField, -1)
	tt.Key(0, ui.KeyEnter)
	tt.TypeKey(0, ui.KeySlash, "/")
	check()
}
