package ktory

import (
	"strings"
	"testing"
)

// Inline | marks the raw byte offset of the caret.
func markedCaret(t *testing.T, marked string) (string, int) {
	t.Helper()
	before, after, ok := strings.Cut(marked, "|")
	if !ok {
		t.Fatal("missing caret marker")
	}
	return before + after, len(before)
}

func checkKeyEdit(t *testing.T, marked, want string, input KeyInput) KeyEdit {
	t.Helper()
	text, cursor := markedCaret(t, marked)
	input.Anchor, input.Cursor = cursor, cursor
	edit, ok := EditKey(text, Parse(text), input)
	if !ok {
		t.Fatalf("key %v not handled", input.Key)
	}
	if edit.Start >= 0 {
		text = text[:edit.Start] + edit.Text + text[edit.End:]
	}
	wantText, wantCursor := markedCaret(t, want)
	if text != wantText || edit.Cursor != wantCursor {
		t.Fatalf("key %v got %q at offset %d, want %q at offset %d", input.Key, text, edit.Cursor, wantText, wantCursor)
	}
	return edit
}

func TestEnterAlternatesSpeakersAfterAttachments(t *testing.T) {
	edit := checkKeyEdit(t,
		"  yue：第一拍\r\n  shiro：第二拍| .wait(seconds=1)\r\n    @ja: 二番目\r\n    .voice(sound)\r\n\r\n=== End ===",
		"  yue：第一拍\r\n  shiro：第二拍 .wait(seconds=1)\r\n    @ja: 二番目\r\n    .voice(sound)\r\n  yue：|\r\n\r\n=== End ===",
		KeyInput{Key: Enter, AutoStart: -1},
	)
	if edit.AutoStart != edit.Cursor-len("  yue：") {
		t.Errorf("invalid auto-filled beat start %d, caret %d", edit.AutoStart, edit.Cursor)
	}
}

func TestEnterUsesLastSpeakerWhenEarlierBeatHasNoSpeaker(t *testing.T) {
	for _, head := range []string{"", ": 旁白\n"} {
		checkKeyEdit(t, head+"yue: 正文|", head+"yue: 正文\nyue: |", KeyInput{Key: Enter, AutoStart: -1})
	}
}

func TestTabCyclesDeclaredSpeakersOnlyForEmptyAutoBeat(t *testing.T) {
	declarations := "@speaker yue: zh=月岛\n@speaker shiro: zh=白夜\n@speaker keeper: zh=守灯人\n"
	for _, test := range []struct {
		from, to string
		shift    bool
	}{
		{from: "yue", to: "shiro"},
		{from: "keeper", to: "yue"},
		{from: "yue", to: "keeper", shift: true},
		{from: "shiro", to: "yue", shift: true},
		{from: "unknown", to: "yue"},
		{from: "unknown", to: "keeper", shift: true},
	} {
		checkKeyEdit(t, declarations+"  "+test.from+": |", declarations+"  "+test.to+": |",
			KeyInput{Key: Tab, Shift: test.shift, AutoStart: len(declarations)})
	}
	for _, test := range []struct {
		marked    string
		autoStart int
	}{
		{marked: declarations + "yue: |", autoStart: -1},
		{marked: declarations + "yue: 内容|", autoStart: len(declarations)},
	} {
		text, cursor := markedCaret(t, test.marked)
		if _, ok := EditKey(text, Parse(text), KeyInput{Key: Tab, Anchor: cursor, Cursor: cursor, AutoStart: test.autoStart}); ok {
			t.Errorf("Tab handled outside an empty auto beat in %q", text)
		}
	}
}

func TestShiftEnterMakesNarrationAfterCurrentBeat(t *testing.T) {
	checkKeyEdit(t,
		"    shiro: 第二|拍\n      @ja: 二番目\n    -> Watch\n",
		"    shiro: 第二拍\n      @ja: 二番目\n    : |\n    -> Watch\n",
		KeyInput{Key: Enter, Shift: true, AutoStart: -1},
	)
}

func TestBackspaceDeletesEmptyBeatAndReturnsToPreviousBodyEnd(t *testing.T) {
	for _, test := range []struct{ from, to string }{
		{"yue: 第一拍 .voice(sound)\n  @ja: 一番目\n\nshiro: |\n=> End", "yue: 第一拍| .voice(sound)\n  @ja: 一番目\n\n=> End"},
		{"yue: 第一拍\r\n: |", "yue: 第一拍|"},
		{"yue: |\n  @en: owned line\nshiro: 第二拍", "shiro: |第二拍"},
		{"\ufeffyue: |\nshiro: 第二拍", "\ufeffshiro: |第二拍"},
	} {
		checkKeyEdit(t, test.from, test.to, KeyInput{Key: Backspace, AutoStart: -1})
	}
}

func TestBackspaceAtBodyStartPreservesSpeakerPrefix(t *testing.T) {
	const dialogue = "yue: |台词"
	for _, writing := range []bool{false, true} {
		checkKeyEdit(t, dialogue, dialogue, KeyInput{Key: Backspace, Writing: writing, AutoStart: -1})
	}
}

func TestArrowsSkipHiddenSourceInWriting(t *testing.T) {
	const beginning = "@defaultLang: zh\nyue: "
	const between = " .voice(sound)\n  @ja: 台詞\n#.wait(2)\n\nshiro: "
	const firstStart = beginning + "|台词" + between + "回答"
	const firstEnd = beginning + "台词|" + between + "回答"
	const secondStart = beginning + "台词" + between + "|回答"
	for _, test := range []struct {
		key      Key
		from, to string
	}{
		{Left, firstStart, firstStart},
		{Left, secondStart, firstEnd},
		{Right, firstEnd, secondStart},
	} {
		checkKeyEdit(t, test.from, test.to, KeyInput{Key: test.key, Writing: true, AutoStart: -1})
	}
}

func TestArrowsSkipSpeakerPrefixInPerformance(t *testing.T) {
	const firstEnd = "yue: 台词 .voice(sound)|\nshiro: 回答"
	const secondStart = "yue: 台词 .voice(sound)\nshiro: |回答"
	checkKeyEdit(t, firstEnd, secondStart, KeyInput{Key: Right, AutoStart: -1})
	checkKeyEdit(t, secondStart, firstEnd, KeyInput{Key: Left, AutoStart: -1})
}

func TestIMELeavesCompositionKeysToNativeEditor(t *testing.T) {
	text := "@speaker a: zh=甲\na: "
	for _, key := range []Key{Enter, Tab, Backspace, Left, Right} {
		for _, shift := range []bool{false, true} {
			input := KeyInput{Key: key, Shift: shift, Writing: true, Composing: true,
				Anchor: len(text), Cursor: len(text), AutoStart: strings.LastIndex(text, "\n") + 1}
			if _, handled := EditKey(text, Parse(text), input); handled {
				t.Errorf("composition key %v with shift %v was intercepted", key, shift)
			}
		}
	}
}
