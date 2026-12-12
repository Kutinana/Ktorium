package webexport

import (
	"bytes"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/gomono"
	"ktorium/internal/storyfont"
)

func TestExportProjectFontRolesAndFallback(t *testing.T) {
	project, destination := t.TempDir(), t.TempDir()
	root, err := os.OpenRoot(project)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	write := func(path string, data []byte) {
		t.Helper()
		if err := root.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := root.WriteFile(path, data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	set := func(role storyfont.Role, path string) {
		t.Helper()
		if err := storyfont.Set(root, role, path); err != nil {
			t.Fatal(err)
		}
	}
	speaker, content := "fonts/名前 Mono.ttf", "fonts/Content.ttf"
	write(speaker, gomono.TTF)
	write(speaker+".license.txt", []byte("Example license"))
	write(content, gobolditalic.TTF)
	write("fonts/unused.ttf", gomono.TTF)
	set(storyfont.Speaker, speaker)
	set(storyfont.Content, content)
	export := func() (Result, manifest) {
		t.Helper()
		result, err := Write(t.Context(), Options{Title: "Fonts", Root: project, Parent: destination, Source: ": Hello."})
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(result.Path, "manifest.json"))
		if err != nil {
			t.Fatal(err)
		}
		var m manifest
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		return result, m
	}
	result, manifest := export()
	if len(result.Warnings) != 0 || len(manifest.Fonts) != 2 {
		t.Fatalf("export warnings %+v and fonts %+v", result.Warnings, manifest.Fonts)
	}
	if manifest.Fonts[storyfont.Speaker].Weight != 400 || manifest.Fonts[storyfont.Speaker].Italic ||
		manifest.Fonts[storyfont.Content].Weight != 600 || !manifest.Fonts[storyfont.Content].Italic {
		t.Fatalf("wrong font face attributes: %+v", manifest.Fonts)
	}
	for role, original := range map[storyfont.Role][]byte{storyfont.Speaker: gomono.TTF, storyfont.Content: gobolditalic.TTF} {
		path, err := url.PathUnescape(manifest.Fonts[role].Path)
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(result.Path, path))
		if err != nil || !bytes.Equal(data, original) {
			t.Fatalf("export did not preserve original bytes for %s: %v", role, err)
		}
	}
	if _, err := os.Stat(filepath.Join(result.Path, "assets", speaker+".license.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(result.Path, "assets/fonts/unused.ttf")); !os.IsNotExist(err) {
		t.Fatalf("unexpected unselected font: %v", err)
	}

	set(storyfont.Content, speaker)
	_, shared := export()
	if shared.Fonts[storyfont.Content].Path != shared.Fonts[storyfont.Speaker].Path ||
		!slices.Equal(shared.AssetIndex, []string{speaker, speaker + ".license.txt"}) {
		t.Fatalf("font assets were duplicated: %+v", shared)
	}

	// A link escaping the project must not become a portable font.
	outside := filepath.Join(destination, "outside.ttf")
	if err := os.WriteFile(outside, gobolditalic.TTF, 0644); err != nil {
		t.Fatal(err)
	}
	broken := "fonts/outside.ttf"
	if err := os.Symlink(outside, filepath.Join(project, broken)); err != nil {
		t.Logf("checking a missing font because a symlink could not be created: %v", err)
	}
	set(storyfont.Content, broken)
	fallback, m := export()
	if len(m.Fonts) != 1 || m.Fonts[storyfont.Speaker].Path == "" || len(fallback.Warnings) != 1 ||
		fallback.Warnings[0].Code != "font.unavailable" || !strings.Contains(fallback.Warnings[0].Message, "content:") {
		t.Fatalf("wrong isolated font fallback: %+v, %+v", m.Fonts, fallback.Warnings)
	}
}
