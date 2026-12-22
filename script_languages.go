package ktory

import (
	tags "ktorium/internal/locale"
	"strings"
)

// TranslationProgressFor applies the translation view's counting rules to a
// target without changing the manuscript's active view or language choices.
func (e *Editor) TranslationProgressFor(locale string) (translated, total int) {
	view := e.tableProjection()
	view.translationTo = tags.Normalize(locale)
	view.project()
	return view.TranslationProgress()
}

// FirstTranslationLine finds the first untranslated beat, or the first beat
// when all are complete. An option is the fallback in a script without beats.
// A negative result means there is no such source line.
func (e *Editor) FirstTranslationLine() int {
	firstBeat, firstOption, missingOption := -1, -1, -1
	for _, block := range e.Blocks {
		switch {
		case block.Line.IsBeat() && !block.Draft:
			if block.Untranslated {
				return block.LineIndex
			}
			if firstBeat < 0 {
				firstBeat = block.LineIndex
			}
		case block.Kind == Option && !block.Draft:
			if missingOption < 0 && block.Untranslated {
				missingOption = block.LineIndex
			}
			if firstOption < 0 {
				firstOption = block.LineIndex
			}
		}
	}
	if firstBeat >= 0 {
		return firstBeat
	}
	if missingOption >= 0 {
		return missingOption
	}
	return firstOption
}

// TranslationRemovalCount counts removable source variants, including variants
// that have no text. ExcludedLine is a one-based Core diagnostic line, or zero.
func (e *Editor) TranslationRemovalCount(locale string, excludedLine int) int {
	_, count := e.translationRemoval(locale, excludedLine)
	return count
}

// DeleteTranslationLanguage removes the locale's non-original variants in one
// undo step. Language declarations and paragraph-local original values remain.
func (e *Editor) DeleteTranslationLanguage(locale string, excludedLine int) bool {
	edits, _ := e.translationRemoval(locale, excludedLine)
	return e.applyScriptSettings(edits...)
}

func (e *Editor) translationRemoval(locale string, excludedLine int) (edits []sourceEdit, count int) {
	if locale == "" {
		return nil, 0
	}
	locale = tags.Normalize(locale)
	lines := e.Script.Lines
	// With no bare original or declared language, the first nonempty
	// translation provides the source. Preserve it during bulk removal.
	taggedOriginals := make(map[int]string)
	for index, line := range lines {
		if line.Kind == Translation && line.Owner >= 0 && line.BodyStart < line.BodyEnd && taggedOriginals[line.Owner] == "" {
			owner := lines[line.Owner]
			if owner.OriginalLocale == "" && owner.BodyStart == owner.BodyEnd {
				taggedOriginals[line.Owner] = line.Language
			}
		}
		if index+1 == excludedLine {
			continue
		}
		switch {
		case line.Kind == Translation || line.Kind == OptionTranslation:
			if line.Owner < 0 || !tags.Equal(locale, line.Language) {
				continue
			}
			owner := lines[line.Owner]
			if line.SectionStart != owner.SectionStart || line.Indent <= owner.Indent || tags.Equal(locale, owner.OriginalLocale) {
				continue
			}
			if tags.Equal(locale, taggedOriginals[line.Owner]) || line.Kind == OptionTranslation && tags.Equal(locale, e.structure.options[line.Owner].language) {
				continue
			}
			last := e.lastRawLine(index)
			if (index+1 <= excludedLine && excludedLine <= last+1) || line.Owner+1 == excludedLine {
				continue
			}
			edits = append(edits, e.removeTranslationLines(index, last))
			count++
		case line.Kind == Option && !tags.Equal(locale, e.structure.options[index].language):
			labels, _ := inlineOptionLabels(e.Text, line)
			for _, label := range labels {
				if tags.Equal(locale, label.language) {
					start := trimSpaceEnd(e.Text, line.ContentStart+1, label.bracketStart)
					edits = append(edits, sourceEdit{start: start, end: label.bracketEnd})
					count++
				}
			}
		}
	}
	if tags.Equal(locale, e.Script.Language) {
		return edits, count
	}
	speakers, _ := e.speakerSources(false)
	for _, speaker := range speakers {
		if speaker.Error != "" || speaker.Line+1 == excludedLine {
			continue
		}
		index := speaker.Line
		line := lines[index]
		if excludedLine > index+1 && excludedLine <= len(lines) && lines[excludedLine-1].Owner == index {
			continue
		}
		id, mappingStart, parts := speaker.ID, speaker.mappingStart, speaker.parts
		var matches []int
		for i, part := range parts {
			if tags.Equal(locale, part.language) && (len(parts) != 1 || !IsSpeakerFallbackName(id, part.language, part.name(e.Text))) {
				matches = append(matches, i)
			}
		}
		if len(matches) == 0 {
			continue
		}
		change := removeSpeakerParts(e.Text, line, mappingStart, parts, matches)
		if len(matches) == len(parts) {
			if id == "" {
				// With no explicit ID, retain the first display name as the
				// invocation alias and remove its association with the locale.
				part := parts[0]
				start := skipSpace(e.Text, part.start, part.end)
				separator := strings.IndexAny(e.Text[start:part.end], "=:") + start
				end := trimSpaceEnd(e.Text, start, separator)
				change = []sourceEdit{{start: start, end: end, text: "und"}}
				if len(parts) > 1 {
					change = append(change, removeSpeakerParts(e.Text, line, mappingStart, parts, matches[1:])...)
				}
			} else {
				change[0].text = speakerFallbackMapping(id)
			}
		}
		edits = append(edits, change...)
		count += len(matches)
	}
	return edits, count
}

func removeSpeakerParts(text string, line Line, mappingStart int, parts []speakerPart, matches []int) []sourceEdit {
	var edits []sourceEdit
	for first := 0; first < len(matches); {
		last := first + 1
		for last < len(matches) && matches[last] == matches[last-1]+1 {
			last++
		}
		edits = append(edits, removeSpeakerPartRange(text, line, mappingStart, parts, matches[first], matches[last-1]))
		first = last
	}
	return edits
}

func removeSpeakerPartRange(text string, line Line, mappingStart int, parts []speakerPart, first, last int) sourceEdit {
	start := skipSpace(text, parts[first].start, parts[first].end)
	end := trimSpaceEnd(text, parts[last].start, parts[last].end)
	if first > 0 && last+1 < len(parts) {
		start, end = parts[first].start, parts[last+1].start
	} else if first > 0 {
		start = trimSpaceEnd(text, mappingStart, parts[first].start-1)
	} else if last+1 < len(parts) {
		end = skipSpace(text, parts[last+1].start, line.End)
	}
	return sourceEdit{start: start, end: end}
}

func (e *Editor) removeTranslationLines(first, last int) sourceEdit {
	start, end := e.Script.Lines[first], e.Script.Lines[last]
	if first == last {
		if len(start.Tags) > 0 {
			return sourceEdit{start: start.ContentStart, end: start.Tags[0].Start}
		}
		if comment := start.CommentStart(e.Text); comment < start.End {
			return sourceEdit{start: start.ContentStart, end: comment}
		}
	} else {
		open, _ := rawFence(e.Text[start.BodyStart:start.BodyEnd], 0)
		for _, line := range e.Script.Lines[first+1 : last] {
			open, _ = rawFence(e.Text[line.Start:line.End], open)
		}
		comment, pending := scanScriptComment(e.Text, end.ContentStart, end.End, true, open)
		if pending == 0 {
			_, tags := trailingTags(e.Text, end.ContentStart, comment)
			if len(tags) > 0 {
				return sourceEdit{start: start.ContentStart, end: tags[0].Start}
			}
			if comment < end.End {
				return sourceEdit{start: start.ContentStart, end: comment}
			}
		}
	}
	at := start.Start
	if at == 0 && strings.HasPrefix(e.Text, "\ufeff") {
		at = len("\ufeff")
	}
	return sourceEdit{start: at, end: end.Next, dropID: e.ids[first]}
}

// ValidScriptLanguage accepts the basic language-tag form used in language
// pickers, including private-use tags and alphanumeric subtags.
func ValidScriptLanguage(language string) bool {
	primary, rest, more := strings.Cut(language, "-")
	if strings.ContainsFunc(primary, func(r rune) bool { return !asciiLetter(r) }) ||
		(len(primary) < 2 || len(primary) > 8) && !(strings.EqualFold(primary, "x") && more) {
		return false
	}
	for more {
		var part string
		part, rest, more = strings.Cut(rest, "-")
		if len(part) == 0 || len(part) > 8 || strings.ContainsFunc(part, func(r rune) bool {
			return !asciiLetter(r) && (r < '0' || r > '9')
		}) {
			return false
		}
	}
	return true
}

// ValidLanguageDeclarationValue follows Core's existing file-header syntax.
// The custom-language picker accepts the narrower language-tag form.
func ValidLanguageDeclarationValue(value string) bool {
	return value != "" && !strings.ContainsFunc(value, func(r rune) bool {
		return !asciiLetter(r) && (r < '0' || r > '9') && r != '-' && r != '_'
	})
}
