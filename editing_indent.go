package ktory

import (
	"strings"
	"time"
)

func (e *Editor) handleIndentKey(input KeyInput) bool {
	if e.Mode != Performance && e.Mode != ScriptMode {
		return false
	}
	if input.Key != Indent && input.Key != Outdent && (input.Key != Tab || input.Alt || input.Ctrl) {
		return false
	}
	if e.Mode == Performance && input.Key == Tab && input.Shift &&
		(e.Cursor.Field == BodyField || e.Cursor.Field == SpeakerField) {
		return false
	}
	start, end := e.orderedSelection()
	first, haveFirst := e.block(start.Block)
	last, haveLast := e.block(end.Block)
	if !haveFirst || !haveLast {
		return input.Key != Tab
	}
	if input.Key == Tab && first.LineIndex == last.LineIndex &&
		(e.Cursor.Field != RawField || e.Cursor.Offset > last.Line.ContentStart-last.Line.Start) {
		return false
	}
	e.CancelPairDeletion()
	delta := 2
	if input.Key == Outdent || input.Key == Tab && input.Shift {
		delta = -2
	}
	if first.Draft && last.Draft {
		e.shiftDraftIndent(delta)
		return true
	}
	lastLine := last.LineIndex
	if !last.Draft && first.LineIndex < lastLine && end.Field == RawField && end.Offset == 0 {
		// An endpoint at the start of the next row selects only its preceding newline.
		lastLine--
	}
	e.shiftSourceIndent(first.LineIndex, lastLine, delta)
	return true
}

func (e *Editor) shiftDraftIndent(delta int) {
	draft := *e.draft
	indent := shiftedIndent(draft.indent, delta)
	if indent == draft.indent {
		return
	}
	depth, owner := 0, -1
	columns := indentColumns(indent)
	for index, option := range e.structure.options {
		if option.afterText >= draft.atLine || draft.atLine > e.optionBranchEnd(index) {
			continue
		}
		if columns > e.Script.Lines[index].Indent && index > owner {
			owner = index
		}
		if columns >= e.Script.Lines[index].Indent && option.group >= 0 {
			depth = max(depth, e.structure.groups[option.group].depth)
		}
	}
	cursor := e.Cursor
	changed := e.makeDraft(draft.atLine, indent, depth, owner, SpeakerField)
	changed.prefix, changed.suffix, changed.shorthand = draft.prefix, draft.suffix, draft.shorthand
	e.place(cursor, false)
}

func (e *Editor) shiftSourceIndent(first, last, delta int) {
	lines := e.Script.Lines
	groups := make(map[int]int, len(e.structure.groups))
	for _, group := range e.structure.groups {
		groups[group.start] = group.end
	}
	attached := make(map[int][]int)
	for i, line := range lines {
		owner := line.Owner
		if owner < 0 {
			continue
		}
		if line.Kind == RawContinuation && lines[owner].Kind == Translation {
			owner = lines[owner].Owner
		}
		if owner >= 0 && lines[owner].IsBeat() {
			attached[owner] = append(attached[owner], i)
		}
	}
	visited := make(map[int]bool)
	replacements := make(map[int]string)
	move := func(index, amount int) {
		if visited[index] {
			return
		}
		visited[index] = true
		line := lines[index]
		if line.Kind == Section {
			return
		}
		indent := e.lineIndent(index)
		changed := shiftedIndent(indent, amount)
		if changed != indent {
			replacements[index] = changed
		}
	}
	for index := first; index <= last; index++ {
		if visited[index] || lines[index].Kind == Section {
			continue
		}
		amount := max(delta, -lines[index].Indent)
		end := index + 1
		if groupEnd, ok := groups[index]; ok {
			end = groupEnd
		} else if lines[index].Kind == Option {
			end = e.optionBranchEnd(index)
		}
		for i := index; i < end; i++ {
			// Blank separators have no owner. Explicitly selected blanks still move.
			if i == index || lines[i].Kind != Blank {
				move(i, amount)
			}
			for _, ownerLine := range attached[i] {
				move(ownerLine, amount)
			}
		}
	}
	if len(replacements) == 0 {
		return
	}
	adjust := func(position Position) Position {
		if position.Field == RawField {
			block, _ := e.block(position.Block)
			if indent, moved := replacements[block.LineIndex]; moved {
				oldWidth := len(e.lineIndent(block.LineIndex))
				bom := block.Line.ContentStart - block.Line.Start - oldWidth
				if position.Offset >= bom {
					position.Offset = max(bom, position.Offset+len(indent)-oldWidth)
				}
			}
		}
		return position
	}
	cursor, anchor := adjust(e.Cursor), adjust(e.Anchor)
	e.record(0, time.Time{}, false)
	// An indentation edit preserves every line boundary. Rebuild the source
	// and its line ID mapping in one pass, even for a whole-file selection.
	var text strings.Builder
	text.Grow(len(e.Text))
	starts := make([]sourceLineID, len(lines))
	for i, line := range lines {
		starts[i] = sourceLineID{start: text.Len(), id: e.ids[i]}
		if indent, moved := replacements[i]; moved {
			text.WriteString(e.Text[line.Start : line.ContentStart-len(e.lineIndent(i))])
			text.WriteString(indent)
			text.WriteString(e.Text[line.ContentStart:line.Next])
		} else {
			text.WriteString(e.Text[line.Start:line.Next])
		}
	}
	e.setText(text.String())
	e.reparse(starts)
	e.Anchor = anchor
	e.place(cursor, true)
}

func shiftedIndent(indent string, delta int) string {
	if delta >= 0 {
		return strings.Repeat(" ", delta) + indent
	}
	for remove, i := -delta, 0; i < len(indent); i++ {
		switch indent[i] {
		case '\t':
			if remove == 1 {
				return " " + indent[i+1:]
			}
			remove -= 2
		case ' ':
			remove--
		default:
			return indent[i:]
		}
		if remove == 0 {
			return indent[i+1:]
		}
	}
	return ""
}
