package stage

import (
	"context"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"time"

	"github.com/egoist/mygo/audio"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

type DecodedAsset struct {
	Image    image.Image
	Sound    *audio.Sound
	Duration time.Duration
}

// Release the file before scaling the image into a preview or thumbnail.
func readMedia(ctx context.Context, path, kind string) (DecodedAsset, error) {
	file, err := openMedia(path)
	if err != nil {
		return DecodedAsset{}, err
	}
	defer file.Close()
	reader := decodeReader{ctx, file}
	if kind == "duration" || kind == "sound" {
		decoder, _, err := audio.NewDecoder(reader)
		if err != nil {
			return DecodedAsset{}, err
		}
		if kind == "sound" {
			sound, err := audio.ReadSound(decoder)
			return DecodedAsset{Sound: sound}, err
		}
		if decoder.Len() <= 0 {
			return DecodedAsset{}, nil
		}
		duration := time.Duration(float64(time.Second) * float64(decoder.Len()) / float64(decoder.SampleRate()))
		return DecodedAsset{Duration: duration}, nil
	}
	img, _, err := image.Decode(reader)
	if err != nil {
		return DecodedAsset{}, err
	}
	return DecodedAsset{Image: img}, nil
}

func DecodeAsset(ctx context.Context, path, kind string, width, height int) (DecodedAsset, error) {
	asset, err := readMedia(ctx, path, kind)
	if err != nil || asset.Image == nil {
		return asset, err
	}
	if ctx.Err() != nil {
		return DecodedAsset{}, nil
	}
	img := asset.Image
	b := img.Bounds()
	switch kind {
	case "portrait-avatar":
		img = ScaleThumbnail(ctx, img, AvatarBounds(b), width, height)
	case "asset-background", "asset-portrait":
		crop := assetCrop(b, width, height, kind == "asset-portrait")
		img = ScaleThumbnail(ctx, img, crop, width, height)
	default:
		widthRatio, heightRatio := float64(width)/float64(b.Dx()), float64(height)/float64(b.Dy())
		ratio := min(widthRatio, heightRatio)
		if kind == "background" || kind == "cg" {
			ratio = max(widthRatio, heightRatio) // cover includes the part that pans into view
		}
		width, height := max(1, int(float64(b.Dx())*ratio)), max(1, int(float64(b.Dy())*ratio))
		if kind == "portrait-tile" || kind == "asset-preview" {
			img = ScaleThumbnail(ctx, img, b, width, height)
		} else if ratio < 1 {
			dst := image.NewRGBA(image.Rect(0, 0, width, height))
			draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
			img = dst
		}
	}
	return DecodedAsset{Image: img}, nil
}

func AvatarBounds(b image.Rectangle) image.Rectangle {
	top := b.Min.Y + int(float64(b.Dy())*.08)
	side := max(1, int(float64(b.Dx())*.60))
	left := b.Min.X + (b.Dx()-side)/2
	return image.Rect(left, top, left+side, top+side)
}

func ScaleThumbnail(ctx context.Context, src image.Image, crop image.Rectangle, width, height int) image.Image {
	// Each pass reduces either axis by at most half, so fine source details
	// contribute to the thumbnail instead of falling between bilinear samples.
	for crop.Dx() > 2*width || crop.Dy() > 2*height {
		if ctx.Err() != nil {
			return nil
		}
		w := max(min(width, crop.Dx()), (crop.Dx()+1)/2)
		h := max(min(height, crop.Dy()), (crop.Dy()+1)/2)
		next := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.ApproxBiLinear.Scale(next, next.Bounds(), src, crop, draw.Src, nil)
		src, crop = next, next.Bounds()
	}
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, crop, draw.Src, nil)
	return dst
}

func assetCrop(bounds image.Rectangle, width, height int, top bool) image.Rectangle {
	w, h := bounds.Dx(), bounds.Dy()
	if w*height > h*width {
		w = max(1, h*width/height)
	} else {
		h = max(1, w*height/width)
	}
	x, y := bounds.Min.X+(bounds.Dx()-w)/2, bounds.Min.Y
	if !top {
		y += (bounds.Dy() - h) / 2
	}
	return image.Rect(x, y, x+w, y+h)
}

// Reading stops promptly when a scrolling thumbnail leaves the viewport.
type decodeReader struct {
	ctx    context.Context
	reader io.ReadSeeker
}

func (r decodeReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}

func (r decodeReader) Seek(offset int64, whence int) (int64, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Seek(offset, whence)
}
