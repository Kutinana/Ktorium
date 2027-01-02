package webexport

import (
	"os"
	"path/filepath"
	"testing"

	"ktorium/internal/preview"
	"ktorium/internal/stage"
)

// Run the embedded preview WASM, including import analysis. One character
// uses its declaration, the other has an explicit entry-only asset.
func TestStageD26PreviewAndExport(t *testing.T) {
	const story = `@defaultLang: en
@speaker a: en="A"
  .portrait(phos, left).expression(phos)
@speaker b: en="B"
#.portraitEnter(a, animation=fade(from=0.2, seconds=0.4)).portraitEnter(b, id=hakumei, side=right, animation=slide(from=right))
a: Hello. .expression(hakumei)
: A pause.
b: Hello. .expression(phos,a).expression(hakumei,b).portraitMotion(nod, a)
#.portraitExit(b, animation=jump(to=bottom, height=0.06))
a: See you.
#.portraitExit(animation=instant)
: The end.`
	wasm, err := os.ReadFile("../../cmd/ktorium/ktory_core.wasm")
	if err != nil {
		t.Fatal(err)
	}
	worker, err := preview.OpenWASM(t.Context(), wasm, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer worker.Close()
	send := func(req preview.Request) preview.Reply {
		t.Helper()
		req.Text = story
		if err := worker.Send(req); err != nil {
			t.Fatal(err)
		}
		r := <-worker.Replies()
		if r.Err != nil || !r.Reply.OK {
			t.Fatalf("preview: %v %+v", r.Err, r.Reply.Error)
		}
		return r.Reply
	}
	for i, tc := range []struct {
		line                 int
		speaker, left, right string
	}{
		{6, "a", "phos", "hakumei"}, {7, "", "phos", "hakumei"}, {8, "b", "phos", "hakumei"}, {10, "a", "phos", ""}, {12, "", "", ""},
	} {
		r := send(preview.Request{ID: uint64(i + 1), TargetLine: tc.line})
		got := stage.Reduce(&r, r.CurrentIndex)
		if i < 4 {
			want := []string{"hakumei", "hakumei", "phos", "phos"}[i]
			if got.Portraits[0].DefaultExpression != "phos" || got.Portraits[0].Expression != want {
				t.Fatalf("line %d: %+v", tc.line, got.Portraits[0])
			}
		}
		if len(got.Issues) != 0 || got.ActiveSpeaker != tc.speaker || got.Portraits[0].ID != tc.left || got.Portraits[2].ID != tc.right {
			t.Fatalf("line %d: %+v", tc.line, got)
		}
	}
	analysis := send(preview.Request{ID: 6, Mode: preview.WebExportMode}).Export
	if analysis == nil {
		t.Fatal("no export analysis")
	}
	destination := os.Getenv("KTORIUM_PROJECT_TEST_EXPORT")
	if destination == "" {
		destination = t.TempDir()
	}
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "portraits"), 0700); err != nil {
		t.Fatal(err)
	}
	paths := []string{"phos.webp", "hakumei.webp"}
	for _, name := range paths {
		raw, err := os.ReadFile(filepath.Join("../../samples/phosphorescence/portraits", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "portraits", name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	result, err := Write(t.Context(), Options{Title: "D26", Source: story, Parent: destination, Root: root, Analysis: *analysis, Folders: map[string][]string{"portrait": {"portraits"}}})
	if err != nil || len(result.Warnings) != 0 {
		t.Fatalf("H5 export: %v, warnings %+v", err, result.Warnings)
	}
	for _, name := range paths {
		if _, err := os.Stat(filepath.Join(result.Path, "assets", "portraits", name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Log(result.Path)
}
