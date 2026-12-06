package main

import (
	"context"
	"image"
	_ "image/jpeg"
	_ "image/png"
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
		ext = []string{".webp", ".png", ".jpg", ".jpeg"}
		if r.kind == "music" || r.kind == "sound" {
			ext = []string{".ogg", ".mp3", ".wav"}
		}
	}
	var paths []string
	for _, dir := range cfg.Folders[r.kind] {
		for _, suffix := range ext {
			paths = append(paths, filepath.Join(base, dir, filepath.FromSlash(r.id)+suffix))
		}
	}
	return paths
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
type stageAsset struct {
	done  chan struct{}
	image *ui.Bitmap
	sound *audio.Sound
	err   error
	used  uint64
}
type stageAssets struct {
	ctx        context.Context
	cancel     context.CancelFunc
	cache      map[stageAssetKey]*stageAsset
	workers    chan struct{}
	tick       uint64
	frameStart uint64
	onReady    func()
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
		entry = &stageAsset{done: make(chan struct{})}
		a.cache[key] = entry
		ctx, workers, notify := a.ctx, a.workers, a.onReady
		go func() {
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
	img, _, err := image.Decode(f)
	if err != nil {
		out.err = err
		return
	}
	b := img.Bounds()
	if key.kind == "portrait-avatar" {
		dst := image.NewRGBA(image.Rect(0, 0, key.width, key.height))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, speakerAvatarBounds(b), draw.Src, nil)
		out.image = ui.NewBitmap(dst)
		return
	}
	widthRatio, heightRatio := float64(key.width)/float64(b.Dx()), float64(key.height)/float64(b.Dy())
	ratio := min(widthRatio, heightRatio)
	if key.kind == "background" {
		ratio = max(widthRatio, heightRatio) // cover includes the part that pans into view
	}
	if ratio < 1 {
		dst := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(b.Dx())*ratio)), max(1, int(float64(b.Dy())*ratio))))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
		img = dst
	}
	out.image = ui.NewBitmap(img)
}
