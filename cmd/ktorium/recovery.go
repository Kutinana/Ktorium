package main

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
)

const (
	recoveryInterval      = 20 * time.Second
	recoveryDraftName     = "draft.json"
	recoverySessionPrefix = "session-"
)

type recoveryDraft struct {
	Path  string            `json:"path,omitempty"`
	Text  string            `json:"text"`
	Base  [sha256.Size]byte `json:"base"`
	Dirty bool              `json:"dirty"`
}

type draftRecovery struct {
	dir string
	// Only the owner thread reads Document and Editor fields. A crashing
	// worker can read this immutable snapshot even if the UI is awaiting it.
	latest atomic.Pointer[recoveryDraft]

	mu      sync.Mutex
	session string
	unlock  func()
	stored  *recoveryDraft
}

func (r *draftRecovery) watch(doc *ktory.Document) {
	if r == nil || r.dir == "" {
		return
	}
	path, base := doc.Path, doc.SavedTextDigest()
	doc.Editor.SetTextObserver(func(text string) {
		r.latest.Store(&recoveryDraft{Path: path, Text: text, Base: base, Dirty: doc.Dirty()})
	})
}

func (r *draftRecovery) start() func() {
	if r.dir == "" {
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

func (r *draftRecovery) run(stop <-chan struct{}, ticks <-chan time.Time) {
	defer r.recoverPanic("recovery checkpoint")
	for {
		select {
		case <-stop:
			return
		case <-ticks:
			if err := r.checkpoint(); err != nil {
				log.Printf("recovery checkpoint: %v", err)
			}
		}
	}
}

func (r *draftRecovery) capture(doc *ktory.Document) {
	if r == nil || r.dir == "" {
		return
	}
	current := r.latest.Load()
	if current != nil && current.Path == doc.Path && current.Text == doc.Editor.Text && current.Dirty == doc.Dirty() {
		return
	}
	r.watch(doc)
}

func (r *draftRecovery) clear() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.clearDraft(); err != nil {
		log.Printf("clear recovery draft: %v", err)
	}
}

func (r *draftRecovery) clearDraft() error {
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

func (r *draftRecovery) finish(keep bool) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if keep && r.dir != "" {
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

func (a *lab) finishRecovery(keep bool) {
	if keep && a.recovery != nil && a.recovery.latest.Load() != nil {
		a.recovery.capture(a.doc)
	}
	a.doc.Editor.SetTextObserver(nil)
	a.recovery.finish(keep)
}

func (r *draftRecovery) checkpoint() error {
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
func (r *draftRecovery) writeDraft(draft *recoveryDraft) error {
	if draft == nil {
		return nil
	}
	if r.session == "" {
		if err := os.MkdirAll(r.dir, 0o700); err != nil {
			return err
		}
		session, err := os.MkdirTemp(r.dir, recoverySessionPrefix)
		if err != nil {
			return err
		}
		file, err := os.OpenFile(filepath.Join(session, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			removeEmptyRecoverySession(session)
			return err
		}
		unlock, err := lockScriptHistoryFile(file)
		if err != nil {
			file.Close()
			removeEmptyRecoverySession(session)
			return err
		}
		r.session, r.unlock = session, unlock
	}
	raw, err := json.Marshal(draft)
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

// recoverPanic is deferred at execution boundaries. An unexpected panic can
// leave editor invariants halfway updated, so persist before exiting.
func (r *draftRecovery) recoverPanic(where string) {
	value := recover()
	if value == nil {
		return
	}
	if r == nil {
		panic(value)
	}
	stack := debug.Stack()
	draft := r.latest.Load()
	r.mu.Lock()
	if r.dir != "" {
		if err := r.writeDraft(draft); err != nil {
			log.Printf("write emergency recovery draft: %v", err)
		}
	}
	report := fmt.Sprintf("%s %s: %v\n%s", time.Now().Format(time.RFC3339), where, value, stack)
	if err := r.writeCrashLog(report); err != nil {
		log.Printf("write crash log: %v\n%s", err, report)
	}
	os.Exit(1)
}

func (r *draftRecovery) writeCrashLog(report string) error {
	dir := r.dir
	if dir == "" {
		settings, err := defaultSettingsDirectory()
		if err != nil {
			return err
		}
		dir = filepath.Join(settings, "recovery")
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

type abandonedDraft struct {
	recoveryDraft
	session string
	file    *os.File
}

func (d *abandonedDraft) release(remove bool) error {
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

func (r *draftRecovery) abandonedDraft() *abandonedDraft {
	if r == nil || r.dir == "" {
		return nil
	}
	entries, err := os.ReadDir(r.dir)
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
		path := filepath.Join(r.dir, entry.Name())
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

func claimRecoveryDraft(session string) (*abandonedDraft, error) {
	file, err := os.OpenFile(filepath.Join(session, "lock"), os.O_RDWR, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	locked, err := tryLockRecoveryFile(file)
	if err != nil || !locked {
		file.Close()
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(session, recoveryDraftName))
	draft := &abandonedDraft{session: session, file: file}
	if err == nil {
		err = json.Unmarshal(raw, &draft.recoveryDraft)
	}
	if err != nil || !draft.Dirty {
		draft.release(err == nil)
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
		return nil, err
	}
	return draft, nil
}

func (a *lab) promptRecovery() {
	recovery := a.recovery
	draft := recovery.abandonedDraft()
	if draft == nil {
		return
	}
	a.files.confirm = &fileConfirmation{
		Title: messages().RecoveryQuestion(), Primary: messages().RecoveryRestore(), recoveryDiscard: func() {
			if err := draft.release(true); err != nil {
				log.Printf("discard recovery draft: %v", err)
				a.showFileToast(messages().RecoveryDiskError())
				return
			}
			a.promptRecovery()
		},
		run: func() {
			doc := restoredDocument(draft.recoveryDraft)
			a.replaceDocument(doc, 0, doc.Path != "")
			if doc.Dirty() {
				if err := recovery.checkpoint(); err != nil {
					log.Printf("preserve recovered draft: %v", err)
					draft.release(false)
					a.showFileToast(messages().RecoveryDiskError())
					return
				}
			}
			if err := draft.release(true); err != nil {
				log.Printf("clear previous recovery draft: %v", err)
				a.showFileToast(messages().RecoveryDiskError())
			}
		},
	}
}

func restoredDocument(draft recoveryDraft) *ktory.Document {
	if draft.Path != "" {
		if original, err := ktory.OpenDocument(draft.Path); err == nil &&
			(original.Editor.Text == draft.Text || original.SavedTextDigest() == draft.Base) {
			original.RestoreSnapshot(draft.Text)
			return original
		}
	}
	return ktory.NewRecoveredDocument(draft.Text)
}
