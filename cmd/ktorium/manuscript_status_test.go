package main

import (
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

func TestManuscriptStatusTracksEditsAndTranslationLanguage(t *testing.T) {
	a, tester := openTestLab(t, "@defaultLang: en\n: Alpha\n  @ja: 初め\n: End", benchmarkViewport)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	e := a.doc.Editor
	checkWords := func(want int) {
		t.Helper()
		tester.Frame()
		if label := counted("statusWordCount", want); !tester.HasText(label) {
			t.Fatalf("could not find the current word count %q", label)
		}
	}
	words := e.WordCount()
	checkWords(words)
	e.Type("x", time.Unix(1, 0))
	checkWords(words + 1)
	if !e.Undo() {
		t.Fatal("could not undo body edit")
	}
	checkWords(words)

	a.setMode(ktory.TranslationMode)
	for _, target := range []struct {
		locale     string
		translated int
	}{{"ja", 1}, {"fr", 0}, {"ja", 1}} {
		e.SetTranslationLanguages("en", target.locale)
		tester.Frame()
		label := messages().ScriptLanguageProgress(strconv.Itoa(target.translated), "2")
		if !tester.HasText(label) {
			t.Fatalf("target %q did not show %q in %v", target.locale, label, tester.Texts())
		}
	}
	e.SetCursor(positionAt(t, a, 3, ktory.TranslationField, 0), false)
	e.Type("おわり", time.Unix(2, 0))
	tester.Frame()
	if !tester.HasText(messages().TranslationComplete()) {
		t.Fatal("adding the final translation did not update the reported progress")
	}
}
