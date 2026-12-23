// Package recovery checkpoints unsaved drafts and claims them after a crash.
package recovery

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	ktory "ktorium"
	"ktorium/internal/filelock"
)

const (
	recoveryInterval      = 20 * time.Second
	recoveryDraftName     = "draft.json"
	recoverySessionPrefix = "session-"
)

// A Draft is the text and disk identity observed on the editor thread.
// When Patch.HasPatch is true, Text may be empty until materialized during
// Checkpoint, Finish, or Crash.
type Draft struct {
	Path  string            `json:"path,omitempty"`
	Text  string            `json:"text"`
	Base  [sha256.Size]byte `json:"base"`
	Dirty bool              `json:"dirty"`
	Patch ktory.TextPatch   `json:"-"`
}

// FullText returns the complete UTF-8 source text of the draft, materializing
// any active-beat overlay patch on demand.
func (d Draft) FullText() string {
	if d.Patch.HasPatch {
		return d.Patch.Materialize()
	}
	return d.Text
}

// Store owns crash recovery for an editor session. Set Dir before starting it.
type Store struct {
	Dir string
	// A crashing worker can read this immutable snapshot while the UI waits for it.
	latest atomic.Pointer[Draft]

	mu      sync.Mutex
	session string
	unlock  func()
	stored  *Draft
}

// Record replaces the immutable snapshot read by the checkpoint and panic workers.
func (r *Store) Record(draft Draft) {
	r.latest.Store(&draft)
}

// Latest returns a copy of the current draft.
func (r *Store) Latest() (Draft, bool) {
	draft := r.latest.Load()
	if draft == nil {
		return Draft{}, false
	}
	return *draft, true
}

// Start checkpoints drafts until the returned stop function is called.
func (r *Store) Start() func() {
	if r.Dir == "" {
		return func() {}
	}
	ticker := time.NewTicker(recoveryInterval)
	stop := make(chan struct{})
	go r.run(stop, ticker.C)
	return func() {
		close(stop)
		ticker.Stop()
	}
}

func (r *Store) run(stop <-chan struct{}, ticks <-chan time.Time) {
	defer func() { r.Crash("recovery checkpoint", recover(), nil) }()
	for {
		select {
		case <-stop:
			return
		case <-ticks:
			if err := r.Checkpoint(); err != nil {
				log.Printf("recovery checkpoint: %v", err)
			}
		}
	}
}

// Clear removes the currently checkpointed draft.
func (r *Store) Clear() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.clearDraft(); err != nil {
		log.Printf("clear recovery draft: %v", err)
	}
}

func (r *Store) clearDraft() error {
	if r.session != "" {
		if err := removeRecoveryDraft(r.session); err != nil {
			return err
		}
	}
	r.stored = nil
	return nil
}

func removeRecoveryDraft(session string) error {
	err := os.Remove(filepath.Join(session, recoveryDraftName))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Finish releases the session lock and leaves a recoverable draft if requested.
func (r *Store) Finish(keep bool) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if keep && r.Dir != "" {
		if err := r.writeDraft(r.latest.Load()); err != nil {
			log.Printf("write recovery draft before shutdown: %v", err)
		}
	} else {
		if err := r.clearDraft(); err != nil {
			log.Printf("clear recovery draft: %v", err)
			keep = true
		}
	}
	r.latest.Store(nil)
	r.stored = nil
	if r.unlock != nil {
		r.unlock()
		if !keep {
			removeEmptyRecoverySession(r.session)
		}
		r.session, r.unlock = "", nil
	}
}

// Checkpoint persists changed unsaved text or removes the checkpoint once the draft is clean.
func (r *Store) Checkpoint() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	draft := r.latest.Load()
	if draft == nil || draft == r.stored {
		return nil
	}
	if !draft.Dirty {
		if r.stored != nil {
			return r.clearDraft()
		}
		return nil
	}
	return r.writeDraft(draft)
}

// writeDraft is called with mu held. The session lock remains held until
// exit so another running instance only offers abandoned drafts.
func (r *Store) writeDraft(draft *Draft) error {
	if draft == nil {
		return nil
	}
	if r.session == "" {
		if err := os.MkdirAll(r.Dir, 0o700); err != nil {
			return err
		}
		session, err := os.MkdirTemp(r.Dir, recoverySessionPrefix)
		if err != nil {
			return err
		}
		file, err := os.OpenFile(filepath.Join(session, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			removeEmptyRecoverySession(session)
			return err
		}
		unlock, err := filelock.Lock(file)
		if err != nil {
			file.Close()
			removeEmptyRecoverySession(session)
			return err
		}
		r.session, r.unlock = session, unlock
	}
	payload := *draft
	if payload.Patch.HasPatch {
		payload.Text = payload.Patch.Materialize()
		payload.Patch = ktory.TextPatch{}
	}
	raw, err := json.Marshal(&payload)
	if err != nil {
		return err
	}
	if err := ktory.WriteTextFile(filepath.Join(r.session, recoveryDraftName), string(raw)); err != nil {
		return err
	}
	r.stored = draft
	return nil
}

func removeEmptyRecoverySession(session string) {
	_ = os.Remove(filepath.Join(session, "lock"))
	_ = os.Remove(session)
}

// Crash persists the latest draft and panic report before terminating. Callers
// must capture the panic value directly inside their deferred guard.
func (r *Store) Crash(where string, value any, fallbackDir func() (string, error)) {
	if value == nil {
		return
	}
	if r == nil {
		panic(value)
	}
	stack := debug.Stack()
	draft := r.latest.Load()
	r.mu.Lock()
	if r.Dir != "" {
		if err := r.writeDraft(draft); err != nil {
			log.Printf("write emergency recovery draft: %v", err)
		}
	}
	report := fmt.Sprintf("%s %s: %v\n%s", time.Now().Format(time.RFC3339), where, value, stack)
	if err := r.writeCrashLog(report, fallbackDir); err != nil {
		log.Printf("write crash log: %v\n%s", err, report)
	}
	os.Exit(1)
}

func (r *Store) writeCrashLog(report string, fallbackDir func() (string, error)) error {
	dir := r.Dir
	if dir == "" {
		if fallbackDir == nil {
			return os.ErrInvalid
		}
		var err error
		dir, err = fallbackDir()
		if err != nil {
			return err
		}
	}
	dir = filepath.Join(dir, "crashes")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "crash-*.log")
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := file.WriteString(report); err != nil {
		return err
	}
	return file.Sync()
}

// A Claim owns a lock on an abandoned draft until Release is called.
type Claim struct {
	Draft
	session string
	file    *os.File
}

// Release unlocks the draft and optionally removes it from disk.
func (d *Claim) Release(remove bool) error {
	var err error
	if remove {
		err = removeRecoveryDraft(d.session)
	}
	d.file.Close()
	if remove && err == nil {
		removeEmptyRecoverySession(d.session)
	}
	return err
}

// ClaimAbandoned locks the most recent unsaved draft left by another session.
func (r *Store) ClaimAbandoned() *Claim {
	if r == nil || r.Dir == "" {
		return nil
	}
	entries, err := os.ReadDir(r.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		log.Printf("read recovery directory: %v", err)
		return nil
	}
	type session struct {
		path string
		at   time.Time
	}
	var sessions []session
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), recoverySessionPrefix) {
			continue
		}
		path := filepath.Join(r.Dir, entry.Name())
		if info, err := os.Stat(filepath.Join(path, recoveryDraftName)); err == nil {
			sessions = append(sessions, session{path, info.ModTime()})
		}
	}
	slices.SortFunc(sessions, func(a, b session) int { return b.at.Compare(a.at) })
	for _, s := range sessions {
		draft, err := claimRecoveryDraft(s.path)
		if err != nil {
			log.Printf("read recovery draft: %v", err)
		}
		if draft != nil {
			return draft
		}
	}
	return nil
}

func claimRecoveryDraft(session string) (*Claim, error) {
	file, err := os.OpenFile(filepath.Join(session, "lock"), os.O_RDWR, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	locked, err := filelock.Try(file)
	if err != nil || !locked {
		file.Close()
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(session, recoveryDraftName))
	draft := &Claim{session: session, file: file}
	if err == nil {
		err = json.Unmarshal(raw, &draft.Draft)
	}
	if err != nil || !draft.Dirty {
		draft.Release(err == nil)
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
		return nil, err
	}
	return draft, nil
}

// Restore opens the original only if it still matches the draft or its base.
func (draft Draft) Restore() *ktory.Document {
	if draft.Path != "" {
		if original, err := ktory.OpenDocument(draft.Path); err == nil &&
			(original.Editor.Text == draft.Text || original.SavedTextDigest() == draft.Base) {
			original.RestoreSnapshot(draft.Text)
			return original
		}
	}
	return ktory.NewRecoveredDocument(draft.Text)
}
