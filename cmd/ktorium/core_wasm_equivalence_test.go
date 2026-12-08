package main

import (
	"context"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	ktory "ktorium"
	"ktorium/internal/preview"
)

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

func BenchmarkCorePreview(b *testing.B) {
	b.Run("WASM", func(b *testing.B) {
		benchmarkCorePreviewTransport(b, coreWASM)
	})
	b.Run("Subprocess", func(b *testing.B) {
		host := nativePreviewPath(b)
		benchmarkCorePreviewTransport(b, func(ctx context.Context) (coreTransport, error) {
			return (*draftRecovery)(nil).openNativeCore(ctx, host)
		})
	})
}

func benchmarkCorePreviewTransport(b *testing.B, open coreTransportFactory) {
	benchmarkCorePreviewScripts(b, func(b *testing.B) (previewRoundTrip, func()) {
		return benchmarkCoreRoundTrip(b, open)
	})
}

type previewRoundTrip func(coreRequest) (coreReply, error)

func benchmarkCoreRoundTrip(b *testing.B, open coreTransportFactory) (previewRoundTrip, func()) {
	b.Helper()
	transport, err := open(b.Context())
	if err != nil {
		b.Fatal(err)
	}
	return func(req coreRequest) (coreReply, error) {
		if err := transport.Send(req); err != nil {
			return coreReply{}, err
		}
		select {
		case response, ok := <-transport.Replies():
			if !ok {
				return coreReply{}, io.EOF
			}
			return response.Reply, response.Err
		case <-b.Context().Done():
			return coreReply{}, b.Context().Err()
		}
	}, transport.Close
}

func BenchmarkCoreAnalyze(b *testing.B) {
	b.Run("WASM", func(b *testing.B) {
		benchmarkCoreAnalyze(b, coreWASM)
	})
	b.Run("Subprocess", func(b *testing.B) {
		host := nativePreviewPath(b)
		benchmarkCoreAnalyze(b, func(ctx context.Context) (coreTransport, error) {
			return (*draftRecovery)(nil).openNativeCore(ctx, host)
		})
	})
}

func benchmarkCoreAnalyze(b *testing.B, open coreTransportFactory) {
	benchmarkScripts(b, func(b *testing.B, source string) {
		run, closeTransport := benchmarkCoreRoundTrip(b, open)
		defer closeTransport()
		request := coreRequest{Mode: preview.AnalyzeMode, Text: source, ID: 1}
		check := func(reply coreReply, err error) {
			b.Helper()
			if err != nil {
				b.Fatal(err)
			}
			if reply.ID == nil || *reply.ID != request.ID || !reply.OK || reply.Complete == nil || !*reply.Complete ||
				len(reply.Sections) == 0 || reply.Stage != nil {
				b.Fatalf("incomplete analysis for request %d: %+v", request.ID, reply.Error)
			}
		}
		check(run(request))
		// Alternate two valid manuscripts to measure edits,
		// including host encoding, transport, and decoding.
		version := [2]string{source, source + " "}
		b.SetBytes(int64(len(source)))
		for b.Loop() {
			request.ID++
			request.Text = version[request.ID%2]
			check(run(request))
		}
	})
}

func benchmarkCorePreviewScripts(b *testing.B, open func(*testing.B) (previewRoundTrip, func())) {
	b.Run("Phosphorescence", func(b *testing.B) {
		text, err := os.ReadFile(filepath.Join("..", "..", "samples", "phosphorescence", "phosphorescence.ktr"))
		if err != nil {
			b.Fatal(err)
		}
		benchmarkCorePreviewScript(b, string(text), open)
	})
	benchmarkScripts(b, func(b *testing.B, source string) {
		benchmarkCorePreviewScript(b, source, open)
	})
}

func benchmarkCorePreviewScript(b *testing.B, source string, open func(*testing.B) (previewRoundTrip, func())) {
	e := ktory.NewEditor(source)
	var beats []ktory.Block
	for _, block := range e.Blocks {
		if !block.Draft && block.Line.IsBeat() {
			beats = append(beats, block)
		}
	}
	if len(beats) == 0 {
		b.Fatal("preview fixture has no dialogue or narration")
	}
	// Include five points from the first through the last beat. The live
	// cursor provides a choice path for beats that are inside a branch.
	var requests [5]coreRequest
	for i := range requests {
		block := beats[i*(len(beats)-1)/(len(requests)-1)]
		req := coreRequest{Text: source, TargetLine: block.LineIndex + 1, ChoicePath: []int{}}
		if section := block.Line.Section; section != "" {
			req.EntryBlock = &section
		}
		for _, option := range e.ChoicePath(block) {
			req.ChoicePath = append(req.ChoicePath, option+1)
		}
		req.Locale = new("zh")
		req.SecondaryLocale = new("ja")
		requests[i] = req
	}
	check := func(b *testing.B, req coreRequest, reply coreReply, err error) {
		b.Helper()
		if err != nil {
			b.Fatal(err)
		}
		if reply.ID == nil || *reply.ID != req.ID || !reply.OK || reply.Stage == nil ||
			reply.CurrentIndex < 0 || reply.CurrentIndex >= len(reply.Items) || reply.Items[reply.CurrentIndex].LineNumber != req.TargetLine {
			b.Fatalf("preview did not reach line %d: index %d, ended %t, limit hit %t, error %+v",
				req.TargetLine, reply.CurrentIndex, reply.Ended, reply.StepLimitHit, reply.Error)
		}
	}
	b.Run("Startup", func(b *testing.B) {
		b.ReportAllocs()
		req := requests[0]
		req.ID = 1
		var initialize time.Duration
		for b.Loop() {
			start := time.Now()
			run, closeTransport := open(b)
			initialize += time.Since(start)
			reply, err := run(req)
			b.StopTimer()
			closeTransport()
			check(b, req, reply, err)
			b.StartTimer()
		}
		// ns/op includes the first decoded reply. init-ns/op ends at
		// compilation/instantiation or at the subprocess launch.
		b.ReportMetric(float64(initialize.Nanoseconds())/float64(b.N), "init-ns/op")
	})
	b.Run("Latency", func(b *testing.B) {
		b.ReportAllocs()
		run, closeTransport := open(b)
		defer closeTransport()
		warmup := requests[0]
		warmup.ID = 1
		reply, err := run(warmup)
		check(b, warmup, reply, err)
		var index uint64
		low, high := time.Duration(math.MaxInt64), time.Duration(0)
		for b.Loop() {
			req := requests[index%uint64(len(requests))]
			index++
			req.ID = index + warmup.ID
			start := time.Now()
			reply, err := run(req)
			elapsed := time.Since(start)
			low, high = min(low, elapsed), max(high, elapsed)
			check(b, req, reply, err)
		}
		b.ReportMetric(float64(low.Nanoseconds()), "min-request-ns")
		b.ReportMetric(float64(high.Nanoseconds()), "max-request-ns")
	})
}
