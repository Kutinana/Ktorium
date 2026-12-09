package project

import (
	"errors"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Entry is one row of the directory tree in depth-first order.
// Relative uses slash separators. Linked directories are leaf entries.
type Entry struct {
	Relative, Name    string
	Depth             int
	Directory, Script bool
}

type Listing struct {
	Entries    []Entry
	Scripts    []Script
	ScriptInfo map[string]fs.FileInfo
}

func (w *Workspace) Explore() (Listing, error) {
	return w.explore(true)
}

func (w *Workspace) explore(includeEntries bool) (Listing, error) {
	root, err := w.openRoot()
	if err != nil {
		return Listing{}, err
	}
	defer root.Close()
	tree := root.FS()
	var listing Listing
	if includeEntries {
		listing.ScriptInfo = make(map[string]fs.FileInfo)
	}
	var visit func(string, int, bool) error
	visit = func(dir string, depth int, indexScripts bool) error {
		entries, err := fs.ReadDir(tree, dir)
		if err != nil {
			// A folder can vanish during a scan or be unreadable. Keep
			// showing the rest of the tree and retry it on the next scan.
			if includeEntries && dir != "." && (errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission)) {
				return nil
			}
			return err
		}
		if includeEntries {
			slices.SortStableFunc(entries, func(a, b fs.DirEntry) int {
				if a.IsDir() != b.IsDir() {
					if a.IsDir() {
						return -1
					}
					return 1
				}
				return strings.Compare(strings.ToLower(a.Name()), strings.ToLower(b.Name()))
			})
		}
		for _, entry := range entries {
			name := entry.Name()
			relative := path.Join(dir, name)
			script := entry.Type().IsRegular() && isScript(name)
			if includeEntries {
				scriptLink := entry.Type()&fs.ModeSymlink != 0 && isScript(name)
				listing.Entries = append(listing.Entries, Entry{relative, name, depth, entry.IsDir(), script || scriptLink})
			}
			if entry.IsDir() {
				indexChild := indexScripts && !strings.HasPrefix(name, ".")
				if includeEntries || indexChild {
					if err := visit(relative, depth+1, indexChild); err != nil {
						return err
					}
				}
			} else if script && indexScripts {
				file := filepath.Join(w.root, filepath.FromSlash(relative))
				listing.Scripts = append(listing.Scripts, Script{Path: file, Relative: relative})
				if includeEntries {
					if info, err := entry.Info(); err == nil && info.Mode().IsRegular() {
						listing.ScriptInfo[file] = info
					}
				}
			}
		}
		return nil
	}
	if err := visit(".", 0, true); err != nil {
		return Listing{}, err
	}
	slices.SortFunc(listing.Scripts, func(a, b Script) int { return strings.Compare(a.Relative, b.Relative) })
	return listing, nil
}
