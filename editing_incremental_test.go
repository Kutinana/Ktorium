package ktory

import (
	"maps"
	"testing"
	"time"
)

func TestTypingBeforeChoicesKeepsOptionStructure(t *testing.T) {
	const source = "@defaultLang: ja\n: 一\n#choice\n* [@en: \"A long label\"]\n  [@ja: \"はい\"]\n  : 後"
	e := NewEditor(source)
	options := maps.Clone(e.structure.options)
	if got := e.WordCount(); got != 4 || len(options) != 1 {
		t.Fatalf("fixture has %d words and %d options", got, len(options))
	}
	e.Type("変更", time.Unix(1, 0))
	if !maps.Equal(e.structure.options, options) {
		t.Fatal("inserting text before a choice rewrote its structure")
	}
	b, _ := e.block(e.SourceLineID(3))
	label, start, end := e.OriginalOption(b)
	if got := e.WordCount(); got != 6 || label != "はい" || e.Text[start:end] != label {
		t.Fatalf("after typing: %d words, original option %q at [%d,%d)", got, label, start, end)
	}
}
