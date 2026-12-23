package project

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// TemplateKind selects the initial structure created by Scaffold.
type TemplateKind string

const (
	TemplateBlank       TemplateKind = "blank"
	TemplateVisualNovel TemplateKind = "visual_novel"
	TemplateSample      TemplateKind = "sample"
)

// DefaultVisualNovelAssetDirs matches the default stage asset folders in Ktorium.
var DefaultVisualNovelAssetDirs = []string{"backgrounds", "portraits", "audio"}

// ScaffoldOptions configures a new project directory created by Scaffold.
type ScaffoldOptions struct {
	ParentDir  string
	Name       string
	Template   TemplateKind
	SamplePath string
	AssetDirs  []string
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

	var sampleInfo fs.FileInfo
	var assetDirs []string
	switch opts.Template {
	case TemplateBlank:
	case TemplateVisualNovel:
		assetDirs = opts.AssetDirs
		if len(assetDirs) == 0 {
			assetDirs = DefaultVisualNovelAssetDirs
		}
		for _, dir := range assetDirs {
			if !validRelativePath(dir) {
				return ScaffoldResult{}, &fs.PathError{Op: "scaffold", Path: dir, Err: fs.ErrInvalid}
			}
		}
	case TemplateSample:
		if strings.TrimSpace(opts.SamplePath) == "" {
			return ScaffoldResult{}, fs.ErrInvalid
		}
		sampleInfo, err = os.Lstat(opts.SamplePath)
		if err != nil {
			return ScaffoldResult{}, err
		}
		if !sampleInfo.IsDir() && (!sampleInfo.Mode().IsRegular() || !isScript(opts.SamplePath)) {
			return ScaffoldResult{}, &fs.PathError{Op: "scaffold", Path: opts.SamplePath, Err: fs.ErrInvalid}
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

	var entryRel string
	switch opts.Template {
	case TemplateBlank:
		entryRel = opts.Name + ".ktr"
		content := fmt.Sprintf("// title: %s\n\n: \n", opts.Name)
		if err = batch.write(ctx, entryRel, strings.NewReader(content)); err != nil {
			return ScaffoldResult{}, err
		}
	case TemplateVisualNovel:
		entryRel = opts.Name + ".ktr"
		header := fmt.Sprintf("@entry: %s\n@title: en=%q\n@defaultLang: en\n@speaker narrator: en=\"Narrator\"\n", entryRel, opts.Name)
		if err = batch.write(ctx, "_project.ktr", strings.NewReader(header)); err != nil {
			return ScaffoldResult{}, err
		}
		script := fmt.Sprintf("=== Opening ===\n\n: The curtain rises on %s.\n", opts.Name)
		if err = batch.write(ctx, entryRel, strings.NewReader(script)); err != nil {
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
	case TemplateSample:
		entryRel, err = copySampleIntoBatch(ctx, &batch, opts.SamplePath, sampleInfo)
		if err != nil {
			return ScaffoldResult{}, err
		}
	}

	if err = ctx.Err(); err != nil {
		return ScaffoldResult{}, err
	}

	entryPath := ""
	if entryRel != "" {
		entryPath = filepath.Join(workspace.Root(), filepath.FromSlash(entryRel))
	} else {
		scripts, listErr := workspace.Scripts()
		if listErr != nil {
			err = listErr
			return ScaffoldResult{}, err
		}
		for _, s := range scripts {
			if s.Relative != "_project.ktr" {
				entryPath = s.Path
				break
			}
		}
		if entryPath == "" && len(scripts) > 0 {
			entryPath = scripts[0].Path
		}
	}

	return ScaffoldResult{Workspace: workspace, EntryScript: entryPath}, nil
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

func copySampleIntoBatch(ctx context.Context, batch *importBatch, samplePath string, info fs.FileInfo) (string, error) {
	if !info.IsDir() {
		name := filepath.Base(samplePath)
		if !ValidName(name) {
			return "", &fs.PathError{Op: "scaffold", Path: samplePath, Err: fs.ErrInvalid}
		}
		if err := batch.copy(ctx, Copy{Source: samplePath, Destination: name}); err != nil {
			return "", err
		}
		return name, nil
	}

	preferred := filepath.Base(samplePath) + ".ktr"
	var entryRel string
	err := filepath.WalkDir(samplePath, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == samplePath {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(samplePath, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			return batch.mkdir(rel)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if err := batch.copy(ctx, Copy{Source: path, Destination: rel}); err != nil {
			return err
		}
		slash := filepath.ToSlash(rel)
		if slash == preferred {
			entryRel = slash
		} else if entryRel == "" && isScript(slash) && slash != "_project.ktr" {
			entryRel = slash
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return entryRel, nil
}
