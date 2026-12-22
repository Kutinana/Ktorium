package ktory

import (
	"slices"
	"testing"
)

func TestSpeakerNamesFollowDeclarationsWithoutChangingSourceLanguage(t *testing.T) {
	const source = "@speaker saki: zh=丰川 祥子\n" +
		"@speaker guide: ja=案内人 | zh=向导 | en=Guide | zh-Hant=嚮導\n" +
		"@speaker pilot: und=pilot\n" +
		"saki: bla bla\nGuide: here\n  @en: Here\n" +
		"=== Harbor ===\n  @defaultLang: zh_tw\n  guide: welcome"
	e := NewEditor(source)
	if e.Script.Language != "" || e.Script.Lines[3].OriginalLocale != "" || e.Script.Lines[4].OriginalLocale != "" ||
		!slices.Equal(e.Script.Languages, []string{"zh", "ja", "en", "zh-Hant", "zh-TW"}) {
		t.Fatalf("speaker languages leaked into the original text: %+v", e.Script)
	}
	for _, mode := range []Mode{Writing, Performance} {
		e.SetMode(mode)
		for _, tc := range []struct {
			line             int
			id, name, actual string
		}{{3, "saki", "丰川 祥子", "zh"}, {4, "guide", "案内人", "ja"}, {8, "guide", "嚮導", "zh-Hant"}} {
			gotoField(t, e, tc.line, BodyField, 0)
			block, _ := e.CursorBlock()
			cell, ok := block.Cell(SpeakerField)
			if !ok || cell.Text != tc.name || block.SpeakerLocale != tc.actual || e.SpeakerDisplayName(tc.id) != tc.name || e.Text[cell.Start:cell.End] != block.Line.Speaker {
				t.Fatalf("mode %v, line %d: displayed %q, suggestion %q, source %q", mode, tc.line, cell.Text, e.SpeakerDisplayName(tc.id), block.Line.Speaker)
			}
		}
	}
	guide := e.Script.Speakers[1]
	if name, actual := guide.DisplayName("de", "en"); name != "Guide" || actual != "en" {
		t.Fatalf("file language did not precede declaration order: %q (%q)", name, actual)
	}
	if name, actual := e.Script.Speakers[2].DisplayName("", ""); name != "pilot" || actual != "" {
		t.Fatalf("a synthetic name acquired a language: %q (%q)", name, actual)
	}
	if e.Text != source || e.CanUndo() || e.Script.DisplayName("Guide") != "案内人" || e.Script.DisplayName("unlisted") != "unlisted" {
		t.Fatal("resolving an alias modified the script or an undeclared name")
	}
}

func TestLocalAliasOnlyNamesKeepWritablePrefixesSeparate(t *testing.T) {
	e := NewEditor("@speaker: en=Captain Ray | ja=レイ\n@speaker: und=Moon Light\nレイ: A\n: B")
	if len(e.Script.Speakers) != 2 || len(e.KnownSpeakers()) != 1 || e.KnownSpeakers()[0].ID != "レイ" ||
		e.SpeakerDisplayName("レイ") != "Captain Ray" || e.SpeakerDisplayName("Moon Light") != "Moon Light" {
		t.Fatalf("alias-only declarations = %+v, candidates = %+v", e.Script.Speakers, e.KnownSpeakers())
	}
	gotoField(t, e, 3, SpeakerField, 0)
	e.candidates("Captain", false)
	e.AcceptCandidate(0)
	if got := e.Script.Lines[3].Speaker; got != "レイ" {
		t.Fatalf("inserted display name instead of a writable prefix: %q", got)
	}
}

func TestProjectLanguageSurvivesReparsingUndoAndOverrides(t *testing.T) {
	const text = "actor: first\n=== Scene ===\n  @defaultLang: ja\n  actor: second"
	speakers := []Speaker{{ID: "actor", Names: map[string]string{"ja": "役者", "en": "Actor", "zh-Hant": "演員"}, NameLanguages: []string{"ja", "en", "zh-Hant"}}}
	e := NewEditor(text)
	if !e.SetProjectDefaults("zh_tw", speakers) || e.SetProjectDefaults("zh-TW", speakers) || e.CanUndo() || e.Text != text {
		t.Fatal("project changes should update the projection once without editing the source")
	}
	check := func(locale, name string, explicit bool) {
		t.Helper()
		display, _ := e.SpeakerDisplayNameFor("actor", locale)
		if e.Script.Language != locale || e.Script.HasDefaultLanguage != explicit ||
			e.Script.Lines[len(e.Script.Lines)-4].OriginalLocale != locale ||
			e.Script.Lines[len(e.Script.Lines)-1].OriginalLocale != "ja" ||
			display != name {
			t.Fatalf("want %q (%q), explicit %v, got %+v", name, locale, explicit, e.Script)
		}
	}
	check("zh-TW", "演員", false)
	e.SetStageBareTags(map[string]bool{"custom": true})
	check("zh-TW", "演員", false)
	if !e.ApplyScriptSettingsEdits(ScriptSettingsEdit{Text: "@defaultLang: en\n", BeforeLine: true}) {
		t.Fatal("adding a file override failed")
	}
	check("en", "Actor", true)
	e.SetProjectDefaults("ja", speakers)
	check("en", "Actor", true)
	if !e.Undo() || e.Text != text {
		t.Fatal("undo did not restore the source")
	}
	check("ja", "役者", false)
	e.SetProjectDefaults("", speakers)
	check("", "役者", false)
	speakers[0].NameLanguages[0], speakers[0].NameLanguages[1] = "en", "ja"
	if !e.SetProjectDefaults("", speakers) {
		t.Fatal("a change in shared declaration order did not invalidate the projection")
	}
	check("", "Actor", false)
	e.SetProjectDefaults("", nil)
	check("", "actor", false)
}

func TestSharedSpeakersAreAvailableWithoutSourceDeclarations(t *testing.T) {
	const text = "@defaultLang: zh\nyue: 风来了\n: 正文"
	e := NewEditor(text)
	if !e.SetSharedSpeakers([]Speaker{{ID: "yue", Names: map[string]string{"zh": "月岛", "en": "Tsukishima"}}}) {
		t.Fatal("the shared declaration did not change the projection")
	}
	if e.Text != text || len(e.Script.Speakers) != 0 || len(e.ScriptSpeakers()) != 0 || len(e.UndeclaredSpeakers()) != 0 || e.CanUndo() {
		t.Fatalf("shared speaker changed manuscript state: text %q, local speakers %+v, undeclared %+v", e.Text, e.Script.Speakers, e.UndeclaredSpeakers())
	}
	gotoField(t, e, 1, SpeakerField, 0)
	block, _ := e.CursorBlock()
	speaker, _ := block.Cell(SpeakerField)
	if speaker.Text != "月岛" || e.SpeakerDisplayName("yue") != "月岛" {
		t.Fatalf("projection and presentation did not use the shared name: %q and %q", speaker.Text, e.SpeakerDisplayName("yue"))
	}
	gotoField(t, e, 2, SpeakerField, 0)
	typed(e, "yuedao")
	if len(e.Candidates) != 1 || e.Candidates[0].ID != "yue" {
		t.Fatalf("shared candidate = %+v", e.Candidates)
	}
	typed(e, ":")
	wantText(t, e, "@defaultLang: zh\nyue: 风来了\nyue: 正文")
	e.SetSharedSpeakers(nil)
	if len(e.UndeclaredSpeakers()) != 1 || e.SpeakerDisplayName("yue") != "yue" {
		t.Fatalf("closing the project left shared speakers behind: %+v", e.KnownSpeakers())
	}
}

func TestSharedSpeakersPreserveLocalPrecedence(t *testing.T) {
	e := NewEditor("@speaker yue: zh=本地\nyue: 正文")
	shared := []Speaker{{ID: "yue", Names: map[string]string{"zh": "项目"}}}
	if !e.SetSharedSpeakers(shared) || e.SetSharedSpeakers(shared) {
		t.Fatal("setting an identical shared catalog repeatedly changed the projection")
	}
	if e.SpeakerDisplayName("yue") != "本地" || len(e.KnownSpeakers()) != 1 {
		t.Fatalf("shared declaration shadowed the local speaker: %+v", e.KnownSpeakers())
	}
	declarations := e.ScriptSpeakers()
	if len(declarations) != 1 || declarations[0].Count != 1 {
		t.Fatalf("the shared catalog suppressed a local usage: %+v", declarations)
	}
}

func TestSharedAliasDisplayAndDiagnostics(t *testing.T) {
	e := NewEditor("@defaultLang: en\n别名: Dialogue\n未声明: Another line")
	e.SetSharedSpeakers([]Speaker{{ID: "月岛", Names: map[string]string{"zh": "月岛", "en": "Tsukishima"}, Aliases: []string{"月岛", "别名", "Tsukishima"}}})
	gotoField(t, e, 1, SpeakerField, 0)
	block, _ := e.CursorBlock()
	speaker, _ := block.Cell(SpeakerField)
	if speaker.Text != "Tsukishima" || e.SpeakerDisplayName("别名") != "Tsukishima" {
		t.Fatalf("an alias should use its shared declaration's localized label: %q and %q", speaker.Text, e.SpeakerDisplayName("别名"))
	}
	if missing := e.UndeclaredSpeakers(); len(missing) != 1 || missing[0].Name != "未声明" {
		t.Fatalf("only the declared shared alias should be recognized: %+v", missing)
	}
}
