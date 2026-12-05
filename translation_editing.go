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
	sourceLanguage, targetLanguage := e.TranslationLanguages()
	var defaultLanguage string
	if e.Script.Language == "" && insert != "" {
		defaultLanguage = e.firstTranslationBaseLanguage(sourceLanguage)
	}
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
			originalLocale := block.Line.OriginalLocale
			if originalLocale == "" {
				originalLocale = defaultLanguage
			}
			change, empty := e.editTranslation(block, slot, value, targetLanguage, originalLocale)
			if defaultLanguage != "" && len(change) > 0 && replacement != "" && value != "" {
				if block.Kind != SpeakerDeclaration && strings.EqualFold(originalLocale, targetLanguage) {
					change = nil
					caret.Offset = 0
					e.translationSpaces = ""
				}
				edits = append(edits, e.addDefaultLanguage(defaultLanguage))
			}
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

func (e *Editor) editTranslation(block Block, slot translationSlot, value, to, originalLocale string) ([]sourceEdit, bool) {
	line := block.Line
	if block.Kind == SpeakerDeclaration {
		if scriptSyntaxEnd(value, 0, len(value)) < len(value) {
			return nil, false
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
	} else if _, found := rawFence(value, 0); found {
		// A raw fence can consume source lines outside the translated field.
		// Raw spans are entered and edited only in the performance view.
		return nil, false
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
		// Inherited same-line decorators belong to the beat. Changing text
		// cannot add a decorator or consume an existing one.
		if line := e.Script.Lines[span.line]; line.Kind == Translation {
			probe := e.Text[line.ContentStart:span.start] + value + e.Text[span.end:line.End]
			classified := classifyLine(probe, 0, len(probe), len(probe))
			if len(classified.Tags) != len(line.Tags) {
				return nil, false
			}
			if len(line.Tags) > 0 && probe[classified.Tags[0].Start:] != e.Text[line.Tags[0].Start:line.End] {
				return nil, false
			}
		}
		start, end := span.start, span.end
		if span.option != nil {
			start, end = span.option.start, span.option.end
		}
		return []sourceEdit{{start: start, end: end, text: value}}, value == ""
	}
	if value == "" {
		return nil, false
	}
	if block.Kind != Option {
		if scriptSyntaxEnd(value, 0, len(value)) < len(value) {
			return nil, false
		}
		if _, tags := trailingTags(" "+value, 0, 1+len(value)); len(tags) > 0 {
			return nil, false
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
	if label := slot.plainOption; label != nil {
		return []sourceEdit{insert, {
			start: label.bracketStart, end: label.bracketEnd,
			text: localizedOptionText(originalLocale, e.Text[label.start:label.end]),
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

func (e *Editor) firstTranslationBaseLanguage(from string) string {
	primary, _, _ := strings.Cut(from, "-")
	if from != "" && !strings.EqualFold(primary, "und") {
		return from
	}
	language := "en"
	scan := func(text string) {
		for _, r := range text {
			switch {
			case unicode.Is(unicode.Hiragana, r), unicode.Is(unicode.Katakana, r):
				language = "ja"
				return
			case unicode.Is(unicode.Hangul, r) && language != "ja":
				language = "ko"
			case unicode.Is(unicode.Han, r) && language == "en":
				language = "zh"
			}
		}
	}
	openFence := 0
	for _, line := range e.Script.Lines {
		switch {
		case line.IsBeat(), line.Kind == RawContinuation && openFence > 0:
			start := line.BodyStart
			end, fence := scanScriptComment(e.Text, start, line.BodyEnd, true, openFence)
			openFence = fence
			if openFence == 0 && (end < line.BodyEnd || line.Kind == RawContinuation) {
				end, _ = trailingTags(e.Text, line.ContentStart, end)
			}
			scan(e.Text[start:max(start, end)])
		case line.Kind == Option:
			openFence = 0
			labels, remainder := inlineOptionLabels(e.Text, line)
			for _, label := range labels {
				if label.language == "" {
					scan(e.Text[label.start:label.end])
				}
			}
			if len(labels) == 0 && !strings.HasPrefix(remainder, "->") && !strings.HasPrefix(remainder, "=>") {
				scan(remainder)
			}
			if line.Multiline && line.Language == "" {
				openFence, _ = rawFence(e.Text[line.BodyStart:line.BodyEnd], 0)
			}
		case line.Kind == OptionTranslation && line.Language == "":
			scan(e.Text[line.BodyStart:line.BodyEnd])
			openFence, _ = rawFence(e.Text[line.BodyStart:line.BodyEnd], 0)
		default:
			openFence = 0
		}
		if language == "ja" {
			break
		}
	}
	return language
}

func (e *Editor) addDefaultLanguage(language string) sourceEdit {
	index := 0
	for i, line := range e.Script.Lines {
		content := e.Text[line.ContentStart:line.End]
		if strings.HasPrefix(content, "//") && line.Next > line.End {
			index = i + 1
		} else if line.Kind != Blank {
			break
		}
	}
	at := e.Script.Lines[index].Start
	if at == 0 && strings.HasPrefix(e.Text, "\ufeff") {
		at += len("\ufeff")
	}
	return sourceEdit{start: at, end: at, text: "@defaultLang: " + language + e.eol(index), beforeLine: true}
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
