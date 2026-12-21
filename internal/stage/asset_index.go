package stage

import (
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const assetIndexTTL = 2 * time.Second

type assetIndexEntry struct {
	values   []string
	finished time.Time
	pending  <-chan []string
}

// AssetIndex is owned by the UI thread. Workers only send immutable snapshots.
type AssetIndex struct {
	root    string
	entries map[string]assetIndexEntry
}

func (a *AssetIndex) Query(root, kind string, folders []string, now time.Time, onReady func()) (values []string, pending bool) {
	if root == "" || len(folders) == 0 {
		return nil, false
	}
	if a.root != root {
		a.root, a.entries = root, make(map[string]assetIndexEntry)
	}
	key := kind + "\x00" + strings.Join(folders, "\x00")
	entry := a.entries[key]
	if entry.pending != nil {
		select {
		case entry.values = <-entry.pending:
			entry.pending, entry.finished = nil, now
		default:
		}
	}
	if entry.pending == nil && (entry.finished.IsZero() || now.Sub(entry.finished) >= assetIndexTTL) {
		result := make(chan []string, 1)
		entry.pending = result
		folders := slices.Clone(folders)
		go func() {
			result <- scanAssets(root, kind, folders)
			if onReady != nil {
				onReady()
			}
		}()
	}
	a.entries[key] = entry
	return entry.values, entry.pending != nil
}

func scanAssets(root, kind string, folders []string) []string {
	var values []string
	seen := make(map[string]bool)
	exts := Extensions(kind)
	for _, folder := range folders {
		if !filepath.IsLocal(folder) {
			continue
		}
		base := filepath.Join(root, folder)
		_ = filepath.WalkDir(base, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !entry.Type().IsRegular() {
				return nil
			}
			ext := filepath.Ext(path)
			if !slices.Contains(exts, strings.ToLower(ext)) {
				return nil
			}
			rel, err := filepath.Rel(base, path)
			if err != nil {
				return nil
			}
			id := filepath.ToSlash(strings.TrimSuffix(rel, ext))
			// A dotted stem is interpreted as a filename, and "none" clears
			// an image layer. Use the explicit filename for those assets.
			if filepath.Ext(id) != "" || strings.EqualFold(id, "none") {
				id = filepath.ToSlash(rel)
			}
			if !seen[id] {
				seen[id] = true
				values = append(values, id)
			}
			return nil
		})
	}
	slices.Sort(values)
	return values
}

func ExpressionAssets(values []string, portrait string) []string {
	if portrait == "" {
		return values
	}
	portrait = strings.TrimSuffix(portrait, filepath.Ext(portrait))
	var local, other []string
	seen := make(map[string]bool)
	for _, id := range values {
		switch {
		case strings.HasPrefix(id, portrait+"_"), strings.HasPrefix(id, portrait+"/"):
			name := id[len(portrait)+1:]
			if name != "" && !seen[name] {
				seen[name] = true
				local = append(local, name)
			}
		default:
			other = append(other, id)
		}
	}
	for _, id := range other {
		if !seen[id] {
			local = append(local, id)
		}
	}
	return local
}
