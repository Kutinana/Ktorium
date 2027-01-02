//go:build ktory_d26

package preview

import (
	"reflect"
	"testing"
)

func TestWASMParameterizedValues(t *testing.T) {
	worker, err := OpenWASM(t.Context(), loadTestWASM(t), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer worker.Close()
	send := func(req Request) Reply {
		t.Helper()
		if err := worker.Send(req); err != nil {
			t.Fatal(err)
		}
		result := <-worker.Replies()
		if result.Err != nil || !result.Reply.OK {
			t.Fatalf("Core WASM: %v, %+v", result.Err, result.Reply)
		}
		return result.Reply
	}
	const source = `#.cue(point(2,3), animation=fade(from=0.5, to=1), label="fade()")`
	reply := send(Request{ID: 1, Text: source, TargetLine: 1})
	analysis := send(Request{ID: 2, Text: source, Mode: WebExportMode})
	if reply.Stage == nil || len(reply.Stage.Events) != 1 || analysis.Export == nil || len(analysis.Export.Tags) != 1 {
		t.Fatalf("preview or export tags missing: %+v, %+v", reply.Stage, analysis.Export)
	}
	for _, tag := range []Event{reply.Stage.Events[0], analysis.Export.Tags[0]} {
		pos := []any{map[string]any{"name": "point", "positionalArgs": []any{2.0, 3.0}, "namedArgs": map[string]any{}}}
		named := map[string]any{"animation": map[string]any{"name": "fade", "positionalArgs": []any{}, "namedArgs": map[string]any{"from": 0.5, "to": 1.0}}, "label": "fade()"}
		if !reflect.DeepEqual(pos, tag.Positional) || !reflect.DeepEqual(named, tag.Named) {
			t.Fatalf("incorrect D26 payload: %+v", tag)
		}
	}
}
