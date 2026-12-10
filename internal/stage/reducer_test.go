package stage

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"ktorium/internal/preview"
	"ktorium/locales"
)

func stageJSON(t *testing.T, data string) preview.Reply {
	t.Helper()
	var reply preview.Reply
	if err := json.Unmarshal([]byte(data), &reply); err != nil {
		t.Fatal(err)
	}
	return reply
}
func TestStageFixedTags(t *testing.T) {
	r := stageJSON(t, `{"stage":{"events":[
        {"name":"BG","reached":true,"namedArgs":{"ID":"Cliff","sEcOnDs":1.5}},
        {"name":"background","reached":true,"positionalArgs":["away"]},
        {"name":"se","reached":true,"atCurrent":true,"positionalArgs":["sea"]}]}}`)
	got := Reduce(&r, -1)
	if got.Background != "Cliff" || got.BackgroundSeconds != 1.5 || len(got.Shots) != 0 || len(got.Issues) != 2 || got.Issues[0].Category != "unknown" || got.Issues[1].Category != "unknown" {
		t.Fatal(got)
	}
}

func TestStageBackgroundAndPanReduction(t *testing.T) {
	r := stageJSON(t, `{"stage":{"events":[
        {"name":"bgPan","positionalArgs":["left"],"reached":true},
        {"name":"bg","positionalArgs":["sea"],"reached":true},
        {"name":"BgPan","positionalArgs":["down"],"reached":true},
        {"name":"bgPan","namedArgs":{"DIRECTION":"right","Seconds":12},"reached":true},
        {"name":"bgPan","positionalArgs":["NONE"],"reached":true},
        {"name":"bg","positionalArgs":["hill"],"reached":true},
        {"name":"bgPan","positionalArgs":["up"],"reached":true},
        {"name":"bg","positionalArgs":["none"],"reached":true},
        {"name":"bg","positionalArgs":["future"],"reached":false}]}}`)
	all := r.Stage.Events
	for i, tc := range []struct {
		id  string
		pan Pan
	}{
		{"", Pan{}}, {"sea", Pan{}}, {"sea", Pan{"down", 40}}, {"sea", Pan{"right", 12}}, {"sea", Pan{"right", 12}},
		{"hill", Pan{}}, {"hill", Pan{"up", 40}}, {"", Pan{}}, {"", Pan{}},
	} {
		r.Stage.Events = all[:i+1]
		got := Reduce(&r, -1)
		if got.Background != tc.id || got.Pan != tc.pan || got.PanStopped != (i == 4) || len(got.Issues) != 0 {
			t.Fatal(i, got)
		}
	}
}

func TestStageBackgroundTransitionArguments(t *testing.T) {
	for _, tc := range []struct {
		args, transition, from string
		seconds                float64
	}{
		{`"positionalArgs":["sea"]`, "fade", "left", .5},
		{`"positionalArgs":["sea"],"namedArgs":{"transition":"FaDe","from":false}`, "fade", "left", .5},
		{`"positionalArgs":["sea"],"namedArgs":{"TRANSITION":"BLACK"}`, "black", "left", 1},
		{`"positionalArgs":["sea"],"namedArgs":{"transition":"white"}`, "white", "left", 1},
		{`"positionalArgs":["sea"],"namedArgs":{"transition":"WiPe"}`, "wipe", "left", 1},
		{`"positionalArgs":["sea",1.2],"namedArgs":{"transition":"wipe","from":"RIGHT"}`, "wipe", "right", 1.2},
		{`"positionalArgs":["sea"],"namedArgs":{"transition":"wipe","from":"Up","seconds":0}`, "wipe", "up", 0},
		{`"positionalArgs":["none"],"namedArgs":{"transition":"wipe","from":"down"}`, "wipe", "down", 1},
	} {
		r := stageJSON(t, `{"stage":{"events":[{"name":"bg","reached":true,"atCurrent":true,`+tc.args+`}]}}`)
		got := Reduce(&r, -1)
		if !got.BackgroundChange || got.Transition != tc.transition || got.From != tc.from ||
			got.BackgroundSeconds != tc.seconds || len(got.Issues) != 0 {
			t.Errorf("%s: %+v", tc.args, got)
		}
	}
	for _, tc := range []struct{ args, want string }{
		{`"positionalArgs":["sea"],"namedArgs":{"transition":"cut"}`, "transition 参数仅支持 fade、black、white 或 wipe"},
		{`"positionalArgs":["sea"],"namedArgs":{"transition":false}`, "transition 参数仅支持 fade、black、white 或 wipe"},
		{`"positionalArgs":["sea"],"namedArgs":{"transition":"wipe","from":"middle"}`, "from 参数仅支持 left、right、up 或 down"},
		{`"positionalArgs":["sea",0.5,"black"]`, "参数数量过多"},
	} {
		r := stageJSON(t, `{"stage":{"events":[{"name":"bg","lineNumber":3,"reached":true,"atCurrent":true,`+tc.args+`}]}}`)
		got := Reduce(&r, -1)
		if got.BackgroundChange || !slices.Equal(got.Issues, []Issue{{"invalid", "bg · 第 3 行：" + tc.want}}) {
			t.Errorf("%s: %+v", tc.args, got)
		}
	}
}

func TestStageBackgroundClearArguments(t *testing.T) {
	for _, tc := range []struct {
		name, args string
		seconds    float64
		issue      string
	}{
		{"default", ``, .5, ""},
		{"positional", `,"positionalArgs":[1.5]`, 1.5, ""},
		{"named", `,"namedArgs":{"sEcOnDs":0}`, 0, ""},
		{"negative", `,"positionalArgs":[-1]`, 0, locales.Interface().StageArgumentNonnegative("seconds")},
		{"non-numeric", `,"namedArgs":{"seconds":"1"}`, 0, locales.Interface().StageArgumentNumber("seconds")},
		{"extra positional", `,"positionalArgs":[0,1]`, 0, "参数数量过多"},
		{"extra named", `,"namedArgs":{"transition":"fade"}`, 0, "未知参数 transition"},
		{"duplicate", `,"positionalArgs":[0],"namedArgs":{"seconds":1}`, 0, "参数 seconds 重复"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := stageJSON(t, `{"stage":{"events":[
				{"beat":0,"kind":"directive","name":"bg","positionalArgs":["sea"],"reached":true},
				{"beat":0,"kind":"directive","name":"bgPan","positionalArgs":["down"],"reached":true},
				{"beat":0,"kind":"directive","name":"portrait","positionalArgs":["a","right"],"reached":true},
				{"beat":1,"kind":"directive","name":"BGCLEAR","lineNumber":2,"reached":true,"atCurrent":true`+tc.args+`}]}}`)
			got := Reduce(&r, -1)
			if tc.issue != "" {
				if got.Background != "sea" || got.BackgroundChange || !slices.Equal(got.Issues, []Issue{{"invalid", locales.Interface().StageInvalidTagLine("BGCLEAR", "2", tc.issue)}}) {
					t.Fatalf("got %+v", got)
				}
				return
			}
			if got.Background != "" || !got.BackgroundChange || got.BackgroundSeconds != tc.seconds || got.Transition != "fade" ||
				got.Pan != (Pan{}) || got.PanStopped || got.Before.Background != "sea" || got.Before.Pan.Direction != "down" ||
				got.Portraits[2].ID != "a" || len(got.Shots) != 0 || len(got.Issues) != 0 {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

// Core includes the @speaker declaration's effective tags on each line.
// An explicit portrait on a later line supersedes the declaration for that line.
func TestStageEffectivePortraitPlacement(t *testing.T) {
	r := stageJSON(t, `{"items":[{"kind":"line","speakerId":"phos"},{"kind":"line","speakerId":"phos"}],"stage":{"events":[
        {"beat":0,"kind":"line","name":"portrait","positionalArgs":["phos","right"],"namedArgs":{"X":-3,"y":8,"scale":110},"itemIndex":0,"afterItem":-1,"reached":true},
        {"beat":1,"kind":"line","name":"portrait","positionalArgs":["phos","center"],"itemIndex":1,"afterItem":0,"reached":true}]}}`)
	all := r.Stage.Events
	r.Stage.Events = all[:1]
	first := Reduce(&r, 0)
	if first.Portraits[2] != (Portrait{ID: "phos", Placement: Placement{-3, 8, 110}}) || first.SpeakerSide != "right" {
		t.Fatal(first)
	}
	r.Stage.Events = all
	next := Reduce(&r, 1)
	if next.Portraits[2].ID != "" || next.Portraits[1] != (Portrait{ID: "phos", Placement: Placement{Scale: 100}}) || next.SpeakerSide != "center" {
		t.Fatal(next)
	}
}

func TestStageEventValidationAndDefaults(t *testing.T) {
	for _, test := range []struct{ name, args, reason string }{
		{"bg", "[]", "缺少参数 id"}, {"playBgm", "[]", "缺少参数 track"}, {"setBgmVolume", "[]", "缺少参数 volume"},
		{"portrait", `["p","north"]`, "side"}, {"playSe", `[false]`, "id"}, {"shake", `[1.1]`, "strength"},
		{"playBgm", `["bgm",1,"true"]`, "loop"}, {"flash", `[-1]`, "seconds"}, {"shake", `["0.5"]`, "strength"},
		{"pauseBgm", `[1]`, "参数数量过多"}, {"bgPan", "[]", "direction"}, {"bgPan", `["north"]`, "direction"}, {"bgPan", `["left",false]`, "seconds"},
		{"portrait", `["a","left","1"]`, "x"}, {"portrait", `["a","left",0,false]`, "y"}, {"portrait", `["a","left",0,0,-1]`, "scale"},
	} {
		t.Run(test.name+test.args, func(t *testing.T) {
			r := stageJSON(t, `{"stage":{"events":[{"kind":"directive","lineNumber":17,"reached":true,"atCurrent":true,"name":"`+test.name+`","positionalArgs":`+test.args+`}]}}`)
			target := Reduce(&r, -1)
			if len(target.Issues) != 1 || len(target.Shots) != 0 || target.Background != "" || target.Music.Track != "" {
				t.Fatal(target)
			}
			for _, s := range []string{test.name, "17", test.reason} {
				if !strings.Contains(target.Issues[0].Detail, s) {
					t.Fatal(target.Issues)
				}
			}
		})
	}
	r := stageJSON(t, `{"stage":{"events":[
	{"name":"newTag","lineNumber":8,"reached":true},{"name":"NEWTAG","lineNumber":9,"reached":true},
	{"name":"flash","reached":true,"atCurrent":true},{"name":"shake","reached":true,"atCurrent":true},
	{"name":"pLaYsE","reached":true,"atCurrent":true,"namedArgs":{"ID":"Sea.OGG"}}]}}`)
	got := Reduce(&r, -1)
	if len(got.Issues) != 1 || got.Issues[0].Detail != "newTag · 第 8 行" || len(got.Shots) != 3 || got.Shots[0].Seconds != .3 || got.Shots[1].Strength != .5 || got.Shots[1].Seconds != .4 || got.Shots[2].Volume != 1 {
		t.Fatal(got)
	}
}

func TestStagePortraitsAtBeatBoundaries(t *testing.T) {
	r := stageJSON(t, `{"items":[{"kind":"line","speakerId":"her"},{"kind":"line","speakerId":"him"},{"kind":"choice"},{"kind":"line"}],"stage":{"events":[
		{"beat":0,"kind":"line","itemIndex":0,"afterItem":-1,"reached":true,"name":"portrait","positionalArgs":["a"]},
		{"beat":0,"kind":"line","itemIndex":0,"afterItem":-1,"reached":true,"name":"portrait","positionalArgs":["b","right"]},
		{"beat":1,"kind":"line","itemIndex":1,"afterItem":0,"reached":true,"name":"portrait","positionalArgs":["C","CENTER"]},
		{"beat":2,"kind":"directive","afterItem":1,"reached":true,"name":"bg","positionalArgs":["sky"]},
		{"beat":3,"kind":"choice","itemIndex":2,"afterItem":1,"reached":true,"name":"portrait","positionalArgs":["ignored"]},
		{"beat":4,"kind":"directive","afterItem":2,"reached":true,"name":"portrait","positionalArgs":["d","right"]},
		{"beat":4,"kind":"directive","afterItem":2,"reached":true,"name":"portrait","positionalArgs":["NONE","right"]},
		{"beat":5,"kind":"directive","afterItem":3,"reached":true,"name":"portrait","positionalArgs":["after"]}
	]}}`)
	all := r.Stage.Events
	for _, test := range []struct {
		end, current int
		want         [3]string
		speaking     string
	}{
		{2, 0, [3]string{"a", "", "b"}, ""}, {3, 1, [3]string{"", "C", ""}, "center"}, {4, 1, [3]string{"", "C", ""}, "center"},
		{5, 2, [3]string{"", "C", ""}, "center"}, {6, 2, [3]string{"", "", "d"}, ""}, {7, 2, [3]string{}, ""},
		{5, 3, [3]string{}, ""}, {8, 3, [3]string{"after", "", ""}, ""},
	} {
		r.Stage.Events = all[:test.end]
		got := Reduce(&r, test.current)
		if [3]string{got.Portraits[0].ID, got.Portraits[1].ID, got.Portraits[2].ID} != test.want || got.SpeakerSide != test.speaking {
			t.Fatalf("end %d, item %d: %+v", test.end, test.current, got)
		}
	}
}
func TestStageMusicReduction(t *testing.T) {
	r := stageJSON(t, `{"stage":{"events":[
	{"beat":0,"name":"playBgm","positionalArgs":["sea"],"reached":true},
	{"beat":1,"name":"playBgm","positionalArgs":["sea",0.4,true],"reached":true},
	{"beat":2,"name":"pauseBgm","reached":true},
	{"beat":3,"name":"setBgmVolume","positionalArgs":[0.6,2],"reached":true},
	{"beat":4,"name":"playBgm","positionalArgs":["sea",0.2],"reached":true},
	{"beat":5,"name":"playBgm","positionalArgs":["shore"],"reached":true},
	{"beat":6,"name":"stopBgm","namedArgs":{"SECONDS":1.6},"reached":true},
	{"beat":7,"name":"stopBgm","positionalArgs":[0.5],"reached":true},
	{"beat":8,"name":"playBgm","positionalArgs":["future"],"reached":false}
	]}}`)
	all := r.Stage.Events
	for i, want := range []Music{
		{Seconds: .3}, {Track: "sea", Volume: .8, Loop: true}, {Track: "sea", Volume: .4, Loop: true},
		{Track: "sea", Volume: .4, Loop: true, Paused: true}, {Track: "sea", Volume: .6, Seconds: 2, Loop: true, Paused: true},
		{Track: "sea", Volume: .2, Loop: true}, {Track: "shore", Volume: .8, Loop: true}, {Seconds: 1.6}, {Seconds: .5}, {Seconds: .5},
	} {
		r.Stage.Events = all[:i]
		got := Reduce(&r, -1)
		if got.Music != want || len(got.Issues) != 0 {
			t.Fatalf("event %d => %+v", i, got)
		}
	}
}
func TestStageEffectMultisetAndStaleResults(t *testing.T) {
	r := stageJSON(t, `{"items":[{"kind":"line","speakerId":"A","text":"海"}],"stage":{"events":[
	{"name":"Shake","positionalArgs":[0.3],"atCurrent":true,"reached":true},
	{"name":"sHAke","namedArgs":{"strength":0.3,"seconds":0.4},"atCurrent":true,"reached":true},
	{"name":"flash","atCurrent":false,"reached":true},{"name":"playSe","positionalArgs":["sea"],"atCurrent":true,"reached":false}
	]}}`)
	shots := Reduce(&r, 0).Shots
	if len(shots) != 2 || shots[0] != shots[1] {
		t.Fatal(shots)
	}
	var b Baseline
	beat := BeatAt(&r, 0)
	check := func(beat Beat, events []Effect, latest bool, want ...Effect) {
		t.Helper()
		if got := b.Diff(beat, events, latest); !slices.Equal(got, want) {
			t.Fatalf("diff = %v, want %v", got, want)
		}
	}
	check(beat, shots[:1], true)
	check(beat, shots, true, shots[1])
	r.Stage.Events[0].Positional[0] = .6
	changed := Reduce(&r, 0).Shots
	check(beat, changed, false)
	check(beat, changed, true, changed[0])
	r.Items[0].LineNumber = 99
	check(BeatAt(&r, 0), changed, true)
	r.Items[0].SpeakerID = new("B")
	check(BeatAt(&r, 0), changed, true, changed...)
	b = Baseline{}
	check(beat, changed, true)
}

func TestStageMusicTransitions(t *testing.T) {
	old := Music{Track: "sea", Volume: .8}
	for _, tc := range []struct {
		goal        Music
		fileChanged bool
		want        MusicChange
	}{
		{old, false, MusicChange{FadeOut: .3}},
		{Music{Track: "sea", Volume: .5, Loop: true}, false, MusicChange{Volume: true, Loop: true, FadeOut: .3}},
		{Music{Track: "sea", Volume: .8, Paused: true}, false, MusicChange{Pause: true, FadeOut: .3}},
		{Music{Track: "shore", Volume: .8}, false, MusicChange{Replace: true, FadeOut: .3}},
		{old, true, MusicChange{Replace: true, FadeOut: .3}},
		{Music{Seconds: 1.75}, false, MusicChange{Replace: true, Volume: true, FadeOut: 1.75}},
	} {
		if got := CompareMusic(old, tc.goal, tc.fileChanged); got != tc.want {
			t.Errorf("%+v => %+v, want %+v", tc.goal, got, tc.want)
		}
	}
}
