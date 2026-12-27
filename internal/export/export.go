package webexport

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"ktorium/internal/locale"
	"ktorium/internal/preview"
	"ktorium/internal/storyfont"
)

//go:embed webplayer/*
var player embed.FS

type Options struct {
	Title, Root, Parent, Source, AspectRatio, Theme string
	Cover                                           string // An explicit image path, absolute or relative to Root.
	CreateZip                                       bool
	Folders                                         map[string][]string
	Analysis                                        preview.ExportAnalysis
	ProjectFiles                                    map[string]string
	Progress                                        func(files int, bytes int64)
}

type Diagnostic struct {
	Code    string           `json:"code"`
	Message string           `json:"message"`
	File    string           `json:"file,omitempty"`
	Line    int              `json:"line,omitempty"`
	Params  DiagnosticParams `json:"params"`
}

type DiagnosticParams struct {
	Kind   string `json:"kind,omitempty"`
	ID     string `json:"id,omitempty"`
	Path   string `json:"path,omitempty"`
	Detail string `json:"detail,omitempty"`
}

type Result struct {
	Path     string
	ZipPath  string
	Files    int
	Bytes    int64
	ZipBytes int64
	Warnings []Diagnostic
}

type manifest struct {
	Files         []string                        `json:"files,omitempty"`
	EntryPath     string                          `json:"entryPath,omitempty"`
	EntryBlock    string                          `json:"entryBlock,omitempty"`
	Titles        map[string]string               `json:"titles,omitempty"`
	SchemaVersion int                             `json:"schemaVersion"`
	ProjectID     string                          `json:"projectId"`
	Title         string                          `json:"title"`
	Entry         string                          `json:"entry"`
	Locales       []string                        `json:"locales"`
	DefaultLocale *string                         `json:"defaultLocale"`
	AspectRatio   string                          `json:"aspectRatio"`
	Theme         string                          `json:"theme"`
	CoverImage    string                          `json:"coverImage,omitempty"`
	CustomCSS     bool                            `json:"customCss"`
	AssetFolders  map[string][]string             `json:"assetFolders"`
	AssetIndex    []string                        `json:"assetIndex"`
	AssetMap      map[string]map[string][]string  `json:"assetMap"`
	Fonts         map[storyfont.Role]manifestFont `json:"fonts,omitempty"`
	CoreVersion   string                          `json:"coreVersion"`
	CoreRevision  string                          `json:"coreRevision"`
	Sections      []preview.AnalysisSection       `json:"sections,omitempty"`
	ExportedAt    time.Time                       `json:"exportedAt"`
}

type projectSettings struct {
	ProjectID string `json:"projectId"`
}

func id() string {
	bytes := make([]byte, 16)
	_, _ = rand.Read(bytes)
	return hex.EncodeToString(bytes)
}

func projectID(root *os.Root, create bool) (string, error) {
	const placeholder = "00000000000000000000000000000000"
	if !create && root == nil {
		return placeholder, nil
	}
	const name = "ktory.export.json"
	if root == nil {
		return id(), nil
	}
	data, err := root.ReadFile(name)
	if errors.Is(err, os.ErrNotExist) {
		if !create {
			return placeholder, nil
		}
		settings := projectSettings{ProjectID: id()}
		data, err = json.MarshalIndent(settings, "", "  ")
		if err != nil {
			return "", err
		}
		file, openErr := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if openErr == nil {
			_, writeErr := file.Write(append(data, '\n'))
			if err := errors.Join(writeErr, file.Close()); err != nil {
				_ = root.Remove(name)
				return "", err
			}
			return settings.ProjectID, nil
		}
		if !errors.Is(openErr, os.ErrExist) {
			return "", openErr
		}
		data, err = root.ReadFile(name)
	}
	if err != nil {
		return "", err
	}
	var settings projectSettings
	if err := json.Unmarshal(data, &settings); err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	if strings.TrimSpace(settings.ProjectID) == "" {
		return "", fmt.Errorf("%s is missing projectId", name)
	}
	return settings.ProjectID, nil
}

func playerRevision(checksums []byte) (string, error) {
	revision, _, _ := strings.Cut(string(checksums), "\n")
	revision = strings.TrimSuffix(revision, "\r")
	if _, err := hex.DecodeString(revision); len(revision) != 40 || err != nil {
		return "", errors.New("invalid embedded web player provenance")
	}
	return revision, nil
}

func exportManifest(opts Options, id string) (manifest, error) {
	checksums, err := player.ReadFile("webplayer/player.sha256")
	if err != nil {
		return manifest{}, err
	}
	revision, err := playerRevision(checksums)
	if err != nil {
		return manifest{}, err
	}
	version, err := player.ReadFile("webplayer/core-version")
	if err != nil {
		return manifest{}, err
	}
	if !slices.Contains([]string{"16:9", "16:10", "4:3"}, opts.AspectRatio) {
		opts.AspectRatio = "16:9"
	}
	if opts.Theme == "" {
		opts.Theme = "cinema-dark"
	}
	locales := opts.Analysis.Locales
	if primary := opts.Analysis.DefaultLocale; len(locales) == 0 && primary != nil {
		locales = []string{*primary}
	}
	// The player builds both language menus from Locales. Keep the original
	// script and its default intact for automatic playback of older projects.
	locales = slices.DeleteFunc(slices.Clone(locales), locale.LegacyChinese)
	if locales == nil {
		locales = []string{}
	}
	entry := "story/main.ktr"
	if opts.Analysis.EntryPath != "" {
		entry = "story/" + strings.TrimPrefix(assetURL(opts.Analysis.EntryPath), "assets/")
	}
	return manifest{
		Files: opts.Analysis.Files, EntryPath: opts.Analysis.EntryPath, EntryBlock: opts.Analysis.EntryBlock, Titles: opts.Analysis.Titles,
		SchemaVersion: 1, ProjectID: id, Title: opts.Title, Entry: entry,
		Locales: locales, DefaultLocale: opts.Analysis.DefaultLocale, AspectRatio: opts.AspectRatio,
		Theme: opts.Theme, AssetFolders: opts.Folders, AssetIndex: []string{},
		AssetMap: map[string]map[string][]string{}, CoreVersion: strings.TrimSpace(string(version)),
		CoreRevision: revision, Sections: opts.Analysis.Sections, ExportedAt: time.Now().UTC(),
	}, nil
}

// Write publishes a complete export in a fresh directory under Parent.
func Write(ctx context.Context, opts Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if strings.TrimSpace(opts.Title) == "" || (strings.TrimSpace(opts.Source) == "" && len(opts.Analysis.Files) == 0) {
		return Result{}, errors.New("a title and a manuscript are required")
	}
	root, err := openSource(opts.Root)
	if err != nil {
		return Result{}, err
	}
	if root != nil {
		defer root.Close()
	}
	destination, zipFile, err := newDestination(opts.Parent, opts.Title, opts.CreateZip)
	if err != nil {
		return Result{}, err
	}
	zipPath := ""
	if opts.CreateZip {
		zipPath = destination + ".zip"
	}
	cleanup := func(cause error) (Result, error) {
		var closeErr, removeZipErr error
		if zipFile != nil {
			closeErr = zipFile.Close()
			zipFile = nil
		}
		if zipPath != "" {
			if err := os.Remove(zipPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
				removeZipErr = err
			}
		}
		// This invocation owns destination and can discard a partial export.
		return Result{}, errors.Join(cause, closeErr, removeZipErr, os.RemoveAll(destination))
	}
	writer, err := os.OpenRoot(destination)
	if err != nil {
		return cleanup(err)
	}
	result, _, buildErr := build(ctx, opts, root, writer)
	_ = writer.Close()
	if buildErr != nil {
		return cleanup(buildErr)
	}
	result.Path = destination
	if opts.CreateZip {
		zipBytes, zipErr := writeZip(ctx, destination, zipFile)
		zipFile = nil
		if zipErr != nil {
			return cleanup(zipErr)
		}
		result.ZipPath = zipPath
		result.ZipBytes = zipBytes
	}
	return result, nil
}

func writeZip(ctx context.Context, destination string, zipFile *os.File) (int64, error) {
	zw := zip.NewWriter(zipFile)
	walkErr := filepath.WalkDir(destination, func(entryPath string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(destination, entryPath)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(rel)
		header.Method = zip.Deflate
		w, err := zw.CreateHeader(header)
		if err != nil {
			return err
		}
		src, err := os.Open(entryPath)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(w, exportReader{ctx, src})
		closeErr := src.Close()
		return errors.Join(copyErr, closeErr)
	})
	closeZipErr := zw.Close()
	if err := errors.Join(walkErr, closeZipErr, ctx.Err()); err != nil {
		_ = zipFile.Close()
		return 0, err
	}
	info, statErr := zipFile.Stat()
	closeFileErr := zipFile.Close()
	if err := errors.Join(statErr, closeFileErr); err != nil {
		return 0, err
	}
	return info.Size(), nil
}

func openSource(path string) (*os.Root, error) {
	if path == "" {
		return nil, nil
	}
	return os.OpenRoot(path)
}

func build(ctx context.Context, opts Options, root, writer *os.Root) (result Result, definition manifest, err error) {
	if err := ctx.Err(); err != nil {
		return result, definition, err
	}
	project, err := projectID(root, writer != nil)
	if err != nil {
		return result, definition, err
	}
	definition, err = exportManifest(opts, project)
	if err != nil {
		return result, definition, err
	}
	export := bundle{ctx: ctx, source: root, target: writer, manifest: &definition, files: map[string]bool{}, progress: opts.Progress}
	if err = export.fonts(); err != nil {
		return result, definition, err
	}
	if err = export.assets(opts.Analysis.Tags); err != nil {
		return result, definition, err
	}
	if opts.Analysis.UsesMusicClock {
		hasMusic := false
		for _, files := range definition.AssetMap["music"] {
			hasMusic = hasMusic || len(files) > 0
		}
		if !hasMusic {
			export.warn(Diagnostic{Code: "story.music-clock", Message: "This script declares music.position but no background music was found."})
		}
	}
	if opts.Cover != "" {
		if err := export.addCover(opts.Cover); err != nil {
			return result, definition, err
		}
	}
	if err = export.customCSS(); err != nil {
		return result, definition, err
	}
	if len(definition.Files) == 0 {
		err = export.write("story/main.ktr", strings.NewReader(strings.TrimPrefix(opts.Source, "\ufeff")))
	} else {
		for _, file := range definition.Files {
			source, ok := opts.ProjectFiles[file]
			if !ok || !filepath.IsLocal(filepath.FromSlash(file)) || path.Clean(file) != file || strings.ContainsAny(file, "\\:#") {
				return result, definition, fmt.Errorf("invalid project source path %q", file)
			}
			if err = export.write("story/"+file, strings.NewReader(strings.TrimPrefix(source, "\ufeff"))); err != nil {
				break
			}
		}
	}
	if err != nil {
		return result, definition, err
	}
	for _, name := range runtimeFiles {
		data, err := player.Open("webplayer/" + name)
		if err != nil {
			return result, definition, err
		}
		path := name
		if name != "index.html" {
			path = "runtime/" + name
		}
		err = export.write(path, data)
		_ = data.Close()
		if err != nil {
			return result, definition, err
		}
	}
	if err = export.write("runtime/standard_tags.json", strings.NewReader(string(stageSchema()))); err != nil {
		return result, definition, err
	}
	slices.Sort(definition.AssetIndex)
	data, err := json.MarshalIndent(definition, "", "  ")
	if err != nil {
		return result, definition, err
	}
	if err = export.write("manifest.json", strings.NewReader(string(data)+"\n")); err != nil {
		return result, definition, err
	}
	if export.result.Bytes > 100*1024*1024 {
		export.warn(Diagnostic{Code: "export.size", Message: "Export exceeds 100 MiB."})
	}
	return export.result, definition, nil
}

var runtimeFiles = []string{"index.html", "player.css", "player-shell.js", "stage-audio.js", "stage-deliveries.js",
	"stage-renderer.js", "stage-reducer.js", "stage-view.js", "stage.css", "ktory-wasm.js", "ktory_wasm.wasm", "LICENSE"}

func destinationName(title string) string {
	name := strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '-'
		}
		return r
	}, title)
	name = strings.Trim(strings.TrimSpace(name), ".")
	if name == "" {
		name = "Story"
	}
	return name + "-H5"
}

func availableDestination(parent, title string, reserve func(string) error) (string, error) {
	name := destinationName(title)
	for number := 1; ; number++ {
		folder := name
		if number > 1 {
			folder += fmt.Sprintf("-%d", number)
		}
		target := filepath.Join(parent, folder)
		if err := reserve(target); !errors.Is(err, fs.ErrExist) {
			return target, err
		}
	}
}

func newDestination(parent, title string, createZip bool) (string, *os.File, error) {
	var zipFile *os.File
	destination, err := availableDestination(parent, title, func(path string) error {
		if err := os.Mkdir(path, 0755); err != nil {
			return err
		}
		if !createZip {
			return nil
		}
		file, err := os.OpenFile(path+".zip", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err != nil {
			_ = os.Remove(path)
			return err
		}
		zipFile = file
		return nil
	})
	if err != nil {
		return "", nil, err
	}
	return destination, zipFile, nil
}

func checkAvailable(path string) error {
	_, err := os.Lstat(path)
	if err == nil {
		return fs.ErrExist
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Destination previews the first available name without reserving it.
// Pass createZip=true to also avoid colliding with an existing sibling .zip archive.
func Destination(parent, title string, createZip ...bool) (string, error) {
	if parent == "" {
		return "", fs.ErrInvalid
	}
	info, err := os.Stat(parent)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fs.ErrInvalid
	}
	zipOutput := len(createZip) > 0 && createZip[0]
	return availableDestination(parent, title, func(path string) error {
		if err := checkAvailable(path); err != nil {
			return err
		}
		if zipOutput {
			if err := checkAvailable(path + ".zip"); err != nil {
				return err
			}
		}
		return nil
	})
}

type bundle struct {
	ctx            context.Context
	source, target *os.Root
	manifest       *manifest
	files          map[string]bool
	result         Result
	progress       func(int, int64)
}

func (b *bundle) warn(warning Diagnostic) {
	if !slices.Contains(b.result.Warnings, warning) {
		b.result.Warnings = append(b.result.Warnings, warning)
	}
}

func (b *bundle) write(path string, contents io.Reader) error {
	if err := b.ctx.Err(); err != nil {
		return err
	}
	if b.target == nil {
		size, err := io.Copy(io.Discard, contents)
		b.count(size)
		return err
	}
	path = filepath.FromSlash(path)
	if err := b.target.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	output, err := b.target.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	size, err := io.Copy(output, exportReader{b.ctx, contents})
	b.count(size)
	return errors.Join(err, output.Close())
}

func (b *bundle) count(size int64) {
	b.result.Files++
	b.result.Bytes += size
	if b.progress != nil {
		b.progress(b.result.Files, b.result.Bytes)
	}
}

type exportReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r exportReader) Read(buf []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buf)
}
