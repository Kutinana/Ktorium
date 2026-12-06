package ktory

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type PairSymbolRange struct {
	Start, End Position
}

type PairDeletionHint struct {
	Open, Close PairSymbolRange
	Key         Key
	AtOpen      bool
}

type PairHints struct {
	Tab      *Position
	TabOpen  Position // Used to distinguish nearby pairs that end on the same line.
	TabClose Position // Position before the closing symbol's first byte.
	Deletion *PairDeletionHint
}

// PairHints locates the active pair decoration in editable source positions.
func (e *Editor) PairHints() PairHints {
	if e.pairingDisabled {
		return PairHints{}
	}
	_, cell, ok := e.pairCell()
	if !ok || cell.anchor != cell.cursor {
		return PairHints{}
	}
	position := func(offset int) Position {
		p := e.Cursor
		p.Offset = offset
		return p
	}
	if confirmation := cell.confirmation; confirmation.key != 0 {
		span := func(symbol symbolSpan) PairSymbolRange {
			return PairSymbolRange{position(symbol.start), position(symbol.end)}
		}
		return PairHints{Deletion: &PairDeletionHint{
			Open: span(confirmation.pair.open), Close: span(confirmation.pair.close),
			Key: confirmation.key, AtOpen: confirmation.atOpen,
		}}
	}
	if pair, show := cell.tabPair(); show && pair.open.end != pair.close.start {
		at := cell.cursor
		for i := 0; i < 4 && at < pair.close.start; i++ {
			_, at = cell.runeAt(at)
		}
		if at == pair.close.start {
			p := position(pair.close.end)
			return PairHints{Tab: &p, TabOpen: position(pair.open.start), TabClose: position(pair.close.start)}
		}
	}
	return PairHints{}
}

// SetPairing controls automatic insertion, deletion and navigation of paired symbols.
func (e *Editor) SetPairing(enabled bool) {
	if !enabled && !e.pairingDisabled {
		e.CancelPairDeletion()
	}
	e.pairingDisabled = !enabled
}

// PairActions counts actions whose old decorations disappear immediately.
func (e *Editor) PairActions() (tabJumps, confirmedDeletions uint64) {
	return e.pairJumps, e.pairDeletions
}

// CancelDeletionConfirmation clears the confirmation on input handled outside Editor.
func (e *Editor) CancelDeletionConfirmation() {
	e.CancelPairDeletion()
	e.blockDeletion = blockDeletionConfirmation{}
}

// CancelPairDeletion clears only a paired-symbol confirmation.
func (e *Editor) CancelPairDeletion() bool {
	active := e.pairConfirmation.key != 0
	e.pairConfirmation = deletionConfirmation{}
	return active
}

// ReleaseKey lets a fresh press of the confirmation key remove the target.
func (e *Editor) ReleaseKey(key Key) {
	if key != 0 && e.pairConfirmation.key == key {
		e.pairConfirmation.released = true
	}
	if key != 0 && e.blockDeletion.Key == key {
		e.blockDeletion.released = true
	}
}

func (e *Editor) pairCell() (Cell, pairCell, bool) {
	if e.pairComposing || e.Cursor.Block != e.Anchor.Block || e.Cursor.Field != e.Anchor.Field {
		return Cell{}, pairCell{}, false
	}
	switch e.Cursor.Field {
	case BodyField, RawField, TagField, TranslationField, OptionField:
	default:
		return Cell{}, pairCell{}, false
	}
	cell, ok := e.positionCell(e.Cursor)
	return cell, pairCell{
		text: cell.Text, cursor: e.Cursor.Offset, anchor: e.Anchor.Offset,
		confirmation: e.pairConfirmation, escaped: e.Cursor.Field == OptionField && !e.choiceInput(),
	}, ok && cell.Editable
}

func (e *Editor) handlePairKey(input KeyInput) bool {
	if e.pairingDisabled {
		return false
	}
	source, cell, ok := e.pairCell()
	e.CancelPairDeletion()
	if !ok || input.Ctrl || input.Alt || input.Shift {
		return false
	}
	if input.Key != Tab && input.Key != Delete && input.Key != Backspace && input.Key != Escape {
		return false
	}
	if input.Key == Backspace && e.translationSpaces != "" {
		return false
	}
	result := resolvePairs(cell, pairInput{key: input.Key, repeat: input.Repeat})
	switch result.action {
	case pairCancel:
		return true
	case pairMove:
		position := e.Cursor
		position.Offset = result.cell.cursor
		e.SetCursor(position, false)
		e.pairJumps++
		return true
	case pairFrame:
		e.pairConfirmation = result.cell.confirmation
		return true
	case pairRemove:
		if e.applyPairEdit(source, result.cell, input.At) {
			e.pairDeletions++
		}
		return true
	}
	return false
}

func (e *Editor) handlePairText(text string, at time.Time, ime bool) (string, bool) {
	source, cell, ok := e.pairCell()
	e.CancelDeletionConfirmation()
	if !ok {
		return text, false
	}
	if pending := e.translationSpaces; pending != "" {
		cell.text += pending
		cell.cursor += len(pending)
		cell.anchor += len(pending)
	}
	input := pairInput{text: text, ime: ime}
	switch source.Field {
	case RawField, TagField:
		if strings.ContainsAny(input.text, "\r\n") {
			return text, false
		}
	default:
		input.text = translationNewlines.Replace(text)
	}
	if source.Field == OptionField && !e.choiceInput() && ime && utf8.RuneCountInString(input.text) > 1 {
		block, _ := e.CursorBlock()
		cell.escapeInput = e.Script.Lines[block.OptionLine].Language != ""
	}
	if source.Field == TranslationField && strings.ContainsRune(input.text, '|') {
		if block, _ := e.CursorBlock(); block.Kind == SpeakerDeclaration {
			input.text = strings.ReplaceAll(input.text, "|", "")
		}
	}
	var result pairResult
	if !e.pairingDisabled {
		result = resolvePairs(cell, input)
	}
	if result.text != "" {
		text = result.text
	}
	switch result.action {
	case pairMove:
		p := e.Cursor
		p.Offset = result.cell.cursor
		e.SetCursor(p, false)
		return text, true
	case pairInsert:
		if e.applyPairEdit(source, result.cell, at) {
			return text, true
		}
		if source.Field == OptionField && !e.choiceInput() && text == `"` {
			block, _ := e.CursorBlock()
			if e.Script.Lines[block.OptionLine].Language != "" {
				// Keep quoted content such as // text inside its original
				// literal if raw quotes would expose it as source syntax.
				cell.escapeInput = true
				if e.applyPairEdit(source, resolvePairs(cell, input).cell, at) {
					return text, true
				}
			}
		}
		// If the source grammar rejected a wrap, keep the selected text.
		return text, cell.cursor != cell.anchor
	}
	if source.Field == OptionField && !e.choiceInput() && text == "]" {
		block, _ := e.CursorBlock()
		start, end := min(cell.cursor, cell.anchor), max(cell.cursor, cell.anchor)
		return text, !e.validOptionPairEdit(block, source, cell.text[:start]+text+cell.text[end:], 0)
	}
	return text, false
}

func (e *Editor) applyPairEdit(source Cell, result pairCell, at time.Time) bool {
	block, _ := e.CursorBlock()
	cursor, anchor := e.Cursor, e.Anchor
	cursor.Offset, anchor.Offset = result.cursor, result.anchor
	if e.choiceInput() {
		if !e.validChoiceText(result.text) {
			return false
		}
		e.flow.text = result.text
		e.project()
	} else if cursor.Field == TranslationField {
		start, end := e.Cursor, e.Cursor
		start.Offset, end.Offset = 0, len(source.Text)
		originalCursor, originalAnchor, pending := e.Cursor, e.Anchor, e.translationSpaces
		e.translationSpaces = ""
		e.replaceTranslations(start, end, result.text, 0, at, false, false)
		after, ok := e.positionCell(cursor)
		if !ok || after.Text != strings.TrimSpace(result.text) {
			e.translationSpaces = pending
			e.Anchor = originalAnchor
			e.place(originalCursor, true)
			return false
		}
		left := len(result.text) - len(strings.TrimLeftFunc(result.text, unicode.IsSpace))
		cursor.Offset -= left
		anchor.Offset -= left
	} else if block.Draft {
		e.commitDraft("", result.text, true, at)
	} else {
		value := result.text
		if cursor.Field == OptionField && !e.validOptionPairEdit(block, source, value, 0) {
			// A bare bracket label with straight quotes around all its
			// text needs an outer quote pair to keep the inner pair literal.
			if len(value) < 2 || value[0] != '"' || value[len(value)-1] != '"' {
				return false
			}
			value = `"` + value + `"`
			if !e.validOptionPairEdit(block, source, value, 1) {
				return false
			}
		}
		edit := sourceEdit{start: source.Start, end: source.End, text: value}
		if cursor.Field == BodyField {
			var valid bool
			edit, valid = e.bodyEdit(block, edit.start, edit.end, edit.text)
			if !valid {
				return false
			}
			if removed := len(value) - len(edit.text); removed > 0 {
				cursor.Offset -= removed
				anchor.Offset -= removed
			}
		}
		e.record(0, at, false)
		e.keepSeparator(block)
		e.apply(edit)
		if !e.hasPosition(cursor) {
			// Performance edits may reclassify the source line.
			cursor = e.positionAt(source.Start+result.cursor, cursor.Field)
			anchor = e.positionAt(source.Start+result.anchor, anchor.Field)
		}
		e.markEmpty(block.ID)
	}
	e.Anchor = anchor
	e.place(cursor, true)
	return true
}

func (e *Editor) validOptionPairEdit(block Block, source Cell, value string, outer int) bool {
	line := e.Script.Lines[block.OptionLine]
	raw := e.Text[line.Start:source.Start] + value + e.Text[source.End:line.End]
	start, end := source.Start-line.Start+outer, source.Start-line.Start+len(value)-outer
	if line.Kind == OptionTranslation && line.Language == "" {
		label, ok := bracketLabel(raw, line.ContentStart-line.Start, scriptSyntaxEnd(raw, 0, len(raw)))
		return ok && label.language == "" && label.start == start && label.end == end
	}
	probe := classifyLine(raw, 0, len(raw), len(raw))
	// Core closes inline option labels at the first closing bracket. Keep
	// writes within the existing label as projected after the edit.
	if probe.Kind != line.Kind {
		return false
	}
	if start == probe.BodyStart && end == probe.BodyEnd {
		return true
	}
	if probe.Kind == Option {
		labels, _ := inlineOptionLabels(raw, probe)
		for _, label := range labels {
			if start == label.start && end == label.end && strings.EqualFold(label.language, line.OriginalLocale) {
				return true
			}
		}
	}
	return false
}
