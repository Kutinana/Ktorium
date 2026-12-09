package ktory

import (
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/i18n"
	"ktorium/internal/locale"
	"ktorium/locales"
)

var ErrTranslationTableHeader = errors.New(locales.TranslationCSVHeaderMissing())

type TranslationImportResult struct {
	Changed, Added, Skipped                      int
	OriginalChanged, Missing, Multiline, Invalid int
}

func (r TranslationImportResult) Message() string {
	message := locales.Interface().TranslationCSVUnchanged()
	if r.Changed+r.Added > 0 {
		message = locales.Interface().TranslationCSVImported(strconv.Itoa(r.Changed), strconv.Itoa(r.Added))
	}
	if r.Skipped > 0 {
		var reasons []string
		for _, reason := range []struct {
			label string
			count int
		}{{locales.Interface().TranslationCSVOriginalChanged(), r.OriginalChanged}, {locales.Interface().TranslationCSVLocationMissing(), r.Missing}, {locales.Interface().TranslationCSVMultiline(), r.Multiline}, {locales.Interface().TranslationCSVInvalidRow(), r.Invalid}} {
			if reason.count > 0 {
				reasons = append(reasons, locales.Interface().TranslationCSVSkipReason(reason.label, strconv.Itoa(reason.count)))
			}
		}
		message = locales.Interface().TranslationCSVSkipped(message, r.Skipped, strings.Join(reasons, locales.Interface().TranslationCSVReasonSeparator()))
	}
	return message
}

type tableItem struct {
	block, sectionStart int
	id, kind, section   string
	speaker, original   string
	locale              string
}

// Use the translation projection with a fixed pair and without the live
// editor's drafts, cursor or language preferences.
func (e *Editor) tableProjection() *Editor {
	return &Editor{
		Text: e.Text, Script: e.Script, Mode: TranslationMode,
		ids: e.ids, nextID: e.nextID, structure: e.structure,
		separators: maps.Clone(e.separators), performanceRaw: e.performanceRaw,
		blockIndex: make(map[int]int), translationSlots: make(map[int]translationSlot),
	}
}

func (e *Editor) tableItems(fileLocale string) []tableItem {
	e.project()
	var items []tableItem
	ordinals := make(map[int]int)
	names := make(map[string]string, len(e.Script.Speakers))
	for _, speaker := range e.Script.Speakers {
		names[speaker.ID] = speaker.Names[locale.Normalize(fileLocale)]
	}
	for _, block := range e.Blocks {
		item := tableItem{block: block.ID, sectionStart: block.Line.SectionStart, locale: block.Line.OriginalLocale, original: block.Original}
		switch {
		case block.Kind == SpeakerDeclaration:
			item.id, item.kind, item.locale = "speaker:"+block.SpeakerName, "speaker", fileLocale
			// A missing localized name is empty in the table.
			item.original = names[block.SpeakerName]
		case block.Line.IsBeat(), block.Kind == Option:
			item.kind, item.speaker = "line", block.Line.Speaker
			if block.Kind == Option {
				item.kind, item.speaker = "option", ""
			}
			item.section = block.Line.Section
			section := item.section
			if section == "" {
				section = "root"
			}
			ordinals[block.Line.SectionStart]++
			item.id = section + "/" + strconv.Itoa(ordinals[block.Line.SectionStart])
			if item.locale == "" {
				item.locale = fileLocale
			}
		default:
			continue
		}
		items = append(items, item)
	}
	return items
}

func (e *Editor) tableFileLocale() string {
	if e.Script.Language != "" {
		return e.Script.Language
	}
	return e.firstTranslationBaseLanguage("")
}

func (e *Editor) ExportTranslationTable() (string, int) {
	view := e.tableProjection()
	fileLocale := e.tableFileLocale()
	items := view.tableItems(fileLocale)
	languages := []string{fileLocale}
	for _, language := range e.Script.Languages {
		languages = addLanguage(languages, language)
	}
	records := make([][]string, len(items)+1)
	header := append([]string{"id", "type", "section", "speaker"}, languages...)
	for i, code := range languages {
		primary, rest, more := strings.Cut(code, "-")
		header[4+i] = strings.ToLower(primary)
		if more {
			header[4+i] += "-" + rest
		}
	}
	records[0] = header
	for i, item := range items {
		row := make([]string, len(header))
		row[0], row[1], row[2], row[3] = item.id, item.kind, item.section, item.speaker
		records[i+1] = row
	}
	for i, locale := range languages {
		view.translationTo = locale
		view.project()
		for j, item := range items {
			value := item.original
			if !strings.EqualFold(locale, item.locale) {
				value = ""
				if target := view.translationSlots[item.block].target; target != nil {
					value = view.localizedText(target)
				}
			}
			records[j+1][i+4] = value
		}
	}
	return writeTranslationCSV(records), len(items)
}

type tableColumn struct {
	index  int
	locale string
}

type tableRow struct {
	cells              []string
	item               tableItem
	multiline, invalid bool
}

func tableCell(row []string, index int) string {
	if index < 0 || index >= len(row) {
		return ""
	}
	return row[index]
}

func (e *Editor) ImportTranslationTableFile(path string) (TranslationImportResult, error) {
	file, err := readScript(path)
	if err != nil {
		return TranslationImportResult{}, err
	}
	return e.ImportTranslationTable(file.text)
}

func (e *Editor) ImportTranslationTable(text string) (TranslationImportResult, error) {
	var result TranslationImportResult
	records, err := readTranslationCSV(text)
	if err != nil {
		return result, err
	}
	if len(records) == 0 {
		return result, ErrTranslationTableHeader
	}
	header := records[0]
	idColumn, typeColumn := slices.Index(header, "id"), slices.Index(header, "type")
	var columns []tableColumn
	columnByLocale := make(map[string]int)
	for i, name := range header {
		switch name {
		case "id", "type", "section", "speaker":
			continue
		}
		primary, _, _ := strings.Cut(strings.ReplaceAll(name, "_", "-"), "-")
		if !validLanguage(name) || primary != strings.ToLower(primary) {
			continue
		}
		tag := locale.Normalize(name)
		// Legacy locale columns are valid, but unrelated underscore-separated
		// column names are only accepted if used as a locale in the script.
		known := slices.Contains(e.Script.Languages, tag)
		if !known && (len(primary) > 3 || strings.Contains(name, "_") && i18n.Normalize(tag) == "") {
			continue
		}
		if _, exists := columnByLocale[tag]; !exists {
			columnByLocale[tag] = i
			columns = append(columns, tableColumn{i, tag})
		}
	}
	if idColumn < 0 || len(columns) == 0 {
		return result, ErrTranslationTableHeader
	}
	view := e.tableProjection()
	items := view.tableItems(e.tableFileLocale())
	byID := make(map[string]tableItem, len(items))
	for _, item := range items {
		byID[item.id] = item
	}
	originalMatches := func(item tableItem, cells []string) bool {
		i, ok := columnByLocale[item.locale]
		return ok && strings.TrimSpace(item.original) == strings.TrimSpace(tableCell(cells, i))
	}
	type sectionType struct {
		section int
		kind    string
	}
	bySectionAndType := make(map[sectionType][]tableItem)
	for _, item := range items {
		key := sectionType{item.sectionStart, item.kind}
		bySectionAndType[key] = append(bySectionAndType[key], item)
	}
	var rows []tableRow
	for _, cells := range records[1:] {
		item, ok := byID[tableCell(cells, idColumn)]
		if !ok {
			result.Missing++
			result.Skipped++
			continue
		}
		if !originalMatches(item, cells) {
			kind := tableCell(cells, typeColumn)
			if kind == "" {
				kind = item.kind
			}
			var match tableItem
			count := 0
			for _, candidate := range bySectionAndType[sectionType{item.sectionStart, kind}] {
				if originalMatches(candidate, cells) {
					match = candidate
					count++
				}
			}
			if count != 1 {
				result.OriginalChanged++
				result.Skipped++
				continue
			}
			item = match
		}
		rows = append(rows, tableRow{cells: cells, item: item})
	}
	view.applyTranslationTable(columns, rows, &result)
	if view.Text != e.Text {
		e.commitSourceProjection(view, false)
	}
	return result, nil
}

func (e *Editor) commitSourceProjection(view *Editor, restoringSnapshot bool) {
	e.record(0, time.Time{}, false)
	e.CancelPairDeletion()
	// Source edits can move the insertion point without committing the draft.
	remapDraft := func(draft *draftBeat) {
		if draft == nil {
			return
		}
		draft.option = view.SourceLineIndex(e.SourceLineID(draft.option))
		draft.sectionStart = view.SourceLineIndex(e.SourceLineID(draft.sectionStart))
		if index := view.SourceLineIndex(e.SourceLineID(draft.atLine)); index >= 0 {
			draft.atLine = index
			draft.at = view.Script.Lines[draft.atLine].Start
			draft.prefix, draft.suffix = "", view.eol(index-1)
			if draft.at == 0 && strings.HasPrefix(view.Text, "\ufeff") {
				draft.at = len("\ufeff")
			}
		} else {
			draft.atLine, draft.at = len(view.ids), len(view.Text)
			draft.prefix, draft.suffix = "", ""
			if draft.at > 0 && !strings.HasSuffix(view.Text, "\n") && !strings.HasSuffix(view.Text, "\r") && view.Text != "\ufeff" {
				draft.prefix = view.eol(draft.atLine - 1)
			}
		}
	}
	remapDraft(e.draft)
	if e.flow != nil && e.flow.origin != e.draft {
		remapDraft(e.flow.origin)
	}
	if restoringSnapshot {
		e.restoreSerial++
		e.restoreAt = e.restoreSerial
	}
	e.setText(view.Text)
	e.ids, e.nextID = view.ids, view.nextID
	e.Script, e.structure, e.separators = view.Script, view.structure, view.separators
	e.project()
	e.Cursor, e.Anchor = e.normalize(e.Cursor), e.normalize(e.Anchor)
}

func (e *Editor) applyTranslationTable(columns []tableColumn, rows []tableRow, result *TranslationImportResult) {
	for _, column := range columns {
		e.translationTo = column.locale
		e.project()
		var edits []sourceEdit
		// Different items have independent write ranges. Reproject only when
		// a repeated row needs the result of an earlier edit to the same cell.
		updated := make(map[int]bool)
		var defaultLanguage string
		if !e.Script.HasDefaultLanguage {
			defaultLanguage = e.tableFileLocale()
		}
		flush := func() {
			if len(edits) > 0 && defaultLanguage != "" {
				edits = append(edits, e.addDefaultLanguage(defaultLanguage))
				defaultLanguage = ""
			}
			e.apply(edits...)
			edits = nil
			clear(updated)
		}
		for i := range rows {
			row := &rows[i]
			if strings.EqualFold(column.locale, row.item.locale) {
				continue
			}
			raw := tableCell(row.cells, column.index)
			value := strings.TrimSpace(translationNewlines.Replace(raw))
			if value == "" {
				continue
			}
			if updated[row.item.block] {
				flush()
			}
			block, ok := e.block(row.item.block)
			if !ok || block.TargetIsOriginal {
				continue
			}
			slot := e.translationSlots[block.ID]
			if slot.target != nil && e.localizedText(slot.target) == raw {
				continue
			}
			_, fenced := rawFence(raw, 0)
			if block.Multiline || fenced {
				row.multiline = true
				continue
			}
			if row.item.kind == "speaker" && strings.ContainsRune(value, '|') {
				row.invalid = true
				continue
			}
			if slot.target != nil && e.localizedText(slot.target) == value {
				continue
			}
			change, _ := e.editTranslation(block, slot, value, column.locale, row.item.locale)
			if len(change) == 0 {
				row.invalid = true
				continue
			}
			if slot.target == nil || slot.target.start == slot.target.end {
				result.Added++
			} else {
				result.Changed++
			}
			edits = append(edits, change...)
			updated[block.ID] = true
		}
		flush()
	}
	for _, row := range rows {
		if row.multiline || row.invalid {
			result.Skipped++
		}
		if row.multiline {
			result.Multiline++
		}
		if row.invalid {
			result.Invalid++
		}
	}
}
