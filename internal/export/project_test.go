package webexport

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ktorium/internal/preview"
)

func projectFixture() map[string]string {
	return map[string]string{
		"_project.ktr":        "@entry: main.ktr\n@title: en=\"Bundle\"\n@defaultLang: en\n@speaker actor: en=\"Shared\"\n  .portrait(actor)",
		"main.ktr":            ": Opening.\n=> chapters/shop.ktr#market\n: Returned.",
		"chapters/shop.ktr":   "=== market ===\n  actor: Market.\n  -> return",
		"unused/unlinked.ktr": ": This file is outside the reachable story.",
	}
}

func TestWriteCopiesProjectSourcesAtOriginalPaths(t *testing.T) {
	files := projectFixture()
	analysis := preview.ExportAnalysis{
		Files: []string{"main.ktr", "chapters/shop.ktr", "_project.ktr"}, EntryPath: "main.ktr",
		EntryBlock: "opening", Titles: map[string]string{"en": "Bundle"}, DefaultLocale: new("en"),
	}
	result, err := Write(t.Context(), Options{
		Title: "Packing", Parent: t.TempDir(), Source: files["main.ktr"], ProjectFiles: files, Analysis: analysis,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range analysis.Files {
		got, err := os.ReadFile(filepath.Join(result.Path, "story", filepath.FromSlash(file)))
		if err != nil || string(got) != files[file] {
			t.Fatalf("source %q: %q (%v)", file, got, err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(result.Path, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if m.Entry != "story/main.ktr" || m.EntryBlock != "opening" || m.Titles["en"] != "Bundle" ||
		m.DefaultLocale == nil || *m.DefaultLocale != "en" || !slices.Equal(m.Files, analysis.Files) {
		t.Fatalf("unexpected project manifest: %+v", m)
	}
	if _, err := os.Stat(filepath.Join(result.Path, "story", "unused")); !os.IsNotExist(err) {
		t.Fatalf("unreferenced source was exported: %v", err)
	}
}

func TestProjectCorePreviewAndExport(t *testing.T) {
	destination := os.Getenv("KTORIUM_PROJECT_TEST_EXPORT")
	if destination == "" {
		destination = t.TempDir()
	}
	cut := projectFixture()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	wasm, err := os.ReadFile("../../cmd/ktorium/ktory_core.wasm")
	if err != nil {
		t.Fatal(err)
	}
	core, err := preview.OpenWASM(ctx, wasm, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	send := func(request preview.Request) preview.Reply {
		t.Helper()
		request.Text, request.EntryPath, request.ProjectFiles = cut["main.ktr"], "main.ktr", cut
		if err := core.Send(request); err != nil {
			t.Fatal(err)
		}
		reply := <-core.Replies()
		if reply.Err != nil || !reply.Reply.OK {
			t.Fatalf("project request %s: %+v, %+v", request.Mode, reply.Err, reply.Reply)
		}
		return reply.Reply
	}
	reply := send(preview.Request{TargetLine: 1, ExtraSteps: 1})
	current := reply.Items[reply.CurrentIndex]
	if current.FilePath != "chapters/shop.ktr" || current.LineNumber != 2 || current.Text != "Market." {
		t.Fatalf("cross-file preview: %+v", current)
	}
	reply = send(preview.Request{TargetLine: 1, ExtraSteps: 2})
	current = reply.Items[reply.CurrentIndex]
	if current.FilePath != "main.ktr" || current.LineNumber != 3 || current.Text != "Returned." {
		t.Fatalf("cross-file return: %+v", current)
	}
	diagnostics := send(preview.Request{Mode: preview.AnalyzeMode})
	if len(diagnostics.ProjectDefinitions) != 1 || diagnostics.ProjectDefinitions[0].FilePath != "chapters/shop.ktr" {
		t.Fatalf("cross-file navigation: %+v", diagnostics.ProjectDefinitions)
	}
	analysis := send(preview.Request{Mode: preview.WebExportMode, ProjectEntry: true}).Export
	if analysis == nil || !slices.Equal(analysis.Files, []string{"main.ktr", "chapters/shop.ktr", "_project.ktr"}) {
		t.Fatalf("cross-file analysis: %+v", analysis)
	}
	if !slices.ContainsFunc(analysis.Tags, func(tag preview.Event) bool {
		return tag.FilePath == "_project.ktr" && tag.Name == "portrait"
	}) {
		t.Fatalf("project defaults missing from asset scan: %+v", analysis.Tags)
	}
	result, err := Write(ctx, Options{Title: "Project", Parent: destination,
		Source: cut["main.ktr"], Analysis: *analysis, ProjectFiles: cut})
	if err != nil {
		t.Fatal(err)
	}
	t.Log(result.Path)

	cut["main.ktr"] = "-> ./chapters/shop.ktr"
	cut["chapters/shop.ktr"] = ": First chapter beat.\n: Second chapter beat."
	reply = send(preview.Request{TargetLine: 1})
	current = reply.Items[reply.CurrentIndex]
	if current.FilePath != "chapters/shop.ktr" || current.Text != "First chapter beat." {
		t.Fatalf("opening transfer skipped the target's first beat: %+v", current)
	}
}
