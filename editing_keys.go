package ktory

import (
	"sort"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-text/typesetting/segmenter"
)

func (m Mode) editsBeats() bool {
	return m == Writing || m == Performance
}

func (e *Editor) Handle(input KeyInput) bool {
	if input.Composing {
		return false
	}
	if e.Mode.editsBeats() {
		if input.Key == Enter {
			switch {
			case input.Alt, input.Ctrl && (input.Shift || e.Cursor.Field != BodyField),
				input.Shift && (e.Cursor.Field == SpeakerField || e.Cursor.Field == BodyField):
				return true
			}
		}
		if input.Key == Tab && (input.Ctrl || input.Alt) {
			return true
		}
	}
	if e.handleIndentKey(input) {
		return true
	}
	if e.handleBlockDeletionKey(input) {
		return true
	}
	if !(input.Key == Escape && e.choiceInput()) && e.handlePairKey(input) {
		return true
	}
	e.flowNotice = ""
	if e.handleFlowKey(input) {
		return true
	}
	if e.Mode == TranslationMode && e.handleTranslationKey(input) {
		return true
	}
	if input.Key == Escape && e.Candidate >= 0 {
		e.closeCandidates()
		return true
	}
	if input.Alt && input.Key == Down && e.Cursor.Field == SpeakerField {
		e.candidates("", true)
		return true
	}
	if e.Candidate >= 0 && (input.Key == Up || input.Key == Down) {
		step := 1
		if input.Key == Up {
			step = -1
		}
		e.Candidate = (e.Candidate + step + len(e.Candidates)) % len(e.Candidates)
		return true
	}
	switch input.Key {
	case Left, Right, Up, Down, Home, End:
		e.navigate(input)
		return true
	case Backspace, Delete:
		if !e.eraseSelection() {
			e.eraseKey(input)
		}
		return true
	case Enter, Tab:
		if input.Key == Enter && e.Mode.editsBeats() && e.Anchor != e.Cursor {
			switch e.Cursor.Field {
			case BodyField:
				e.replaceSelectionInOneUndo(func() {
					e.eraseSelection()
					e.enterKey(input)
				})
				return true
			case SpeakerField:
				// The speaker candidate or selected name stays intact.
			default:
				e.eraseSelection()
			}
		}
		e.enterKey(input)
		return true
	case Escape:
		return false
	}
	return false
}

func (e *Editor) enterKey(input KeyInput) {
	e.materialize()
	// Erasing a selection may have moved the caret out of the body.
	if e.Mode.editsBeats() && input.Ctrl && e.Cursor.Field != BodyField {
		return
	}
	block, ok := e.block(e.Cursor.Block)
	if !ok {
		if input.Key == Enter && e.Mode == Writing {
			e.makeDraft(len(e.Script.Lines), "", 0, -1, SpeakerField)
		}
		return
	}
	if e.Mode == ScriptMode && input.Key == Enter {
		e.scriptEnter(block)
		return
	}
	if block.Draft {
		exitOnEnter := input.Key == Enter && !input.Ctrl && !input.Shift && !input.Alt && e.Candidate < 0 &&
			(e.Mode != Writing || !e.emptyChoiceBranch(e.draft))
		exitOnTab := input.Key == Tab && input.Shift && e.Cursor.Field == SpeakerField
		if (exitOnEnter || exitOnTab) && e.exitDraftScope() {
			return
		}
	}
	if e.Cursor.Field == SpeakerField {
		switch {
		case input.Shift:
			return
		case e.Candidate >= 0:
			e.AcceptCandidate(e.Candidate)
		case input.Key == Tab && e.acceptGhostSpeaker():
		default:
			e.SetCursor(Position{Block: e.Cursor.Block, Field: BodyField}, false)
		}
		return
	}
	if input.Key == Tab {
		if input.Shift && e.Cursor.Field == BodyField {
			e.SetCursor(e.atEnd(Position{Block: e.Cursor.Block, Field: SpeakerField}), false)
		} else if !input.Shift && e.Cursor.Field == RawField && e.Mode != ScriptMode {
			e.Type("\t", time.Time{})
		}
		return
	}
	switch e.Cursor.Field {
	case RawField, TagField:
		cell, _ := block.Cell(e.Cursor.Field)
		at := cell.Start + e.Cursor.Offset
		if e.Mode == Performance && at == block.Line.End && e.continuePerformance(block) {
			return
		}
		indent := e.lineIndent(block.LineIndex)
		if block.Kind == Section {
			indent = e.sectionBodyIndent(block.LineIndex)
		}
		newline := e.eol(block.LineIndex) + indent
		e.record(0, time.Time{}, false)
		e.apply(sourceEdit{start: at, end: at, text: newline, beforeLine: at == block.Line.Start})
		e.place(e.positionAt(at+len(newline), RawField), false)
	case BodyField:
		if !block.Draft {
			e.splitBeat(block, input.Ctrl)
		}
	case OptionField:
		if e.Cursor != e.atEnd(e.Cursor) {
			return
		}
		if option, exists := e.structure.options[block.LineIndex]; exists && option.group >= 0 {
			e.makeDraft(option.afterText+1, e.optionIndent(option), block.Depth, block.LineIndex, SpeakerField)
		}
	case StopField:
		e.draftAfterStop(block, input.Shift && (block.Kind == Command || block.Line.IsTransfer()))
	}
}

func (e *Editor) navigate(input KeyInput) {
	if len(e.slots) == 0 {
		return
	}
	position := e.Cursor
	block, exists := e.block(position.Block)
	if !exists {
		e.SetCursor(e.firstBody(), input.Shift)
		return
	}
	switch input.Key {
	case Home, End:
		if input.Ctrl {
			if input.Key == Home {
				position = e.slots[0]
			} else {
				position = e.atEnd(e.slots[len(e.slots)-1])
			}
		} else if input.Key == Home {
			position.Offset = 0
		} else {
			position = e.atEnd(position)
		}
	case Up, Down:
		direction := 1
		if input.Key == Up {
			direction = -1
		}
		if position.Field != StopField && input.Vertical != nil && e.hasPosition(*input.Vertical) &&
			(position.Field != SpeakerField || input.Vertical.Block == position.Block && input.Vertical.Field == SpeakerField) {
			position = *input.Vertical
		} else {
			target := e.stopNear(block, direction, position.Field == SpeakerField)
			if target == position {
				target = e.verticalEdge(position, direction)
			} else if target.Field == position.Field && (target.Field == BodyField || target.Field == RawField || target.Field == OptionField) {
				target.Offset = position.Offset
			}
			position = target
		}
	case Left, Right:
		if !input.Shift && e.Anchor != e.Cursor {
			start, end := e.orderedSelection()
			position = start
			if input.Key == Right {
				position = end
			}
		} else {
			position = e.horizontal(position, input.Key == Right, input.Ctrl)
		}
	}
	if position != e.Cursor || !input.Shift && e.Anchor != e.Cursor {
		e.SetCursor(position, input.Shift)
	}
}

// Without a visual layout, each editable cell is a single line.
func (e *Editor) verticalEdge(position Position, direction int) Position {
	switch position.Field {
	case BodyField, SpeakerField, TranslationField, RawField, OptionField:
		if direction < 0 {
			position.Offset = 0
		} else {
			position = e.atEnd(position)
		}
	}
	return position
}

func (e *Editor) horizontal(position Position, forward, word bool) Position {
	cell, ok := e.positionCell(position)
	if !ok {
		return position
	}
	length := len(e.editableText(position, cell))
	if cell.Editable && (forward && position.Offset < length || !forward && position.Offset > 0) {
		if position.Field == SpeakerField && !e.SpeakerTyping {
			position.Offset = 0
			if forward {
				position.Offset = length
			}
		} else {
			position.Offset = e.cellStep(position, cell, forward, word)
		}
		return position
	}
	if e.choiceInput() {
		return position
	}
	index := e.slotIndex(position)
	if forward && index >= 0 && index+1 < len(e.slots) {
		return e.slots[index+1]
	}
	if !forward && index > 0 {
		return e.atEnd(e.slots[index-1])
	}
	return position
}

func (e *Editor) cellStep(position Position, cell Cell, forward, word bool) int {
	value := e.editableText(position, cell)
	from := position.Offset
	if word {
		from = wordStep(value, from, forward)
	} else {
		from = graphemeStep(value, from, forward)
	}
	if position.Field == OptionField {
		from = escapeBoundary(value, from, forward)
	}
	return from
}

func escapeBoundary(text string, at int, forward bool) int {
	escaped := false
	for i, r := range text {
		if i >= at {
			if i == at && escaped {
				if forward {
					return i + utf8.RuneLen(r)
				}
				return i - 1
			}
			break
		}
		if escaped {
			escaped = false
		} else {
			escaped = r == '\\'
		}
	}
	return at
}

func graphemeStep(text string, from int, forward bool) int {
	// Segment the whole cell so a backward step understands context such as
	// emoji ZWJ sequences and paired regional indicators.
	var rules segmenter.Segmenter
	rules.InitWithString(text)
	it := rules.GraphemeIterator()
	offset := 0
	for it.Next() {
		grapheme := it.Grapheme()
		size := 0
		for range grapheme.Text {
			if offset+size >= len(text) {
				break
			}
			_, width := utf8.DecodeRuneInString(text[offset+size:])
			size += width
		}
		next := offset + size
		if forward && next > from {
			return next
		}
		if !forward && next >= from {
			return offset
		}
		offset = next
	}
	return len(text)
}

func wordStep(text string, from int, forward bool) int {
	isWord := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || r == '_' }
	bounds := []int{0}
	last := false
	for i, r := range text {
		w := isWord(r)
		if w != last && i != 0 {
			bounds = append(bounds, i)
		}
		last = w
	}
	bounds = append(bounds, len(text))
	if forward {
		i := sort.Search(len(bounds), func(i int) bool { return bounds[i] > from })
		return bounds[min(i, len(bounds)-1)]
	}
	i := sort.SearchInts(bounds, from)
	return bounds[max(0, i-1)]
}

func (e *Editor) eraseKey(input KeyInput) {
	block, exists := e.block(e.Cursor.Block)
	if !exists || e.Cursor.Field == StopField {
		return
	}
	backward := input.Key == Backspace
	cell, ok := block.Cell(e.Cursor.Field)
	if !ok {
		return
	}
	if e.Cursor.Field == SpeakerField {
		if cell.Start != cell.End {
			e.eraseSpeaker(block, cell, input)
			return
		}
		if backward {
			previous := e.stopNear(block, -1, false)
			if previous.Block == block.ID {
				return
			}
			prev, _ := e.block(previous.Block)
			if !block.Draft && e.canMerge(prev, block) && e.joinBeats(prev, block) {
				return
			}
			e.SetCursor(previous, false)
		}
		return
	}
	length := cell.End - cell.Start
	if backward && e.Cursor.Offset == 0 || !backward && e.Cursor.Offset == length {
		e.eraseBoundary(block, input)
		return
	}
	start := e.Cursor.Offset
	end := e.cellStep(e.Cursor, cell, !backward, input.Ctrl)
	if start > end {
		start, end = end, start
	}
	if start == end {
		return
	}
	edit := sourceEdit{start: cell.Start + start, end: cell.Start + end}
	if e.Cursor.Field == BodyField {
		var valid bool
		edit, valid = e.bodyEdit(block, edit.start, edit.end, "")
		if !valid {
			e.SetCursor(e.horizontal(e.Cursor, !backward, input.Ctrl), false)
			return
		}
	}
	e.record(input.Key, input.At, true)
	e.keepSeparator(block)
	p := e.Cursor
	p.Offset = start
	e.apply(edit)
	if !e.hasPosition(p) {
		p = e.positionAt(cell.Start+start, p.Field)
	}
	e.place(p, false)
	e.markEmpty(block.ID)
}

func (e *Editor) eraseSpeaker(block Block, cell Cell, input KeyInput) {
	start, end := 0, cell.End-cell.Start
	wasTyping := e.SpeakerTyping
	if wasTyping {
		start = e.Cursor.Offset
		end = e.cellStep(e.Cursor, cell, input.Key == Delete, input.Ctrl)
		if start > end {
			start, end = end, start
		}
	}
	if start == end {
		return
	}
	raw := e.beatSlice(block.LineIndex, cell.Start, cell.Start+start) + e.beatSlice(block.LineIndex, cell.Start+end, cell.End)
	if !e.validSpeaker(raw) {
		e.SetCursor(e.horizontal(e.Cursor, input.Key == Delete, input.Ctrl), false)
		return
	}
	e.record(input.Key, input.At, wasTyping)
	e.keepSeparator(block)
	e.SpeakerTyping = raw != ""
	e.apply(sourceEdit{start: cell.Start + start, end: cell.Start + end})
	e.place(Position{Block: block.ID, Field: SpeakerField, Offset: start}, false)
	e.markEmpty(block.ID)
	if e.SpeakerTyping {
		e.candidates(raw, false)
	} else {
		e.closeCandidates()
	}
}

func (e *Editor) eraseBoundary(block Block, input KeyInput) {
	e.materialize()
	switch e.Cursor.Field {
	case BodyField:
		if input.Key == Backspace {
			e.SetCursor(e.atEnd(Position{Block: block.ID, Field: SpeakerField}), false)
			return
		}
		if _, ok := block.Cell(TagField); ok {
			e.SetCursor(Position{Block: block.ID, Field: TagField}, false)
			return
		}
		next := e.stopNear(block, 1, false)
		if after, exists := e.block(next.Block); exists && e.canMerge(block, after) && e.joinBeats(block, after) {
			return
		}
		if next != e.Cursor {
			e.SetCursor(next, false)
		}
	case RawField, TagField:
		cell, _ := block.Cell(e.Cursor.Field)
		line := block.Line
		start, end := cell.Start+e.Cursor.Offset, cell.Start+e.Cursor.Offset
		if input.Key == Backspace {
			if start != line.Start || block.LineIndex == 0 {
				return
			}
			start = e.Script.Lines[block.LineIndex-1].End
		} else {
			if end != line.End || line.Next == line.End {
				return
			}
			end = line.Next
		}
		if e.Mode == ScriptMode {
			e.replaceScriptRange(e.positionAt(start, RawField), e.positionAt(end, RawField), "", time.Time{}, false)
			return
		}
		e.record(0, time.Time{}, false)
		e.apply(sourceEdit{start: start, end: end})
		e.place(e.positionAt(start, RawField), false)
	}
}
