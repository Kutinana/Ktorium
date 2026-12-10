package ktory

import (
	"strings"
	"time"
)

// StartStageTag materializes an empty Performance draft as a provisional raw
// row, using the same undo and projection behavior as typing a raw prefix.
func (e *Editor) StartStageTag(at time.Time) bool {
	if e.Mode != Performance || e.draft == nil || e.draft.id != e.Cursor.Block || e.Cursor != e.Anchor {
		return false
	}
	block, ok := e.CursorBlock()
	if !ok || !block.emptyBeatFields() {
		return false
	}
	e.materializePerformanceRaw(".", at, true, true)
	return true
}

// EditStageTag applies one source edit confined to the current Performance
// row. A committed completion is one undo step, including its final caret.
func (e *Editor) EditStageTag(start, end int, text string, caret int, field Field, at time.Time, typing bool) bool {
	block, ok := e.CursorBlock()
	if !ok || e.Mode != Performance || block.Draft || block.Line.Kind == RawContinuation ||
		start < block.Line.ContentStart || end < start || end > block.Line.End ||
		caret < block.Line.ContentStart || caret > block.Line.End+len(text)-(end-start) ||
		strings.ContainsAny(text, "\r\n") {
		return false
	}
	if e.Text[start:end] != text {
		e.record(0, at, typing)
		e.keepSeparator(block)
		e.apply(sourceEdit{start: start, end: end, text: text})
	}
	e.place(e.positionAt(caret, field), false)
	return true
}

// StagePortrait returns the portrait effective for expression completion.
func (e *Editor) StagePortrait(block Block) string {
	line := block.Line
	index := block.LineIndex
	if line.Kind == Attachment && line.Owner >= 0 && e.Script.Lines[line.Owner].IsBeat() {
		index, line = line.Owner, e.Script.Lines[line.Owner]
	}
	portrait := ""
	for i := index; i < len(e.Script.Lines); i++ {
		part := e.Script.Lines[i]
		if i != index && part.Owner != index {
			break
		}
		if i != index && part.Kind != Attachment {
			continue
		}
		for _, tag := range SourceLineTags(e.Text, e.Script.Lines, i) {
			if strings.EqualFold(tag.Name, "portrait") {
				portrait = parsePortrait(e.Text, tag).id.value
			}
		}
	}
	if portrait != "" {
		if strings.EqualFold(portrait, "none") {
			return ""
		}
		return portrait
	}
	if line.Speaker != "" {
		declarations, aliases := e.speakerDeclarations()
		if i, ok := aliases[line.Speaker]; ok {
			return declarations[i].PortraitID
		}
	}
	return ""
}
