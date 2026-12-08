package stage

import (
	"os"
	"path/filepath"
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
	if kind == "music" || kind == "sound" {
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
	return File{}, paths
}

func FolderList(value string) []string {
	var names []string
	for _, part := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == '、' || r == '，' }) {
		if name := strings.TrimSpace(part); name != "" {
			names = append(names, name)
		}
	}
	return names
}
