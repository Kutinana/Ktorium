package ktory

import (
	"os"
	"path/filepath"
)

// Document owns a script editor and its last successfully saved bytes. The
// window thread owns edits and saves.
type Document struct {
	Path   string
	Editor *Editor
	saved  string
}

func OpenDocument(path string) (*Document, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	raw := string(text)
	return &Document{Path: path, Editor: NewEditor(raw), saved: raw}, nil
}

func (d *Document) Dirty() bool {
	return d.Editor.Text != d.saved
}

func (d *Document) Save() error {
	if !d.Dirty() {
		return nil
	}

	// Keep symbolic links intact and stage writes beside the actual file.
	path, err := filepath.EvalSymlinks(d.Path)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".ktory-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()

	if _, err := file.WriteString(d.Editor.Text); err != nil {
		return err
	}
	if err := file.Chmod(info.Mode().Perm()); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return err
	}
	d.saved = d.Editor.Text
	return nil
}
