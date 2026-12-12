package webexport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ktorium/internal/preview"
)

func TestPlanMatchesBundleWithoutWriting(t *testing.T) {
	root, parent := t.TempDir(), t.TempDir()
	stored := func(path, contents string) {
		t.Helper()
		filename := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(filename), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filename, []byte(contents), 0644); err != nil {
			t.Fatal(err)
		}
	}
	stored("audio/voice.ogg", "sound")
	stored("backgrounds/cover.webp", "cover")
	stored("ktory.export.css", `#cover { background-image: url("backgrounds/cover.webp") }`)
	opts := Options{Title: "Story", Source: ": Hello.", Root: root, Parent: parent, Cover: filepath.Join(root, "backgrounds/cover.webp"),
		Folders: map[string][]string{"voice": {"audio"}, "background": {"backgrounds"}},
		Analysis: preview.ExportAnalysis{UsesMusicClock: true, Tags: []preview.Event{
			{Name: "voice", LineNumber: 4, FilePath: "chapters/one.ktr", Positional: []any{"voice"}},
			{Name: "bg", LineNumber: 6, FilePath: "chapters/one.ktr", Positional: []any{"missing"}},
		}},
	}
	plan, err := Plan(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.HasCustomCSS || plan.AssetCount != 2 {
		t.Fatalf("wrong plan: %+v", plan)
	}
	if _, err := os.Stat(filepath.Join(root, "ktory.export.json")); !os.IsNotExist(err) {
		t.Fatalf("plan wrote project identity: %v", err)
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 0 {
		t.Fatalf("plan modified destination: %+v %v", entries, err)
	}
	if !slices.ContainsFunc(plan.Warnings, func(w Diagnostic) bool {
		return w.Code == "audio.ogg-only" && w.File == "chapters/one.ktr" && w.Line == 4 && w.Params.ID == "voice"
	}) {
		t.Fatalf("missing structured warning: %+v", plan.Warnings)
	}
	result, err := Write(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if result.Files != plan.Files || result.Bytes-plan.EstimatedBytes > 16 || plan.EstimatedBytes-result.Bytes > 16 ||
		!slices.Equal(result.Warnings, plan.Warnings) {
		t.Fatalf("plan %+v does not describe result %+v", plan, result)
	}
	data, err := os.ReadFile(filepath.Join(result.Path, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var exported manifest
	if err := json.Unmarshal(data, &exported); err != nil || exported.CoverImage != "assets/backgrounds/cover.webp" {
		t.Fatalf("an absolute path to a project cover was not reused: %+v (%v)", exported, err)
	}
	preview, err := Destination(parent, opts.Title)
	if err != nil || filepath.Base(preview) != "Story-H5-2" {
		t.Fatalf("previewed destination %q (%v)", preview, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	opts.Progress = func(int, int64) { cancel() }
	if _, err := Write(ctx, opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("export did not cancel: %v", err)
	}
	if _, err := os.Stat(preview); !os.IsNotExist(err) {
		t.Fatalf("cancel left partial output: %v", err)
	}
}

func TestPlanAndExportExternalCoverWithoutProject(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "A cover.JPG")
	contents := []byte("cover bytes")
	if err := os.WriteFile(outside, contents, 0644); err != nil {
		t.Fatal(err)
	}
	opts := Options{Title: "Unsaved", Source: ": Hello.", Parent: t.TempDir(), Cover: outside}
	plan, err := Plan(t.Context(), opts)
	if err != nil || plan.AssetCount != 1 {
		t.Fatalf("external cover omitted from estimate: %+v %v", plan, err)
	}
	result, err := Write(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if result.Files != plan.Files {
		t.Fatalf("planned %d files, wrote %d", plan.Files, result.Files)
	}
	data, err := os.ReadFile(filepath.Join(result.Path, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var exported manifest
	if err := json.Unmarshal(data, &exported); err != nil || exported.CoverImage != "cover.jpg" || strings.Contains(string(data), outside) {
		t.Fatalf("manifest did not use a portable cover path: %+v, %v", exported, err)
	}
	data, err = os.ReadFile(filepath.Join(result.Path, exported.CoverImage))
	if err != nil || !bytes.Equal(data, contents) {
		t.Fatalf("exported cover differs from selection: %v", err)
	}
}
