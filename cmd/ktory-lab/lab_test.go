package main

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
)

func openTestLab(t *testing.T, source string, width int) (*lab, *ui.Tester) {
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
	tt := ui.NewTesterWith(a.view, width, 640, ui.TesterOptions{Now: time.Unix(1, 0)})
	return a, tt
}

func expectTextAndCaret(t *testing.T, a *lab, want string, caret int) {
	t.Helper()
	if got := a.doc.Buffer.String(); got != want {
		t.Fatalf("source = %q, want %q", got, want)
	}
	if got := a.editor.Selection(); got.Anchor != caret || got.Head != caret {
		t.Fatalf("selection = %+v, want caret at %d", got, caret)
	}
}

func TestLabKeyboardEditsRawScript(t *testing.T) {
	const declarations = "@speaker yue: zh=月岛\n@speaker shiro: zh=白夜\n"
	const before = declarations + "yue: 甲\nshiro: 乙 .wait(seconds=1)\n  @ja: 二番目"
	a, tt := openTestLab(t, before, 1040)
	end := strings.Index(before, " .wait")
	a.editor.Select(end, end)
	tt.Frame()

	tt.Key(0, ui.KeyEnter)
	expectTextAndCaret(t, a, before+"\nyue: ", len(before+"\nyue: "))
	tt.Key(0, ui.KeyTab)
	expectTextAndCaret(t, a, before+"\nshiro: ", len(before+"\nshiro: "))
	tt.Key(ui.Shift, ui.KeyTab)
	expectTextAndCaret(t, a, before+"\nyue: ", len(before+"\nyue: "))
	tt.Key(ui.Shift, ui.KeyEnter)
	expectTextAndCaret(t, a, before+"\nyue: \n: ", len(before+"\nyue: \n: "))
	tt.Key(0, ui.KeyBackspace)
	expectTextAndCaret(t, a, before+"\nyue: ", len(before+"\nyue: "))
	tt.Key(0, ui.KeyBackspace)
	expectTextAndCaret(t, a, before, end)

	tt.Key(0, ui.KeyEnter)
	tt.Type("新台词")
	tt.Key(ui.Ctrl, ui.KeyS)
	got, err := os.ReadFile(a.doc.Path)
	if err != nil || string(got) != before+"\nyue: 新台词" || a.doc.Dirty() {
		t.Fatalf("Ctrl+S saved %q, dirty %v, error %v", got, a.doc.Dirty(), err)
	}
}

func TestLabUndoAndRedoSeparateAutofillFromTyping(t *testing.T) {
	const before = "yue: 甲\nshiro: 乙"
	const filled = before + "\nyue: "
	a, tt := openTestLab(t, before, 1040)
	a.editor.Select(len(before), len(before))
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Type("丙")
	expectTextAndCaret(t, a, filled+"丙", len(filled+"丙"))
	tt.Key(ui.Ctrl, ui.KeyZ)
	expectTextAndCaret(t, a, filled, len(filled))
	tt.Key(ui.Ctrl, ui.KeyZ)
	expectTextAndCaret(t, a, before, len(before))
	tt.Key(ui.Ctrl, ui.KeyY)
	expectTextAndCaret(t, a, filled, len(filled))
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyZ)
	expectTextAndCaret(t, a, filled+"丙", len(filled+"丙"))
}

func TestLabArrowsSkipHiddenSourceAndSpeakerClickGoesToBody(t *testing.T) {
	const source = "@speaker yue: zh=月岛\n@speaker shiro: zh=白夜\nyue: 甲 .voice(sound)\n  @ja: 一番目\n#.wait(2)\nshiro: 乙"
	a, tt := openTestLab(t, source, 1040)
	firstEnd := strings.Index(source, " .voice")
	secondStart := strings.Index(source, "乙")
	a.editor.Select(firstEnd, firstEnd)
	tt.Frame()
	tt.Key(0, ui.KeyRight)
	expectTextAndCaret(t, a, source, secondStart)
	caret, active := tt.TextCaret()
	if !active {
		t.Fatal("editor has no input caret")
	}
	tt.ClickAt(caret.X-30, caret.Y+caret.H/2)
	expectTextAndCaret(t, a, source, secondStart)
	tt.Key(0, ui.KeyLeft)
	expectTextAndCaret(t, a, source, firstEnd)
}

func TestLabClipboardUsesSource(t *testing.T) {
	const source = "@speaker yue: zh=月岛\r\nyue: 甲 .voice(sound)\r  @ja: 一番目\nshiro: 乙"
	const normalized = "@speaker yue: zh=月岛\nyue: 甲 .voice(sound)\n  @ja: 一番目\nshiro: 乙"
	a, tt := openTestLab(t, source, 1040)
	start := strings.Index(normalized, "甲")
	end := strings.Index(normalized, "一番目")
	a.editor.Select(start, end)
	tt.Frame()
	tt.Key(ui.Ctrl, ui.KeyC)
	if got := tt.Clipboard(); got != "甲 .voice(sound)\r  @ja: " {
		t.Fatalf("copy of a partial selection = %q", got)
	}

	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Key(ui.Ctrl, ui.KeyC)
	if got := tt.Clipboard(); got != source {
		t.Fatalf("copy = %q, want original %q", got, source)
	}
	tt.Key(ui.Ctrl, ui.KeyX)
	expectTextAndCaret(t, a, "", 0)
	if got := tt.Clipboard(); got != source {
		t.Fatalf("cut = %q, want original %q", got, source)
	}
	tt.Key(ui.Ctrl, ui.KeyV)
	expectTextAndCaret(t, a, normalized, len(normalized))
	var saved bytes.Buffer
	if _, err := a.doc.Buffer.WriteTo(&saved); err != nil || saved.String() != source {
		t.Fatalf("pasting into the emptied buffer serialized %q, error %v", saved.String(), err)
	}
}

func TestLabCompositionOwnsSpecialKeys(t *testing.T) {
	const source = "yue: "
	a, tt := openTestLab(t, source, 1040)
	tt.Compose("かんじ", 3)
	if !a.editor.Composing() {
		t.Fatal("editor did not mark the composition")
	}
	for _, key := range []ui.Key{ui.KeyEnter, ui.KeyTab, ui.KeyBackspace, ui.KeyEscape} {
		tt.Key(0, key)
		if !a.editor.Composing() || a.doc.Buffer.String() != source+"かんじ" {
			t.Fatalf("key %v changed the active composition to %q", key, a.doc.Buffer.String())
		}
	}
	tt.Type("漢字")
	if a.editor.Composing() {
		t.Fatal("committing text left the composition active")
	}
	expectTextAndCaret(t, a, source+"漢字", len(source+"漢字"))
}

func TestLabWrappedRowsAlignAtBodyColumn(t *testing.T) {
	const prefix = "yue: "
	source := prefix + strings.Repeat("正文", 70)
	a, _ := openTestLab(t, source, 420)
	first, ok := a.editor.Rect(len(prefix))
	if !ok {
		t.Fatal("missing body start rectangle")
	}
	leftmost := float32(1000)
	for offset := len(prefix); offset <= len(source); offset += len("正") {
		if rect, ok := a.editor.Rect(offset); ok && rect.Y > first.Y {
			leftmost = min(leftmost, rect.X)
		}
	}
	if leftmost < first.X-1 || leftmost > first.X+1 {
		t.Fatalf("wrapped rows start at x=%g, first body row starts at x=%g", leftmost, first.X)
	}
}

func presentationFade(a *lab, line int) float32 {
	for _, style := range a.presentation {
		if style.Line == line {
			return style.Fade
		}
	}
	return 0
}

func TestLabViewSwitchAnimatesAroundCaret(t *testing.T) {
	const group = "yue: 甲\n  @ja: 訳\n"
	const prefix = "@speaker yue: zh=月岛\n"
	const target = "yue: 目标\n  @ja: 目標\n"
	for _, tc := range []struct {
		name    string
		reduced bool
	}{
		{name: "full motion"},
		{name: "reduced motion", reduced: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := prefix + strings.Repeat(group, 20)
			a, tt := openTestLab(t, before+target+strings.Repeat(group, 20), 1040)
			tt.SetPreferences(ui.Preferences{ReduceMotion: tc.reduced})
			offset := len(before + "yue: ")
			line := a.lineAt(offset)
			attachmentHeight := func() float64 {
				return a.editor.LineTop(line+2) - a.editor.LineTop(line+1)
			}
			a.editor.Select(offset, offset)
			a.editor.SetScrollY(a.editor.LineTop(line) - 200)
			tt.Frame()
			initial, ok := a.editor.Rect(offset)
			if !ok || attachmentHeight() != 0 {
				t.Fatalf("initial writing geometry: caret visible %v, translation height %g", ok, attachmentHeight())
			}
			assertPinned := func() {
				t.Helper()
				got, ok := a.editor.Rect(offset)
				if !ok || math.Abs(float64(got.Y-initial.Y)) > 1 {
					t.Fatalf("switch moved stationary caret y=%g to %g", initial.Y, got.Y)
				}
			}

			tt.Key(ui.Ctrl, ui.Key2)
			startHeight := attachmentHeight()
			assertPinned()
			tt.Advance(110 * time.Millisecond)
			tt.Frame()
			midHeight, midFade := attachmentHeight(), presentationFade(a, line+1)
			assertPinned()
			tt.Advance(110 * time.Millisecond)
			tt.Frame()
			fullHeight := attachmentHeight()
			assertPinned()
			if fullHeight <= 0 || presentationFade(a, line+1) != 0 {
				t.Fatalf("performance view did not fully expand at 220 ms: height %g, fade %g", fullHeight, presentationFade(a, line+1))
			}
			if tc.reduced {
				if startHeight != fullHeight || midHeight != fullHeight {
					t.Fatalf("reduced motion animated height from %g through %g to %g", startHeight, midHeight, fullHeight)
				}
			} else if startHeight != 0 || midHeight <= 0 || midHeight >= fullHeight {
				t.Fatalf("height did not animate progressively from %g through %g to %g", startHeight, midHeight, fullHeight)
			}
			const fadeAtHalf = 0.05392 // 1 - cubic-bezier(.2,.8,.2,1)(.5)
			if math.Abs(float64(midFade)-fadeAtHalf) > .005 {
				t.Fatalf("fade at 110 ms = %g, want approximately %g", midFade, fadeAtHalf)
			}

			tt.Key(ui.Ctrl, ui.Key1)
			tt.Advance(220 * time.Millisecond)
			tt.Frame()
			assertPinned()
			if attachmentHeight() != 0 || a.performance {
				t.Fatalf("writing view did not collapse translation, height %g", attachmentHeight())
			}
		})
	}
}

func TestLabFocusFadesOtherBeats(t *testing.T) {
	const source = "yue: 台词\n  @ja: 台詞\nshiro: 回答"
	a, tt := openTestLab(t, source, 1040)
	tt.Key(ui.Ctrl, ui.Key2)
	tt.Advance(220 * time.Millisecond)
	tt.Key(ui.Ctrl, ui.KeyF)
	tt.Advance(75 * time.Millisecond)
	tt.Frame()
	if got := presentationFade(a, 2); got <= 0 || got >= .65 {
		t.Fatalf("other beat did not animate its opacity at 75 ms: fade %g", got)
	}
	tt.Advance(75 * time.Millisecond)
	tt.Frame()
	if got := presentationFade(a, 2); got != .65 || presentationFade(a, 0) != 0 || presentationFade(a, 1) != 0 {
		t.Fatalf("focus fade at 150 ms = %g, want .65 for the other beat only", got)
	}
	tt.Key(0, ui.KeyDown)
	if a.lineAt(a.editor.Cursor()) == 1 {
		// The translation belongs to the first beat and stays bright too.
		tt.Key(0, ui.KeyDown)
	}
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	if got := presentationFade(a, 0); got != .65 || presentationFade(a, 1) != .65 || presentationFade(a, 2) != 0 {
		t.Fatalf("changing beats did not fade the old beat and its translation together: fade %g", got)
	}
}
