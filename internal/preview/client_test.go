package preview

import (
	"context"
	"ktorium/internal/project"
	"testing"
	"time"
)

func TestCoreKeepsLatestRequestAndIgnoresStaleReply(t *testing.T) {
	transport := newControlledCore()
	client := openTestClient(t, transport.open)
	client.Submit(Request{TargetLine: 10})
	inFlight := transport.request(t, 10)

	client.Submit(Request{TargetLine: 11})
	client.Submit(Request{TargetLine: 12})
	transport.reply(inFlight)
	latest := transport.request(t, 12)
	// A mismatched reply must also be ignored while the latest request is in flight.
	transport.reply(inFlight)
	if reply, ok := client.Poll(); ok {
		t.Fatalf("received stale reply while the latest request was blocked: %+v", reply)
	}
	transport.reply(latest)
	reply := waitCoreReply(t, client)
	if !reply.OK || reply.Items[0].LineNumber != 12 || *reply.ID != 3 {
		t.Fatalf("wrong reply: %+v", reply)
	}

	if client.Submit(Request{TargetLine: 12, ChoicePath: []int{}}) {
		t.Fatal("duplicate request was scheduled")
	}
	client.Submit(Request{TargetLine: 13})
	transport.reply(transport.request(t, 13))
	waitCoreReply(t, client)
}

func TestCoreRequestIncludesAnImmutableProjectSnapshot(t *testing.T) {
	client := new(Client)
	request := Request{
		Mode: AnalyzeMode, Text: "\ufeff: 原文\r\n=> Ending",
		ExternalSections: []project.ExternalSection{{Name: "Ending", Path: "scenes/final.ktr", Line: 4}},
		SharedSpeakers:   []project.SharedSpeakerSource{{Source: "@speaker yue: zh=月岛", Path: "cast.ktr", Line: 2}},
	}
	if !client.Submit(request) {
		t.Fatal("initial request was not scheduled")
	}
	snapshot := client.Latest()
	request.ExternalSections[0].Line = 5
	request.SharedSpeakers[0].Source = "@speaker yue: zh=月"
	if snapshot.Text != request.Text || snapshot.ExternalSections[0].Line != 4 ||
		snapshot.SharedSpeakers[0].Source != "@speaker yue: zh=月岛" || !client.Submit(request) {
		t.Fatalf("the project snapshot was mutated or project-only changes failed to resubmit: %+v", snapshot)
	}
}

func TestCoreInvalidatesHeldReplyAndResubmitsSameRequest(t *testing.T) {
	transport := newControlledCore()
	client := openTestClient(t, transport.open)
	req := Request{TargetLine: 10}
	client.Submit(req)
	inFlight := transport.request(t, 10)
	client.Invalidate()
	if !client.Submit(req) {
		t.Fatal("invalidated request could not be resubmitted")
	}
	transport.reply(inFlight)
	transport.reply(transport.request(t, 10))
	reply := waitCoreReply(t, client)
	if !reply.OK || *reply.ID != 3 {
		t.Fatalf("received invalidated reply: %+v", reply)
	}
	client.Invalidate()
	if client.Submit(req) {
		t.Fatal("already delivered request was scheduled")
	}
}

func TestCoreRestartsTransportOnceAndReplaysLatestRequest(t *testing.T) {
	first, second := newControlledCore(), newControlledCore()
	client := openTestClient(t, coreOpenInSequence(first, second))
	client.Submit(Request{TargetLine: 10})
	inFlight := first.request(t, 10)
	close(first.events)

	replayed := second.request(t, 10)
	if replayed.ID != inFlight.ID {
		t.Fatalf("retry changed request ID from %d to %d", inFlight.ID, replayed.ID)
	}
	second.reply(replayed)
	if reply := waitCoreReply(t, client); !reply.OK || reply.Items[0].LineNumber != 10 {
		t.Fatalf("restart did not recover the reply: %+v", reply)
	}
	client.Submit(Request{TargetLine: 99})
	second.request(t, 99)
	close(second.events)
	if reply := waitCoreReply(t, client); reply.OK || reply.Error == nil || !reply.Disconnected {
		t.Fatalf("second failure did not report a connection error: %+v", reply)
	}
}

func TestCoreRestartsIdleTransportWithoutResendingDeliveredRequest(t *testing.T) {
	first, second := newControlledCore(), newControlledCore()
	client := openTestClient(t, coreOpenInSequence(first, second))
	client.Submit(Request{TargetLine: 10})
	first.reply(first.request(t, 10))
	if reply := waitCoreReply(t, client); !reply.OK {
		t.Fatalf("first request failed: %+v", reply)
	}
	close(first.events)
	waitCoreSignal(t, second.opened)
	client.Submit(Request{TargetLine: 30})
	second.reply(second.request(t, 30))
	if reply := waitCoreReply(t, client); !reply.OK || reply.Items[0].LineNumber != 30 {
		t.Fatalf("reopened transport did not reply: %+v", reply)
	}
}

func TestCoreShutsDownWithOutstandingRequest(t *testing.T) {
	transport := newControlledCore()
	client := openTestClient(t, transport.open)
	client.Submit(Request{TargetLine: 10})
	transport.request(t, 10)
	done := make(chan struct{})
	go func() {
		client.Close()
		close(done)
	}()
	waitCoreSignal(t, done)
	waitCoreSignal(t, transport.closed)
}

func TestCoreCoalescesWhileOpeningTransport(t *testing.T) {
	transport := newControlledCore()
	opening, release := make(chan struct{}), make(chan struct{})
	client := openTestClient(t, func(ctx context.Context) (Transport, error) {
		close(opening)
		select {
		case <-release:
			return transport.open(ctx)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	client.Submit(Request{TargetLine: 10})
	waitCoreSignal(t, opening)
	client.Submit(Request{TargetLine: 30})
	close(release)
	transport.reply(transport.request(t, 30))
	if reply := waitCoreReply(t, client); !reply.OK || reply.Items[0].LineNumber != 30 {
		t.Fatalf("wrong reply: %+v", reply)
	}
}

type controlledCore struct {
	sent   chan Request
	events chan Response
	opened chan struct{}
	closed chan struct{}
}

func newControlledCore() *controlledCore {
	return &controlledCore{
		sent: make(chan Request, 4), events: make(chan Response, 4),
		opened: make(chan struct{}), closed: make(chan struct{}),
	}
}

func coreOpenInSequence(transports ...*controlledCore) TransportFactory {
	return func(ctx context.Context) (Transport, error) {
		p := transports[0]
		transports = transports[1:]
		return p.open(ctx)
	}
}

func (p *controlledCore) open(context.Context) (Transport, error) {
	close(p.opened)
	return p, nil
}

func (p *controlledCore) Send(req Request) error {
	p.sent <- req
	return nil
}

func (p *controlledCore) Replies() <-chan Response { return p.events }
func (p *controlledCore) Close()                   { close(p.closed) }

func (p *controlledCore) request(t *testing.T, line int) Request {
	t.Helper()
	select {
	case req := <-p.sent:
		if req.TargetLine != line || req.ID == 0 || req.ChoicePath == nil {
			t.Fatalf("got request %+v, want target line %d, ID and choice path", req, line)
		}
		return req
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for request at line %d", line)
		return Request{}
	}
}

func (p *controlledCore) reply(req Request) {
	p.events <- Response{Reply: Reply{ID: &req.ID, OK: true, CurrentIndex: 0,
		Items: []Item{{Kind: "line", Text: "台词", LineNumber: req.TargetLine}}}}
}

func waitCoreSignal(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for core transport")
	}
}

func waitCoreReply(t *testing.T, client *Client) Reply {
	t.Helper()
	var reply Reply
	waitCoreCondition(t, func() bool {
		var ok bool
		reply, ok = client.Poll()
		return ok
	})
	return reply
}

func waitCoreCondition(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for the preview core")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func openTestClient(t *testing.T, open TransportFactory) *Client {
	t.Helper()
	client := Start(open, nil, nil)
	t.Cleanup(client.Close)
	return client
}
