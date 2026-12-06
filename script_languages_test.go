package ktory

import (
	"testing"
	"time"
)

func TestDeleteTranslationLanguagePreservesOtherSource(t *testing.T) {
	const source = "@defaultLang: zh\r\n@speaker guide: zh='Alias'  | en=\"Guide\" | ja='Other' // note\r\n" +
		"@speaker announcer: en='Announcer'  // keep\r\n  .voice(soft)\r\n" +
		"\r\n: original\r\n  @en: translation .unused(x=2) // note\r\n  @ja: other\r\n" +
		"#choice\r\n  * [@zh: 'Yes'] [@en: 'Continue'] [@ja: 'Other'] // labels\r\n    [@en: 'Another'] // standalone\r\n" +
		"    guide: nested\r\n      @en: '''\r\n      content\r\n      ''' // keep last\r\n" +
		"=== English ===\r\n  @defaultLang: en\r\n  : poem\r\n    @en: original verse\r\n"
	const want = "@defaultLang: zh\r\n@speaker guide: zh='Alias'  | ja='Other' // note\r\n" +
		"@speaker announcer: und=announcer  // keep\r\n  .voice(soft)\r\n" +
		"\r\n: original\r\n  .unused(x=2) // note\r\n  @ja: other\r\n" +
		"#choice\r\n  * [@zh: 'Yes'] [@ja: 'Other'] // labels\r\n    // standalone\r\n" +
		"    guide: nested\r\n      // keep last\r\n" +
		"=== English ===\r\n  @defaultLang: en\r\n  : poem\r\n    @en: original verse\r\n"
	e := NewEditor(source)
	if got := e.TranslationRemovalCount("en", 0); got != 6 {
		t.Fatalf("removal count = %d, want 6", got)
	}
	if !e.DeleteTranslationLanguage("en", 0) {
		t.Fatal("translation removal returned false")
	}
	wantText(t, e, want)
	if !e.Undo() || e.CanUndo() {
		t.Fatal("translation removal did not create exactly one undo entry")
	}
	wantText(t, e, source)
}

func TestScriptSettingsEditPreservesEmptyDraftPlacement(t *testing.T) {
	e := NewEditor("")
	if !e.ApplyScriptSettingsEdits(ScriptSettingsEdit{Text: "@defaultLang: en", BeforeLine: true}) {
		t.Fatal("could not write a header to an empty script")
	}
	if draft, ok := e.CursorBlock(); !ok || !draft.Draft {
		t.Fatalf("blank writing field lost its draft after inserting metadata: %+v", draft)
	}
	e.SetCursor(Position{Block: e.Cursor.Block, Field: BodyField}, false)
	e.Type("New beat", time.Time{})
	wantText(t, e, "@defaultLang: en\n: New beat")
}
