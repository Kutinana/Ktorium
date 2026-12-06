package main

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	ktory "ktory-lab"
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
	a.showFileToast(messages().TranslationCSVExported(strconv.Itoa(rows)))
}

func (a *lab) showTranslationExportError(err error, retry func()) {
	a.showFileSaveError(err, retry, a.exportTranslationTable)
	a.files.notice.exportError = true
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
		result, err := a.doc.Editor.ImportTranslationTableFile(path)
		switch {
		case errors.Is(err, ktory.ErrTranslationTableHeader):
			a.showFileToast(messages().TranslationCSVInvalid())
		case err != nil:
			a.showFileToast(openErrorMessage(err))
		case result.Skipped > 0:
			a.showFileToastFor(result.Message(), 6*time.Second)
		default:
			a.showFileToast(result.Message())
		}
	})
}
