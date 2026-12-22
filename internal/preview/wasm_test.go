package preview

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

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

func TestWASMProtocolRoundTripsFiniteFloats(t *testing.T) {
	transport, err := OpenWASM(t.Context(), loadTestWASM(t), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer transport.Close()
	wasm := transport.(*wasmCoreTransport)

	literals := []string{"2.9802322387695312e-8", "4.1045368012983762e-289"}
	for _, literal := range literals {
		want, err := strconv.ParseFloat(literal, 64)
		if err != nil {
			t.Fatal(err)
		}

		// Positive values through .wait(...) -> timing.minimumHold
		waitReq, err := marshalRequest(Request{
			ID:         1,
			Text:       fmt.Sprintf(": hello .wait(%s)", literal),
			TargetLine: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		waitRaw, err := wasm.invoke(waitReq)
		if err != nil {
			t.Fatalf("wait(%s): %v", literal, err)
		}
		var waitReply Reply
		if err := json.Unmarshal(waitRaw, &waitReply); err != nil {
			t.Fatalf("wait(%s) decode: %v", literal, err)
		}
		if !waitReply.OK || waitReply.Timing == nil {
			t.Fatalf("wait(%s) failed: %s", literal, waitRaw)
		}
		if got, wantBits := math.Float64bits(waitReply.Timing.MinimumHold), math.Float64bits(want); got != wantBits {
			t.Fatalf("wait(%s) minimumHold bits = %#016x (%g), want %#016x (%g); raw=%s",
				literal, got, waitReply.Timing.MinimumHold, wantBits, want, waitRaw)
		}

		// Both signs through .bg(...) -> stage.events[0].positionalArgs[0]
		for _, signed := range []string{literal, "-" + literal} {
			wantSigned, err := strconv.ParseFloat(signed, 64)
			if err != nil {
				t.Fatal(err)
			}
			bgReq, err := marshalRequest(Request{
				ID:         2,
				Text:       fmt.Sprintf("#.bg(%s)", signed),
				TargetLine: 1,
			})
			if err != nil {
				t.Fatal(err)
			}
			bgRaw, err := wasm.invoke(bgReq)
			if err != nil {
				t.Fatalf("bg(%s): %v", signed, err)
			}
			var bgReply Reply
			if err := json.Unmarshal(bgRaw, &bgReply); err != nil {
				t.Fatalf("bg(%s) decode: %v", signed, err)
			}
			if !bgReply.OK || bgReply.Stage == nil || len(bgReply.Stage.Events) == 0 || len(bgReply.Stage.Events[0].Positional) == 0 {
				t.Fatalf("bg(%s) missing stage event: %s", signed, bgRaw)
			}
			gotVal, ok := bgReply.Stage.Events[0].Positional[0].(float64)
			if !ok {
				t.Fatalf("bg(%s) arg type = %T, want float64; raw=%s", signed, bgReply.Stage.Events[0].Positional[0], bgRaw)
			}
			if got, wantBits := math.Float64bits(gotVal), math.Float64bits(wantSigned); got != wantBits {
				t.Fatalf("bg(%s) bits = %#016x (%g), want %#016x (%g); raw=%s",
					signed, got, gotVal, wantBits, wantSigned, bgRaw)
			}
		}
	}
}

func TestWASMProtocolSurrogateValidation(t *testing.T) {
	transport, err := OpenWASM(t.Context(), loadTestWASM(t), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer transport.Close()
	wasm := transport.(*wasmCoreTransport)

	rejected := []string{
		`{"text":"\uD800"}`,
		`{"text":": \ud800a"}`,
		`{"text":": \uD800\uD800"}`,
		`{"text":": \\\uD800"}`,
		`{"text":"\uDC00"}`,
		`{"text":": \uD83D\uDE00\uDC00"}`,
		`{"\uD800":": hi","text":": hi"}`,
	}
	for _, payload := range rejected {
		raw, err := wasm.invoke([]byte(payload + "\n"))
		if err != nil {
			t.Fatalf("invoke %s: %v", payload, err)
		}
		var reply Reply
		if err := json.Unmarshal(raw, &reply); err != nil {
			t.Fatalf("decode %s: %v", payload, err)
		}
		if reply.OK || reply.ID != nil || reply.Stage != nil || reply.Timing != nil || reply.Items != nil ||
			reply.Error == nil || reply.Error.Code != "request_error" {
			t.Fatalf("payload %s: expected request_error envelope, got %s", payload, raw)
		}
	}

	accepted := []struct {
		payload string
		want    string
	}{
		{`{"id":1,"text":": \uD83D\uDE00","targetLine":1}`, "😀"},
		{`{"id":2,"text":": \\uD800","targetLine":1}`, `\uD800`},
		{`{"id":3,"text":": \uFFFD","targetLine":1}`, "\uFFFD"},
		{"{\"id\":4,\"text\":\": \uFFFD\",\"targetLine\":1}", "\uFFFD"},
	}
	for _, tc := range accepted {
		raw, err := wasm.invoke([]byte(tc.payload + "\n"))
		if err != nil {
			t.Fatalf("invoke %s: %v", tc.payload, err)
		}
		var reply Reply
		if err := json.Unmarshal(raw, &reply); err != nil {
			t.Fatalf("decode %s: %v", tc.payload, err)
		}
		if !reply.OK || len(reply.Items) != 1 || reply.Items[0].Text != tc.want {
			t.Fatalf("payload %s: want text %q, got %s", tc.payload, tc.want, raw)
		}
	}
}
