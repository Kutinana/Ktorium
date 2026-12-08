package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	ktory "ktorium"
)

func TestWASMMatchesNativeCore(t *testing.T) {
	host := nativePreviewPath(t)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	native := openNativePreview(t, ctx, host)
	defer native.close(t)
	transport, err := coreWASM(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer transport.close()
	wasm := transport.(*wasmCoreTransport)

	compared := 0
	compare := func(label string, request []byte) {
		t.Helper()
		nativeReply, err := native.exchange(request)
		if err != nil {
			t.Fatalf("%s: native reply: %v", label, err)
		}
		wasmReply, err := wasm.invoke(request)
		if err != nil {
			t.Fatalf("%s: WASM reply: %v", label, err)
		}
		if !bytes.Equal(wasmReply, nativeReply) {
			offset := 0
			for offset < min(len(wasmReply), len(nativeReply)) && wasmReply[offset] == nativeReply[offset] {
				offset++
			}
			t.Fatalf("%s: reply differs at byte %d\nWASM:   %.120q\nNative: %.120q",
				label, offset, wasmReply[offset:], nativeReply[offset:])
		}
		compared++
	}

	wireCases := []string{
		"", " \t", "null", "{}", "{", "[]", "true", `"text"`, "123", "{}{}",
		`{"id"}`, `{"id":1,}`, `{"id":1e1000}`, `{"id":1.0}`, `{"id":"1"}`,
		`{"text":""}`, `{"text":null,"id":7}`, `{"text":true}`, `{"Text":": wrong case"}`,
		`{"text":": old","text":": new","id":1,"id":2}`,
		`{"text":"\uD800"}`, `{"text":": \uD83D\uDE00"}`, "{\"text\":\": \xff\"}",
		`{"choicePath":[null]}`, `{"choicePath":[2147483648]}`, `{"choicePath":[1,}`,
		`{"targetLine":2147483648}`, `{"targetLine":null}`, `{"extraSteps":{}}`,
		`{"entryBlock":[]}`, `{"secondaryLocale":3}`,
		`{"text":"","id":-9223372036854775809}`, `{"text":"","id":-9223372036854775808}`,
		`{"text":"","id":9223372036854775807}`, `{"text":"","id":9223372036854775808}`,
		`{"text":"","id":18446744073709551615}`, `{"text":"","id":18446744073709551616}`,
		`{"text":": x","targetLine":-1,"extraSteps":-3,"choicePath":null}`,
		"{\"text\":\": CRLF\"}\r",
	}
	for _, wire := range wireCases {
		compare(fmt.Sprintf("wire %q", wire), []byte(wire+"\n"))
	}

	lineCount := 0
	compareScript := func(name, source string) {
		t.Helper()
		script := ktory.Parse(source)
		options := []int{}
		for i, line := range script.Lines {
			if line.Kind == ktory.Option {
				options = append(options, i+1)
			}
		}
		reversed := slices.Clone(options)
		slices.Reverse(reversed)
		if len(reversed) > 0 {
			reversed = append(reversed, reversed[0])
		}
		variants := []struct {
			path              []int
			locale, secondary *string
			extraSteps        int
		}{
			{[]int{}, nil, nil, 0},
			{options, new("zh"), new("ja"), 1},
			{reversed, new("en"), new("zh"), 3},
			{[]int{}, new("missing"), new("missing"), 5},
		}
		// Cover every source line, including text, choices, options, and directives.
		for i := range script.Lines {
			req := previewAtSourceLine(source, script, i)
			lineCount++
			for j, variant := range variants {
				req.ID = uint64(compared + 1)
				req.ChoicePath = variant.path
				req.Locale = variant.locale
				req.SecondaryLocale = variant.secondary
				req.ExtraSteps = variant.extraSteps
				wire, err := marshalCoreRequest(req)
				if err != nil {
					t.Fatal(err)
				}
				compare(fmt.Sprintf("%s:%d variant %d", name, i+1, j), wire)
			}
		}
	}

	files := 0
	for _, dir := range []string{"samples", "testdata"} {
		err := filepath.WalkDir(filepath.Join("..", "..", dir), func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			// The large synthetic fixtures measure editor performance. Checking every
			// line against both cores would turn those fixtures into quadratic tests.
			if entry.IsDir() && dir == "testdata" && path == filepath.Join("..", "..", dir, "benchmarks") {
				return filepath.SkipDir
			}
			if !entry.IsDir() && filepath.Ext(path) == ".ktr" {
				source, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				compareScript(path, string(source))
				files++
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if files == 0 {
		t.Fatal("no .ktr fixtures found")
	}
	compareScript("loop choice", loopPreviewScene)
	t.Logf("%d .ktr files and one loop-choice fixture, %d source lines, %d preview requests and %d wire cases, %d replies, 0 byte differences",
		files, lineCount, compared-len(wireCases), len(wireCases), compared)
}

func previewAtSourceLine(source string, script ktory.Script, index int) coreRequest {
	req := coreRequest{Text: source, TargetLine: index + 1, ChoicePath: []int{}}
	if section := script.Lines[index].Section; section != "" {
		req.EntryBlock = &section
	}
	return req
}

func nativePreviewPath(t testing.TB) string {
	t.Helper()
	name := "ktory-core-host"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join("..", "..", "core", "target", "release", name)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Skipf("native Core host missing at %s. Run cargo build --release in core", path)
	} else if err != nil {
		t.Fatal(err)
	}
	return path
}

// The subprocess is used only as a test oracle and performance baseline.
type nativePreview struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
}

func openNativePreview(t testing.TB, ctx context.Context, host string) *nativePreview {
	t.Helper()
	cmd := exec.CommandContext(ctx, host)
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return &nativePreview{cmd, stdin, bufio.NewReader(stdout)}
}

func (p *nativePreview) exchange(request []byte) ([]byte, error) {
	if _, err := p.stdin.Write(request); err != nil {
		return nil, err
	}
	return p.stdout.ReadBytes('\n')
}

func (p *nativePreview) close(t testing.TB) {
	t.Helper()
	p.stdin.Close()
	if err := p.cmd.Wait(); err != nil {
		t.Errorf("native Core host: %v", err)
	}
}

func BenchmarkCorePreview(b *testing.B) {
	host := nativePreviewPath(b)
	text, err := os.ReadFile(filepath.Join("..", "..", "samples", "phosphorescence", "phosphorescence.ktr"))
	if err != nil {
		b.Fatal(err)
	}
	source := string(text)
	script := ktory.Parse(source)
	requestAt := func(i int) coreRequest {
		req := previewAtSourceLine(source, script, i%len(script.Lines))
		req.ID = uint64(i + 1)
		req.Locale = new("zh")
		req.SecondaryLocale = new("ja")
		req.ExtraSteps = i % 4
		return req
	}
	type roundTrip func(coreRequest) (coreReply, error)
	check := func(b *testing.B, req coreRequest, reply coreReply, err error) {
		b.Helper()
		if err != nil {
			b.Fatal(err)
		}
		if reply.ID == nil || *reply.ID != req.ID || !reply.OK {
			b.Fatalf("unexpected reply for line %d: ID %v, OK %t, error %+v", req.TargetLine, reply.ID, reply.OK, reply.Error)
		}
	}
	bench := func(b *testing.B, open func(*testing.B) (roundTrip, func())) {
		b.Run("Startup", func(b *testing.B) {
			req := requestAt(0)
			var initialize time.Duration
			b.StopTimer()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StartTimer()
				start := time.Now()
				run, closeTransport := open(b)
				initialize += time.Since(start)
				reply, err := run(req)
				b.StopTimer()
				closeTransport()
				check(b, req, reply, err)
			}
			// ns/op includes the first decoded reply. init-ns/op ends at
			// compilation/instantiation or at the subprocess launch.
			b.ReportMetric(float64(initialize.Nanoseconds())/float64(b.N), "init-ns/op")
		})
		b.Run("Latency", func(b *testing.B) {
			run, closeTransport := open(b)
			defer closeTransport()
			warmup := requestAt(0)
			reply, err := run(warmup)
			check(b, warmup, reply, err)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				req := requestAt(i)
				reply, err := run(req)
				check(b, req, reply, err)
			}
			b.StopTimer()
		})
	}
	b.Run("WASM", func(b *testing.B) {
		bench(b, func(b *testing.B) (roundTrip, func()) {
			transport, err := coreWASM(b.Context())
			if err != nil {
				b.Fatal(err)
			}
			return func(req coreRequest) (coreReply, error) {
				if err := transport.send(req); err != nil {
					return coreReply{}, err
				}
				select {
				case response, ok := <-transport.replies():
					if !ok {
						return coreReply{}, io.EOF
					}
					return response.reply, response.err
				case <-b.Context().Done():
					return coreReply{}, b.Context().Err()
				}
			}, transport.close
		})
	})
	b.Run("Subprocess", func(b *testing.B) {
		bench(b, func(b *testing.B) (roundTrip, func()) {
			p := openNativePreview(b, b.Context(), host)
			encoder := json.NewEncoder(p.stdin)
			return func(req coreRequest) (coreReply, error) {
				var reply coreReply
				if err := encoder.Encode(req); err != nil {
					return reply, err
				}
				wire, err := p.stdout.ReadBytes('\n')
				if err != nil {
					return reply, err
				}
				err = json.Unmarshal(wire, &reply)
				return reply, err
			}, func() { p.close(b) }
		})
	})
}
