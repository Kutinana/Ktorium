package main

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func nearStage(a, b float32) bool { return math.Abs(float64(a-b)) < .01 }

func TestStageFrame(t *testing.T) {
	const width, toolbar = 1134, 72
	const top = toolbar + 8
	for _, ratio := range []struct {
		name   string
		aspect float32
	}{{"16:9", 16. / 9}, {"16:10", 16. / 10}, {"4:3", 4. / 3}} {
		aspect := ratio.aspect
		fullWidth := float32(width - 2*previewSide)
		// At this height the left and upper placements have equal picture widths.
		column := stageButtonColumn(width, 0)
		sideWidth := 2*(column.X-8) - width
		crossover := top + sideWidth/aspect + 28 - column.Y + 8
		for _, tc := range []struct {
			name                       string
			height, errorHeight, wantW float32
			atTop                      bool
		}{
			{"tall", 1450, 0, fullWidth, false},
			{"short", 500, 0, (500 - 12 - top - 28) * aspect, true},
			{"beside", crossover - 1, 0, sideWidth, false},
			{"above", crossover + 1, 0, sideWidth + aspect, true},
			{"above with error bar", crossover + 33, 32, sideWidth + aspect, true},
		} {
			t.Run(ratio.name+"/"+tc.name, func(t *testing.T) {
				bottom := tc.height - tc.errorHeight
				buttons := stageButtonColumn(width, bottom)
				f := stageFrame(width, tc.height, toolbar, tc.errorHeight, aspect, buttons)
				statusBottom := f.Y + f.H + 28
				if !nearStage(f.W, tc.wantW) || !nearStage(f.H*aspect, f.W) || !nearStage(2*f.X+f.W, width) ||
					f.X < previewSide || f.Y < top || statusBottom > bottom-12+.001 {
					t.Fatalf("frame %+v, want width %.2f inside y=%.2f..%.2f including status", f, tc.wantW, float32(top), bottom-12)
				}
				if tc.atTop && !nearStage(f.Y, top) || !tc.atTop && !nearStage(f.Y-top, bottom-12-statusBottom) {
					t.Fatalf("frame %+v has incorrect vertical alignment", f)
				}
				if f.X+f.W > buttons.X-8+.001 && statusBottom > buttons.Y-8+.001 {
					t.Fatalf("frame %+v and status strip overlap button clearance %+v", f, buttons)
				}
			})
		}
	}
}

func TestStageFrameStatusAloneNeedsClearance(t *testing.T) {
	// The centered picture clears the buttons at this height, but its strip doesn't.
	height := float32(776) - stageButtonColumn(1134, 0).Y
	buttons := stageButtonColumn(1134, height)
	f := stageFrame(1134, height, 72, 0, 16./9, buttons)
	if f.X != 28 || f.W != 1078 || f.Y != 80 || f.Y+f.H+28 > buttons.Y-8 {
		t.Fatal(f, buttons)
	}
}

func TestStageFrameWithoutRoom(t *testing.T) {
	for _, size := range [][2]float32{{56, 500}, {500, 120}, {100, 145}} {
		w, h := size[0], size[1]
		if f := stageFrame(w, h, 72, 0, 16./9, stageButtonColumn(w, h)); f != (ui.Rect{}) {
			t.Fatal(size, f)
		}
	}
}

func TestStagePortraitRect(t *testing.T) {
	frame := ui.Rect{X: 10, Y: 20, W: 1000, H: 500}
	for _, tc := range []struct {
		side                int
		placement           stagePlacement
		center, top, height float32
	}{
		{0, stagePlacement{Scale: 100}, 230, 40, 800}, {1, stagePlacement{Scale: 100}, 510, 40, 800}, {2, stagePlacement{Scale: 100}, 790, 40, 800},
		{2, stagePlacement{X: -15, Y: 8, Scale: 110}, 640, 80, 880},
	} {
		r := portraitRect(frame, tc.side, .5, tc.placement)
		if !nearStage(r.X+r.W/2, tc.center) || !nearStage(r.Y, tc.top) || !nearStage(r.H, tc.height) || !nearStage(r.W, tc.height/2) {
			t.Fatal(r)
		}
	}
}

func TestStageBackgroundCrop(t *testing.T) {
	frame := ui.Rect{W: 960, H: 540}
	for _, tc := range []struct {
		dir        string
		w, h       float32
		start, end ui.Rect
	}{
		{"down", 1600, 1200, ui.Rect{Y: 300, W: 1600, H: 900}, ui.Rect{W: 1600, H: 900}},
		{"up", 1600, 1200, ui.Rect{W: 1600, H: 900}, ui.Rect{Y: 300, W: 1600, H: 900}},
		{"left", 1920, 540, ui.Rect{W: 960, H: 540}, ui.Rect{X: 960, W: 960, H: 540}},
		{"right", 1920, 540, ui.Rect{X: 960, W: 960, H: 540}, ui.Rect{W: 960, H: 540}},
	} {
		pan := stagePan{Direction: tc.dir, Seconds: 40}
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
	pan := stagePan{Direction: "down", Seconds: 40}
	if r, move := backgroundCrop(frame, 1920, 1080, pan, time.Second, false); move || r != (ui.Rect{W: 1920, H: 1080}) {
		t.Fatal(r, move)
	}
	pan.Direction = "left"
	if r, move := backgroundCrop(frame, 1600, 1200, pan, time.Second, false); move || !nearStage(r.Y, 150) || r.X != 0 {
		t.Fatal(r, move)
	}
	pan = stagePan{}
	if r, move := backgroundCrop(frame, 1600, 1200, pan, time.Second, false); move || !nearStage(r.Y, 150) {
		t.Fatal(r, move)
	}
}

func TestStageBackgroundClockChangesAndFreeze(t *testing.T) {
	s := stageView{frame: ui.Rect{W: 960, H: 540}}
	start := time.Unix(1, 0)
	update := func(bg, dir string, seconds float64, elapsed time.Duration) stagePanMotion {
		s.target.Background, s.target.PanStopped = bg, dir == "none"
		if !s.target.PanStopped {
			s.target.Pan = stagePan{Direction: dir, Seconds: seconds}
		}
		s.updatePictures(start.Add(elapsed), false, false, false, 1)
		sprites := s.layers[0].sprites
		return sprites[len(sprites)-1].pan
	}
	pan := update("sea", "down", 40, 0)
	if pan.started != start || update("sea", "down", 40, 10*time.Second) != pan {
		t.Fatal("identical target restarted pan")
	}
	frozen := update("sea", "none", 40, 20*time.Second)
	for _, at := range []time.Duration{20 * time.Second, 30 * time.Second, time.Hour} {
		crop, move := frozen.crop(s.frame, 1600, 1200, start.Add(at), false)
		if move || !nearStage(crop.Y, 150) {
			t.Fatal(crop, move)
		}
	}
	for i, tc := range []struct {
		bg, dir string
		seconds float64
	}{{"sea", "down", 40}, {"sea", "down", 20}, {"sea", "up", 20}, {"hill", "up", 20}} {
		elapsed := time.Hour + time.Duration(i)*time.Second
		if clock := update(tc.bg, tc.dir, tc.seconds, elapsed); clock.started != start.Add(elapsed) || !clock.stopped.IsZero() {
			t.Fatal(tc, clock)
		}
	}
	if r, moving := backgroundCrop(s.frame, 1600, 1200, stagePan{Direction: "up", Seconds: 0}, 0, false); moving || r.Y != 300 {
		t.Fatal(r, moving)
	}
}

func TestStagePortraitMovesWithoutFading(t *testing.T) {
	var layer stageLayer
	start := time.Unix(1, 0)
	pic := stagePicture{id: "phos"}
	layer.change(start, pic, false, 0, stagePlacement{Scale: 100}, false, false)
	now := start.Add(time.Second)
	target := stagePlacement{X: 8, Y: -4, Scale: 110}
	layer.change(now, pic, false, 0, target, false, false)
	mid := now.Add(150 * time.Millisecond)
	pic.bitmap = new(ui.Bitmap)
	layer.change(mid, pic, false, 0, target, false, false)
	if len(layer.sprites) != 1 {
		t.Fatal(layer)
	}
	sprite := layer.sprites[0]
	if sprite.position(mid) != (stagePlacement{X: 4, Y: -2, Scale: 105}) || sprite.position(now.Add(300*time.Millisecond)) != target || sprite.alpha(mid) != 1 {
		t.Fatal(sprite)
	}
}

func TestStageSettingsRebuildSilentBaseline(t *testing.T) {
	cfg := defaultStageConfig()
	s := stageView{cfg: cfg}
	r := stageJSON(t, `{"currentIndex":-1,"stage":{"events":[{"kind":"directive","name":"shake","reached":true,"atCurrent":true}]}}`)
	p := previewPane{lastReply: &r, current: -1, active: true}
	s.accept(&p, time.Time{}, false)
	s.accept(&p, time.Time{}, true)
	if len(s.target.Shots) != 1 || len(s.pulses) != 0 || s.baseline.Count(s.target.Shots[0]) != 1 {
		t.Fatal(s.target, s.baseline, s.pulses)
	}
	p.waiting = true
	s.accept(&p, time.Time{}, true)
	r.Stage.Events[0].Positional = []any{.6}
	r2 := r
	p.lastReply, p.waiting = &r2, false
	s.accept(&p, time.Time{}, false)
	if len(s.pulses) != 0 || s.baseline.Count(s.target.Shots[0]) != 1 {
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
