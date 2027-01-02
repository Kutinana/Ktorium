package ktory

import (
	"reflect"
	"testing"
)

func TestSourceTagArgumentsPreserveValueScope(t *testing.T) {
	const src = `saki: text .cue(point(1, "a,b)", isEnabled=true), from=2, animation=淡入(from=0.5, to=1), empty=p(), label="p()").wait(1)`
	line := Parse(src).Lines[0]
	if len(line.Tags) != 2 || line.Tags[1].Name != "wait" {
		t.Fatalf("tags = %v", line.Tags)
	}
	args := line.Tags[0].Arguments(src)
	point := map[string]any{"name": "point", "positionalArgs": []any{1.0, "a,b)"}, "namedArgs": map[string]any{"isEnabled": true}}
	want := TagArguments{Positional: []any{point}, Named: map[string]any{
		"from":      2.0,
		"animation": map[string]any{"name": "淡入", "positionalArgs": []any{}, "namedArgs": map[string]any{"from": .5, "to": 1.0}},
		"empty":     map[string]any{"name": "p", "positionalArgs": []any{}, "namedArgs": map[string]any{}},
		"label":     "p()",
	}}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("arguments = %#v", args)
	}
}

func TestAssetRefactoringLeavesParameterizedArgumentsAlone(t *testing.T) {
	const src = `#.cue(animation=p(id="not an asset", label="a,b"), id="old")`
	tag := Parse(src).Lines[0].Tags[0]
	edit, ok := tag.AssetIDEdit(src, "id", "new")
	if !ok || src[:edit.Start]+edit.Text+src[edit.End:] != `#.cue(animation=p(id="not an asset", label="a,b"), id="new")` {
		t.Fatalf("edit = %#v", edit)
	}
}

func TestPortraitEnterRenameTargetsOnlyExplicitID(t *testing.T) {
	const src = `#.portraitEnter(id="old", saki, animation=memory(id="other"))`
	tag := Parse(src).Lines[0].Tags[0]
	edit, ok := tag.AssetIDEdit(src, "id", "new")
	if !ok || src[:edit.Start]+edit.Text+src[edit.End:] != `#.portraitEnter(id="new", saki, animation=memory(id="other"))` {
		t.Fatalf("unexpected asset edit %+v", edit)
	}
	const implicit = `#.portraitEnter(saki)`
	if _, ok := Parse(implicit).Lines[0].Tags[0].AssetIDEdit(implicit, "id", "new"); ok {
		t.Fatal("speaker treated as asset ID")
	}
}

func TestD26AuditSourceScalars(t *testing.T) {
	const src = `#.cue(Infinity, -Infinity, NaN, Inf, 5e-2, class=Infinity, args=p(Inf, "NaN", amount=3))`
	args := Parse(src).Lines[0].Tags[0].Arguments(src)
	want := []any{"Infinity", "-Infinity", "NaN", "Inf", .05}
	if !reflect.DeepEqual(args.Positional, want) || args.Named["class"] != "Infinity" {
		t.Errorf("outer scalar classification = %#v, %#v", args.Positional, args.Named)
	}
	values := args.Named["args"].(map[string]any)["positionalArgs"]
	if !reflect.DeepEqual(values, []any{"Inf", "NaN"}) {
		t.Errorf("inner strings = %#v", values)
	}
}
