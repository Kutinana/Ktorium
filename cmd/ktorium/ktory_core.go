package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

// The pattern also matches this Go file so a missing WASM file can get the
// rebuild diagnostic at startup and in tests, even on a plain Go build.
//
//go:embed ktory_core.*
var coreWASMAssets embed.FS

// The macOS package sets this at link time. Hardened Runtime can allow the
// compiler's mmap probe and still kill the process when it runs the code.
var forceWASMInterpreter string

func embeddedCoreWASM() ([]byte, error) {
	data, err := coreWASMAssets.ReadFile("ktory_core.wasm")
	if err != nil || len(data) == 0 {
		return nil, errors.New("missing or empty ktory_core.wasm (run scripts/build-core.sh or scripts/build-core.ps1)")
	}
	return data, nil
}

type wasmCoreTransport struct {
	ctx      context.Context
	cancel   context.CancelFunc
	runtime  wazero.Runtime
	memory   api.Memory
	alloc    api.Function
	dealloc  api.Function
	preview  api.Function
	requests chan []byte
	events   chan coreResponse
	done     chan struct{}
}

func coreWASM(parent context.Context) (coreTransport, error) {
	return (*draftRecovery)(nil).openCoreWASM(parent)
}

func (recovery *draftRecovery) openCoreWASM(parent context.Context) (coreTransport, error) {
	data, err := embeddedCoreWASM()
	if err != nil {
		return nil, err
	}
	// No WithCloseOnContextDone: its checks in every function and loop make a
	// preview about 4x slower. close waits for the request in flight instead.
	config := wazero.NewRuntimeConfig()
	if forceWASMInterpreter == "1" {
		config = wazero.NewRuntimeConfigInterpreter()
	}
	runtime := wazero.NewRuntimeWithConfig(parent, config)
	module, err := runtime.Instantiate(parent, data)
	if err != nil {
		_ = runtime.Close(context.Background())
		return nil, fmt.Errorf("instantiate preview WASM: %w", err)
	}
	memory := module.Memory()
	alloc, dealloc := module.ExportedFunction("alloc"), module.ExportedFunction("dealloc")
	preview := module.ExportedFunction("preview")
	if memory == nil || alloc == nil || dealloc == nil || preview == nil {
		_ = runtime.Close(context.Background())
		return nil, errors.New("missing preview WASM exports (run scripts/build-core.sh or scripts/build-core.ps1)")
	}

	ctx, cancel := context.WithCancel(parent)
	p := &wasmCoreTransport{
		ctx: ctx, cancel: cancel, runtime: runtime,
		memory: memory, alloc: alloc, dealloc: dealloc, preview: preview,
		requests: make(chan []byte), events: make(chan coreResponse, 1), done: make(chan struct{}),
	}
	go func() {
		defer recovery.recoverPanic("preview WASM transport")
		p.run()
	}()
	return p, nil
}

func marshalCoreRequest(request coreRequest) ([]byte, error) {
	wire, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	return append(wire, '\n'), nil
}

func (p *wasmCoreTransport) send(request coreRequest) error {
	wire, err := marshalCoreRequest(request)
	if err != nil {
		return err
	}
	if err := p.ctx.Err(); err != nil {
		return err
	}
	select {
	case p.requests <- wire:
		return nil
	case <-p.ctx.Done():
		return p.ctx.Err()
	}
}

func (p *wasmCoreTransport) replies() <-chan coreResponse { return p.events }

func (p *wasmCoreTransport) close() {
	p.cancel()
	<-p.done
}

func (p *wasmCoreTransport) run() {
	defer close(p.done)
	defer close(p.events)
	defer p.cancel()
	defer p.runtime.Close(context.Background())

	for {
		select {
		case <-p.ctx.Done():
			return
		case request := <-p.requests:
			wire, err := p.invoke(request)
			var response coreResponse
			response.err = err
			if err == nil {
				if err := json.Unmarshal(wire, &response.reply); err != nil {
					response.err = fmt.Errorf("%s%w", messages().PreviewCoreReplyErrorPrefix(), err)
				}
			}
			select {
			case p.events <- response:
			case <-p.ctx.Done():
				return
			}
			if response.err != nil {
				return
			}
		}
	}
}

// invoke runs one JSON line at a time on the module. Both buffers are owned by
// WASM. The reply is copied before its buffer is released.
func (p *wasmCoreTransport) invoke(line []byte) ([]byte, error) {
	if uint64(len(line)) > math.MaxUint32 {
		return nil, errors.New("preview request exceeds WASM address space")
	}
	size := uint32(len(line))
	stack := [2]uint64{uint64(size)}
	if err := p.alloc.CallWithStack(p.ctx, stack[:]); err != nil {
		return nil, fmt.Errorf("allocate preview WASM request: %w", err)
	}
	ptr := uint32(stack[0])
	if !p.memory.Write(ptr, line) {
		return nil, errors.New("preview WASM request is outside linear memory")
	}

	stack = [2]uint64{uint64(ptr), uint64(size)}
	if err := p.preview.CallWithStack(p.ctx, stack[:]); err != nil {
		return nil, fmt.Errorf("run preview WASM: %w", err)
	}
	replyPtr, replySize := uint32(stack[0]>>32), uint32(stack[0])
	stack = [2]uint64{uint64(ptr), uint64(size)}
	if err := p.dealloc.CallWithStack(p.ctx, stack[:]); err != nil {
		return nil, fmt.Errorf("release preview WASM request: %w", err)
	}

	data, ok := p.memory.Read(replyPtr, replySize)
	if !ok {
		return nil, errors.New("preview WASM reply is outside linear memory")
	}
	reply := bytes.Clone(data)
	stack = [2]uint64{uint64(replyPtr), uint64(replySize)}
	if err := p.dealloc.CallWithStack(p.ctx, stack[:]); err != nil {
		return nil, fmt.Errorf("release preview WASM reply: %w", err)
	}
	return reply, nil
}
