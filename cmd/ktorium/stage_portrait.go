package main

import (
	"image"
	"math"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"golang.org/x/image/draw"
	"golang.org/x/image/math/f64"

	"ktorium/internal/stage"
)

// Mix premultiplied RGBA before compositing the slot over the scene. Two
// source-over draws with opacity .5 would let 25% of the background through.
var portraitDissolve = shader.MustCompile(`package main

var A, B, C, D vec4
var Weight vec4
var Brightness float

func inside(p vec2) float {
    inBounds := step(vec2(0), p) - step(vec2(1), p)
    return inBounds.x*inBounds.y
}

func Fragment(dst vec4, pos vec2) vec4 {
    a := (pos-A.xy)*A.zw
    b := (pos-B.xy)*B.zw
    ink := image0Sample(a*image0Size())*(inside(a)*Weight.x) +
        image1Sample(b*image1Size())*(inside(b)*Weight.y)
    if Weight.z > 0 {
        c := (pos-C.xy)*C.zw
        ink += image2Sample(c*image2Size())*(inside(c)*Weight.z)
    }
    if Weight.w > 0 {
        d := (pos-D.xy)*D.zw
        ink += image3Sample(d*image3Size())*(inside(d)*Weight.w)
    }
    return vec4(ink.rgb*Brightness,ink.a)
}
`)

// Reverse an interrupted A→B→A from the amount of A still on screen.
// Only four distinct images fit in a MyGo shader. On even faster changes
// fold the faintest outgoing contribution into the strongest one.
func (l *stageLayer) preparePortrait(next *stageSprite) {
	l.sprites = slices.DeleteFunc(l.sprites, func(old stageSprite) bool {
		if old.from == 0 {
			return true
		}
		if old.picture == next.picture && old.placement == next.placement && old.rise == 0 && next.rise == 0 && old.movedAt.IsZero() {
			next.from += old.from
			return true
		}
		return false
	})
	if len(l.sprites) < 4 {
		return
	}
	faint, strong := 0, 0
	for i, old := range l.sprites {
		if old.from < l.sprites[faint].from {
			faint = i
		}
		if old.from >= l.sprites[strong].from {
			strong = i
		}
	}
	l.sprites[strong].from += l.sprites[faint].from
	l.sprites = slices.Delete(l.sprites, faint, faint+1)
}

func (s *stageView) portraitBrightness(side int) float32 {
	if s.speakerSide != "" && s.speakerSide != stage.SideName(side) {
		return .8
	}
	return 1
}

func (s *stageView) portraitBounds(frame ui.Rect, side int, sprite stageSprite) ui.Rect {
	now := s.now
	aspect := float32(portraitSilhouetteAspect)
	if sprite.picture.bitmap != nil {
		w, h := sprite.picture.bitmap.Size()
		aspect = float32(w) / float32(h)
	}
	rect := portraitRect(frame, side, aspect, sprite.position(now))
	rect.Y += frame.H * sprite.rise * (1 - sprite.progress(now))
	pose := s.portraitFrame(side)
	scale := float32(pose.Scale)
	rect.X += frame.W*float32(pose.X) + rect.W*(1-scale)/2
	rect.Y += frame.H*float32(pose.Y) + rect.H*(1-scale)/2
	rect.W *= scale
	rect.H *= scale
	d := s.portraitMotion[side]
	if d.scale > 0 && d.scale != 1 {
		rect.X += rect.W * (1 - d.scale) / 2
		rect.Y += rect.H * (1 - d.scale) / 2
		rect.W *= d.scale
		rect.H *= d.scale
	}
	rect.X += d.x
	rect.Y += d.y
	return rect
}

func (s *stageView) blendPortraits(out *ui.Painter, frame ui.Rect, side int, sprites []stageSprite) bool {
	var rects [4]ui.Rect
	var images [4]*ui.Bitmap
	var weights [4]float32
	var box ui.Rect
	for i, sprite := range sprites {
		// Missing assets still draw their labels.
		if sprite.picture.bitmap == nil {
			return false
		}
		r := s.portraitBounds(frame, side, sprite)
		if r.W <= 0 || r.H <= 0 {
			return false
		}
		if i == 0 {
			box = r
		} else {
			x, y := min(box.X, r.X), min(box.Y, r.Y)
			box = ui.Rect{X: x, Y: y, W: max(box.X+box.W, r.X+r.W) - x, H: max(box.Y+box.H, r.Y+r.H) - y}
		}
		if sprite.picture.flip {
			r.X += r.W
			r.W = -r.W
		}
		rects[i], images[i], weights[i] = r, sprite.picture.bitmap, sprite.alpha(s.now)*float32(s.portraitFrame(side).Opacity)
	}
	// The images can have different aspect ratios, offsets and flips.
	if !out.Accelerated() && sprites[0].picture.pixels != nil {
		return s.layers[side+1].blend.draw(out, box, rects, sprites, weights, s.portraitBrightness(side))
	}
	uniforms := map[string]any{"Brightness": s.portraitBrightness(side), "Weight": weights}
	names := [4]string{"A", "B", "C", "D"}
	for i := range sprites {
		r := rects[i]
		uniforms[names[i]] = [4]float32{r.X - box.X, r.Y - box.Y, 1 / r.W, 1 / r.H}
	}
	portraitDissolve.Draw(out, box, shader.Options{Images: images, Uniforms: uniforms})
	return true
}

func portraitRGBA(img image.Image) *image.RGBA {
	b := img.Bounds()
	if rgba, ok := img.(*image.RGBA); ok && b.Min == (image.Point{}) && rgba.Stride == 4*b.Dx() {
		return rgba
	}
	pixels := image.NewRGBA(image.Rectangle{Max: b.Size()})
	draw.Draw(pixels, pixels.Bounds(), img, b.Min, draw.Src)
	return pixels
}

// The shader interpreter is too expensive for an entire portrait on a CPU.
// Most expressions share a pixel grid, so mix those bytes directly. Reuse a
// slot's buffers only while it is transitioning.
type portraitBuffer struct {
	pixels, scaled *image.RGBA
	bitmap         *ui.Bitmap
}

func (b *portraitBuffer) draw(out *ui.Painter, box ui.Rect, rects [4]ui.Rect, sprites []stageSprite, weights [4]float32, brightness float32) bool {
	size := sprites[0].picture.pixels.Bounds()
	aligned := true
	for i, sp := range sprites {
		if sp.picture.pixels == nil {
			return false
		}
		if rects[i] != rects[0] || sp.picture.pixels.Bounds() != size {
			aligned = false
		}
	}
	if !aligned {
		// Never allocate a surface as large as a zoomed or offstage portrait.
		scale := min(out.Scale(), 1536/max(box.W, box.H))
		size = image.Rect(0, 0, max(1, int(math.Round(float64(box.W*scale)))), max(1, int(math.Round(float64(box.H*scale)))))
		if b.scaled == nil || b.scaled.Bounds() != size {
			b.scaled = image.NewRGBA(size)
		}
	}
	if b.pixels == nil || b.pixels.Bounds() != size {
		b.pixels = image.NewRGBA(size)
	}
	dst := b.pixels.Pix
	if aligned && len(sprites) == 2 {
		// The usual case. Round only once to preserve identical pixels.
		left, right := sprites[0].picture.pixels.Pix, sprites[1].picture.pixels.Pix
		wa, wb := uint32(weights[0]*65536+.5), uint32(weights[1]*65536+.5)
		for j := range dst {
			dst[j] = byte((uint32(left[j])*wa + uint32(right[j])*wb + 32768) >> 16)
		}
	} else {
		clear(dst)
		for i, sp := range sprites {
			src := sp.picture.pixels
			if !aligned {
				r := rects[i]
				sx, sy := float64(size.Dx())/float64(box.W), float64(size.Dy())/float64(box.H)
				matrix := f64.Aff3{sx * float64(r.W) / float64(src.Rect.Dx()), 0, sx * float64(r.X-box.X), 0, sy * float64(r.H) / float64(src.Rect.Dy()), sy * float64(r.Y-box.Y)}
				clear(b.scaled.Pix)
				draw.ApproxBiLinear.Transform(b.scaled, matrix, src, src.Bounds(), draw.Src, nil)
				src = b.scaled
			}
			weight := uint32(weights[i]*65536 + .5)
			if weight == 0 {
				continue
			}
			for j, v := range src.Pix[:len(dst)] {
				dst[j] = byte(min(255, uint32(dst[j])+((uint32(v)*weight+32768)>>16)))
			}
		}
	}
	if b.bitmap == nil {
		b.bitmap = ui.NewBitmap(b.pixels)
	} else {
		b.bitmap.Update(b.pixels)
	}
	ink := uint8(brightness * 255)
	out.ImageRegion(b.bitmap, ui.Rect{}, box, ui.ImageOptions{FlipX: aligned && rects[0].W < 0, Tint: ui.RGB(ink, ink, ink)})
	return true
}
