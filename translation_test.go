package ktory

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func translationEditor(source, from, to string) *Editor {
	editor := NewEditor(source)
	editor.SetTranslationLanguages(from, to)
	editor.SetMode(TranslationMode)
	return editor
}

func translationRow(t *testing.T, e *Editor, kind Kind, original string) Block {
	t.Helper()
	for _, block := range e.Blocks {
		if block.Kind == kind && block.Original == original {
			return block
		}
	}
	t.Fatalf("no projected %v with original %q", kind, original)
	return Block{}
}

func selectTranslation(t *testing.T, editor *Editor, block Block) {
	t.Helper()
	cell, ok := block.Cell(TranslationField)
	if !ok || !cell.Editable {
		t.Fatalf("block %v has no editable translation", block)
	}
	p := Position{Block: block.ID, Field: TranslationField}
	editor.SetCursor(p, false)
	p.Offset = len(cell.Text)
	editor.SetCursor(p, true)
}

func TestTranslationDefaultsAndCounts(t *testing.T) {
	source, _ := sampleScript(t, "lab")
	editor := translationEditor(source, "", "")
	from, to := editor.TranslationLanguages()
	if from != "zh" || to != "ja" || !slices.Equal(editor.Script.Languages, []string{"zh", "ja", "en"}) {
		t.Fatalf("language pair %s → %s, languages %v", from, to, editor.Script.Languages)
	}
	if translated, total := editor.TranslationProgress(); translated != 17 || total != 17 {
		t.Fatalf("Japanese progress = %d / %d", translated, total)
	}
	editor.SetTranslationLanguages("zh", "en")
	if translated, total := editor.TranslationProgress(); translated != 9 || total != 17 {
		t.Fatalf("English progress = %d / %d", translated, total)
	}
	row := translationRow(t, editor, Dialogue, "你怎么知道？海上什么都看不见。")
	cell, ok := row.Cell(TranslationField)
	if !ok || cell.Text != "" || !row.Untranslated || row.SpeakerName != "Tsukishima" {
		t.Fatalf("missing translation row = %+v, cell = %+v", row, cell)
	}

	editor = translationEditor("@defaultLang: zh\n: 原文", "", "")
	if _, got := editor.TranslationLanguages(); got != "" {
		t.Fatalf("single-language target = %q", got)
	}
	row = translationRow(t, editor, Narration, "原文")
	if _, exists := row.Cell(TranslationField); exists {
		t.Fatal("single-language document exposed a target before selection")
	}
	editor.SetTranslationLanguages("zh", "fr")
	if translated, total := editor.TranslationProgress(); translated != 0 || total != 1 {
		t.Fatalf("new-language progress = %d / %d", translated, total)
	}
}

func TestTranslationBeatWritesLocallyAndRestoresSource(t *testing.T) {
	const source = "\ufeff@defaultLang: zh\r\n" +
		"\t: 原文 .next\r\n\t   @ja: 既訳 \t\r\n\t   .wait(1)\n\r\n: 后"
	editor := translationEditor(source, "zh", "en")
	row := translationRow(t, editor, Narration, "原文")
	originalID := row.ID
	selectTranslation(t, editor, row)
	editor.Paste(" A line\r\nfrom elsewhere. ")
	wantText(t, editor, strings.Replace(source, "\t   .wait(1)", "\t   @en: A line from elsewhere.\r\n\t   .wait(1)", 1))
	if cursor, _ := editor.CursorBlock(); cursor.ID != originalID {
		t.Fatal("inserting a translation changed its beat's identity")
	}
	selectTranslation(t, editor, translationRow(t, editor, Narration, "原文"))
	key(editor, Delete)
	if !strings.Contains(editor.Text, "\t   @en: \r\n") {
		t.Fatalf("empty translation edited the source boundary prematurely: %q", editor.Text)
	}
	key(editor, Tab)
	wantText(t, editor, source)
	if !editor.Undo() || !strings.Contains(editor.Text, "@en: A line") || !editor.Redo() {
		t.Fatalf("removing a translation wasn't a single undoable edit: %q", editor.Text)
	}
	wantText(t, editor, source)

	editor.SetTranslationLanguages("zh", "ja")
	selectTranslation(t, editor, translationRow(t, editor, Narration, "原文"))
	editor.Type("修正", time.Time{})
	wantText(t, editor, strings.Replace(source, "@ja: 既訳", "@ja: 修正", 1))
}

func TestTranslationAddsDefaultLanguageAfterCommentsAndPreservesEOF(t *testing.T) {
	const source = "\ufeff// 导语\r\n// intro\r\n: 正文"
	editor := translationEditor(source, "zh", "en")
	row := translationRow(t, editor, Narration, "正文")
	selectTranslation(t, editor, row)
	editor.Type("Story", time.Time{})
	const want = "\ufeff// 导语\r\n// intro\r\n@defaultLang: zh\r\n: 正文\r\n  @en: Story"
	wantText(t, editor, want)
	if editor.Cursor.Block != row.ID || editor.Cursor.Offset != len("Story") {
		t.Fatalf("cursor moved off the original beat: %v", editor.Cursor)
	}
	editor.SetMode(Performance)
	if editor.Undo() {
		t.Fatal("translation edit undid in performance")
	}
	editor.SetMode(TranslationMode)
	if !editor.Undo() {
		t.Fatal("translation edit did not undo")
	}
	wantText(t, editor, source)
	if !editor.Redo() {
		t.Fatal("translation edit did not redo")
	}
	wantText(t, editor, want)
	selectTranslation(t, editor, translationRow(t, editor, Narration, "正文"))
	key(editor, Delete)
	editor.SetMode(Writing)
	wantText(t, editor, strings.TrimSuffix(want, "\r\n  @en: Story"))
}

func TestTranslationOptionAndSpeakerRoundTrip(t *testing.T) {
	const source = "@defaultLang: zh\n@speaker id: zh=主角  \n" +
		"#choice\n  * [默认] .next\n    : 分支\n  + [@zh: \"第二\"]\n    [@ja: \"  前  \"]\n    : 后"
	editor := translationEditor(source, "zh", "ja")
	selectTranslation(t, editor, translationRow(t, editor, SpeakerDeclaration, "主角"))
	editor.Paste("  Y|uki = main  ")
	withSpeaker := strings.Replace(source, "zh=主角  ", "zh=主角 | ja=Yuki = main  ", 1)
	wantText(t, editor, withSpeaker)
	selectTranslation(t, editor, translationRow(t, editor, Option, "默认"))
	editor.Type("He said \"test\"]", time.Time{})
	withOption := strings.Replace(withSpeaker, "* [默认] .next\n", "* [@zh: \"默认\"] .next\n    [@ja: \"He said \"test\"]\"]\n", 1)
	wantText(t, editor, withOption)
	option := translationRow(t, editor, Option, "默认")
	if got, _ := option.Cell(TranslationField); got.Text != "He said \"test\"]" {
		t.Fatalf("reopened option translation = %q", got.Text)
	}
	selectTranslation(t, editor, translationRow(t, editor, Option, "第二"))
	editor.Paste("  次  ")
	withSecondOption := strings.Replace(withOption, "  前  ", "次", 1)
	wantText(t, editor, withSecondOption)
	selectTranslation(t, editor, option)
	key(editor, Backspace)
	key(editor, Enter)
	withoutFirst := strings.Replace(withSecondOption, "    [@ja: \"He said \"test\"]\"]\n", "", 1)
	wantText(t, editor, withoutFirst)
	selectTranslation(t, editor, translationRow(t, editor, SpeakerDeclaration, "主角"))
	key(editor, Delete)
	wantText(t, editor, strings.Replace(withoutFirst, " | ja=Yuki = main", "", 1))
}

func TestTranslationPreservesTailCommentsAndDecorators(t *testing.T) {
	const source = "@defaultLang: zh\n@speaker id: zh=主角  // 声音\n" +
		": 前\n  @ja: 前訳 .wait(1)  // 标签\n#choice\n  * [默认] // 选项\n" +
		"    [@ja: \"前訳\"] // 译注\n    : 分支"
	editor := translationEditor(source, "zh", "ja")
	selectTranslation(t, editor, translationRow(t, editor, SpeakerDeclaration, "主角"))
	editor.Type("名前", time.Time{})
	text := strings.Replace(source, "zh=主角  ", "zh=主角 | ja=名前  ", 1)
	wantText(t, editor, text)
	selectTranslation(t, editor, translationRow(t, editor, Narration, "前"))
	editor.Type("後訳", time.Time{})
	text = strings.Replace(text, "@ja: 前訳 .wait", "@ja: 後訳 .wait", 1)
	wantText(t, editor, text)
	selectTranslation(t, editor, translationRow(t, editor, Narration, "前"))
	key(editor, Delete)
	key(editor, Tab)
	text = strings.Replace(text, "@ja: 後訳 .wait", ".wait", 1)
	wantText(t, editor, text)
	selectTranslation(t, editor, translationRow(t, editor, Option, "默认"))
	key(editor, Delete)
	key(editor, Tab)
	text = strings.Replace(text, "[@ja: \"前訳\"] //", "//", 1)
	wantText(t, editor, text)
}

func TestTranslationPreservesInlineChoiceBranches(t *testing.T) {
	const source = "@defaultLang: zh\n#choice\n  * [默认] -> Watch\n=== Watch ===\n  : 分支"
	editor := translationEditor(source, "zh", "ja")
	selectTranslation(t, editor, translationRow(t, editor, Option, "默认"))
	editor.Type("行く", time.Time{})
	const localized = "@defaultLang: zh\n#choice\n  * [@zh: \"默认\"] [@ja: \"行く\"] -> Watch\n=== Watch ===\n  : 分支"
	wantText(t, editor, localized)
	selectTranslation(t, editor, translationRow(t, editor, Option, "默认"))
	editor.Paste("] would terminate the inline label")
	wantText(t, editor, localized)
	selectTranslation(t, editor, translationRow(t, editor, Option, "默认"))
	editor.Handle(KeyInput{Key: Delete})
	editor.Handle(KeyInput{Key: Tab})
	wantText(t, editor, strings.Replace(localized, " [@ja: \"行く\"]", "", 1))
}

func TestTranslationMultilineCannotAbsorbOrEditAdjacentRows(t *testing.T) {
	const source = "@defaultLang: zh\n: '''\n  @en: protected text\n  #choice\n  '''\n  @ja: 原版\n" +
		": 次\n  @en: '''\n    Multi line\n  '''\n: 可写\n"
	editor := translationEditor(source, "zh", "en")
	last := translationRow(t, editor, Narration, "可写")
	editor.SetCursor(translationPosition(last), false)
	if !editor.NextUntranslated(false) || editor.Cursor.Block != editor.SourceLineID(1) ||
		editor.Cursor.Field != StopField {
		t.Fatalf("next untranslated did not find the read-only multiline beat: %v", editor.Cursor)
	}
	key(editor, Tab)
	if editor.Cursor.Block != last.ID || editor.Cursor.Field != TranslationField {
		t.Fatalf("Tab did not skip the read-only translation: %v", editor.Cursor)
	}
	for _, index := range []int{1, 6} {
		block, _ := editor.block(editor.SourceLineID(index))
		if !block.Multiline {
			t.Fatalf("source row %d was not marked multiline", index+1)
		}
		if _, editable := block.Cell(TranslationField); editable {
			t.Fatalf("source row %d exposed an editable field", index+1)
		}
		editor.SetCursor(Position{Block: block.ID, Field: StopField}, false)
		for _, k := range []Key{Delete, Backspace} {
			key(editor, k)
		}
		editor.Type("content", time.Time{})
	}
	wantText(t, editor, source)
	row := translationRow(t, editor, Narration, "可写")
	selectTranslation(t, editor, row)
	editor.Type("'''", time.Time{})
	wantText(t, editor, source)
	editor.Type("yes", time.Time{})
	wantText(t, editor, source+"  @en: yes\n")
}

func TestTranslationKeyboardNavigationAndTypingSpaces(t *testing.T) {
	const source = "@defaultLang: zh\n@speaker a: zh=甲\na: 一\n#.next\n: 二\n  @en: Done\n: 三"
	editor := translationEditor(source, "zh", "en")
	first := translationRow(t, editor, Dialogue, "一")
	last := translationRow(t, editor, Narration, "三")
	speaker := translationRow(t, editor, SpeakerDeclaration, "甲")
	editor.SetCursor(translationPosition(speaker), false)
	key(editor, Tab)
	if editor.Cursor.Block != first.ID {
		t.Fatalf("first Tab did not go from speaker to the first beat: %v", editor.Cursor)
	}
	for _, s := range []string{"two", " ", "words"} {
		editor.Type(s, time.Unix(1, 0))
	}
	if !strings.Contains(editor.Text, "@en: two words\n") {
		t.Fatalf("consecutive input lost the space: %q", editor.Text)
	}
	if !editor.NextUntranslated(false) || editor.Cursor.Block != last.ID || !editor.NextUntranslated(false) ||
		editor.Cursor.Block != speaker.ID || !editor.NextUntranslated(true) || editor.Cursor.Block != last.ID {
		t.Fatalf("missing-field navigation did not wrap both directions: %v", editor.Cursor)
	}
	editor.Handle(KeyInput{Key: Enter, Shift: true})
	second := translationRow(t, editor, Narration, "二")
	if editor.Cursor.Block != second.ID {
		t.Fatalf("Shift+Enter skipped the previous translated field: %v", editor.Cursor)
	}
	within := Position{Block: second.ID, Field: TranslationField, Offset: 2}
	editor.Handle(KeyInput{Key: Down, Vertical: &within})
	if editor.Cursor != within {
		t.Fatalf("visual navigation left the translated field: %v", editor.Cursor)
	}
	editor.Handle(KeyInput{Key: Up})
	if editor.Cursor.Block != first.ID {
		t.Fatalf("vertical navigation did not skip the read-only stop: %v", editor.Cursor)
	}
}

func TestTransfersKeepSeparateKindsAndProjection(t *testing.T) {
	const source = ": 正文\n-> Watch\n=> Watch\n-> return\n-> END  \n-> break\n"
	editor := NewEditor(source)
	for i, want := range []Kind{Jump, Call, Return, EndJump, Break} {
		line := editor.Script.Lines[i+1]
		if line.Kind != want || !line.IsTransfer() {
			t.Fatalf("source row %d kind = %v, want %v", i+2, line.Kind, want)
		}
	}
	for _, mode := range []Mode{Writing, Performance, TranslationMode} {
		editor.SetMode(mode)
		for i := 1; i <= 5; i++ {
			block, ok := editor.block(editor.SourceLineID(i))
			field := StopField
			if mode == Performance {
				field = RawField
			}
			cell, found := block.Cell(field)
			if !ok || !found || (mode == Performance) != cell.Editable {
				t.Fatalf("mode %d source row %d projection = %+v", mode, i+1, block)
			}
		}
	}
}
