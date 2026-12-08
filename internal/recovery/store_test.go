package recovery

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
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
