package main

import (
	"log"
	"path/filepath"

	ktory "ktorium"
	"ktorium/internal/recovery"
)

type draftRecovery struct {
	store recovery.Store
}

func (r *draftRecovery) watch(doc *ktory.Document) {
	if r == nil || r.store.Dir == "" {
		return
	}
	path, base := doc.Path, doc.SavedTextDigest()
	doc.Editor.SetTextPatchObserver(func(patch ktory.TextPatch) {
		text := ""
		if !patch.HasPatch {
			text = patch.Base
		}
		r.store.Record(recovery.Draft{Path: path, Text: text, Base: base, Dirty: doc.Dirty(), Patch: patch})
	})
}

func (r *draftRecovery) start() func() {
	return r.store.Start()
}

func (r *draftRecovery) capture(doc *ktory.Document) {
	if r == nil || r.store.Dir == "" {
		return
	}
	current, observed := r.store.Latest()
	if observed && current.Path == doc.Path && doc.Editor.TextEquals(current.FullText()) && current.Dirty == doc.Dirty() {
		return
	}
	r.watch(doc)
}

func (r *draftRecovery) clear() {
	if r != nil {
		r.store.Clear()
	}
}

// recoverPanic is deferred at execution boundaries while the editor may still
// have partially updated state. Capture recover here so the guarded panic is
// identified before passing it to the store.
func (r *draftRecovery) recoverPanic(where string) {
	value := recover()
	if value == nil {
		return
	}
	if r == nil {
		panic(value)
	}
	r.store.Crash(where, value, func() (string, error) {
		settings, err := defaultSettingsDirectory()
		return filepath.Join(settings, "recovery"), err
	})
}

func (a *lab) finishRecovery(keep bool) {
	if keep && a.recovery != nil {
		if _, observed := a.recovery.store.Latest(); observed {
			a.recovery.capture(a.doc)
		}
	}
	a.doc.Editor.SetTextObserver(nil)
	a.doc.Editor.SetTextPatchObserver(nil)
	if a.recovery != nil {
		a.recovery.store.Finish(keep)
	}
}

func (a *lab) promptRecovery() {
	if a.recovery == nil {
		return
	}
	store := &a.recovery.store
	draft := store.ClaimAbandoned()
	if draft == nil {
		return
	}
	a.files.confirm = &fileConfirmation{
		Title: messages().RecoveryQuestion(), Primary: messages().RecoveryRestore(), recoveryDiscard: func() {
			if err := draft.Release(true); err != nil {
				log.Printf("discard recovery draft: %v", err)
				a.showFileToast(messages().RecoveryDiskError())
				return
			}
			a.promptRecovery()
		},
		run: func() {
			doc := draft.Restore()
			a.replaceDocument(doc, 0, doc.Path != "")
			if doc.Dirty() {
				if err := store.Checkpoint(); err != nil {
					log.Printf("preserve recovered draft: %v", err)
					draft.Release(false)
					a.showFileToast(messages().RecoveryDiskError())
					return
				}
			}
			if err := draft.Release(true); err != nil {
				log.Printf("clear previous recovery draft: %v", err)
				a.showFileToast(messages().RecoveryDiskError())
			}
		},
	}
}
