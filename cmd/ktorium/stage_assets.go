package main

import (
	"context"
	"image"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"

	"ktorium/internal/stage"
)

type stageFile struct {
	path     string
	modified time.Time
	size     int64
}

func existingStageFile(path string) stageFile {
	file := stage.Inspect(path)
	return stageFile{file.Path, file.Modified, file.Size}
}

type stageResource struct{ kind, id string }

func stageCandidates(base string, cfg *stageConfig, r stageResource) []string {
	return stage.Candidates(base, cfg.Folders[r.kind], r.kind, r.id)
}

func stageExtensions(kind string) []string { return stage.Extensions(kind) }

type stageLocation struct {
	file  stageFile
	issue string
}

func locateStageResource(base string, cfg *stageConfig, r stageResource) stageLocation {
	file, paths := stage.Locate(base, cfg.Folders[r.kind], r.kind, r.id)
	if file.Path != "" {
		return stageLocation{file: stageFile{file.Path, file.Modified, file.Size}}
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
	portrait *image.RGBA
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

// getPicture reuses a decode that already covers the requested bounds.
// Backgrounds and portraits retain their source aspect ratio, so a larger
// decode is also suitable for a smaller stage. The file identity includes
// its revision: an edited image must still be loaded again.
func (a *stageAssets) getPicture(key stageAssetKey) (*stageAsset, bool) {
	best := key
	var recent *stageAsset
	for cached, entry := range a.cache {
		if cached.file != key.file || cached.kind != key.kind ||
			cached.width < key.width || cached.height < key.height {
			continue
		}
		// Prefer the currently used picture over an older adequate one:
		// shrinking must not replace the live texture with an older size.
		if recent == nil || entry.used > recent.used {
			best, recent = cached, entry
		}
	}
	return a.get(best)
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
	asset, err := stage.DecodeAsset(ctx, key.file.path, key.kind, key.width, key.height)
	out.duration, out.sound, out.err = asset.Duration, asset.Sound, err
	if asset.Image != nil && ctx.Err() == nil {
		if key.kind == "portrait" {
			// Share the same premultiplied pixel storage with the software dissolver.
			out.portrait = portraitRGBA(asset.Image)
			asset.Image = out.portrait
		}
		out.image = ui.NewBitmap(asset.Image)
	}
}

func scaleStageThumbnail(ctx context.Context, src image.Image, crop image.Rectangle, width, height int) image.Image {
	return stage.ScaleThumbnail(ctx, src, crop, width, height)
}
