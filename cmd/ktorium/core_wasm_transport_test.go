package main

import (
	"context"
	"testing"
	"time"
)

func TestEmbeddedCoreWASM(t *testing.T) {
	if _, err := embeddedCoreWASM(); err != nil {
		t.Fatal(err)
	}
}

func TestWASMTransportOrdersRepliesAndCloses(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	transport, err := coreWASM(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(transport.Close)
	for _, id := range []uint64{1, 2} {
		err := transport.Send(coreRequest{ID: id, Text: ": 你好", TargetLine: 1, ChoicePath: []int{}})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []uint64{1, 2} {
		select {
		case response := <-transport.Replies():
			reply := response.Reply
			if response.Err != nil || !reply.OK || reply.ID == nil || *reply.ID != id {
				t.Fatalf("reply %d = %+v, error %v", id, reply, response.Err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}

	transport.Close()
	if _, ok := <-transport.Replies(); ok {
		t.Fatal("closing the transport left the replies channel open")
	}
	if transport.Send(coreRequest{}) == nil {
		t.Fatal("closed transport accepted a request")
	}
}
