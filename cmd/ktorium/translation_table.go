package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	ktory "ktorium"
	"ktorium/internal/project"
)

func translationTableFilter() mygo.FileFilter {
	return mygo.FileFilter{Name: messages().TranslationCSVFilter(), Extensions: []string{"csv"}}
}

func (a *lab) exportTranslationTable() {
	if a.files.selecting || a.files.confirm != nil {
		return
	}
	name := a.fileName()
	if strings.EqualFold(filepath.Ext(name), ".ktr") {
		name = name[:len(name)-len(".ktr")]
	}
	a.pickFile(messages().TranslationExportTitle(), name+".translations.csv", []mygo.FileFilter{translationTableFilter()}, func(path string, err error) {
		if err != nil {
			a.showTranslationExportError(err, a.exportTranslationTable)
		} else if path != "" {
			if filepath.Ext(path) == "" {
				path += ".csv"
			}
			a.writeTranslationTable(path)
		}
	})
}

func (a *lab) writeTranslationTable(path string) {
	data, rows := a.doc.Editor.ExportTranslationTable()
	if err := ktory.WriteTranslationTable(path, data); err != nil {
		a.showTranslationExportError(err, func() { a.writeTranslationTable(path) })
		return
	}
	if a.files.notice != nil && a.files.notice.exportError {
		a.files.notice = nil
	}
	a.showFileToast(messages().TranslationCSVExported(rows))
}

func (a *lab) showTranslationExportError(err error, retry func()) {
	a.showFileSaveError(err, retry, a.exportTranslationTable)
	a.files.notice.exportError = true
}

func (a *lab) exportProjectTranslationTable() {
	workspace := a.project.workspace
	if workspace == nil || a.transferBlocked() {
		return
	}
	a.doc.Editor.FinishWritingInput()
	defaultName := filepath.Base(workspace.Root()) + ".translations.csv"
	a.pickFile(tr("commandFileExportProjectTranslations"), defaultName, []mygo.FileFilter{translationTableFilter()}, func(path string, err error) {
		if err != nil {
			a.showTranslationExportError(err, a.exportProjectTranslationTable)
			return
		}
		if path == "" || workspace != a.project.workspace {
			return
		}
		if filepath.Ext(path) == "" {
			path += ".csv"
		}
		a.writeProjectTranslationTable(workspace, path)
	})
}

func (a *lab) writeProjectTranslationTable(workspace *project.Workspace, path string) {
	activePath, activeText := a.doc.Path, a.doc.Editor.Text
	a.files.transfer = transferDialog{}
	a.runTransfer("translationCSVProjectExporting", func(ctx context.Context) func() {
		scripts, err := workspace.Scripts()
		var data string
		var rowCount, fileCount int
		if err == nil {
			projectLang := projectDefaultLanguage(workspace, activePath, activeText)
			tableScripts := make([]ktory.ProjectTranslationScript, 0, len(scripts))
			for _, script := range scripts {
				if err = ctx.Err(); err != nil {
					break
				}
				var editor *ktory.Editor
				if activePath != "" && sameFilePath(script.Path, activePath) {
					editor = ktory.NewEditor(activeText)
				} else {
					var doc *ktory.Document
					doc, err = ktory.OpenDocument(script.Path)
					if err != nil {
						break
					}
					editor = doc.Editor
				}
				if script.Relative != "_project.ktr" && projectLang != "" {
					editor.SetProjectDefaults(projectLang, nil)
				}
				tableScripts = append(tableScripts, ktory.ProjectTranslationScript{
					Relative: script.Relative,
					Editor:   editor,
				})
			}
			if err == nil {
				fileCount = len(tableScripts)
				data, rowCount = ktory.ExportProjectTranslationTable(tableScripts)
				err = ktory.WriteTranslationTable(path, data)
			}
		}
		return func() {
			a.files.transfer.open = false
			if errors.Is(err, context.Canceled) {
				return
			}
			if err != nil {
				a.showTranslationExportError(err, func() {
					if a.project.workspace == workspace {
						a.writeProjectTranslationTable(workspace, path)
					}
				})
				return
			}
			if a.files.notice != nil && a.files.notice.exportError {
				a.files.notice = nil
			}
			a.showFileToast(messages().TranslationCSVProjectExported(fileCount, rowCount))
		}
	})
}

func projectDefaultLanguage(workspace *project.Workspace, activePath, activeText string) string {
	if workspace == nil {
		return ""
	}
	headerPath := filepath.Join(workspace.Root(), "_project.ktr")
	if activePath != "" && sameFilePath(headerPath, activePath) {
		return ktory.Parse(activeText).Language
	}
	script, err := workspace.Script("_project.ktr")
	if err != nil {
		return ""
	}
	doc, err := ktory.OpenDocument(script.Path)
	if err != nil {
		return ""
	}
	return doc.Editor.Script.Language
}

func validateProjectCSVScript(workspace *project.Workspace, rel string) (string, string, error) {
	if workspace == nil {
		return "", "", ktory.ErrTranslationTableWorkspace
	}
	if rel == "" || strings.ContainsRune(rel, '\\') || filepath.IsAbs(rel) {
		return "", "", fs.ErrInvalid
	}
	native := filepath.FromSlash(rel)
	if !filepath.IsLocal(native) {
		return "", "", fs.ErrInvalid
	}
	cur := workspace.Root()
	for part := range strings.SplitSeq(filepath.ToSlash(filepath.Clean(native)), "/") {
		if part == "" || part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			return "", "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", "", fs.ErrInvalid
		}
	}
	script, err := workspace.Script(rel)
	if err != nil {
		return "", "", err
	}
	return script.Path, script.Relative, nil
}

func (a *lab) importTranslationTable() {
	if a.files.selecting || a.files.confirm != nil {
		return
	}
	filters := []mygo.FileFilter{translationTableFilter(), {Name: messages().FileAllFilter(), Extensions: []string{"*"}}}
	a.pickFile(messages().TranslationImportTitle(), "", filters, func(path string, err error) {
		if err == nil && path == "" {
			return
		}
		if err != nil {
			a.showFileToast(openErrorMessage(err))
			return
		}
		text, err := ktory.ReadTranslationTableFile(path)
		if err != nil {
			a.showFileToast(openErrorMessage(err))
			return
		}
		hasFile, err := ktory.TranslationTableHasFileColumn(text)
		switch {
		case errors.Is(err, ktory.ErrTranslationTableHeader):
			a.showFileToast(messages().TranslationCSVInvalid())
			return
		case err != nil:
			a.showFileToast(openErrorMessage(err))
			return
		}
		if hasFile {
			a.importProjectTranslationTable(text)
			return
		}
		result, err := a.doc.Editor.ImportTranslationTable(text)
		switch {
		case errors.Is(err, ktory.ErrTranslationTableHeader):
			a.showFileToast(messages().TranslationCSVInvalid())
		case err != nil:
			a.showFileToast(openErrorMessage(err))
		case result.Skipped > 0:
			a.showFileToastFor(result.Message(), 6*time.Second)
			a.openTranslationImportReport(result, nil)
		default:
			a.showFileToast(result.Message())
		}
	})
}

func (a *lab) projectCSVSaveFunc() func(path, text string) error {
	if a.files.saveProjectCSVFile != nil {
		return a.files.saveProjectCSVFile
	}
	return ktory.WriteTextFile
}

func (a *lab) importProjectTranslationTable(text string) {
	if a.files.translationRecovery.needsRecovery() {
		a.showTranslationImportRecoveryBlocked()
		return
	}
	workspace := a.project.workspace
	if workspace == nil {
		a.showFileToast(tr("translationCSVNeedsProject"))
		return
	}
	if a.transferBlocked() {
		return
	}
	a.doc.Editor.FinishWritingInput()
	activePath, activeText := a.doc.Path, a.doc.Editor.Text
	a.files.transfer = transferDialog{}
	a.runTransfer("translationCSVProjectPreparing", func(ctx context.Context) func() {
		activeRelative := ""
		if activePath != "" {
			if script, err := workspace.Script(activePath); err == nil {
				activeRelative = script.Relative
			}
		}
		projectLang := projectDefaultLanguage(workspace, activePath, activeText)
		var activeEditor *ktory.Editor
		if activeRelative != "" {
			activeEditor = ktory.NewEditor(activeText)
			if activeRelative != "_project.ktr" && projectLang != "" {
				activeEditor.SetProjectDefaults(projectLang, nil)
			}
		}
		plan, err := ktory.PrepareProjectTranslationImport(text, ktory.ProjectTranslationImportOptions{
			ActiveRelative: activeRelative,
			ActiveEditor:   activeEditor,
			CheckCancel:    ctx.Err,
			Resolve: func(rel string) (string, string, error) {
				return validateProjectCSVScript(workspace, rel)
			},
			Load: func(scriptPath, canonicalRel string) (*ktory.Editor, error) {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				doc, err := ktory.OpenDocument(scriptPath)
				if err != nil {
					return nil, err
				}
				if canonicalRel != "_project.ktr" && projectLang != "" {
					doc.Editor.SetProjectDefaults(projectLang, nil)
				}
				return doc.Editor, nil
			},
		})
		return func() {
			a.files.transfer.open = false
			if errors.Is(err, context.Canceled) {
				return
			}
			switch {
			case errors.Is(err, ktory.ErrTranslationTableHeader):
				a.showFileToast(messages().TranslationCSVInvalid())
				return
			case errors.Is(err, ktory.ErrTranslationTableWorkspace):
				a.showFileToast(tr("translationCSVNeedsProject"))
				return
			case err != nil:
				a.showFileToast(openErrorMessage(err))
				return
			}
			if a.project.workspace != workspace {
				return
			}
			a.openTranslationImportPreview(workspace, plan)
		}
	})
}

func (a *lab) confirmProjectTranslationImport() {
	preview := a.files.translationPreview
	if !preview.open {
		return
	}
	a.files.translationPreview.open = false
	if a.files.translationRecovery.needsRecovery() {
		a.showTranslationImportRecoveryBlocked()
		return
	}
	workspace := preview.workspace
	if workspace == nil || a.project.workspace != workspace || len(preview.plan.Files) == 0 {
		a.ui.Invalidate()
		return
	}
	a.doc.Editor.FinishWritingInput()
	// Recheck active editor before starting any disk writes.
	for _, file := range preview.plan.Files {
		if file.Active {
			if !sameFilePath(a.doc.Path, file.Path) || a.doc.Editor.Text != file.OriginalText {
				res := ktory.TranslationImportResult{
					Project:         true,
					Skipped:         preview.plan.Result.Skipped,
					OriginalChanged: preview.plan.Result.OriginalChanged,
					Missing:         preview.plan.Result.Missing,
					Multiline:       preview.plan.Result.Multiline,
					Invalid:         preview.plan.Result.Invalid,
					Skips:           slices.Clone(preview.plan.Result.Skips),
					Error:           messages().TranslationCSVSourceChanged(file.Relative),
				}
				a.openTranslationImportReport(res, nil)
				return
			}
			break
		}
	}

	saveFn := a.projectCSVSaveFunc()
	plan := preview.plan
	a.files.transfer = transferDialog{}
	a.runTransfer("translationCSVProjectImporting", func(ctx context.Context) func() {
		var activePlan ktory.ProjectTranslationFilePlan
		var applyActive func(*ktory.Editor) (ktory.TranslationImportResult, bool)
		result, written, err := ktory.ApplyProjectTranslationImport(plan, ktory.ProjectTranslationApplyOptions{
			CheckCancel: ctx.Err,
			Read:        ktory.ReadTranslationTableFile,
			Save:        saveFn,
			Restore:     saveFn,
			DeferActive: func(ap ktory.ProjectTranslationFilePlan, apply func(*ktory.Editor) (ktory.TranslationImportResult, bool)) {
				activePlan = ap
				applyActive = apply
			},
		})
		return func() {
			canceled := a.files.transfer.canceled
			a.files.transfer.open = false
			backups := written
			if err == nil && !result.Canceled {
				if canceled {
					restored, unrecovered, remaining := ktory.RollbackProjectTranslationFiles(written, ktory.ReadTranslationTableFile, saveFn)
					result.Canceled = true
					result.Changed = 0
					result.Added = 0
					result.Changes = nil
					result.ChangedFiles = nil
					result.RestoredFiles = restored
					result.RecoveryNeeded = unrecovered
					for _, issue := range unrecovered {
						result.ChangedFiles = append(result.ChangedFiles, issue.File)
					}
					result.FilesUpdated = len(result.ChangedFiles)
					backups = remaining
				} else if applyActive != nil {
					if a.project.workspace == workspace && sameFilePath(a.doc.Path, activePlan.Path) && a.doc.Editor.Text == activePlan.OriginalText {
						activeRes, changed := applyActive(a.doc.Editor)
						if changed {
							result.Changed += activeRes.Changed
							result.Added += activeRes.Added
							result.ChangedFiles = append(result.ChangedFiles, activePlan.Relative)
							result.Changes = append(result.Changes, activeRes.Changes...)
							result.FilesUpdated = len(result.ChangedFiles)
						}
					} else {
						// Active document changed while disk writes were running; roll back disk writes.
						restored, unrecovered, remaining := ktory.RollbackProjectTranslationFiles(written, ktory.ReadTranslationTableFile, saveFn)
						result.Changed = 0
						result.Added = 0
						result.Changes = nil
						result.ChangedFiles = nil
						result.RestoredFiles = restored
						result.RecoveryNeeded = unrecovered
						for _, issue := range unrecovered {
							result.ChangedFiles = append(result.ChangedFiles, issue.File)
						}
						result.FilesUpdated = len(result.ChangedFiles)
						result.Error = messages().TranslationCSVSourceChanged(activePlan.Relative)
						backups = remaining
					}
				}
			}
			if a.project.workspace == workspace {
				a.refreshProjectFiles(false)
			}
			a.openTranslationImportReport(result, backups)
		}
	})
}

func (a *lab) rollbackProjectTranslationImport() {
	d := &a.files.translationReport
	if !d.open || len(d.backups) == 0 {
		return
	}
	saveFn := a.projectCSVSaveFunc()
	restored, unrecovered, remaining := ktory.RollbackProjectTranslationFiles(d.backups, ktory.ReadTranslationTableFile, saveFn)
	restoredSet := make(map[string]bool, len(restored))
	for _, rel := range restored {
		restoredSet[rel] = true
	}
	unrecoveredSet := make(map[string]bool, len(unrecovered))
	for _, issue := range unrecovered {
		unrecoveredSet[issue.File] = true
	}
	var remainingChanged []string
	for _, rel := range d.result.ChangedFiles {
		if !restoredSet[rel] {
			remainingChanged = append(remainingChanged, rel)
		}
	}
	var remainingRecovery []ktory.TranslationRecoveryIssue
	for _, issue := range d.result.RecoveryNeeded {
		if !restoredSet[issue.File] && !unrecoveredSet[issue.File] {
			remainingRecovery = append(remainingRecovery, issue)
		}
	}
	remainingRecovery = append(remainingRecovery, unrecovered...)
	for _, rel := range restored {
		if !slices.Contains(d.result.RestoredFiles, rel) {
			d.result.RestoredFiles = append(d.result.RestoredFiles, rel)
		}
	}
	d.result.ChangedFiles = remainingChanged
	d.result.FilesUpdated = len(remainingChanged)
	d.result.RecoveryNeeded = remainingRecovery
	d.backups = remaining
	d.rows = buildTranslationReportRows(d.result)
	if len(remaining) > 0 || len(remainingRecovery) > 0 {
		a.files.translationRecovery = translationRecoveryState{
			result:  cloneTranslationImportResult(d.result),
			backups: slices.Clone(remaining),
		}
	} else {
		a.files.translationRecovery = translationRecoveryState{}
	}
	if a.project.workspace != nil {
		a.refreshProjectFiles(false)
	}
	if len(unrecovered) == 0 && len(restored) > 0 {
		a.showFileToast(tr("translationCSVReportRolledBack"))
	}
	a.ui.Invalidate()
}

func (a *lab) exportProjectTranslationBackup(relative string) {
	d := &a.files.translationReport
	backups := d.backups
	if len(backups) == 0 {
		backups = a.files.translationRecovery.backups
	}
	if len(backups) == 0 || a.files.selecting || a.files.confirm != nil {
		return
	}
	var backup ktory.ProjectTranslationFilePlan
	found := false
	for _, candidate := range backups {
		if relative == "" || candidate.Relative == relative {
			backup = candidate
			found = true
			break
		}
	}
	if !found {
		return
	}
	base := filepath.Base(backup.Relative)
	if strings.EqualFold(filepath.Ext(base), ".ktr") {
		base = base[:len(base)-len(".ktr")]
	}
	suggested := base + ".original.ktr"
	filters := []mygo.FileFilter{{Name: messages().FileScriptFilter(), Extensions: []string{"ktr"}}}
	a.pickFile(tr("translationCSVReportExportOriginalTitle"), suggested, filters, func(path string, err error) {
		if err != nil {
			a.showFileToast(openErrorMessage(err))
			return
		}
		if path == "" {
			return
		}
		if filepath.Ext(path) == "" {
			path += ".ktr"
		}
		if sameFilePath(path, backup.Path) {
			a.showFileToast(tr("translationCSVReportExportSeparateFile"))
			return
		}
		if err := ktory.WriteTextFile(path, backup.OriginalText); err != nil {
			a.showFileToast(openErrorMessage(err))
			return
		}
		a.showFileToast(messages().TranslationCSVReportExportedOriginal(filepath.Base(path)))
	})
}
