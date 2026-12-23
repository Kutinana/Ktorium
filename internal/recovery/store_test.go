package recovery

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	ktory "ktorium"
)

func TestCheckpointWorkerWritesLatestDraft(t *testing.T) {
	store := &Store{Dir: t.TempDir()}
	t.Cleanup(func() { store.Finish(false) })

	ticks := make(chan time.Time)
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		store.run(stop, ticks)
	}()
	t.Cleanup(func() {
		close(stop)
		<-done
	})

	want := Draft{Text: ": 海風", Dirty: true}
	store.Record(want)
	matches, err := filepath.Glob(filepath.Join(store.Dir, recoverySessionPrefix+"*", recoveryDraftName))
	if err != nil || len(matches) != 0 {
		t.Fatalf("draft present before the first timer tick: %v, %v", matches, err)
	}

	// The second tick is received only after the first checkpoint returns.
	ticks <- time.Time{}
	ticks <- time.Time{}
	matches, err = filepath.Glob(filepath.Join(store.Dir, recoverySessionPrefix+"*", recoveryDraftName))
	if err != nil || len(matches) != 1 {
		t.Fatalf("expected one checkpoint, got %v, %v", matches, err)
	}
	raw, err := os.ReadFile(matches[0])
	var got Draft
	if err != nil || json.Unmarshal(raw, &got) != nil || got != want {
		t.Fatalf("checkpoint = %q, err = %v, want %+v", raw, err, want)
	}
}

func TestCheckpointMaterializesOverlayPatch(t *testing.T) {
	const base = ": first\n: second\n: third"
	store := &Store{Dir: t.TempDir()}
	t.Cleanup(func() { store.Finish(false) })

	patch := ktory.TextPatch{
		Base:     base,
		Start:    0,
		End:      len(": first"),
		Text:     ": 海風first",
		HasPatch: true,
	}
	store.Record(Draft{Path: "script.ktr", Base: [32]byte{1}, Dirty: true, Patch: patch})
	latest, ok := store.Latest()
	if !ok || latest.Text != "" || !latest.Patch.HasPatch {
		t.Fatalf("Record should retain unmaterialized patch, got %+v (ok=%v)", latest, ok)
	}
	if err := store.Checkpoint(); err != nil {
		t.Fatal(err)
	}
	matches, err := filepath.Glob(filepath.Join(store.Dir, recoverySessionPrefix+"*", recoveryDraftName))
	if err != nil || len(matches) != 1 {
		t.Fatalf("expected one checkpoint, got %v, %v", matches, err)
	}
	raw, err := os.ReadFile(matches[0])
	var got Draft
	if err != nil || json.Unmarshal(raw, &got) != nil {
		t.Fatalf("read checkpoint: %q, err=%v", raw, err)
	}
	const want = ": 海風first\n: second\n: third"
	if got.Text != want || !got.Dirty || got.Path != "script.ktr" {
		t.Fatalf("checkpoint draft = %+v, want text %q", got, want)
	}
}
