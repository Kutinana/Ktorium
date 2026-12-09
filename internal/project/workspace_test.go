package project

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestWorkspaceDiscoversAndRefreshesManuscripts(t *testing.T) {
	root := t.TempDir()
	w, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if files, err := w.Scripts(); err != nil || len(files) != 0 {
		t.Fatalf("empty workspace files = %v, error = %v", files, err)
	}
	writeFile(t, root, "z-last.ktr")
	writeFile(t, root, "scenes/first.ktr")
	writeFile(t, root, "scenes/extra.KTR")
	writeFile(t, root, "scenes/readme.txt")
	writeFile(t, root, "folder.ktr/content.txt")
	writeFile(t, root, ".git/hidden.ktr")
	writeFile(t, root, "scenes/.history/hidden.ktr")
	checkFiles := func(want ...string) {
		t.Helper()
		files, err := w.Scripts()
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, file := range files {
			got = append(got, file.Relative)
			if file.Path != filepath.Join(w.Root(), filepath.FromSlash(file.Relative)) {
				t.Fatalf("script has inconsistent absolute and relative paths: %+v", file)
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("script list = %v, want %v", got, want)
		}
	}
	checkFiles("scenes/extra.KTR", "scenes/first.ktr", "z-last.ktr")
	listing, err := w.Explore()
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, entry := range listing.Entries {
		paths = append(paths, entry.Relative)
	}
	if !slices.Equal(paths, []string{
		".git", ".git/hidden.ktr", "folder.ktr", "folder.ktr/content.txt",
		"scenes", "scenes/.history", "scenes/.history/hidden.ktr",
		"scenes/extra.KTR", "scenes/first.ktr", "scenes/readme.txt", "z-last.ktr",
	}) || len(listing.Scripts) != 3 {
		t.Fatalf("explorer entries or manuscript discovery = %v, %v", paths, listing.Scripts)
	}
	if err := os.Remove(filepath.Join(root, "scenes", "extra.KTR")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, "draft.ktr")
	checkFiles("draft.ktr", "scenes/first.ktr", "z-last.ktr")
	hidden, err := Open(filepath.Join(root, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	if files, err := hidden.Scripts(); err != nil || len(files) != 1 || files[0].Relative != "hidden.ktr" {
		t.Fatalf("explicitly opened dot directory: scripts = %v, error = %v", files, err)
	}
}

func TestWorkspaceResolvesOnlyExistingManuscriptsWithinRoot(t *testing.T) {
	root := t.TempDir()
	filePath := writeFile(t, root, "scenes/first.ktr")
	otherPath := writeFile(t, t.TempDir(), "outside.ktr")
	w, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	want := Script{Path: filepath.Join(w.Root(), "scenes", "first.ktr"), Relative: "scenes/first.ktr"}
	for _, path := range []string{filePath, want.Relative} {
		got, err := w.Script(path)
		if err != nil || got != want || !w.Contains(path) {
			t.Fatalf("resolve %q = %+v, error = %v, want %+v", path, got, err, want)
		}
	}
	for _, path := range []string{"", "scenes", "missing.ktr", otherPath, "../outside.ktr"} {
		if _, err := w.Script(path); err == nil || w.Contains(path) {
			t.Fatalf("accepted invalid script path %q", path)
		}
	}
	if _, err := Open(filePath); err == nil {
		t.Fatal("opened a file as a project folder")
	}
	if _, err := Open(""); err == nil {
		t.Fatal("opened the working directory with an empty folder path")
	}
}

func TestWorkspaceSymlinksCannotExposeExternalManuscripts(t *testing.T) {
	root := t.TempDir()
	filePath := writeFile(t, root, "chapter.ktr")
	outside := writeFile(t, t.TempDir(), "outside.ktr")
	link := filepath.Join(root, "link.ktr")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("creating symlinks is unavailable: %v", err)
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(root, "external")); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "project")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	w, err := Open(alias)
	if err != nil {
		t.Fatal(err)
	}
	files, err := w.Scripts()
	if err != nil || len(files) != 1 || files[0].Relative != "chapter.ktr" {
		t.Fatalf("workspace through symlink found %v, error = %v", files, err)
	}
	for _, path := range []string{link, "external/outside.ktr"} {
		if w.Contains(path) {
			t.Fatalf("accepted link outside the workspace %q", path)
		}
	}
	if !w.Contains(filePath) || !w.Contains(filepath.Join(alias, "chapter.ktr")) {
		t.Fatal("project folder symlink did not resolve to the physical workspace")
	}
}

func TestWorkspaceDetectsReplacedRoot(t *testing.T) {
	parent := t.TempDir()
	name := filepath.Join(parent, "project")
	writeFile(t, name, "chapter.ktr")
	w, err := Open(name)
	if err != nil {
		t.Fatal(err)
	}
	files, err := w.Scripts()
	if err != nil || len(files) != 1 {
		t.Fatalf("initial scripts = %v, error = %v", files, err)
	}
	if err := os.Rename(name, filepath.Join(parent, "moved")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, name, "chapter.ktr")
	if _, err := w.Scripts(); err == nil {
		t.Fatal("scanned a different directory substituted at the old project path")
	}
	if w.Contains("chapter.ktr") || len(w.ReadFileSymbols(files)) != 0 {
		t.Fatal("resolved files in the replacement directory")
	}
}

func writeFile(t *testing.T, root, relative string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(": dialogue\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
