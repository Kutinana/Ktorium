package ktory

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func checkSpeakerEdit(t *testing.T, e *Editor, before, want string) {
	t.Helper()
	if e.Text != want {
		t.Fatalf("source = %q, want %q", e.Text, want)
	}
	if !e.Undo() || e.Text != before || e.CanUndo() {
		t.Fatalf("one undo should restore %q, got %q with CanUndo=%v", before, e.Text, e.CanUndo())
	}
	if !e.Redo() || e.Text != want || e.CanRedo() {
		t.Fatalf("one redo should restore %q, got %q with CanRedo=%v", want, e.Text, e.CanRedo())
	}
}

func TestScriptSpeakerRenameUsesOnlyIdentifierPrefixes(t *testing.T) {
	before := "\ufeff@DEFAULTLANG = en\r\n" +
		"@speaker old： en='Alias' | ja=\"Alias JA\"   // old\r\n" +
		"  .unrecognized(old)\r\n\r\n" +
		"old: old .unknown(old)\r\nAlias: old\r\nAlias JA: keep\r\n" +
		"#choice\r\n  * [Keep old]\r\n    old： old\r\n    ? {who == old} old : old\r\n" +
		"// old: old\r\n@en: old"
	e := NewEditor(before)
	item := e.ScriptSpeakers()[0]
	if item.Count != 5 || item.IDCount != 3 || item.FirstLine != 4 {
		t.Fatalf("usage = %+v", item)
	}
	for value, want := range map[string]error{"bad name": ErrSpeakerID, "bad!": ErrSpeakerID, "角色": ErrSpeakerID, "_-1": nil} {
		if got := e.ValidateSpeakerID(item.Key, value); !errors.Is(got, want) {
			t.Errorf("validate %q = %v, want %v", value, got, want)
		}
	}
	if err := e.RenameScriptSpeaker(item.Key, "replacement"); err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer("@speaker old", "@speaker replacement", "\nold:", "\nreplacement:",
		"    old：", "    replacement：", "} old :", "} replacement :").Replace(before)
	checkSpeakerEdit(t, e, before, want)
}

func TestScriptSpeakerDisplayNameEdits(t *testing.T) {
	const original = "@speaker alice:  en='Old'  | ja=\"old JP\" | zh=Plain  \t// note\r\nAlice: text\r\n"
	tests := []struct{ locale, name, want string }{
		{"EN", "New", strings.Replace(original, "'Old'", "'New'", 1)},
		{"ja", `A"B`, strings.Replace(original, `"old JP"`, `"A\"B"`, 1)},
		{"en", "A\"B", strings.Replace(original, "'Old'", "'A\\\"B'", 1)},
		{"zh", "New", strings.Replace(original, "zh=Plain", "zh=New", 1)},
		{"de", "Deutsch", strings.Replace(original, "zh=Plain", "zh=Plain | de=Deutsch", 1)},
		{"ja", "", "@speaker alice:  en='Old'  | zh=Plain  \t// note\r\nAlice: text\r\n"},
	}
	for _, test := range tests {
		t.Run(test.locale+"/"+test.name, func(t *testing.T) {
			e := NewEditor(original)
			key := e.ScriptSpeakers()[0].Key
			if err := e.SetScriptSpeakerName(key, test.locale, test.name); err != nil {
				t.Fatal(err)
			}
			checkSpeakerEdit(t, e, original, test.want)
			if got := e.ScriptSpeakers()[0].Names[strings.ToLower(test.locale)]; got != test.name {
				t.Errorf("display name = %q, want %q", got, test.name)
			}
		})
	}

	before := "@speaker alice: en=Alice // note\r\n"
	e := NewEditor(before)
	if err := e.SetScriptSpeakerName(e.ScriptSpeakers()[0].Key, "en", ""); err != nil {
		t.Fatal(err)
	}
	checkSpeakerEdit(t, e, before, "@speaker alice: und=alice // note\r\n")
	if len(e.ScriptSpeakers()[0].Names) != 0 || slices.Contains(e.Script.Languages, "und") {
		t.Fatalf("fallback appeared in displayed locales: %v, %v", e.ScriptSpeakers()[0].Names, e.Script.Languages)
	}

	e = NewEditor("@speaker quoted: und=quoted\n")
	if err := e.SetScriptSpeakerName(e.ScriptSpeakers()[0].Key, "en", "A\"B"); err != nil {
		t.Fatal(err)
	}
	if e.Text != "@speaker quoted: en='A\"B'\n" {
		t.Errorf("a new literal should preserve the quote for Core: %q", e.Text)
	}
	if err := e.SetScriptSpeakerName(e.ScriptSpeakers()[0].Key, "en", "A|B"); !errors.Is(err, ErrSpeakerName) {
		t.Errorf("a pipe is outside the speaker name grammar: %v", err)
	}
}

func TestScriptSpeakerRejectsDuplicateIdentifiersAndLocksErrors(t *testing.T) {
	before := "@speaker first: en='First'\n@speaker second: en='Two'\n@speaker broken: malformed // keep\n  .voice(soft)\n"
	e := NewEditor(before)
	items := e.ScriptSpeakers()
	for _, id := range []string{"second", "Two"} {
		if err := e.RenameScriptSpeaker(items[0].Key, id); !errors.Is(err, ErrSpeakerDuplicate) {
			t.Errorf("rename to %q = %v", id, err)
		}
	}
	if items[2].Problem == nil || items[2].ErrorLine != 2 {
		t.Fatalf("bad declaration should have a diagnostic: %+v", items[2])
	}
	if err := e.SetScriptSpeakerName(items[2].Key, "en", "Corrected"); !errors.Is(err, ErrSpeakerReadOnly) {
		t.Errorf("editing a bad declaration = %v", err)
	}
	if e.Text != before || e.CanUndo() {
		t.Fatal("invalid edits mutated source or history")
	}

	e.SetMode(ScriptMode)
	e.SetCursor(Position{Block: items[2].Key, Field: RawField, Offset: len("@speaker broken: ")}, false)
	e.SetCursor(Position{Block: items[2].Key, Field: RawField, Offset: len("@speaker broken: malformed")}, true)
	e.Paste("en=Corrected")
	item := e.ScriptSpeakers()[2]
	if item.Problem != nil || item.Names["en"] != "Corrected" {
		t.Fatalf("setting did not follow paper edit: %+v", item)
	}
}

func TestScriptSpeakerPortraitEdits(t *testing.T) {
	tests := []struct {
		name, before, id, side, want string
	}{
		{"new line", "@speaker id: en=Name\r\n\r\nid: text", "standing", "left",
			"@speaker id: en=Name\r\n  .portrait(standing, left)\r\n\r\nid: text"},
		{"append", "@speaker id: en=Name\n  .voice(soft)  // protect\n", "standing", "center",
			"@speaker id: en=Name\n  .voice(soft) .portrait(standing, center)  // protect\n"},
		{"named", "@speaker id: en=Name\n  .portrait(id : 'old', x = 1, side=\"left\", scale = 20).unknown(y)  // protect\n", "new", "right",
			"@speaker id: en=Name\n  .portrait(id : 'new', x = 1, side=\"right\", scale = 20).unknown(y)  // protect\n"},
		{"positional", "@speaker id: en=Name\n  .portrait(old,left, 10, 0, 100)\n", "new", "center",
			"@speaker id: en=Name\n  .portrait(new,center, 10, 0, 100)\n"},
		{"clear", "@speaker id: en=Name\n  .portrait(old, left)\n  .voice(soft)\n", "", "",
			"@speaker id: en=Name\n  .voice(soft)\n"},
		{"clear with comment", "@speaker id: en=Name\n  .portrait(old, left) // note\n  .voice(soft)\n", "", "",
			"@speaker id: en=Name\n  // note\n  .voice(soft)\n"},
		{"clear mixed line", "@speaker id: en=Name\n  .voice(soft) .portrait(old, left) .unknown(B) // note\n", "", "",
			"@speaker id: en=Name\n  .voice(soft) .unknown(B) // note\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			e := NewEditor(test.before)
			key := e.ScriptSpeakers()[0].Key
			if err := e.SetScriptSpeakerPortrait(key, test.id, test.side); err != nil {
				t.Fatal(err)
			}
			checkSpeakerEdit(t, e, test.before, test.want)
			if item := e.ScriptSpeakers()[0]; item.PortraitID != test.id || test.id != "" && item.PortraitSide != test.side {
				t.Fatalf("portrait projection = %q %q", item.PortraitID, item.PortraitSide)
			}
		})
	}
}

func TestScriptSpeakerOtherModifiers(t *testing.T) {
	before := "@speaker id: en=\"Name\" // keep\r\n" +
		"\t.voice('soft') .portrait(old, left).unknown(x, y)  // note\r\n  // gap\r\nid: text\r\n"
	e := NewEditor(before)
	item := e.ScriptSpeakers()[0]
	if item.Modifiers != ".voice('soft') .unknown(x, y)" {
		t.Fatalf("modifiers = %q", item.Modifiers)
	}
	if err := e.SetScriptSpeakerModifiers(item.Key, ".voice('unfinished)"); !errors.Is(err, ErrSpeakerModifiers) {
		t.Fatalf("invalid modifiers = %v", err)
	}
	if e.Text != before || e.CanUndo() {
		t.Fatal("invalid modifiers changed history")
	}
	if err := e.SetScriptSpeakerModifiers(item.Key, ".voice('bright') .unknown(x, y)\n.group(together)"); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(before, ".voice('soft')", ".voice('bright')", 1)
	want = strings.Replace(want, "  // gap", "\t.group(together)\r\n  // gap", 1)
	checkSpeakerEdit(t, e, before, want)
	if got := e.ScriptSpeakers()[0].Group; got != "together" {
		t.Fatalf("group = %q", got)
	}
}

func TestScriptSpeakerCreationLocations(t *testing.T) {
	tests := []struct{ name, before, want string }{
		{"empty", "", "@speaker speaker: und=speaker"},
		{"header", "\ufeff@DEFAULTLANG = en\r\n@tagCheck: off\r\n\r\n: body",
			"\ufeff@DEFAULTLANG = en\r\n@tagCheck: off\r\n\r\n@speaker speaker: und=speaker\r\n\r\n: body"},
		{"speaker", "@speaker speaker: en=Name\n  .voice(soft)\n\n: body",
			"@speaker speaker: en=Name\n  .voice(soft)\n\n@speaker speaker2: und=speaker2\n\n: body"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			e := NewEditor(test.before)
			key := e.NewSpeaker()
			items := e.ScriptSpeakers()
			last := items[len(items)-1]
			if last.Key != key || last.Problem != nil || len(last.Names) != 0 {
				t.Fatalf("new selection = %d, declaration = %+v", key, last)
			}
			checkSpeakerEdit(t, e, test.before, test.want)
		})
	}
}

func TestScriptSpeakerDeclareUsedNamesTogether(t *testing.T) {
	before := "@defaultLang: zh\n@speaker boming: en=Existing\n\n薄明: hello\nカナ: hello\n薄明：hello\nAlice: hello\n"
	e := NewEditor(before)
	undeclared := e.UndeclaredSpeakers()
	wantUses := []SpeakerUse{{"薄明", 2, 3}, {"カナ", 1, 4}, {"Alice", 1, 6}}
	if !slices.Equal(undeclared, wantUses) {
		t.Fatalf("undeclared = %+v, want %+v", undeclared, wantUses)
	}
	additions := make([]SpeakerAddition, 0, len(undeclared))
	var reserved []string
	for _, use := range undeclared {
		id := e.SpeakerIDSuggestion(use.Name, reserved)
		reserved = append(reserved, id)
		additions = append(additions, SpeakerAddition{id, "zh", use.Name})
	}
	if want := []string{"boming2", "kana", "alice"}; !slices.Equal(reserved, want) {
		t.Fatalf("suggestions = %q, want %q", reserved, want)
	}
	if err := e.DeclareSpeakers(additions); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(before, "\n\n薄明", "\n\n@speaker boming2: zh=薄明\n@speaker kana: zh=カナ\n@speaker alice: zh=Alice\n\n薄明", 1)
	checkSpeakerEdit(t, e, before, want)
	if uses := e.UndeclaredSpeakers(); len(uses) != 0 {
		t.Fatalf("existing lines did not bind to new declarations: %+v", uses)
	}
}

func TestScriptSpeakerDeleteWithAndWithoutReassignment(t *testing.T) {
	before := "@speaker old: en=Alias // keep\n  .voice(quiet)\n\n@speaker next: en=Next\nold: old\nAlias：Alias .foo(Alias)\n"
	for _, reassign := range []string{"", "next"} {
		t.Run(reassign, func(t *testing.T) {
			e := NewEditor(before)
			if err := e.DeleteScriptSpeaker(e.ScriptSpeakers()[0].Key, reassign); err != nil {
				t.Fatal(err)
			}
			want := "// keep\n\n@speaker next: en=Next\nold: old\nAlias：Alias .foo(Alias)\n"
			if reassign != "" {
				want = strings.NewReplacer("\nold:", "\nnext:", "\nAlias：", "\nnext：").Replace(want)
			}
			checkSpeakerEdit(t, e, before, want)
		})
	}
}

func TestScriptSpeakerReassignmentToDisplayNameOnlyDeclaration(t *testing.T) {
	const source = "@speaker old: en=Original\n@speaker: en=New Name\nold: test"
	e := NewEditor(source)
	declarations := e.ScriptSpeakers()
	if declarations[1].ID != "" || declarations[1].Reference != "New Name" {
		t.Fatalf("display-name-only speaker cannot be addressed: %+v", declarations[1])
	}
	if err := e.DeleteScriptSpeaker(declarations[0].Key, "New Name"); err != nil {
		t.Fatal(err)
	}
	if uses := e.UndeclaredSpeakers(); len(uses) != 0 {
		t.Fatalf("reassigned lines missed alias: %+v", uses)
	}
	checkSpeakerEdit(t, e, source, "@speaker: en=New Name\nNew Name: test")
}

func TestRemovingOptionalSpeakerIDRenamesOnlyItsDialoguePrefixes(t *testing.T) {
	const before = "@speaker pilot: zh=领航员 | en=Pilot\r\n  .voice(pilot)\r\n\r\npilot: pilot\r\nPilot: 保留\r\n? {active} pilot : 继续"
	const after = "@speaker: zh=领航员 | en=Pilot\r\n  .voice(pilot)\r\n\r\n领航员: pilot\r\nPilot: 保留\r\n? {active} 领航员 : 继续"
	e := NewEditor(before)
	key := e.ScriptSpeakers()[0].Key
	if err := e.RenameScriptSpeaker(key, ""); err != nil {
		t.Fatal(err)
	}
	checkSpeakerEdit(t, e, before, after)
	if speaker := e.ScriptSpeakers()[0]; speaker.ID != "" || speaker.Reference != "领航员" || speaker.Count != 3 {
		t.Fatalf("id-less speaker lost a reference: %+v", speaker)
	}
	e = NewEditor("@speaker pilot: und=pilot")
	if err := e.RenameScriptSpeaker(e.ScriptSpeakers()[0].Key, ""); !errors.Is(err, ErrSpeakerNameRequired) || e.CanUndo() {
		t.Fatalf("a declaration with no real display name was changed: %v", err)
	}
}

func TestChangingSpeakerLanguageEditsOnlyTheSourceKey(t *testing.T) {
	const before = "@speaker pilot：  zh = '领航员'  | en=Pilot  // 船员\r\n  .voice(soft)\r\n\r\n领航员：你好"
	const after = "@speaker pilot：  zh-CN = '领航员'  | en=Pilot  // 船员\r\n  .voice(soft)\r\n\r\n领航员：你好"
	e := NewEditor(before)
	key := e.ScriptSpeakers()[0].Key
	if err := e.RenameScriptSpeakerLanguage(key, "zh", "EN"); !errors.Is(err, ErrSpeakerLocaleExists) || e.CanUndo() {
		t.Fatalf("changing to an occupied language should be rejected: %v", err)
	}
	if err := e.RenameScriptSpeakerLanguage(key, "zh", "zh_cn"); err != nil {
		t.Fatal(err)
	}
	checkSpeakerEdit(t, e, before, after)
	if names := e.ScriptSpeakers()[0].Names; names["zh-CN"] != "领航员" || names["zh"] != "" {
		t.Fatalf("the display name did not move: %v", names)
	}
}

func TestRenameSpeakerUpdatesStageIDsInSingleEdit(t *testing.T) {
	const before = `@speaker old: zh=祥子
  .portrait(old, left)
#.portraitEnter("old", id=old, animation=memory(speaker=old))
old: hello
#.portraitExit(speaker=old).portraitExit()`
	e := NewEditor(before)
	if err := e.RenameScriptSpeaker(e.ScriptSpeakers()[0].Key, "saki"); err != nil {
		t.Fatal(err)
	}
	const want = `@speaker saki: zh=祥子
  .portrait(old, left)
#.portraitEnter("saki", id=old, animation=memory(speaker=old))
saki: hello
#.portraitExit(speaker=saki).portraitExit()`
	checkSpeakerEdit(t, e, before, want)
}
