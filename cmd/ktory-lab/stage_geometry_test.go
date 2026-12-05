package main

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func nearStage(a, b float32) bool { return math.Abs(float64(a-b)) < .01 }

func TestStagePortraitRect(t *testing.T) {
	cfg := defaultStageConfig()
	frame := ui.Rect{X: 10, Y: 20, W: 1000, H: 500}
	check := func(side int, id string, center, top, w, h float32) {
		t.Helper()
		r := portraitRect(frame, side, id, .5, cfg)
		if !nearStage(r.X+r.W/2, center) || !nearStage(r.Y, top) || !nearStage(r.W, w) || !nearStage(r.H, h) {
			t.Fatal(side, id, r)
		}
	}
	for i, center := range []float32{230, 510, 790} {
		check(i, "a", center, 40, 400, 800)
	}
	cfg.all = stagePlacement{scale: 150, vertical: -10}
	check(1, "a", 510, -10, 600, 1200)
	cfg.portraits["a"] = stagePlacement{scale: 80, vertical: 20, horizontal: -15}
	check(1, "a", 360, 90, 480, 960)
	check(1, "b", 510, -10, 600, 1200)
}

func TestStageBackgroundCrop(t *testing.T) {
	frame := ui.Rect{W: 960, H: 540}
	for _, tc := range []struct {
		dir        int
		w, h       float32
		start, end ui.Rect
	}{
		{panDown, 1600, 1200, ui.Rect{Y: 300, W: 1600, H: 900}, ui.Rect{W: 1600, H: 900}},
		{panUp, 1600, 1200, ui.Rect{W: 1600, H: 900}, ui.Rect{Y: 300, W: 1600, H: 900}},
		{panLeft, 1920, 540, ui.Rect{W: 960, H: 540}, ui.Rect{X: 960, W: 960, H: 540}},
		{panRight, 1920, 540, ui.Rect{X: 960, W: 960, H: 540}, ui.Rect{W: 960, H: 540}},
	} {
		pan := stagePan{true, tc.dir, 40}
		for _, test := range []struct {
			elapsed          time.Duration
			reduced, running bool
			t                float32
		}{
			{0, false, true, 0}, {time.Second / 10, false, true, .0025}, {20 * time.Second, false, true, .5},
			{40 * time.Second, false, false, 1}, {time.Hour, false, false, 1}, {30 * time.Second, true, false, 0},
		} {
			got, running := backgroundCrop(frame, tc.w, tc.h, pan, test.elapsed, test.reduced)
			x := tc.start.X + (tc.end.X-tc.start.X)*test.t
			y := tc.start.Y + (tc.end.Y-tc.start.Y)*test.t
			if running != test.running || !nearStage(got.X, x) || !nearStage(got.Y, y) || !nearStage(got.W, tc.start.W) || !nearStage(got.H, tc.start.H) {
				t.Fatal(tc, test, got, running)
			}
		}
	}
	pan := stagePan{true, panDown, 40}
	if r, move := backgroundCrop(frame, 1920, 1080, pan, time.Second, false); move || r != (ui.Rect{W: 1920, H: 1080}) {
		t.Fatal(r, move)
	}
	pan.direction = panLeft
	if r, move := backgroundCrop(frame, 1600, 1200, pan, time.Second, false); move || !nearStage(r.Y, 150) || r.X != 0 {
		t.Fatal(r, move)
	}
	pan.enabled = false
	if r, move := backgroundCrop(frame, 1600, 1200, pan, time.Second, false); move || !nearStage(r.Y, 150) {
		t.Fatal(r, move)
	}
}

func TestStageBackgroundClockFollowsIdentity(t *testing.T) {
	var layer stageLayer
	t0 := time.Unix(1, 0)
	first := stagePicture{id: "cliff"}
	layer.change(t0, first, true, .5, false)
	later := t0.Add(18 * time.Second)
	layer.change(later, first, true, .2, false)
	first.bitmap = new(ui.Bitmap) // edited file or a higher-resolution decode
	layer.change(later, first, true, .2, false)
	if len(layer.sprites) != 1 || layer.sprites[0].entered != t0 {
		t.Fatal(layer)
	}
	layer.change(later, stagePicture{id: "shore"}, true, .5, false)
	if len(layer.sprites) != 2 || layer.sprites[0].entered != t0 || layer.sprites[1].entered != later {
		t.Fatal(layer)
	}
}

func TestStageSettingsRebuildSilentBaseline(t *testing.T) {
	cfg := defaultStageConfig()
	s := stageView{cfg: cfg}
	r := stageJSON(t, `{"currentIndex":-1,"stage":{"events":[{"kind":"directive","name":"wave","reached":true,"atCurrent":true}]}}`)
	p := previewPane{lastReply: &r, current: -1}
	s.accept(&p, time.Time{}, false)
	cfg.aliases[7] = "wave"
	cfg.updateNames()
	s.accept(&p, time.Time{}, true)
	if len(s.target.Shots) != 1 || len(s.pulses) != 0 || s.baseline.counts[s.target.Shots[0]] != 1 {
		t.Fatal(s.target, s.baseline, s.pulses)
	}
	p.waiting = true
	s.accept(&p, time.Time{}, true)
	r.Stage.Events[0].Positional = []any{.6}
	r2 := r
	p.lastReply, p.waiting = &r2, false
	s.accept(&p, time.Time{}, false)
	if len(s.pulses) != 0 || s.baseline.counts[s.target.Shots[0]] != 1 {
		t.Fatal(s.baseline, s.pulses)
	}
	r3 := r
	r3.Stage.Events[0].Positional = []any{.8}
	p.lastReply = &r3
	s.accept(&p, time.Time{}, false)
	if len(s.pulses) != 1 || s.pulses[0].effect.Strength != .8 {
		t.Fatal(s.pulses)
	}
}

func TestStageReachedPortraitOrder(t *testing.T) {
	r := stageJSON(t, `{"stage":{"events":[
	{"beat":0,"kind":"directive","name":"portrait","positionalArgs":["b"],"reached":true},
	{"beat":1,"kind":"line","name":"portrait","positionalArgs":["a"],"reached":true},
	{"beat":2,"kind":"line","name":"portrait","positionalArgs":["b"],"reached":true},
	{"beat":3,"kind":"directive","name":"portrait","positionalArgs":["NONE"],"reached":true},
	{"beat":4,"kind":"line","name":"portrait","positionalArgs":["future"],"reached":false}
	]}}`)
	if ids := reduceStage(defaultStageConfig(), &r, -1).PortraitIDs; !slices.Equal(ids, []string{"b", "a"}) {
		t.Fatal(ids)
	}
}
