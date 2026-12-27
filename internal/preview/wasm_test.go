package preview

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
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

func TestTransportDocumentCacheOmitsUnchangedTextAndInvalidatesOnChange(t *testing.T) {
	var cache transportDocumentCache

	decode := func(t *testing.T, raw []byte) map[string]any {
		t.Helper()
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("unmarshal %s: %v", raw, err)
		}
		return out
	}

	// Empty script still includes "text":"" on first send, then omits it on unchanged follow-up.
	emptyFirst, err := cache.marshal(Request{ID: 1, Text: "", TargetLine: 1})
	if err != nil {
		t.Fatal(err)
	}
	m := decode(t, emptyFirst)
	if m["docVersion"] != float64(1) {
		t.Fatalf("expected docVersion 1, got %v", m["docVersion"])
	}
	if text, ok := m["text"]; !ok || text != "" {
		t.Fatalf("expected empty text field on initial empty script, got %s", emptyFirst)
	}

	emptySecond, err := cache.marshal(Request{ID: 2, Text: "", TargetLine: 2})
	if err != nil {
		t.Fatal(err)
	}
	m = decode(t, emptySecond)
	if m["docVersion"] != float64(1) {
		t.Fatalf("expected docVersion 1 on cache hit, got %v", m["docVersion"])
	}
	if _, hasText := m["text"]; hasText {
		t.Fatalf("expected text to be omitted on cache hit, got %s", emptySecond)
	}

	// Text change increments docVersion and resends text.
	script := "@speaker s: en=Alice\ns: Line 1\ns: Line 2"
	req := Request{
		ID:               3,
		Text:             script,
		TargetLine:       2,
		Project:          true,
		ExternalSections: []project.ExternalSection{{Name: "End", Path: "end.ktr", Line: 1}},
		SharedSpeakers:   []project.SharedSpeakerSource{{Source: "@speaker b: en=Bob", Path: "cast.ktr", Line: 1}},
	}
	firstScript, err := cache.marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	m = decode(t, firstScript)
	if m["docVersion"] != float64(2) || m["text"] != script {
		t.Fatalf("expected docVersion 2 with full text, got %s", firstScript)
	}

	// Cursor move on unchanged script omits text and project metadata.
	req.ID = 4
	req.TargetLine = 3
	cachedMove, err := cache.marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	m = decode(t, cachedMove)
	if m["docVersion"] != float64(2) {
		t.Fatalf("expected docVersion 2 on cursor move, got %v", m["docVersion"])
	}
	for _, omitted := range []string{"text", "externalSections", "sharedSpeakers"} {
		if _, present := m[omitted]; present {
			t.Fatalf("expected %q omitted on cache hit, got %s", omitted, cachedMove)
		}
	}

	// Changing project context increments docVersion and resends full text.
	req.ID = 5
	req.ExternalSections = []project.ExternalSection{{Name: "End", Path: "end.ktr", Line: 2}}
	changedProject, err := cache.marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	m = decode(t, changedProject)
	if m["docVersion"] != float64(3) || m["text"] != script {
		t.Fatalf("expected docVersion 3 with full text after project change, got %s", changedProject)
	}

	// AnalyzeMode and ProjectFiles requests send full text without docVersion.
	analyzeRaw, err := cache.marshal(Request{ID: 6, Mode: AnalyzeMode, Text: script})
	if err != nil {
		t.Fatal(err)
	}
	m = decode(t, analyzeRaw)
	if _, hasVersion := m["docVersion"]; hasVersion || m["text"] != script {
		t.Fatalf("analyze request should omit docVersion and include text, got %s", analyzeRaw)
	}

	multiRaw, err := cache.marshal(Request{
		ID:           7,
		Text:         script,
		EntryPath:    "main.ktr",
		ProjectFiles: map[string]string{"main.ktr": script},
		TargetLine:   2,
	})
	if err != nil {
		t.Fatal(err)
	}
	m = decode(t, multiRaw)
	if _, hasVersion := m["docVersion"]; hasVersion || m["text"] != script {
		t.Fatalf("multi-file request should omit docVersion and include text, got %s", multiRaw)
	}

	// Returning to single-file after multi-file sends full text with a new docVersion.
	afterMulti, err := cache.marshal(Request{ID: 8, Text: script, TargetLine: 2})
	if err != nil {
		t.Fatal(err)
	}
	m = decode(t, afterMulti)
	if m["docVersion"] != float64(4) || m["text"] != script {
		t.Fatalf("expected docVersion 4 with full text after multi-file, got %s", afterMulti)
	}
}

func TestWASMCachedCursorNavigationMatchesStateless(t *testing.T) {
	ctx := t.Context()
	data := loadTestWASM(t)

	cachedTransport, err := OpenWASM(ctx, data, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cachedTransport.Close()

	statelessTransport, err := OpenWASM(ctx, data, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer statelessTransport.Close()
	statelessWASM := statelessTransport.(*wasmCoreTransport)

	script := "@defaultLang: zh\n@speaker alice: zh=爱丽丝 | en=Alice\n=== Intro ===\n  alice: 第一句\n    @en: First\n  alice: 第二句\n    @en: Second\n  alice: 第三句\n    @en: Third"
	requests := []Request{
		{ID: 1, Text: script, EntryBlock: new("Intro"), TargetLine: 4, SecondaryLocale: new("en")},
		{ID: 2, Text: script, EntryBlock: new("Intro"), TargetLine: 6, SecondaryLocale: new("en")},
		{ID: 3, Text: script, EntryBlock: new("Intro"), TargetLine: 8, Locale: new("en")},
		{ID: 4, Text: "@defaultLang: en\n: Edited", TargetLine: 2},
		{ID: 5, Text: "@defaultLang: en\n: Edited", TargetLine: 2},
	}

	for _, req := range requests {
		if err := cachedTransport.Send(req); err != nil {
			t.Fatalf("send %d: %v", req.ID, err)
		}
		var cachedReply Reply
		select {
		case resp, ok := <-cachedTransport.Replies():
			if !ok || resp.Err != nil {
				t.Fatalf("reply %d: ok=%t err=%v", req.ID, ok, resp.Err)
			}
			cachedReply = resp.Reply
		case <-time.After(10 * time.Second):
			t.Fatalf("timeout waiting for reply %d", req.ID)
		}

		wire, err := marshalRequest(req)
		if err != nil {
			t.Fatal(err)
		}
		rawStateless, err := statelessWASM.invoke(wire)
		if err != nil {
			t.Fatalf("stateless invoke %d: %v", req.ID, err)
		}
		var statelessReply Reply
		if err := json.Unmarshal(rawStateless, &statelessReply); err != nil {
			t.Fatalf("stateless decode %d: %v", req.ID, err)
		}

		gotJSON, err := json.Marshal(cachedReply)
		if err != nil {
			t.Fatal(err)
		}
		wantJSON, err := json.Marshal(statelessReply)
		if err != nil {
			t.Fatal(err)
		}
		if string(gotJSON) != string(wantJSON) {
			t.Fatalf("request %d mismatch:\ncached:    %s\nstateless: %s", req.ID, gotJSON, wantJSON)
		}
	}
}

func TestWASMConditionOverridesAndUnknownModeRoundTrip(t *testing.T) {
	const script = "#if flag_a\n  : Branch A\n#elif flag_b\n  : Branch B\n#else\n  : Branch Else\n#endif\n#if not flag_a\n  : Negated A\n#elif NOT has_key\n  : Negated Key\n#endif\n"
	data := loadTestWASM(t)
	client := openTestClient(t, func(ctx context.Context) (Transport, error) {
		return OpenWASM(ctx, data, false, nil)
	})

	// 1. Default omitted unknownConditionMode -> TreatUnknownAsTrue, #if branch runs.
	client.Submit(Request{Text: script, TargetLine: 12})
	reply := waitCoreReply(t, client)
	if !reply.OK || len(reply.Items) == 0 || reply.Items[0].Text != "Branch A" {
		t.Fatalf("default reply = %+v", reply)
	}
	wantConditions := []string{"flag_a", "flag_b", "has_key"}
	if fmt.Sprint(reply.Conditions) != fmt.Sprint(wantConditions) {
		t.Fatalf("conditions = %v, want %v", reply.Conditions, wantConditions)
	}

	// 2. Override flag_a=false and flag_b=true -> #elif branch runs (reusing cached DocVersion).
	vars := map[string]bool{"flag_a": false, "flag_b": true}
	if !client.Submit(Request{Text: script, TargetLine: 12, Variables: vars}) {
		t.Fatal("condition override request was deduplicated")
	}
	// Mutating caller map after Submit must not affect the queued request.
	vars["flag_a"] = true
	reply = waitCoreReply(t, client)
	if !reply.OK || len(reply.Items) == 0 || reply.Items[0].Text != "Branch B" {
		t.Fatalf("elif override reply = %+v", reply)
	}

	// 3. Switch unknownConditionMode=false with no overrides -> #else branch runs (no leaked vars).
	if !client.Submit(Request{Text: script, TargetLine: 12, UnknownConditionMode: new(false)}) {
		t.Fatal("unknown-false request was deduplicated")
	}
	reply = waitCoreReply(t, client)
	if !reply.OK || len(reply.Items) == 0 || reply.Items[0].Text != "Branch Else" {
		t.Fatalf("else fallback reply = %+v", reply)
	}

	// 4. Explicit override stays active when unknownConditionMode=false.
	if !client.Submit(Request{Text: script, TargetLine: 12, Variables: map[string]bool{"flag_b": true}, UnknownConditionMode: new(false)}) {
		t.Fatal("override+unknown-false request was deduplicated")
	}
	reply = waitCoreReply(t, client)
	if !reply.OK || len(reply.Items) == 0 || reply.Items[0].Text != "Branch B" {
		t.Fatalf("override on unknown-false reply = %+v", reply)
	}
}
