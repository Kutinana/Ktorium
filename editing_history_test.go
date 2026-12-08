package ktory

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestEditorHistoryBounded(t *testing.T) {
	const (
		editCount  = 2000
		checkpoint = 800
	)
	line := "alice: " + strings.Repeat("a", 248) + "\n"
	e := NewEditor(strings.Repeat(line, 400)) // 100 KiB
	start := time.Unix(1, 0)
	liveHeap := func() uint64 {
		runtime.GC()
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		return stats.HeapAlloc
	}
	baseline := liveHeap()
	previousLen, previousHeap := 0, uint64(0)
	for i := 0; i < editCount; i++ {
		e.Type("x", start.Add(time.Duration(i)*time.Second))
		if len(e.past) > editorHistorySteps {
			t.Fatalf("undo history after %d edits has %d snapshots", i+1, len(e.past))
		}
		if i+1 == checkpoint {
			previousLen, previousHeap = len(e.past), liveHeap()
		}
	}
	finalHeap := liveHeap()
	t.Logf("after %d edits: %d snapshots, %.2f MiB live heap\nafter %d edits: %d snapshots, %.2f MiB live heap",
		checkpoint, previousLen, float64(previousHeap)/(1<<20), editCount, len(e.past), float64(finalHeap)/(1<<20))
	if finalHeap > baseline+editorHistoryBytes+8<<20 || finalHeap > previousHeap+4<<20 {
		t.Fatalf("live heap grew beyond the snapshot budget: baseline=%d checkpoint=%d final=%d", baseline, previousHeap, finalHeap)
	}
	if len(e.past) < 2 || len(e.past) > previousLen+1 {
		t.Fatalf("undo history failed to stabilize: checkpoint=%d final=%d", previousLen, len(e.past))
	}
	if got := strings.Count(e.Text, "x"); got != editCount {
		t.Fatalf("source contains %d of %d edits", got, editCount)
	}
	latest := e.Text
	steps := len(e.past)
	for range steps {
		if !e.Undo() {
			t.Fatal("could not restore the next retained undo entry")
		}
	}
	if e.CanUndo() || strings.Count(e.Text, "x") != editCount-steps {
		t.Fatal("undo did not stop at the oldest retained edit")
	}
	for e.Redo() {
	}
	if e.Text != latest {
		t.Fatal("redo failed to restore the latest text")
	}
}

func TestEditorHistorySelectionReplacementAtStepLimit(t *testing.T) {
	e := NewEditor("alice: first\nbob: second")
	for range editorHistorySteps {
		e.Paste("x")
	}
	first := Position{Block: e.SourceLineID(0), Field: BodyField, Offset: 1}
	last := Position{Block: e.SourceLineID(1), Field: BodyField, Offset: 2}
	e.SetCursor(first, false)
	e.SetCursor(last, true)
	before := e.Text
	e.Paste("replacement")
	if e.Text == before || len(e.past) != editorHistorySteps {
		t.Fatalf("selection replacement must be one history step at capacity, got %d entries", len(e.past))
	}
	if !e.Undo() || e.Text != before || e.Anchor != first || e.Cursor != last {
		t.Fatal("undo did not restore the text and cross-field selection together")
	}
}
