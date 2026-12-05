package ktory

import (
	"strings"
	"testing"
)

func pairCaret(t *testing.T, marked string) pairCell {
	t.Helper()
	at := strings.IndexByte(marked, '|')
	if at < 0 {
		t.Fatal("missing caret marker")
	}
	return pairCell{text: marked[:at] + marked[at+1:], cursor: at, anchor: at}
}

func checkPairResult(t *testing.T, result pairResult, action pairAction, marked string) {
	t.Helper()
	want := pairCaret(t, marked)
	cell := result.cell
	if result.action != action || cell.text != want.text || cell.cursor != want.cursor || cell.anchor != want.anchor {
		t.Fatalf("got action %v, text %q, cursor %d, anchor %d; want action %v and %q",
			result.action, cell.text, cell.cursor, cell.anchor, action, marked)
	}
}

func TestPairedSymbolsCompletesAndSkipsEveryPair(t *testing.T) {
	pairs := [][2]string{
		{"（", "）"}, {"「", "」"}, {"『", "』"}, {"“", "”"}, {"【", "】"}, {"《", "》"},
		{"〈", "〉"}, {"(", ")"}, {"[", "]"}, {"{", "}"}, {`"`, `"`},
	}
	for _, pair := range pairs {
		t.Run(pair[0]+pair[1], func(t *testing.T) {
			completed := resolvePairs(pairCaret(t, "|"), pairInput{text: pair[0]})
			checkPairResult(t, completed, pairInsert, pair[0]+"|"+pair[1])
			if frame, show := completed.cell.tabPair(); !show || frame.close.end != len(pair[0]+pair[1]) {
				t.Fatalf("Tab hint = %+v, %t", frame, show)
			}
			checkPairResult(t, resolvePairs(completed.cell, pairInput{text: pair[1]}), pairMove, pair[0]+pair[1]+"|")
			for _, next := range []string{"a", "⑵", "漢", "か", "カ", "한"} {
				checkPairResult(t, resolvePairs(pairCaret(t, "|"+next), pairInput{text: pair[0]}), pairUnhandled, "|"+next)
			}
			handTyped := pairCaret(t, pair[0]+"text|"+pair[1])
			checkPairResult(t, resolvePairs(handTyped, pairInput{text: pair[1]}), pairMove, pair[0]+"text"+pair[1]+"|")
		})
	}
	checkPairResult(t, resolvePairs(pairCaret(t, "（漢|）"), pairInput{text: ")"}), pairMove, "（漢）|")
	checkPairResult(t, resolvePairs(pairCaret(t, "|）"), pairInput{text: ")"}), pairUnhandled, "|）")
	for _, input := range []string{"「二", "()", "‘", "’"} {
		checkPairResult(t, resolvePairs(pairCaret(t, "|"), pairInput{text: input}), pairUnhandled, "|")
	}
	for _, left := range []string{"Z", "Ⅳ", "あ", "中"} {
		checkPairResult(t, resolvePairs(pairCaret(t, left+"|"), pairInput{text: `"`}), pairUnhandled, left+"|")
	}
	checkPairResult(t, resolvePairs(pairCaret(t, "字|"), pairInput{text: "【"}), pairInsert, "字【|】")
}

func TestPairedSymbolsWrapPreservesSelectionDirection(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		cell := pairCell{text: "前selection后", cursor: len("前selection"), anchor: len("前")}
		if reverse {
			cell.cursor, cell.anchor = cell.anchor, cell.cursor
		}
		result := resolvePairs(cell, pairInput{text: "《"})
		if result.action != pairInsert || result.cell.text != "前《selection》后" ||
			result.cell.cursor != cell.cursor+len("《") || result.cell.anchor != cell.anchor+len("《") {
			t.Fatalf("wrapped selection = %+v", result)
		}
		if _, show := result.cell.tabPair(); show {
			t.Fatal("Tab hint showed with a selection")
		}
	}
}

func TestPairedSymbolsInputPriorityAndEquivalentClosers(t *testing.T) {
	for _, test := range []struct{ open, close, input, unmatched string }{
		{"（", "）", ")", "("}, {"(", ")", "）", "（"}, {"“", "”", `"`, `"`},
		{"「", "」", "]", "["}, {"『", "』", "]", "["}, {"【", "】", "]", "["},
		{"《", "》", ">", ""}, {"〈", "〉", ">", ""},
	} {
		t.Run(test.input+" skips "+test.close, func(t *testing.T) {
			before := test.open + "字|" + test.close
			checkPairResult(t, resolvePairs(pairCaret(t, before), pairInput{text: test.input}), pairMove, test.open+"字"+test.close+"|")
			if test.unmatched != "" {
				before = test.open + test.unmatched + "字|" + test.close
				checkPairResult(t, resolvePairs(pairCaret(t, before), pairInput{text: test.input}), pairUnhandled, before)
			}
		})
	}
	// An unmatched opener discarded by an earlier closer no longer blocks skipping.
	checkPairResult(t, resolvePairs(pairCaret(t, "（[）「字|」"), pairInput{text: "]"}), pairMove, "（[）「字」|")
	checkPairResult(t, resolvePairs(pairCaret(t, `"|"`), pairInput{text: `"`}), pairMove, `""|`)
	selection := pairCaret(t, `"字|"`)
	selection.anchor = 1
	wrapped := resolvePairs(selection, pairInput{text: `"`})
	if wrapped.action != pairInsert || wrapped.cell.text != `""字""` ||
		wrapped.cell.anchor != len(`""`) || wrapped.cell.cursor != len(`""字`) {
		t.Fatalf("selection wrap took the wrong priority: %+v", wrapped)
	}
}

func TestPairedSymbolsIMECommit(t *testing.T) {
	for _, test := range []struct {
		before, input, after string
		action               pairAction
	}{
		{"（前|）", "笑）", "（前笑）|", pairInsert},
		{"「前|」", "こんにちは]", "「前こんにちは」|", pairInsert},
		{"「前|」", "[文」", "「前[文」|", pairInsert},
		{"「前[|」", "文]", "「前[|」", pairUnhandled},
		{"「前|」", "「文」", "「前|」", pairUnhandled},
		{"「前|」", "[文]", "「前|」", pairUnhandled},
		{"|", "「いつまでも", "「いつまでも|」", pairInsert},
		{"|字", "「いつまでも", "|字", pairUnhandled},
		{"|", "「いつまでも」", "|", pairUnhandled},
		{"|", "「中『内』", "「中『内』|」", pairInsert},
		{"前|", "”", "前“|”", pairInsert},
		{"“前|", "”", "“前|", pairUnhandled},
		{"“前|”", "”", "“前”|", pairMove},
		{"“前|”", "“", "“前”|", pairMove},
		{"“|”", "“", "““|””", pairInsert},
	} {
		t.Run(test.before+" plus "+test.input, func(t *testing.T) {
			result := resolvePairs(pairCaret(t, test.before), pairInput{text: test.input, ime: true})
			checkPairResult(t, result, test.action, test.after)
		})
	}
	result := resolvePairs(pairCaret(t, "|字"), pairInput{text: "”", ime: true})
	checkPairResult(t, result, pairUnhandled, "|字")
	if result.text != "“" {
		t.Fatalf("correction without completion = %q", result.text)
	}
}

func TestPairedSymbolsTabAndStackMatching(t *testing.T) {
	inner := resolvePairs(pairCaret(t, "（甲[乙|丙]丁）"), pairInput{key: Tab})
	checkPairResult(t, inner, pairMove, "（甲[乙丙]|丁）")
	checkPairResult(t, resolvePairs(inner.cell, pairInput{key: Tab}), pairMove, "（甲[乙丙]丁）|")
	checkPairResult(t, resolvePairs(pairCaret(t, "|（甲）"), pairInput{key: Tab}), pairUnhandled, "|（甲）")
	checkPairResult(t, resolvePairs(pairCaret(t, "（|）"), pairInput{key: Tab}), pairMove, "（）|")
	checkPairResult(t, resolvePairs(pairCaret(t, "([|a) ]"), pairInput{key: Tab}), pairMove, "([a)| ]")
	checkPairResult(t, resolvePairs(pairCaret(t, `"([|a]b)"`), pairInput{key: Tab}), pairMove, `"([a]|b)"`)
	checkPairResult(t, resolvePairs(pairCaret(t, `"([a]b)|"`), pairInput{text: `"`}), pairMove, `"([a]b)"|`)
	// With a nonquote opener above it, this straight quote starts a
	// nested pair. The closing bracket discards that unmatched opener.
	checkPairResult(t, resolvePairs(pairCaret(t, `"[a"|b]c"`), pairInput{key: Tab}), pairMove, `"[a"b]|c"`)
}

func TestPairedSymbolsConfirmsFourDeletionPositions(t *testing.T) {
	for _, test := range []struct {
		name, before, after string
		key                 Key
		atOpen              bool
	}{
		{"backspace after closer", "前「字」|后", "前字|后", Backspace, false},
		{"backspace after opener", "前「|字」后", "前|字后", Backspace, true},
		{"delete before opener", "前|「字」后", "前|字后", Delete, true},
		{"delete before closer", "前「字|」后", "前字|后", Delete, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			framed := resolvePairs(pairCaret(t, test.before), pairInput{key: test.key})
			checkPairResult(t, framed, pairFrame, test.before)
			frame := framed.cell.confirmation
			if frame.key != test.key || frame.atOpen != test.atOpen || framed.cell.text[frame.pair.open.start:frame.pair.open.end] != "「" ||
				framed.cell.text[frame.pair.close.start:frame.pair.close.end] != "」" {
				t.Fatalf("framed symbols = %+v", frame)
			}
			if _, show := framed.cell.tabPair(); show {
				t.Fatal("Tab hint showed alongside the deletion confirmation")
			}
			held := resolvePairs(framed.cell, pairInput{key: test.key, repeat: true})
			checkPairResult(t, held, pairFrame, test.before)
			checkPairResult(t, resolvePairs(held.cell, pairInput{key: test.key}), pairFrame, test.before)
			held.cell.confirmation.released = true
			checkPairResult(t, resolvePairs(held.cell, pairInput{key: test.key, repeat: true}), pairFrame, test.before)
			checkPairResult(t, resolvePairs(held.cell, pairInput{key: test.key}), pairRemove, test.after)
			canceled := resolvePairs(framed.cell, pairInput{key: Escape})
			checkPairResult(t, canceled, pairCancel, test.before)
			checkPairResult(t, resolvePairs(canceled.cell, pairInput{key: test.key}), pairFrame, test.before)
			canceled = resolvePairs(framed.cell, pairInput{key: Right})
			checkPairResult(t, canceled, pairUnhandled, test.before)
			checkPairResult(t, resolvePairs(canceled.cell, pairInput{key: test.key}), pairFrame, test.before)
		})
	}
	for _, test := range []struct {
		before string
		key    Key
	}{
		{"前「|」后", Backspace}, {"前「」|后", Backspace},
		{"前|「」后", Delete}, {"前「|」后", Delete},
	} {
		checkPairResult(t, resolvePairs(pairCaret(t, test.before), pairInput{key: test.key}), pairRemove, "前|后")
	}
	checkPairResult(t, resolvePairs(pairCaret(t, "「|字"), pairInput{key: Backspace}), pairUnhandled, "「|字")
}
