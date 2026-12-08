package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
)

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

type nativeCoreTransport struct {
	cancel context.CancelFunc
	stdin  io.WriteCloser
	events chan coreResponse
	done   chan struct{}
}

func (r *draftRecovery) openNativeCore(parent context.Context, path string) (coreTransport, error) {
	ctx, cancel := context.WithCancel(parent)
	cmd := exec.CommandContext(ctx, path)
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	p := &nativeCoreTransport{cancel: cancel, stdin: stdin, events: make(chan coreResponse, 1), done: make(chan struct{})}
	go func() {
		defer r.recoverPanic("preview native transport")
		p.run(ctx, cmd, stdout)
	}()
	return p, nil
}

func (p *nativeCoreTransport) send(req coreRequest) error {
	wire, err := marshalCoreRequest(req)
	if err != nil {
		return err
	}
	// Only coreClient's worker writes, once per request. Context cancellation
	// kills the child and releases a write blocked on its stdin.
	if _, err := p.stdin.Write(wire); err != nil {
		return fmt.Errorf("write preview request: %w", err)
	}
	return nil
}

func (p *nativeCoreTransport) replies() <-chan coreResponse { return p.events }

func (p *nativeCoreTransport) close() {
	p.cancel()
	<-p.done
}

func (p *nativeCoreTransport) run(ctx context.Context, cmd *exec.Cmd, stdout io.Reader) {
	defer close(p.done)
	defer close(p.events)
	defer func() {
		p.cancel()
		_ = cmd.Wait()
	}()
	decoder := json.NewDecoder(stdout)
	for {
		var reply coreReply
		if err := decoder.Decode(&reply); err != nil {
			if err != io.EOF {
				select {
				case p.events <- coreResponse{err: fmt.Errorf("decode native preview reply: %w", err)}:
				case <-ctx.Done():
				}
			}
			return
		}
		select {
		case p.events <- coreResponse{reply: reply}:
		case <-ctx.Done():
			return
		}
	}
}
