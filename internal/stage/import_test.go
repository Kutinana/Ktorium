package stage

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestImportSelectionAndFolders(t *testing.T) {
	root := t.TempDir()
	files := []string{
		"backgrounds/scene.v2.PNG", "portraits/hero/happy.webp", "cg/none.JPEG",
		"bgm/open.mp3", "se/bell.wav", "ambience/forest.OGG", "voice/hero/hello.mp3",
		"unknown.txt", ".hidden/cache.png", "chapter/act.KTR",
	}
	for _, file := range files {
		path := filepath.Join(root, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Symlink(filepath.Join(root, "backgrounds"), filepath.Join(root, "link"))
	result, err := ScanImport(t.Context(), []string{root, filepath.Join(root, "cg", "none.JPEG")}, false)
	if err != nil || len(result.Assets) != 7 || result.Skipped != 2 || result.Project != "" {
		t.Fatalf("selection: %+v %v", result, err)
	}
	folders := map[string][]string{
		"background": {"backgrounds"}, "portrait": {"portraits"}, "cg": {"cg", "backgrounds"},
		"music": {"audio", "bgm"}, "sound": {"audio", "se"}, "ambience": {"audio", "ambience", "bgm"}, "voice": {"audio", "voice"},
	}
	seen := make(map[string]bool)
	for _, asset := range result.Assets {
		path := asset.Destination(folders)
		want, _ := filepath.Rel(root, asset.Path)
		switch asset.Kind {
		case "background":
			want = filepath.Join("backgrounds", "scene_v2.PNG")
		case "cg":
			want = filepath.Join("cg", "none_1.JPEG")
		}
		if path == "" || path != want || seen[asset.Kind] {
			t.Errorf("wrong destination %q for %+v", path, asset)
		}
		seen[asset.Kind] = true
		ids := scanAssets(root, asset.Kind, folders[asset.Kind])
		if !slices.ContainsFunc(ids, func(id string) bool {
			f, _ := Locate(root, folders[asset.Kind], asset.Kind, id)
			return f.Path != "" && sameImportFile(t, f.Path, asset.Path)
		}) {
			t.Errorf("no usable ID for %+v in %v", asset, ids)
		}
	}
	if got, err := ScanImport(t.Context(), []string{root}, true); err != nil || got.Project != root || len(got.Assets) != 0 {
		t.Fatal(got, err)
	}
	if got, err := ScanImport(t.Context(), []string{filepath.Join(root, "portraits")}, true); err != nil || len(got.Assets) != 1 || got.Assets[0].ID != "hero/happy" || got.Assets[0].Kind != "portrait" {
		t.Fatal(got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := ScanImport(ctx, []string{root}, true); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestImportCustomFolders(t *testing.T) {
	source := AssetSource{Path: "hero.png", ID: "main", Kind: "portrait"}
	folders := map[string][]string{"portrait": {"../outside", filepath.Join("art", "people")}}
	if got := source.Destination(folders); got != filepath.Join("art", "people", "main.png") {
		t.Fatal(got)
	}
	folders["portrait"] = []string{"../outside"}
	if got := source.Destination(folders); got != "" {
		t.Fatal(got)
	}
	source.Kind = "voice"
	folders["voice"] = []string{"voice"}
	if got := source.Destination(folders); got != "" {
		t.Fatal("accepted image as audio", got)
	}
}

func sameImportFile(t *testing.T, a, b string) bool {
	t.Helper()
	left, err := os.Stat(a)
	if err != nil {
		t.Fatal(err)
	}
	right, err := os.Stat(b)
	if err != nil {
		t.Fatal(err)
	}
	return os.SameFile(left, right)
}

func TestImportIDSearchOrder(t *testing.T) {
	root := t.TempDir()
	folders := map[string][]string{
		"music": {"audio", "bgm"}, "sound": {"audio", "se"}, "background": {"backgrounds"}, "portrait": {"portraits"},
	}
	if err := os.MkdirAll(filepath.Join(root, "audio", "ep1"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "audio", "ep1", "rain.OGG"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	rain := AssetSource{Path: "breeze.mp3", Kind: "music", ID: "ep1/rain"}
	if err := CheckImportIDs(t.Context(), root, []AssetSource{rain}, folders); !errors.Is(err, fs.ErrExist) {
		t.Fatal("shared folder would shadow this import", err)
	}
	sky := AssetSource{Path: "scene.jpg", Kind: "background", ID: "sky"}
	duplicate := AssetSource{Path: "sky.webp", Kind: "background", ID: "sky"}
	if err := CheckImportIDs(t.Context(), "", []AssetSource{sky, duplicate}, folders); !errors.Is(err, fs.ErrExist) {
		t.Fatal("ambiguous extensionless ID", err)
	}
	duplicate.Kind = "portrait"
	if err := CheckImportIDs(t.Context(), root, []AssetSource{sky, duplicate}, folders); err != nil {
		t.Fatal("distinct uses can share ID", err)
	}
}
