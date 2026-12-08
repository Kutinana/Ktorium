package preview

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	ktory "ktorium"
	"ktorium/internal/project"
)

func loadTestWASM(t testing.TB) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "cmd", "ktorium", "ktory_core.wasm"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestWASMSharedSpeakerPreservesActiveSourceLine(t *testing.T) {
	declarations := ktory.NewEditor("@speaker yue: zh=月岛 | en=Moon")
	workspace := project.NewSymbols([]project.FileSymbols{project.CollectSymbols("cast.ktr", declarations)})
	const active = "=== Hall ===\r\n  yue: Hello"
	data := loadTestWASM(t)
	client := openTestClient(t, func(ctx context.Context) (Transport, error) {
		return OpenWASM(ctx, data, false, nil)
	})
	const line = 2
	client.Submit(Request{Text: workspace.WithSharedSpeakerDeclarations("scene.ktr", active),
		EntryBlock: new("Hall"), TargetLine: line, Locale: new("en")})
	reply := waitCoreReply(t, client)
	if !reply.OK || reply.CurrentIndex != 0 || len(reply.Items) != 1 {
		t.Fatalf("shared declaration prevented preview: %+v", reply)
	}
	item := reply.Items[0]
	if item.LineNumber != line || item.SpeakerName == nil || *item.SpeakerName != "Moon" {
		t.Fatalf("preview lost its original line or shared speaker name: %+v", item)
	}
}

func TestWASMWorkerDefersPanicGuard(t *testing.T) {
	panickedAt := make(chan string, 1)
	guard := func(where string) {
		if recover() != nil {
			panickedAt <- where
		}
	}
	transport, err := OpenWASM(t.Context(), loadTestWASM(t), false, guard)
	if err != nil {
		t.Fatal(err)
	}
	defer transport.Close()

	wasm := transport.(*wasmCoreTransport)
	// Sending the request synchronizes the failure injection with the worker.
	wasm.alloc = nil
	if err := transport.Send(Request{ID: 1, Text: ": Hello", TargetLine: 1}); err != nil {
		t.Fatal(err)
	}
	select {
	case where := <-panickedAt:
		if where != "preview WASM transport" {
			t.Fatalf("panic guard called for %q", where)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the WASM worker did not run its panic guard")
	}
}
