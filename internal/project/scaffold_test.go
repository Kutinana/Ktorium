package project

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScaffoldBlankProject(t *testing.T) {
	parent := t.TempDir()
	res, err := Scaffold(t.Context(), ScaffoldOptions{
		ParentDir:      parent,
		Name:           "my-story",
		Template:       TemplateBlank,
		SourceLanguage: "zh-Hans",
	})
	if err != nil {
		t.Fatalf("Scaffold blank failed: %v", err)
	}
	wantRoot, _ := filepath.EvalSymlinks(filepath.Join(parent, "my-story"))
	if res.Workspace == nil || res.Workspace.Root() != wantRoot {
		t.Fatalf("workspace root = %v, want %q", res.Workspace, wantRoot)
	}
	wantEntry := filepath.Join(wantRoot, "my-story.ktr")
	if res.EntryScript != wantEntry {
		t.Fatalf("entry script = %q, want %q", res.EntryScript, wantEntry)
	}
	data, err := os.ReadFile(res.EntryScript)
	if err != nil {
		t.Fatalf("entry script missing: %v", err)
	}
	if string(data) != "@defaultLang: zh-Hans\n\n" {
		t.Fatalf("unexpected blank script content: %q", string(data))
	}

	// Empty SourceLanguage creates an empty starter script without hardcoded prose.
	resEmpty, err := Scaffold(t.Context(), ScaffoldOptions{
		ParentDir: parent,
		Name:      "empty-lang",
		Template:  TemplateBlank,
	})
	if err != nil {
		t.Fatalf("Scaffold blank without language failed: %v", err)
	}
	emptyData, err := os.ReadFile(resEmpty.EntryScript)
	if err != nil {
		t.Fatalf("entry script missing: %v", err)
	}
	if len(emptyData) != 0 {
		t.Fatalf("expected empty starter script, got %q", string(emptyData))
	}
}

func TestScaffoldVisualNovelStarterNonEnglish(t *testing.T) {
	parent := t.TempDir()
	res, err := Scaffold(t.Context(), ScaffoldOptions{
		ParentDir:      parent,
		Name:           "星明かり",
		Template:       TemplateVisualNovel,
		SourceLanguage: "ja",
	})
	if err != nil {
		t.Fatalf("Scaffold visual novel failed: %v", err)
	}
	root := res.Workspace.Root()
	headerPath := filepath.Join(root, "_project.ktr")
	headerData, err := os.ReadFile(headerPath)
	if err != nil {
		t.Fatalf("_project.ktr missing: %v", err)
	}
	wantHeader := "@entry: 星明かり.ktr\n@title: ja=\"星明かり\"\n@defaultLang: ja\n"
	if string(headerData) != wantHeader {
		t.Fatalf("_project.ktr = %q, want %q", string(headerData), wantHeader)
	}
	if strings.Contains(string(headerData), "en=") || strings.Contains(string(headerData), "Narrator") {
		t.Fatalf("_project.ktr leaked hardcoded English: %q", string(headerData))
	}

	entryData, err := os.ReadFile(res.EntryScript)
	if err != nil {
		t.Fatalf("entry script missing: %v", err)
	}
	if filepath.Base(res.EntryScript) != "星明かり.ktr" || len(entryData) != 0 {
		t.Fatalf("expected empty starter prose in %q, got %q", res.EntryScript, string(entryData))
	}
	for _, dir := range []string{"backgrounds", "portraits", "audio"} {
		info, err := os.Stat(filepath.Join(root, dir))
		if err != nil || !info.IsDir() {
			t.Fatalf("expected asset directory %q: info=%v err=%v", dir, info, err)
		}
	}
}

func TestScaffoldValidationAndNoOverwrite(t *testing.T) {
	parent := t.TempDir()

	// Invalid names
	for _, name := range []string{"", " ", ".hidden", "a/b", "CON", "NUL", "COM1", "trailing."} {
		if _, err := Scaffold(t.Context(), ScaffoldOptions{ParentDir: parent, Name: name, Template: TemplateBlank}); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("name %q: err = %v, want fs.ErrInvalid", name, err)
		}
	}
	// Invalid source languages
	for _, lang := range []string{"off", "bad lang", "123", "a", "zh--Hans"} {
		if _, err := Scaffold(t.Context(), ScaffoldOptions{ParentDir: parent, Name: "valid", Template: TemplateVisualNovel, SourceLanguage: lang}); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("source language %q: err = %v, want fs.ErrInvalid", lang, err)
		}
	}
	// Empty parent
	if _, err := Scaffold(t.Context(), ScaffoldOptions{ParentDir: "", Name: "valid", Template: TemplateBlank}); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("empty parent: err = %v, want fs.ErrInvalid", err)
	}
	// Unknown template
	if _, err := Scaffold(t.Context(), ScaffoldOptions{ParentDir: parent, Name: "valid", Template: TemplateKind("sample")}); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("unknown template: err = %v, want fs.ErrInvalid", err)
	}
	if _, err := os.Stat(filepath.Join(parent, "valid")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("failed validation created target dir: %v", err)
	}

	// Existing target directory must not be overwritten
	existing := filepath.Join(parent, "existing")
	if err := os.Mkdir(existing, 0755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(existing, "keep.txt")
	if err := os.WriteFile(sentinel, []byte("keep"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Scaffold(t.Context(), ScaffoldOptions{ParentDir: parent, Name: "existing", Template: TemplateVisualNovel, SourceLanguage: "ja"}); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("existing dir: err = %v, want fs.ErrExist", err)
	}
	if data, err := os.ReadFile(sentinel); err != nil || string(data) != "keep" {
		t.Fatalf("existing dir modified: %q, err=%v", string(data), err)
	}
}

func TestScaffoldRollbackOnFailure(t *testing.T) {
	parent := t.TempDir()

	// Context already canceled
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Scaffold(ctx, ScaffoldOptions{ParentDir: parent, Name: "canceled", Template: TemplateVisualNovel}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: err = %v, want context.Canceled", err)
	}
	if _, err := os.Stat(filepath.Join(parent, "canceled")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("canceled left directory behind: %v", err)
	}

	// Mid-way failure: asset directory collides with the already-written entry script,
	// failing after _project.ktr, rollback-test.ktr, and backgrounds/ were created.
	if _, err := Scaffold(t.Context(), ScaffoldOptions{
		ParentDir:      parent,
		Name:           "rollback-test",
		Template:       TemplateVisualNovel,
		SourceLanguage: "ja",
		AssetDirs:      []string{"backgrounds", "rollback-test.ktr"},
	}); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("expected fs.ErrExist on mid-way collision, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(parent, "rollback-test")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("mid-way failure left partial project behind: %v", err)
	}
}
