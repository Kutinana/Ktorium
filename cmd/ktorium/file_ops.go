package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/egoist/mygo"
	ktory "ktorium"
	"ktorium/internal/history"
)

type fileDialogs interface {
	Open(mygo.OpenDialogOptions) ([]string, error)
	Save(mygo.SaveDialogOptions) (string, error)
}

type scriptBackupError struct{ error }

type fileController struct {
	transfer           transferDialog
	newProject         newProjectDialog
	translationPreview  translationImportPreviewDialog
	translationReport   translationImportReportDialog
	translationRecovery translationRecoveryState
	saveProjectCSVFile  func(path, text string) error
	openQueue          []string
	state              fileState
	location           string
	dialogs            fileDialogs
	selecting          bool
	themeOverride      bool
	close              func()
	allowedUnreadable  os.FileInfo
	confirm            *fileConfirmation
	notice             *fileNotice
	toast              fileToast
	idleSave           idleAutoSave
	saveAfterBlur      bool
	autoSavePaused     bool
	autoSavePausedAt   time.Time
}

type fileConfirmation struct {
	Title, Detail, Primary string
	Discard                bool
	run, cancel            func()
	recoveryDiscard        func()
}

type fileAnswer uint8

const (
	fileCancel fileAnswer = iota
	fileDiscard
	fileProceed
)

type fileNotice struct {
	Text        string
	Error       bool
	Actions     []fileNoticeAction
	Dismissible bool
	conflict    bool
	missing     bool
	exportError bool
	onDismiss   func()
}

type fileNoticeAction struct {
	Label string
	Run   func()
}

type fileToast struct {
	Text          string
	Until         time.Time
	Hold          time.Duration
	Actions       []fileNoticeAction
	Valid         func() bool
	aboveSettings bool
}

func (a *lab) fileName() string {
	if a.doc.Path == "" {
		return messages().FileUntitled()
	}
	return filepath.Base(a.doc.Path)
}

func (a *lab) requestNew() {
	a.confirmFileChange(func() {
		a.files.state.keepLine(a.doc.Path, fileCursorLine(a.doc.Editor))
		a.replaceDocument(ktory.NewDocument(), 0, false)
	})
}

func (a *lab) requestOpen() {
	a.confirmFileChange(func() {
		a.chooseFile(false, func(path string, err error) {
			if err != nil {
				a.showFileToast(openErrorMessage(err))
			} else if path != "" {
				a.openFilePath(path, false)
			}
		})
	})
}

func (a *lab) requestRecent(path string) {
	if a.files.selecting || a.files.confirm != nil {
		return
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		a.removeMissingRecent(path)
		return
	}
	a.confirmFileChange(func() { a.openFilePath(path, true) })
}

func (a *lab) queueOpenFiles(paths ...string) {
	a.files.openQueue = append(a.files.openQueue, paths...)
	a.ui.Invalidate()
}

func (a *lab) requestFileDrop(paths []string) {
	if a.transferBlocked() {
		return
	}
	var script string
	var resources []string
	for _, path := range paths {
		if strings.EqualFold(filepath.Ext(path), ".ktr") && !isProjectFolder(path) {
			if script == "" {
				script = path
			}
		} else {
			resources = append(resources, path)
		}
	}
	openResources := func() {
		if len(resources) > 0 {
			a.scanImport(resources, true)
		}
	}
	if script == "" || sameFilePath(script, a.doc.Path) {
		openResources()
		return
	}
	a.confirmFileChange(func() {
		before := a.doc
		a.openFilePath(script, false)
		if a.doc != before {
			openResources()
		}
	})
}

func (a *lab) requestFileClose() bool {
	if a.files.newProject.open {
		a.dismissNewProject()
		return false
	}
	if a.files.transfer.open {
		a.dismissTransfer()
		return false
	}
	a.doc.Editor.FinishWritingInput()
	if a.files.selecting || a.files.confirm != nil {
		return false
	}
	if a.doc.Dirty() {
		a.confirmFileChange(func() {
			a.persistFileState()
			a.finishRecovery(false)
			if a.files.close != nil {
				a.files.close()
			}
		})
		return false
	}
	a.persistFileState()
	a.finishRecovery(false)
	return true
}

func (a *lab) confirmFileChange(run func()) {
	if a.files.selecting || a.files.confirm != nil {
		return
	}
	a.doc.Editor.FinishWritingInput()
	if !a.doc.Dirty() {
		run()
		return
	}
	title := messages().FileSaveQuestion(a.fileName())
	if a.doc.Path == "" {
		title = messages().FileSaveUntitledQuestion()
	}
	a.files.confirm = &fileConfirmation{
		Title: title, Detail: messages().FileDiscardChangesDetail(), Primary: messages().CommandFileSave(), Discard: true, run: run,
	}
	a.ui.Invalidate()
}

func (a *lab) answerFileConfirmation(answer fileAnswer) {
	prompt := a.files.confirm
	if prompt == nil || answer == fileCancel && prompt.recoveryDiscard != nil {
		return
	}
	a.files.confirm = nil
	a.ui.Invalidate()
	switch answer {
	case fileCancel:
		if prompt.cancel != nil {
			prompt.cancel()
		}
	case fileProceed:
		if !prompt.Discard {
			prompt.run()
			return
		}
		a.saveCurrent(func(saved bool) {
			if saved {
				prompt.run()
			}
		})
	case fileDiscard:
		if prompt.recoveryDiscard != nil {
			prompt.recoveryDiscard()
		} else if prompt.Discard {
			prompt.run()
		}
	}
}

func (a *lab) openFilePath(path string, recent bool) {
	doc, err := ktory.OpenDocument(path)
	if err != nil {
		if recent && errors.Is(err, os.ErrNotExist) {
			a.removeMissingRecent(path)
		} else {
			a.showFileToast(openErrorMessage(err))
		}
		return
	}
	a.files.state.keepLine(a.doc.Path, fileCursorLine(a.doc.Editor))
	a.replaceDocument(doc, a.files.state.recentLine(doc.Path), true)
}

func (a *lab) replaceDocument(doc *ktory.Document, line int, remember bool) {
	before := a.doc.Editor
	from, to := before.SelectedTranslationLanguages()
	e := doc.Editor
	e.UseLiveProjection()
	restoreTranslationPreferences(e, from, to)
	e.SetMode(before.Mode)
	placeFileCursor(e, line)
	a.selectProjectDocument(doc)
	a.doc = doc
	a.rememberProjectDocument(doc)
	before.SetTextObserver(nil)
	before.SetTextPatchObserver(nil)
	a.recovery.watch(doc)
	a.recovery.clear()
	a.leaveAssetPage()
	a.applyEditingSettings()
	a.files.notice, a.files.toast = nil, fileToast{}
	a.files.allowedUnreadable = nil
	a.client.marked, a.textEventTime = nil, time.Time{}
	a.paper, a.dragging = paper{search: &a.search}, false
	a.paperRef.Focus()
	a.resetPreview()
	from, to = e.TranslationLanguages()
	a.setTranslationPreview(e.Mode == ktory.TranslationMode, from, to, a.fileNow())
	if remember {
		a.files.state.recordFile(doc.Path, fileCursorLine(e))
	}
	a.persistFileState()
	a.ui.Invalidate()
}

func fileCursorLine(e *ktory.Editor) int {
	if block, ok := e.CursorBlock(); ok {
		return max(1, block.LineIndex+1)
	}
	return 0
}

func placeFileCursor(e *ktory.Editor, line int) {
	if line == 0 {
		for _, block := range e.Blocks {
			if block.Line.IsBeat() && !block.Draft {
				if pos := previewBlockStart(block); pos.Block != 0 {
					e.SetCursor(pos, false)
					return
				}
			}
		}
		return
	}
	index := min(line, len(e.Script.Lines)) - 1
	if pos := manuscriptPosition(e, index); pos.Block != 0 {
		e.SetCursor(pos, false)
		return
	}
	// A line removed outside the editor (or hidden in this view) can only
	// restore to a nearby visible field.
	nearest, distance := ktory.Position{}, len(e.Script.Lines)+1
	for _, block := range e.Blocks {
		delta := max(block.LineIndex-index, index-block.LineIndex)
		if delta < distance {
			if pos := previewBlockStart(block); pos.Block != 0 {
				nearest, distance = pos, delta
			}
		}
	}
	if nearest.Block != 0 {
		e.SetCursor(nearest, false)
	}
}

func (a *lab) removeMissingRecent(path string) {
	a.files.state.removeRecent(path)
	a.persistFileState()
	a.showFileToast(messages().FileMissingRecent(filepath.Base(path)))
}

func (a *lab) clearRecent() {
	a.files.state.Recent = nil
	a.persistFileState()
	a.ui.Invalidate()
}

func (a *lab) revealFile() {
	if a.window != nil && a.doc.Path != "" {
		mygo.Shell.ShowItemInFolder(a.doc.Path)
	}
}

func (a *lab) saveFile() {
	if a.files.confirm == nil && !a.files.selecting {
		a.saveCurrent(func(bool) {})
	}
}

func (a *lab) saveAs() {
	if a.files.confirm == nil && !a.files.selecting {
		a.doc.Editor.FinishWritingInput()
		a.chooseSavePath(func(bool) {})
	}
}

func (a *lab) saveCurrent(done func(bool)) {
	a.saveCurrentWithOrigin(done, false)
}

func (a *lab) saveCurrentWithOrigin(done func(bool), automatic bool) {
	a.doc.Editor.FinishWritingInput()
	if a.doc.Path == "" {
		a.chooseSavePath(done)
		return
	}
	if !a.doc.Dirty() {
		a.recovery.clear()
		done(true)
		return
	}
	a.checkExternalFile()
	if notice := a.files.notice; notice != nil && notice.conflict {
		done(false)
		return
	}
	if !a.doc.Dirty() {
		a.recovery.clear()
		done(true)
		return
	}
	done(a.writeFile("", a.saveFile, automatic))
}

func (a *lab) chooseSavePath(done func(bool)) {
	a.chooseFile(true, func(path string, err error) {
		if err != nil {
			a.showSaveError(err, a.saveAs)
			done(false)
			return
		}
		if path == "" {
			done(false)
			return
		}
		if filepath.Ext(path) == "" {
			path += ".ktr"
		}
		retry := func() { a.retrySavePath(path) }
		done(a.writeSaveAs(path, retry))
	})
}

func (a *lab) retrySavePath(path string) {
	a.writeSaveAs(path, func() { a.retrySavePath(path) })
}

func (a *lab) writeSaveAs(path string, retry func()) bool {
	if absolute, err := filepath.Abs(path); err == nil && sameFilePath(absolute, a.doc.Path) {
		a.checkExternalFile()
		if a.files.notice != nil && a.files.notice.conflict {
			return false
		}
		if !a.doc.Dirty() {
			a.recovery.clear()
			return true
		}
	}
	return a.writeFile(path, retry, false)
}

func (a *lab) writeFile(path string, retry func(), automatic bool) bool {
	if a.files.state.Settings.Backup && (a.window != nil || a.files.location != "") {
		target := path
		if target == "" {
			target = a.doc.Path
		}
		root, err := a.settingsDirectory()
		if err == nil {
			err = history.WriteBackup(root, target, a.fileNow(), automatic)
			// The history may have changed even when the script write fails.
			if sameFilePath(target, a.doc.Path) {
				a.settingsPage.history.refreshList()
			}
		}
		if err != nil {
			a.showSaveError(scriptBackupError{err}, retry)
			return false
		}
	}
	var err error
	if path == "" {
		err = a.doc.Save()
	} else {
		err = a.doc.SaveAs(path)
	}
	if err != nil {
		a.showSaveError(err, retry)
		return false
	}
	a.selectProjectDocument(a.doc)
	if path != "" {
		a.refreshProjectFiles(false)
	}
	a.rememberProjectDocument(a.doc)
	a.recovery.watch(a.doc)
	a.recovery.clear()
	a.files.notice = nil
	a.files.allowedUnreadable = nil
	a.files.state.recordFile(a.doc.Path, fileCursorLine(a.doc.Editor))
	a.settingsPage.history.refreshList()
	a.persistFileState()
	a.ui.Invalidate()
	return true
}

func (a *lab) showSaveError(err error, retry func()) {
	a.showFileSaveError(err, retry, a.saveAs)
}

func (a *lab) showFileSaveError(err error, retry, chooseAgain func()) {
	a.files.notice = &fileNotice{Text: saveErrorMessage(err), Error: true, Dismissible: true,
		Actions: []fileNoticeAction{{messages().FileRetry(), retry}, {messages().CommandFileSaveAs(), chooseAgain}}}
	a.ui.Invalidate()
}

func (a *lab) chooseFile(save bool, done func(string, error)) {
	filters := []mygo.FileFilter{
		{Name: messages().FileScriptFilter(), Extensions: []string{"ktr"}},
		{Name: messages().FileAllFilter(), Extensions: []string{"*"}},
	}
	if save {
		a.pickFile(messages().FileSaveAsTitle(), a.fileName(), filters, done)
	} else {
		a.pickFile(messages().FileOpenTitle(), "", filters, done)
	}
}

// An empty suggested name selects an open dialog.
func (a *lab) pickFile(title, fileName string, filters []mygo.FileFilter, done func(string, error)) {
	a.pickPath(mygo.OpenDialogOptions{Title: title, Filters: filters}, fileName, done)
}

func (a *lab) pickPath(options mygo.OpenDialogOptions, fileName string, done func(string, error)) {
	a.pickPaths(options, fileName, func(paths []string, err error) {
		if len(paths) == 0 {
			done("", err)
			return
		}
		done(paths[0], err)
	})
}

func (a *lab) pickPaths(options mygo.OpenDialogOptions, fileName string, done func([]string, error)) {
	dialogs := a.files.dialogs
	if dialogs == nil {
		if a.window == nil {
			done(nil, nil)
			return
		}
		dialogs = mygo.Dialog
	}
	dir := a.files.state.LastDirectory
	if a.project.workspace != nil && (options.Directory || a.doc.Path == "") {
		dir = a.project.workspace.Root()
	} else if a.doc.Path != "" {
		dir = filepath.Dir(a.doc.Path)
	}
	if dir == "" {
		dir, _ = mygo.App.Path(mygo.PathDocuments)
	}
	if options.DefaultPath != "" {
		dir = options.DefaultPath
	}
	parent := a.window
	options.Parent, options.DefaultPath = parent, dir
	a.files.selecting = true
	choose := func() ([]string, error) {
		if fileName != "" {
			path, err := dialogs.Save(mygo.SaveDialogOptions{Parent: parent, Title: options.Title, Filters: options.Filters,
				DefaultPath: filepath.Join(dir, fileName), CreateDirectories: true})
			return []string{path}, err
		}
		return dialogs.Open(options)
	}
	complete := func(paths []string, err error) {
		a.files.selecting = false
		done(paths, err)
		a.ui.Invalidate()
	}
	if parent == nil {
		complete(choose())
		return
	}
	go func() {
		defer a.recovery.recoverPanic("file dialog")
		path, err := choose()
		mygo.RunOnMain(func() {
			defer a.recovery.recoverPanic("file dialog completion")
			complete(path, err)
		})
	}()
}

func (a *lab) checkExternalFile() {
	if a.doc.Path == "" || a.files.selecting || a.files.transfer.open || a.files.newProject.open {
		return
	}
	defer func() { a.recovery.capture(a.doc) }()
	external, err := a.doc.ReadExternal()
	if errors.Is(err, os.ErrNotExist) {
		if !a.doc.Missing {
			a.doc.Missing = true
			a.files.notice = &fileNotice{
				Text: messages().FileMissingOnDisk(a.fileName()), Dismissible: true, missing: true,
				Actions: []fileNoticeAction{{messages().CommandFileSave(), a.saveFile}, {messages().CommandFileSaveAs(), a.saveAs}},
			}
			a.ui.Invalidate()
		}
		return
	}
	if err != nil && (external == nil || !a.doc.Dirty()) {
		switch {
		case !a.doc.Dirty():
			a.showFileToast(openErrorMessage(err))
		case !a.acceptedUnreadableFile():
			a.showExternalConflict(messages().FileExternalReadError(a.fileName()))
		}
		return
	}
	if external == nil {
		if notice := a.files.notice; notice != nil && (notice.missing || notice.conflict) {
			a.files.notice = nil
			a.ui.Invalidate()
		}
		return
	}
	if !a.doc.Dirty() {
		a.replaceDocument(external, fileCursorLine(a.doc.Editor), false)
		a.showFileToast(messages().FileExternalReloaded())
		return
	}
	a.showExternalConflict(messages().FileExternalConflict(a.fileName()))
}

func (a *lab) showExternalConflict(message string) {
	a.files.notice = &fileNotice{
		Text: message, conflict: true,
		Actions: []fileNoticeAction{{messages().FileReload(), a.requestExternalReload}, {messages().FileKeepChanges(), a.keepLocalChanges}},
	}
	a.ui.Invalidate()
}

func (a *lab) acceptedUnreadableFile() bool {
	allowed := a.files.allowedUnreadable
	if allowed == nil {
		return false
	}
	info, err := os.Stat(a.doc.Path)
	if err != nil || !os.SameFile(info, allowed) || info.Size() != allowed.Size() ||
		!info.ModTime().Equal(allowed.ModTime()) {
		a.files.allowedUnreadable = nil
		return false
	}
	return true
}

func (a *lab) requestExternalReload() {
	if a.files.confirm != nil || a.files.selecting {
		return
	}
	a.files.confirm = &fileConfirmation{
		Title: messages().FileReloadQuestion(), Primary: messages().FileReload(), run: a.reloadExternalFile,
	}
	a.ui.Invalidate()
}

func (a *lab) reloadExternalFile() {
	doc, err := ktory.OpenDocument(a.doc.Path)
	if err != nil {
		a.checkExternalFile()
		a.showFileToast(openErrorMessage(err))
		return
	}
	a.replaceDocument(doc, fileCursorLine(a.doc.Editor), false)
	a.showFileToast(messages().FileExternalReloaded())
}

func (a *lab) keepLocalChanges() {
	doc, err := a.doc.ReadExternal()
	if err != nil && doc == nil {
		info, statError := os.Stat(a.doc.Path)
		if statError != nil || !info.Mode().IsRegular() {
			a.checkExternalFile()
			a.showFileToast(openErrorMessage(err))
			return
		}
		a.files.allowedUnreadable = info
	} else {
		a.files.allowedUnreadable = nil
		if doc != nil {
			a.doc.KeepEditsAgainst(doc)
			a.recovery.watch(a.doc)
		}
	}
	a.files.notice = nil
	a.files.idleSave = idleAutoSave{}
	a.ui.Invalidate()
}

func (a *lab) fileNow() time.Time {
	if a.window != nil {
		return time.Now()
	}
	return a.now
}

func (a *lab) showFileToast(message string) {
	a.showFileToastFor(message, 2500*time.Millisecond)
}

func (a *lab) showFileToastFor(message string, hold time.Duration) {
	a.files.toast = fileToast{Text: message, Hold: hold}
	a.ui.Invalidate()
}

func openErrorMessage(err error) string {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return messages().FileOpenMissing()
	case errors.Is(err, os.ErrPermission):
		return messages().FileOpenPermission()
	case errors.Is(err, ktory.ErrNotText):
		return messages().FileOpenBinary()
	default:
		return messages().FileOpenError()
	}
}

func saveErrorMessage(err error) string {
	var backupError scriptBackupError
	if errors.As(err, &backupError) {
		return messages().BackupWriteError()
	}
	switch {
	case errors.Is(err, syscall.EBUSY), errors.Is(err, syscall.ETXTBSY),
		runtime.GOOS == "windows" && (errors.Is(err, syscall.Errno(32)) || errors.Is(err, syscall.Errno(33))):
		return messages().FileSaveBusy()
	case errors.Is(err, os.ErrPermission):
		return messages().FileSavePermission()
	case errors.Is(err, os.ErrNotExist):
		return messages().FileSaveFolderMissing()
	case errors.Is(err, syscall.ENOSPC), runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(112)):
		return messages().FileSaveDiskFull()
	case errors.Is(err, ktory.ErrNotText):
		return messages().FileSaveNotFile()
	default:
		return messages().FileSaveError()
	}
}
