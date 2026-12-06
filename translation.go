package ktory

import "strings"

// TranslationLanguages returns the pair used by the translation projection.
// An empty source shows each beat or option in its own original language.
// An empty target means that the author has yet to select a second language.
func (e *Editor) TranslationLanguages() (from, to string) {
	from, to = e.translationFrom, e.translationTo
	if to == "" {
		to = e.translationDefaultTo
	}
	if to == "" || strings.EqualFold(from, to) {
		source := from
		if source == "" {
			source = e.Script.Language
			if source == "" && len(e.Script.Languages) > 0 {
				source = e.Script.Languages[0]
			}
		}
		to = ""
		for _, language := range e.Script.Languages {
			if !strings.EqualFold(language, source) {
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
	e.translationFrom, e.translationTo = from, to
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
	_, to := e.TranslationLanguages()
	for range e.Blocks {
		index = (index + direction + len(e.Blocks)) % len(e.Blocks)
		block := e.Blocks[index]
		_, stale := e.StaleOriginal(block.ID, to)
		if (block.Untranslated || stale) && len(block.Fields) != 0 {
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
	target            *localizedSpan // nil means the target variant has no dedicated source range.
	plainOption       *optionLabel
	speaker           *speakerPart
	speakerHead       int
	insertAfter       int
	inlineDestination int
	indent            string
}

// A parsed item's ranges serve every translation pair and the session review.
// Beats without any variants only need their base range in translation mode.
type localizedItem struct {
	base                     *localizedSpan
	original, originalLocale string
	variants                 []localizedVariant
	slot                     translationSlot
}

type localizedVariant struct {
	locale  string
	text    string
	span    *localizedSpan
	speaker *speakerPart
}

func (e *Editor) addVariant(item *localizedItem, locale string, span *localizedSpan, speaker *speakerPart) {
	variant := localizedVariant{locale, e.localizedText(span), span, speaker}
	for i, existing := range item.variants {
		if strings.EqualFold(existing.locale, locale) {
			item.variants[i] = variant
			return
		}
	}
	item.variants = append(item.variants, variant)
}

func (e *Editor) beatContent(index int) localizedItem {
	start, end := e.bodyBounds(index)
	return localizedItem{
		originalLocale: e.Script.Lines[index].OriginalLocale,
		base:           &localizedSpan{line: index, start: start, end: trimSpaceEnd(e.Text, start, end)},
		slot:           translationSlot{insertAfter: e.lastRawLine(index), indent: e.lineIndent(index) + "  "},
	}
}

func (e *Editor) indexTranslations() {
	items := make(map[int]localizedItem)
	for i, line := range e.Script.Lines {
		switch {
		case line.Kind == Option:
			items[e.ids[i]] = e.optionContent(i, e.structure.options[i])
		case line.Kind == Translation && line.Owner >= 0:
			owner := e.Script.Lines[line.Owner]
			id := e.ids[line.Owner]
			item, found := items[id]
			if !found {
				item = e.beatContent(line.Owner)
			}
			span := &localizedSpan{line: i, start: line.BodyStart, end: trimSpaceEnd(e.Text, line.BodyStart, line.BodyEnd)}
			e.addVariant(&item, line.Language, span, nil)
			if strings.EqualFold(line.Language, owner.OriginalLocale) {
				item.base = span
			}
			item.slot.insertAfter = e.lastRawLine(i)
			if line.Indent > owner.Indent {
				item.slot.indent = e.lineIndent(i)
			}
			items[id] = item
		}
	}
	for id, item := range items {
		if item.base != nil {
			item.original = e.localizedText(item.base)
			items[id] = item
		}
	}
	for _, speaker := range e.Script.Speakers {
		i := speaker.lineIndex
		item := localizedItem{original: speaker.displayName("", e.Script.Language), originalLocale: e.Script.Language,
			slot: translationSlot{speakerHead: speaker.head, insertAfter: i}}
		for _, part := range speaker.parts {
			e.addVariant(&item, part.language, &localizedSpan{line: i, start: part.valueStart, end: part.valueEnd}, &part)
		}
		items[e.ids[i]] = item
	}
	e.localized = items
}

type translationProjection struct {
	editor   *Editor
	from, to string
}

func (e *Editor) newTranslationProjection(appendBlock func(Block)) *translationProjection {
	from, to := e.TranslationLanguages()
	tx := &translationProjection{editor: e, from: from, to: to}
	clear(e.translationSlots)
	for _, speaker := range e.Script.Speakers {
		index := speaker.lineIndex
		line := e.Script.Lines[index]
		block := Block{ID: e.ids[index], Kind: SpeakerDeclaration, Line: line, LineIndex: index, SpeakerName: speaker.ID}
		block.SourceLocale = from
		if speaker.Names[strings.ToLower(from)] == "" {
			block.SourceLocale = e.Script.Language
		}
		block.Original = speaker.displayName(from, e.Script.Language)
		tx.item(&block)
		appendBlock(block)
	}
	return tx
}

func (e *Editor) optionContent(index int, option choiceOption) localizedItem {
	line := e.Script.Lines[index]
	item := localizedItem{originalLocale: line.OriginalLocale}
	slot := translationSlot{insertAfter: e.lastRawLine(option.afterText), indent: e.lineIndent(index) + "  "}
	if option.afterText > index && e.Script.Lines[option.afterText].Indent > line.Indent {
		slot.indent = e.lineIndent(option.afterText)
	}
	var base *localizedSpan
	setVariant := func(locale string, span *localizedSpan) {
		span.start = skipSpace(e.Text, span.start, span.end)
		span.end = trimSpaceEnd(e.Text, span.start, span.end)
		switch {
		case strings.EqualFold(locale, line.OriginalLocale):
			base = span
		case locale == "" && base == nil:
			base = span
		}
		if locale != "" {
			e.addVariant(&item, locale, span, nil)
		}
	}
	labels, remainder := option.labels, option.remainder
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
	// Core forbids indented labels under a shorthand branch. Place additional
	// variants in front of the shorthand, leaving the branch itself untouched.
	if strings.HasPrefix(remainder, "->") || strings.HasPrefix(remainder, "=>") {
		slot.inlineDestination = line.ContentStart + 1
		if len(labels) != 0 {
			slot.inlineDestination = labels[len(labels)-1].bracketEnd
		}
	}
	item.base, item.slot = base, slot
	return item
}

func (tx *translationProjection) item(block *Block) {
	e := tx.editor
	item, found := e.localized[block.ID]
	if !found {
		item = e.beatContent(block.LineIndex)
		item.original = e.localizedText(item.base)
	}
	slot := item.slot
	var source *localizedVariant
	for i := range item.variants {
		variant := &item.variants[i]
		if strings.EqualFold(variant.locale, tx.from) {
			source = variant
		}
		if strings.EqualFold(variant.locale, tx.to) {
			slot.target, slot.speaker = variant.span, variant.speaker
		}
	}
	if block.Kind != SpeakerDeclaration {
		block.SourceLocale = block.Line.OriginalLocale
		block.TargetIsOriginal = tx.to != "" && strings.EqualFold(tx.to, block.SourceLocale)
		block.Original = item.original
		block.Multiline = item.base != nil && e.Script.Lines[item.base.line].Multiline
		if tx.from != "" && !strings.EqualFold(tx.from, block.SourceLocale) {
			if source == nil || source.text == "" {
				block.SourceFallback = true
			} else {
				block.SourceLocale, block.Original = tx.from, source.text
				block.Multiline = block.Multiline || e.Script.Lines[source.span.line].Multiline
			}
		}
		if block.Line.IsBeat() {
			nameLocale := tx.to
			if nameLocale == "" {
				nameLocale = block.Line.OriginalLocale
			}
			block.SpeakerName = e.Script.displayName(block.Line.Speaker, nameLocale)
		}
	}
	tx.finish(block, slot)
}

func (tx *translationProjection) finish(block *Block, slot translationSlot) {
	e := tx.editor
	if block.TargetIsOriginal {
		block.Fields = []Cell{{Field: StopField, Start: block.Line.Start, End: block.Line.End}}
		return
	}
	e.translationSlots[block.ID] = slot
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

func (e *Editor) localizedText(span *localizedSpan) string {
	last := e.lastRawLine(span.line)
	if last == span.line {
		return e.Text[span.start:span.end]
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
	return e.Text[span.start:end]
}
