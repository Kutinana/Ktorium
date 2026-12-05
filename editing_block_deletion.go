package ktory

import "strings"

// BlockDeletionHint describes the half-open source line range being confirmed.
type BlockDeletionHint struct {
	StartLine, EndLine int
	Kind               Kind // Beat kind, Option, Section, or Command for a choice group.
	ChoiceID           int
	Key                Key
}

type blockDeletionConfirmation struct {
	BlockDeletionHint
	released bool
}

func (e *Editor) BlockDeletionHint() BlockDeletionHint {
	return e.blockDeletion.BlockDeletionHint
}

func (e *Editor) ConfirmedBlockDeletions() uint64 {
	return e.confirmedBlockDeletions
}

func (e *Editor) handleBlockDeletionKey(input KeyInput) bool {
	pending := e.blockDeletion
	e.blockDeletion = blockDeletionConfirmation{}
	if (e.Mode != Writing && e.Mode != Performance) || e.pairComposing || input.Ctrl || input.Alt || input.Shift {
		return false
	}
	if input.Key == Escape && pending.Key != 0 {
		return true
	}
	if e.Anchor != e.Cursor || input.Key != Backspace && input.Key != Delete {
		return false
	}
	block, ok := e.CursorBlock()
	if !ok || block.Draft {
		return false
	}
	var target BlockDeletionHint
	switch {
	case block.Line.IsBeat() && block.emptyBeatFields() &&
		(e.Cursor.Field == SpeakerField || e.Cursor.Field == BodyField && input.Key == Delete):
		line := block.LineIndex
		target = BlockDeletionHint{StartLine: line, EndLine: e.structure.lastOwned[line] + 1, Kind: block.Kind}
		if !e.structure.protected[line] {
			target.Key = input.Key
			e.deleteWritingBlock(target)
			return true
		}
	case e.Mode == Writing && block.Kind == Option && e.Cursor.Field == OptionField && e.Cursor.Offset == 0:
		cell, _ := block.Cell(OptionField)
		if input.Key == Delete && cell.Start != cell.End {
			return false
		}
		target = e.choiceDeletionRange(block.LineIndex, false)
	case e.Mode == Writing && block.Kind == Section && e.Cursor.Field == StopField:
		start := block.LineIndex
		target = BlockDeletionHint{StartLine: start, EndLine: e.sectionDeletionEnd(start), Kind: Section}
	default:
		return false
	}
	e.CancelDeletionConfirmation()
	e.flowNotice = ""
	target.Key = input.Key
	if pending.BlockDeletionHint == target {
		if pending.released && !input.Repeat {
			e.deleteWritingBlock(target)
			e.confirmedBlockDeletions++
		} else {
			e.blockDeletion = pending
		}
	} else if !input.Repeat || block.Line.IsBeat() {
		// Holding Backspace can reach a protected beat by clearing its speaker.
		// A repeat may show its frame, but only a fresh press can confirm it.
		e.blockDeletion = blockDeletionConfirmation{BlockDeletionHint: target}
	}
	return true
}

func (e *Editor) sectionDeletionEnd(start int) int {
	lines := e.Script.Lines
	end := e.structure.sectionEnd[start]
	for i := end; i < len(lines); i++ {
		line := lines[i]
		if !skippedSectionLine(line, e.Text[line.ContentStart:line.End]) {
			break
		}
		// Unindented raw continuations belong to their opening line.
		// A trailing comment belongs here if it is indented into the section.
		if line.Kind == RawContinuation && line.Owner >= start && line.Owner < end ||
			isSourceComment(e.Text, line) && line.Indent > lines[start].Indent {
			end = i + 1
		}
	}
	return end
}

func isSourceComment(text string, line Line) bool {
	return line.Kind != RawContinuation && strings.HasPrefix(text[line.ContentStart:line.End], "//")
}

func (e *Editor) choiceDeletionRange(index int, wholeGroup bool) BlockDeletionHint {
	option := e.structure.options[index]
	lines := e.Script.Lines
	start, end, kind, choiceID := index, option.end, Option, 0
	if option.group >= 0 {
		group := e.structure.groups[option.group]
		if wholeGroup || len(group.options) == 1 {
			start, end, kind, choiceID = group.start, group.end, Command, e.ids[group.start]
		}
	} else {
		// An unfinished option without #choice has no projected group end.
		// Its following siblings and dedented content are outside the branch.
		end = index + 1
		for end < len(lines) {
			line := lines[end]
			if !skippedSectionLine(line, e.Text[line.ContentStart:line.End]) &&
				line.Indent <= lines[index].Indent && !(line.Kind == OptionTranslation && line.Owner == index) {
				break
			}
			end++
		}
	}
	// The range used for insertion includes the following separator.
	// Retain blank lines for the splice, and leave dedented trailing
	// comments in the enclosing scope.
	for end > index+1 {
		last := lines[end-1]
		if last.Kind != Blank && !(isSourceComment(e.Text, last) && last.Indent <= lines[index].Indent) {
			break
		}
		end--
	}
	return BlockDeletionHint{StartLine: start, EndLine: end, Kind: kind, ChoiceID: choiceID}
}

// DeleteChoice removes the nearest option or group from the navigation menu.
func (e *Editor) DeleteChoice(wholeGroup bool) bool {
	if e.Mode != Writing {
		return false
	}
	option, group := e.choiceAtCursor()
	if e.choiceInput() && (e.flow.choiceID != 0 || !wholeGroup) {
		// An uncommitted option exists only on the paper. Keep it in the
		// undo state without writing it into the source.
		landing := e.stopOutside(e.draft.atLine, e.draft.atLine, -1)
		e.recordBlockDeletion()
		e.CancelFlow()
		if landing.Block != 0 {
			e.draft = nil
			e.project()
			e.place(landing, false)
		}
		return true
	}
	if group < 0 {
		return false
	}
	target := e.choiceDeletionRange(option, wholeGroup)
	target.Key = Backspace
	e.deleteWritingBlock(target)
	return true
}

func (e *Editor) deleteWritingBlock(target BlockDeletionHint) {
	start, end := target.StartLine, target.EndLine
	direction := -1
	if target.Key == Delete {
		direction = 1
	}
	edit, landing := e.blockDeletionEdit(start, end, direction)
	e.recordBlockDeletion()
	e.flow, e.draft = nil, nil
	e.emptyBeat, e.SpeakerTyping = 0, false
	e.closeCandidates()
	e.apply(edit)
	if strings.TrimSpace(strings.TrimPrefix(e.Text, "\ufeff")) == "" {
		e.makeDraft(0, "", 0, -1)
		return
	}
	e.place(landing, false)
}

func (e *Editor) blockDeletionEdit(start, end, direction int) (sourceEdit, Position) {
	lines := e.Script.Lines
	header := -1
	if option, ok := e.structure.options[start]; ok && option.group >= 0 {
		group := e.structure.groups[option.group]
		if group.options[0] == start {
			header = group.start
		}
	}
	before, after := start, end
	for before > 0 && lines[before-1].Kind == Blank {
		before--
	}
	for after < len(lines) && lines[after].Kind == Blank {
		after++
	}
	switch {
	case after == len(lines):
		start, end = before, after
	case header >= 0 && before == header+1:
		// Keep the next option adjacent to its header when only blanks intervene.
		start, end = before, after
	case before < start && end < after:
		// Keep the first preceding blank verbatim, including its line ending.
		start, end = before+1, after
	case header >= 0:
		// Preserve any intervening comments and remove the trailing blank lines.
		end = after
	}
	byteStart := lines[start].Start
	if byteStart == 0 && strings.HasPrefix(e.Text, "\ufeff") {
		byteStart = len("\ufeff")
	}
	edit := sourceEdit{start: byteStart, end: lines[end-1].Next, dropID: e.ids[start]}
	return edit, e.stopOutside(start, end, direction)
}

func (e *Editor) stopOutside(start, end, direction int) Position {
	var before, after Position
	for _, block := range e.Blocks {
		if block.Draft {
			continue
		}
		if block.LineIndex < start {
			if p := e.stopOnBlock(block, -1, false); p.Block != 0 {
				before = p
			}
		} else if block.LineIndex >= end {
			if after = e.stopOnBlock(block, 1, false); after.Block != 0 {
				break
			}
		}
	}
	if before.Block != 0 && (direction < 0 || after.Block == 0) {
		return before
	}
	return after
}

type blockDeletionUndo struct {
	draft         *draftBeat
	flow          *flowInput
	speakerTyping bool
}

func (e *Editor) blockDeletionState() editorState {
	state := e.state()
	saved := &blockDeletionUndo{speakerTyping: e.SpeakerTyping}
	if e.draft != nil {
		draft := *e.draft
		saved.draft = &draft
	}
	if e.flow != nil {
		flow := *e.flow
		switch {
		case flow.origin == e.draft:
			flow.origin = saved.draft
		case flow.origin != nil:
			origin := *flow.origin
			flow.origin = &origin
		}
		saved.flow = &flow
	}
	state.blockDeletion = saved
	state.cursor, state.anchor = e.Cursor, e.Anchor
	return state
}

func (e *Editor) recordBlockDeletion() {
	e.CancelDeletionConfirmation()
	e.flowNotice = ""
	if e.choiceInput() {
		e.finishChoiceUndo(e.flow.id)
	}
	e.past = append(e.past, e.blockDeletionState())
	e.future = nil
	e.typing = typingRun{}
}

// A deletion may start or end on a temporary writing field. Other history
// entries keep the editor's usual source-only undo behavior.
func (e *Editor) historyState(target editorState) editorState {
	if target.blockDeletion != nil {
		return e.blockDeletionState()
	}
	return e.state()
}
