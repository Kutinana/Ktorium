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
	ktory "ktory-lab"
)

type fileDialogs interface {
	Open(mygo.OpenDialogOptions) ([]string, error)
	Save(mygo.SaveDialogOptions) (string, error)
}

type fileController struct {
	state             fileState
	location          string
	dialogs           fileDialogs
	selecting         bool
	themeOverride     bool
	close             func()
	allowedUnreadable os.FileInfo
	confirm           *fileConfirmation
	notice            *fileNotice
	toast             fileToast
	idleSave          idleAutoSave
	saveAfterBlur     bool
}

type fileConfirmation struct {
	Title, Detail, Primary string
	Discard                bool
	run                    func()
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
}

type fileNoticeAction struct {
	Label string
	Run   func()
}

type fileToast struct {
	Text string
	At   time.Time
	Hold time.Duration
}

func (a *lab) fileName() string {
	if a.doc.Path == "" {
		return "未命名.ktr"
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

func (a *lab) requestFileDrop(paths []string) {
	for _, path := range paths {
		if strings.EqualFold(filepath.Ext(path), ".ktr") {
			a.confirmFileChange(func() { a.openFilePath(path, false) })
			return
		}
	}
}

func (a *lab) requestFileClose() bool {
	a.doc.Editor.FinishWritingInput()
	if a.files.selecting || a.files.confirm != nil {
		return false
	}
	if a.doc.Dirty() {
		a.confirmFileChange(func() {
			a.persistFileState()
			if a.files.close != nil {
				a.files.close()
			}
		})
		return false
	}
	a.persistFileState()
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
	title := "要保存“" + a.fileName() + "”的修改吗？"
	if a.doc.Path == "" {
		title = "要保存这份未命名的剧本吗？"
	}
	a.files.confirm = &fileConfirmation{
		Title: title, Detail: "不保存的话，这些修改会丢失。", Primary: "保存", Discard: true, run: run,
	}
	a.ui.Invalidate()
}

func (a *lab) answerFileConfirmation(answer fileAnswer) {
	prompt := a.files.confirm
	if prompt == nil {
		return
	}
	a.files.confirm = nil
	a.ui.Invalidate()
	switch answer {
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
		if prompt.Discard {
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
	restoreTranslationPreferences(e, from, to)
	e.SetMode(before.Mode)
	placeFileCursor(e, line)
	a.doc = doc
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
	a.showFileToast("找不到“" + filepath.Base(path) + "”，已从列表里去掉。")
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
		a.doc.Editor.FinishWritingInput()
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
	if a.doc.Path == "" {
		a.chooseSavePath(done)
		return
	}
	if !a.doc.Dirty() {
		done(true)
		return
	}
	a.checkExternalFile()
	if notice := a.files.notice; notice != nil && notice.conflict {
		done(false)
		return
	}
	if !a.doc.Dirty() {
		done(true)
		return
	}
	done(a.writeFile("", a.saveFile))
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
			return true
		}
	}
	return a.writeFile(path, retry)
}

func (a *lab) writeFile(path string, retry func()) bool {
	if a.files.state.Settings.Backup && (a.window != nil || a.files.location != "") {
		target := path
		if target == "" {
			target = a.doc.Path
		}
		root, err := a.settingsDirectory()
		if err == nil {
			err = writeScriptBackup(root, target, a.fileNow())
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
	a.files.notice = nil
	a.files.allowedUnreadable = nil
	a.files.state.recordFile(a.doc.Path, fileCursorLine(a.doc.Editor))
	a.persistFileState()
	a.ui.Invalidate()
	return true
}

func (a *lab) showSaveError(err error, retry func()) {
	a.showFileSaveError(err, retry, a.saveAs)
}

func (a *lab) showFileSaveError(err error, retry, chooseAgain func()) {
	a.files.notice = &fileNotice{Text: saveErrorMessage(err), Error: true, Dismissible: true,
		Actions: []fileNoticeAction{{"重试", retry}, {"另存为…", chooseAgain}}}
	a.ui.Invalidate()
}

func (a *lab) chooseFile(save bool, done func(string, error)) {
	filters := []mygo.FileFilter{
		{Name: "Ktory 剧本 (*.ktr)", Extensions: []string{"ktr"}},
		{Name: "所有文件", Extensions: []string{"*"}},
	}
	if save {
		a.pickFile("另存为", a.fileName(), filters, done)
	} else {
		a.pickFile("打开剧本", "", filters, done)
	}
}

// An empty suggested name selects an open dialog.
func (a *lab) pickFile(title, fileName string, filters []mygo.FileFilter, done func(string, error)) {
	dialogs := a.files.dialogs
	if dialogs == nil {
		if a.window == nil {
			done("", nil)
			return
		}
		dialogs = mygo.Dialog
	}
	dir := a.files.state.LastDirectory
	if a.doc.Path != "" {
		dir = filepath.Dir(a.doc.Path)
	}
	if dir == "" {
		dir, _ = mygo.App.Path(mygo.PathDocuments)
	}
	parent := a.window
	a.files.selecting = true
	choose := func() (string, error) {
		if fileName != "" {
			return dialogs.Save(mygo.SaveDialogOptions{Parent: parent, Title: title, Filters: filters,
				DefaultPath: filepath.Join(dir, fileName), CreateDirectories: true})
		}
		paths, err := dialogs.Open(mygo.OpenDialogOptions{Parent: parent, Title: title, Filters: filters, DefaultPath: dir})
		if len(paths) == 0 {
			return "", err
		}
		return paths[0], err
	}
	complete := func(path string, err error) {
		a.files.selecting = false
		done(path, err)
		a.ui.Invalidate()
	}
	if parent == nil {
		complete(choose())
		return
	}
	go func() {
		path, err := choose()
		mygo.RunOnMain(func() { complete(path, err) })
	}()
}

func (a *lab) checkExternalFile() {
	if a.doc.Path == "" || a.files.selecting {
		return
	}
	external, err := a.doc.ReadExternal()
	if errors.Is(err, os.ErrNotExist) {
		if !a.doc.Missing {
			a.doc.Missing = true
			a.files.notice = &fileNotice{
				Text: "找不到“" + a.fileName() + "”了，保存时会重新创建。", Dismissible: true, missing: true,
				Actions: []fileNoticeAction{{"保存", a.saveFile}, {"另存为…", a.saveAs}},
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
			a.showExternalConflict("没能读取“" + a.fileName() + "”在磁盘上的内容。")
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
		a.showFileToast("文件在别处改过，已重新载入")
		return
	}
	a.showExternalConflict("“" + a.fileName() + "”在别处也被改过了。")
}

func (a *lab) showExternalConflict(message string) {
	a.files.notice = &fileNotice{
		Text: message, conflict: true,
		Actions: []fileNoticeAction{{"重新载入", a.requestExternalReload}, {"保留我的修改", a.keepLocalChanges}},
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
		Title: "要丢掉这边的修改，换成文件里现在的内容吗？", Primary: "重新载入", run: a.reloadExternalFile,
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
	a.showFileToast("文件在别处改过，已重新载入")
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
	a.files.toast = fileToast{Text: message, At: a.fileNow(), Hold: hold}
	a.ui.Invalidate()
}

func openErrorMessage(err error) string {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "没能打开：找不到这个文件。"
	case errors.Is(err, os.ErrPermission):
		return "没能打开：没有读取权限。"
	case errors.Is(err, ktory.ErrNotText):
		return "没能打开：这不是文本文件。"
	default:
		return "没能打开：无法读取这个文件。"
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
		return "没能保存：文件正被别的程序占用。"
	case errors.Is(err, os.ErrPermission):
		return "没能保存：没有写入这个文件夹的权限。"
	case errors.Is(err, os.ErrNotExist):
		return "没能保存：原来的文件夹已经不在了，请用“另存为”。"
	case errors.Is(err, syscall.ENOSPC), runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(112)):
		return "没能保存：磁盘空间不足。"
	case errors.Is(err, ktory.ErrNotText):
		return "没能保存：所选位置不是文件。"
	default:
		return "没能保存：无法写入这个文件。"
	}
}
