package preview

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sync"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"ktorium/locales"
)

var (
	wasmCompilationCacheOnce sync.Once
	wasmCompilationCache     wazero.CompilationCache
)

func sharedWASMCompilationCache() wazero.CompilationCache {
	wasmCompilationCacheOnce.Do(func() {
		wasmCompilationCache = wazero.NewCompilationCache()
	})
	return wasmCompilationCache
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
	events   chan Response
	done     chan struct{}
	cache    transportDocumentCache
}

// OpenWASM instantiates Core and transfers requests through its linear memory.
func OpenWASM(parent context.Context, data []byte, interpreter bool, guard PanicGuard) (Transport, error) {
	// No WithCloseOnContextDone: its checks in every function and loop make a
	// preview about 4x slower. close waits for the request in flight instead.
	config := wazero.NewRuntimeConfig()
	if interpreter {
		config = wazero.NewRuntimeConfigInterpreter()
	}
	config = config.WithCompilationCache(sharedWASMCompilationCache())
	runtime := wazero.NewRuntimeWithConfig(parent, config)
	// CompileModule + InstantiateModule (rather than Instantiate) leaves the
	// compiled code pinned in the shared CompilationCache after runtime.Close
	// frees this transport's module instance and linear memory.
	compiled, err := runtime.CompileModule(parent, data)
	if err != nil {
		_ = runtime.Close(context.Background())
		return nil, fmt.Errorf("compile preview WASM: %w", err)
	}
	module, err := runtime.InstantiateModule(parent, compiled, wazero.NewModuleConfig())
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
		requests: make(chan []byte), events: make(chan Response, 1), done: make(chan struct{}),
	}
	go guard.run("preview WASM transport", p.run)
	return p, nil
}

func (p *wasmCoreTransport) Send(request Request) error {
	wire, err := p.cache.marshal(request)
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

func (p *wasmCoreTransport) Replies() <-chan Response { return p.events }

func (p *wasmCoreTransport) Close() {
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
			var response Response
			response.Err = err
			if err == nil {
				if err := json.Unmarshal(wire, &response.Reply); err != nil {
					response.Err = fmt.Errorf("%s%w", locales.Interface().PreviewCoreReplyErrorPrefix(), err)
				}
			}
			select {
			case p.events <- response:
			case <-p.ctx.Done():
				return
			}
			if response.Err != nil {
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
