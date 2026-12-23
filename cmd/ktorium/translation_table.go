package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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
			a.openTranslationImportReport(result)
		default:
			a.showFileToast(result.Message())
		}
	})
}

func (a *lab) importProjectTranslationTable(text string) {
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
	a.runTransfer("translationCSVProjectImporting", func(ctx context.Context) func() {
		activeRelative := ""
		if activePath != "" {
			if script, err := workspace.Script(activePath); err == nil {
				activeRelative = script.Relative
			}
		}
		projectLang := projectDefaultLanguage(workspace, activePath, activeText)
		var applyActive func(*ktory.Editor) (ktory.TranslationImportResult, bool)
		result, err := ktory.ImportProjectTranslationTable(text, ktory.ProjectTranslationImportOptions{
			ActiveRelative: activeRelative,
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
			Save: func(scriptPath, updatedText string) error {
				if err := ctx.Err(); err != nil {
					return err
				}
				return ktory.WriteTextFile(scriptPath, updatedText)
			},
			DeferActive: func(apply func(*ktory.Editor) (ktory.TranslationImportResult, bool)) {
				applyActive = apply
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
			if applyActive != nil && a.project.workspace == workspace && sameFilePath(a.doc.Path, activePath) {
				activeRes, changed := applyActive(a.doc.Editor)
				if changed {
					activeRes.FilesUpdated = 1
				}
				result.Merge(activeRes)
				ktory.SortTranslationSkips(result.Skips)
			}
			if a.project.workspace == workspace {
				a.refreshProjectFiles(false)
			}
			a.openTranslationImportReport(result)
		}
	})
}
