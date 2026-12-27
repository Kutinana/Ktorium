package ktory

import (
	"slices"
	"strings"
	"time"
)

// TextRange is a byte range in the script source.
type TextRange struct{ Start, End int }

// SearchRangeKind classifies a source span for ScriptMode Replace All review.
type SearchRangeKind uint8

const (
	SearchRangeProse SearchRangeKind = iota
	SearchRangeSpeaker
	SearchRangeComment
	SearchRangeTag
	SearchRangeSyntax
)

// Structural reports whether the span touches script syntax, tags, or comments
// outside ordinary prose and speaker names.
func (k SearchRangeKind) Structural() bool {
	return k == SearchRangeComment || k == SearchRangeTag || k == SearchRangeSyntax
}

// ClassifySearchRange categorizes a source span on block b as prose, speaker,
// comment, tag, or control syntax.
func (e *Editor) ClassifySearchRange(b Block, span TextRange) SearchRangeKind {
	e.materialize()
	if span.End <= span.Start {
		return SearchRangeSyntax
	}
	prose, speakers := e.safeSearchRanges(b)
	for _, sp := range speakers {
		if sp.Start <= span.Start && span.End <= sp.End {
			return SearchRangeSpeaker
		}
	}
	for _, p := range prose {
		if p.Start <= span.Start && span.End <= p.End {
			return SearchRangeProse
		}
	}
	line := b.Line
	comment := scriptTokenCommentStart(e.Text, line)
	if comment < line.End && span.End > comment {
		if span.Start >= comment {
			return SearchRangeComment
		}
		return SearchRangeSyntax
	}
	if line.Kind != Command {
		for _, tag := range line.Tags {
			if span.Start < tag.End && span.End > tag.Start {
				return SearchRangeTag
			}
		}
		if comment < line.End && (line.IsBeat() || line.Kind == Translation || line.Kind == Option || line.Kind == OptionTranslation) {
			_, tags := trailingTags(e.Text, line.BodyStart, max(line.BodyStart, trimSpaceEnd(e.Text, line.ContentStart, comment)))
			for _, tag := range tags {
				if span.Start < tag.End && span.End > tag.Start {
					return SearchRangeTag
				}
			}
		}
	}
	return SearchRangeSyntax
}

func (e *Editor) safeSearchRanges(b Block) (prose, speakers []TextRange) {
	line := b.Line
	switch line.Kind {
	case Dialogue:
		speakers = append(speakers, TextRange{line.ContentStart, line.ContentStart + len(line.Speaker)})
		fallthrough
	case Narration, Translation, OptionTranslation:
		prose = append(prose, TextRange{line.BodyStart, e.searchProseEnd(line, line.BodyEnd)})
	case Option:
		labels, _ := inlineOptionLabels(e.Text, line)
		for _, label := range labels {
			prose = append(prose, TextRange{label.start, label.end})
		}
		if len(labels) == 0 && line.OptionTransfer.Kind == 0 {
			prose = append(prose, TextRange{line.BodyStart, e.searchProseEnd(line, line.BodyEnd)})
		}
	case RawContinuation:
		if line.Owner >= 0 {
			end := line.End
			lines := e.Script.Lines
			if b.LineIndex+1 == len(lines) || lines[b.LineIndex+1].Kind != RawContinuation {
				owner := lines[line.Owner]
				span := &localizedSpan{line: line.Owner, start: owner.BodyStart, end: owner.BodyEnd}
				end = min(end, span.start+len(e.localizedText(span)))
			}
			prose = append(prose, TextRange{line.Start, end})
		}
	case SpeakerDeclaration:
		id, start, _, parts, _ := speakerDeclarationParts(e.Text, line)
		if id != "" {
			speakers = append(speakers, TextRange{start, start + len(id)})
		}
		for _, part := range parts {
			speakers = append(speakers, TextRange{part.valueStart, part.valueEnd})
		}
	}
	return prose, speakers
}

// SearchTextRanges maps visible prose and speaker names to their source.
// In Performance the search field is RawField. In Translation, field 0
// denotes the original column.
func (e *Editor) SearchTextRanges(b Block, field Field) (prose, speakers []TextRange) {
	e.materialize()
	line := b.Line
	switch e.Mode {
	case Writing:
		if cell, ok := b.Cell(field); ok {
			switch field {
			case BodyField, OptionField:
				end := cell.End
				if field == BodyField {
					end = e.searchProseEnd(line, end)
				}
				prose = append(prose, TextRange{cell.Start, end})
			case SpeakerField:
				speakers = append(speakers, TextRange{cell.Start, cell.End})
			}
		}
	case TranslationMode:
		if b.Kind == SpeakerDeclaration || field != 0 && field != TranslationField {
			return nil, nil
		}
		slot := e.translationSlots[b.ID]
		span := slot.source
		if field == TranslationField {
			span = slot.target
		}
		if span != nil {
			end := span.start + len(e.localizedText(span))
			if span.option == nil && !e.Script.Lines[span.line].Multiline {
				end = e.searchProseEnd(e.Script.Lines[span.line], end)
			}
			prose = append(prose, TextRange{span.start, end})
		}
	case Performance:
		prose, speakers = e.safeSearchRanges(b)
	case ScriptMode:
		switch line.Kind {
		case Dialogue:
			speakers = append(speakers, TextRange{line.ContentStart, line.ContentStart + len(line.Speaker)})
		case SpeakerDeclaration:
			id, start, _, parts, _ := speakerDeclarationParts(e.Text, line)
			if id != "" {
				speakers = append(speakers, TextRange{start, start + len(id)})
			}
			for _, part := range parts {
				speakers = append(speakers, TextRange{part.valueStart, part.valueEnd})
			}
		}
		prose = subtractTextRanges(TextRange{line.Start, line.End}, speakers)
	}
	return prose, speakers
}

func subtractTextRanges(full TextRange, excluded []TextRange) []TextRange {
	if full.End <= full.Start {
		return nil
	}
	if len(excluded) == 0 {
		return []TextRange{full}
	}
	sorted := slices.Clone(excluded)
	slices.SortFunc(sorted, func(a, b TextRange) int { return a.Start - b.Start })
	var kept []TextRange
	at := full.Start
	for _, ex := range sorted {
		if ex.End <= at || ex.Start >= full.End {
			continue
		}
		if ex.Start > at {
			kept = append(kept, TextRange{at, ex.Start})
		}
		at = max(at, min(ex.End, full.End))
	}
	if at < full.End {
		kept = append(kept, TextRange{at, full.End})
	}
	return kept
}

func (e *Editor) searchProseEnd(line Line, end int) int {
	comment, _ := scanScriptComment(e.Text, line.ContentStart, line.End, true, 0)
	if comment >= line.End {
		return end
	}
	beforeTags, _ := trailingTags(e.Text, line.BodyStart, max(line.BodyStart, trimSpaceEnd(e.Text, line.ContentStart, comment)))
	return min(end, beforeTags)
}

// ReplaceSearchText applies disjoint ranges from SearchTextRanges together.
// Searches are line based, so preserve the script's line boundaries and IDs.
// Pass either a single replacement applied to all ranges or one replacement
// per range.
func (e *Editor) ReplaceSearchText(source string, ranges []TextRange, replacements ...string) bool {
	if len(ranges) == 0 || (len(replacements) != 1 && len(replacements) != len(ranges)) {
		return false
	}
	e.FinishWritingInput()
	if e.Text != source {
		return false
	}
	type textEdit struct {
		span TextRange
		text string
	}
	edits := make([]textEdit, len(ranges))
	for i, r := range ranges {
		rep := replacements[0]
		if len(replacements) == len(ranges) {
			rep = replacements[i]
		}
		edits[i] = textEdit{span: r, text: translationNewlines.Replace(rep)}
	}
	slices.SortFunc(edits, func(a, b textEdit) int { return a.span.Start - b.span.Start })
	var text strings.Builder
	text.Grow(len(e.Text))
	starts := make([]sourceLineID, len(e.ids))
	at, line := 0, 0
	for _, ed := range edits {
		r := ed.span
		if r.Start < at || r.End <= r.Start || r.End > len(e.Text) || strings.ContainsAny(e.Text[r.Start:r.End], "\r\n") {
			return false
		}
		for line < len(e.Script.Lines) && e.Script.Lines[line].Start <= r.Start {
			starts[line] = sourceLineID{start: text.Len() + e.Script.Lines[line].Start - at, id: e.ids[line]}
			line++
		}
		text.WriteString(e.Text[at:r.Start])
		text.WriteString(ed.text)
		at = r.End
	}
	for ; line < len(e.Script.Lines); line++ {
		starts[line] = sourceLineID{start: text.Len() + e.Script.Lines[line].Start - at, id: e.ids[line]}
	}
	text.WriteString(e.Text[at:])
	if text.String() == e.Text {
		return false
	}
	e.record(0, time.Time{}, false)
	e.setText(text.String())
	e.reparse(starts)
	e.place(e.Cursor, false)
	return true
}
