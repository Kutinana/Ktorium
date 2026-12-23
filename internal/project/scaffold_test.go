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
		ParentDir: parent,
		Name:      "my-story",
		Template:  TemplateBlank,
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
	if !strings.Contains(string(data), "my-story") {
		t.Fatalf("unexpected blank script content: %q", string(data))
	}
}

func TestScaffoldVisualNovelStarter(t *testing.T) {
	parent := t.TempDir()
	res, err := Scaffold(t.Context(), ScaffoldOptions{
		ParentDir: parent,
		Name:      "Starlight",
		Template:  TemplateVisualNovel,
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
	if !strings.Contains(string(headerData), "@entry: Starlight.ktr") || !strings.Contains(string(headerData), "@defaultLang:") {
		t.Fatalf("unexpected _project.ktr content: %q", string(headerData))
	}
	entryData, err := os.ReadFile(res.EntryScript)
	if err != nil {
		t.Fatalf("entry script missing: %v", err)
	}
	if filepath.Base(res.EntryScript) != "Starlight.ktr" || len(entryData) == 0 {
		t.Fatalf("unexpected entry script: %q (%d bytes)", res.EntryScript, len(entryData))
	}
	for _, dir := range []string{"backgrounds", "portraits", "audio"} {
		info, err := os.Stat(filepath.Join(root, dir))
		if err != nil || !info.IsDir() {
			t.Fatalf("expected asset directory %q: info=%v err=%v", dir, info, err)
		}
	}
}

func TestScaffoldCopyBundledSampleFileAndDirectory(t *testing.T) {
	// Single-file sample
	srcDir := t.TempDir()
	singleSample := writeFile(t, srcDir, "lab.ktr")
	if err := os.WriteFile(singleSample, []byte(": hello lab\n"), 0644); err != nil {
		t.Fatal(err)
	}
	parent := t.TempDir()
	res, err := Scaffold(t.Context(), ScaffoldOptions{
		ParentDir:  parent,
		Name:       "LabCopy",
		Template:   TemplateSample,
		SamplePath: singleSample,
	})
	if err != nil {
		t.Fatalf("Scaffold single sample failed: %v", err)
	}
	if filepath.Base(res.EntryScript) != "lab.ktr" {
		t.Fatalf("single sample entry = %q, want lab.ktr", res.EntryScript)
	}
	copied, err := os.ReadFile(res.EntryScript)
	if err != nil || string(copied) != ": hello lab\n" {
		t.Fatalf("single sample content = %q, err=%v", string(copied), err)
	}

	// Multi-file directory sample
	multiDir := filepath.Join(srcDir, "phosphorescence")
	if err := os.MkdirAll(filepath.Join(multiDir, "backgrounds"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(multiDir, "phosphorescence.ktr"), []byte(": sea\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(multiDir, "backgrounds", "cliff.png"), []byte("pngdata"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(multiDir, ".hidden"), []byte("skip"), 0644); err != nil {
		t.Fatal(err)
	}

	res2, err := Scaffold(t.Context(), ScaffoldOptions{
		ParentDir:  parent,
		Name:       "PhosCopy",
		Template:   TemplateSample,
		SamplePath: multiDir,
	})
	if err != nil {
		t.Fatalf("Scaffold directory sample failed: %v", err)
	}
	if filepath.Base(res2.EntryScript) != "phosphorescence.ktr" {
		t.Fatalf("directory sample entry = %q, want phosphorescence.ktr", res2.EntryScript)
	}
	if data, err := os.ReadFile(filepath.Join(res2.Workspace.Root(), "backgrounds", "cliff.png")); err != nil || string(data) != "pngdata" {
		t.Fatalf("copied asset mismatch: %q, err=%v", string(data), err)
	}
	if _, err := os.Stat(filepath.Join(res2.Workspace.Root(), ".hidden")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("hidden file should not be copied: %v", err)
	}
	// Modifying the copy must not modify the original sample.
	if err := os.WriteFile(res2.EntryScript, []byte(": modified\n"), 0644); err != nil {
		t.Fatal(err)
	}
	orig, err := os.ReadFile(filepath.Join(multiDir, "phosphorescence.ktr"))
	if err != nil || string(orig) != ": sea\n" {
		t.Fatalf("original sample was modified: %q, err=%v", string(orig), err)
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
	// Empty parent
	if _, err := Scaffold(t.Context(), ScaffoldOptions{ParentDir: "", Name: "valid", Template: TemplateBlank}); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("empty parent: err = %v, want fs.ErrInvalid", err)
	}
	// Missing sample
	if _, err := Scaffold(t.Context(), ScaffoldOptions{ParentDir: parent, Name: "valid", Template: TemplateSample, SamplePath: filepath.Join(parent, "missing.ktr")}); err == nil {
		t.Error("expected error for missing sample")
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
	if _, err := Scaffold(t.Context(), ScaffoldOptions{ParentDir: parent, Name: "existing", Template: TemplateVisualNovel}); !errors.Is(err, fs.ErrExist) {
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

	// Mid-way failure: sample directory containing a file with a Windows-reserved name
	// so copy fails after creating earlier files/dirs, triggering rollback.
	badSample := filepath.Join(t.TempDir(), "bad")
	if err := os.MkdirAll(filepath.Join(badSample, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badSample, "a.ktr"), []byte(": ok\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badSample, "sub", "CON.txt"), []byte("bad"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Scaffold(t.Context(), ScaffoldOptions{
		ParentDir:  parent,
		Name:       "rollback-test",
		Template:   TemplateSample,
		SamplePath: badSample,
	}); err == nil {
		t.Fatal("expected failure on reserved filename in sample")
	}
	if _, err := os.Stat(filepath.Join(parent, "rollback-test")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("mid-way failure left partial project behind: %v", err)
	}
}
