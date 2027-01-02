package webexport

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"ktorium/internal/preview"
	"ktorium/internal/stage"
)

func stageSchema() []byte { return stage.StandardTagsJSON() }

type reference struct {
	kind, id, file string
	line           int
}

var resourceKinds = map[string]string{
	"bg": "background", "cg": "cg", "portrait": "portrait", "portraitenter": "portrait", "playbgm": "music",
	"playambience": "ambience", "playse": "sound", "voice": "voice",
}

func (b *bundle) assets(tags []preview.Event) error {
	var portraits, expressions []reference
	for _, tag := range tags {
		params, standard := stage.Parameters(tag.Name)
		if !standard {
			continue
		}
		effect, err := stage.NormalizeEvent(params, tag)
		if err != nil {
			b.warn(Diagnostic{Code: "stage.invalid-argument", Message: fmt.Sprintf(".%s: %s", tag.Name, err),
				File: tag.FilePath, Line: tag.LineNumber, Params: DiagnosticParams{ID: tag.Name, Detail: err.Error()}})
			continue
		}
		if effect.Kind == "expression" {
			expressions = append(expressions, reference{"portrait", effect.ID, tag.FilePath, tag.LineNumber})
			continue
		}
		kind := resourceKinds[effect.Kind]
		if kind == "" || effect.ID == "" ||
			((kind == "portrait" || kind == "background" || kind == "cg") && strings.EqualFold(effect.ID, "none")) {
			continue
		}
		ref := reference{kind, effect.ID, tag.FilePath, tag.LineNumber}
		if kind == "portrait" {
			portraits = append(portraits, ref)
		}
		if err := b.addReference(ref, true); err != nil {
			return err
		}
	}
	for _, expression := range expressions {
		if err := b.addReference(expression, false); err != nil {
			return err
		}
		for _, portrait := range portraits {
			for _, id := range stage.ExpressionCandidates(portrait.id, expression.id)[:2] {
				if err := b.addReference(reference{"portrait", id, expression.file, expression.line}, false); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (b *bundle) addReference(ref reference, warnMissing bool) error {
	if err := b.ctx.Err(); err != nil {
		return err
	}
	mapping := b.manifest.AssetMap[ref.kind]
	if mapping == nil {
		mapping = map[string][]string{}
		b.manifest.AssetMap[ref.kind] = mapping
	}
	files, cached := mapping[ref.id]
	if !cached {
		files = []string{}
		for _, path := range b.candidates(ref.kind, ref.id) {
			file, err := b.copyAsset(path)
			if err != nil {
				return err
			}
			files = append(files, file)
		}
		mapping[ref.id] = files
	}
	if len(files) == 0 && warnMissing {
		b.warn(Diagnostic{Code: "asset.missing", Message: ref.kind + " · " + ref.id, File: ref.file, Line: ref.line,
			Params: DiagnosticParams{Kind: ref.kind, ID: ref.id}})
	}
	if len(files) > 0 && slices.Contains([]string{"music", "ambience", "sound", "voice"}, ref.kind) &&
		!slices.ContainsFunc(files, func(path string) bool { return !strings.EqualFold(filepath.Ext(path), ".ogg") }) {
		b.warn(Diagnostic{Code: "audio.ogg-only", Message: ref.id + " · Safari before 18.4 may require MP3 or M4A.",
			File: ref.file, Line: ref.line, Params: DiagnosticParams{ID: ref.id}})
	}
	return nil
}

func (b *bundle) candidates(kind, id string) []string {
	if b.source == nil || !localAsset(id) {
		return nil
	}
	audio := slices.Contains([]string{"music", "ambience", "sound", "voice"}, kind)
	extensions := stage.Extensions(kind)
	if audio {
		extensions = append(extensions, ".m4a")
	}
	var paths []string
	for _, folder := range b.manifest.AssetFolders[kind] {
		folder = filepath.ToSlash(folder)
		if !localAsset(folder) {
			continue
		}
		assetPath := path.Join(folder, id)
		if path.Ext(id) != "" {
			if file := b.existing(assetPath); file != "" {
				return []string{file}
			}
			continue
		}
		matches := make(map[string]string)
		directory, err := b.source.Open(filepath.FromSlash(path.Dir(assetPath)))
		if err == nil {
			entries, _ := directory.ReadDir(-1)
			_ = directory.Close()
			slices.SortFunc(entries, func(a, z os.DirEntry) int { return strings.Compare(a.Name(), z.Name()) })
			for _, entry := range entries {
				extension := path.Ext(entry.Name())
				if strings.TrimSuffix(entry.Name(), extension) != path.Base(assetPath) {
					continue
				}
				file := b.existing(path.Join(path.Dir(assetPath), entry.Name()))
				if file != "" {
					key := strings.ToLower(extension)
					if matches[key] == "" || extension == key {
						matches[key] = file
					}
				}
			}
		}
		for _, extension := range extensions {
			if match := matches[extension]; match != "" && !slices.Contains(paths, match) {
				paths = append(paths, match)
				if !audio {
					return paths
				}
			}
		}
	}
	return paths
}

func localAsset(path string) bool {
	if !filepath.IsLocal(filepath.FromSlash(path)) || strings.ContainsAny(path, ":\\") {
		return false
	}
	for piece := range strings.SplitSeq(filepath.ToSlash(path), "/") {
		if strings.HasPrefix(piece, ".") && piece != "." {
			return false
		}
	}
	return true
}

func (b *bundle) existing(name string) string {
	if b.source == nil || !localAsset(name) {
		return ""
	}
	info, err := b.source.Stat(filepath.FromSlash(name))
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return path.Clean(name)
}

func (b *bundle) copyAsset(path string) (string, error) {
	path = b.existing(path)
	if path == "" {
		return "", fs.ErrNotExist
	}
	if b.files[path] {
		return path, nil
	}
	if err := b.ctx.Err(); err != nil {
		return "", err
	}
	input, err := b.source.Open(filepath.FromSlash(path))
	if err != nil {
		return "", err
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("asset is not a regular file: %s", path)
	}
	b.warnAssetSize(path, info.Size())
	if b.target == nil {
		b.count(info.Size())
	} else if err = b.write("assets/"+path, input); err != nil {
		return "", err
	}
	b.manifest.AssetIndex = append(b.manifest.AssetIndex, path)
	b.files[path] = true
	return path, nil
}

func (b *bundle) warnAssetSize(path string, size int64) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		if size > 4*1024*1024 {
			b.warn(Diagnostic{Code: "asset.large-png", Message: path, Params: DiagnosticParams{Path: path}})
		}
	case ".wav":
		if size > 5*1024*1024 {
			b.warn(Diagnostic{Code: "asset.large-wav", Message: path, Params: DiagnosticParams{Path: path}})
		}
	}
}

func assetURL(path string) string {
	parts := strings.Split(path, "/")
	for index := range parts {
		parts[index] = url.PathEscape(parts[index])
	}
	return "assets/" + strings.Join(parts, "/")
}

var cssURL = regexp.MustCompile(`(?is)url\(\s*(?:"([^"]*)"|'([^']*)'|([^)]*))\s*\)`)

func (b *bundle) customCSS() error {
	if b.source == nil {
		return nil
	}
	data, err := b.source.ReadFile("ktory.export.css")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var copyError error
	rewritten := cssURL.ReplaceAllStringFunc(string(data), func(token string) string {
		match := cssURL.FindStringSubmatch(token)
		path := strings.TrimSpace(match[1] + match[2] + match[3])
		if strings.HasPrefix(path, "data:") || strings.HasPrefix(path, "#") {
			return token
		}
		if file := b.existing(path); file != "" {
			_, err := b.copyAsset(file)
			if err != nil && copyError == nil {
				copyError = err
			}
			return `url("` + assetURL(file) + `")`
		}
		b.warn(Diagnostic{Code: "css.asset-unavailable", Message: path, Params: DiagnosticParams{Path: path}})
		return `url("data:,")`
	})
	if copyError != nil {
		return copyError
	}
	b.manifest.CustomCSS = true
	return b.write("custom.css", strings.NewReader(rewritten))
}
