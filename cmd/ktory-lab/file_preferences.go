package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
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
	text     string
	deadline time.Time
	tried    bool
}

func (a *lab) tickAutoSave(c *ui.Context) {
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
	if idle.doc != a.doc || idle.text != a.doc.Editor.Text {
		*idle = idleAutoSave{doc: a.doc, text: a.doc.Editor.Text, deadline: now.Add(idleAutoSaveDelay)}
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
	a.saveFile()
}

func (a *lab) canAutoSave() bool {
	return a.doc.Path != "" && a.doc.Dirty() && !a.files.selecting &&
		a.files.confirm == nil && a.client.marked == nil &&
		(a.files.notice == nil || !a.files.notice.conflict)
}

func (a *lab) autoSaveOnBlur() {
	if a.files.state.Settings.AutoSave != "blur" {
		return
	}
	if a.client.marked != nil && a.doc.Path != "" {
		a.files.saveAfterBlur = true
		return
	}
	if a.canAutoSave() {
		a.saveFile()
	}
}

const (
	scriptBackupLimit     = 20
	scriptBackupTimestamp = "20060102-150405"
)

type scriptBackupError struct{ error }

func scriptBackupFolder(root, path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	name := filepath.Base(absolute)
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	if runtime.GOOS == "windows" {
		absolute = strings.ToLower(absolute)
	}
	hash := sha256.Sum256([]byte(absolute))
	return filepath.Join(root, "backups", fmt.Sprintf("%s-%x", stem, hash[:4])), nil
}

func writeScriptBackup(root, path string, now time.Time) error {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return ktory.ErrNotText
	}
	old, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	dir, err := scriptBackupFolder(root, path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	names, err := listScriptBackups(dir)
	if err != nil {
		return err
	}
	timestamp := now.Format(scriptBackupTimestamp)
	if len(names) != 0 {
		latest := names[len(names)-1]
		previous, err := os.ReadFile(filepath.Join(dir, latest))
		if err != nil {
			return err
		}
		if bytes.Equal(old, previous) {
			return trimScriptBackups(dir, names)
		}
		// Keep the timestamp format and both versions if two saves land in
		// the same second or the system clock has been set back.
		latestTimestamp := strings.TrimSuffix(latest, ".ktr")
		if timestamp <= latestTimestamp {
			parsed, err := time.Parse(scriptBackupTimestamp, latestTimestamp)
			if err != nil {
				return err
			}
			timestamp = parsed.Add(time.Second).Format(scriptBackupTimestamp)
		}
	}
	name := timestamp + ".ktr"
	if err := publishScriptBackup(dir, name, old); err != nil {
		return err
	}
	return trimScriptBackups(dir, append(names, name))
}

func listScriptBackups(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.Type().IsRegular() || filepath.Ext(entry.Name()) != ".ktr" {
			continue
		}
		if _, err := time.Parse(scriptBackupTimestamp, strings.TrimSuffix(entry.Name(), ".ktr")); err == nil {
			names = append(names, entry.Name())
		}
	}
	slices.Sort(names)
	return names, nil
}

func trimScriptBackups(dir string, names []string) error {
	for _, name := range names[:max(0, len(names)-scriptBackupLimit)] {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func publishScriptBackup(dir, name string, old []byte) error {
	file, err := os.CreateTemp(dir, ".backup-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if _, err = file.Write(old); err != nil {
		return err
	}
	if err = file.Sync(); err != nil {
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(dir, name))
}

func backupsDirectory(root, path string) (string, error) {
	if path != "" {
		folder, err := scriptBackupFolder(root, path)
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
	return filepath.Join(dir, "KtoryLab"), nil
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
