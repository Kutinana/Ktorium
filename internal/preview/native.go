package preview

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
)

type nativeCoreTransport struct {
	cancel context.CancelFunc
	stdin  io.WriteCloser
	events chan Response
	done   chan struct{}
	cache  transportDocumentCache
}

// OpenNative starts a Core helper that exchanges JSON lines over pipes.
func OpenNative(parent context.Context, path string, guard PanicGuard) (Transport, error) {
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
	p := &nativeCoreTransport{cancel: cancel, stdin: stdin, events: make(chan Response, 1), done: make(chan struct{})}
	go guard.run("preview native transport", func() { p.run(ctx, cmd, stdout) })
	return p, nil
}

func (p *nativeCoreTransport) Send(req Request) error {
	wire, err := p.cache.marshal(req)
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

func (p *nativeCoreTransport) Replies() <-chan Response { return p.events }

func (p *nativeCoreTransport) Close() {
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
		var reply Reply
		if err := decoder.Decode(&reply); err != nil {
			if err != io.EOF {
				select {
				case p.events <- Response{Err: fmt.Errorf("decode native preview reply: %w", err)}:
				case <-ctx.Done():
				}
			}
			return
		}
		select {
		case p.events <- Response{Reply: reply}:
		case <-ctx.Done():
			return
		}
	}
}
