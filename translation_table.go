package ktory

import (
	"cmp"
	"errors"
	"io/fs"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/i18n"
	"ktorium/internal/locale"
	"ktorium/locales"
)

var (
	ErrTranslationTableHeader    = errors.New(locales.TranslationCSVHeaderMissing())
	ErrTranslationTableWorkspace = errors.New(locales.TranslationCSVNeedsProject())
)

// TranslationSkip records a single skipped CSV row or cell during import.
type TranslationSkip struct {
	File   string
	CSVRow int
	ID     string
	Locale string
	Reason string
}

type TranslationImportResult struct {
	Changed, Added, Skipped                      int
	OriginalChanged, Missing, Multiline, Invalid int
	FilesUpdated                                 int
	Project                                      bool
	Skips                                        []TranslationSkip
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

// FormatReport formats a human-readable, copyable summary of the import result.
func (r TranslationImportResult) FormatReport() string {
	msgs := locales.Interface()
	var out strings.Builder
	out.WriteString(r.Message())
	if r.Project && r.FilesUpdated > 0 {
		out.WriteByte('\n')
		out.WriteString(msgs.TranslationCSVReportFilesUpdated(r.FilesUpdated))
	}
	if len(r.Skips) > 0 {
		out.WriteByte('\n')
		for _, skip := range r.Skips {
			out.WriteByte('\n')
			var parts []string
			if skip.File != "" {
				parts = append(parts, skip.File)
			}
			if skip.CSVRow > 0 {
				parts = append(parts, msgs.TranslationCSVReportRow(skip.CSVRow))
			}
			if skip.ID != "" {
				parts = append(parts, skip.ID)
			}
			if skip.Locale != "" {
				parts = append(parts, skip.Locale)
			}
			if len(parts) > 0 {
				out.WriteString(strings.Join(parts, " · "))
				out.WriteString(": ")
			}
			out.WriteString(skip.Reason)
		}
	}
	return out.String()
}

// Merge combines counts and skip diagnostics from another import result.
func (r *TranslationImportResult) Merge(other TranslationImportResult) {
	r.Changed += other.Changed
	r.Added += other.Added
	r.Skipped += other.Skipped
	r.OriginalChanged += other.OriginalChanged
	r.Missing += other.Missing
	r.Multiline += other.Multiline
	r.Invalid += other.Invalid
	r.FilesUpdated += other.FilesUpdated
	r.Skips = append(r.Skips, other.Skips...)
}

// ProjectTranslationScript pairs a workspace-relative slash path with its editor.
type ProjectTranslationScript struct {
	Relative string
	Editor   *Editor
}

// ExportProjectTranslationTable exports all scripts in a project into a single
// UTF-8 BOM CSV with header file,id,type,section,speaker,[source,]<locales>...
// where locales is the sorted union of all locales across the project.
func ExportProjectTranslationTable(scripts []ProjectTranslationScript) (string, int) {
	type scriptView struct {
		relative string
		view     *Editor
		items    []tableItem
	}
	views := make([]scriptView, 0, len(scripts))
	localeSet := make(map[string]struct{})
	var allLocales []string
	anyUntagged := false
	totalItems := 0
	for _, script := range scripts {
		if script.Editor == nil {
			continue
		}
		script.Editor.materialize()
		view := script.Editor.tableProjection()
		items := view.tableItems()
		if script.Editor.Script.Language == "" {
			for _, item := range items {
				if item.locale == "" {
					anyUntagged = true
					break
				}
			}
		}
		for _, lang := range script.Editor.Script.Languages {
			if _, ok := localeSet[lang]; !ok {
				localeSet[lang] = struct{}{}
				allLocales = append(allLocales, lang)
			}
		}
		views = append(views, scriptView{relative: script.Relative, view: view, items: items})
		totalItems += len(items)
	}
	slices.Sort(allLocales)

	header := []string{"file", "id", "type", "section", "speaker"}
	sourceColumn := -1
	if anyUntagged || (len(allLocales) == 0 && totalItems > 0) {
		sourceColumn = len(header)
		header = append(header, "source")
	}
	firstLocale := len(header)
	header = append(header, allLocales...)

	records := make([][]string, 1, totalItems+1)
	records[0] = header
	for _, sv := range views {
		baseIndex := len(records)
		for _, item := range sv.items {
			row := make([]string, len(header))
			row[0], row[1], row[2], row[3], row[4] = sv.relative, item.id, item.kind, item.section, item.speaker
			if item.locale == "" && sourceColumn >= 0 {
				row[sourceColumn] = item.original
			}
			records = append(records, row)
		}
		for i, language := range allLocales {
			sv.view.translationTo = language
			sv.view.project()
			for j, item := range sv.items {
				value := item.original
				if !locale.Equal(language, item.locale) {
					value = ""
					if target := sv.view.translationSlots[item.block].target; target != nil {
						value = sv.view.localizedText(target)
					}
				}
				records[baseIndex+j][i+firstLocale] = value
			}
		}
	}
	return writeTranslationCSV(records), totalItems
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
		projectLanguage: e.projectLanguage,
		ids:             e.ids, nextID: e.nextID, structure: e.structure,
		separators: maps.Clone(e.separators), performanceRaw: e.performanceRaw,
		blockIndex: make(map[int]int), translationSlots: make(map[int]translationSlot),
	}
}

func (e *Editor) tableItems() []tableItem {
	e.project()
	var items []tableItem
	ordinals := make(map[int]int)
	for _, block := range e.Blocks {
		item := tableItem{block: block.ID, sectionStart: block.Line.SectionStart, locale: block.SourceLocale, original: block.Original}
		switch {
		case block.Kind == SpeakerDeclaration:
			item.id, item.kind = "speaker:"+block.SpeakerName, "speaker"
			if base := e.Script.Language; base != "" && !locale.Equal(base, item.locale) {
				// Never copy a fallback name into a missing language column.
				item.locale, item.original = base, ""
			}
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
		default:
			continue
		}
		items = append(items, item)
	}
	return items
}

func (e *Editor) ExportTranslationTable() (string, int) {
	e.materialize()
	view := e.tableProjection()
	items := view.tableItems()
	records := make([][]string, len(items)+1)
	header := []string{"id", "type", "section", "speaker"}
	if e.Script.Language == "" {
		header = append(header, "source")
	}
	firstLocale := len(header)
	header = append(header, e.Script.Languages...)
	records[0] = header
	for i, item := range items {
		row := make([]string, len(header))
		row[0], row[1], row[2], row[3] = item.id, item.kind, item.section, item.speaker
		if item.locale == "" {
			row[4] = item.original
		}
		records[i+1] = row
	}
	for i, language := range e.Script.Languages {
		view.translationTo = language
		view.project()
		for j, item := range items {
			value := item.original
			if !locale.Equal(language, item.locale) {
				value = ""
				if target := view.translationSlots[item.block].target; target != nil {
					value = view.localizedText(target)
				}
			}
			records[j+1][i+firstLocale] = value
		}
	}
	return writeTranslationCSV(records), len(items)
}

type tableColumn struct {
	index  int
	locale string
}

type tableCSVRow struct {
	csvRow int
	cells  []string
}

type tableRow struct {
	csvRow             int
	cells              []string
	item               tableItem
	multiline, invalid bool
}

type parsedTableHeader struct {
	fileColumn     int
	idColumn       int
	typeColumn     int
	columns        []tableColumn
	columnByLocale map[string]int
}

func parseTableHeader(header []string, knownLanguages []string) (parsedTableHeader, error) {
	parsed := parsedTableHeader{
		fileColumn:     slices.Index(header, "file"),
		idColumn:       slices.Index(header, "id"),
		typeColumn:     slices.Index(header, "type"),
		columnByLocale: make(map[string]int),
	}
	for i, name := range header {
		switch name {
		case "file", "id", "type", "section", "speaker":
			continue
		case "source":
			// Untagged originals can validate a row, but never be written back.
			parsed.columnByLocale[""] = i
			continue
		}
		primary, _, _ := strings.Cut(strings.ReplaceAll(name, "_", "-"), "-")
		if !validLanguage(name) || primary != strings.ToLower(primary) {
			continue
		}
		tag := locale.Normalize(name)
		// Legacy locale columns are valid, but unrelated underscore-separated
		// column names are only accepted if used as a locale in the script.
		known := slices.Contains(knownLanguages, tag)
		if !known && (len(primary) > 3 || strings.Contains(name, "_") && i18n.Normalize(tag) == "") {
			continue
		}
		if _, exists := parsed.columnByLocale[tag]; !exists {
			parsed.columnByLocale[tag] = i
			parsed.columns = append(parsed.columns, tableColumn{i, tag})
		}
	}
	if parsed.idColumn < 0 || len(parsed.columnByLocale) == 0 {
		return parsed, ErrTranslationTableHeader
	}
	return parsed, nil
}

// ReadTranslationTableFile reads a UTF-8 translation CSV file from disk.
func ReadTranslationTableFile(path string) (string, error) {
	file, err := readScript(path)
	if err != nil {
		return "", err
	}
	return file.text, nil
}

// TranslationTableHasFileColumn reports whether the CSV header contains a file column.
func TranslationTableHasFileColumn(text string) (bool, error) {
	records, err := readTranslationCSV(text)
	if err != nil {
		return false, err
	}
	if len(records) == 0 {
		return false, ErrTranslationTableHeader
	}
	return slices.Index(records[0], "file") >= 0, nil
}

func tableCell(row []string, index int) string {
	if index < 0 || index >= len(row) {
		return ""
	}
	return row[index]
}

// ProjectTranslationImportOptions configures project-wide CSV import.
type ProjectTranslationImportOptions struct {
	ActiveRelative string
	ActiveEditor   *Editor
	Resolve        func(rel string) (path, canonicalRel string, err error)
	Load           func(path, canonicalRel string) (*Editor, error)
	Save           func(path, text string) error
	// DeferActive, if non-nil, receives a closure that applies the active
	// script's rows to an *Editor on the caller's thread (e.g. the UI thread).
	DeferActive func(apply func(*Editor) (TranslationImportResult, bool))
}

func (e *Editor) ImportTranslationTableFile(path string) (TranslationImportResult, error) {
	file, err := readScript(path)
	if err != nil {
		return TranslationImportResult{}, err
	}
	return e.ImportTranslationTable(file.text)
}

func (e *Editor) ImportTranslationTable(text string) (TranslationImportResult, error) {
	return ImportProjectTranslationTable(text, ProjectTranslationImportOptions{ActiveEditor: e})
}

// ImportProjectTranslationTable inspects the CSV header for a file column.
// When absent, rows are applied to opts.ActiveEditor; when present, each row's
// file path is validated through opts.Resolve and applied to its target script.
func ImportProjectTranslationTable(text string, opts ProjectTranslationImportOptions) (TranslationImportResult, error) {
	var result TranslationImportResult
	records, err := readTranslationCSV(text)
	if err != nil {
		return result, err
	}
	if len(records) == 0 {
		return result, ErrTranslationTableHeader
	}
	headerRow := records[0]
	fileColumn := slices.Index(headerRow, "file")
	if fileColumn < 0 {
		if opts.ActiveEditor == nil {
			return result, ErrTranslationTableHeader
		}
		header, err := parseTableHeader(headerRow, opts.ActiveEditor.Script.Languages)
		if err != nil {
			return result, err
		}
		rows := make([]tableCSVRow, len(records)-1)
		for i, cells := range records[1:] {
			rows[i] = tableCSVRow{csvRow: i + 2, cells: cells}
		}
		res, changed := opts.ActiveEditor.importTableRecords("", header, rows)
		if changed {
			res.FilesUpdated = 1
		}
		return res, nil
	}

	result.Project = true
	if opts.Resolve == nil {
		return result, ErrTranslationTableWorkspace
	}
	// Validate header structure before resolving files.
	if _, err := parseTableHeader(headerRow, nil); err != nil {
		return result, err
	}
	idColumn := slices.Index(headerRow, "id")

	type scriptGroup struct {
		path, relative string
		records        []tableCSVRow
	}
	var order []string
	groups := make(map[string]*scriptGroup)
	msgs := locales.Interface()

	for i, cells := range records[1:] {
		csvRow := i + 2
		fileCell := strings.TrimSpace(tableCell(cells, fileColumn))
		path, canonicalRel, err := opts.Resolve(fileCell)
		if err != nil {
			reason := msgs.TranslationCSVInvalidFile()
			if errors.Is(err, fs.ErrNotExist) {
				reason = msgs.TranslationCSVFileMissing()
			}
			result.Missing++
			result.Skipped++
			result.Skips = append(result.Skips, TranslationSkip{
				File:   fileCell,
				CSVRow: csvRow,
				ID:     tableCell(cells, idColumn),
				Reason: reason,
			})
			continue
		}
		group, ok := groups[canonicalRel]
		if !ok {
			group = &scriptGroup{path: path, relative: canonicalRel}
			groups[canonicalRel] = group
			order = append(order, canonicalRel)
		}
		group.records = append(group.records, tableCSVRow{csvRow: csvRow, cells: cells})
	}

	for _, rel := range order {
		group := groups[rel]
		if opts.ActiveRelative != "" && rel == opts.ActiveRelative {
			groupRecords := group.records
			applyActive := func(editor *Editor) (TranslationImportResult, bool) {
				header, err := parseTableHeader(headerRow, editor.Script.Languages)
				if err != nil {
					return TranslationImportResult{}, false
				}
				return editor.importTableRecords(rel, header, groupRecords)
			}
			if opts.DeferActive != nil {
				opts.DeferActive(applyActive)
			} else if opts.ActiveEditor != nil {
				res, changed := applyActive(opts.ActiveEditor)
				if changed {
					res.FilesUpdated = 1
				}
				result.Merge(res)
			}
			continue
		}
		if opts.Load == nil {
			continue
		}
		editor, err := opts.Load(group.path, group.relative)
		if err != nil {
			reason := msgs.TranslationCSVFileMissing()
			for _, rec := range group.records {
				result.Missing++
				result.Skipped++
				result.Skips = append(result.Skips, TranslationSkip{
					File:   group.relative,
					CSVRow: rec.csvRow,
					ID:     tableCell(rec.cells, idColumn),
					Reason: reason,
				})
			}
			continue
		}
		header, err := parseTableHeader(headerRow, editor.Script.Languages)
		if err != nil {
			return result, err
		}
		res, changed := editor.importTableRecords(group.relative, header, group.records)
		if changed && opts.Save != nil {
			if err := opts.Save(group.path, editor.Text); err != nil {
				return result, err
			}
			res.FilesUpdated = 1
		}
		result.Merge(res)
	}

	SortTranslationSkips(result.Skips)
	return result, nil
}

// SortTranslationSkips orders skip diagnostics by CSV row number.
func SortTranslationSkips(skips []TranslationSkip) {
	slices.SortStableFunc(skips, func(a, b TranslationSkip) int {
		return cmp.Compare(a.CSVRow, b.CSVRow)
	})
}

func (e *Editor) importTableRecords(fileRel string, header parsedTableHeader, records []tableCSVRow) (TranslationImportResult, bool) {
	e.materialize()
	var result TranslationImportResult
	view := e.tableProjection()
	items := view.tableItems()
	byID := make(map[string]tableItem, len(items))
	for _, item := range items {
		byID[item.id] = item
	}
	originalMatches := func(item tableItem, cells []string) bool {
		i, ok := header.columnByLocale[item.locale]
		return ok && normalizeLineEndings(strings.TrimSpace(item.original)) == normalizeLineEndings(strings.TrimSpace(tableCell(cells, i)))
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
	msgs := locales.Interface()
	var rows []tableRow
	for _, rec := range records {
		cells := rec.cells
		id := tableCell(cells, header.idColumn)
		item, ok := byID[id]
		if !ok {
			result.Missing++
			result.Skipped++
			result.Skips = append(result.Skips, TranslationSkip{
				File:   fileRel,
				CSVRow: rec.csvRow,
				ID:     id,
				Reason: msgs.TranslationCSVLocationMissing(),
			})
			continue
		}
		if !originalMatches(item, cells) {
			kind := tableCell(cells, header.typeColumn)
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
				result.Skips = append(result.Skips, TranslationSkip{
					File:   fileRel,
					CSVRow: rec.csvRow,
					ID:     item.id,
					Locale: item.locale,
					Reason: msgs.TranslationCSVOriginalChanged(),
				})
				continue
			}
			item = match
		}
		rows = append(rows, tableRow{csvRow: rec.csvRow, cells: cells, item: item})
	}
	view.applyTranslationTable(fileRel, header.columns, rows, &result)
	SortTranslationSkips(result.Skips)
	if view.Text != e.Text {
		e.commitSourceProjection(view, false)
		return result, true
	}
	return result, false
}

func normalizeLineEndings(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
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

func (e *Editor) applyTranslationTable(fileRel string, columns []tableColumn, rows []tableRow, result *TranslationImportResult) {
	msgs := locales.Interface()
	for _, column := range columns {
		e.translationTo = column.locale
		e.project()
		var edits []sourceEdit
		// Different items have independent write ranges. Reproject only when
		// a repeated row needs the result of an earlier edit to the same cell.
		updated := make(map[int]bool)
		flush := func() {
			e.apply(edits...)
			edits = nil
			clear(updated)
		}
		for i := range rows {
			row := &rows[i]
			if locale.Equal(column.locale, row.item.locale) {
				continue
			}
			raw := tableCell(row.cells, column.index)
			_, fenced := rawFence(raw, 0)
			var value string
			if fenced {
				value = strings.TrimSpace(raw)
			} else {
				value = strings.TrimSpace(translationNewlines.Replace(raw))
			}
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
			if slot.target != nil {
				existing := e.localizedText(slot.target)
				if existing == raw || existing == value || fenced && normalizeLineEndings(existing) == normalizeLineEndings(value) {
					continue
				}
			}
			if row.item.kind == "speaker" && (fenced || strings.ContainsRune(value, '|')) {
				row.invalid = true
				result.Skips = append(result.Skips, TranslationSkip{
					File:   fileRel,
					CSVRow: row.csvRow,
					ID:     row.item.id,
					Locale: column.locale,
					Reason: msgs.TranslationCSVInvalidSpeaker(),
				})
				continue
			}
			if fenced {
				if _, valid := validFencedTranslation(value); !valid {
					row.multiline = true
					result.Skips = append(result.Skips, TranslationSkip{
						File:   fileRel,
						CSVRow: row.csvRow,
						ID:     row.item.id,
						Locale: column.locale,
						Reason: msgs.TranslationCSVUnbalancedFence(),
					})
					continue
				}
				if block.Kind == Option {
					row.multiline = true
					result.Skips = append(result.Skips, TranslationSkip{
						File:   fileRel,
						CSVRow: row.csvRow,
						ID:     row.item.id,
						Locale: column.locale,
						Reason: msgs.TranslationCSVMultiline(),
					})
					continue
				}
			}
			change, _ := e.editTranslationValue(block, slot, value, column.locale, true)
			if len(change) == 0 {
				row.invalid = true
				reason := msgs.TranslationCSVInvalidRow()
				if row.item.kind == "speaker" {
					reason = msgs.TranslationCSVInvalidSpeaker()
				}
				result.Skips = append(result.Skips, TranslationSkip{
					File:   fileRel,
					CSVRow: row.csvRow,
					ID:     row.item.id,
					Locale: column.locale,
					Reason: reason,
				})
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
