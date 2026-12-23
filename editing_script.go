package ktory

import (
	"strings"
	"time"
)

func (m Mode) undoScope() Mode {
	if m == Performance {
		return Writing
	}
	return m
}

func (e *Editor) scriptEnter(block Block) {
	start, _ := e.orderedSelection()
	if start.Block != block.ID {
		block, _ = e.block(start.Block)
	}
	indent := e.lineIndent(block.LineIndex)
	if start.Offset == block.Line.End-block.Line.Start &&
		(block.Kind == Section || block.Kind == Option || isChoice(e.Text, block.Line)) {
		indent += "  "
	}
	e.replaceScriptSelection(e.eol(block.LineIndex)+indent, time.Time{}, false)
}

func (e *Editor) replaceScriptSelection(text string, at time.Time, group bool) {
	start, end := e.orderedSelection()
	e.replaceScriptRange(start, end, text, at, group)
}

func (e *Editor) replaceScriptRange(start, end Position, text string, at time.Time, group bool) {
	if e.overlay != nil && (start.Block != e.overlay.blockID || end.Block != e.overlay.blockID) {
		e.materialize()
	}
	head, first := e.positionCell(start)
	tail, last := e.positionCell(end)
	if !first || !last {
		return
	}
	from, to := head.Start+start.Offset, tail.Start+end.Offset
	var current string
	if e.overlay != nil && start.Block == e.overlay.blockID && end.Block == e.overlay.blockID {
		current = e.beatSlice(e.overlay.lineIndex, from, to)
	} else {
		current = e.Text[from:to]
	}
	if text == current {
		e.place(end, false)
		return
	}
	e.record(0, at, group && start == end)
	// Any remembered separator on a rewritten line must be read from its new
	// source, including when a replacement joins or splits dialogue rows.
	firstLine, lastLine := e.blockIndex[start.Block], e.blockIndex[end.Block]
	wholeLines := start.Offset == 0 && end.Offset == 0 && (text == "" || strings.HasSuffix(text, "\n") || strings.HasSuffix(text, "\r"))
	for i := firstLine; i <= lastLine; i++ {
		if !wholeLines || i != lastLine {
			delete(e.separators, e.ids[i])
		}
	}
	edit := sourceEdit{start: from, end: to, text: text}
	if wholeLines {
		if firstLine == lastLine {
			edit.beforeLine = true
		} else {
			edit.dropID = e.ids[firstLine]
		}
	}
	e.apply(edit)
	e.place(e.positionAt(from+len(text), RawField), false)
}

func (e *Editor) compactScriptPosition(index, source int) Position {
	for i := e.blankLineOwner(index); i >= 0; i = e.Script.Lines[i].Owner {
		block, ok := e.block(e.ids[i])
		if !ok || len(block.Fields) == 0 {
			continue
		}
		for _, cell := range block.Fields {
			if cell.Editable && cell.Start <= source && source <= cell.End {
				return Position{Block: block.ID, Field: cell.Field, Offset: source - cell.Start}
			}
		}
		if i == index && e.Mode == Writing {
			return e.positionAt(source, BodyField)
		}
		return compactPositionAtStart(block)
	}

	var next, previous Position
	nextIndex, prevIndex := len(e.Script.Lines), -1
	for _, block := range e.Blocks {
		if len(block.Fields) == 0 {
			continue
		}
		if index < block.LineIndex && block.LineIndex < nextIndex {
			next, nextIndex = compactPositionAtStart(block), block.LineIndex
		}
		if prevIndex < block.LineIndex && block.LineIndex < index {
			previous, prevIndex = compactPositionAtStart(block), block.LineIndex
		}
	}
	if next.Block != 0 {
		return next
	}
	return e.atEnd(previous)
}

func compactPositionAtStart(block Block) Position {
	if _, ok := block.Cell(BodyField); ok {
		return Position{Block: block.ID, Field: BodyField}
	}
	return Position{Block: block.ID, Field: block.Fields[0].Field}
}

func (e *Editor) blankLineOwner(index int) int {
	if e.Script.Lines[index].Kind != Blank {
		return index
	}
	// An empty separator inside a beat's annotations is covered by the same
	// ownership range as the translation or tag line that follows it.
	for i := index - 1; i >= 0; i-- {
		line := e.Script.Lines[i]
		if line.Kind == Blank || line.Owner >= 0 {
			continue
		}
		if line.IsBeat() && e.structure.lastOwned[i] >= index {
			return i
		}
		break
	}
	return index
}
