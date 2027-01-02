package ktory

import (
	"maps"
	"strings"
	"time"

	"ktorium/internal/tagdef"
)

type stageTagEdit struct{ block, start int }

func (e *Editor) allowsBareStageTag(name string) bool {
	if allowed, declared := e.stageBareTags[strings.ToLower(name)]; declared {
		return allowed
	}
	return tagdef.AllowsBareCore(name)
}

// SetStageBareTags updates source projection using the project's declarations.
// The map contains true for tags whose parameters can all be omitted.
func (e *Editor) SetStageBareTags(tags map[string]bool) {
	if maps.Equal(e.stageBareTags, tags) {
		return
	}
	e.materialize()
	cursor, hasCursor := e.positionCell(e.Cursor)
	anchor, hasAnchor := e.positionCell(e.Anchor)
	rawStart := -1
	if block, ok := e.block(e.performanceRaw); ok {
		rawStart = block.Line.Start
	}
	e.stageBareTags = maps.Clone(tags)
	e.parseScript(rawStart)
	e.structure = buildStructure(e.Text, e.Script)
	e.project()
	if hasCursor && (e.draft == nil || e.Cursor.Block != e.draft.id) {
		e.Cursor = e.positionAt(cursor.Start+e.Cursor.Offset, e.Cursor.Field)
	}
	if hasAnchor && (e.draft == nil || e.Anchor.Block != e.draft.id) {
		e.Anchor = e.positionAt(anchor.Start+e.Anchor.Offset, e.Anchor.Field)
	}
}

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
	e.materialize()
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
		if cell, ok := block.Cell(TagField); ok && field == TagField && typing {
			// An unfinished trailing dot can make the parser classify the
			// whole tag chain as prose. Keep its editable range until we leave.
			e.stageTagEdit = stageTagEdit{block.ID, cell.Start - block.Line.Start}
		}
		e.apply(sourceEdit{start: start, end: end, text: text})
	}
	e.place(e.positionAt(caret, field), false)
	return true
}

// StagePortrait returns the portrait effective for expression completion.
func (e *Editor) StagePortrait(block Block, offset int) string {
	e.materialize()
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
			if tag.Start <= offset && offset < tag.End && strings.EqualFold(tag.Name, "expression") {
				args := tag.Arguments(e.Text)
				var target string
				if len(args.Positional) > 1 {
					target, _ = args.Positional[1].(string)
				}
				for name, value := range args.Named {
					if strings.EqualFold(name, "speaker") {
						target, _ = value.(string)
					}
				}
				if target != "" {
					for _, speaker := range e.ScriptSpeakers() {
						if speaker.ID == target {
							return speaker.PortraitID
						}
					}
					return ""
				}
			}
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
