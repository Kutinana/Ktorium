package ktory

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func checkSelectionUndo(t *testing.T, e *Editor, source string, anchor, cursor Position) {
	t.Helper()
	if !e.Undo() || e.Text != source || e.Anchor != anchor || e.Cursor != cursor || e.Undo() {
		t.Fatalf("one undo should restore %q and %+v → %+v; got %q and %+v → %+v",
			source, anchor, cursor, e.Text, e.Anchor, e.Cursor)
	}
}

func TestWritingSelectionDeletion(t *testing.T) {
	const beats = "a: 甲乙\nb: 丙\n  @ja: 訳\n  @en: text\nc: 丁戊\nd: 己\n"
	const group = "#choice.loop\n  + [甲]\n    [@ja: \"A\"]\n    : 分支\n    : 支尾\n  * [乙]\n    -> break\n"
	const section = "=== S ===\n  @defaultLang: ja\n  : 节内\n  : 节尾\n"
	for _, tc := range []struct {
		name, source                        string
		first, last, startOffset, endOffset int // original body lines and UTF-8 byte offsets
		ranges                              []LineRange
		want                                string
		landing, caretOffset                int // original line ID; -1 expects a new draft
		key                                 Key
	}{
		{"whole beats", beats, 0, 4, 0, len("丁戊"), []LineRange{{0, 5}}, "d: 己\n", 5, 0, Backspace},
		{"partial ends", beats, 0, 4, len("甲"), len("丁"), []LineRange{{0, 5}}, "d: 己\n", 5, 0, Backspace},
		{"only partial end", beats, 0, 4, 0, len("丁"), []LineRange{{0, 5}}, "d: 己\n", 5, 0, Delete},
		{"adjacent partial beats", "a: 甲乙\nb: 丙丁 .wait(1)\n  @ja: 訳\n  .voice(x)\n", 0, 1, len("甲"), len("丙"),
			[]LineRange{{0, 4}}, "", -1, 0, Backspace},
		{"end at next beat start", beats, 0, 4, 0, 0, []LineRange{{0, 4}}, "c: 丁戊\nd: 己\n", 4, 0, Delete},
		{"start at previous beat end", beats, 0, 4, len("甲乙"), len("丁"), []LineRange{{1, 5}}, "a: 甲乙\nd: 己\n", 0, len("甲乙"), Backspace},
		{"only first beat touched", beats, 0, 1, len("甲"), 0, nil, "a: 甲\nb: 丙\n  @ja: 訳\n  @en: text\nc: 丁戊\nd: 己\n", 0, len("甲"), Backspace},
		{"only last beat touched", beats, 1, 4, len("丙"), len("丁"), nil, "a: 甲乙\nb: 丙\n  @ja: 訳\n  @en: text\nc: 戊\nd: 己\n", 4, 0, Delete},
		{"only middle beat touched", beats, 0, 4, len("甲乙"), 0, nil, "a: 甲乙\nb: \n  @ja: 訳\n  @en: text\nc: 丁戊\nd: 己\n", 1, 0, Delete},
		{"empty beat between touched ends", "a: 甲乙\n: \n  @ja: 訳\nb: 丙丁", 0, 3, len("甲"), len("丙"),
			[]LineRange{{0, 4}}, "", -1, 0, Delete},
		{"crossed stops", "-> Keep\na: 甲\n#.wait(1)\n=> S\n-> S\n-> break\nb: 乙\n#.after", 1, 6, 0, len("乙"),
			[]LineRange{{1, 7}}, "-> Keep\n#.after", 0, 0, Backspace},
		{"delete lands forward", "a: 前\nb: 甲\nc: 乙\nd: 后", 1, 2, 0, len("乙"), []LineRange{{1, 3}}, "a: 前\nd: 后", 3, 0, Delete},
		{"whole group", "a: 前\n" + group + "b: 后\n", 0, 8, len("前"), 0, []LineRange{{1, 8}}, "a: 前\nb: 后\n", 8, 0, Delete},
		{"into branch", "a: 前\n" + group + "b: 后\n", 0, 4, 0, len("分"), []LineRange{{0, 1}, {4, 5}},
			"#choice.loop\n  + [甲]\n    [@ja: \"A\"]\n    : 支尾\n  * [乙]\n    -> break\nb: 后\n", 5, 0, Backspace},
		{"whole section", "a: 前\n" + section + "b: 后\n", 0, 5, len("前"), 0, []LineRange{{1, 5}}, "a: 前\nb: 后\n", 0, len("前"), Backspace},
		{"section tail", section + "a: 后\nb: 保留\n", 3, 4, 0, len("后"), []LineRange{{3, 5}},
			"=== S ===\n  @defaultLang: ja\n  : 节内\nb: 保留\n", 2, len("节内"), Backspace},
		{"BOM mixed endings and raw ownership", "\ufeffa: 前\r\n \t\r\nb: 甲\n  @ja: '''\n訳\r\n'''\n  .voice(x)\r\n: .wait(1)\n// keep\r\nc: 乙\n\nd: 后",
			2, 9, 0, len("乙"), []LineRange{{2, 8}, {9, 10}}, "\ufeffa: 前\r\n \t\r\n// keep\r\n\nd: 后", 0, len("前"), Backspace},
		{"blank splice", "a: 前\n \t\r\n\nb: 甲\n\nc: 乙\n\n\nd: 后", 3, 5, 0, len("乙"), []LineRange{{2, 8}}, "a: 前\n \t\r\nd: 后", 8, 0, Delete},
		{"EOF fallback", "a: 前\n \r\nb: 甲\n\nc: 乙", 2, 4, 0, len("乙"), []LineRange{{1, 5}}, "a: 前\n", 0, len("前"), Delete},
		{"all to draft", "\ufeffa: 甲\r\nb: 乙", 0, 1, 0, len("乙"), []LineRange{{0, 2}}, "\ufeff", -1, 0, Delete},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := NewEditor(tc.source)
			a := Position{e.SourceLineID(tc.first), BodyField, tc.startOffset}
			b := Position{e.SourceLineID(tc.last), BodyField, tc.endOffset}
			if tc.key == Backspace {
				a, b = b, a
			} // exercise reverse selections and their history
			e.SetCursor(a, false)
			e.SetCursor(b, true)
			landing := Position{e.SourceLineID(tc.landing), BodyField, tc.caretOffset}
			if tc.name == "crossed stops" {
				landing.Field = StopField
			}
			key(e, tc.key)
			if len(tc.ranges) > 0 {
				h := e.BlockDeletionHint()
				if h.Key != tc.key || !slices.Equal(h.Ranges, tc.ranges) || e.Anchor != a || e.Cursor != b {
					t.Fatalf("frame %+v, want %v with original selection %+v → %+v", h, tc.ranges, a, b)
				}
				wantText(t, e, tc.source)
				e.ReleaseKey(tc.key)
				key(e, tc.key)
			}
			wantText(t, e, tc.want)
			if e.BlockDeletionHint().Key != 0 {
				t.Fatal("frame still active")
			}
			if tc.landing < 0 {
				block := activeBlock(t, e)
				if !block.Draft {
					t.Fatal("expected a draft")
				}
				landing = Position{Block: block.ID, Field: SpeakerField}
			}
			wantCaret(t, e, landing)

			path := filepath.Join(t.TempDir(), "selection.ktr")
			doc := Document{Editor: e}
			if err := doc.SaveAs(path); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(path)
			if err != nil || string(raw) != tc.want {
				t.Fatalf("saved %q, err %v", raw, err)
			}
			sc := parse(string(raw), -1)
			st := buildStructure(string(raw), sc)
			if !reflect.DeepEqual(st, e.structure) {
				t.Fatal("reopened structure differs from live editor")
			}
			switch tc.name {
			case "whole group":
				if len(st.groups) != 0 || len(st.options) != 0 {
					t.Fatal("choice structure survived")
				}
				for _, line := range sc.Lines {
					if line.Indent != 0 || !(line.IsBeat() || line.Kind == Blank) {
						t.Fatalf("residual branch line %+v", line)
					}
				}
			case "into branch":
				if len(st.groups) != 1 || !slices.Equal(st.groups[0].options, []int{1, 4}) || st.optionAt[3] != 1 || sc.Lines[2].Owner != 1 {
					t.Fatal("surviving branches or localized label lost ownership")
				}
			case "section tail":
				if st.sectionEnd[0] != 3 || sc.Lines[2].SectionStart != 0 {
					t.Fatal("surviving section changed scope")
				}
			}
			checkSelectionUndo(t, e, tc.source, a, b)
		})
	}
}

func TestWritingSelectionFrameCancellation(t *testing.T) {
	const source = "a: 甲乙\nb: 中\n  @ja: 訳\nc: 丁戊"
	for _, action := range []string{"escape", "arrow", "typing", "click", "mode", "composing", "save", "switch key"} {
		t.Run(action, func(t *testing.T) {
			e := NewEditor(source)
			a := Position{e.SourceLineID(0), BodyField, len("甲")}
			b := Position{e.SourceLineID(3), BodyField, len("丁")}
			e.SetCursor(a, false)
			e.SetCursor(b, true)
			key(e, Backspace)
			key(e, Backspace) // no intervening release
			e.Handle(KeyInput{Key: Backspace, Repeat: true})
			e.ReleaseKey(Backspace)
			e.Handle(KeyInput{Key: Backspace, Repeat: true})
			wantText(t, e, source)
			if e.BlockDeletionHint().Key != Backspace || e.Anchor != a || e.Cursor != b {
				t.Fatal("repeat changed frame or selection")
			}
			want := source
			switch action {
			case "escape":
				if !e.Handle(KeyInput{Key: Escape}) || e.Anchor != a || e.Cursor != b {
					t.Fatal("Escape should only cancel the frame")
				}
			case "arrow":
				key(e, Left)
			case "typing":
				typed(e, "改")
				want = "a: 甲改\n: \n  @ja: 訳\n: 戊"
			case "click":
				e.SetCursor(a, false)
			case "mode":
				e.SetMode(Performance)
			case "composing":
				e.SetComposing("字")
			case "save":
				e.FinishWritingInput()
			case "switch key":
				key(e, Delete)
				if e.BlockDeletionHint().Key != Delete {
					t.Fatal("Delete should start a fresh confirmation")
				}
				key(e, Escape)
			}
			wantText(t, e, want)
			if e.BlockDeletionHint().Key != 0 {
				t.Fatal("frame survived cancellation")
			}
		})
	}
}

func TestSelectionDeletionOtherEntryPoints(t *testing.T) {
	const source = "a: 甲乙\nb: 中\n  @ja: 訳\nc: 丁戊"
	for _, action := range []string{"performance", "type", "cut"} {
		t.Run(action, func(t *testing.T) {
			e := NewEditor(source)
			if action == "performance" {
				e.SetMode(Performance)
			}
			a := Position{e.SourceLineID(0), BodyField, len("甲")}
			b := Position{e.SourceLineID(3), BodyField, len("丁")}
			e.SetCursor(a, false)
			e.SetCursor(b, true)
			var want string
			switch action {
			case "performance":
				key(e, Backspace)
				want = "a: 甲戊"
			case "type":
				typed(e, "改")
				want = "a: 甲改\n: \n  @ja: 訳\n: 戊"
			case "cut":
				if got := e.Cut(); got != "乙\nb: 中\n  @ja: 訳\nc: 丁" {
					t.Fatalf("cut %q", got)
				}
				want = "a: 甲\n: \n  @ja: 訳\n: 戊"
			}
			wantText(t, e, want)
			if e.BlockDeletionHint().Key != 0 {
				t.Fatal("unexpected frame")
			}
			landing := a
			if action == "type" {
				landing.Offset += len("改")
			}
			wantCaret(t, e, landing)
			checkSelectionUndo(t, e, source, a, b)
		})
	}
}

func TestSelectionDeletesOnlyWholeOption(t *testing.T) {
	const head = "#choice\n  * [A]\n    : 苹果\n"
	const middle = "  * [B]\n    [@ja: \"訳\"]\n    : 香蕉\n"
	const tail = "  * [C]\n    : 西瓜\n"
	e := NewEditor(head + middle + tail)
	a := Position{e.SourceLineID(2), BodyField, len("苹果")}
	b := Position{e.SourceLineID(6), OptionField, len("C")}
	e.SetCursor(a, false)
	e.SetCursor(b, true)
	confirmWritingDeletion(t, e, Backspace, 3, 6)
	wantText(t, e, head+tail)
	wantCaret(t, e, a)
	if !slices.Equal(e.structure.groups[0].options, []int{1, 3}) {
		t.Fatal("surviving option lost its group")
	}
	checkSelectionUndo(t, e, head+middle+tail, a, b)
}

func TestSelectionTouchesFirstAndLastLinesOfOption(t *testing.T) {
	const head = "#choice\n  * [留下]\n    : 苹果\n"
	const option = "  * [选这个]\n    [@ja: \"訳\"]\n    : 香蕉\n"
	e := NewEditor(head + option)
	a := Position{e.SourceLineID(3), OptionField, len("选")}
	b := Position{e.SourceLineID(5), BodyField, len("香")}
	e.SetCursor(a, false)
	e.SetCursor(b, true)
	confirmWritingDeletion(t, e, Backspace, 3, 6)
	wantText(t, e, head)
	checkSelectionUndo(t, e, head+option, a, b)
}

func TestSelectionShiftDownStopsAtBodyStart(t *testing.T) {
	const source = "a: 甲\nb: 乙\n  @ja: 訳\nc: 丙"
	e := NewEditor(source)
	a := Position{Block: e.SourceLineID(0), Field: BodyField}
	b := Position{Block: e.SourceLineID(3), Field: BodyField}
	e.SetCursor(a, false)
	for range 2 {
		e.Handle(KeyInput{Key: Down, Shift: true})
	}
	if e.Anchor != a || e.Cursor != b {
		t.Fatalf("Shift+Down selection = %+v → %+v", e.Anchor, e.Cursor)
	}
	confirmWritingDeletion(t, e, Backspace, 0, 3)
	wantText(t, e, "c: 丙")
	wantCaret(t, e, b)
	checkSelectionUndo(t, e, source, a, b)
}

func TestSelectionBetweenTwoStops(t *testing.T) {
	const source = "#.keep\n#.wait(1)\n=> S\n: 中间\n-> S\n-> Keep"
	e := NewEditor(source)
	a := Position{Block: e.SourceLineID(1), Field: StopField}
	b := Position{Block: e.SourceLineID(4), Field: StopField}
	landing := Position{Block: e.SourceLineID(5), Field: StopField}
	e.SetCursor(a, false)
	e.SetCursor(b, true)
	confirmWritingDeletion(t, e, Delete, 1, 5)
	wantText(t, e, "#.keep\n-> Keep")
	wantCaret(t, e, landing)
	checkSelectionUndo(t, e, source, a, b)
}

func TestSelectionDeletionRequiresPlainKey(t *testing.T) {
	const source = "a: 甲\nb: 乙\n  @ja: 訳\nc: 丙"
	for _, input := range []KeyInput{{Key: Backspace, Ctrl: true}, {Key: Delete, Alt: true}, {Key: Backspace, Shift: true}, {Key: Delete, Composing: true}} {
		e := NewEditor(source)
		a := Position{Block: e.SourceLineID(0), Field: BodyField}
		b := Position{e.SourceLineID(3), BodyField, len("丙")}
		e.SetCursor(a, false)
		e.SetCursor(b, true)
		e.Handle(input)
		if e.BlockDeletionHint().Key != 0 {
			t.Fatalf("framed modified input %+v", input)
		}
		if input.Composing {
			wantText(t, e, source)
		} else {
			wantText(t, e, "a: \n: \n  @ja: 訳\n")
			checkSelectionUndo(t, e, source, a, b)
		}
	}
}
