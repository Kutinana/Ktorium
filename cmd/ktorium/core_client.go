package main

import (
	"context"
	"errors"
	"sync"
)

type coreTransport interface {
	send(coreRequest) error
	replies() <-chan coreResponse
	close()
}

type coreTransportFactory func(context.Context) (coreTransport, error)

type coreResponse struct {
	reply coreReply
	err   error
}

// coreClient keeps one request in flight and one replaceable pending request.
// The UI only submits and polls snapshots. All transport work is off-thread.
type coreClient struct {
	mu        sync.Mutex
	nextID    uint64
	desired   *coreRequest
	delivered *coreRequest
	result    *coreReply

	wake   chan struct{}
	done   chan struct{}
	cancel context.CancelFunc
}

func startCoreClient(open coreTransportFactory, notify func(), recovery *draftRecovery) *coreClient {
	ctx, cancel := context.WithCancel(context.Background())
	c := &coreClient{wake: make(chan struct{}, 1), done: make(chan struct{}), cancel: cancel}
	go func() {
		defer recovery.recoverPanic("preview core client")
		c.run(ctx, open, notify)
	}()
	return c
}

func (c *coreClient) submit(req coreRequest) bool {
	c.mu.Lock()
	if c.desired != nil && sameCoreRequest(*c.desired, req) {
		c.mu.Unlock()
		return false
	}
	c.result = nil
	if c.delivered != nil && sameCoreRequest(*c.delivered, req) {
		c.desired = nil
		c.mu.Unlock()
		return false
	}
	c.nextID++
	req.ID = c.nextID
	req.ChoicePath = append([]int{}, req.ChoicePath...)
	if req.EntryBlock != nil {
		entry := *req.EntryBlock
		req.EntryBlock = &entry
	}
	if req.Locale != nil {
		locale := *req.Locale
		req.Locale = &locale
	}
	if req.SecondaryLocale != nil {
		req.SecondaryLocale = new(*req.SecondaryLocale)
	}
	c.desired = &req
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
	return true
}

// invalidate drops results for an edit that will be resubmitted after the
// typing debounce.
func (c *coreClient) invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextID++
	c.desired = nil
	c.result = nil
}

// Opening another document also clears the displayed-request deduplication
// cache: two files may have identical scripts and different stage assets.
func (c *coreClient) resetDocument() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextID++
	c.desired, c.delivered, c.result = nil, nil, nil
}

func (c *coreClient) poll() (coreReply, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.result == nil {
		return coreReply{}, false
	}
	reply := *c.result
	c.delivered, c.result = c.desired, nil
	return reply, true
}

func (c *coreClient) close() {
	c.cancel()
	<-c.done
}

func (c *coreClient) latest() *coreRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.desired
}

func (c *coreClient) publish(reply coreReply, notify func()) {
	c.mu.Lock()
	latest := c.desired != nil && reply.ID != nil && *reply.ID == c.desired.ID
	if latest {
		c.result = &reply
	}
	c.mu.Unlock()
	if latest && notify != nil {
		notify()
	}
}

func (c *coreClient) run(ctx context.Context, open coreTransportFactory, notify func()) {
	defer close(c.done)
	var transport coreTransport
	defer func() {
		if transport != nil {
			transport.close()
		}
	}()

	var inFlight, finished uint64
	var terminalError error
	restarted := false
	recoverTransport := func(err error) {
		transport.close()
		transport = nil
		inFlight = 0
		if restarted {
			terminalError = err
		} else if ctx.Err() == nil {
			restarted = true
			transport, terminalError = open(ctx)
		}
	}

	for ctx.Err() == nil {
		if req := c.latest(); inFlight == 0 && req != nil && req.ID != finished {
			if transport == nil && terminalError == nil {
				transport, terminalError = open(ctx)
				continue // the desired request can change while the core initializes
			}
			if terminalError != nil {
				c.publish(coreReply{ID: &req.ID, CurrentIndex: -1, disconnected: true,
					Error: &coreError{Message: messages().PreviewCoreConnectionError(terminalError.Error())}}, notify)
				finished = req.ID
			} else if err := transport.send(*req); err != nil {
				recoverTransport(err)
				continue
			} else {
				inFlight = req.ID
			}
		}

		var replies <-chan coreResponse
		if transport != nil {
			replies = transport.replies()
		}
		select {
		case <-ctx.Done():
			return
		case <-c.wake:
		case response, ok := <-replies:
			if !ok {
				recoverTransport(errors.New(messages().PreviewCoreExited()))
			} else if response.err != nil {
				recoverTransport(response.err)
			} else if response.reply.ID != nil && *response.reply.ID == inFlight && inFlight != 0 {
				c.publish(response.reply, notify)
				finished, inFlight = inFlight, 0
			}
		}
	}
}
