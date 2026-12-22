package preview

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/tetratelabs/wazero"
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
	const active = "\ufeff@defaultLang: zh\r\n=== Hall ===\r\n  yue: Hello"
	data := loadTestWASM(t)
	client := openTestClient(t, func(ctx context.Context) (Transport, error) {
		return OpenWASM(ctx, data, false, nil)
	})
	const line = 3
	client.Submit(Request{
		Text: active, EntryBlock: new("Hall"), TargetLine: line, Locale: new("en"),
		SharedSpeakers: []project.SharedSpeakerSource{{Source: "@speaker yue: zh=月岛 | en=Moon", Path: "cast.ktr", Line: 1}},
	})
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

func TestOpenWASMReusesCompilationCache(t *testing.T) {
	ctx := t.Context()
	data := loadTestWASM(t)

	// Warm the shared compilation cache and close the runtime to verify the
	// cached compilation outlives individual transports.
	first, err := OpenWASM(ctx, data, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	first.Close()

	// Measure a cold, uncached compile+instantiate of the same binary.
	coldStart := time.Now()
	coldRuntime := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig())
	if _, err := coldRuntime.Instantiate(ctx, data); err != nil {
		_ = coldRuntime.Close(context.Background())
		t.Fatal(err)
	}
	coldDuration := time.Since(coldStart)
	_ = coldRuntime.Close(context.Background())

	// Measure a warm OpenWASM call that should reuse the shared cache.
	warmStart := time.Now()
	second, err := OpenWASM(ctx, data, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	warmDuration := time.Since(warmStart)
	defer second.Close()

	if warmDuration >= coldDuration/2 {
		t.Fatalf("expected warm OpenWASM (%v) to be much faster than cold uncached compile (%v)", warmDuration, coldDuration)
	}
	t.Logf("WASM startup: cold uncached=%v, warm cached=%v", coldDuration, warmDuration)

	// Verify both compiled and interpreter modes return valid replies while
	// sharing the same process-wide CompilationCache.
	for _, tc := range []struct {
		name        string
		interpreter bool
		transport   Transport
	}{
		{name: "compiler", interpreter: false, transport: second},
		{name: "interpreter", interpreter: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tc.transport
			if tr == nil {
				var err error
				tr, err = OpenWASM(ctx, data, tc.interpreter, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer tr.Close()
			}
			if err := tr.Send(Request{ID: 1, Text: ": Hello", TargetLine: 1}); err != nil {
				t.Fatal(err)
			}
			select {
			case resp, ok := <-tr.Replies():
				if !ok {
					t.Fatal("transport closed before replying")
				}
				if resp.Err != nil {
					t.Fatal(resp.Err)
				}
				if !resp.Reply.OK || len(resp.Reply.Items) != 1 || resp.Reply.Items[0].LineNumber != 1 {
					t.Fatalf("unexpected reply: %+v", resp.Reply)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("timed out waiting for WASM reply")
			}
		})
	}
}

func TestOpenWASMConcurrentIsolation(t *testing.T) {
	ctx := t.Context()
	data := loadTestWASM(t)

	const workers = 4
	var wg sync.WaitGroup
	errs := make(chan error, workers)

	for i := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			interpreter := id == workers-1
			tr, err := OpenWASM(ctx, data, interpreter, nil)
			if err != nil {
				errs <- fmt.Errorf("worker %d open: %w", id, err)
				return
			}
			defer tr.Close()

			speaker := fmt.Sprintf("Speaker%d", id)
			text := fmt.Sprintf("@speaker s: en=%s\ns: Line %d", speaker, id)
			for step := 1; step <= 3; step++ {
				req := Request{
					ID:         uint64(step),
					Text:       text,
					TargetLine: 2,
					Locale:     new("en"),
				}
				if err := tr.Send(req); err != nil {
					errs <- fmt.Errorf("worker %d send %d: %w", id, step, err)
					return
				}
				select {
				case resp, ok := <-tr.Replies():
					if !ok {
						errs <- fmt.Errorf("worker %d reply %d: transport closed", id, step)
						return
					}
					if resp.Err != nil {
						errs <- fmt.Errorf("worker %d reply %d: %w", id, step, resp.Err)
						return
					}
					if !resp.Reply.OK || len(resp.Reply.Items) != 1 ||
						resp.Reply.Items[0].SpeakerName == nil || *resp.Reply.Items[0].SpeakerName != speaker {
						errs <- fmt.Errorf("worker %d reply %d: expected speaker %q, got %+v", id, step, speaker, resp.Reply)
						return
					}
				case <-time.After(10 * time.Second):
					errs <- fmt.Errorf("worker %d reply %d: timeout", id, step)
					return
				}
			}
		}(i)
	}

	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
