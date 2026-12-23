package main

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/motion"
)

func openTestLab(t testing.TB, source string, width int) (*lab, *ui.Tester) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "script.ktr")
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := ktory.OpenDocument(path)
	if err != nil {
		t.Fatal(err)
	}
	a := newLab(doc)
	// Avoid spawning a live background WASM preview worker in headless UI tests
	// unless a test explicitly attaches a client.
	a.previewSession = previewSession{started: true}
	tt := ui.NewTesterWith(a.view, width, 640, ui.TesterOptions{Now: time.Unix(1, 0)})
	return a, tt
}

func positionAt(t *testing.T, a *lab, line int, field ktory.Field, off int) ktory.Position {
	t.Helper()
	for _, block := range a.doc.Editor.Blocks {
		if block.LineIndex == line {
			if cell, ok := block.Cell(field); ok {
				if off < 0 {
					off = cell.End - cell.Start
				}
				return ktory.Position{Block: block.ID, Field: field, Offset: off}
			}
		}
	}
	t.Fatalf("no field %v on line %d", field, line)
	return ktory.Position{}
}

func place(t *testing.T, a *lab, tt *ui.Tester, line int, field ktory.Field, off int) {
	t.Helper()
	a.doc.Editor.SetCursor(positionAt(t, a, line, field, off), false)
	tt.Frame()
}

func requireSource(t *testing.T, a *lab, want string) {
	t.Helper()
	if got := a.doc.Editor.SourceText(); got != want {
		t.Fatalf("source = %q, want %q", got, want)
	}
}

func TestLabRealKeyboardCreatesAndEditsBeat(t *testing.T) {
	const source = "@speaker yue: zh=月岛\n: 海潮\n#.wait(2)"
	a, tt := openTestLab(t, source, 1040)
	place(t, a, tt, 1, ktory.BodyField, len("海"))
	tt.Key(0, ui.KeyEnter)
	requireSource(t, a, "@speaker yue: zh=月岛\n: 海\n: 潮\n#.wait(2)")
	if a.doc.Editor.Cursor.Field != ktory.BodyField || a.doc.Editor.Cursor.Offset != 0 {
		t.Fatal("Enter did not enter the new narration's body at its start")
	}
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Type("yu")
	tt.Key(0, ui.KeyTab)
	tt.Type("风")
	requireSource(t, a, "@speaker yue: zh=月岛\n: 海\nyue: 风潮\n#.wait(2)")
	tt.Key(ui.Ctrl, ui.KeyS)
	got, err := os.ReadFile(a.doc.Path)
	if err != nil || string(got) != a.doc.Editor.Text || a.doc.Dirty() {
		t.Fatalf("Ctrl+S saved %q, dirty %v, error %v", got, a.doc.Dirty(), err)
	}
	tt.Key(ui.Ctrl, ui.KeyZ)
	requireSource(t, a, "@speaker yue: zh=月岛\n: 海\nyue: 潮\n#.wait(2)")
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyZ)
	requireSource(t, a, string(got))
}

func TestLabProtectedClipboardAndMarkers(t *testing.T) {
	const source = "yue: 甲 .voice(sound)\r  @ja: 一番目\n#.wait(2)\r\nshiro: 乙"
	a, tt := openTestLab(t, source, 1040)
	place(t, a, tt, 2, ktory.StopField, 0)
	tt.Type("看不见")
	tt.Key(0, ui.KeyBackspace)
	tt.Key(0, ui.KeyDelete)
	tt.SetClipboard(": 新行")
	tt.Key(ui.Ctrl, ui.KeyV)
	requireSource(t, a, source)

	place(t, a, tt, 0, ktory.BodyField, 0)
	a.doc.Editor.SetCursor(positionAt(t, a, 3, ktory.BodyField, -1), true)
	tt.Frame()
	tt.Key(ui.Ctrl, ui.KeyC)
	if got, want := tt.Clipboard(), "甲 .voice(sound)\r  @ja: 一番目\n#.wait(2)\r\nshiro: 乙"; got != want {
		t.Fatalf("copied %q, want %q", got, want)
	}
	tt.Key(ui.Ctrl, ui.KeyX)
	if got := a.doc.Editor.Text; !strings.Contains(got, " .voice(sound)\r  @ja: 一番目\n#.wait(2)") ||
		strings.Contains(got, "甲") || strings.Contains(got, "乙") {
		t.Fatalf("cut produced %q", got)
	}
	tt.Key(ui.Ctrl, ui.KeyZ)
	requireSource(t, a, source)
}

func TestLabRealKeyboardUsesTypingInterval(t *testing.T) {
	a, tt := openTestLab(t, ": 海", 1040)
	place(t, a, tt, 0, ktory.BodyField, -1)
	tt.Type("风")
	tt.Advance(100 * time.Millisecond)
	tt.Type("吹")
	tt.Advance(500 * time.Millisecond)
	tt.Type("来")
	tt.Key(ui.Ctrl, ui.KeyZ)
	requireSource(t, a, ": 海风吹")
	tt.Key(ui.Ctrl, ui.KeyZ)
	requireSource(t, a, ": 海")
}

func TestLabRealPointerClicksAndCrossBeatDrag(t *testing.T) {
	const source = "yue: alpha beta\n  @ja: 訳文\n#.wait(2)\n: gamma"
	a, tt := openTestLab(t, source, 1040)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.KeyT)
	point := func(line int, field ktory.Field, off int) (float32, float32) {
		t.Helper()
		r, ok := a.paper.caret(positionAt(t, a, line, field, off))
		if !ok {
			t.Fatalf("no paper geometry at line %d field %v", line, field)
		}
		return r.X, toolbarHeight + r.Y + r.H/2
	}
	x, y := point(0, ktory.SpeakerField, -1)
	tt.ClickAt(x-2, y)
	if a.doc.Editor.Cursor.Field != ktory.SpeakerField {
		t.Fatal("speaker column click entered another field")
	}
	x, y = point(0, ktory.BodyField, 2)
	tt.ClickAt(x, y)
	tt.ClickAt(x, y)
	if got := a.doc.Editor.Copy(); got != "alpha" {
		t.Fatalf("double click copied %q", got)
	}
	tt.ClickAt(x, y)
	if got := a.doc.Editor.Copy(); got != "alpha beta" {
		t.Fatalf("triple click copied %q", got)
	}
	x, y = point(2, ktory.StopField, 0)
	tt.ClickAt(x, y)
	if a.doc.Editor.Cursor.Field != ktory.StopField {
		t.Fatal("rhythm marker click did not stop on the marker")
	}
	x, y = point(0, ktory.BodyField, 0)
	endX, endY := point(3, ktory.BodyField, -1)
	tt.Press(x, y)
	tt.Move(endX, endY)
	tt.Release(endX, endY)
	tt.Key(ui.Ctrl, ui.KeyX)
	if got := tt.Clipboard(); got != "alpha beta\n  @ja: 訳文\n#.wait(2)\n: gamma" {
		t.Fatalf("drag and cut copied %q", got)
	}
	requireSource(t, a, "yue: \n  @ja: 訳文\n#.wait(2)\n")
	tt.Key(ui.Ctrl, ui.KeyZ)
	requireSource(t, a, source)
}

func TestLabPointerSelectionKeepsViewport(t *testing.T) {
	for _, action := range []string{"type", "keyboard", "double click", "clicks across beat boundary", "drag", "shift click without typewriter"} {
		t.Run(action, func(t *testing.T) {
			a, tt := openTestLab(t, strings.Repeat(": alpha beta\n", 30), 1040)
			if action == "shift click without typewriter" {
				tt.Key(ui.Ctrl, ui.KeyT)
			}
			tt.Advance(2 * time.Second)
			p, e := &a.paper, a.doc.Editor
			clicked := positionAt(t, a, 12, ktory.BodyField, 2)
			_, mid, ok := p.documentGeometry(clicked)
			wantScroll := float64(mid - .8*p.viewportHeight)
			if !ok || wantScroll <= 0 || wantScroll >= p.limit {
				t.Fatalf("cannot position beat near the bottom of the viewport, offset %.1f, limit %.1f", wantScroll, p.limit)
			}
			// Position the viewport without starting manual scroll grace, which
			// would otherwise mask unwanted typewriter scrolling on a click.
			p.viewport.Snap(wantScroll)
			tt.Frame()
			point := func(pos ktory.Position) (float32, float32) {
				t.Helper()
				r, ok := p.caret(pos)
				if !ok {
					t.Fatalf("no paper geometry at %+v", pos)
				}
				return r.X, p.viewportTop + r.Y + r.H/2
			}
			assertStill := func() {
				t.Helper()
				if p.viewport.Active() || p.viewport.Value != wantScroll {
					t.Fatalf("pointer moved viewport to %.2f (sliding %v), want %.2f", p.viewport.Value, p.viewport.Active(), wantScroll)
				}
			}
			x, y := point(clicked)
			switch action {
			case "double click":
				tt.ClickAt(x, y)
				if e.Cursor != clicked {
					t.Fatalf("first click placed cursor at %+v, want %+v", e.Cursor, clicked)
				}
				tt.Advance(80 * time.Millisecond)
				assertStill()
				// The tester emits a second PointerDown with Clicks=2.
				tt.ClickAt(x, y)
				if got := e.Copy(); got != "alpha" || e.Cursor.Block != clicked.Block {
					t.Fatalf("double click copied %q at %+v, want alpha in block %d", got, e.Cursor, clicked.Block)
				}
			case "clicks across beat boundary":
				next := positionAt(t, a, 13, ktory.BodyField, 2)
				boundary := p.byID[next.Block].y - p.scrollY()
				first, firstOK := p.hit(x, boundary-1)
				second, secondOK := p.hit(x, boundary+1)
				if !firstOK || !secondOK || first.Block != clicked.Block || second.Block != next.Block {
					t.Fatal("fixture did not put nearby press locations in different beats")
				}
				tt.ClickAt(x, p.viewportTop+boundary-1)
				tt.Advance(40 * time.Millisecond)
				tt.ClickAt(x, p.viewportTop+boundary+1)
				if e.Anchor == e.Cursor || e.Cursor.Block != first.Block {
					t.Fatalf("double click selected %+v to %+v, want a word in block %d", e.Anchor, e.Cursor, first.Block)
				}
				tt.Advance(40 * time.Millisecond)
				tt.ClickAt(x, p.viewportTop+boundary+1)
				if got := e.Copy(); got != "alpha beta" || e.Cursor.Block != first.Block {
					t.Fatalf("triple click copied %q at %+v, want alpha beta in block %d", got, e.Cursor, first.Block)
				}
			case "drag":
				end := positionAt(t, a, 13, ktory.BodyField, 8)
				endX, endY := point(end)
				tt.Press(x, y)
				tt.Advance(80 * time.Millisecond)
				assertStill()
				tt.Move(endX, endY)
				tt.Advance(100 * time.Millisecond)
				assertStill()
				tt.Release(endX, endY)
				if e.Anchor != clicked || e.Cursor != end {
					t.Fatalf("drag selected %+v to %+v, want %+v to %+v", e.Anchor, e.Cursor, clicked, end)
				}
			case "shift click without typewriter":
				anchor := e.Anchor
				tt.ClickAtWith(ui.Shift, x, y)
				if e.Anchor != anchor || e.Cursor != clicked {
					t.Fatalf("shift click selected %+v to %+v, want %+v to %+v", e.Anchor, e.Cursor, anchor, clicked)
				}
			default:
				tt.ClickAt(x, y)
				if e.Cursor != clicked || e.Anchor != clicked {
					t.Fatalf("click placed selection at %+v to %+v, want %+v", e.Anchor, e.Cursor, clicked)
				}
			}
			tt.Advance(time.Second)
			assertStill()
			switch action {
			case "type":
				tt.Type("Z")
			case "keyboard":
				tt.Key(0, ui.KeyRight)
			default:
				return
			}
			if !p.viewport.Active() {
				t.Fatal("editor input did not start a viewport slide")
			}
			tt.Advance(time.Second)
			_, mid, ok = p.documentGeometry(e.Cursor)
			if !ok || abs(mid-p.scrollY()-p.viewportHeight/2) > 1 {
				t.Fatal("editor input did not bring the caret line to the viewport center")
			}
		})
	}
}

func TestLabPointerPressStopsViewportSlideBeforeHit(t *testing.T) {
	for _, kind := range []string{"typewriter", "wheel"} {
		t.Run(kind, func(t *testing.T) {
			a, tt := openTestLab(t, strings.Repeat(": alpha beta\n", 30), 1040)
			tt.Advance(2 * time.Second)
			p := &a.paper
			if kind == "typewriter" {
				place(t, a, tt, 20, ktory.BodyField, 0)
			} else {
				p.inputScroll(ui.InputEvent{Kind: ui.InputScroll, Time: tt.Now(), DY: 650})
				tt.Frame()
			}
			tt.Advance(180 * time.Millisecond)
			shown := p.viewport.Value
			if shown <= 0 || !(p.viewport.Active() || p.wheel.Active()) {
				t.Fatalf("fixture did not start a slide, offset %.2f", shown)
			}
			var want ktory.Position
			var x, y float32
			for line := 1; line < 20; line++ {
				pos := positionAt(t, a, line, ktory.BodyField, 2)
				if r, ok := p.caret(pos); ok && r.Y > 200 && r.Y < 350 {
					want, x, y = pos, r.X, p.viewportTop+r.Y+r.H/2
					break
				}
			}
			if want.Block == 0 {
				t.Fatal("no visible beat to hit during the slide")
			}
			tt.Press(x, y)
			if got := a.doc.Editor.Cursor; got != want {
				t.Fatalf("press hit %+v, want displayed position %+v", got, want)
			}
			if p.viewport.Active() || p.wheel.Active() || p.viewport.Value != shown {
				t.Fatal("press did not stop the slide at the displayed offset")
			}
			tt.Release(x, y)
			tt.Advance(time.Second)
			if p.viewport.Value != shown {
				t.Fatalf("viewport resumed to %.2f, want %.2f", p.viewport.Value, shown)
			}
			if kind == "wheel" {
				tt.Key(0, ui.KeyRight)
				tt.Advance(time.Second)
				_, mid, ok := p.documentGeometry(a.doc.Editor.Cursor)
				if !ok || abs(mid-p.scrollY()-p.viewportHeight/2) > 1 {
					t.Fatal("keyboard navigation after a wheel scroll and click did not center the caret line")
				}
			}
		})
	}
}

func TestLabCompositionOwnsSpecialKeys(t *testing.T) {
	const source = "@speaker yue: zh=月岛\nyue: "
	a, tt := openTestLab(t, source, 1040)
	place(t, a, tt, 1, ktory.SpeakerField, -1)
	if a.client.InputScope() != ui.InputScopeAlphanumericHalfWidth {
		t.Fatal("speaker did not advertise half-width alphanumeric input")
	}
	tt.Compose("yu", 2)
	if len(a.doc.Editor.Candidates) != 1 || a.doc.Editor.Candidates[0].ID != "yue" {
		t.Fatal("speaker preedit did not filter candidates")
	}
	for _, key := range []ui.Key{ui.KeyEnter, ui.KeyTab, ui.KeyBackspace, ui.KeyDelete, ui.KeyEscape, ui.KeyDown} {
		tt.Key(0, key)
		if a.client.marked == nil {
			t.Fatalf("key %v ended the composition", key)
		}
		requireSource(t, a, source)
	}
	tt.Compose("", 0)
	if a.client.marked != nil {
		t.Fatal("empty preedit did not cancel")
	}
	tt.Key(0, ui.KeyTab)
	if a.client.InputScope() != ui.InputScopeDefault {
		t.Fatal("body did not restore normal input scope")
	}
	tt.Compose("かんじ😀", 4)
	r, ok := a.client.MarkedRange()
	if !ok || r.End-r.Start != 5 {
		t.Fatalf("marked range = %+v, active = %v", r, ok)
	}
	requireSource(t, a, source)
	tt.Type("漢字")
	requireSource(t, a, source+"漢字")
	if a.client.marked != nil {
		t.Fatal("committing text left the composition active")
	}
	tt.Key(ui.Ctrl, ui.KeyZ)
	requireSource(t, a, source)
}

func TestLabPairCompositionPreservesSelection(t *testing.T) {
	const source = ": 😀选中"
	a, tt := openTestLab(t, source, 1040)
	end := positionAt(t, a, 0, ktory.BodyField, -1)
	start := positionAt(t, a, 0, ktory.BodyField, len("😀"))
	e := a.doc.Editor
	e.SetCursor(end, false)
	e.SetCursor(start, true)
	tt.Frame()

	tt.Compose("[", 1)
	requireSource(t, a, source)
	if e.Cursor != start || e.Anchor != end {
		t.Fatal("preedit changed the source selection")
	}
	tt.Type("「")
	requireSource(t, a, ": 😀「选中」")
	start.Offset += len("「")
	end.Offset += len("「")
	if e.Cursor != start || e.Anchor != end || e.Copy() != "选中" {
		t.Fatalf("selection after wrapping = %v to %v (%q)", e.Anchor, e.Cursor, e.Copy())
	}
	tt.Key(ui.Ctrl, ui.KeyZ)
	requireSource(t, a, source)

	tt.Compose("ka", 2)
	tt.Type("か")
	requireSource(t, a, ": 😀か")
}

func TestLabPairCompositionUsesExplicitUTF16Range(t *testing.T) {
	a, tt := openTestLab(t, ": 😀甲乙", 1040)
	place(t, a, tt, 0, ktory.BodyField, -1)
	// The native range selects 甲, after the two UTF-16 units of 😀.
	replace := ui.TextInputRange{Start: 2, End: 3}
	a.client.SetMarkedText(&replace, "[", ui.TextInputRange{Start: 1, End: 1})
	requireSource(t, a, ": 😀甲乙")
	tt.Type("「")
	requireSource(t, a, ": 😀「甲」乙")
	if got := a.doc.Editor.Copy(); got != "甲" {
		t.Fatalf("selection after native range wrap = %q", got)
	}
}

func TestLabPairCompositionCommit(t *testing.T) {
	for _, tc := range []struct {
		name, before, commit, after, beforeCaret, afterCaret string
	}{
		{"trailing closer", "（先）", "笑）", "（先笑）", "（先", "（先笑）"},
		{"leading opener", "", "「いつまでも", "「いつまでも」", "", "「いつまでも"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := openTestLab(t, ": "+tc.before, 1040)
			place(t, a, tt, 0, ktory.BodyField, len(tc.beforeCaret))
			tt.Compose("かな", 2)
			tt.Type(tc.commit)
			requireSource(t, a, ": "+tc.after)
			if got, want := a.doc.Editor.Cursor.Offset, len(tc.afterCaret); got != want {
				t.Fatalf("caret offset = %d, want %d", got, want)
			}
			tt.Key(ui.Ctrl, ui.KeyZ)
			requireSource(t, a, ": "+tc.before)
		})
	}

	a, tt := openTestLab(t, ": “甲”", 1040)
	place(t, a, tt, 0, ktory.BodyField, len("“甲"))
	tt.Key(0, ui.KeyTab)
	tt.Compose("”", 1)
	tt.Type("”")
	requireSource(t, a, ": “甲”“”")
	tt.Type("乙")
	tt.Compose("“", 1)
	tt.Type("“")
	requireSource(t, a, ": “甲”“乙”")
	if got, want := a.doc.Editor.Cursor.Offset, len("“甲”“乙”"); got != want {
		t.Fatalf("caret offset after corrected quote = %d, want %d", got, want)
	}
}

func TestLabPairDeletionRequiresKeyRelease(t *testing.T) {
	const source = ": 「甲」"
	a, tt := openTestLab(t, source, 1040)
	place(t, a, tt, 0, ktory.BodyField, -1)
	tt.KeyDown(ui.KeyBackspace)
	tt.KeyRepeat(0, ui.KeyBackspace)
	tt.KeyDown(ui.KeyBackspace)
	requireSource(t, a, source)
	tt.KeyUp(ui.KeyBackspace)
	tt.Key(0, ui.KeyBackspace)
	requireSource(t, a, ": 甲")
	tt.Key(ui.Ctrl, ui.KeyZ)
	requireSource(t, a, source)
	tt.Key(0, ui.KeyBackspace)
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeyBackspace)
	requireSource(t, a, source)
	tt.Key(ui.Shift, ui.KeyBackspace)
	requireSource(t, a, ": 「甲")
}

func TestLabPerformanceKeepsVerbatimEdits(t *testing.T) {
	const source = "// head  \r\n   #.wait(2)\r\n\r\n: 一"
	a, tt := openTestLab(t, source, 1040)
	tt.Key(ui.Ctrl, ui.Key2)
	if a.doc.Editor.Mode != ktory.Performance {
		t.Fatal("Ctrl+2 did not change mode")
	}
	place(t, a, tt, 1, ktory.RawField, -1)
	tt.Key(0, ui.KeyEnter)
	tt.Type(" :原文")
	const changed = "// head  \r\n   #.wait(2)\r\n    :原文\r\n\r\n: 一"
	requireSource(t, a, changed)
	tt.Key(ui.Ctrl, ui.Key1)
	tt.Key(ui.Ctrl, ui.Key2)
	requireSource(t, a, changed)
	tt.Key(ui.Ctrl, ui.Key1)
	requireSource(t, a, changed)
}

func TestLabWrapAndPreeditGeometry(t *testing.T) {
	const body = "远处，一点微光从雾里浮出来。"
	source := "yue: " + strings.Repeat(body, 3) + "\n: 下一拍"
	a, tt := openTestLab(t, source, 496)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.KeyT)
	place(t, a, tt, 0, ktory.BodyField, 0)
	pos := a.doc.Editor.Cursor
	first, ok := a.paper.caret(pos)
	if !ok {
		t.Fatal("no initial body caret geometry")
	}
	tt.Key(0, ui.KeyDown)
	second, ok := a.paper.caret(a.doc.Editor.Cursor)
	if !ok || second.Y <= first.Y || math.Abs(float64(second.X-first.X)) > 1 {
		t.Fatalf("wrapped caret %+v should start at body X of %+v", second, first)
	}
	following := positionAt(t, a, 1, ktory.BodyField, 0)
	border, ok := a.paper.caret(following)
	if !ok {
		t.Fatal("no following beat geometry")
	}
	tt.Compose(strings.Repeat(body, 4), 35)
	preedit, ok := a.paper.preeditCaret(len(string([]rune(strings.Repeat(body, 4))[:35])))
	after, _ := a.paper.caret(following)
	if !ok || preedit.Y <= second.Y || after.Y != border.Y {
		t.Fatalf("preedit %+v, following beat before %+v after %+v", preedit, border, after)
	}
	requireSource(t, a, source)
}

func TestLabModePreservesCaretAnchor(t *testing.T) {
	source := "@speaker yue: zh=月岛\n" + strings.Repeat("yue: 白浪\n  @ja: 波しぶき\n", 15)
	a, tt := openTestLab(t, source, 920)
	place(t, a, tt, 13, ktory.BodyField, 0)
	before, ok := a.paper.caret(a.doc.Editor.Cursor)
	if !ok {
		t.Fatal("no writing caret")
	}
	tt.Key(ui.Ctrl, ui.Key2)
	for range 24 {
		tt.Advance(time.Second / 60)
		rect, visible := a.paper.caret(a.doc.Editor.Cursor)
		if !visible || math.Abs(float64(rect.Y-before.Y)) > 2 {
			t.Fatalf("mode switch displaced caret from %+v to %+v", before, rect)
		}
	}
	tt.Key(ui.Ctrl, ui.Key1)
	requireSource(t, a, source)
}

func TestFirstLineHintFollowsTheEmptyField(t *testing.T) {
	a, tt := openTestLab(t, "", 780)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if !tt.HasText(messages().PaperFirstSpeaker()) {
		t.Fatal("the empty manuscript did not explain how to start")
	}
	tt.Key(0, ui.KeyTab)
	if !tt.HasText(messages().PaperFirstLine()) || tt.HasText(messages().PaperFirstSpeaker()) {
		t.Fatal("Tab did not switch to the narration hint")
	}
	tt.Type("The pier was empty.")
	if tt.HasText(messages().PaperFirstLine()) || !strings.Contains(a.doc.Editor.Text, "The pier was empty.") {
		t.Fatal("the empty-field hint persisted after typing")
	}
}

func TestBeatKeyboardGhostAndSameSpeaker(t *testing.T) {
	const source = "@speaker a: zh=月岛\na: 甲乙"
	modifier := ui.Ctrl
	if runtime.GOOS == "darwin" {
		modifier = ui.Super
	}
	a, tt := openTestLab(t, source, 900)
	e := a.doc.Editor
	place(t, a, tt, 1, ktory.BodyField, -1)
	tt.Key(0, ui.KeyEnter)
	if e.Cursor.Field != ktory.SpeakerField || a.paper.placeholder.Value >= 1 || a.paper.placeholder.Target != 1 ||
		a.paper.placeholderText.value != "月岛" || a.paper.placeholderText.align != ui.End {
		t.Fatalf("the localized ghost did not start fading in immediately: %q, alpha=%g",
			a.paper.placeholderText.value, a.paper.placeholder.Value)
	}
	tt.Advance(2 * motion.Control)
	if a.paper.placeholder.Value != 1 {
		t.Fatal("ghost fade did not settle")
	}
	tt.Compose("yu", 2)
	if a.paper.placeholder.Value != 0 {
		t.Fatal("ghost remained visible during composition")
	}
	tt.Key(modifier, ui.KeyEnter)
	requireSource(t, a, source)
	tt.Compose("", 0)
	tt.Key(0, ui.KeyTab)
	requireSource(t, a, source+"\na: ")
	if e.Cursor.Field != ktory.BodyField || e.Cursor.Offset != 0 {
		t.Fatalf("Tab did not accept the ghost and enter the text: %+v", e.Cursor)
	}
	tt.Key(modifier, ui.KeyZ)
	requireSource(t, a, source)

	for _, command := range shortcutCommands {
		for _, chord := range command.Defaults {
			if chord == (shortcutChord{ui.Ctrl, ui.KeyEnter}) {
				t.Fatalf("command %s conflicts with the same-speaker chord", command.ID)
			}
		}
	}
	// A saved global shortcut can still work in other contexts. The manuscript
	// owns this chord while writing or editing performance.
	a.files.state.Settings.Keybindings = map[string][]string{"view.focus": {"Ctrl+Enter"}}
	place(t, a, tt, 1, ktory.BodyField, len("甲"))
	tt.Key(modifier, ui.KeyEnter)
	requireSource(t, a, "@speaker a: zh=月岛\na: 甲\na: 乙")
	if e.Cursor.Field != ktory.BodyField || e.Cursor.Offset != 0 || a.focus {
		t.Fatalf("the same-speaker chord did not reach the manuscript: %+v", e.Cursor)
	}
	tt.Key(modifier, ui.KeyZ)
	requireSource(t, a, source)
}

func TestNarrationPlaceholderRetainsItsDelay(t *testing.T) {
	a, tt := openTestLab(t, ": 动作", 900)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	place(t, a, tt, 0, ktory.SpeakerField, 0)
	if a.paper.placeholder.Value != 0 {
		t.Fatal("narration placeholder appeared before the delay")
	}
	tt.Advance(motion.PlaceholderDelay)
	if a.paper.placeholder.Value != 1 || a.paper.placeholderText.value != messages().PaperNarration() {
		t.Fatalf("missing narration placeholder after the delay: %q", a.paper.placeholderText.value)
	}
}
