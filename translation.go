package ktory

import (
	"strings"

	"ktorium/internal/locale"
)

// TranslationLanguages returns the pair used by the translation projection.
// An empty source shows each beat or option in its own original language.
// An empty target means that the author has yet to select a second language.
func (e *Editor) TranslationLanguages() (from, to string) {
	from, to = e.translationFrom, e.translationTo
	if to == "" {
		to = e.translationDefaultTo
	}
	if to == "" || locale.Equal(from, to) {
		source := from
		if source == "" {
			source = e.Script.Language
		}
		to = ""
		for _, language := range e.Script.Languages {
			if !locale.LegacyChinese(language) && !locale.Equal(language, source) {
				to = language
				break
			}
		}
	}
	return from, to
}

// SelectedTranslationLanguages returns the author's preferences without
// substituting the current script's automatic pair.
func (e *Editor) SelectedTranslationLanguages() (from, to string) {
	return e.translationFrom, e.translationTo
}

func (e *Editor) SetTranslationLanguages(from, to string) {
	e.CancelPairDeletion()
	if !validLanguage(from) {
		from = ""
	}
	if !validLanguage(to) {
		to = ""
	}
	e.finishTranslation()
	e.translationFrom, e.translationTo = locale.Normalize(from), locale.Normalize(to)
	e.translationDefaultTo = ""
	if e.Mode == TranslationMode {
		_, e.translationDefaultTo = e.TranslationLanguages()
		e.typing = typingRun{}
		e.project()
		if cell, ok := e.block(e.Cursor.Block); ok {
			e.place(translationPosition(cell), false)
		} else {
			e.place(e.firstBody(), false)
		}
	}
}

func (e *Editor) TranslationProgress() (translated, total int) {
	if e.Mode != TranslationMode {
		return 0, 0
	}
	_, to := e.TranslationLanguages()
	for _, block := range e.Blocks {
		if !block.TargetIsOriginal && (block.Line.IsBeat() || block.Kind == Option || block.Kind == SpeakerDeclaration) {
			total++
			if to != "" && !block.Untranslated {
				translated++
			}
		}
	}
	return translated, total
}

func translationPosition(block Block) Position {
	if len(block.Fields) != 0 {
		return Position{Block: block.ID, Field: block.Fields[0].Field}
	}
	return Position{}
}

func (e *Editor) NextUntranslated(backward bool) bool {
	e.CancelPairDeletion()
	if e.Mode != TranslationMode {
		return false
	}
	index, found := e.blockIndex[e.Cursor.Block]
	direction := 1
	if backward {
		direction = -1
	}
	if !found && !backward {
		index = -1
	}
	for range e.Blocks {
		index = (index + direction + len(e.Blocks)) % len(e.Blocks)
		block := e.Blocks[index]
		if block.Untranslated && len(block.Fields) != 0 {
			e.SetCursor(translationPosition(block), false)
			return true
		}
	}
	return false
}

type localizedSpan struct {
	line, start, end int
	option           *optionLabel
}

type translationSlot struct {
	source            *localizedSpan
	target            *localizedSpan // nil means the target variant has no dedicated source range.
	plainOption       *optionLabel
	speaker           *speakerPart
	placeholder       *speakerPart
	speakerHead       int
	insertAfter       int
	inlineDestination int
	indent            string
}

type translationProjection struct {
	editor       *Editor
	from, to     string
	linesOwned   map[int][]int
	editingBlank int
}

func (e *Editor) newTranslationProjection(appendBlock func(Block)) *translationProjection {
	from, to := e.TranslationLanguages()
	tx := &translationProjection{editor: e, from: from, to: to, linesOwned: make(map[int][]int)}
	if prev := e.translationSlots[e.Cursor.Block].source; e.Cursor.Field == TranslationField && prev != nil && prev.start == prev.end {
		// The first keystroke on a blank beat must not make the active
		// translation its own read-only source.
		tx.editingBlank = e.Cursor.Block
	}
	clear(e.translationSlots)
	for i, line := range e.Script.Lines {
		if line.Kind == Translation {
			tx.linesOwned[line.Owner] = append(tx.linesOwned[line.Owner], i)
		}
	}
	for _, speaker := range e.Script.Speakers {
		index := speaker.LineIndex
		line := e.Script.Lines[index]
		block := Block{ID: e.ids[index], Kind: SpeakerDeclaration, Line: line, LineIndex: index, SpeakerName: speaker.ID}
		block.Original, block.SourceLocale = speaker.DisplayName(from, e.Script.Language)
		id, head, parts := speakerParts(e.Text, line)
		slot := translationSlot{speakerHead: head, insertAfter: index}
		for _, part := range parts {
			if len(parts) == 1 && IsSpeakerFallbackName(id, part.language, part.name(e.Text)) {
				slot.placeholder = &part
			} else if locale.Equal(part.language, to) {
				slot.speaker = &part
				slot.target = &localizedSpan{line: index, start: part.valueStart, end: part.valueEnd}
			}
		}
		tx.finish(&block, slot)
		appendBlock(block)
	}
	return tx
}

func (tx *translationProjection) beat(block *Block) {
	e, index, line := tx.editor, block.LineIndex, block.Line
	start, end := e.bodyBounds(index)
	base := &localizedSpan{line: index, start: start, end: trimSpaceEnd(e.Text, start, end)}
	original := line.OriginalLocale
	var source *localizedSpan
	slot := translationSlot{insertAfter: e.lastRawLine(index), indent: e.lineIndent(index) + "  "}
	for _, i := range tx.linesOwned[index] {
		loc := e.Script.Lines[i]
		span := &localizedSpan{line: i, start: loc.BodyStart, end: trimSpaceEnd(e.Text, loc.BodyStart, loc.BodyEnd)}
		if locale.Equal(loc.Language, tx.from) {
			source = span
		}
		if locale.Equal(loc.Language, line.OriginalLocale) {
			base = span
		} else if original == "" && base.start == base.end && span.start != span.end && tx.editingBlank != block.ID {
			base, original = span, loc.Language
		}
		if locale.Equal(loc.Language, tx.to) {
			slot.target = span
		}
		slot.insertAfter = e.lastRawLine(i)
		if loc.Indent > line.Indent {
			slot.indent = e.lineIndent(i)
		}
	}
	nameLocale := tx.to
	if nameLocale == "" {
		nameLocale = line.OriginalLocale
	}
	block.SpeakerName, block.SpeakerLocale = e.SpeakerDisplayNameFor(line.Speaker, nameLocale)
	slot.source = tx.setSource(block, source, base, original)
	tx.finish(block, slot)
}

func (tx *translationProjection) option(block *Block, option choiceOption) {
	e, index, line := tx.editor, block.LineIndex, block.Line
	slot := translationSlot{insertAfter: e.lastRawLine(option.afterText), indent: e.lineIndent(index) + "  "}
	if option.afterText > index && e.Script.Lines[option.afterText].Indent > line.Indent {
		slot.indent = e.lineIndent(option.afterText)
	}
	var source, base *localizedSpan
	setVariant := func(language string, span *localizedSpan) {
		if span.line == option.textLine {
			if start, end := option.textRange(e.Script.Lines); start == span.start && end == span.end {
				base = span
			}
		}
		span.start = skipSpace(e.Text, span.start, span.end)
		span.end = trimSpaceEnd(e.Text, span.start, span.end)
		if locale.Equal(language, tx.from) {
			source = span
		}
		if locale.Equal(language, tx.to) && tx.to != "" {
			slot.target = span
		}
	}
	labels, remainder := inlineOptionLabels(e.Text, line)
	for _, label := range labels {
		setVariant(label.language, &localizedSpan{line: index, start: label.start, end: label.end, option: &label})
		if label.language == "" {
			slot.plainOption = &label
		}
	}
	if len(labels) == 0 && line.BodyStart < line.BodyEnd && remainder != "" {
		base = &localizedSpan{line: index, start: line.BodyStart, end: line.BodyEnd}
	}
	if option.afterText > index || len(labels) > 1 {
		slot.plainOption = nil
	}
	for i := index + 1; i <= option.afterText; i++ {
		loc := e.Script.Lines[i]
		if loc.Kind == OptionTranslation && loc.Owner == index {
			label, _ := bracketLabel(e.Text, loc.ContentStart, scriptSyntaxEnd(e.Text, loc.ContentStart, loc.End))
			setVariant(loc.Language, &localizedSpan{line: i, start: loc.BodyStart, end: loc.BodyEnd, option: &label})
			if len(labels) == 0 && i == index+1 && i == option.afterText && loc.Language == "" {
				slot.plainOption = &label
			}
		}
	}
	slot.source = tx.setSource(block, source, base, option.language)
	// Core forbids indented labels under a shorthand branch. Place additional
	// variants in front of the shorthand, leaving the branch itself untouched.
	if strings.HasPrefix(remainder, "->") || strings.HasPrefix(remainder, "=>") {
		slot.inlineDestination = line.ContentStart + 1
		if len(labels) != 0 {
			slot.inlineDestination = labels[len(labels)-1].bracketEnd
		}
	}
	tx.finish(block, slot)
}

func (tx *translationProjection) setSource(block *Block, source, base *localizedSpan, original string) *localizedSpan {
	block.SourceLocale = original
	block.TargetIsOriginal = tx.to != "" && locale.Equal(tx.to, original)
	if tx.from == "" || locale.Equal(tx.from, original) {
		source = base
	} else if source == nil || source.start == source.end {
		source = base
		block.SourceFallback = true
	} else {
		block.SourceLocale = tx.from
	}
	if source != nil {
		e := tx.editor
		block.Original = e.localizedText(source)
		block.Multiline = e.Script.Lines[source.line].Multiline ||
			base != nil && e.Script.Lines[base.line].Multiline
	}
	return source
}

func (tx *translationProjection) finish(block *Block, slot translationSlot) {
	e := tx.editor
	e.translationSlots[block.ID] = slot
	if block.TargetIsOriginal {
		block.Fields = []Cell{{Field: StopField, Start: block.Line.Start, End: block.Line.End}}
		return
	}
	value := slot.target
	if value != nil {
		block.Multiline = block.Multiline || e.Script.Lines[value.line].Multiline
	}
	block.Untranslated = tx.to != "" && (value == nil || value.start == value.end)
	if tx.to == "" || block.Multiline {
		block.Fields = []Cell{{Field: StopField, Start: block.Line.Start, End: block.Line.End}}
		return
	}
	if value == nil {
		at := e.Script.Lines[slot.insertAfter].End
		value = &localizedSpan{start: at, end: at}
	}
	block.Fields = []Cell{e.cell(TranslationField, value.start, value.end)}
}

func (e *Editor) lastRawLine(index int) int {
	last := index
	for last+1 < len(e.Script.Lines) && e.Script.Lines[last+1].Kind == RawContinuation &&
		e.Script.Lines[last+1].Owner == index {
		last++
	}
	return last
}

func (e *Editor) localizedRange(span *localizedSpan) (int, int) {
	last := e.lastRawLine(span.line)
	if last == span.line {
		return span.start, span.end
	}
	// The closing physical line can carry the beat's tags and comment.
	// Keep the fence and its contents while excluding that suffix.
	fence, _ := rawFence(e.Text[span.start:span.end], 0)
	for _, line := range e.Script.Lines[span.line+1 : last] {
		fence, _ = rawFence(e.Text[line.Start:line.End], fence)
	}
	line := e.Script.Lines[last]
	end, pending := scanScriptComment(e.Text, line.Start, line.End, true, fence)
	if pending == 0 {
		end, _ = trailingTags(e.Text, line.Start, end)
		if end < line.End {
			end = trimSpaceEnd(e.Text, line.Start, end)
		}
	}
	return span.start, end
}

func (e *Editor) localizedText(span *localizedSpan) string {
	start, end := e.localizedRange(span)
	return e.Text[start:end]
}
