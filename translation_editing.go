package ktory

import (
	"strings"
	"time"
	"unicode"
)

var translationNewlines = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ")

func (e *Editor) handleTranslationKey(input KeyInput) bool {
	switch input.Key {
	case Enter, Tab, Up, Down:
		backward := input.Key == Up || input.Shift && (input.Key == Enter || input.Key == Tab)
		extend := (input.Key == Up || input.Key == Down) && input.Shift
		if input.Vertical != nil && input.Vertical.Block == e.Cursor.Block && input.Vertical.Field == TranslationField {
			e.SetCursor(*input.Vertical, extend)
			return true
		}
		index := e.slotIndex(e.Cursor)
		direction := 1
		if backward {
			direction = -1
			if index < 0 {
				index = len(e.slots)
			}
		}
		for i := index + direction; i >= 0 && i < len(e.slots); i += direction {
			if next := e.slots[i]; next.Field == TranslationField {
				e.SetCursor(next, extend)
				return true
			}
		}
		if input.Key == Up || input.Key == Down {
			edge := e.verticalEdge(e.Cursor, direction)
			if edge != e.Cursor || !extend && e.Anchor != e.Cursor {
				e.SetCursor(edge, extend)
			}
		}
		return true
	case Backspace, Delete:
		if e.translationSpaces != "" {
			if input.Key == Backspace {
				e.translationSpaces = ""
				return true
			}
			e.translationSpaces = ""
		}
		if e.eraseSelection() {
			return true
		}
		cell, exists := e.positionCell(e.Cursor)
		if !exists || e.Cursor.Field != TranslationField {
			return true
		}
		forward := input.Key == Delete
		if from := e.Cursor.Offset; forward && from < len(cell.Text) || !forward && from > 0 {
			to := e.cellStep(e.Cursor, cell, forward, input.Ctrl)
			start, end := e.Cursor, e.Cursor
			start.Offset, end.Offset = min(from, to), max(from, to)
			e.replaceTranslations(start, end, "", input.Key, input.At, true, false)
		}
		return true
	}
	return false
}

func (e *Editor) copyTranslations(start, end Position) string {
	var parts []string
	for i := e.slotIndex(start); i >= 0 && i <= e.slotIndex(end); i++ {
		p := e.slots[i]
		if cell, ok := e.positionCell(p); ok && p.Field == TranslationField {
			from, to := translationSelectionBounds(p, cell, start, end)
			parts = append(parts, cell.Text[from:to])
		}
	}
	return strings.Join(parts, "\n")
}

func translationSelectionBounds(p Position, cell Cell, start, end Position) (from, to int) {
	to = len(cell.Text)
	if p.Block == start.Block && p.Field == start.Field {
		from = start.Offset
	}
	if p.Block == end.Block && p.Field == end.Field {
		to = end.Offset
	}
	return from, to
}

func (e *Editor) eraseTranslations(keepStart bool) bool {
	start, end := e.orderedSelection()
	return e.replaceTranslations(start, end, "", 0, time.Time{}, false, keepStart)
}

func (e *Editor) insertTranslation(text string, at time.Time, paste bool) {
	start, end := e.orderedSelection()
	if start == end && start.Field != TranslationField {
		return
	}
	text = translationNewlines.Replace(text)
	if !paste {
		text = e.translationSpaces + text
	}
	e.translationSpaces = ""
	e.replaceTranslations(start, end, text, 0, at, !paste && start == end, !paste)
}

func (e *Editor) replaceTranslations(start, end Position, insert string, key Key, at time.Time, group, keepStart bool) bool {
	first, last := e.slotIndex(start), e.slotIndex(end)
	if first < 0 || last < 0 {
		return false
	}
	var edits []sourceEdit
	caret := start
	caretSet := false
	pending := 0
	_, targetLanguage := e.TranslationLanguages()
	for _, p := range e.slots[first : last+1] {
		slot, ok := e.translationSlots[p.Block]
		if p.Field != TranslationField || !ok {
			continue
		}
		block, _ := e.block(p.Block)
		cell, _ := block.Cell(p.Field)
		from, to := translationSelectionBounds(p, cell, start, end)
		replacement := ""
		if !caretSet {
			replacement = insert
			if block.Kind == SpeakerDeclaration {
				replacement = strings.ReplaceAll(replacement, "|", "")
			}
			caret = p
		}
		desired := cell.Text[:from] + replacement + cell.Text[to:]
		value := strings.TrimSpace(desired)
		if !caretSet {
			left := len(desired) - len(strings.TrimLeftFunc(desired, unicode.IsSpace))
			caret.Offset = max(0, min(len(value), from+len(replacement)-left))
			if keepStart && group && key == 0 && to == len(cell.Text) && len(value) > 0 {
				e.translationSpaces = desired[len(strings.TrimRightFunc(desired, unicode.IsSpace)):]
			}
		}
		if value != cell.Text {
			if value == "" && slot.target != nil && (caretSet || first != last && !keepStart) {
				if removal, ok := e.removeTranslation(block, slot); ok {
					edits = append(edits, removal)
					caretSet = true
					continue
				}
			}
			change, empty := e.editTranslation(block, slot, value, targetLanguage)
			edits = append(edits, change...)
			if empty {
				pending = p.Block
			}
		}
		caretSet = true
	}
	if len(edits) > 0 {
		e.record(key, at, group)
		e.apply(edits...)
		e.translationEmpty = pending
	}
	e.place(caret, false)
	return true
}

func validFencedTranslation(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	normalized := strings.ReplaceAll(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(normalized, "\n")
	fence, found := 0, false
	fenceBeforeLast := 0
	for i, line := range lines {
		if i == len(lines)-1 {
			fenceBeforeLast = fence
		}
		nextFence, lineFound := rawFence(line, fence)
		found = found || lineFound
		if i < len(lines)-1 && nextFence == 0 {
			return "", false
		}
		fence = nextFence
	}
	if !found || fence != 0 {
		return "", false
	}
	lastLine := lines[len(lines)-1]
	commentEnd, pending := scanScriptComment(lastLine, 0, len(lastLine), true, fenceBeforeLast)
	if pending != 0 || commentEnd < len(lastLine) {
		return "", false
	}
	if after := trailingTextAfterFence(lastLine, fenceBeforeLast); after != "" {
		if _, tags := trailingTags(" "+after, 0, 1+len(after)); len(tags) > 0 {
			return "", false
		}
	}
	return normalized, true
}

func trailingTextAfterFence(line string, open int) string {
	closeEnd := 0
	for i := 0; i < len(line); {
		if open == 0 && line[i] == '\\' && i+1 < len(line) {
			i += 2
			continue
		}
		if line[i] != '\'' {
			i++
			continue
		}
		end := singleQuoteRunEnd(line, i, len(line))
		width := end - i
		if open != 0 && width == open {
			open = 0
			closeEnd = end
		} else if open == 0 && width >= 3 {
			open = width
		}
		i = end
	}
	return strings.TrimSpace(line[closeEnd:])
}

func (e *Editor) editTranslation(block Block, slot translationSlot, value, to string) ([]sourceEdit, bool) {
	return e.editTranslationValue(block, slot, value, to, false)
}

func (e *Editor) editTranslationValue(block Block, slot translationSlot, value, to string, allowFenced bool) ([]sourceEdit, bool) {
	line := block.Line
	_, fenced := rawFence(value, 0)
	if block.Kind == SpeakerDeclaration {
		if fenced || scriptSyntaxEnd(value, 0, len(value)) < len(value) {
			return nil, false
		}
		if part := slot.placeholder; part != nil && value != "" {
			start := skipSpace(e.Text, part.start, part.end)
			name := speakerNameLiteral(value, 0, e.Text[part.literalEnd:line.End])
			return []sourceEdit{{start: start, end: part.literalEnd, text: to + "=" + name}}, false
		}
		if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' && (slot.speaker == nil || !slot.speaker.quoted) {
			// Core removes one enclosing pair. Add it when both quotes
			// belong to the name itself.
			value = `"` + value + `"`
		}
		if slot.speaker != nil {
			if value == "" {
				if edit, ok := e.removeTranslation(block, slot); ok {
					return []sourceEdit{edit}, false
				}
				return nil, false
			}
		} else if value != "" {
			at := trimSpaceEnd(e.Text, line.ContentStart, scriptSyntaxEnd(e.Text, line.ContentStart, line.End))
			return []sourceEdit{{start: at, end: at, text: " | " + to + "=" + value}}, false
		}
	} else if fenced {
		if !allowFenced || block.Kind == Option {
			// A raw fence can consume source lines outside the translated field.
			// Interactive editing rejects fences; CSV import allows balanced fences on beats.
			return nil, false
		}
		normalized, ok := validFencedTranslation(value)
		if !ok {
			return nil, false
		}
		eolLine := slot.insertAfter
		if slot.target != nil {
			eolLine = slot.target.line
		}
		value = strings.ReplaceAll(normalized, "\n", e.eol(eolLine))
	}
	if span := slot.target; span != nil {
		if block.Kind == Option && span.option != nil && span.line == block.LineIndex && strings.Contains(value, "]") {
			// A standalone variant can hold closing brackets in its text. The
			// inline marker grammar reads the first bracket as a delimiter.
			_, remainder := inlineOptionLabels(e.Text, line)
			if strings.HasPrefix(remainder, "->") || strings.HasPrefix(remainder, "=>") {
				return nil, false
			}
			remove, _ := e.removeTranslation(block, slot)
			return []sourceEdit{e.insertTranslationLine(slot.insertAfter, slot.indent+localizedOptionText(to, value)), remove}, false
		}
		targetMultiline := e.lastRawLine(span.line) > span.line
		// Inherited same-line decorators belong to the beat. Changing text
		// cannot add a decorator or consume an existing one.
		if line := e.Script.Lines[span.line]; line.Kind == Translation {
			if !fenced && !targetMultiline {
				probe := e.Text[line.ContentStart:span.start] + value + e.Text[span.end:line.End]
				classified := classifyLine(probe, 0, len(probe), len(probe))
				if len(classified.Tags) != len(line.Tags) {
					return nil, false
				}
				if len(line.Tags) > 0 && probe[classified.Tags[0].Start:] != e.Text[line.Tags[0].Start:line.End] {
					return nil, false
				}
			} else if !fenced {
				if scriptSyntaxEnd(value, 0, len(value)) < len(value) {
					return nil, false
				}
				if _, tags := trailingTags(" "+value, 0, 1+len(value)); len(tags) > 0 {
					return nil, false
				}
			}
		}
		start, end := e.localizedRange(span)
		if span.option != nil {
			start, end = span.option.start, span.option.end
		}
		return []sourceEdit{{start: start, end: end, text: value}}, value == ""
	}
	if value == "" {
		return nil, false
	}
	if block.Kind != Option {
		if !fenced {
			if scriptSyntaxEnd(value, 0, len(value)) < len(value) {
				return nil, false
			}
			if _, tags := trailingTags(" "+value, 0, 1+len(value)); len(tags) > 0 {
				return nil, false
			}
		}
		return []sourceEdit{e.insertTranslationLine(slot.insertAfter, slot.indent+"@"+to+": "+value)}, false
	}
	insert := e.insertTranslationLine(slot.insertAfter, slot.indent+localizedOptionText(to, value))
	if at := slot.inlineDestination; at != 0 {
		if strings.Contains(value, "]") {
			return nil, false
		}
		insert = sourceEdit{start: at, end: at, text: " " + localizedOptionText(to, value)}
	}
	if label := slot.plainOption; label != nil && line.OriginalLocale != "" {
		return []sourceEdit{insert, {
			start: label.bracketStart, end: label.bracketEnd,
			text: localizedOptionText(line.OriginalLocale, e.Text[label.start:label.end]),
		}}, false
	}
	return []sourceEdit{insert}, false
}

func localizedOptionText(language, value string) string {
	return "[@" + language + ": \"" + value + "\"]"
}

func (e *Editor) insertTranslationLine(after int, text string) sourceEdit {
	line := e.Script.Lines[after]
	eol := e.eol(after)
	if line.Next == line.End {
		return sourceEdit{start: line.End, end: line.End, text: eol + text}
	}
	return sourceEdit{start: line.Next, end: line.Next, text: text + eol, beforeLine: true}
}

func (e *Editor) removeTranslation(block Block, slot translationSlot) (sourceEdit, bool) {
	span := slot.target
	if span == nil {
		return sourceEdit{}, false
	}
	line := e.Script.Lines[span.line]
	if part := slot.speaker; part != nil {
		var start, end int
		switch {
		case part.start != slot.speakerHead:
			start = trimSpaceEnd(e.Text, slot.speakerHead, part.start-1)
			end = trimSpaceEnd(e.Text, part.start, part.end)
		case part.end < scriptSyntaxEnd(e.Text, slot.speakerHead, line.End):
			start = skipSpace(e.Text, part.start, part.end)
			end = skipSpace(e.Text, part.end+1, line.End)
		default:
			// Core requires a declared speaker to have at least one name.
			return sourceEdit{}, false
		}
		return sourceEdit{start: start, end: end}, true
	}
	if label := span.option; label != nil && span.line == block.LineIndex {
		start := trimSpaceEnd(e.Text, line.ContentStart+1, label.bracketStart)
		return sourceEdit{start: start, end: label.bracketEnd}, true
	}
	if len(line.Tags) > 0 {
		return sourceEdit{start: line.ContentStart, end: line.Tags[0].Start}, true
	}
	if comment := scriptSyntaxEnd(e.Text, line.ContentStart, line.End); comment < line.End {
		return sourceEdit{start: line.ContentStart, end: comment}, true
	}
	start := line.Start
	if line.End == line.Next && span.line > 0 {
		// Keep the inherited absence of a terminal newline when removing
		// the last physical line.
		start = e.Script.Lines[span.line-1].End
	}
	return sourceEdit{start: start, end: line.Next, dropID: e.ids[span.line]}, true
}

func (e *Editor) finishTranslation() {
	e.translationSpaces = ""
	id := e.translationEmpty
	e.translationEmpty = 0
	if id == 0 {
		return
	}
	block, ok := e.block(id)
	if !ok {
		return
	}
	cell, ok := block.Cell(TranslationField)
	if ok && cell.Text == "" {
		if edit, ok := e.removeTranslation(block, e.translationSlots[id]); ok {
			e.apply(edit)
		}
	}
}
