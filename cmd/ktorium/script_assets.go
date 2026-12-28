package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	ktory "ktorium"
)

type scriptAssetReference struct {
	resource stageResource
	file     stageFile
	lines    []int
	detail   string
}

type scriptReferences struct {
	assets []scriptAssetReference
	tags   map[string][]int
}

func collectScriptReferences(e *ktory.Editor, base string, config *stageConfig) scriptReferences {
	return collectScriptReferencesFromLines(e.SourceText(), e.Script.Lines, base, config)
}

func collectScriptReferencesFromText(text, base string, config *stageConfig) scriptReferences {
	return collectScriptReferencesFromLines(text, ktory.Parse(text).Lines, base, config)
}

func collectScriptReferencesFromLines(text string, lines []ktory.Line, base string, config *stageConfig) scriptReferences {
	refs := scriptReferences{tags: make(map[string][]int)}
	assets := make(map[stageResource]int)
	for i := range lines {
		for _, tag := range ktory.SourceLineTags(text, lines, i) {
			name := strings.ToLower(tag.Name)
			refs.tags[name] = append(refs.tags[name], i)
			if base == "" {
				continue
			}
			args := tag.Arguments(text)
			resource, ok := problemStageResource(stageEvent{Name: tag.Name, Positional: args.Positional, Named: args.Named})
			if !ok {
				continue
			}
			index, exists := assets[resource]
			if !exists {
				location := locateStageResource(base, config, resource)
				index = len(refs.assets)
				assets[resource] = index
				refs.assets = append(refs.assets, scriptAssetReference{resource: resource, file: location.file, detail: location.issue})
			}
			refs.assets[index].lines = append(refs.assets[index].lines, i)
		}
	}
	return refs
}

func scriptReferencesEqual(a, b scriptReferences) bool {
	if len(a.assets) != len(b.assets) || len(a.tags) != len(b.tags) {
		return false
	}
	for i := range a.assets {
		left, right := a.assets[i], b.assets[i]
		if left.resource != right.resource || left.file != right.file || left.detail != right.detail || !slices.Equal(left.lines, right.lines) {
			return false
		}
	}
	for name, left := range a.tags {
		right, ok := b.tags[name]
		if !ok || !slices.Equal(left, right) {
			return false
		}
	}
	return true
}

type scriptAsset struct {
	file                   stageFile
	id, stem, folder       string
	kind, primary          string
	music, sound, external bool
	musicID, soundID       string
	lines                  []int
}

func assetKinds(category string) []string {
	switch category {
	case "background":
		return []string{"background", "cg"}
	case "audio":
		return []string{"music", "sound", "ambience", "voice"}
	}
	return []string{category}
}

func assetFolders(config *stageConfig, category string) []string {
	var folders []string
	for _, kind := range assetKinds(category) {
		for _, dir := range config.Folders[kind] {
			dir = filepath.Clean(dir)
			if !slices.Contains(folders, dir) {
				folders = append(folders, dir)
			}
		}
	}
	return folders
}

// A case-insensitive volume can resolve "sky.PNG" as "sky.png".
// Compare file identities before falling back to an ID with the extension.
func sameAssetPath(a, b string) bool {
	if a == b {
		return true
	}
	if !strings.EqualFold(a, b) {
		return false
	}
	left, err := os.Stat(a)
	if err != nil {
		return false
	}
	right, err := os.Stat(b)
	return err == nil && os.SameFile(left, right)
}

func scanScriptAssets(base string, config *stageConfig, refs scriptReferences) map[string][]scriptAsset {
	pages := make(map[string][]scriptAsset)
	if base == "" {
		return pages
	}
	for _, category := range []string{"background", "portrait", "audio"} {
		var assets []scriptAsset
		paths := make(map[string]int)
		scanned := make(map[string]bool)
		for _, kind := range assetKinds(category) {
			for _, dir := range config.Folders[kind] {
				root := filepath.Join(base, dir)
				// CG and the two extra audio kinds share fallback directories
				// with backgrounds and music. Keep the original primary action.
				if scanned[root] && (kind == "cg" || kind == "ambience" || kind == "voice") {
					continue
				}
				scanned[root] = true
				_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
					if err != nil || entry.IsDir() {
						return nil
					}
					ext := filepath.Ext(path)
					if !slices.Contains(stageExtensions(kind), strings.ToLower(ext)) {
						return nil
					}
					file := existingStageFile(path)
					if file.path == "" {
						return nil
					}
					rel, err := filepath.Rel(root, path)
					if err != nil {
						return nil
					}
					stem := filepath.ToSlash(strings.TrimSuffix(rel, ext))
					explicit := filepath.ToSlash(rel)
					id := stem
					resolved := false
					// Keep the extension when the shorter spelling resolves elsewhere.
					shortPath := locateStageResource(base, config, stageResource{kind, stem}).file.path
					if (category == "audio" || !strings.EqualFold(stem, "none")) && sameAssetPath(shortPath, path) {
						resolved = true
					} else {
						id = explicit
						resolved = locateStageResource(base, config, stageResource{kind, explicit}).file.path == path
					}
					index, exists := paths[path]
					if !exists {
						index = len(assets)
						paths[path] = index
						assets = append(assets, scriptAsset{file: file, id: id, stem: stem, folder: dir, kind: category, primary: kind, external: !filepath.IsLocal(dir) || entry.Type()&fs.ModeSymlink != 0})
					}
					if resolved && id == stem && shortPath != path {
						paths[shortPath] = index
					}
					asset := &assets[index]
					switch kind {
					case "music":
						asset.music = true
						if asset.musicID == "" && resolved {
							asset.musicID = id
						}
					case "sound":
						asset.sound = true
						if asset.soundID == "" && resolved {
							asset.soundID = id
						}
					}
					return nil
				})
			}
		}
		for _, ref := range refs.assets {
			if index, ok := paths[ref.file.path]; ok && slices.Contains(assetKinds(category), ref.resource.kind) {
				assets[index].lines = append(assets[index].lines, ref.lines...)
			}
		}
		for i := range assets {
			slices.Sort(assets[i].lines)
		}
		slices.SortStableFunc(assets, func(a, b scriptAsset) int {
			return strings.Compare(strings.ToLower(a.id), strings.ToLower(b.id))
		})
		pages[category] = assets
	}
	return pages
}
