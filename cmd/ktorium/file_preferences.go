package main

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/history"
)

func startupDocumentWithSettings(requested string, state fileState, sample string) (*ktory.Document, error) {
	if state.Settings.Startup != "blank" {
		return startupDocument(requested, state.LastPath, sample)
	}
	if requested == "" {
		return ktory.NewDocument(), nil
	}
	doc, err := ktory.OpenDocument(requested)
	if err != nil {
		return ktory.NewDocument(), err
	}
	return doc, nil
}

const idleAutoSaveDelay = 2 * time.Second

type idleAutoSave struct {
	doc      *ktory.Document
	revision uint64
	deadline time.Time
	tried    bool
}

func (a *lab) tickAutoSave(c *ui.Context) {
	if a.files.transfer.open || a.files.newProject.open {
		return
	}
	a.updateHistoryAutoSave(c.Now())
	if a.files.autoSavePaused {
		return
	}
	if a.files.saveAfterBlur && a.client.marked == nil {
		a.files.saveAfterBlur = false
		a.autoSaveOnBlur()
	}
	idle := &a.files.idleSave
	if a.files.state.Settings.AutoSave != "idle" || a.doc.Path == "" || !a.doc.Dirty() {
		*idle = idleAutoSave{}
		return
	}
	now := c.Now()
	if idle.doc != a.doc || idle.revision != a.doc.Editor.TextRevision() {
		*idle = idleAutoSave{doc: a.doc, revision: a.doc.Editor.TextRevision(), deadline: now.Add(idleAutoSaveDelay)}
	}
	if idle.tried || !a.canAutoSave() {
		return
	}
	if delay := idle.deadline.Sub(now); delay > 0 {
		c.After(delay)
		return
	}
	// A failed attempt leaves the same retry action as a failed manual save.
	idle.tried = true
	a.saveCurrentWithOrigin(func(bool) {}, true)
}

func (a *lab) canAutoSave() bool {
	return a.doc.Path != "" && a.doc.Dirty() && !a.files.selecting && !a.files.transfer.open && !a.files.newProject.open &&
		a.files.confirm == nil && a.client.marked == nil && !a.historyDetailOpen() &&
		(a.files.notice == nil || !a.files.notice.conflict)
}

func (a *lab) autoSaveOnBlur() {
	if a.files.state.Settings.AutoSave != "blur" || a.historyDetailOpen() {
		return
	}
	if a.client.marked != nil && a.doc.Path != "" {
		a.files.saveAfterBlur = true
		return
	}
	if a.canAutoSave() {
		a.saveCurrentWithOrigin(func(bool) {}, true)
	}
}

func (a *lab) updateHistoryAutoSave(now time.Time) {
	f := &a.files
	if a.historyDetailOpen() {
		if !f.autoSavePaused {
			f.autoSavePaused, f.autoSavePausedAt = true, now
		}
		return
	}
	if f.autoSavePaused {
		if !f.idleSave.deadline.IsZero() {
			f.idleSave.deadline = f.idleSave.deadline.Add(max(0, now.Sub(f.autoSavePausedAt)))
		}
		f.autoSavePaused, f.autoSavePausedAt = false, time.Time{}
	}
}

func backupsDirectory(root, path string) (string, error) {
	if path != "" {
		folder, err := history.BackupFolder(root, path)
		if err != nil {
			return "", err
		}
		info, err := os.Stat(folder)
		if err == nil && info.IsDir() {
			return folder, nil
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	folder := filepath.Join(root, "backups")
	return folder, os.MkdirAll(folder, 0o700)
}

func (a *lab) settingsDirectory() (string, error) {
	if a.files.location != "" {
		return filepath.Dir(a.files.location), nil
	}
	return defaultSettingsDirectory()
}

func defaultSettingsDirectory() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Ktorium"), nil
}

func (a *lab) openBackups() {
	if a.window == nil {
		return
	}
	root, err := a.settingsDirectory()
	if err == nil {
		root, err = backupsDirectory(root, a.doc.Path)
	}
	if err != nil || mygo.Shell.OpenPath(root) != nil {
		a.showFileToast(messages().BackupFolderError())
	}
}

func (a *lab) openSettingsFolder() {
	if a.window == nil {
		return
	}
	dir, err := a.settingsDirectory()
	if err == nil {
		err = os.MkdirAll(dir, 0o700)
	}
	if err != nil || mygo.Shell.OpenPath(dir) != nil {
		a.showFileToast(messages().SettingsFolderError())
	}
}
