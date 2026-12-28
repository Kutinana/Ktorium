package ktory

import (
	"slices"
	"strings"
	"testing"
)

func TestChineseMigrationEditsOnlyExplicitKeys(t *testing.T) {
	const source = "\ufeff@defaultLang \t= ZH // zh\r\n@primaryLang:zh\r\n@secondaryLang: off\r\n" +
		"@speaker zh: en=\"zh\" | Zh = '名字' // zh=note\r\n" +
		"zh: literal @zh: .voice(zh)\r\n  @zh：中文 // @zh: comment\r\n" +
		"  @zh_TW: 台灣\r\n#choice\r\n  * [yes][@zh: 好] -> x\r\n  * [no]\r\n    [@ZH: 否]\r\n" +
		"=== x ===\r\n  @secondaryLang: zh\r\n  : '''\r\n  @zh: raw\r\n  '''"
	const want = "\ufeff@defaultLang \t= zh-Hant // zh\r\n@primaryLang:zh-Hant\r\n@secondaryLang: off\r\n" +
		"@speaker zh: en=\"zh\" | zh-Hant = '名字' // zh=note\r\n" +
		"zh: literal @zh: .voice(zh)\r\n  @zh-Hant：中文 // @zh: comment\r\n" +
		"  @zh_TW: 台灣\r\n#choice\r\n  * [yes][@zh-Hant: 好] -> x\r\n  * [no]\r\n    [@zh-Hant: 否]\r\n" +
		"=== x ===\r\n  @secondaryLang: zh-Hant\r\n  : '''\r\n  @zh: raw\r\n  '''"
	e := NewEditor(source)
	ids := slices.Clone(e.ids)
	plan := e.PlanChineseMigration("zh_hant")
	if plan.Count() != 7 || plan.Conflicts != 0 || !plan.Apply(e) {
		t.Fatalf("migration plan %d, conflicts %d", plan.Count(), plan.Conflicts)
	}
	wantText(t, e, want)
	if !slices.Equal(ids, e.ids) || plan.Apply(e) || e.PlanChineseMigration("zh-Hans").Count() != 0 {
		t.Fatal("line identities changed or stale plan ran")
	}
	if !e.Undo() || e.CanUndo() {
		t.Fatal("migration must be one edit")
	}
	wantText(t, e, source)
	if !e.Redo() {
		t.Fatal("could not redo")
	}
	wantText(t, e, want)
}

func TestChineseMigrationConflictsStayWithTheirOwner(t *testing.T) {
	const source = "@speaker a: zh=甲 | zh_hans=乙\n: one\n  @zh-Hans: 乙\n  @zh: 甲\n: two\n  @zh: single\n#choice\n  * [@zh: A]\n    [@zh_Hans: B]\n  * [@zh: C][@zh: D]"
	e := NewEditor(source)
	plan := e.PlanChineseMigration("zh-Hans")
	if plan.Count() != 1 || plan.Conflicts != 5 || plan.FirstConflict != 1 || !plan.Apply(e) {
		t.Fatalf("unexpected migration plan %+v", plan)
	}
	wantText(t, e, strings.Replace(source, "@zh: single", "@zh-Hans: single", 1))
	if e.PlanChineseMigration("zh-Hans").Apply(e) || e.PlanChineseMigration("en").Apply(e) {
		t.Fatal("unexpected change")
	}
	if !e.Undo() || e.CanUndo() {
		t.Fatal("conflict-only migration added an undo step")
	}
	wantText(t, e, source)
}
