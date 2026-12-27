package webexport

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ktorium/internal/preview"
	"ktorium/internal/project"
)

func TestPlayerRevisionAcceptsWindowsLineEndings(t *testing.T) {
	const revision = "0123456789abcdef0123456789abcdef01234567"
	for _, lineEnd := range []string{"\n", "\r\n"} {
		got, err := playerRevision([]byte(revision + lineEnd + "checksum entries" + lineEnd))
		if err != nil || got != revision {
			t.Fatalf("revision using %q = %q (%v)", lineEnd, got, err)
		}
	}
	if _, err := playerRevision([]byte(strings.Repeat("z", 40) + "\r\n")); err == nil {
		t.Fatal("non-hex provenance was accepted")
	}
}

func TestManifestKeepsUnlabeledOriginalSeparateFromNamedLanguages(t *testing.T) {
	var analysis preview.ExportAnalysis
	if err := json.Unmarshal([]byte(`{"defaultLocale":null,"locales":["en"]}`), &analysis); err != nil {
		t.Fatal(err)
	}
	m, err := exportManifest(Options{Analysis: analysis}, "story")
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.Locales, []string{"en"}) || !strings.Contains(string(wire), `"defaultLocale":null`) {
		t.Fatalf("unlabeled original changed on export: %s", wire)
	}
}

func TestSingleFileExportIncludesOnlyResolvedAssets(t *testing.T) {
	root, output := t.TempDir(), t.TempDir()
	write := func(name, content string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("audio/a.ogg", "ogg data")
	write("audio/a.m4a", "m4a data")
	write("effects/voice/b.ogg", "ogg")
	write("portraits/actor.webp", "webp data")
	write("portraits/actor/smile.webp", "alternate expression")
	write("portraits/unused.webp", "unused")
	write("ktory.export.css", `body { background-image: url("portraits/actor.webp") }`)
	wasm, err := os.ReadFile("../../cmd/ktorium/ktory_core.wasm")
	if err != nil {
		t.Fatal(err)
	}
	transport, err := preview.OpenWASM(t.Context(), wasm, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer transport.Close()
	source := `@defaultLang: zh-Hans
@speaker a: zh-Hans="示例"
  .portrait(actor)
#.playBgm(a)
a: 你好。 .expression(smile)
: Voice. .voice(b.ogg)
: Missing. .bg(missing)
`
	if err := transport.Send(preview.Request{Mode: preview.WebExportMode, Text: source}); err != nil {
		t.Fatal(err)
	}
	response := <-transport.Replies()
	if response.Err != nil || response.Reply.Export == nil {
		t.Fatalf("export analysis: %+v %+v", response.Err, response.Reply.Diagnostics)
	}
	options := Options{Title: "Story", Root: root, Parent: output, Source: source,
		Analysis: *response.Reply.Export, Folders: map[string][]string{
			"music": {"audio"}, "voice": {filepath.Join("effects", "voice")}, "portrait": {"portraits"},
		}}
	result, err := Write(t.Context(), options)
	if err != nil {
		t.Fatal(err)
	}

	readManifest := func(path string) manifest {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(path, "manifest.json"))
		if err != nil {
			t.Fatal(err)
		}
		var result manifest
		if err := json.Unmarshal(data, &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	actual := readManifest(result.Path)
	wantFiles := []string{"audio/a.m4a", "audio/a.ogg", "effects/voice/b.ogg", "portraits/actor.webp", "portraits/actor/smile.webp"}
	if !slices.Equal(actual.AssetIndex, wantFiles) || !actual.CustomCSS || len(actual.CoreRevision) != 40 {
		t.Fatalf("unexpected manifest: %+v", actual)
	}
	if !slices.Equal(actual.AssetMap["music"]["a"], []string{"audio/a.ogg", "audio/a.m4a"}) {
		t.Fatalf("wrong audio precedence: %+v", actual.AssetMap)
	}
	if !slices.Equal(actual.AssetMap["voice"]["b.ogg"], []string{"effects/voice/b.ogg"}) ||
		!slices.Equal(actual.AssetMap["portrait"]["actor/smile"], []string{"portraits/actor/smile.webp"}) {
		t.Fatalf("nested references did not use portable paths: %+v", actual.AssetMap)
	}
	for _, code := range []string{"asset.missing", "audio.ogg-only"} {
		if !slices.ContainsFunc(result.Warnings, func(d Diagnostic) bool { return d.Code == code && d.Line > 0 }) {
			t.Fatalf("missing located %s warning: %+v", code, result.Warnings)
		}
	}
	if _, err := os.Stat(filepath.Join(result.Path, "assets/portraits/unused.webp")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("unused asset exported: %v", err)
	}
	options.Title = "Updated title"
	second, err := Write(t.Context(), options)
	if err != nil {
		t.Fatal(err)
	}
	if readManifest(second.Path).ProjectID != actual.ProjectID {
		t.Fatal("regenerating the same project changed its save identity")
	}

	server := BrowserPreview{address: "127.0.0.1:7654"}
	server.current.Store(&location{path: result.Path, prefix: "/preview/"})
	r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7654/preview/runtime/ktory_wasm.wasm", nil)
	w := httptest.NewRecorder()
	server.serve(w, r)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/wasm" || !strings.HasPrefix(w.Body.String(), "\x00asm") {
		t.Fatalf("preview WASM returned %d (%s)", w.Code, w.Header().Get("Content-Type"))
	}
	server.Clear()
	w = httptest.NewRecorder()
	server.serve(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("dismissed preview returned %d", w.Code)
	}
}

func TestExportPreflightRejectsCrossFileAndUnknownConditions(t *testing.T) {
	wasm, err := os.ReadFile("../../cmd/ktorium/ktory_core.wasm")
	if err != nil {
		t.Fatal(err)
	}
	transport, err := preview.OpenWASM(t.Context(), wasm, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer transport.Close()
	tests := []preview.Request{
		{Text: "=> Chapter\n: Return here.", Project: true,
			ExternalSections: []project.ExternalSection{{Name: "Chapter", Path: "other.ktr", Line: 3}}},
		{Text: "#if metAlice\n  : Hello."},
		{Text: "other: Hello.", Project: true,
			SharedSpeakers: []project.SharedSpeakerSource{{Source: "@speaker other: en=\"Other\"", Path: "other.ktr", Line: 1}}},
	}
	for _, request := range tests {
		request.Mode = preview.WebExportMode
		if err := transport.Send(request); err != nil {
			t.Fatal(err)
		}
		reply := <-transport.Replies()
		if reply.Err != nil || reply.Reply.OK || len(reply.Reply.Diagnostics) == 0 || reply.Reply.Diagnostics[0].Line != 1 {
			t.Fatalf("preflight accepted %q or missed its line: %+v %v", request.Text, reply.Reply, reply.Err)
		}
	}
}

func TestWriteCreateZipPackagesRootEntriesAndAvoidsCollisions(t *testing.T) {
	root, parent := t.TempDir(), t.TempDir()
	cover := filepath.Join(root, "cover.png")
	if err := os.WriteFile(cover, []byte("png cover bytes"), 0644); err != nil {
		t.Fatal(err)
	}
	opts := Options{
		Title:     "Story",
		Root:      root,
		Parent:    parent,
		Source:    ": Hello from zip.",
		Cover:     cover,
		CreateZip: true,
	}

	result, err := Write(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if result.ZipPath != result.Path+".zip" || result.ZipBytes <= 0 {
		t.Fatalf("expected sibling zip archive, got %+v", result)
	}
	info, err := os.Stat(result.ZipPath)
	if err != nil || info.Size() != result.ZipBytes {
		t.Fatalf("zip stat mismatch: info=%v err=%v result=%+v", info, err, result)
	}

	reader, err := zip.OpenReader(result.ZipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	entries := map[string][]byte{}
	for _, f := range reader.File {
		if strings.Contains(f.Name, `\`) || strings.HasPrefix(f.Name, "/") || strings.HasPrefix(f.Name, filepath.Base(result.Path)+"/") {
			t.Fatalf("unexpected zip entry name %q", f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		entries[f.Name] = data
	}
	for _, want := range []string{"index.html", "manifest.json", "story/main.ktr", "runtime/player.css", "runtime/ktory_wasm.wasm", "assets/cover.png"} {
		if _, ok := entries[want]; !ok {
			t.Fatalf("missing expected root entry %q in zip", want)
		}
	}
	diskIndex, err := os.ReadFile(filepath.Join(result.Path, "index.html"))
	if err != nil || string(diskIndex) != string(entries["index.html"]) {
		t.Fatalf("zip index.html did not match disk copy: err=%v", err)
	}

	// Skipping ZIP creation leaves no .zip file and empty ZipPath/ZipBytes.
	noZipParent := t.TempDir()
	noZipOpts := opts
	noZipOpts.Parent = noZipParent
	noZipOpts.CreateZip = false
	noZip, err := Write(t.Context(), noZipOpts)
	if err != nil {
		t.Fatal(err)
	}
	if noZip.ZipPath != "" || noZip.ZipBytes != 0 {
		t.Fatalf("CreateZip=false still reported zip output: %+v", noZip)
	}
	if _, err := os.Stat(noZip.Path + ".zip"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("CreateZip=false created a zip file: %v", err)
	}

	// Existing sibling .zip prevents overwriting when CreateZip is enabled.
	collisionParent := t.TempDir()
	existingZip := filepath.Join(collisionParent, "Story-H5.zip")
	if err := os.WriteFile(existingZip, []byte("keep me"), 0644); err != nil {
		t.Fatal(err)
	}
	if preview, err := Destination(collisionParent, "Story", true); err != nil || filepath.Base(preview) != "Story-H5-2" {
		t.Fatalf("Destination(..., true) collided with existing zip: %q (%v)", preview, err)
	}
	if preview, err := Destination(collisionParent, "Story", false); err != nil || filepath.Base(preview) != "Story-H5" {
		t.Fatalf("Destination(..., false) skipped available folder: %q (%v)", preview, err)
	}
	collisionOpts := opts
	collisionOpts.Parent = collisionParent
	collisionResult, err := Write(t.Context(), collisionOpts)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(collisionResult.Path) != "Story-H5-2" || filepath.Base(collisionResult.ZipPath) != "Story-H5-2.zip" {
		t.Fatalf("Write did not avoid existing zip collision: %+v", collisionResult)
	}
	preserved, err := os.ReadFile(existingZip)
	if err != nil || string(preserved) != "keep me" {
		t.Fatalf("existing zip was overwritten: %q (%v)", preserved, err)
	}
}

func TestWriteCreateZipCleansUpOnCancel(t *testing.T) {
	parent := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	opts := Options{
		Title:     "CancelMe",
		Parent:    parent,
		Source:    ": Cancel during build.",
		CreateZip: true,
		Progress:  func(int, int64) { cancel() },
	}
	if _, err := Write(ctx, opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 0 {
		t.Fatalf("canceled export left partial files: %+v (%v)", entries, err)
	}

	// Also verify writeZip cancels cleanly when context is already canceled during ZIP phase.
	dir := filepath.Join(parent, "partial-H5")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html></html>"), 0644); err != nil {
		t.Fatal(err)
	}
	zipFile, err := os.OpenFile(dir+".zip", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		t.Fatal(err)
	}
	canceledCtx, cancelNow := context.WithCancel(t.Context())
	cancelNow()
	if _, err := writeZip(canceledCtx, dir, zipFile); !errors.Is(err, context.Canceled) {
		t.Fatalf("writeZip with canceled context returned %v", err)
	}
}

func TestManifestLegacyChineseIsNotAPlayerOption(t *testing.T) {
	analysis := preview.ExportAnalysis{DefaultLocale: new("zh"), Locales: []string{"zh", "zh-Hant", "en"}}
	m, err := exportManifest(Options{Analysis: analysis}, "story")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.Locales, []string{"zh-Hant", "en"}) || m.DefaultLocale == nil || *m.DefaultLocale != "zh" || analysis.Locales[0] != "zh" {
		t.Fatalf("player choices %v, original %v, default %v", m.Locales, analysis.Locales, m.DefaultLocale)
	}
	analysis.Locales = nil
	m, err = exportManifest(Options{Analysis: analysis}, "story")
	if err != nil || m.Locales == nil || len(m.Locales) != 0 {
		t.Fatalf("legacy-only menus should have an empty array, got %#v, %v", m.Locales, err)
	}
}
