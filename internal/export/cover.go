package webexport

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// OpenCover checks a file explicitly selected in the system image picker.
func OpenCover(path string) (*os.File, fs.FileInfo, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".webp":
	default:
		return nil, nil, errors.New("expected a PNG, JPEG, or WebP image")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errors.New("the cover must be an image file")
	}
	file, err := os.Open(path)
	if err == nil {
		info, err = file.Stat()
		if err == nil && info.Mode().IsRegular() {
			return file, info, nil
		}
		_ = file.Close()
		if err == nil {
			err = errors.New("the cover must be an image file")
		}
	}
	return nil, nil, err
}

func (b *bundle) addCover(path string) error {
	if !filepath.IsAbs(path) {
		asset, err := b.copyAsset(path)
		if err == nil {
			b.manifest.CoverImage = assetURL(asset)
		}
		return err
	}
	if b.source != nil {
		relative, err := filepath.Rel(b.source.Name(), path)
		relative = filepath.ToSlash(relative)
		if err == nil && b.existing(relative) != "" {
			return b.addCover(relative)
		}
	}
	file, info, err := OpenCover(path)
	if err != nil {
		return err
	}
	defer file.Close()
	name := "cover" + strings.ToLower(filepath.Ext(path))
	b.warnAssetSize(filepath.Base(path), info.Size())
	if b.target == nil {
		b.count(info.Size())
	} else if err := b.write(name, file); err != nil {
		return err
	}
	b.manifest.CoverImage = name
	return nil
}
