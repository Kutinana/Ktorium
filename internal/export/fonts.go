package webexport

import (
	"bytes"
	"fmt"

	"ktorium/internal/storyfont"
)

type manifestFont struct {
	Path   string `json:"path"`
	Weight int    `json:"weight"`
	Italic bool   `json:"italic,omitempty"`
}

func (b *bundle) fonts() error {
	config, err := storyfont.ReadConfig(b.source)
	if err != nil {
		b.warn(Diagnostic{Code: "font.config", Message: err.Error(), Params: DiagnosticParams{Detail: err.Error()}})
		return nil
	}
	for _, role := range []storyfont.Role{storyfont.Speaker, storyfont.Content} {
		filename := config.Path(role)
		if filename == "" {
			continue
		}
		if !storyfont.ValidPath(filename) {
			b.warn(Diagnostic{Code: "font.unavailable", Message: fmt.Sprintf("%s: invalid font path %q", role, filename),
				Params: DiagnosticParams{Kind: string(role), Path: filename}})
			continue
		}
		face, data, err := storyfont.ReadFace(b.source.FS(), filename)
		if err != nil {
			b.warn(Diagnostic{Code: "font.unavailable", Message: fmt.Sprintf("%s: %s: %v", role, filename, err),
				Params: DiagnosticParams{Kind: string(role), Path: filename, Detail: err.Error()}})
			continue
		}
		if !b.files[filename] {
			if err := b.write("assets/"+filename, bytes.NewReader(data)); err != nil {
				return err
			}
			b.files[filename] = true
			b.manifest.AssetIndex = append(b.manifest.AssetIndex, filename)
			license := filename + ".license.txt"
			if b.existing(license) != "" {
				if _, err := b.copyAsset(license); err != nil {
					return err
				}
			}
		}
		if b.manifest.Fonts == nil {
			b.manifest.Fonts = make(map[storyfont.Role]manifestFont)
		}
		b.manifest.Fonts[role] = manifestFont{Path: assetURL(filename), Weight: face.Weight, Italic: face.Italic}
	}
	return nil
}
