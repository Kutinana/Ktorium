package stage

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// AssetSource holds the editable parts of a proposed import separately from
// the source path. ID is the complete, extensionless value used
// by the script, including any subfolders. Path always points to the original.
type AssetSource struct {
	Path, ID, Kind string
}

var imageKinds = []string{"background", "portrait", "cg"}
var audioKinds = []string{"music", "sound", "ambience", "voice"}

func IsAudioAsset(kind string) bool { return slices.Contains(audioKinds, kind) }

func AssetKinds(path string) []string {
	ext := strings.ToLower(filepath.Ext(path))
	switch {
	case slices.Contains(Extensions("background"), ext):
		return imageKinds
	case slices.Contains(Extensions("music"), ext):
		return audioKinds
	}
	return nil
}

// Prefer a dedicated directory over the shared audio/ fallback. Respect a
// custom search path, but never import into a path outside the project.
func AssetDirectory(kind string, folders map[string][]string) string {
	preferred := map[string]string{"music": "bgm", "sound": "se", "voice": "voice", "ambience": "ambience"}[kind]
	var first string
	for _, dir := range folders[kind] {
		if !filepath.IsLocal(dir) || dir == "." {
			continue
		}
		if dir == preferred {
			return dir
		}
		if first == "" {
			first = dir
		}
	}
	return first
}

func (a AssetSource) Destination(folders map[string][]string) string {
	dir := AssetDirectory(a.Kind, folders)
	if dir == "" || !slices.Contains(AssetKinds(a.Path), a.Kind) {
		return ""
	}
	return filepath.Join(dir, filepath.FromSlash(a.ID)+filepath.Ext(a.Path))
}

// CheckImportIDs checks the stage's search order before copying. Two
// different file formats can still claim the same ID. Inspect each relevant
// directory just once, including shared audio folders searched before bgm/se.
func CheckImportIDs(ctx context.Context, root string, assets []AssetSource, folders map[string][]string) error {
	type directory struct {
		path  string
		audio bool
	}
	var disk *os.Root
	if root != "" {
		var err error
		if disk, err = os.OpenRoot(root); err != nil {
			return err
		}
		defer disk.Close()
	}
	known := make(map[directory]map[string]bool)
	for _, a := range assets {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !fs.ValidPath(a.ID) || a.Destination(folders) == "" {
			return fs.ErrInvalid
		}
		id := filepath.FromSlash(a.ID)
		base := strings.ToLower(filepath.Base(id))
		target := AssetDirectory(a.Kind, folders)
		for _, dir := range folders[a.Kind] {
			if !filepath.IsLocal(dir) || dir == "." {
				continue
			}
			key := directory{filepath.Join(dir, filepath.Dir(id)), IsAudioAsset(a.Kind)}
			names := known[key]
			if names == nil {
				names = make(map[string]bool)
				known[key] = names
				if disk != nil {
					entries, err := fs.ReadDir(disk.FS(), filepath.ToSlash(key.path))
					if err != nil && !errors.Is(err, fs.ErrNotExist) {
						return err
					}
					exts := Extensions(a.Kind)
					for _, entry := range entries {
						ext := filepath.Ext(entry.Name())
						if !entry.IsDir() && slices.Contains(exts, strings.ToLower(ext)) {
							names[strings.ToLower(strings.TrimSuffix(entry.Name(), ext))] = true
						}
					}
				}
			}
			if names[base] {
				return &fs.PathError{Op: "import", Path: a.Destination(folders), Err: fs.ErrExist}
			}
			if dir == target {
				names[base] = true
				break
			}
		}
	}
	return nil
}

func assetSource(path, root, relative string, kinds []string) AssetSource {
	base := filepath.Base(path)
	a := AssetSource{Path: path, Kind: kinds[0]}
	var subdir string
	if filepath.Dir(relative) != "." {
		subdir = filepath.Dir(relative)
	}
	// A folder such as portraits/hero/smile.png already includes its
	// category. Keep hero/smile as the asset ID, not portraits/hero/smile.
	if root == path {
		root = filepath.Dir(path)
	}
	parts := strings.Split(filepath.ToSlash(filepath.Join(filepath.Base(root), subdir)), "/")
	for i := len(parts) - 1; i >= 0; i-- {
		kind := strings.ToLower(parts[i])
		switch kind {
		case "portraits", "characters", "立绘":
			kind = "portrait"
		case "backgrounds", "背景":
			kind = "background"
		case "bgm", "配乐":
			kind = "music"
		case "se", "sfx", "音效":
			kind = "sound"
		case "voices", "语音":
			kind = "voice"
		case "ambient", "环境音":
			kind = "ambience"
		}
		if slices.Contains(kinds, kind) {
			a.Kind = kind
			subdir = filepath.Join(parts[i+1:]...)
			break
		}
	}
	// Dots in the last component are interpreted as a file extension by
	// the stage, and "none" is a layer-clearing command. Suggest a callable
	// ID for these files too, without changing the original on disk.
	stem := strings.TrimSpace(strings.TrimSuffix(base, filepath.Ext(base)))
	stem = strings.ReplaceAll(stem, ".", "_")
	if stem == "" || strings.EqualFold(stem, "none") {
		stem += "_1"
	}
	a.ID = filepath.ToSlash(filepath.Join(subdir, stem))
	return a
}

type AssetSelection struct {
	Assets  []AssetSource
	Skipped int
	Project string
}

// ScanImport resolves an explicit file/folder selection or a drop. Dropping
// a manuscript tree keeps the existing open-project gesture. The explicit
// import command always pulls out only the supported resources.
func ScanImport(ctx context.Context, paths []string, drop bool) (AssetSelection, error) {
	var result AssetSelection
	seen := make(map[string]bool)
	for _, source := range paths {
		source = filepath.Clean(source)
		err := filepath.WalkDir(source, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if d.Type()&fs.ModeSymlink != 0 {
				return nil
			}
			if path != source && strings.HasPrefix(d.Name(), ".") {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() || seen[path] {
				return nil
			}
			seen[path] = true
			if drop && path != source && strings.EqualFold(filepath.Ext(path), ".ktr") {
				result.Project = source
				return fs.SkipAll
			}
			kinds := AssetKinds(path)
			if len(kinds) == 0 {
				result.Skipped++
				return nil
			}
			relative, err := filepath.Rel(source, path)
			if err != nil {
				return err
			}
			result.Assets = append(result.Assets, assetSource(path, source, relative, kinds))
			return nil
		})
		if err != nil {
			return AssetSelection{}, err
		}
		if result.Project != "" {
			return AssetSelection{Project: result.Project}, nil
		}
	}
	if drop && len(paths) == 1 && len(result.Assets) == 0 && result.Skipped == 0 {
		if info, err := os.Lstat(paths[0]); err == nil && info.IsDir() {
			result.Project = paths[0]
		}
	}
	return result, nil
}
