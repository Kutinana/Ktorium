package project

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ExportZip snapshots the visible project tree, substituting unsaved editor
// text for the active script. Neither the editor nor its disk file changes.
func (w *Workspace) ExportZip(ctx context.Context, destination, active, text string) error {
	if !strings.EqualFold(filepath.Ext(destination), ".zip") {
		return fs.ErrInvalid
	}
	root, err := w.openRoot()
	if err != nil {
		return err
	}
	defer root.Close()
	var relative string
	if active != "" {
		file, err := w.scriptAt(active)
		if err != nil {
			return err
		}
		if !isScript(file.Relative) {
			return fs.ErrInvalid
		}
		relative = file.Relative
	}
	// The selected destination can itself be inside the workspace.
	previous, err := os.Lstat(destination)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if previous != nil && !previous.Mode().IsRegular() {
		return fs.ErrInvalid
	}
	tmp, err := os.CreateTemp(filepath.Dir(destination), ".ktorium-*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	writer := zip.NewWriter(tmp)
	err = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == "." {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 || !d.IsDir() && !d.Type().IsRegular() {
			return nil
		}
		if strings.ContainsAny(path, "\\:") {
			return &fs.PathError{Op: "zip", Path: path, Err: fs.ErrInvalid}
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if previous != nil && os.SameFile(info, previous) {
			return nil
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name = path
		if d.IsDir() {
			header.Name += "/"
			_, err = writer.CreateHeader(header)
			return err
		}
		header.Method = zip.Deflate
		out, err := writer.CreateHeader(header)
		if err != nil {
			return err
		}
		if relative == path {
			relative = ""
			_, err = io.Copy(out, checkedReader{ctx, strings.NewReader(text)})
			return err
		}
		file, err := root.Open(filepath.FromSlash(path))
		if err != nil {
			return err
		}
		defer file.Close()
		_, err = io.Copy(out, checkedReader{ctx, file})
		return err
	})
	if relative != "" && err == nil {
		err = &fs.PathError{Op: "zip", Path: relative, Err: fs.ErrNotExist}
	}
	if err = errors.Join(err, writer.Close(), tmp.Close(), ctx.Err()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), destination)
}
