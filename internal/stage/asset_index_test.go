package stage

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestScanAssetsMatchesExtensionCase(t *testing.T) {
	root := t.TempDir()
	for _, filename := range []string{"sea.PNG", "nested/shore.JpG", "nested/wave.WAV", "nested/ignore.TXT"} {
		path := filepath.Join(root, "assets", filename)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	folders := []string{"assets"}
	for _, test := range []struct {
		kind string
		ids  []string
	}{
		{"background", []string{"nested/shore", "sea"}},
		{"sound", []string{"nested/wave"}},
	} {
		if ids := scanAssets(root, test.kind, folders); !slices.Equal(ids, test.ids) {
			t.Errorf("%s assets = %v, want %v", test.kind, ids, test.ids)
		}
		for _, id := range test.ids {
			if file, _ := Locate(root, folders, test.kind, id); file.Path == "" {
				t.Errorf("%q did not resolve from the indexed ID", id)
			}
			// Exercise the directory lookup on case-insensitive volumes too.
			if file := locateExport(filepath.Join(root, folders[0], filepath.FromSlash(id)), Extensions(test.kind)); file.Path == "" {
				t.Errorf("%q did not resolve by its exported extension", id)
			}
		}
	}
}

func TestExpressionAssetSuffixes(t *testing.T) {
	got := ExpressionAssets([]string{"other", "portrait/smile", "portrait_smile", "portrait_angry", "portrait_"}, "portrait")
	if want := []string{"smile", "angry", "other"}; !slices.Equal(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}
