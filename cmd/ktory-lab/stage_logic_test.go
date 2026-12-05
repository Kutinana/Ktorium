package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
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
func TestStageConfigDefaultsMergeAndTypes(t *testing.T) {
	defaults := defaultStageConfig()
	cfg, err := parseStageConfig([]byte(`{}`))
	if err != nil || !reflect.DeepEqual(cfg, defaults) || len(cfg.Tags) != 11 || cfg.Aspect != "16:9" {
		t.Fatalf("default config %+v, %v", cfg, err)
	}
	cfg, err = parseStageConfig([]byte(`{"aspect":"4:3","folders":{"sound":[]},"tags":{
		"bG":null, "SHAKE":{"effect":"shake","params":["SECONDS","Strength"],"names":{"POWER":"strength","seconds":"strength"}},
		"switchBgImage":{"effect":"background","params":["ID"]}
	}}`))
	if err != nil || cfg.Tags["bg"] != nil || cfg.Tags["background"] == nil || cfg.Tags["switchbgimage"].Effect != "background" || len(cfg.Folders["sound"]) != 0 || !slices.Equal(cfg.Folders["music"], []string{"audio", "bgm"}) {
		t.Fatalf("merge = %+v, %v", cfg, err)
	}
	r := stageJSON(t, `{"stage":{"events":[
		{"beat":0,"name":"BG","reached":true},{"beat":0,"name":"resetClock","reached":true},
		{"beat":0,"name":"SwitchBGImage","positionalArgs":["MiXeD"],"reached":true},
		{"beat":1,"name":"ShAkE","namedArgs":{"pOwEr":0.6,"SECONDS":1.5},"reached":true,"atCurrent":true}
	]}}`)
	target := reduceStage(cfg, &r, -1)
	if len(target.Issues) != 0 || target.Background != "MiXeD" || len(target.Shots) != 1 || target.Shots[0].Seconds != 1.5 || target.Shots[0].Strength != .6 {
		t.Fatalf("bindings: %+v", target)
	}
	for _, test := range []struct{ data, line string }{
		{"{\n\"aspect\":\"4:3\",\n\"folders\":false}", "第 3 行"},
		{"{\n\"folders\": {\"music\":[\nnull]}}", "第 3 行"},
		{"{\n\"tags\": {\n\"bg\":{\"effect\":123}}}", "第 3 行"},
		{"{\n\"tags\": {\"se\":{\"effect\":\"playSound\",\"params\":null}}}", "第 2 行"},
		{"{\n\"tags\":{\"se\":{\"effect\":\"bad\"}}}", "第 2 行"},
		{"{\n\"aspect\":\"0:1\"}", "第 2 行"},
		{"{\n\"aspect\":}", "第 2 行"},
		{"null", "第 1 行"},
	} {
		got, err := parseStageConfig([]byte(test.data))
		if !reflect.DeepEqual(got, defaults) || err == nil || !strings.Contains(err.Error(), test.line) {
			t.Errorf("%s => %+v %v", test.data, got, err)
		}
	}
}
func TestStageEventValidationAndDefaults(t *testing.T) {
	cfg := defaultStageConfig()
	for _, test := range []struct{ name, args, reason string }{
		{"bg", "[]", "缺少参数 id"}, {"playBgm", "[]", "缺少参数 track"}, {"setBgmVolume", "[]", "缺少参数 volume"},
		{"portrait", `["p","north"]`, "side"}, {"playSe", `[false]`, "id"}, {"shake", `[1.1]`, "strength"},
		{"playBgm", `["bgm",1,"true"]`, "loop"}, {"flash", `[-1]`, "seconds"}, {"shake", `["0.5"]`, "strength"},
		{"pauseBgm", `[1]`, "位置参数"},
	} {
		t.Run(test.name+test.args, func(t *testing.T) {
			r := stageJSON(t, `{"stage":{"events":[{"kind":"directive","lineNumber":17,"reached":true,"atCurrent":true,"name":"`+test.name+`","positionalArgs":`+test.args+`}]}}`)
			target := reduceStage(cfg, &r, -1)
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
	{"name":"se","reached":true,"atCurrent":true,"namedArgs":{"ID":"Sea.OGG"}}]}}`)
	got := reduceStage(cfg, &r, -1)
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
		got := reduceStage(defaultStageConfig(), &r, test.current)
		if got.Portraits != test.want || got.SpeakerSide != test.speaking {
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
	{"beat":6,"name":"stopBgm","namedArgs":{"FADE":1.6},"reached":true},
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
		got := reduceStage(defaultStageConfig(), &r, -1)
		if got.Music != want || len(got.Issues) != 0 {
			t.Fatalf("event %d => %+v", i, got)
		}
	}
}
func TestStageEffectMultisetAndStaleResults(t *testing.T) {
	r := stageJSON(t, `{"items":[{"kind":"line","speakerId":"A","text":"海"}],"stage":{"events":[
	{"name":"Shake","positionalArgs":[0.3],"atCurrent":true,"reached":true},
	{"name":"sHAke","namedArgs":{"strength":0.3,"seconds":0.4},"atCurrent":true,"reached":true},
	{"name":"flash","atCurrent":false,"reached":true},{"name":"se","positionalArgs":["sea"],"atCurrent":true,"reached":false}
	]}}`)
	cfg := defaultStageConfig()
	shots := reduceStage(cfg, &r, 0).Shots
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
	changed := reduceStage(cfg, &r, 0).Shots
	check(beat, changed, false)
	check(beat, changed, true, changed[0])
	r.Items[0].LineNumber = 99
	check(stageBeatAt(&r, 0), changed, true)
	r.Items[0].SpeakerID = new("B")
	check(stageBeatAt(&r, 0), changed, true, changed...)
	b = stageBaseline{}
	check(beat, changed, true)
}

func TestStageFolderPrecedenceAndTemplate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, stageConfigName)
	if err := createStageTemplate(path); err != nil {
		t.Fatal(err)
	}
	if err := createStageTemplate(path); !errors.Is(err, os.ErrExist) {
		t.Fatalf("overwrote template: %v", err)
	}
	data, _ := os.ReadFile(path)
	if cfg, err := parseStageConfig(data); err != nil || !reflect.DeepEqual(cfg, defaultStageConfig()) || !strings.Contains(string(data), `"tags": {}`) {
		t.Fatalf("%s, %v", data, err)
	}
	base, file := findStageConfig(filepath.Join(dir, "book", "chapter", "script.ktr"))
	if base != dir || file.path != path {
		t.Fatal(base, file)
	}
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
