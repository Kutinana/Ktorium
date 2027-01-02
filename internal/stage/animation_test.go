package stage

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"ktorium/internal/preview"
	"ktorium/locales"
)

func TestStageD26PersistentActorDoesNotReplaySpeakerTags(t *testing.T) {
	r := stageJSON(t, `{"items":[{"kind":"line","speakerId":"actor"},{"kind":"line"},{"kind":"line","speakerId":"actor"}],"stage":{"events":[
        {"name":"portraitEnter","kind":"directive","beat":0,"afterItem":-1,"reached":true,"atCurrent":true,
        "speakerPortrait":{"name":"portrait","positionalArgs":["Default","left",2,-3,75],"namedArgs":{"flip":true}},
        "namedArgs":{"speaker":"actor","id":"Night","side":"right","animation":{"name":"scale","positionalArgs":[],"namedArgs":{"from":1,"to":1.2}}}},
        {"name":"portrait","kind":"line","beat":1,"itemIndex":0,"afterItem":-1,"reached":true,"positionalArgs":["Default","left"]},
        {"name":"expression","kind":"line","beat":1,"itemIndex":0,"afterItem":-1,"reached":true,"positionalArgs":["smile"]}
    ]}}`)
	for i, speaker := range []string{"actor", "", "actor"} {
		result := Reduce(&r, i)
		p := result.Portraits[2]
		if len(result.Issues) != 0 || len(result.Animations) != 1 || result.ActiveSpeaker != speaker || result.Portraits[0].ID != "" || p.ID != "Night" || !p.Flip || p.Placement != (Placement{2, -3, 90}) || (p.Expression == "smile") != (i < 2) {
			t.Fatalf("beat %d: %+v", i, result)
		}
	}
	r.Stage.Events[0].AtCurrent = false
	if got := Reduce(&r, 2); len(got.Animations) != 0 || got.Portraits[2].ID != "Night" {
		t.Fatalf("static replay: %+v", got)
	}
}

func TestStageD26AnimationValidationAndSampling(t *testing.T) {
	for _, tc := range []struct {
		name, key string
		value     any
		enter     bool
	}{
		{"fade", "from", "bottom", true}, {"fade", "to", 1.1, true}, {"slide", "to", "bottom", true},
		{"jump", "from", "right", false}, {"jump", "height", 1.2, true}, {"instant", "seconds", 1., true},
		{"scale", "from", 0., false}, {"fade", "seconds", -1., true}, {"slide", "easing", "fast", true},
	} {
		if _, err := ParseAnimation(map[string]any{"name": tc.name, "positionalArgs": []any{}, "namedArgs": map[string]any{tc.key: tc.value}}, tc.enter, false); err == nil {
			t.Errorf("accepted invalid %#v", tc)
		}
	}
	jump, err := ParseAnimation(map[string]any{"name": "JUMP", "positionalArgs": []any{}, "namedArgs": map[string]any{"FROM": "right", "height": .13, "easing": "linear"}}, true, false)
	if err != nil || jump.Sample(.5) != (AnimationFrame{X: .06, Y: -.13, Opacity: 1, Scale: 1}) {
		t.Fatalf("jump: %+v %v", jump.Sample(.5), err)
	}
	scale, err := ParseAnimation(map[string]any{"name": "scale", "positionalArgs": []any{}, "namedArgs": map[string]any{"from": 1., "to": 1.2}}, true, false)
	if err != nil || math.Abs(scale.Sample(.5).Scale*1.2-1.1) > .00001 || scale.Sample(1).Scale != 1 {
		t.Fatalf("scale: %+v %v", scale, err)
	}
	for _, name := range []string{"hideUi", "showUi"} {
		params, _ := Parameters(name)
		if _, err := NormalizeEvent(params, preview.Event{Name: name, Named: map[string]any{"seconds": .3, "animation": "instant"}}); err == nil {
			t.Errorf("accepted parallel seconds for %s", name)
		}
	}
	r := stageJSON(t, `{"stage":{"events":[{"kind":"directive","name":"portraitEnter","reached":true,"atCurrent":true,"lineNumber":42,"positionalArgs":["a"],"namedArgs":{"id":"actor","animation":{"name":"Memory","positionalArgs":[],"namedArgs":{"depth":3}}}}]}}`)
	got := Reduce(&r, -1)
	if len(got.Issues) != 1 || !strings.Contains(got.Issues[0].Detail, "42") || len(got.Animations) != 1 || got.Animations[0].Name != "fade" || got.Animations[0].Custom.Name != "Memory" || got.Animations[0].Custom.Named["depth"] != 3. {
		t.Fatalf("custom fallback: %+v", got)
	}
}

func TestStageD26CustomPresetShape(t *testing.T) {
	a, err := ParseAnimation("ProjectPreset", false, true)
	raw, marshalErr := json.Marshal(a.Custom)
	if err != nil || marshalErr != nil || string(raw) != `{"name":"ProjectPreset","positionalArgs":[],"namedArgs":{}}` {
		t.Fatalf("custom preset: %s %v %v", raw, err, marshalErr)
	}
	for _, named := range []any{nil, "wrong", map[string]any{"nested": map[string]any{}}, map[string]any{"a": true, "A": false}, map[string]any{"n": math.Inf(1)}} {
		v := map[string]any{"name": "ProjectPreset", "positionalArgs": []any{}, "namedArgs": named}
		if _, err := ParseAnimation(v, true, false); err == nil {
			t.Fatalf("accepted malformed custom preset %v", v)
		}
	}
}

func TestD26AuditRangeUsesDeclaredLimits(t *testing.T) {
	original := presetDefinitions["fade"]
	defer func() { presetDefinitions["fade"] = original }()
	low, high := -.25, .75
	presetDefinitions["fade"] = TagDefinition{Params: []TagParam{{Name: "from", Type: "number", Min: &low, Max: &high}}}
	_, err := ParseAnimation(map[string]any{"name": "fade", "positionalArgs": []any{}, "namedArgs": map[string]any{"from": 1.0}}, true, false)
	if err == nil || err.Error() != locales.Interface().StageArgumentBetween("fade.from", "-0.25", "0.75") {
		t.Fatalf("wrong bounds: %v", err)
	}
}
