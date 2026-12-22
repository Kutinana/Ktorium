package webexport

import (
	"encoding/json"
	"errors"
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
