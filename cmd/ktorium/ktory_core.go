package main

import (
	"context"
	"embed"
	"errors"
	"log"
	"os"
	"path/filepath"

	ktory "ktorium"
	"ktorium/internal/preview"
)

// The pattern also matches this Go file so a missing WASM file can get the
// rebuild diagnostic at startup and in tests, even on a plain Go build.
//
//go:embed ktory_core.*
var coreWASMAssets embed.FS

// The macOS package sets this at link time. Hardened Runtime can allow the
// compiler's mmap probe and still kill the process when it runs the code.
var forceWASMInterpreter string

// Set for builds that embed a Core with project bundle support.

func embeddedCoreWASM() ([]byte, error) {
	data, err := coreWASMAssets.ReadFile("ktory_core.wasm")
	if err != nil || len(data) == 0 {
		return nil, errors.New("missing or empty ktory_core.wasm (run scripts/build-core.sh or scripts/build-core.ps1)")
	}
	return data, nil
}

func (r *draftRecovery) openCoreWASM(parent context.Context) (coreTransport, error) {
	data, err := embeddedCoreWASM()
	if err != nil {
		return nil, err
	}
	return preview.OpenWASM(parent, data, forceWASMInterpreter == "1", r.recoverPanic)
}

type (
	coreTransport        = preview.Transport
	coreTransportFactory = preview.TransportFactory
)

type coreClient struct{ *preview.Client }

func startCoreClient(open coreTransportFactory, notify func(), recovery *draftRecovery) *coreClient {
	return &coreClient{preview.Start(open, notify, recovery.recoverPanic)}
}

func (c *coreClient) submit(req coreRequest) bool { return c.Submit(req) }
func (c *coreClient) invalidate()                 { c.Invalidate() }
func (c *coreClient) resetDocument()              { c.ResetDocument() }
func (c *coreClient) poll() (coreReply, bool)     { return c.Poll() }
func (c *coreClient) close()                      { c.Close() }

// Set by package-macos.sh. The interpreter is available in that build if
// the bundled host cannot start.
var useBundledPreviewCore string

func (r *draftRecovery) openPreviewCore(ctx context.Context) (coreTransport, error) {
	if useBundledPreviewCore == "1" {
		executable, err := os.Executable()
		if err == nil {
			host := filepath.Join(filepath.Dir(executable), "..", "Helpers", "ktory-core-host")
			var transport coreTransport
			transport, err = r.openNativeCore(ctx, host)
			if err == nil {
				return transport, nil
			}
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		log.Printf("could not start bundled preview core, using WASM: %v", err)
	}
	return r.openCoreWASM(ctx)
}

func (r *draftRecovery) openNativeCore(ctx context.Context, path string) (coreTransport, error) {
	return preview.OpenNative(ctx, path, r.recoverPanic)
}

type (
	coreRequest = preview.Request
	coreReply   = preview.Reply
	coreTiming  = preview.Timing
	coreItem    = preview.Item
	coreOption  = preview.Option
	coreError   = preview.Error
	coreStage   = preview.Stage
	stageEvent  = preview.Event
)

func sameCoreRequest(a, b coreRequest) bool { return preview.SameRequest(a, b) }
func sameOptionalString(a, b *string) bool  { return preview.SameOptionalString(a, b) }
func sameOptionalBool(a, b *bool) bool      { return preview.SameOptionalBool(a, b) }
func sameCoreItem(a, b coreItem) bool       { return preview.SameItem(a, b) }

func coreRequestAt(editor *ktory.Editor) coreRequest { return preview.RequestAt(editor) }
