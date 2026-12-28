package stage

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenMediaAllowsMoveWhileReading(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sky.png")
	if err := os.WriteFile(path, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := openMedia(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	// Undo can move the replacement to the trash and restore the original
	// before the thumbnail worker finishes reading its open file.
	if err := os.Rename(path, filepath.Join(dir, "trash.png")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(f); err != nil || string(got) != "replacement" {
		t.Fatalf("preview read %q, %v after undo", got, err)
	}
}
