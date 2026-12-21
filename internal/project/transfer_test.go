package project

import (
	"archive/zip"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestImportRollbackAndRetry(t *testing.T) {
	dir := t.TempDir()
	src := writeFile(t, dir, "input.png")
	plan := ImportPlan{NewFolder: filepath.Join(dir, "故事"), Manuscript: "故事.ktr", Text: ": 开场",
		Files: []Copy{{src, filepath.Join("portraits", "a", "happy.png")}, {src, filepath.Join("portraits", "a", "happy.png")}}}
	if _, err := plan.Import(t.Context()); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("duplicate: %v", err)
	}
	if _, err := os.Stat(plan.NewFolder); !os.IsNotExist(err) {
		t.Fatalf("left partially created project: %v", err)
	}
	plan.Files = plan.Files[:1]
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := plan.Import(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	w, err := plan.Import(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(w.Root(), plan.Manuscript)); err != nil || string(data) != plan.Text {
		t.Fatal(string(data), err)
	}
	if _, err := plan.Import(t.Context()); !errors.Is(err, fs.ErrExist) {
		t.Errorf("reused existing folder: %v", err)
	}
	target := filepath.Join(w.Root(), plan.Files[0].Destination)
	if err := os.WriteFile(target, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	plan.Workspace = w
	plan.Files = append([]Copy{{src, filepath.Join("portraits", "b", "extra.png")}}, plan.Files...)
	if _, err := plan.Import(t.Context()); !errors.Is(err, fs.ErrExist) {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "original" {
		t.Fatalf("overwrote existing file: %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(w.Root(), "portraits", "b")); !os.IsNotExist(err) {
		t.Fatal("partial batch left behind")
	}
}

func TestImportBoundaries(t *testing.T) {
	for _, s := range []string{"", ".hidden", "..", "new/evil", "a\\b", "CON", "nul.jpg", " COM1", "com3.txt", "x.", " x", "line\nbreak", "drive:letter"} {
		if ValidName(s) {
			t.Errorf("accepted %q", s)
		}
	}
	w, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	src := writeFile(t, outside, "source.jpg")
	invalid := func(source, target string) {
		t.Helper()
		p := ImportPlan{Workspace: w, Files: []Copy{{source, target}}}
		if _, err := p.Import(t.Context()); err == nil {
			t.Errorf("imported %q -> %q", source, target)
		}
	}
	for _, path := range []string{"../escaped.png", ".git/hidden.jpg", "dir/../escape.jpg", filepath.Join(outside, "escaped.jpg")} {
		invalid(src, filepath.FromSlash(path))
	}
	if err = os.Symlink(outside, filepath.Join(w.Root(), "portraits")); err != nil {
		t.Skip(err)
	}
	invalid(src, filepath.Join("portraits", "escaped.jpg"))
	link := filepath.Join(w.Root(), "link.jpg")
	if err = os.Symlink(src, link); err != nil {
		t.Fatal(err)
	}
	invalid(link, "copy.jpg")
	if _, err = os.Stat(filepath.Join(outside, "escaped.jpg")); !os.IsNotExist(err) {
		t.Fatal("wrote outside workspace")
	}
}

func TestExportZipVisibleFilesOnly(t *testing.T) {
	w, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := w.Root()
	active := writeFile(t, root, "act1/序.ktr")
	for _, name := range []string{"ktory.tags.json", "act2.ktr", ".git/config", ".DS_Store", "act1/.cache/hidden", "bgm/main.ogg"} {
		writeFile(t, root, name)
	}
	if err := os.Mkdir(filepath.Join(root, "empty"), 0700); err != nil {
		t.Fatal(err)
	}
	outside := writeFile(t, t.TempDir(), "secret.ktr")
	_ = os.Symlink(outside, filepath.Join(root, "private.ktr"))
	path := writeFile(t, root, "story.zip")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := w.ExportZip(ctx, path, active, "edit"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, invalid := range []string{outside, filepath.Join(root, "absent.ktr")} {
		if err := w.ExportZip(t.Context(), path, invalid, "edit"); err == nil {
			t.Fatal("exported without the active script", invalid)
		}
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != ": dialogue\n" {
		t.Fatalf("previous output changed: %s, %v", data, err)
	}
	if err := w.ExportZip(t.Context(), path, active, ": modified"); err != nil {
		t.Fatal(err)
	}
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var names []string
	for _, f := range r.File {
		names = append(names, f.Name)
	}
	if !slices.Equal(names, []string{"act1/", "act1/序.ktr", "act2.ktr", "bgm/", "bgm/main.ogg", "empty/", "ktory.tags.json"}) {
		t.Fatal(names)
	}
	if b, err := fs.ReadFile(r, "act1/序.ktr"); err != nil || string(b) != ": modified" {
		t.Fatal(string(b), err)
	}
	if b, err := os.ReadFile(active); err != nil || string(b) != ": dialogue\n" {
		t.Fatal(string(b), err)
	}
	if matches, _ := filepath.Glob(filepath.Join(root, ".ktorium-*.zip")); len(matches) != 0 {
		t.Fatal(matches)
	}
}
