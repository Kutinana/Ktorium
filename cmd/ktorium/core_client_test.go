package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCoreKeepsLatestRequestAndIgnoresStaleReply(t *testing.T) {
	transport := newControlledCore()
	client := testCoreClient(t, transport.open)
	client.submit(coreRequest{TargetLine: 10})
	inFlight := transport.request(t, 10)

	client.submit(coreRequest{TargetLine: 11})
	client.submit(coreRequest{TargetLine: 12})
	transport.reply(inFlight)
	latest := transport.request(t, 12)
	// A mismatched reply must also be ignored while the latest request is in flight.
	transport.reply(inFlight)
	if reply, ok := client.poll(); ok {
		t.Fatalf("received stale reply while the latest request was blocked: %+v", reply)
	}
	transport.reply(latest)
	reply := waitCoreReply(t, client)
	if !reply.OK || reply.Items[0].LineNumber != 12 || *reply.ID != 3 {
		t.Fatalf("wrong reply: %+v", reply)
	}

	if client.submit(coreRequest{TargetLine: 12, ChoicePath: []int{}}) {
		t.Fatal("duplicate request was scheduled")
	}
	client.submit(coreRequest{TargetLine: 13})
	transport.reply(transport.request(t, 13))
	waitCoreReply(t, client)
}

func TestCoreInvalidatesHeldReplyAndResubmitsSameRequest(t *testing.T) {
	transport := newControlledCore()
	client := testCoreClient(t, transport.open)
	req := coreRequest{TargetLine: 10}
	client.submit(req)
	inFlight := transport.request(t, 10)
	client.invalidate()
	if !client.submit(req) {
		t.Fatal("invalidated request could not be resubmitted")
	}
	transport.reply(inFlight)
	transport.reply(transport.request(t, 10))
	reply := waitCoreReply(t, client)
	if !reply.OK || *reply.ID != 3 {
		t.Fatalf("received invalidated reply: %+v", reply)
	}
	client.invalidate()
	if client.submit(req) {
		t.Fatal("already delivered request was scheduled")
	}
}

func TestCoreRestartsTransportOnceAndReplaysLatestRequest(t *testing.T) {
	first, second := newControlledCore(), newControlledCore()
	client := testCoreClient(t, coreOpenInSequence(first, second))
	client.submit(coreRequest{TargetLine: 10})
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
	client.submit(coreRequest{TargetLine: 99})
	second.request(t, 99)
	close(second.events)
	if reply := waitCoreReply(t, client); reply.OK || reply.Error == nil || !reply.disconnected {
		t.Fatalf("second failure did not report a connection error: %+v", reply)
	}
}

func TestCoreRestartsIdleTransportWithoutResendingDeliveredRequest(t *testing.T) {
	first, second := newControlledCore(), newControlledCore()
	client := testCoreClient(t, coreOpenInSequence(first, second))
	client.submit(coreRequest{TargetLine: 10})
	first.reply(first.request(t, 10))
	if reply := waitCoreReply(t, client); !reply.OK {
		t.Fatalf("first request failed: %+v", reply)
	}
	close(first.events)
	waitCoreSignal(t, second.opened)
	client.submit(coreRequest{TargetLine: 30})
	second.reply(second.request(t, 30))
	if reply := waitCoreReply(t, client); !reply.OK || reply.Items[0].LineNumber != 30 {
		t.Fatalf("reopened transport did not reply: %+v", reply)
	}
}

func TestCoreReportsErrorReplyAndRecoversOnNextRequest(t *testing.T) {
	client := realCoreClient(t)
	client.submit(coreRequest{Text: ": 台词", TargetLine: 1})
	if reply := waitCoreReply(t, client); !reply.OK || reply.Items[0].Text != "台词" {
		t.Fatalf("missing success before error: %+v", reply)
	}
	client.submit(coreRequest{Text: misplacedParagraphLanguage, TargetLine: 3})
	reply := waitCoreReply(t, client)
	if reply.OK || reply.disconnected || reply.Error == nil || reply.Error.Line != 4 || reply.Error.Column <= 0 {
		t.Fatalf("lost structured error: %+v", reply)
	}
	client.submit(coreRequest{Text: ": 恢复", TargetLine: 1})
	if reply := waitCoreReply(t, client); !reply.OK || reply.Items[0].Text != "恢复" {
		t.Fatalf("missing success after error: %+v", reply)
	}
}

func TestCoreShutsDownWithOutstandingRequest(t *testing.T) {
	transport := newControlledCore()
	client := testCoreClient(t, transport.open)
	client.submit(coreRequest{TargetLine: 10})
	transport.request(t, 10)
	done := make(chan struct{})
	go func() {
		client.close()
		close(done)
	}()
	waitCoreSignal(t, done)
	waitCoreSignal(t, transport.closed)
}

func TestCoreWASMRoundTripsLongJSONLine(t *testing.T) {
	client := realCoreClient(t)
	text := strings.Repeat("台词", 60_000)
	client.submit(coreRequest{TargetLine: 1, Text: ": " + text})
	reply := waitCoreReply(t, client)
	if !reply.OK || len(reply.Items) != 1 || reply.Items[0].Text != text {
		t.Fatalf("long JSON frame changed during the WASM round trip; error: %+v", reply.Error)
	}
}

func TestCoreNativeRoundTripsLongJSONAndDiagnostic(t *testing.T) {
	host := nativePreviewPath(t)
	client := testCoreClient(t, func(ctx context.Context) (coreTransport, error) {
		return (*draftRecovery)(nil).openNativeCore(ctx, host)
	})
	client.submit(coreRequest{Text: misplacedParagraphLanguage, TargetLine: 3})
	if reply := waitCoreReply(t, client); reply.OK || reply.disconnected || reply.Error == nil || reply.Error.Line != 4 {
		t.Fatalf("native helper lost the structured diagnostic: %+v", reply)
	}
	text := strings.Repeat("台词", 60_000)
	client.submit(coreRequest{TargetLine: 1, Text: ": " + text})
	if reply := waitCoreReply(t, client); !reply.OK || reply.Stage == nil || len(reply.Items) != 1 || reply.Items[0].Text != text {
		t.Fatalf("native helper did not round-trip the long preview, error: %+v", reply.Error)
	}
}

const coreLanguageScene = `@defaultLang: zh
: 台词
  @ja: 台詞です。
#choice
  * [请他上来]
    [@ja: "乗せる"]
    [@en: "Come aboard"]
    : 好
  * [说不用了]
    : 没关系`

func TestCoreWASMRoundTripsSecondaryLanguage(t *testing.T) {
	client := realCoreClient(t)
	request := coreRequest{Text: coreLanguageScene, TargetLine: 4}
	var sent []string
	for i, locale := range []*string{nil, new("ja"), nil} {
		request.SecondaryLocale = locale
		if !client.submit(request) {
			t.Fatalf("secondary language change %d was deduplicated", i)
		}
		reply := waitCoreReply(t, client)
		if !reply.OK || len(reply.Items) != 2 || !sameOptionalString(reply.SecondaryLocale, locale) {
			t.Fatalf("secondary locale not returned: %+v", reply)
		}
		var lineText, optionText *string
		if locale != nil {
			lineText, optionText = new("台詞です。"), new("乗せる")
		}
		options := reply.Items[1].Options
		if len(options) != 2 || !sameOptionalString(reply.Items[0].SecondaryText, lineText) ||
			!sameOptionalString(options[0].SecondaryText, optionText) || options[1].SecondaryText != nil {
			t.Fatalf("unexpected secondary translations: %+v", reply.Items)
		}
		wire, err := marshalCoreRequest(request)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(wire, &fields); err != nil {
			t.Fatal(err)
		}
		sent = append(sent, string(fields["secondaryLocale"]))
	}
	if !slices.Equal(sent, []string{"null", `"ja"`, "null"}) {
		t.Fatalf("secondaryLocale values on the wire = %v", sent)
	}
}

func TestCoreWASMRoundTripsFallbackLocale(t *testing.T) {
	client := realCoreClient(t)
	client.submit(coreRequest{Text: coreLanguageScene, TargetLine: 4, Locale: new("en")})
	reply := waitCoreReply(t, client)
	if !reply.OK || len(reply.Items) != 2 || len(reply.Items[1].Options) != 2 || reply.Locale != "en" ||
		reply.Items[0].ActualLocale != "zh" || reply.Items[0].RequestedLocale != "en" ||
		reply.Items[1].Options[0].ActualLocale != "en" || reply.Items[1].Options[0].RequestedLocale != "en" ||
		reply.Items[1].Options[1].ActualLocale != "zh" || reply.Items[1].Options[1].RequestedLocale != "en" {
		t.Fatalf("received incorrect actual or requested locales: %+v", reply)
	}
}

func TestCoreCoalescesWhileOpeningTransport(t *testing.T) {
	transport := newControlledCore()
	opening, release := make(chan struct{}), make(chan struct{})
	client := testCoreClient(t, func(ctx context.Context) (coreTransport, error) {
		close(opening)
		select {
		case <-release:
			return transport.open(ctx)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	client.submit(coreRequest{TargetLine: 10})
	waitCoreSignal(t, opening)
	client.submit(coreRequest{TargetLine: 30})
	close(release)
	transport.reply(transport.request(t, 30))
	if reply := waitCoreReply(t, client); !reply.OK || reply.Items[0].LineNumber != 30 {
		t.Fatalf("wrong reply: %+v", reply)
	}
}

func testCoreClient(t *testing.T, open coreTransportFactory) *coreClient {
	t.Helper()
	client := startCoreClient(open, nil, nil)
	t.Cleanup(client.close)
	return client
}

type controlledCore struct {
	sent   chan coreRequest
	events chan coreResponse
	opened chan struct{}
	closed chan struct{}
}

func newControlledCore() *controlledCore {
	return &controlledCore{
		sent: make(chan coreRequest, 4), events: make(chan coreResponse, 4),
		opened: make(chan struct{}), closed: make(chan struct{}),
	}
}

func coreOpenInSequence(transports ...*controlledCore) coreTransportFactory {
	return func(ctx context.Context) (coreTransport, error) {
		p := transports[0]
		transports = transports[1:]
		return p.open(ctx)
	}
}

func (p *controlledCore) open(context.Context) (coreTransport, error) {
	close(p.opened)
	return p, nil
}

func (p *controlledCore) send(req coreRequest) error {
	p.sent <- req
	return nil
}

func (p *controlledCore) replies() <-chan coreResponse { return p.events }
func (p *controlledCore) close()                       { close(p.closed) }

func (p *controlledCore) request(t *testing.T, line int) coreRequest {
	t.Helper()
	select {
	case req := <-p.sent:
		if req.TargetLine != line || req.ID == 0 || req.ChoicePath == nil {
			t.Fatalf("got request %+v, want target line %d, ID and choice path", req, line)
		}
		return req
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for request at line %d", line)
		return coreRequest{}
	}
}

func (p *controlledCore) reply(req coreRequest) {
	p.events <- coreResponse{reply: coreReply{ID: &req.ID, OK: true, CurrentIndex: 0,
		Items: []coreItem{{Kind: "line", Text: "台词", LineNumber: req.TargetLine}}}}
}

func waitCoreSignal(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for core transport")
	}
}

func waitCoreReply(t *testing.T, client *coreClient) coreReply {
	t.Helper()
	var reply coreReply
	waitCoreCondition(t, func() bool {
		var ok bool
		reply, ok = client.poll()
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
