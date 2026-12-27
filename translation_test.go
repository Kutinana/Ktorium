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
	if from != "" || to != "ja" || !slices.Equal(editor.Script.Languages, []string{"zh", "ja", "en"}) {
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

func TestTranslationUsesScarboroughParagraphLanguages(t *testing.T) {
	const lyrics = "Are you going to Scarborough Fair?"
	const dialogue = "「いつまでも一緒にいるよ」と誓った"
	source := loadSample(t, "scarborough")
	editor := translationEditor(source, "", "")
	if from, to := editor.TranslationLanguages(); from != "" || to != "en" {
		t.Fatalf("default source and target = %q, %q", from, to)
	}
	editor.SetTranslationLanguages("", "en")
	if translated, total := editor.TranslationProgress(); translated != 20 || total != 20 {
		t.Fatalf("English progress without the lyrics = %d / %d", translated, total)
	}
	lyricCount := 0
	for _, block := range editor.Blocks {
		if !block.Line.IsBeat() || block.Line.Section != "ScarboroughLyrics" {
			continue
		}
		lyricCount++
		if _, editable := block.Cell(TranslationField); editable || block.Untranslated ||
			!block.TargetIsOriginal || block.SourceLocale != "en" {
			t.Fatalf("English lyric has a translation to English: %+v", block)
		}
	}
	if lyricCount != 13 || editor.NextUntranslated(false) {
		t.Fatalf("counted %d lyric rows or found a missing English translation", lyricCount)
	}
	if row := translationRow(t, editor, Dialogue, dialogue); row.SourceLocale != "ja" || row.TargetIsOriginal {
		t.Fatalf("Japanese dialogue row = %+v", row)
	}
	editor.SetTranslationLanguages("", "zh")
	if translated, total := editor.TranslationProgress(); translated != 33 || total != 33 {
		t.Fatalf("Chinese progress with the lyrics = %d / %d", translated, total)
	}
	row := translationRow(t, editor, Narration, lyrics)
	if cell, ok := row.Cell(TranslationField); !ok || cell.Text != "你要去斯卡伯勒集市吗？" ||
		row.Untranslated || row.TargetIsOriginal {
		t.Fatalf("Chinese lyric translation row = %+v, cell = %+v", row, cell)
	}
}

func TestTranslationSkipsTargetOriginalBeats(t *testing.T) {
	const source = "@defaultLang: zh\n: 第一拍\n=== Lyrics ===\n  @defaultLang: EN\n  : In English\n: 最后一拍"
	editor := translationEditor(source, "", "en")
	first := translationRow(t, editor, Narration, "第一拍")
	last := translationRow(t, editor, Narration, "最后一拍")
	lyric := translationRow(t, editor, Narration, "In English")
	for _, nav := range []Key{Enter, Tab} {
		editor.SetCursor(translationPosition(first), false)
		key(editor, nav)
		if editor.Cursor.Block != last.ID || editor.Cursor.Field != TranslationField {
			t.Fatalf("%d did not skip the English original: %v", nav, editor.Cursor)
		}
	}
	editor.SetCursor(translationPosition(first), false)
	if !editor.NextUntranslated(false) || editor.Cursor.Block != last.ID ||
		!editor.NextUntranslated(true) || editor.Cursor.Block != first.ID {
		t.Fatalf("missing-field navigation did not skip the English original: %v", editor.Cursor)
	}
	editor.SetCursor(Position{Block: lyric.ID, Field: TranslationField}, false)
	editor.Type("English translation", time.Time{})
	editor.Paste("the same language")
	wantText(t, editor, source)
}

func TestTranslationExactSourceOrParagraphFallback(t *testing.T) {
	const source = "@defaultLang: ja\n: 日本語\n=== Lyrics ===\n  @defaultLang: en\n" +
		"  : English without Chinese\n  : English with Chinese\n    @zh: 中文"
	editor := translationEditor(source, "zh", "fr")
	for _, row := range []struct {
		text, locale string
		fallback     bool
	}{
		{"日本語", "ja", true},
		{"English without Chinese", "en", true},
		{"中文", "zh", false},
	} {
		block := translationRow(t, editor, Narration, row.text)
		if block.SourceLocale != row.locale || block.SourceFallback != row.fallback {
			t.Fatalf("Chinese source row = %+v, expected %q and fallback %t", block, row.locale, row.fallback)
		}
	}
	editor.SetTranslationLanguages("en", "fr")
	if block := translationRow(t, editor, Narration, "English with Chinese"); block.SourceFallback {
		t.Fatalf("English original showed a fallback badge after selecting English: %+v", block)
	}
}

func TestTranslationLocalizesPlainOptionWithParagraphLanguage(t *testing.T) {
	const source = "@defaultLang: ja\n=== Lyrics ===\n  @defaultLang: en\n  #choice\n  * [Keep singing]\n    : In English"
	editor := translationEditor(source, "ja", "zh")
	option := translationRow(t, editor, Option, "Keep singing")
	selectTranslation(t, editor, option)
	editor.Type("继续唱", time.Time{})
	want := strings.Replace(source, "* [Keep singing]", "* [@en: \"Keep singing\"]\n    [@zh: \"继续唱\"]", 1)
	wantText(t, editor, want)
	editor.SetTranslationLanguages("", "en")
	option = translationRow(t, editor, Option, "Keep singing")
	if _, ok := option.Cell(TranslationField); ok || !option.TargetIsOriginal {
		t.Fatalf("English original option exposed an English translation: %+v", option)
	}
}

func TestTranslationDoesNotInferLanguageOrWriteHeader(t *testing.T) {
	for _, tc := range []struct{ source, from, to, original, want string }{
		{": Original\n: 漢字 한글 かな", "", "zh", "Original", ": Original\n  @zh: New\n: 漢字 한글 かな"},
		{": 原文", "", "ZH", "原文", ": 原文\n  @zh: New"},
		{": 原文\n  @ja: 本文\n: 第二拍", "", "en", "第二拍", ": 原文\n  @ja: 本文\n: 第二拍\n  @en: New"},
		{": 中文\n=== Lyrics ===\n  @defaultLang: en\n  : Lyrics", "ja", "zh", "Lyrics",
			": 中文\n=== Lyrics ===\n  @defaultLang: en\n  : Lyrics\n    @zh: New"},
		{": Original", "und", "zh", "Original", ": Original\n  @zh: New"},
	} {
		editor := translationEditor(tc.source, tc.from, tc.to)
		selectTranslation(t, editor, translationRow(t, editor, Narration, tc.original))
		editor.Type("New", time.Time{})
		wantText(t, editor, tc.want)
		if editor.Script.Language != "" || editor.Script.HasDefaultLanguage {
			t.Fatalf("first translation assigned a file language to %q", tc.source)
		}
		if !editor.Undo() || editor.CanUndo() {
			t.Fatal("first translation did not create one undo step")
		}
		wantText(t, editor, tc.source)
		if !editor.Redo() {
			t.Fatal("first translation could not be redone")
		}
		wantText(t, editor, tc.want)
	}
}

func TestTranslationKeepsUnknownSourceSeparateFromFirstLocale(t *testing.T) {
	editor := translationEditor(": Good morning.\n  @zh-Hans: 早上好。", "", "")
	if from, to := editor.TranslationLanguages(); from != "" || to != "zh-Hans" {
		t.Fatalf("unexpected automatic translation pair %q → %q", from, to)
	}
	row := translationRow(t, editor, Narration, "Good morning.")
	if cell, ok := row.Cell(TranslationField); !ok || cell.Text != "早上好。" || row.SourceLocale != "" || row.TargetIsOriginal {
		t.Fatalf("untagged source was merged into the first language: %+v", row)
	}
}

func TestTranslationUsesFirstNonemptyVariantOfEmptyOriginal(t *testing.T) {
	const source = ":\n  @ja:\n  @en: Good morning.\n  @zh: 早上好。"
	e := translationEditor(source, "", "en")
	row := translationRow(t, e, Narration, "Good morning.")
	if row.SourceLocale != "en" || !row.TargetIsOriginal || row.Line.OriginalLocale != "" {
		t.Fatalf("wrong original for the empty beat: %+v", row)
	}
	if e.DeleteTranslationLanguage("en", 0) || !e.DeleteTranslationLanguage("zh", 0) {
		t.Fatal("language cleanup did not protect the effective original")
	}
	data, _ := e.ExportTranslationTable()
	table := readExportAsSpreadsheet(t, data)
	if table[1][4] != "" || table[1][slices.Index(table[0], "en")] != "Good morning." {
		t.Fatalf("source escaped its real language column: %q", table)
	}
	empty := translationEditor(":", "", "en")
	selectTranslation(t, empty, translationRow(t, empty, Narration, ""))
	typed(empty, "Abc")
	wantText(t, empty, ":\n  @en: Abc")
}

func TestTranslationKeepsUnknownOptionOriginal(t *testing.T) {
	for _, tc := range []struct{ before, after string }{
		{"  * [계속]\n    : Next", "  * [계속]\n    [@ko: \"Continue\"]\n    : Next"},
		{"  * [계속] -> End", "  * [계속] [@ko: \"Continue\"] -> End"},
		{"  *\n    [계속]\n    : Next", "  *\n    [계속]\n    [@ko: \"Continue\"]\n    : Next"},
	} {
		editor := translationEditor("#choice\n"+tc.before, "", "ko")
		selectTranslation(t, editor, translationRow(t, editor, Option, "계속"))
		editor.Paste("Continue")
		wantText(t, editor, "#choice\n"+tc.after)
		row := translationRow(t, editor, Option, "계속")
		if row.SourceLocale != "" || row.TargetIsOriginal {
			t.Fatalf("unexpected language: %+v", row)
		}
		selectTranslation(t, editor, row)
		key(editor, Delete)
		editor.SetMode(Writing)
		wantText(t, editor, "#choice\n"+tc.before)
	}
}

func TestTranslationPreservesLocalizedOnlyOptionSource(t *testing.T) {
	for _, marker := range []string{"  * [@en: Go]", "  *\n    [@en: Go]", "  * [@ja: \"\"] [@en: Go]"} {
		source := "#choice\n" + marker + "\n    : Next"
		e := NewEditor(source)
		gotoField(t, e, 1, OptionField, 0)
		if b, _ := e.CursorBlock(); b.SourceLocale != "en" || b.Line.OriginalLocale != "" {
			t.Fatalf("wrong option language: %+v", b)
		}
		typed(e, "Please ")
		wantText(t, e, strings.Replace(source, "Go", "Please Go", 1))
		if e.TranslationRemovalCount("en", 0) != 0 || e.DeleteTranslationLanguage("en", 0) {
			t.Fatal("removing a language could erase the only option label")
		}
		e.SetTranslationLanguages("", "en")
		e.SetMode(TranslationMode)
		row := translationRow(t, e, Option, "Please Go")
		if !row.TargetIsOriginal || row.SourceLocale != "en" {
			t.Fatalf("localized original became its own translation: %+v", row)
		}
		e.SetTranslationLanguages("", "fr")
		selectTranslation(t, e, translationRow(t, e, Option, "Please Go"))
		e.Paste("Aller")
		wantText(t, e, "#choice\n"+strings.Replace(marker, "Go", "Please Go", 1)+"\n    [@fr: \"Aller\"]\n    : Next")
	}
}

func TestTranslationNamesKeepTheirOwnLocaleAndReplaceOnlyPlaceholders(t *testing.T) {
	const source = "@speaker saki: en=Sakiko | zh=丰川 祥子\n@speaker a: und=a  // keep\n@speaker: und=Guide\nsaki: Hello."
	editor := translationEditor(source, "", "ja")
	if row := translationRow(t, editor, SpeakerDeclaration, "Sakiko"); row.SourceLocale != "en" {
		t.Fatalf("incorrect name locale: %+v", row)
	}
	selectTranslation(t, editor, translationRow(t, editor, SpeakerDeclaration, "a"))
	editor.Type("あ", time.Time{})
	editor.Type("い", time.Time{})
	want := strings.Replace(source, "und=a", "ja=あい", 1)
	wantText(t, editor, want)
	selectTranslation(t, editor, translationRow(t, editor, SpeakerDeclaration, "Guide"))
	editor.Paste("案内")
	wantText(t, editor, strings.Replace(want, "und=Guide", "und=Guide | ja=案内", 1))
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

func TestTranslationPreservesCommentsAndEOFWithoutAddingLanguage(t *testing.T) {
	const source = "\ufeff// 导语\r\n// intro\r\n: 正文"
	editor := translationEditor(source, "zh", "en")
	row := translationRow(t, editor, Narration, "正文")
	selectTranslation(t, editor, row)
	editor.Type("Story", time.Time{})
	const want = "\ufeff// 导语\r\n// intro\r\n: 正文\r\n  @en: Story"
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

func TestLegacyLocalesMatchWithoutRewritingSource(t *testing.T) {
	const source = "@defaultLang: zh_tw\n@speaker pilot: zh_tw=領航員 | en_us=Pilot\npilot: 原文。\n  @en_us: Translation.\n: 第二句。"
	editor := translationEditor(source, "zh-TW", "en-US")
	if !slices.Equal(editor.Script.Languages, []string{"zh-TW", "en-US"}) {
		t.Fatalf("script languages = %v", editor.Script.Languages)
	}
	row := translationRow(t, editor, Dialogue, "原文。")
	if cell, ok := row.Cell(TranslationField); !ok || cell.Text != "Translation." {
		t.Fatalf("existing translation was not found: %+v", cell)
	}
	if editor.ScriptSpeakers()[0].Names["en-US"] != "Pilot" || editor.Text != source {
		t.Fatalf("legacy declaration did not resolve or its source was changed: %s", editor.Text)
	}
	selectTranslation(t, editor, translationRow(t, editor, Narration, "第二句。"))
	editor.CommitText("Next line.", time.Now())
	if want := source + "\n  @en-US: Next line."; editor.Text != want {
		t.Fatalf("source = %q, want %q", editor.Text, want)
	}
}
