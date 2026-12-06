package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

func findCoreHost(executable string) string {
	if executable == "" {
		return ""
	}
	name := "ktory-core-host"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	directory := filepath.Dir(executable)
	for _, path := range []string{
		filepath.Join(directory, name),
		filepath.Join(directory, "..", "..", "core-host-rs", "target", "release", name),
	} {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return ""
}

type coreChild struct {
	writer *json.Encoder
	events chan coreResponse
	done   chan struct{}
	cancel context.CancelFunc
}

func coreProcess(executable string, args ...string) coreTransportFactory {
	return func(parent context.Context) (coreTransport, error) {
		ctx, cancel := context.WithCancel(parent)
		command := exec.CommandContext(ctx, executable, args...)
		configureCoreProcess(command)
		command.Stderr = os.Stderr
		stdin, err := command.StdinPipe()
		if err != nil {
			cancel()
			return nil, err
		}
		stdout, err := command.StdoutPipe()
		if err != nil {
			cancel()
			_ = stdin.Close()
			return nil, err
		}
		// EOF lets the core shut down normally. WaitDelay also stops a core
		// that is still executing and does not read EOF promptly.
		command.Cancel = stdin.Close
		command.WaitDelay = 250 * time.Millisecond
		if err := command.Start(); err != nil {
			cancel()
			return nil, err
		}
		child := &coreChild{
			writer: json.NewEncoder(stdin),
			events: make(chan coreResponse, 1),
			done:   make(chan struct{}),
			cancel: cancel,
		}
		go child.receive(ctx, command, stdout)
		return child, nil
	}
}

func (p *coreChild) send(request coreRequest) error {
	return p.writer.Encode(request)
}

func (p *coreChild) replies() <-chan coreResponse {
	return p.events
}

func (p *coreChild) close() {
	p.cancel()
	<-p.done
}

func (p *coreChild) receive(ctx context.Context, command *exec.Cmd, stdout io.Reader) {
	defer close(p.done)
	defer close(p.events)
	defer func() {
		p.cancel()
		_ = command.Wait()
	}()
	reader := bufio.NewReader(stdout)
	for {
		wire, err := reader.ReadBytes('\n')
		if err != nil {
			return
		}
		var reply coreReply
		if err := json.Unmarshal(wire, &reply); err != nil {
			p.emit(ctx, coreResponse{err: fmt.Errorf("%s%w", messages().PreviewCoreReplyErrorPrefix(), err)})
			return
		}
		if !p.emit(ctx, coreResponse{reply: reply}) {
			return
		}
	}
}

func (p *coreChild) emit(ctx context.Context, response coreResponse) bool {
	select {
	case p.events <- response:
		return true
	case <-ctx.Done():
		return false
	}
}
