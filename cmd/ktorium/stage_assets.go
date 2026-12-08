package main

import (
	"context"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

type stageFile struct {
	path     string
	modified time.Time
	size     int64
}

func existingStageFile(path string) stageFile {
	info, err := os.Stat(path)
	if err == nil && info.Mode().IsRegular() {
		return stageFile{path, info.ModTime(), info.Size()}
	}
	return stageFile{}
}

type stageResource struct{ kind, id string }

func stageCandidates(base string, cfg *stageConfig, r stageResource) []string {
	if base == "" || r.id == "" || !filepath.IsLocal(filepath.FromSlash(r.id)) {
		return nil
	}
	ext := []string{""}
	if filepath.Ext(r.id) == "" {
		ext = stageExtensions(r.kind)
	}
	var paths []string
	for _, dir := range cfg.Folders[r.kind] {
		for _, suffix := range ext {
			paths = append(paths, filepath.Join(base, dir, filepath.FromSlash(r.id)+suffix))
		}
	}
	return paths
}

func stageExtensions(kind string) []string {
	if kind == "music" || kind == "sound" {
		return []string{".ogg", ".mp3", ".wav"}
	}
	return []string{".webp", ".png", ".jpg", ".jpeg"}
}

type stageLocation struct {
	file  stageFile
	issue string
}

func locateStageResource(base string, cfg *stageConfig, r stageResource) stageLocation {
	paths := stageCandidates(base, cfg, r)
	for _, path := range paths {
		if file := existingStageFile(path); file.path != "" {
			return stageLocation{file: file}
		}
	}
	detail := strings.Join(paths, "、")
	if base == "" {
		detail = messages().StageSaveForAssets()
	} else if len(paths) == 0 {
		detail = messages().StageNoAssetPaths()
	}
	return stageLocation{issue: r.id + " · " + detail}
}

// Worker results become immutable when done closes. The UI never waits for a
// decoder. Dropping a view cancels queued jobs and releases its cache.
type stageAssetKey struct {
	file          stageFile
	kind          string
	width, height int
}

func thumbnailKey(c *ui.Context, file stageFile, kind string, width, height float32) stageAssetKey {
	scale := float64(c.PixelScale())
	return stageAssetKey{file: file, kind: kind,
		width: max(1, int(math.Ceil(float64(width)*scale))), height: max(1, int(math.Ceil(float64(height)*scale)))}
}

type stageAsset struct {
	cancel   context.CancelFunc
	duration time.Duration
	done     chan struct{}
	image    *ui.Bitmap
	sound    *audio.Sound
	err      error
	used     uint64
}
type stageAssets struct {
	ctx        context.Context
	cancel     context.CancelFunc
	cache      map[stageAssetKey]*stageAsset
	workers    chan struct{}
	tick       uint64
	frameStart uint64
	onReady    func()
	recovery   *draftRecovery
}

func (a *stageAssets) get(key stageAssetKey) (*stageAsset, bool) {
	if a.cache == nil {
		a.ctx, a.cancel = context.WithCancel(context.Background())
		a.cache = make(map[stageAssetKey]*stageAsset)
		a.workers = make(chan struct{}, 2)
	}
	a.tick++
	entry := a.cache[key]
	if entry == nil {
		ctx, cancel := context.WithCancel(a.ctx)
		entry = &stageAsset{done: make(chan struct{}), cancel: cancel}
		a.cache[key] = entry
		workers, notify, recovery := a.workers, a.onReady, a.recovery
		go func() {
			defer recovery.recoverPanic("stage asset decode")
			defer cancel()
			decodeStageAsset(ctx, workers, key, entry)
			if notify != nil && ctx.Err() == nil {
				notify()
			}
		}()
	}
	entry.used = a.tick
	select {
	case <-entry.done:
		return entry, true
	default:
		return nil, false
	}
}

func (a *stageAssets) trim() {
	// Evict the least recently used completed entry. The scene keeps a
	// reference to an outgoing bitmap for the duration of its fade.
	for len(a.cache) > 24 {
		var oldest *stageAsset
		var stale stageAssetKey
		for k, v := range a.cache {
			select {
			case <-v.done:
				if v.used < a.frameStart && (oldest == nil || v.used < oldest.used) {
					oldest, stale = v, k
				}
			default:
			}
		}
		if oldest == nil {
			break
		}
		delete(a.cache, stale)
	}
}

func (a *stageAssets) cancelInvisible() {
	for key, entry := range a.cache {
		if entry.used >= a.frameStart {
			continue
		}
		select {
		case <-entry.done:
		default:
			entry.cancel()
			delete(a.cache, key)
		}
	}
	a.trim()
}

func decodeStageAsset(ctx context.Context, workers chan struct{}, key stageAssetKey, out *stageAsset) {
	defer close(out.done)
	select {
	case workers <- struct{}{}:
		defer func() { <-workers }()
	case <-ctx.Done():
		return
	}
	if ctx.Err() != nil {
		return
	}
	if key.kind == "duration" {
		file, err := os.Open(key.file.path)
		if err != nil {
			out.err = err
			return
		}
		defer file.Close()
		decoder, _, err := audio.NewDecoder(stageDecodeReader{ctx, file})
		out.err = err
		if err == nil && decoder.Len() > 0 {
			out.duration = time.Duration(float64(time.Second) * float64(decoder.Len()) / float64(decoder.SampleRate()))
		}
		return
	}
	if key.kind == "sound" {
		data, err := os.ReadFile(key.file.path)
		if err == nil {
			out.sound, err = audio.DecodeSound(data)
		}
		out.err = err
		return
	}
	f, err := os.Open(key.file.path)
	if err != nil {
		out.err = err
		return
	}
	defer f.Close()
	img, _, err := image.Decode(stageDecodeReader{ctx, f})
	if err != nil {
		out.err = err
		return
	}
	if ctx.Err() != nil {
		return
	}
	b := img.Bounds()
	switch key.kind {
	case "portrait-avatar":
		img = scaleStageThumbnail(ctx, img, speakerAvatarBounds(b), key.width, key.height)
	case "asset-background", "asset-portrait":
		crop := stageAssetCrop(b, key.width, key.height, key.kind == "asset-portrait")
		img = scaleStageThumbnail(ctx, img, crop, key.width, key.height)
	default:
		widthRatio, heightRatio := float64(key.width)/float64(b.Dx()), float64(key.height)/float64(b.Dy())
		ratio := min(widthRatio, heightRatio)
		if key.kind == "background" {
			ratio = max(widthRatio, heightRatio) // cover includes the part that pans into view
		}
		width, height := max(1, int(float64(b.Dx())*ratio)), max(1, int(float64(b.Dy())*ratio))
		if key.kind == "portrait-tile" {
			img = scaleStageThumbnail(ctx, img, b, width, height)
		} else if ratio < 1 {
			dst := image.NewRGBA(image.Rect(0, 0, width, height))
			draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
			img = dst
		}
	}
	if img != nil && ctx.Err() == nil {
		out.image = ui.NewBitmap(img)
	}
}

func scaleStageThumbnail(ctx context.Context, src image.Image, crop image.Rectangle, width, height int) image.Image {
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

func stageAssetCrop(bounds image.Rectangle, width, height int, top bool) image.Rectangle {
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
type stageDecodeReader struct {
	ctx    context.Context
	reader io.ReadSeeker
}

func (r stageDecodeReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}

func (r stageDecodeReader) Seek(offset int64, whence int) (int64, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Seek(offset, whence)
}
