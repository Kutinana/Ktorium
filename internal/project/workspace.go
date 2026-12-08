package project

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Workspace represents an explicitly opened project folder. The same root is
// used to discover manuscripts and look up the project's shared resources.
type Workspace struct {
	root     string
	rootInfo fs.FileInfo
}

// Script identifies a manuscript in a workspace. Relative uses slash
// separators so its display and sort order are consistent across platforms.
type Script struct {
	Path     string
	Relative string
}

func Open(path string) (*Workspace, error) {
	if path == "" {
		return nil, fmt.Errorf("open project: %w", fs.ErrInvalid)
	}
	root, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("open project %q: expected a folder", path)
	}
	return &Workspace{root: root, rootInfo: info}, nil
}

func (w *Workspace) Root() string {
	return w.root
}

// Scripts scans the folder again so callers can refresh after files are added,
// moved, or removed. Discovery skips symlinks and nested dot directories,
// including version-control metadata. An explicitly opened dot directory
// still works as the project root.
func (w *Workspace) Scripts() ([]Script, error) {
	root, err := w.openRoot()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var scripts []Script
	err = fs.WalkDir(root.FS(), ".", func(relative string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if relative != "." && entry.IsDir() && strings.HasPrefix(entry.Name(), ".") {
			return fs.SkipDir
		}
		if entry.Type().IsRegular() && isScript(relative) {
			scripts = append(scripts, Script{Path: filepath.Join(w.root, filepath.FromSlash(relative)), Relative: relative})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(scripts, func(a, b Script) int {
		return strings.Compare(a.Relative, b.Relative)
	})
	return scripts, nil
}

// Script resolves an existing manuscript. It accepts an absolute path or a
// path relative to the workspace root. The resolved file must stay inside it.
func (w *Workspace) Script(path string) (Script, error) {
	if path == "" || !isScript(path) {
		return Script{}, fmt.Errorf("project manuscript %q: expected a .ktr file", path)
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(w.root, path)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return Script{}, err
	}
	script, err := w.scriptAt(resolved)
	if err != nil {
		return Script{}, err
	}
	root, err := w.openRoot()
	if err != nil {
		return Script{}, err
	}
	defer root.Close()
	info, err := root.Stat(filepath.FromSlash(script.Relative))
	if err != nil {
		return Script{}, err
	}
	if !info.Mode().IsRegular() || !isScript(script.Path) {
		return Script{}, fmt.Errorf("project manuscript %q: expected a regular .ktr file", path)
	}
	return script, nil
}

func (w *Workspace) Contains(path string) bool {
	if w == nil {
		return false
	}
	_, err := w.Script(path)
	return err == nil
}

// openRoot anchors traversal to the opened folder and rejects a different
// directory substituted at its old path.
func (w *Workspace) openRoot() (*os.Root, error) {
	root, err := os.OpenRoot(w.root)
	if err != nil {
		return nil, err
	}
	info, err := root.Stat(".")
	if err == nil && !os.SameFile(w.rootInfo, info) {
		err = fmt.Errorf("project folder %q changed since it was opened", w.root)
	}
	if err != nil {
		root.Close()
		return nil, err
	}
	return root, nil
}

func (w *Workspace) scriptAt(path string) (Script, error) {
	relative, err := filepath.Rel(w.root, path)
	if err != nil || !filepath.IsLocal(relative) || relative == "." {
		return Script{}, fmt.Errorf("project manuscript %q: outside the project folder", path)
	}
	return Script{Path: path, Relative: filepath.ToSlash(relative)}, nil
}

func isScript(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".ktr")
}
