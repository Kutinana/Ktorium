package ktory

// Work in source lines for deletion, but count touched blocks on the paper:
// translations and other hidden rows never turn a one-beat edit into a frame.
func (e *Editor) handleSelectionDeletion(input KeyInput, pending blockDeletionConfirmation) {
	start, end := e.orderedSelection()
	first, _ := e.block(start.Block)
	last, _ := e.block(end.Block)
	lo, hi := first.LineIndex, last.LineIndex
	body, _ := first.Cell(BodyField)
	switch {
	case first.Draft:
		// The draft occupies no source lines.
	case start.Field != StopField && start == e.atEnd(start) && (start.Field != SpeakerField || body.Start == body.End):
		lo++
	case first.Kind == Option:
		// The first option is the first selectable field of its group.
		option := e.structure.options[lo]
		if option.group >= 0 && e.structure.groups[option.group].options[0] == lo {
			lo = e.structure.groups[option.group].start
		}
	}
	if !last.Draft && (end.Field == StopField || end.Offset > 0) {
		if last.Kind == Option {
			hi = e.structure.options[hi].afterText + 1
		} else {
			hi = e.structure.lastOwned[hi] + 1
		}
	}

	var touched int
	var only Block
	for _, block := range e.Blocks[e.blockIndex[first.ID] : e.blockIndex[last.ID]+1] {
		if !block.Draft && len(block.Fields) > 0 && lo <= block.LineIndex && block.LineIndex < hi {
			touched++
			if touched > 1 {
				break
			}
			only = block
		}
	}
	if touched == 1 && only.Line.IsBeat() {
		if start.Block != only.ID {
			start = Position{Block: only.ID, Field: BodyField}
			if end.Block == only.ID {
				start.Field = end.Field
			}
		}
		if end.Block != only.ID {
			end = e.atEnd(Position{Block: only.ID, Field: BodyField})
		}
		e.eraseProjectedSelection(start, end, true)
		return
	}
	ranges := e.selectionLineRanges(lo, hi)
	if len(ranges) == 0 {
		e.place(start, false)
		return
	}
	if e.confirmBlockDeletion(input, pending, ranges, false) {
		e.deleteLineRanges(ranges, input.Key)
	}
}

// Scan in source order. A whole structure consumes its children in one step;
// for a partial structure leave the header and inspect the children individually.
func (e *Editor) selectionLineRanges(lo, hi int) []LineRange {
	groupOptions := make(map[int]int)
	for _, group := range e.structure.groups {
		if len(group.options) > 0 {
			groupOptions[group.start] = group.options[0]
		}
	}
	var ranges []LineRange
	lines := e.Script.Lines
	for i := lo; i < hi; {
		line := lines[i]
		r := LineRange{i, i + 1}
		switch {
		case isChoice(e.Text, line):
			// A choice opener is a paper rule, never an independent rhythm beat.
			option, ok := groupOptions[i]
			if !ok {
				i++
				continue
			}
			r = e.choiceDeletionRange(option, true)
		case line.Kind == Option:
			r = e.choiceDeletionRange(i, false)
		case line.Kind == Section:
			r.EndLine = e.sectionDeletionEnd(i)
		case line.IsBeat():
			r.EndLine = e.structure.lastOwned[i] + 1
		case line.Kind == Command || line.IsTransfer():
			// A crossed stop occupies one source line.
		default:
			i++
			continue
		}
		if r.StartLine != i || r.EndLine > hi {
			i++
			continue
		}
		// Consecutive objects and the blank separators between them make
		// one splice. Process its outside blank lines only once.
		if n := len(ranges); n > 0 {
			gap := ranges[n-1].EndLine
			for gap < i && lines[gap].Kind == Blank {
				gap++
			}
			if gap == i {
				ranges[n-1].EndLine = r.EndLine
				i = r.EndLine
				continue
			}
		}
		ranges = append(ranges, r)
		i = r.EndLine
	}
	for i, r := range ranges {
		r = e.blockDeletionBlanks(r)
		// A terminal newline has an empty parser sentinel after it.
		if lines[r.EndLine-1].Start == len(e.Text) {
			r.EndLine--
		}
		ranges[i] = r
	}
	return ranges
}
