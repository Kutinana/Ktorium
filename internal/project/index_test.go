package project

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadFileSymbolsUsesManuscriptParserAndSkipsNonText(t *testing.T) {
	root := t.TempDir()
	valid := writeFile(t, root, "chapter/scene.ktr")
	for name, bytes := range map[string]string{
		valid:                              "\ufeff@speaker yue: zh=月岛\r\n=== Arrival ===\r\n  yue: 原文",
		writeFile(t, root, "bad-utf8.ktr"): "\xff",
		writeFile(t, root, "has-nul.ktr"):  "\x00",
	} {
		if err := os.WriteFile(name, []byte(bytes), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	removed := writeFile(t, root, "deleted.ktr")
	w, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	files, err := w.Scripts()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(removed); err != nil {
		t.Fatal(err)
	}
	resolved, err := w.Script("chapter/scene.ktr")
	if err != nil {
		t.Fatal(err)
	}
	index := w.ReadFileSymbols(files)
	if len(index) != 1 {
		t.Fatalf("disk index contains %d files, want 1", len(index))
	}
	symbols := NewSymbols([]FileSymbols{index[resolved.Path]})
	if loc, result := symbols.ResolveSection("opening.ktr", "arrival"); result != Resolved || loc != (Location{resolved.Path, 1}) {
		t.Fatalf("disk section = %+v, result = %v", loc, result)
	}
	if speaker, result := symbols.ResolveSpeaker("opening.ktr", "月岛"); result != Resolved || speaker.Path != resolved.Path {
		t.Fatalf("disk speaker = %+v, result = %v", speaker, result)
	}
}

func TestReadFileSymbolsRejectsDirectorySymlinkAfterDiscovery(t *testing.T) {
	root := t.TempDir()
	inside := writeFile(t, root, "chapters/scene.ktr")
	outside := t.TempDir()
	writeFile(t, outside, "scene.ktr")
	w, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	files, err := w.Scripts()
	if err != nil || len(files) != 1 {
		t.Fatalf("initial scripts = %v, error = %v", files, err)
	}
	if err := os.Remove(inside); err != nil {
		t.Fatal(err)
	}
	chapters := filepath.Join(root, "chapters")
	if err := os.Remove(chapters); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, chapters); err != nil {
		t.Skipf("creating symlinks is unavailable: %v", err)
	}
	if files := w.ReadFileSymbols(files); len(files) != 0 {
		t.Fatalf("read external symbols after the directory was replaced: %v", files)
	}
}
