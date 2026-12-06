package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCoreKeepsLatestRequestAndIgnoresStaleReply(t *testing.T) {
	client, dir := testCoreClient(t, "gated")
	client.submit(coreRequest{TargetLine: 10})
	waitCoreRequestCount(t, dir, 1)

	client.submit(coreRequest{TargetLine: 11})
	client.submit(coreRequest{TargetLine: 12})
	releaseCoreReply(t, dir, 10)
	waitCoreRequestCount(t, dir, 2)
	if reply, ok := client.poll(); ok {
		t.Fatalf("received stale reply while the latest request was blocked: %+v", reply)
	}
	releaseCoreReply(t, dir, 12)
	reply := waitCoreReply(t, client)
	if !reply.OK || reply.Items[0].LineNumber != 12 || *reply.ID != 3 {
		t.Fatalf("wrong reply: %+v", reply)
	}

	if client.submit(coreRequest{TargetLine: 12, ChoicePath: []int{}}) {
		t.Fatal("duplicate request was scheduled")
	}
	client.submit(coreRequest{TargetLine: 13})
	releaseCoreReply(t, dir, 13)
	waitCoreReply(t, client)
	if got := coreRequestLines(t, dir); !slices.Equal(got, []int{10, 12, 13}) {
		t.Fatalf("sent target lines %v", got)
	}
}

func TestCoreInvalidatesHeldReplyAndResubmitsSameRequest(t *testing.T) {
	client, dir := testCoreClient(t, "gated")
	req := coreRequest{TargetLine: 10}
	client.submit(req)
	waitCoreRequestCount(t, dir, 1)
	client.invalidate()
	if !client.submit(req) {
		t.Fatal("invalidated request could not be resubmitted")
	}
	releaseCoreReply(t, dir, 10)
	reply := waitCoreReply(t, client)
	if !reply.OK || *reply.ID != 3 {
		t.Fatalf("received invalidated reply: %+v", reply)
	}
	client.invalidate()
	if client.submit(req) {
		t.Fatal("already delivered request was scheduled")
	}
	if got := coreRequestLines(t, dir); !slices.Equal(got, []int{10, 10}) {
		t.Fatalf("sent target lines %v", got)
	}
}

func TestCoreRestartsChildOnceAndReplaysLatestRequest(t *testing.T) {
	client, dir := testCoreClient(t, "restart")
	client.submit(coreRequest{TargetLine: 10})
	if reply := waitCoreReply(t, client); !reply.OK || reply.Items[0].LineNumber != 10 {
		t.Fatalf("restart did not recover the reply: %+v", reply)
	}
	client.submit(coreRequest{TargetLine: 99})
	if reply := waitCoreReply(t, client); reply.OK || reply.Error == nil {
		t.Fatalf("second exit did not report an error: %+v", reply)
	}
	if got := coreRequestLines(t, dir); !slices.Equal(got, []int{10, 10, 99}) {
		t.Fatalf("sent target lines %v", got)
	}
}

func TestCoreRestartsIdleChildWithoutResendingDeliveredRequest(t *testing.T) {
	dir := t.TempDir()
	open := fakeCoreProcess(t, dir, "idle-exit")
	var starts atomic.Int32
	client := startCoreClient(func(ctx context.Context) (coreTransport, error) {
		starts.Add(1)
		return open(ctx)
	}, nil)
	t.Cleanup(client.close)
	client.submit(coreRequest{TargetLine: 10})
	if reply := waitCoreReply(t, client); !reply.OK {
		t.Fatalf("first request failed: %+v", reply)
	}
	releaseCoreReply(t, dir, 10)
	waitCoreCondition(t, func() bool { return starts.Load() == 2 })
	client.submit(coreRequest{TargetLine: 30})
	if reply := waitCoreReply(t, client); !reply.OK || reply.Items[0].LineNumber != 30 {
		t.Fatalf("new process did not reply: %+v", reply)
	}
	if got := coreRequestLines(t, dir); !slices.Equal(got, []int{10, 30}) {
		t.Fatalf("sent target lines %v", got)
	}
}

func TestCoreReportsErrorReplyAndRecoversOnNextRequest(t *testing.T) {
	client, _ := testCoreClient(t, "reply")
	client.submit(coreRequest{TargetLine: 10})
	if reply := waitCoreReply(t, client); !reply.OK || reply.Items[0].Text != "台词" {
		t.Fatalf("missing success before error: %+v", reply)
	}
	client.submit(coreRequest{TargetLine: 20})
	reply := waitCoreReply(t, client)
	if reply.OK || reply.Error == nil || reply.Error.Line != 20 || reply.Error.Column != 3 {
		t.Fatalf("lost structured error: %+v", reply)
	}
	client.submit(coreRequest{TargetLine: 30})
	if reply := waitCoreReply(t, client); !reply.OK || reply.Items[0].LineNumber != 30 {
		t.Fatalf("missing success after error: %+v", reply)
	}
}

func TestCoreShutsDownWhileChildIsExecuting(t *testing.T) {
	client, dir := testCoreClient(t, "gated")
	client.submit(coreRequest{TargetLine: 10})
	waitCoreRequestCount(t, dir, 1)
	done := make(chan struct{})
	go func() {
		client.close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		releaseCoreReply(t, dir, 10)
		t.Fatal("cancel did not stop the child")
	}
}

func TestCoreHostSearchOrder(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "mygo", "dist", "ktory-lab")
	name := "ktory-core-host"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if path := findCoreHost(app); path != "" {
		t.Fatalf("found unavailable core: %q", path)
	}
	fallback := filepath.Join(root, "core-host-rs", "target", "release", name)
	besideApp := filepath.Join(filepath.Dir(app), name)
	for _, path := range []string{fallback, besideApp} {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0755); err != nil {
			t.Fatal(err)
		}
		if got := findCoreHost(app); got != path {
			t.Fatalf("host path = %q, want %q", got, path)
		}
	}
}

func TestCoreProcessDrainsLongJSONLines(t *testing.T) {
	client, _ := testCoreClient(t, "text")
	source := strings.Repeat("台词\n", 50_000)
	client.submit(coreRequest{TargetLine: 10, Text: source})
	if reply := waitCoreReply(t, client); !reply.OK || reply.Items[0].Text != source {
		t.Fatal("long JSON frame changed during the pipe round trip")
	}
}

func TestCoreProcessRoundTripsSecondaryLanguage(t *testing.T) {
	client, dir := testCoreClient(t, "languages")
	request := coreRequest{TargetLine: 10}
	for i, locale := range []*string{nil, new("ja"), nil} {
		request.SecondaryLocale = locale
		if !client.submit(request) {
			t.Fatalf("secondary language change %d was deduplicated", i)
		}
		reply := waitCoreReply(t, client)
		if !reply.OK || !sameOptionalString(reply.SecondaryLocale, locale) {
			t.Fatalf("secondary locale not returned: %+v", reply)
		}
		var lineText, optionText *string
		if locale != nil {
			lineText, optionText = new("台詞です。"), new("乗せる")
		}
		options := reply.Items[1].Options
		if !sameOptionalString(reply.Items[0].SecondaryText, lineText) ||
			!sameOptionalString(options[0].SecondaryText, optionText) || options[1].SecondaryText != nil {
			t.Fatalf("unexpected secondary translations: %+v", reply.Items)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "requests"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		var wire map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &wire); err != nil {
			t.Fatal(err)
		}
		got = append(got, string(wire["secondaryLocale"]))
	}
	if !slices.Equal(got, []string{"null", `"ja"`, "null"}) {
		t.Fatalf("secondaryLocale values sent on the wire = %v", got)
	}
}

func TestCoreProcessRoundTripsFallbackLocale(t *testing.T) {
	client, _ := testCoreClient(t, "languages")
	client.submit(coreRequest{TargetLine: 10, Locale: new("en")})
	reply := waitCoreReply(t, client)
	if !reply.OK || reply.Locale != "en" || reply.Items[0].ActualLocale != "zh" ||
		reply.Items[0].RequestedLocale != "en" || reply.Items[1].Options[0].ActualLocale != "en" ||
		reply.Items[1].Options[0].RequestedLocale != "en" || reply.Items[1].Options[1].ActualLocale != "zh" ||
		reply.Items[1].Options[1].RequestedLocale != "en" {
		t.Fatalf("received incorrect actual or requested locales: %+v", reply)
	}
}

func TestCoreCoalescesWhileOpeningTransport(t *testing.T) {
	dir := t.TempDir()
	open := fakeCoreProcess(t, dir, "reply")
	opening, release := make(chan struct{}), make(chan struct{})
	var opened atomic.Bool
	client := startCoreClient(func(ctx context.Context) (coreTransport, error) {
		if opened.CompareAndSwap(false, true) {
			close(opening)
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return open(ctx)
	}, nil)
	t.Cleanup(client.close)
	client.submit(coreRequest{TargetLine: 10})
	select {
	case <-opening:
	case <-time.After(5 * time.Second):
		t.Fatal("client did not start opening its transport")
	}
	client.submit(coreRequest{TargetLine: 30})
	close(release)
	if reply := waitCoreReply(t, client); !reply.OK || reply.Items[0].LineNumber != 30 {
		t.Fatalf("wrong reply: %+v", reply)
	}
	if got := coreRequestLines(t, dir); !slices.Equal(got, []int{30}) {
		t.Fatalf("sent target lines %v", got)
	}
}

func testCoreClient(t *testing.T, mode string) (*coreClient, string) {
	t.Helper()
	dir := t.TempDir()
	client := startCoreClient(fakeCoreProcess(t, dir, mode), nil)
	t.Cleanup(client.close)
	return client, dir
}

func fakeCoreProcess(t *testing.T, dir, mode string) coreTransportFactory {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return coreProcess(executable, "-test.run=^TestFakeCoreProcess$", "--", "ktory-fake-core", mode, dir)
}

func TestFakeCoreProcess(t *testing.T) {
	n := slices.Index(os.Args, "--")
	if n < 0 || len(os.Args) != n+4 || os.Args[n+1] != "ktory-fake-core" {
		return
	}
	mode, dir := os.Args[n+2], os.Args[n+3]
	input := bufio.NewReader(os.Stdin)
	output := json.NewEncoder(os.Stdout)
	for {
		wire, err := input.ReadBytes('\n')
		if err != nil {
			os.Exit(0)
		}
		var req coreRequest
		if err := json.Unmarshal(wire, &req); err != nil || req.ChoicePath == nil || req.ID == 0 {
			os.Exit(12)
		}
		log, err := os.OpenFile(filepath.Join(dir, "requests"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			os.Exit(13)
		}
		if _, err := log.Write(wire); err != nil {
			os.Exit(14)
		}
		_ = log.Close()
		if mode == "restart" {
			marker, err := os.OpenFile(filepath.Join(dir, "first-start"), os.O_CREATE|os.O_EXCL, 0600)
			if err == nil {
				_ = marker.Close()
				os.Exit(15)
			}
			if req.TargetLine == 99 {
				os.Exit(16)
			}
		}
		if mode == "gated" {
			// A mismatched reply arriving even while the latest request is
			// in flight must be ignored, without retiring that request.
			stale := req.ID + 100
			_ = output.Encode(coreReply{ID: &stale, OK: true, CurrentIndex: -1})
			awaitFakeCoreRelease(dir, req.TargetLine)
		}
		reply := coreReply{ID: &req.ID, OK: true, CurrentIndex: 0, Locale: "zh", Languages: []string{"zh", "ja"},
			Items: []coreItem{{Kind: "line", Text: "台词", LineNumber: req.TargetLine}}}
		if req.TargetLine == 20 {
			reply = coreReply{ID: &req.ID, CurrentIndex: -1, Error: &coreError{Line: 20, Column: 3, Message: "缺少右括号"}}
		}
		if mode == "text" {
			reply.Items[0].Text = req.Text
		}
		if mode == "history" {
			reply.CurrentIndex = 1
			reply.Items = []coreItem{
				{Kind: "line", Text: "远处有一点微光。", LineNumber: 8},
				{Kind: "line", Text: req.Text, LineNumber: 9},
			}
			if req.Text == "invalid" {
				reply = coreReply{ID: &req.ID, CurrentIndex: -1,
					Error: &coreError{Line: 9, Column: 1, Message: "标签括号未关闭"}}
			}
		}
		if mode == "paragraph-error" && req.Text == misplacedParagraphLanguage {
			reply = coreReply{ID: &req.ID, CurrentIndex: -1,
				Error: &coreError{Line: 4, Column: 3, Message: "语言声明只能放在段落开头"}}
		}
		if mode == "languages" && reply.OK {
			reply.Languages = []string{"zh", "ja", "en"}
			if req.Locale != nil {
				reply.Locale = *req.Locale
			}
			reply.Items[0].ActualLocale = "zh"
			reply.Items[0].RequestedLocale = reply.Locale
			choice := coreItem{Kind: "choice", LineNumber: req.TargetLine + 1, Options: []coreOption{
				{LineNumber: req.TargetLine + 2, Text: "请他上来", ActualLocale: reply.Locale, RequestedLocale: reply.Locale, Chosen: true, CanSelect: true},
				{LineNumber: req.TargetLine + 3, Text: "说不用了", ActualLocale: "zh", RequestedLocale: reply.Locale, CanSelect: true},
			}}
			if req.SecondaryLocale != nil && *req.SecondaryLocale == "ja" && reply.Locale != "ja" {
				reply.SecondaryLocale = req.SecondaryLocale
				reply.Items[0].SecondaryText = new("台詞です。")
				choice.Options[0].SecondaryText = new("乗せる")
			}
			reply.Items = append(reply.Items, choice)
		}
		if err := output.Encode(reply); err != nil {
			os.Exit(17)
		}
		if mode == "idle-exit" && req.TargetLine == 10 {
			awaitFakeCoreRelease(dir, req.TargetLine)
			os.Exit(18)
		}
	}
}

func awaitFakeCoreRelease(dir string, line int) {
	path := filepath.Join(dir, fmt.Sprint(line))
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func coreRequestLines(t *testing.T, dir string) []int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "requests"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var lines []int
	for line := range strings.SplitSeq(string(data), "\n") {
		var req coreRequest
		if json.Unmarshal([]byte(line), &req) == nil {
			lines = append(lines, req.TargetLine)
		}
	}
	return lines
}

func waitCoreRequestCount(t *testing.T, dir string, count int) {
	t.Helper()
	waitCoreCondition(t, func() bool { return len(coreRequestLines(t, dir)) >= count })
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

func releaseCoreReply(t *testing.T, dir string, line int) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, fmt.Sprint(line)), nil, 0600); err != nil {
		t.Fatal(err)
	}
}

func waitCoreCondition(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for the fake core")
		}
		time.Sleep(2 * time.Millisecond)
	}
}
