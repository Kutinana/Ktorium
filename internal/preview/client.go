package preview

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"

	"ktorium/locales"
)

// Transport exchanges preview requests and replies with one Core engine.
type Transport interface {
	Send(Request) error
	Replies() <-chan Response
	Close()
}

type TransportFactory func(context.Context) (Transport, error)

type Response struct {
	Reply Reply
	Err   error
}

// Client keeps one request in flight and one replaceable pending request.
// The UI only submits and polls snapshots. All transport work is off-thread.
type Client struct {
	mu        sync.Mutex
	nextID    uint64
	desired   *Request
	delivered *Request
	result    *Reply

	wake   chan struct{}
	done   chan struct{}
	cancel context.CancelFunc
}

// Start creates an idle client. A worker opens the transport on first use.
func Start(open TransportFactory, notify func(), guard PanicGuard) *Client {
	ctx, cancel := context.WithCancel(context.Background())
	c := &Client{wake: make(chan struct{}, 1), done: make(chan struct{}), cancel: cancel}
	go guard.run("preview core client", func() { c.run(ctx, open, notify) })
	return c
}

func (c *Client) Submit(req Request) bool {
	c.mu.Lock()
	if c.desired != nil && SameRequest(*c.desired, req) {
		c.mu.Unlock()
		return false
	}
	c.result = nil
	if c.delivered != nil && SameRequest(*c.delivered, req) {
		c.desired = nil
		c.mu.Unlock()
		return false
	}
	c.nextID++
	req.ID = c.nextID
	req.ChoicePath = append([]int{}, req.ChoicePath...)
	req.ExternalSections = slices.Clone(req.ExternalSections)
	req.SharedSpeakers = slices.Clone(req.SharedSpeakers)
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
	req.Variables = maps.Clone(req.Variables)
	if req.UnknownConditionMode != nil {
		req.UnknownConditionMode = new(*req.UnknownConditionMode)
	}
	c.desired = &req
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
	return true
}

// Invalidate drops results for an edit that will be resubmitted after the
// typing debounce.
func (c *Client) Invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextID++
	c.desired = nil
	c.result = nil
}

// ResetDocument also clears the displayed-request deduplication
// cache: two files may have identical scripts and different stage assets.
func (c *Client) ResetDocument() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextID++
	c.desired, c.delivered, c.result = nil, nil, nil
}

func (c *Client) Poll() (Reply, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.result == nil {
		return Reply{}, false
	}
	reply := *c.result
	c.delivered, c.result = c.desired, nil
	return reply, true
}

func (c *Client) Close() {
	if c.cancel == nil {
		return
	}
	c.cancel()
	<-c.done
}

// Latest returns the immutable pending request, if any.
func (c *Client) Latest() *Request {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.desired
}

// Accept keeps a reply only when its ID matches the outstanding request.
func (c *Client) Accept(reply Reply) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.desired == nil || reply.ID == nil || *reply.ID != c.desired.ID {
		return false
	}
	c.result = &reply
	return true
}

func (c *Client) publish(reply Reply, notify func()) {
	if c.Accept(reply) && notify != nil {
		notify()
	}
}

func (c *Client) run(ctx context.Context, open TransportFactory, notify func()) {
	defer close(c.done)
	var transport Transport
	defer func() {
		if transport != nil {
			transport.Close()
		}
	}()

	var inFlight, finished uint64
	var terminalError error
	restarted := false
	recoverTransport := func(err error) {
		transport.Close()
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
		if req := c.Latest(); inFlight == 0 && req != nil && req.ID != finished {
			if transport == nil && terminalError == nil {
				transport, terminalError = open(ctx)
				continue // the desired request can change while the core initializes
			}
			if terminalError != nil {
				c.publish(Reply{ID: &req.ID, CurrentIndex: -1, Disconnected: true,
					Error: &Error{Message: locales.Interface().PreviewCoreConnectionError(terminalError.Error())}}, notify)
				finished = req.ID
			} else if err := transport.Send(*req); err != nil {
				recoverTransport(err)
				continue
			} else {
				inFlight = req.ID
			}
		}

		var replies <-chan Response
		if transport != nil {
			replies = transport.Replies()
		}
		select {
		case <-ctx.Done():
			return
		case <-c.wake:
		case response, ok := <-replies:
			if !ok {
				recoverTransport(errors.New(locales.Interface().PreviewCoreExited()))
			} else if response.Err != nil {
				recoverTransport(response.Err)
			} else if response.Reply.ID != nil && *response.Reply.ID == inFlight && inFlight != 0 {
				c.publish(response.Reply, notify)
				finished, inFlight = inFlight, 0
			}
		}
	}
}

// PanicGuard can call recover when run as the goroutine's deferred handler.
type PanicGuard func(where string)

func (guard PanicGuard) run(where string, work func()) {
	if guard != nil {
		defer guard(where)
	}
	work()
}
