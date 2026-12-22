package project

import (
	"slices"
	"strings"
	"testing"

	ktory "ktorium"
)

func sourceSymbols(path, text string) FileSymbols {
	return CollectSymbols(path, ktory.NewEditor(text))
}

func TestFileSymbolEqualityIgnoresDialogueEdits(t *testing.T) {
	const declaration = "@speaker yue: zh=月岛\n=== Finale ===\n"
	original := sourceSymbols("chapter.ktr", declaration+"  yue: 原文")
	updated := sourceSymbols("chapter.ktr", declaration+"  yue: 编辑后的正文")
	if !original.Equal(updated) {
		t.Fatal("ordinary dialogue edits invalidated project symbols")
	}
	for _, changed := range []FileSymbols{
		sourceSymbols("renamed.ktr", declaration+"  yue: 原文"),
		sourceSymbols("chapter.ktr", "\n"+declaration+"  yue: 原文"),
		sourceSymbols("chapter.ktr", strings.Replace(declaration, "月岛", "月島", 1)+"  yue: 原文"),
	} {
		if original.Equal(changed) {
			t.Fatal("a changed declaration or source location reused stale symbols")
		}
	}
}

func TestFileSymbolsKeepOnlyDeclaredLanguageDefaults(t *testing.T) {
	const header = "@defaultLang: zh_TW\n@primaryLang: en\n@secondaryLang: off\n"
	const body = "=== Scene ===\n  @defaultLang: ja\n  : Hello"
	file := sourceSymbols("chapter.ktr", header+body)
	if file.DefaultLanguage != "zh-TW" || file.PrimaryLanguage != "en" || file.SecondaryLanguage != "off" {
		t.Fatalf("section overrides leaked into file settings: %+v", file)
	}
	for _, value := range []string{"zh_TW", "en", "off"} {
		if file.Equal(sourceSymbols("chapter.ktr", strings.Replace(header, value, "fr", 1)+body)) {
			t.Errorf("changing %q did not invalidate project defaults", value)
		}
	}
	e := ktory.NewEditor(body)
	e.SetProjectDefaults("en", nil)
	if got := CollectSymbols("chapter.ktr", e); got.DefaultLanguage != "" || !got.Equal(sourceSymbols("chapter.ktr", body)) {
		t.Fatalf("inherited language became a local declaration: %+v", got)
	}
}

func TestProjectSectionResolutionUsesCurrentSource(t *testing.T) {
	const opening, later, other = "opening.ktr", "chapters/later.ktr", "chapters/other.ktr"
	symbols := NewSymbols([]FileSymbols{
		sourceSymbols(opening, "-> Finale\n=== Echo ===\n  : opening"),
		sourceSymbols(later, "=== OldTitle ===\n  : saved"),
		sourceSymbols(other, "=== Echo ===\n  : other\n=== Touch ===\n  : other\n=== ı ===\n  : dotless"),
		sourceSymbols(later, "=== Finale ===\n  : unsaved\n=== Echo ===\n  : later\n=== Touch ===\n  : later\n=== invalid space ===\n=== root ==="),
	})
	for _, tt := range []struct {
		name string
		loc  Location
		want Resolution
	}{
		{"FINALE", Location{later, 0}, Resolved},
		{"echo", Location{opening, 1}, Resolved},
		{"Touch", Location{}, Ambiguous},
		{"OldTitle", Location{}, Missing},
		{"invalid space", Location{}, Missing},
		{"root", Location{}, Missing},
		{"I", Location{}, Missing},
		{"ı", Location{other, 4}, Resolved},
	} {
		t.Run(tt.name, func(t *testing.T) {
			loc, resolution := symbols.ResolveSection(opening, tt.name)
			if resolution != tt.want || loc != tt.loc {
				t.Fatalf("section %q resolved to %+v with status %v, want %+v with status %v", tt.name, loc, resolution, tt.loc, tt.want)
			}
		})
	}
}

func TestSharedSpeakerAliasesAndModifiers(t *testing.T) {
	const source = "\ufeff@defaultLang: zh\r\nyue: 原文"
	const declaration = "@speaker yue: zh=月岛 | en=Tsukishima\r\n    .portrait(yue, right)"
	symbols := NewSymbols([]FileSymbols{
		sourceSymbols("chapter.ktr", source),
		sourceSymbols("characters.ktr", "=== Intro ===\r\n  "+declaration),
		sourceSymbols("alias-only.ktr", "@speaker: en=Guide"),
		sourceSymbols("another.ktr", "@speaker invalid: zh=坏\n  : not a decorator"),
	})
	for _, alias := range []string{"yue", "月岛", "Tsukishima"} {
		speaker, result := symbols.ResolveSpeaker("chapter.ktr", alias)
		if result != Resolved || speaker.Location != (Location{"characters.ktr", 1}) || speaker.Speaker.ID != "yue" {
			t.Fatalf("alias %q resolved to %+v with status %v", alias, speaker, result)
		}
	}
	for _, alias := range []string{"Yue", "invalid"} {
		if _, resolution := symbols.ResolveSpeaker("chapter.ktr", alias); resolution != Missing {
			t.Fatalf("alias %q unexpectedly resolved with status %v", alias, resolution)
		}
	}
	if speaker, result := symbols.ResolveSpeaker("chapter.ktr", "Guide"); result != Resolved || speaker.Path != "alias-only.ktr" {
		t.Fatalf("alias-only speaker = %+v with status %v", speaker, result)
	}
	shared := symbols.SharedSpeakers("chapter.ktr")
	if len(shared) != 2 || shared[0].ID != "Guide" || shared[1].ID != "yue" || shared[1].Names["en"] != "Tsukishima" {
		t.Fatalf("shared speakers = %+v", shared)
	}
	shared[1].Names["en"] = "modified"
	shared[1].Aliases[0] = "mutated"
	order := slices.Clone(shared[1].NameLanguages)
	shared[1].NameLanguages[0] = "modified"
	if again := symbols.SharedSpeakers("chapter.ktr"); again[1].Names["en"] != "Tsukishima" || again[1].Aliases[0] != "yue" ||
		!slices.Equal(again[1].NameLanguages, order) {
		t.Fatalf("an editor's presentation data mutated the project index: %+v", again)
	}
	declarations := symbols.SharedSpeakerDeclarations("chapter.ktr")
	if len(declarations) != 2 || declarations[0].Path != "alias-only.ktr" || declarations[0].Speaker.ID != "" || declarations[1].Speaker.ID != "yue" {
		t.Fatalf("shared list did not preserve the original declarations: %+v", declarations)
	}
	sections, sources := symbols.CoreContext(".", "chapter.ktr")
	if !slices.Equal(sections, []ExternalSection{{Name: "Intro", Path: "characters.ktr", Line: 1}}) {
		t.Fatalf("unexpected external sections: %+v", sections)
	}
	if len(sources) != 3 || sources[2] != (SharedSpeakerSource{Source: declaration, Path: "characters.ktr", Line: 2}) {
		t.Fatalf("preview context dropped a declaration, location or default modifier: %+v", sources)
	}
}

func TestAliasOnlySharedSpeakerWithoutWritablePrefix(t *testing.T) {
	symbols := NewSymbols([]FileSymbols{sourceSymbols("speakers.ktr", "@speaker: en=Captain Ray | zh=雷 船长")})
	if _, resolution := symbols.ResolveSpeaker("chapter.ktr", "Captain Ray"); resolution != Resolved {
		t.Fatalf("valid alias-only speaker resolved as %v", resolution)
	}
	shared := symbols.SharedSpeakers("chapter.ktr")
	if len(shared) != 1 || shared[0].ID != "" {
		t.Fatalf("a multiword speaker was presented as an editable prefix: %+v", shared)
	}
	e := ktory.NewEditor("@defaultLang: zh\nCaptain Ray: 正文")
	e.SetSharedSpeakers(shared)
	if len(e.UndeclaredSpeakers()) != 0 || len(e.KnownSpeakers()) != 0 || e.SpeakerDisplayName("Captain Ray") != "雷 船长" {
		t.Fatalf("valid aliases should resolve without an invalid candidate: undeclared %+v, candidates %+v, name %q", e.UndeclaredSpeakers(), e.KnownSpeakers(), e.SpeakerDisplayName("Captain Ray"))
	}
}

func TestSharedSpeakerCollisionsKeepLocalDeclaration(t *testing.T) {
	const active = "@speaker local: zh=共同\nlocal: 文本"
	symbols := NewSymbols([]FileSymbols{
		sourceSymbols("chapter.ktr", active),
		sourceSymbols("actors.ktr", "@speaker actor: zh=共同 | zh=另一个名字\n@speaker guide: en=Guide"),
		sourceSymbols("other.ktr", "@speaker duplicate: en=Guide\n@speaker free: zh=自由"),
	})
	local, resolution := symbols.ResolveSpeaker("chapter.ktr", "共同")
	if resolution != Resolved || local.Speaker.ID != "local" {
		t.Fatalf("local declaration lost precedence: %+v with status %v", local, resolution)
	}
	for _, alias := range []string{"actor", "guide", "duplicate"} {
		if _, resolution := symbols.ResolveSpeaker("chapter.ktr", alias); resolution != Ambiguous {
			t.Fatalf("alias %q resolved with status %v despite a collision", alias, resolution)
		}
	}
	var ids []string
	for _, entry := range symbols.SharedSpeakers("chapter.ktr") {
		ids = append(ids, entry.ID)
	}
	if !slices.Equal(ids, []string{"free"}) {
		t.Fatalf("shared IDs = %v", ids)
	}
	_, candidates := symbols.CoreContext(".", "chapter.ktr")
	if len(candidates) != 4 || candidates[1].Path != "actors.ktr" || candidates[2].Path != "other.ktr" {
		t.Fatalf("Core needs both sides of the speaker collision: %+v", candidates)
	}
}
