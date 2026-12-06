package ktory

// The selection is ordered on the paper. Its source-line bounds include a
// fully selected final beat's hidden annotations, but exclude a partial beat.
func (e *Editor) selectionDeletionPlan(key Key) deletionPlan {
	start, end := e.orderedSelection()
	first, _ := e.block(start.Block)
	last, _ := e.block(end.Block)
	lo, hi := first.LineIndex, last.LineIndex
	firstFull := !first.Draft && first.Line.IsBeat() && (start.Field == SpeakerField || start.Offset == 0)
	switch {
	case first.Draft:
		// The draft occupies no source lines.
	case first.Kind == Option && start.Offset == 0:
		// The first option is the first selectable field of its group.
		option := e.structure.options[lo]
		if option.group >= 0 && e.structure.groups[option.group].options[0] == lo {
			lo = e.structure.groups[option.group].start
		}
	case first.Line.IsTransfer() || first.Kind == Command || !firstFull && start.Offset > 0:
		lo++
	}
	body, hasBody := last.Cell(BodyField)
	lastFull := !last.Draft && hasBody && end.Field == BodyField && end.Offset == body.End-body.Start
	if lastFull {
		hi = e.structure.lastOwned[hi] + 1
	} else if !last.Draft && end.Field == OptionField && end == e.atEnd(end) {
		hi = e.structure.options[hi].afterText + 1
	}
	plan := deletionPlan{ranges: e.selectionLineRanges(lo, hi), landing: start}
	firstEdited := !firstFull && e.appendPartialBeat(&plan, first, start, end)
	lastEdited := !lastFull && e.appendPartialBeat(&plan, last, start, end)
	switch {
	case firstEdited:
		plan.landing = start
	case lastEdited:
		plan.landing = Position{Block: last.ID, Field: BodyField}
	case len(plan.ranges) > 0:
		plan.landing = e.stopOutside(plan.ranges, key)
	}
	return plan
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

func (e *Editor) appendPartialBeat(plan *deletionPlan, block Block, start, end Position) bool {
	if block.Draft || !block.Line.IsBeat() {
		return false
	}
	before := len(plan.edits)
	for _, cell := range block.Fields {
		if block.ID == start.Block && cell.Field < start.Field || block.ID == end.Block && cell.Field > end.Field {
			continue
		}
		if edit, ok := e.selectedFieldEdit(block, cell, start, end); ok {
			plan.edits = append(plan.edits, edit)
		}
	}
	if len(plan.edits) == before {
		return false
	}
	plan.partial = append(plan.partial, block)
	return true
}
