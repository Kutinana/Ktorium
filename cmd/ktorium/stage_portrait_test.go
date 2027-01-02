package main

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Probe the rendered pixels, not just the two animation curves. Drawing two
// half-transparent images in succession exposes a quarter of the backdrop.
func TestStagePortraitDissolve(t *testing.T) {
	t.Run("software", func(t *testing.T) { checkStagePortraitDissolve(t, true) })
	t.Run("shader", func(t *testing.T) { checkStagePortraitDissolve(t, false) })
}

func checkStagePortraitDissolve(t *testing.T, software bool) {
	makeActor := func(id string, ink color.NRGBA) stagePicture {
		img := image.NewNRGBA(image.Rect(0, 0, 64, 128))
		draw.Draw(img, img.Bounds(), image.NewUniform(ink), image.Point{}, draw.Src)
		pic := stagePicture{id: id, bitmap: ui.NewBitmap(img)}
		if software {
			pic.pixels = portraitRGBA(img)
		}
		return pic
	}
	a := makeActor("hero", color.NRGBA{240, 160, 60, 255})
	b := makeActor("hero_smile", color.NRGBA{60, 160, 240, 255})
	c := makeActor("hero_think", color.NRGBA{180, 160, 120, 255})
	var s stageView
	s.now = time.Unix(1, 0)
	p := &previewPane{}
	tt := ui.NewTester(func(ctx *ui.Context) {
		ui.Box(ctx).Fill().Draw(func(out *ui.Painter, r ui.Rect) {
			out.Fill(r, ui.RGB(0, 0, 0), 0)
			s.drawScene(out, p, r)
		})
	}, 160, 100)
	change := func(pic stagePicture) {
		s.layers[1].change(s.now, pic, false, 0, stagePlacement{Scale: 100}, false, false)
	}
	check := func(ms int, r, g, b int) {
		t.Helper()
		s.now = s.now.Add(time.Duration(ms) * time.Millisecond)
		change(s.layers[1].target)
		tt.Frame()
		got := tt.Image().RGBAAt(35, 25)
		abs := func(n int) int { return max(n, -n) }
		if abs(int(got.R)-r) > 2 || abs(int(got.G)-g) > 2 || abs(int(got.B)-b) > 2 {
			t.Errorf("at %v: pixel %v, want (%d,%d,%d)", s.now.Sub(time.Unix(1, 0)), got, r, g, b)
		}
	}
	change(a)
	check(150, 120, 80, 30)
	check(150, 240, 160, 60)
	change(b)
	check(0, 240, 160, 60)
	check(75, 150, 160, 150)
	check(75, 60, 160, 240)
	change(a)
	check(75, 150, 160, 150)
	change(b)
	check(0, 150, 160, 150)
	check(75, 105, 160, 195)
	change(c)
	check(75, 143, 160, 158)
	check(75, 180, 160, 120)
	s.speakerSide = "right"
	change(a)
	check(75, 168, 128, 72)
	check(75, 192, 128, 48)
	s.speakerSide = ""
	change(stagePicture{})
	check(125, 120, 80, 30)
	check(125, 0, 0, 0)
	// Half-covered hair edges stay half-covered all the way through the swap.
	change(makeActor("veil", color.NRGBA{240, 160, 60, 128}))
	check(300, 120, 80, 30)
	change(makeActor("veil_smile", color.NRGBA{60, 160, 240, 128}))
	check(75, 75, 80, 75)
	check(75, 30, 80, 120)
	flipped := a
	flipped.flip = true
	change(flipped)
	check(75, 135, 120, 90)
	check(75, 240, 160, 60)
}

func TestStagePortraitDissolveRapidChanges(t *testing.T) {
	var layer stageLayer
	now := time.Unix(1, 0)
	for i, id := range []string{"a", "b", "a", "c", "d", "e", "f", "g"} {
		layer.change(now, stagePicture{id: id}, false, 0, stagePlacement{Scale: 100}, false, false)
		if i == 0 {
			now = now.Add(time.Second)
		}
		now = now.Add(20 * time.Millisecond)
		var total float32
		for _, sprite := range layer.sprites {
			total += sprite.alpha(now)
		}
		if len(layer.sprites) > 4 || total < .99999 || total > 1.00001 {
			t.Fatalf("change to %q left %d images with total weight %f", id, len(layer.sprites), total)
		}
	}
}

func TestStagePortraitDissolvePendingDecode(t *testing.T) {
	var s stageView
	now := time.Unix(1, 0)
	s.frame = ui.Rect{W: 160, H: 100}
	l := &s.layers[1]
	old := stagePicture{id: "hero", bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 8, 8)))}
	l.change(now, old, false, 0, stagePlacement{Scale: 100}, true, true)
	file := stageFile{path: "pending"}
	s.expressions[0] = "hero_happy"
	s.locations = map[stageResource]stageLocation{{"portrait", "hero_happy"}: {file: file}}
	entry := &stageAsset{done: make(chan struct{})}
	s.assets.cache = map[stageAssetKey]*stageAsset{{file, "portrait", 1024, 1024}: entry}
	if moving, _ := s.updatePictures(now, true, true, false, 1); !moving || l.target != old {
		t.Fatal("scrubbing replaced a visible expression with a pending placeholder")
	}
	entry.image = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 8, 8)))
	close(entry.done)
	s.updatePictures(now, true, true, false, 1)
	if l.target.bitmap != entry.image || len(l.sprites) != 1 {
		t.Fatal("decoded expression was not shown immediately in reduced motion")
	}
}
