package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"ktorium/internal/preview"
)

func TestCoreReportsErrorReplyAndRecoversOnNextRequest(t *testing.T) {
	client := realCoreClient(t)
	client.submit(coreRequest{Text: ": 台词", TargetLine: 1})
	if reply := waitCoreReply(t, client); !reply.OK || reply.Items[0].Text != "台词" {
		t.Fatalf("missing success before error: %+v", reply)
	}
	client.submit(coreRequest{Text: misplacedParagraphLanguage, TargetLine: 3})
	reply := waitCoreReply(t, client)
	if reply.OK || reply.Disconnected || reply.Error == nil || reply.Error.Line != 4 || reply.Error.Column <= 0 {
		t.Fatalf("lost structured error: %+v", reply)
	}
	client.submit(coreRequest{Text: ": 恢复", TargetLine: 1})
	if reply := waitCoreReply(t, client); !reply.OK || reply.Items[0].Text != "恢复" {
		t.Fatalf("missing success after error: %+v", reply)
	}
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
	if reply := waitCoreReply(t, client); reply.OK || reply.Disconnected || reply.Error == nil || reply.Error.Line != 4 {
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
		wire, err := json.Marshal(request)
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

func testCoreClient(t *testing.T, open coreTransportFactory) *coreClient {
	t.Helper()
	client := startCoreClient(open, nil, nil)
	t.Cleanup(client.close)
	return client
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

// A zero client keeps the same request bookkeeping without starting a worker.
func newPreviewTestClient() *coreClient { return &coreClient{new(preview.Client)} }

func (c *coreClient) latest() *coreRequest { return c.Latest() }

func coreWASM(parent context.Context) (coreTransport, error) {
	return (*draftRecovery)(nil).openCoreWASM(parent)
}
