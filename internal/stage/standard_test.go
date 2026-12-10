package stage

import (
	"slices"
	"testing"

	"ktorium/internal/preview"
)

func TestStandardStageReductionAtBeatBoundaries(t *testing.T) {
	r := stageJSON(t, `{"items":[
		{"kind":"line","speakerId":"a","lineNumber":1},
		{"kind":"line","speakerId":"a","lineNumber":5},
		{"kind":"choice","lineNumber":9}],
		"stage":{"events":[
		{"beat":0,"kind":"line","itemIndex":0,"afterItem":-1,"reached":true,"name":"portrait","positionalArgs":["hero","left"],"namedArgs":{"flip":true}},
		{"beat":0,"kind":"line","itemIndex":0,"afterItem":-1,"reached":true,"name":"expression","positionalArgs":["smile"]},
		{"beat":0,"kind":"line","itemIndex":0,"afterItem":-1,"reached":true,"name":"portraitMotion","positionalArgs":["hop"]},
		{"beat":0,"kind":"line","itemIndex":0,"afterItem":-1,"reached":true,"name":"voice","positionalArgs":["first"]},
		{"beat":1,"kind":"directive","afterItem":0,"reached":true,"name":"portraitClear","positionalArgs":["left",0.9]},
		{"beat":1,"kind":"directive","afterItem":0,"reached":true,"name":"cg","positionalArgs":["ending",0.7],"namedArgs":{"transition":"black"}},
		{"beat":1,"kind":"directive","afterItem":0,"reached":true,"name":"fadeOut","positionalArgs":["#112233",1.1],"namedArgs":{"coverUi":true}},
		{"beat":1,"kind":"directive","afterItem":0,"reached":true,"name":"hideUi"},
		{"beat":1,"kind":"directive","afterItem":0,"reached":true,"name":"tint","positionalArgs":["night",0.4]},
		{"beat":1,"kind":"directive","afterItem":0,"reached":true,"name":"cameraZoom","positionalArgs":[150,0.2,30,90]},
		{"beat":1,"kind":"directive","afterItem":0,"reached":true,"name":"playAmbience","positionalArgs":["rain"]},
		{"beat":2,"kind":"line","itemIndex":1,"afterItem":0,"reached":true,"name":"portrait","positionalArgs":["hero","left"]},
		{"beat":2,"kind":"line","itemIndex":1,"afterItem":0,"reached":true,"name":"playBgm","positionalArgs":["theme"]},
		{"beat":3,"kind":"directive","afterItem":1,"reached":true,"name":"cgClear"},
		{"beat":3,"kind":"directive","afterItem":1,"reached":true,"name":"fadeIn"},
		{"beat":3,"kind":"directive","afterItem":1,"reached":true,"name":"showUi"},
		{"beat":3,"kind":"directive","afterItem":1,"reached":true,"name":"tint","positionalArgs":["none"]},
		{"beat":3,"kind":"directive","afterItem":1,"reached":true,"name":"stopAmbience","positionalArgs":[0.75]},
		{"beat":4,"kind":"line","afterItem":2,"name":"voice","positionalArgs":["later"]},
		{"beat":4,"kind":"line","afterItem":2,"name":"playSe","positionalArgs":["step"]}]}}`)
	all := slices.Clone(r.Stage.Events)
	at := func(current, beat int) Target {
		r.Stage.Events = slices.Clone(all)
		for i := range r.Stage.Events {
			e := &r.Stage.Events[i]
			e.Reached, e.AtCurrent = e.Beat <= beat, e.Beat == beat
		}
		got := Reduce(&r, current)
		if len(got.Issues) > 0 || len(got.Cues) > 0 {
			t.Fatalf("beat %d returned diagnostics: %v / %v", beat, got.Issues, got.Cues)
		}
		return got
	}
	first := at(0, 0)
	if p := first.Portraits[0]; p.ID != "hero" || p.Expression != "smile" || !p.Flip || first.SpeakerSide != "left" ||
		len(first.Shots) != 2 || first.Shots[0].Motion != "hop" || first.Shots[0].Side != "left" || first.Shots[1].ID != "first" {
		t.Fatalf("first beat: %+v", first)
	}
	directive := at(0, 1)
	if directive.Portraits[0].ID != "" || directive.PortraitExit[0] != (SlotFade{.9, true}) || directive.CG != "ending" ||
		directive.CGTransition != "black" || !directive.CGChange || directive.DirectiveSeconds != 1.1 ||
		directive.Mask != (Overlay{Color: 0x112233, Opacity: 1, Seconds: 1.1, CoverUI: true}) ||
		directive.Tint.Color != 0x162347 || directive.Tint.Opacity != .4 || directive.Camera != (Placement{30, 90, 150}) ||
		!directive.UIHidden || directive.Ambience.Track != "rain" || !directive.Ambience.Loop {
		t.Fatalf("directive beat: %+v", directive)
	}
	next := at(1, 2)
	if !next.UIHidden || next.Portraits[0].ID != "hero" || next.Portraits[0].Expression != "" || next.Portraits[0].Flip ||
		next.CG != "ending" || next.Ambience.Track != "rain" || !next.Music.Loop || len(next.Shots) != 0 {
		t.Fatalf("next beat: %+v", next)
	}
	cleared := at(1, 3)
	if cleared.CG != "" || cleared.CGPrevious != "ending" || cleared.CGSeconds != .5 || cleared.Mask.Opacity != 0 ||
		cleared.Mask.Seconds != .8 || cleared.Tint.Opacity != 0 || cleared.Ambience.Track != "" || cleared.Ambience.Seconds != .75 ||
		cleared.Music.Track != "theme" || cleared.UIHidden {
		t.Fatalf("cleared beat: %+v", cleared)
	}
	if !slices.Equal(cleared.PrefetchSounds, []SoundRef{{"voice", "later"}, {"sound", "step"}}) {
		t.Fatalf("prefetch: %v", cleared.PrefetchSounds)
	}
}

func TestStageNewParametersAndRanges(t *testing.T) {
	for _, tc := range []struct {
		name  string
		args  []any
		named map[string]any
		valid bool
	}{
		{"cg", []any{"ending"}, map[string]any{"transition": "wipe"}, false},
		{"portrait", []any{"hero", "left", 0., 0., 100., true}, nil, false},
		{"portrait", []any{"hero"}, map[string]any{"FLIP": true}, true},
		{"flash", []any{0.3, "#00aabb"}, nil, true},
		{"flash", []any{0.3, "blue"}, nil, false},
		{"cameraZoom", []any{150.0, 0.5, 101.0}, nil, false},
		{"cameraZoom", []any{49.0}, nil, false},
		{"tint", []any{"sunset", 1.25}, nil, false},
		{"playSe", []any{"bell", 1.25}, nil, false},
		{"playBgm", []any{"sea", .4, false}, nil, true},
		{"fadeOut", []any{"black", .8, true}, nil, false},
		{"fadeOut", nil, map[string]any{"coverUi": true}, true},
		{"portraitMotion", []any{"spin"}, nil, false},
	} {
		p, _ := Parameters(tc.name)
		f, err := NormalizeEvent(p, preview.Event{Name: tc.name, Positional: tc.args, Named: tc.named})
		if (err == nil) != tc.valid {
			t.Errorf("%s %+v %+v => %+v (%v)", tc.name, tc.args, tc.named, f, err)
		}
	}
}

func TestStageHideUiPersistsThroughUntaggedLines(t *testing.T) {
	r := stageJSON(t, `{"items":[{"kind":"line","speakerId":"a"},{"kind":"line"},{"kind":"choice"}],
		"stage":{"events":[{"beat":0,"kind":"directive","afterItem":-1,"reached":true,"name":"hideUi","positionalArgs":[0.4]}]}}`)
	for _, i := range []int{0, 1} {
		got := Reduce(&r, i)
		if !got.UIHidden || got.UISeconds != .4 {
			t.Fatalf("line %d cleared hideUi: hidden=%t seconds=%g", i, got.UIHidden, got.UISeconds)
		}
	}
	if got := Reduce(&r, 2); got.UIHidden || got.UISeconds != .25 {
		t.Fatalf("choice did not restore UI: hidden=%t seconds=%g", got.UIHidden, got.UISeconds)
	}
}
