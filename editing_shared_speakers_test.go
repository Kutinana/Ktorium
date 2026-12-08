package ktory

import "testing"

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
