package project

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"ktorium/internal/locale"
)

// TemplateKind selects the initial structure created by Scaffold.
type TemplateKind string

const (
	TemplateBlank       TemplateKind = "blank"
	TemplateVisualNovel TemplateKind = "visual_novel"
)

// DefaultVisualNovelAssetDirs matches the default stage asset folders in Ktorium.
var DefaultVisualNovelAssetDirs = []string{"backgrounds", "portraits", "audio"}

// ScaffoldOptions configures a new project directory created by Scaffold.
type ScaffoldOptions struct {
	ParentDir      string
	Name           string
	Template       TemplateKind
	SourceLanguage string
	AssetDirs      []string
}

// ScaffoldResult describes the newly created project workspace and its entry script.
type ScaffoldResult struct {
	Workspace   *Workspace
	EntryScript string
}

// Scaffold creates a new project folder without overwriting any existing file or
// directory. If creation fails mid-way or ctx is canceled, all created files and
// directories are removed in reverse creation order.
func Scaffold(ctx context.Context, opts ScaffoldOptions) (result ScaffoldResult, err error) {
	if err = ctx.Err(); err != nil {
		return ScaffoldResult{}, err
	}
	parent := strings.TrimSpace(opts.ParentDir)
	if parent == "" || !ValidName(opts.Name) {
		return ScaffoldResult{}, fs.ErrInvalid
	}
	parentInfo, err := os.Stat(parent)
	if err != nil {
		return ScaffoldResult{}, err
	}
	if !parentInfo.IsDir() {
		return ScaffoldResult{}, &fs.PathError{Op: "scaffold", Path: parent, Err: fs.ErrInvalid}
	}

	sourceLang := locale.Normalize(strings.TrimSpace(opts.SourceLanguage))
	if sourceLang != "" && !validSourceLanguage(sourceLang) {
		return ScaffoldResult{}, fs.ErrInvalid
	}

	var assetDirs []string
	switch opts.Template {
	case TemplateBlank:
	case TemplateVisualNovel:
		if sourceLang == "" {
			sourceLang = "en"
		}
		assetDirs = opts.AssetDirs
		if len(assetDirs) == 0 {
			assetDirs = DefaultVisualNovelAssetDirs
		}
		for _, dir := range assetDirs {
			if !validRelativePath(dir) {
				return ScaffoldResult{}, &fs.PathError{Op: "scaffold", Path: dir, Err: fs.ErrInvalid}
			}
		}
	default:
		return ScaffoldResult{}, fs.ErrInvalid
	}

	targetDir := filepath.Join(parent, opts.Name)
	if err = os.Mkdir(targetDir, 0755); err != nil {
		return ScaffoldResult{}, err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(targetDir)
		}
	}()

	workspace, err := Open(targetDir)
	if err != nil {
		return ScaffoldResult{}, err
	}
	root, err := workspace.openRoot()
	if err != nil {
		return ScaffoldResult{}, err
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

	entryRel := opts.Name + ".ktr"
	switch opts.Template {
	case TemplateBlank:
		content := ""
		if sourceLang != "" {
			content = fmt.Sprintf("@defaultLang: %s\n\n", sourceLang)
		}
		if err = batch.write(ctx, entryRel, strings.NewReader(content)); err != nil {
			return ScaffoldResult{}, err
		}
	case TemplateVisualNovel:
		header := fmt.Sprintf("@entry: %s\n@title: %s=%q\n@defaultLang: %s\n", entryRel, sourceLang, opts.Name, sourceLang)
		if err = batch.write(ctx, "_project.ktr", strings.NewReader(header)); err != nil {
			return ScaffoldResult{}, err
		}
		if err = batch.write(ctx, entryRel, strings.NewReader("")); err != nil {
			return ScaffoldResult{}, err
		}
		for _, dir := range assetDirs {
			if err = ctx.Err(); err != nil {
				return ScaffoldResult{}, err
			}
			if err = batch.mkdir(filepath.FromSlash(dir)); err != nil {
				return ScaffoldResult{}, err
			}
		}
	}

	if err = ctx.Err(); err != nil {
		return ScaffoldResult{}, err
	}

	entryPath := filepath.Join(workspace.Root(), filepath.FromSlash(entryRel))
	return ScaffoldResult{Workspace: workspace, EntryScript: entryPath}, nil
}

func validSourceLanguage(tag string) bool {
	if strings.EqualFold(tag, "off") {
		return false
	}
	primary, rest, more := strings.Cut(tag, "-")
	if strings.ContainsFunc(primary, func(r rune) bool { return !asciiLetter(r) }) ||
		(len(primary) < 2 || len(primary) > 8) && !(strings.EqualFold(primary, "x") && more) {
		return false
	}
	for more {
		var part string
		part, rest, more = strings.Cut(rest, "-")
		if len(part) == 0 || len(part) > 8 || strings.ContainsFunc(part, func(r rune) bool {
			return !asciiLetter(r) && (r < '0' || r > '9')
		}) {
			return false
		}
	}
	return true
}

func asciiLetter(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

func validRelativePath(rel string) bool {
	if rel == "" {
		return false
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if !filepath.IsLocal(clean) || clean == "." {
		return false
	}
	for _, part := range strings.Split(filepath.ToSlash(clean), "/") {
		if !ValidName(part) {
			return false
		}
	}
	return true
}

func (b *importBatch) mkdir(name string) error {
	clean := filepath.Clean(name)
	if !filepath.IsLocal(clean) || clean == "." {
		return fs.ErrInvalid
	}
	var dir string
	for _, part := range strings.Split(filepath.ToSlash(clean), "/") {
		if !ValidName(part) {
			return &fs.PathError{Op: "scaffold", Path: name, Err: fs.ErrInvalid}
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
			return &fs.PathError{Op: "scaffold", Path: dir, Err: fs.ErrExist}
		}
		if err == nil {
			b.created = append(b.created, createdEntry{dir, info})
		}
	}
	return nil
}
