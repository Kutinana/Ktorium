package stage

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"

	"ktorium/internal/preview"
)

func TestSharedStageConformance(t *testing.T) {
	data, err := os.ReadFile("testdata/stage-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var suite struct {
		SchemaVersion int
		Cases         []struct {
			Name  string
			Beats []struct {
				Line      int
				Kind      string
				Speaker   bool
				SpeakerID string
				Tags      []preview.Event
				Expect    map[string]any
			}
		}
	}
	if err := json.Unmarshal(data, &suite); err != nil || suite.SchemaVersion != 1 || len(suite.Cases) == 0 {
		t.Fatalf("invalid stage fixture: schema %d: %v", suite.SchemaVersion, err)
	}
	for _, scenario := range suite.Cases {
		t.Run(scenario.Name, func(t *testing.T) {
			var reply preview.Reply
			reply.Stage = &preview.Stage{}
			for index, beat := range scenario.Beats {
				after := len(reply.Items) - 1
				var itemIndex *int
				if beat.Kind == "line" || beat.Kind == "choice" {
					item := preview.Item{Kind: beat.Kind, LineNumber: beat.Line}
					if beat.Speaker || beat.SpeakerID != "" {
						speaker := beat.SpeakerID
						if speaker == "" {
							speaker = "fixture"
						}
						item.SpeakerID = &speaker
					}
					reply.Items = append(reply.Items, item)
					next := after + 1
					itemIndex = &next
				}
				start := len(reply.Stage.Events)
				for i := range reply.Stage.Events {
					reply.Stage.Events[i].AtCurrent = false
				}
				warnings := []any{}
				for _, tag := range beat.Tags {
					tag.Kind, tag.Beat, tag.LineNumber = beat.Kind, index, beat.Line
					tag.ItemIndex, tag.AfterItem = itemIndex, after
					tag.Reached, tag.AtCurrent = true, true
					reply.Stage.Events = append(reply.Stage.Events, tag)
				}
				got := Reduce(&reply, len(reply.Items)-1)
				previous := reply
				previous.Stage = &preview.Stage{Events: reply.Stage.Events[:start]}
				for i := len(Reduce(&previous, len(reply.Items)-1).Issues); i < len(got.Issues); i++ {
					warnings = append(warnings, float64(beat.Line))
				}
				projected := stageProjection(got)
				projected["warnings"] = warnings
				checkStageProjection(t, projected, beat.Expect, fmt.Sprintf("line %d", beat.Line))
				if beat.Expect["warnings"] == nil && len(warnings) != 0 {
					t.Errorf("line %d unexpected diagnostics: %+v", beat.Line, got.Issues)
				}
			}
		})
	}
}

func stageProjection(target Target) map[string]any {
	portraits, exit := map[string]any{}, map[string]any{}
	for i, side := range sides {
		p := target.Portraits[i]
		if p.ID != "" {
			portraits[side] = map[string]any{"id": p.ID, "x": p.Placement.X, "y": p.Placement.Y,
				"scale": p.Placement.Scale, "flip": p.Flip, "expression": p.Expression, "speaker": p.Speaker, "opacity": p.Opacity, "defaultId": p.DefaultID, "defaultExpression": p.DefaultExpression}
		}
		if fade := target.PortraitExit[i]; fade.Set {
			exit[side] = fade.Seconds
		}
	}
	var pan any
	if target.Pan.Direction != "" || target.PanStopped {
		pan = map[string]any{"direction": target.Pan.Direction, "seconds": target.Pan.Seconds, "stopped": target.PanStopped}
	}
	shots := make([]any, 0, len(target.Shots))
	for _, shot := range target.Shots {
		shots = append(shots, map[string]any{"name": shot.Kind, "id": shot.ID, "side": shot.Side,
			"speaker": shot.Speaker, "motion": shot.Motion, "volume": shot.Volume, "seconds": shot.Seconds,
			"strength": shot.Strength, "color": fmt.Sprintf("#%06X", shot.Color)})
	}
	overlay := func(o Overlay) map[string]any {
		return map[string]any{"color": fmt.Sprintf("#%06X", o.Color), "opacity": o.Opacity, "seconds": o.Seconds, "coverUI": o.CoverUI}
	}
	audio := func(m Music) map[string]any {
		return map[string]any{"id": m.Track, "volume": m.Volume, "seconds": m.Seconds, "loop": m.Loop, "paused": m.Paused}
	}
	animations := make([]any, 0, len(target.Animations))
	for _, a := range target.Animations {
		data := map[string]any{"name": a.Name, "target": a.Target, "entering": a.Entering, "seconds": a.Seconds, "from": a.From, "to": a.To, "easing": a.Easing, "direction": a.Direction, "height": a.Height}
		if a.Custom != nil {
			data["custom"] = map[string]any{"name": a.Custom.Name, "positionalArgs": a.Custom.Positional, "namedArgs": a.Custom.Named}
		}
		animations = append(animations, data)
	}
	return map[string]any{
		"animations": animations, "uiOpacity": target.UIOpacity, "uiScale": target.UIScale,
		"bg":  map[string]any{"id": target.Background, "transition": target.Transition, "from": target.From, "seconds": target.BackgroundSeconds},
		"cg":  map[string]any{"id": target.CG, "transition": target.CGTransition, "seconds": target.CGSeconds},
		"pan": pan, "portraits": portraits, "portraitExit": exit, "activeSpeaker": target.ActiveSpeaker,
		"tint": overlay(target.Tint), "mask": overlay(target.Mask),
		"camera": map[string]any{"scale": target.Camera.Scale, "x": target.Camera.X, "y": target.Camera.Y, "seconds": target.CameraSeconds},
		"hidden": target.UIHidden, "uiSeconds": target.UISeconds, "hold": target.DirectiveSeconds,
		"bgm": audio(target.Music), "ambience": audio(target.Ambience), "shots": shots,
	}
}

func checkStageProjection(t *testing.T, actual, expected any, path string) {
	t.Helper()
	switch expected := expected.(type) {
	case map[string]any:
		fields, ok := actual.(map[string]any)
		if !ok {
			t.Fatalf("%s: got %v, want object", path, actual)
		}
		for key, value := range expected {
			checkStageProjection(t, fields[key], value, path+"."+key)
		}
	case []any:
		list, ok := actual.([]any)
		if !ok || len(list) != len(expected) {
			t.Fatalf("%s: got %v, want %v", path, actual, expected)
		}
		for i, value := range expected {
			checkStageProjection(t, list[i], value, fmt.Sprintf("%s[%d]", path, i))
		}
	default:
		if !reflect.DeepEqual(actual, expected) {
			t.Errorf("%s: got %v, want %v", path, actual, expected)
		}
	}
}
