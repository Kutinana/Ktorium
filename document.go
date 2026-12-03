package ktory

import (
	"os"
	"path/filepath"

	"github.com/egoist/mygo/ui/editor"
)

// Document owns the editor's raw source buffer. The application performs
// saves and edits on the window thread.
type Document struct {
	Path   string
	Buffer *editor.Buffer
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
	return &Document{Path: path, Buffer: editor.NewBuffer(string(text))}, nil
}

func (d *Document) Dirty() bool {
	return d.Buffer.Modified()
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

	// WriteTo restores each original line ending from the source buffer.
	if _, err := d.Buffer.WriteTo(file); err != nil {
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
	d.Buffer.MarkSaved()
	return nil
}
