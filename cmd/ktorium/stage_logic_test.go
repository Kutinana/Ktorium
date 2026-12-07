package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func stageJSON(t *testing.T, data string) coreReply {
	t.Helper()
	var reply coreReply
	if err := json.Unmarshal([]byte(data), &reply); err != nil {
		t.Fatal(err)
	}
	return reply
}
func stageFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "stage", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}
func TestStageFixedTagsAndFolders(t *testing.T) {
	cfg := defaultStageConfig()
	cfg.folderText[0] = " 场景, art/bg 、 backgrounds ， , "
	cfg.updateFolders()
	if !slices.Equal(cfg.Folders["background"], []string{"场景", "art/bg", "backgrounds"}) {
		t.Fatal(cfg.Folders)
	}
	r := stageJSON(t, `{"stage":{"events":[
        {"name":"BG","reached":true,"namedArgs":{"ID":"Cliff","sEcOnDs":1.5}},
        {"name":"background","reached":true,"positionalArgs":["away"]},
        {"name":"se","reached":true,"atCurrent":true,"positionalArgs":["sea"]}]}}`)
	got := reduceStage(&r, -1)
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
		pan stagePan
	}{
		{"", stagePan{}}, {"sea", stagePan{}}, {"sea", stagePan{"down", 40}}, {"sea", stagePan{"right", 12}}, {"sea", stagePan{"right", 12}},
		{"hill", stagePan{}}, {"hill", stagePan{"up", 40}}, {"", stagePan{}}, {"", stagePan{}},
	} {
		r.Stage.Events = all[:i+1]
		got := reduceStage(&r, -1)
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
		got := reduceStage(&r, -1)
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
		got := reduceStage(&r, -1)
		if got.BackgroundChange || !slices.Equal(got.Issues, []stageIssue{{"invalid", "bg · 第 3 行：" + tc.want}}) {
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
		{"negative", `,"positionalArgs":[-1]`, 0, messages().StageArgumentNonnegative("seconds")},
		{"non-numeric", `,"namedArgs":{"seconds":"1"}`, 0, messages().StageArgumentNumber("seconds")},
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
			got := reduceStage(&r, -1)
			if tc.issue != "" {
				if got.Background != "sea" || got.BackgroundChange || !slices.Equal(got.Issues, []stageIssue{{"invalid", messages().StageInvalidTagLine("BGCLEAR", "2", tc.issue)}}) {
					t.Fatalf("got %+v", got)
				}
				return
			}
			if got.Background != "" || !got.BackgroundChange || got.BackgroundSeconds != tc.seconds || got.Transition != "fade" ||
				got.Pan != (stagePan{}) || got.PanStopped || got.Before.Background != "sea" || got.Before.Pan.direction != "down" ||
				got.Portraits[2].id != "a" || len(got.Shots) != 0 || len(got.Issues) != 0 {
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
	first := reduceStage(&r, 0)
	if first.Portraits[2] != (stagePortrait{"phos", stagePlacement{-3, 8, 110}}) || first.SpeakerSide != "right" {
		t.Fatal(first)
	}
	r.Stage.Events = all
	next := reduceStage(&r, 1)
	if next.Portraits[2].id != "" || next.Portraits[1] != (stagePortrait{"phos", stagePlacement{scale: 100}}) || next.SpeakerSide != "center" {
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
			target := reduceStage(&r, -1)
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
	got := reduceStage(&r, -1)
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
		got := reduceStage(&r, test.current)
		if [3]string{got.Portraits[0].id, got.Portraits[1].id, got.Portraits[2].id} != test.want || got.SpeakerSide != test.speaking {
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
	for i, want := range []stageMusic{
		{Seconds: .3}, {Track: "sea", Volume: .8}, {Track: "sea", Volume: .4, Loop: true},
		{Track: "sea", Volume: .4, Loop: true, Paused: true}, {Track: "sea", Volume: .6, Seconds: 2, Loop: true, Paused: true},
		{Track: "sea", Volume: .2}, {Track: "shore", Volume: .8}, {Seconds: 1.6}, {Seconds: .5}, {Seconds: .5},
	} {
		r.Stage.Events = all[:i]
		got := reduceStage(&r, -1)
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
	shots := reduceStage(&r, 0).Shots
	if len(shots) != 2 || shots[0] != shots[1] {
		t.Fatal(shots)
	}
	var b stageBaseline
	beat := stageBeatAt(&r, 0)
	check := func(beat stageBeat, events []stageEffect, latest bool, want ...stageEffect) {
		t.Helper()
		if got := b.diff(beat, events, latest); !slices.Equal(got, want) {
			t.Fatalf("diff = %v, want %v", got, want)
		}
	}
	check(beat, shots[:1], true)
	check(beat, shots, true, shots[1])
	r.Stage.Events[0].Positional[0] = .6
	changed := reduceStage(&r, 0).Shots
	check(beat, changed, false)
	check(beat, changed, true, changed[0])
	r.Items[0].LineNumber = 99
	check(stageBeatAt(&r, 0), changed, true)
	r.Items[0].SpeakerID = new("B")
	check(stageBeatAt(&r, 0), changed, true, changed...)
	b = stageBaseline{}
	check(beat, changed, true)
}

func TestStageFolderPrecedence(t *testing.T) {
	dir := t.TempDir()
	cfg := defaultStageConfig()
	for _, test := range []struct {
		kind, id string
		expected []string
	}{
		{"music", "sub/sea", []string{"audio/sub/sea.ogg", "audio/sub/sea.mp3", "audio/sub/sea.wav", "bgm/sub/sea.ogg", "bgm/sub/sea.mp3", "bgm/sub/sea.wav"}},
		{"portrait", "person", []string{"portraits/person.webp", "portraits/person.png", "portraits/person.jpg", "portraits/person.jpeg"}},
		{"sound", "sea.ogg", []string{"audio/sea.ogg", "se/sea.ogg"}},
	} {
		p := stageCandidates(dir, cfg, stageResource{test.kind, test.id})
		for i := range test.expected {
			test.expected[i] = filepath.Join(dir, test.expected[i])
		}
		if !slices.Equal(p, test.expected) {
			t.Fatal(p)
		}
	}
	for _, name := range []string{"bgm/sub/sea.ogg", "audio/sub/sea.wav", "audio/sub/sea.mp3"} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, stageFixture(t, "wave.wav"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	r := stageResource{"music", "sub/sea"}
	if got := locateStageResource(dir, cfg, r).file.path; got != filepath.Join(dir, "audio", "sub", "sea.mp3") {
		t.Fatal(got)
	}
	if got := locateStageResource("", cfg, r); got.file.path != "" || !strings.Contains(got.issue, "先保存") {
		t.Fatal(got)
	}
}

func TestStageMusicTransitions(t *testing.T) {
	old := stageMusic{Track: "sea", Volume: .8}
	for _, tc := range []struct {
		goal        stageMusic
		fileChanged bool
		want        stageMusicChange
	}{
		{old, false, stageMusicChange{fadeOut: .3}},
		{stageMusic{Track: "sea", Volume: .5, Loop: true}, false, stageMusicChange{volume: true, loop: true, fadeOut: .3}},
		{stageMusic{Track: "sea", Volume: .8, Paused: true}, false, stageMusicChange{pause: true, fadeOut: .3}},
		{stageMusic{Track: "shore", Volume: .8}, false, stageMusicChange{replace: true, fadeOut: .3}},
		{old, true, stageMusicChange{replace: true, fadeOut: .3}},
		{stageMusic{Seconds: 1.75}, false, stageMusicChange{replace: true, volume: true, fadeOut: 1.75}},
	} {
		if got := compareStageMusic(old, tc.goal, tc.fileChanged); got != tc.want {
			t.Errorf("%+v => %+v, want %+v", tc.goal, got, tc.want)
		}
	}
}
