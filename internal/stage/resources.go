package stage

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type File struct {
	Path     string
	Modified time.Time
	Size     int64
}

func Inspect(path string) File {
	info, err := os.Stat(path)
	if err == nil && info.Mode().IsRegular() {
		return File{Path: path, Modified: info.ModTime(), Size: info.Size()}
	}
	return File{}
}

func Extensions(kind string) []string {
	switch kind {
	case "music", "sound", "ambience", "voice":
		return []string{".ogg", ".mp3", ".wav"}
	}
	return []string{".webp", ".png", ".jpg", ".jpeg"}
}

func Candidates(root string, folders []string, kind, id string) []string {
	rel := filepath.FromSlash(id)
	if root == "" || !filepath.IsLocal(rel) {
		return nil
	}
	ext := []string{""}
	if filepath.Ext(id) == "" {
		ext = Extensions(kind)
	}
	var paths []string
	for _, dir := range folders {
		for _, suffix := range ext {
			paths = append(paths, filepath.Join(root, dir, rel+suffix))
		}
	}
	return paths
}

// Locate returns the first valid candidate. Missing assets return the paths in
// search order so the presenter can report how they were resolved.
func Locate(root string, folders []string, kind, id string) (File, []string) {
	paths := Candidates(root, folders, kind, id)
	for _, path := range paths {
		if file := Inspect(path); file.Path != "" {
			return file, nil
		}
	}
	// An indexed ID has no extension. Match export suffixes when the
	// filesystem distinguishes their case from the canonical spelling.
	if len(paths) > 0 && filepath.Ext(id) == "" {
		exts := Extensions(kind)
		rel := filepath.FromSlash(id)
		for _, folder := range folders {
			if file := locateExport(filepath.Join(root, folder, rel), exts); file.Path != "" {
				return file, nil
			}
		}
	}
	return File{}, paths
}

func locateExport(path string, exts []string) File {
	parent, stem := filepath.Dir(path), filepath.Base(path)
	files, err := os.ReadDir(parent)
	if err != nil {
		return File{}
	}
	best := len(exts)
	var found File
	for _, entry := range files {
		name := entry.Name()
		ext := filepath.Ext(name)
		if strings.TrimSuffix(name, ext) != stem {
			continue
		}
		if i := slices.Index(exts, strings.ToLower(ext)); i >= 0 && i < best {
			if file := Inspect(filepath.Join(parent, name)); file.Path != "" {
				found, best = file, i
			}
		}
	}
	return found
}

// ExpressionCandidates lists the portrait-relative variants before a standalone ID.
func ExpressionCandidates(portrait, expression string) []string {
	ext := filepath.Ext(portrait)
	portrait = strings.TrimSuffix(portrait, ext)
	return []string{portrait + "_" + expression, portrait + "/" + expression, expression}
}
