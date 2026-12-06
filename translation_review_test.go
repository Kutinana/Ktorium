package ktory

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func wantReview(t *testing.T, e *Editor, id int, old string, locales ...string) {
	t.Helper()
	if got := e.StaleLanguages(id); !slices.Equal(got, locales) {
		t.Fatalf("item %d: stale languages %v, want %v", id, got, locales)
	}
	for _, locale := range locales {
		if got, ok := e.StaleOriginal(id, locale); !ok || got != old {
			t.Fatalf("item %d %s: old original %q, %t; want %q", id, locale, got, ok, old)
		}
	}
}

func TestTranslationReviewSession(t *testing.T) {
	const source = "@defaultLang: zh\n: 海\n  @ja: 海辺\n  @en: Sea"
	path := filepath.Join(t.TempDir(), "review.ktr")
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := OpenDocument(path)
	if err != nil {
		t.Fatal(err)
	}
	e := doc.Editor
	id := e.SourceLineID(1)
	wantReview(t, e, id, "")
	gotoField(t, e, 1, BodyField, len("海"))
	typed(e, "岸")
	wantReview(t, e, id, "海", "ja", "en")
	key(e, Backspace)
	wantReview(t, e, id, "")
	typed(e, "岸")
	if err := doc.Save(); err != nil {
		t.Fatal(err)
	}
	wantReview(t, e, id, "海", "ja", "en")
	e.SetTranslationLanguages("en", "ja") // The basis is still the Chinese original.
	e.SetMode(TranslationMode)
	gotoField(t, e, 1, TranslationField, len("海辺"))
	typed(e, "へ")
	wantReview(t, e, id, "海", "en")
	unchanged := e.Text
	e.NotNeeded(id, "EN")
	wantText(t, e, unchanged)
	wantReview(t, e, id, "")
	if !e.Undo() {
		t.Fatal("translation undo missing")
	}
	wantReview(t, e, id, "海", "ja")
	if !e.Redo() {
		t.Fatal("translation redo missing")
	}
	wantReview(t, e, id, "")
	e.SetMode(Writing)
	gotoField(t, e, 1, BodyField, len("海岸"))
	typed(e, "。")
	wantReview(t, e, id, "海岸", "ja", "en")
	reopened, err := OpenDocument(path)
	if err != nil {
		t.Fatal(err)
	}
	wantReview(t, reopened.Editor, reopened.Editor.SourceLineID(1), "")
	if err := os.WriteFile(path, []byte(e.Text+"\n: 外部"), 0600); err != nil {
		t.Fatal(err)
	}
	external, err := doc.ReadExternal()
	if err != nil || external == nil {
		t.Fatalf("external reload: %v", err)
	}
	wantReview(t, external.Editor, external.Editor.SourceLineID(1), "")
}

func TestTranslationReviewRawAndReusedWording(t *testing.T) {
	for _, mode := range []Mode{Performance, ScriptMode} {
		e := NewEditor("@defaultLang: zh\n: A\n  @ja: J")
		id := e.SourceLineID(1)
		gotoField(t, e, 1, BodyField, 1)
		typed(e, "B")
		e.SetMode(mode)
		gotoField(t, e, 2, RawField, len("  @ja: J"))
		typed(e, "2")
		wantReview(t, e, id, "")
		if !e.Undo() {
			t.Fatal("raw edit not undoable")
		}
		wantReview(t, e, id, "A", "ja")
		e.Redo()
		gotoField(t, e, 2, RawField, len("  @ja: J2"))
		key(e, Backspace) // Rewriting J now binds it to AB.
		wantReview(t, e, id, "")
		e.SetMode(Writing)
		gotoField(t, e, 1, BodyField, 2)
		key(e, Backspace)
		wantReview(t, e, id, "AB", "ja")
	}
}

func TestTranslationReviewSplitJoinAndRemoval(t *testing.T) {
	e := NewEditor("@defaultLang: zh\n: AB\n  @ja: J")
	id := e.SourceLineID(1)
	gotoField(t, e, 1, BodyField, 1)
	key(e, Enter)
	newID := e.SourceLineID(3)
	wantText(t, e, "@defaultLang: zh\n: A\n  @ja: J\n: B")
	wantReview(t, e, id, "AB", "ja")
	wantReview(t, e, newID, "")
	gotoField(t, e, 1, BodyField, 1)
	key(e, Delete)
	wantText(t, e, "@defaultLang: zh\n: AB\n  @ja: J\n")
	wantReview(t, e, id, "")
	e.Undo()
	wantReview(t, e, id, "AB", "ja")
	e.SetMode(ScriptMode)
	gotoField(t, e, 1, RawField, 0)
	e.SetCursor(Position{Block: newID, Field: RawField}, true)
	e.Cut()
	if e.StaleCount("ja") != 0 {
		t.Fatal("removed item's review still counted")
	}
	e.Undo()
	wantReview(t, e, id, "AB", "ja")
}

func TestTranslationReviewOptionsSpeakersAndPendingOrder(t *testing.T) {
	const source = "@defaultLang: zh\n@speaker a: zh=名 | ja=名前\n: 未译\n#choice\n  * [@zh: \"走\"]\n    [@ja: \"行こう\"]\n    : 分支\n      @ja: 枝\n=== Lyrics ===\n  @defaultLang: ja\n  : 日本語\n    @zh: 日文"
	e := NewEditor(source)
	speaker, option := e.SourceLineID(1), e.SourceLineID(4)
	e.SetMode(Performance)
	gotoField(t, e, 1, RawField, len("@speaker a: zh=名"))
	typed(e, "字")
	e.SetMode(Writing)
	gotoField(t, e, 4, OptionField, len("走"))
	typed(e, "吧")
	gotoField(t, e, 10, BodyField, len("日本語"))
	typed(e, "。")
	wantReview(t, e, speaker, "名", "ja")
	wantReview(t, e, option, "走", "ja")
	wantReview(t, e, e.SourceLineID(10), "日本語", "zh")
	e.SetMode(TranslationMode)
	e.SetTranslationLanguages("", "ja")
	if got := e.StaleCount("JA"); got != 2 {
		t.Fatalf("Japanese stale count = %d, want 2", got)
	}
	gotoField(t, e, 6, TranslationField, 0)
	for _, id := range []int{speaker, e.SourceLineID(2), option, speaker} {
		if !e.NextUntranslated(false) || e.Cursor.Block != id {
			t.Fatalf("forward F8 stopped at %d, want %d", e.Cursor.Block, id)
		}
	}
	if !e.NextUntranslated(true) || e.Cursor.Block != option {
		t.Fatal("backward F8 skipped the stale option")
	}
	typed(e, "今")
	wantReview(t, e, option, "")
	e.NotNeeded(speaker, "ja")
	if e.StaleCount("ja") != 0 || e.StaleCount("zh") != 1 {
		t.Fatal("acceptance affected another item or language")
	}
}

func TestTranslationReviewImport(t *testing.T) {
	e := NewEditor("@defaultLang: zh\n: X\n  @ja: J\n  @en: E")
	id := e.SourceLineID(1)
	gotoField(t, e, 1, BodyField, 1)
	typed(e, "Y")
	csv, _ := e.ExportTranslationTable()
	result, err := e.ImportTranslationTable(strings.Replace(csv, ",J,E", ",J2,E", 1))
	if err != nil || result.Changed != 1 {
		t.Fatalf("import %q: %+v, %v", csv, result, err)
	}
	wantReview(t, e, id, "X", "en")
	e.Undo()
	wantReview(t, e, id, "X", "ja", "en")
	e.Redo()
	wantReview(t, e, id, "X", "en")
}

func TestTranslationReviewFollowsSourceLineAndEmptyTranslation(t *testing.T) {
	e := NewEditor("@defaultLang: zh\n: A\n  @ja: J\n: B\n  @ja: J")
	first, second := e.SourceLineID(1), e.SourceLineID(3)
	gotoField(t, e, 3, BodyField, 1)
	typed(e, "2")
	gotoField(t, e, 1, BodyField, 0)
	key(e, Enter)
	typed(e, "x:")
	typed(e, "插在前面")
	if e.SourceLineIndex(second) != 4 {
		t.Fatal("inserting above did not move the tracked item")
	}
	wantReview(t, e, first, "")
	wantReview(t, e, second, "B", "ja")
	e.SetMode(TranslationMode)
	block, _ := e.block(second)
	selectTranslation(t, e, block)
	e.Cut()
	wantReview(t, e, second, "")
	if e.StaleCount("ja") != 0 {
		t.Fatal("empty translation counted as stale")
	}
	e.Undo()
	wantReview(t, e, second, "B", "ja")
}
