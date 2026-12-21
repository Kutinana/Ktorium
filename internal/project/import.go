package project

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// Copy identifies one file in the import preview. Destination is relative
// to the project. Existing files are never replaced, even after a preview.
type Copy struct{ Source, Destination string }

type ImportPlan struct {
	Workspace                   *Workspace
	NewFolder, Manuscript, Text string
	Files                       []Copy
}

func ValidName(s string) bool {
	if s == "" || strings.TrimSpace(s) != s || strings.HasPrefix(s, ".") || strings.HasSuffix(s, ".") ||
		strings.ContainsAny(s, "/\\:*?\"<>|") || strings.IndexFunc(s, unicode.IsControl) >= 0 || !filepath.IsLocal(s) {
		return false
	}
	stem, _, _ := strings.Cut(strings.ToUpper(s), ".")
	switch stem {
	case "CON", "NUL", "PRN", "AUX":
		return false
	}
	return !(len(stem) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) && stem[3] >= '1' && stem[3] <= '9')
}

// Import creates a workspace only on acceptance. On failure remove just
// this operation's files and empty directories in reverse creation order.
func (p ImportPlan) Import(ctx context.Context) (workspace *Workspace, err error) {
	if len(p.Files) == 0 {
		return nil, fs.ErrInvalid
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	workspace = p.Workspace
	if workspace == nil {
		if !ValidName(filepath.Base(p.NewFolder)) || !ValidName(p.Manuscript) || !isScript(p.Manuscript) {
			return nil, fs.ErrInvalid
		}
		if err = os.Mkdir(p.NewFolder, 0755); err != nil {
			return nil, err
		}
		defer func() {
			if err != nil {
				_ = os.Remove(p.NewFolder)
			}
		}()
		workspace, err = Open(p.NewFolder)
		if err != nil {
			return nil, err
		}
	}
	root, err := workspace.openRoot()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	batch := importBatch{root: root}
	defer func() {
		if err != nil {
			for i := len(batch.created) - 1; i >= 0; i-- {
				entry := batch.created[i]
				if info, e := root.Lstat(entry.name); e == nil && os.SameFile(info, entry.info) {
					_ = root.Remove(entry.name)
				}
			}
		}
	}()
	if p.Workspace == nil {
		if err = batch.write(ctx, p.Manuscript, strings.NewReader(p.Text)); err != nil {
			return nil, err
		}
	}
	for _, file := range p.Files {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		if err = batch.copy(ctx, file); err != nil {
			return nil, err
		}
	}
	return workspace, ctx.Err()
}

type createdEntry struct {
	name string
	info fs.FileInfo
}
type importBatch struct {
	root    *os.Root
	created []createdEntry
}

func (b *importBatch) copy(ctx context.Context, file Copy) error {
	if !filepath.IsLocal(file.Destination) || filepath.Clean(file.Destination) != file.Destination {
		return fs.ErrInvalid
	}
	for _, part := range strings.Split(filepath.ToSlash(file.Destination), "/") {
		if !ValidName(part) {
			return &fs.PathError{Op: "import", Path: file.Destination, Err: fs.ErrInvalid}
		}
	}
	before, err := os.Lstat(file.Source)
	if err != nil {
		return err
	}
	if !before.Mode().IsRegular() {
		return fs.ErrInvalid
	}
	src, err := os.Open(file.Source)
	if err != nil {
		return err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(info, before) {
		return fs.ErrInvalid
	}
	return b.write(ctx, file.Destination, src)
}

func (b *importBatch) write(ctx context.Context, name string, src io.Reader) error {
	var dir string
	for _, part := range strings.Split(filepath.ToSlash(filepath.Dir(name)), "/") {
		if part == "." {
			continue
		}
		dir = filepath.Join(dir, part)
		err := b.root.Mkdir(dir, 0755)
		if err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		info, statErr := b.root.Lstat(dir)
		if statErr != nil {
			return statErr
		}
		if !info.IsDir() {
			return &fs.PathError{Op: "import", Path: dir, Err: fs.ErrExist}
		}
		if err == nil {
			b.created = append(b.created, createdEntry{dir, info})
		}
	}
	dst, err := b.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	info, err := dst.Stat()
	if err != nil {
		dst.Close()
		_ = b.root.Remove(name)
		return err
	}
	b.created = append(b.created, createdEntry{name, info})
	_, err = io.Copy(dst, checkedReader{ctx, src})
	return errors.Join(err, dst.Close())
}

type checkedReader struct {
	ctx context.Context
	src io.Reader
}

func (r checkedReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(b)
}
