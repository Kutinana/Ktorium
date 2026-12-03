package editor

import (
	"math"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

func TestTypewriterTypingAndManualScroll(t *testing.T) {
	st := &State{
		Buffer:   NewBuffer(strings.Repeat("台詞\n", 30)),
		SoftWrap: true, TypewriterScroll: true, SmoothWheel: true,
	}
	tt := ui.NewTester(func(c *ui.Context) { View(c, st).Fill().AutoFocus() }, 500, 300)
	tt.Frame()
	tt.Key(0, ui.KeyRight)
	tt.Advance(typewriterDuration)
	if got := st.ScrollY(); got != 0 {
		t.Fatalf("moving the caret changed the typing scroll: %v", got)
	}
	tt.Type("あ")
	tt.Advance(typewriterDuration / 2)
	targetY := st.ViewportHeight() * typewriterFraction
	if y := st.ScrollY(); y >= 0 || y <= -targetY {
		t.Fatalf("typing did not ease towards the first row's target: %v", y)
	}
	tt.Advance(typewriterDuration)
	if r, ok := st.Rect(st.Cursor()); !ok || math.Abs(float64(r.Y)-targetY) > 1 {
		t.Fatalf("first row wants %.2f, caret is at %+v (shown %v)", targetY, r, ok)
	}

	tt.Type("い")
	tt.Scroll(100, 100, 0, 100)
	manualY := st.ScrollY()
	tt.Advance(2 * typewriterDuration)
	if manualY < -targetY+99 || st.ScrollY() != manualY {
		t.Fatalf("manual scroll did not take over: now %v, after animation %v", manualY, st.ScrollY())
	}
}

func TestEditorSmoothWheelEasesNotchesAndReverses(t *testing.T) {
	st := &State{Buffer: NewBuffer(strings.Repeat("one\n", 80)), SmoothWheel: true}
	tt := ui.NewTester(func(c *ui.Context) { View(c, st).Fill() }, 500, 300)
	tt.Frame()
	tt.Wheel(100, 100, 0, 120)
	if got := st.ScrollY(); got != 0 {
		t.Fatalf("wheel notch jumped immediately to %v", got)
	}
	tt.Advance(editorWheelDuration / 2)
	middle := st.ScrollY()
	if middle <= 0 || middle >= 120 {
		t.Fatalf("wheel notch is not mid-glide: %v", middle)
	}
	tt.Wheel(100, 100, 0, -60)
	tt.Advance(editorWheelDuration * 2)
	if want, got := max(0, middle-60), st.ScrollY(); math.Abs(got-want) > 1 {
		t.Fatalf("reverse wheel continued the earlier glide: got %v, want %v", got, want)
	}
	before := st.ScrollY()
	tt.Scroll(100, 100, 0, 21)
	if got := st.ScrollY(); got != before+21 {
		t.Fatalf("precise scroll did not move with its delta: %v -> %v", before, got)
	}
}

func TestEditorSoftCaretAfterTyping(t *testing.T) {
	st := &State{Buffer: NewBuffer("一二三"), SoftCaret: true}
	tt := ui.NewTester(func(c *ui.Context) { View(c, st).Fill().AutoFocus() }, 500, 300)
	tt.Frame()
	tt.Advance(softCaretInterval + softCaretFade + 30*time.Millisecond)
	if st.ed.caretAlpha != 0 {
		t.Fatal("idle caret did not become dark")
	}
	tt.Type("あ")
	if st.ed.caretAlpha != 1 {
		t.Fatal("typing did not immediately make the caret solid")
	}
	tt.Advance(softCaretIdle + softCaretInterval - time.Millisecond)
	if st.ed.caretAlpha != 1 {
		t.Fatal("caret began fading before its full bright phase")
	}
	tt.Advance(softCaretFade / 2)
	if a := st.ed.caretAlpha; a <= 0 || a >= 1 {
		t.Fatalf("caret transitioned without fading: alpha %v", a)
	}
	tt.Key(0, ui.KeyRight)
	if st.ed.caretAlpha != 1 {
		t.Fatal("a moved caret was not drawn immediately")
	}
}

func TestEditorWrappedCompositionOwnsKeysAndCaret(t *testing.T) {
	keyEvents := 0
	st := &State{
		Buffer: NewBuffer("台詞\n次の行"), SoftWrap: true,
		OnInput: func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputKeyDown {
				keyEvents++
			}
			return false
		},
	}
	st.Buffer.SetLanguage(&Language{Highlighter: func(Snapshot, func()) Highlighter {
		return stableTestHighlighter{}
	}})
	tt := ui.NewTester(func(c *ui.Context) { View(c, st).Fill().AutoFocus() }, 200, 190)
	st.SetLineStyles([]LineStyle{{Line: 1, Font: ui.Font{Size: 14}}})
	st.Select(len("台詞"), len("台詞"))
	tt.Frame()
	start, ok := tt.TextCaret()
	if !ok {
		t.Fatal("native text input is inactive")
	}
	marked := strings.Repeat("仮名漢字", 12)
	nextLayout := st.ed.view.line(1)
	tt.Compose(marked, utf8.RuneCountInString(marked))
	if !st.Composing() {
		t.Fatal("the marked text did not reach the editor")
	}
	if got := st.ed.view.line(1); got != nextLayout || got.start != len("台詞"+marked+"\n") {
		t.Fatal("preedit invalidated the following unchanged styled line or left its offset stale")
	}
	for _, key := range []ui.Key{ui.KeyEnter, ui.KeyTab, ui.KeyBackspace, ui.KeyEscape} {
		if !st.ed.input(ui.InputEvent{Kind: ui.InputKeyDown, Key: key, Time: tt.Now()}) {
			t.Errorf("marked key %v could escape to the window", key)
		}
	}
	if keyEvents != 0 || st.Buffer.String() != "台詞"+marked+"\n次の行" {
		t.Fatal("composition keys reached app shortcuts or changed the text")
	}
	candidate, ok := tt.TextCaret()
	if !ok || candidate.Y <= start.Y || candidate.Y >= float32(st.ViewportHeight()) {
		t.Fatalf("candidate anchor did not follow wrapped text: start %+v, now %+v", start, candidate)
	}
	tt.Type("確定")
	if st.Composing() || st.Buffer.String() != "台詞確定\n次の行" {
		t.Fatalf("IME commit did not replace the marked range: %q", st.Buffer.String())
	}
}

type stableTestHighlighter struct{}

func (stableTestHighlighter) StablePreedit() bool               { return true }
func (stableTestHighlighter) Edit(Snapshot, Snapshot, []Change) {}
func (stableTestHighlighter) Highlight(int, time.Duration) bool { return true }
func (stableTestHighlighter) Tokens(_ int, _ string, dst []Token) ([]Token, bool) {
	return dst, true
}
