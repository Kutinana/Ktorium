package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
)

func TestPreviewSessionDebouncesTypingAndFollowsBeatChanges(t *testing.T) {
	a, tt := openTestLab(t, ": Alpha\n: Beta", 1080)
	client := &coreClient{wake: make(chan struct{}, 1)}
	a.previewSession = previewSession{client: client, started: true}
	tt.Frame()
	first := client.latest()
	if first == nil || first.TargetLine != 1 {
		t.Fatalf("initial request = %+v", first)
	}
	place(t, a, tt, 0, ktory.BodyField, -1)
	if client.latest() != first {
		t.Fatal("moving within the beat sent another request")
	}
	tt.Type("!")
	tt.Advance(200 * time.Millisecond)
	tt.Type("?")
	tt.Advance(249 * time.Millisecond)
	if client.latest() != nil || !a.preview.waiting {
		t.Fatal("an intermediate text edit was sent before the quiet period")
	}
	tt.Advance(time.Millisecond)
	if got := client.latest(); got == nil || got.TargetLine != 1 || got.Text != ": Alpha!?\n: Beta" {
		t.Fatalf("debounced request = %+v", got)
	}
	tt.Type("+")
	place(t, a, tt, 1, ktory.BodyField, 0)
	if got := client.latest(); got == nil || got.TargetLine != 2 || got.Text != ": Alpha!?+\n: Beta" {
		t.Fatalf("moving to another beat didn't send the unsaved source immediately: %+v", got)
	}
	a.applyPreviewAction(previewAction{advance: true}, tt.Now())
	if got := client.latest(); got == nil || got.ExtraSteps != 1 {
		t.Fatalf("continuation request = %+v", got)
	}
	a.applyPreviewAction(previewAction{choiceLine: 8}, tt.Now())
	if got := client.latest(); got == nil || got.ExtraSteps != 2 || len(got.ChoicePath) != 1 || got.ChoicePath[0] != 8 {
		t.Fatalf("choice request = %+v", got)
	}
	place(t, a, tt, 1, ktory.BodyField, 1)
	if got := client.latest(); got == nil || got.ExtraSteps != 0 || len(got.ChoicePath) != 0 {
		t.Fatalf("resuming editor follow kept preview continuation: %+v", got)
	}
}

func TestPreviewSessionFollowsDraftExitWithTheSameCursorPosition(t *testing.T) {
	a, tt := openTestLab(t, "=== Watch ===\n  : Inside", 1080)
	client := &coreClient{wake: make(chan struct{}, 1)}
	a.previewSession = previewSession{client: client, started: true}
	place(t, a, tt, 1, ktory.BodyField, -1)
	first := client.latest()
	if first == nil || first.EntryBlock == nil || *first.EntryBlock != "Watch" {
		t.Fatalf("initial section request = %+v", first)
	}
	tt.Key(0, ui.KeyEnter)
	cursor := a.doc.Editor.Cursor
	if client.latest() != first {
		t.Fatal("an in-section draft changed the request")
	}
	tt.Key(ui.Shift, ui.KeyTab)
	if a.doc.Editor.Cursor != cursor {
		t.Fatal("exiting the section did not keep the draft cursor")
	}
	if got := client.latest(); got == nil || got.EntryBlock != nil || got.TargetLine != 2 || got.Text != first.Text {
		t.Fatalf("request after exiting the section = %+v", got)
	}
}
