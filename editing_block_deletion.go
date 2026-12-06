package ktory

import (
	"slices"
	"strings"
)

// LineRange is a half-open range of source lines.
type LineRange struct {
	StartLine, EndLine int
}

type BlockDeletionHint struct {
	Ranges []LineRange
	Key    Key
}

type blockDeletionConfirmation struct {
	BlockDeletionHint
	anchor, cursor Position
	released       bool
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
	if input.Key != Backspace && input.Key != Delete {
		return false
	}
	if e.Mode == Writing && e.Anchor.Block != e.Cursor.Block {
		plan := e.selectionDeletionPlan(input.Key)
		if e.confirmBlockDeletion(input, pending, plan.ranges, false) {
			e.applyDeletionPlan(plan)
		}
		return true
	}
	if e.Anchor != e.Cursor {
		return false
	}
	block, ok := e.CursorBlock()
	if !ok || block.Draft {
		return false
	}
	var target LineRange
	switch {
	case block.Line.IsBeat() && block.emptyBeatFields() &&
		(e.Cursor.Field == SpeakerField || e.Cursor.Field == BodyField && input.Key == Delete):
		line := block.LineIndex
		target = LineRange{line, e.structure.lastOwned[line] + 1}
		if !e.structure.protected[line] {
			e.deleteWritingBlock(target, input.Key)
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
		target = LineRange{start, e.sectionDeletionEnd(start)}
	default:
		return false
	}
	if e.confirmBlockDeletion(input, pending, []LineRange{target}, block.Line.IsBeat()) {
		e.deleteWritingBlock(target, input.Key)
	}
	return true
}

func (e *Editor) confirmBlockDeletion(input KeyInput, pending blockDeletionConfirmation, ranges []LineRange, frameOnRepeat bool) bool {
	e.CancelDeletionConfirmation()
	e.flowNotice = ""
	if len(ranges) == 0 {
		return true
	}
	if pending.Key == input.Key && pending.anchor == e.Anchor && pending.cursor == e.Cursor && slices.Equal(pending.Ranges, ranges) {
		if pending.released && !input.Repeat {
			e.confirmedBlockDeletions++
			return true
		}
		e.blockDeletion = pending
	} else if !input.Repeat || frameOnRepeat {
		// Holding Backspace can reach a protected beat by clearing its speaker.
		e.blockDeletion = blockDeletionConfirmation{BlockDeletionHint: BlockDeletionHint{ranges, input.Key}, anchor: e.Anchor, cursor: e.Cursor}
	}
	return false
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

func (e *Editor) choiceDeletionRange(index int, wholeGroup bool) LineRange {
	option := e.structure.options[index]
	lines := e.Script.Lines
	start, end := index, option.end
	if option.group >= 0 {
		group := e.structure.groups[option.group]
		if wholeGroup || len(group.options) == 1 {
			start, end = group.start, group.end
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
	return LineRange{start, end}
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
		landing := e.stopOutside([]LineRange{{e.draft.atLine, e.draft.atLine}}, Backspace)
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
	e.deleteWritingBlock(target, Backspace)
	return true
}

type deletionPlan struct {
	ranges  []LineRange
	edits   []sourceEdit
	partial []Block
	landing Position
}

func (e *Editor) deleteWritingBlock(target LineRange, key Key) {
	ranges := []LineRange{e.blockDeletionBlanks(target)}
	e.applyDeletionPlan(deletionPlan{ranges: ranges, landing: e.stopOutside(ranges, key)})
}

func (e *Editor) applyDeletionPlan(plan deletionPlan) {
	if len(plan.ranges) == 0 && len(plan.edits) == 0 {
		e.place(plan.landing, false)
		return
	}
	for _, r := range plan.ranges {
		plan.edits = append(plan.edits, e.blockDeletionEdit(r))
	}
	e.recordBlockDeletion()
	e.flow, e.draft = nil, nil
	e.emptyBeat, e.SpeakerTyping = 0, false
	e.closeCandidates()
	for _, block := range plan.partial {
		e.keepSeparator(block)
	}
	e.apply(plan.edits...)
	if strings.TrimSpace(strings.TrimPrefix(e.Text, "\ufeff")) == "" {
		e.makeDraft(0, "", 0, -1)
		return
	}
	e.place(plan.landing, false)
}

func (e *Editor) blockDeletionBlanks(r LineRange) LineRange {
	start, end := r.StartLine, r.EndLine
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
	return LineRange{start, end}
}

func (e *Editor) blockDeletionEdit(r LineRange) sourceEdit {
	lines := e.Script.Lines
	start, end := r.StartLine, r.EndLine
	byteStart := lines[start].Start
	if byteStart == 0 && strings.HasPrefix(e.Text, "\ufeff") {
		byteStart = len("\ufeff")
	}
	return sourceEdit{start: byteStart, end: lines[end-1].Next, dropID: e.ids[start]}
}

// Prefer the requested side of the selection. If neither side has a
// stop, a surviving option or section inside the selection can still host the caret.
func (e *Editor) stopOutside(ranges []LineRange, key Key) Position {
	var before, after, inside Position
	next := 0
	for _, block := range e.Blocks {
		if block.Draft || len(block.Fields) == 0 {
			continue
		}
		line := block.LineIndex
		for next < len(ranges) && line >= ranges[next].EndLine {
			next++
		}
		if next == len(ranges) {
			after = e.stopOnBlock(block, 1, false)
			break
		}
		if line >= ranges[next].StartLine {
			continue
		}
		switch {
		case next == 0:
			before = e.stopOnBlock(block, -1, false)
		case key == Delete:
			inside = e.stopOnBlock(block, -1, false)
		case inside.Block == 0:
			inside = e.stopOnBlock(block, 1, false)
		}
	}
	if before.Block != 0 && (key == Backspace || after.Block == 0) {
		return before
	}
	if after.Block != 0 {
		return after
	}
	return inside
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
