package ktory

import (
	"strings"
	"time"
	"unicode/utf8"

	"ktorium/locales"
)

type FlowKind uint8

const (
	FlowSection FlowKind = iota + 1
	FlowJump
	FlowCall
	FlowChoice
	FlowChoiceOption
	FlowLoopChoice
	FlowRepeatOption
	FlowBreak
)

func (kind FlowKind) Label() string {
	switch kind {
	case FlowSection:
		return locales.Interface().CommandEditInsertSection()
	case FlowJump:
		return locales.Interface().CommandEditInsertJump()
	case FlowCall:
		return locales.Interface().CommandEditInsertCall()
	case FlowChoice:
		return locales.Interface().CommandEditInsertChoice()
	case FlowChoiceOption:
		return locales.Interface().FlowAddChoiceOption()
	case FlowLoopChoice:
		return locales.Interface().CommandEditInsertLoopChoice()
	case FlowRepeatOption:
		return locales.Interface().FlowAddRepeatOption()
	case FlowBreak:
		return locales.Interface().PaperExitLoop()
	}
	return ""
}

func (kind FlowKind) Prefix() string {
	switch kind {
	case FlowSection:
		return "==="
	case FlowJump:
		return "->"
	case FlowCall:
		return "=>"
	case FlowChoice, FlowChoiceOption:
		return "*"
	case FlowRepeatOption:
		return "+"
	case FlowBreak:
		return "-> break"
	}
	return ""
}

func (kind FlowKind) Placeholder() string {
	switch kind {
	case FlowSection:
		return locales.Interface().FlowSectionPlaceholder()
	case FlowJump:
		return locales.Interface().FlowJumpPlaceholder()
	case FlowCall:
		return locales.Interface().FlowCallPlaceholder()
	case FlowChoice, FlowChoiceOption, FlowLoopChoice, FlowRepeatOption:
		return locales.Interface().FlowOptionPlaceholder()
	}
	return ""
}

type FlowCandidate struct {
	Label, Hint string
	Kind        FlowKind
	value       string
}

type flowInput struct {
	kind         FlowKind
	id           int
	text         string
	origin       *draftBeat // Preserves the insertion point before moving out of a section.
	editing      bool
	allTargets   bool
	listOpen     bool
	listMoved    bool
	rejected     bool
	selected     int
	choiceID     int
	choiceLocale string
	choiceFlags
}

func (e *Editor) FlowError() string {
	if e.flow == nil || e.flow.kind == 0 || e.choiceInput() {
		return ""
	}
	name := e.flow.text
	if (name != "" || e.flow.rejected && e.flow.kind == FlowSection) && !ValidSectionName(name) && !(e.flow.kind != FlowSection && e.projectFlowTargets != nil && IsProjectFlowTarget(name)) {
		return locales.Interface().ProblemInvalidSectionName(name)
	}
	if e.flow.kind == FlowSection {
		switch strings.ToLower(name) {
		case "root":
			return locales.Interface().FlowRootName()
		case "return", "end", "break":
			return locales.Interface().FlowSpecialName()
		}
		for _, line := range e.Script.Lines {
			if line.Kind == Section && strings.EqualFold(line.Section, name) {
				return locales.Interface().FlowSameName()
			}
		}
	}
	return ""
}

// IsProjectFlowTarget recognizes the path form. Core validates its address.
func IsProjectFlowTarget(value string) bool {
	return strings.ContainsAny(value, "/.#") && !strings.ContainsAny(value, `\:`) &&
		strings.Count(value, "#") <= 1
}

func (e *Editor) SetProjectFlowTargets(targets []string) {
	e.projectFlowTargets = targets
}

func (e *Editor) FlowRejected() uint64 { return e.flowRejected }
func (e *Editor) FlowNotice() string   { return e.flowNotice }

func (e *Editor) FlowCandidates() ([]FlowCandidate, int) {
	f := e.flow
	if f == nil || !f.listOpen {
		return nil, -1
	}
	if f.kind == 0 {
		return e.InsertionCandidates(), f.selected
	}
	var rows []FlowCandidate
	filter := strings.ToLower(f.text)
	if f.allTargets {
		filter = ""
	}
	for _, line := range e.Script.Lines {
		if line.Kind == Section && strings.Contains(strings.ToLower(line.Section), filter) {
			rows = append(rows, FlowCandidate{Label: line.Section, value: line.Section})
		}
	}
	for _, target := range e.projectFlowTargets {
		if strings.Contains(strings.ToLower(target), filter) {
			rows = append(rows, FlowCandidate{Label: target, value: target})
		}
	}
	if f.kind == FlowJump {
		addCandidate := func(value, label, alias string) {
			if strings.Contains(value, filter) || strings.Contains(strings.ToLower(label), filter) ||
				strings.Contains(strings.ToLower(alias), filter) {
				rows = append(rows, FlowCandidate{Label: label, value: value})
			}
		}
		messages := locales.Interface()
		addCandidate("return", messages.FlowReturnCandidate(), "")
		addCandidate("end", messages.FlowEndCandidate(), messages.FlowEndCandidateAlias())
		if e.flowCanBreak() {
			addCandidate("break", messages.FlowBreakCandidate(), "")
		}
	}
	if len(rows) == 0 {
		return nil, -1
	}
	return rows, min(f.selected, len(rows)-1)
}

func (e *Editor) AcceptFlowCandidate(index int) {
	rows, _ := e.FlowCandidates()
	if index < 0 || index >= len(rows) {
		return
	}
	row := rows[index]
	if row.Kind != 0 {
		e.startFlow(row.Kind)
		return
	}
	e.flow.text = row.value
	e.commitFlowName()
}

// BeginFlow starts the same insertion as a typed prefix, after the current
// beat's owned lines or at the existing draft's insertion point.
func (e *Editor) BeginFlow(kind FlowKind) {
	if e.Mode != Writing || kind.Prefix() == "" && kind != FlowLoopChoice ||
		kind == FlowBreak && !e.inChoiceLoop(e.flowInsertionSite().option) {
		return
	}
	e.flowNotice = ""
	if e.flow != nil && e.flow.kind != 0 {
		e.FinishWritingInput()
	}
	if e.draft == nil {
		site := e.flowInsertionSite()
		if block, ok := e.CursorBlock(); ok && block.Line.IsBeat() {
			// Keep the site's normal blank-line spacing when insertion is canceled.
			e.draftForBeat(block, false, SpeakerField)
		} else {
			e.makeDraft(site.atLine, site.indent, site.depth, site.option, SpeakerField)
		}
	}
	e.startFlow(kind)
}

func (e *Editor) startFlow(kind FlowKind) {
	origin := e.draft
	e.flow = nil
	e.closeCandidates()
	e.SpeakerTyping = false
	switch kind {
	case FlowChoice, FlowChoiceOption, FlowLoopChoice, FlowRepeatOption:
		e.startChoiceInput(kind, false)
		return
	case FlowBreak:
		if e.inChoiceLoop(origin.option) {
			e.flow = &flowInput{kind: FlowJump, text: "break"}
			e.commitFlowName()
		} else {
			e.project()
		}
		return
	}
	if kind == FlowSection {
		at, allowed := e.flowSectionDestination(origin)
		if !allowed {
			e.flowNotice = locales.Interface().FlowInMiddle()
			e.place(Position{Block: origin.id, Field: SpeakerField}, false)
			return
		}
		if origin.columns != 0 || origin.depth != 0 || at != origin.atLine {
			draft := e.makeDraft(at, "", 0, -1, SpeakerField)
			if draft.at == origin.at {
				draft.prefix, draft.suffix = origin.prefix, origin.suffix
			}
		}
	}
	e.flow = &flowInput{kind: kind, id: e.draft.id, origin: origin, listOpen: kind != FlowSection}
	e.project()
	e.place(Position{Block: e.flow.id, Field: FlowNameField}, false)
}

func (e *Editor) flowSectionDestination(d *draftBeat) (int, bool) {
	hasContent := func(start, end int) bool {
		for i := start; i < end; i++ {
			if e.Script.Lines[i].Kind != Blank {
				return true
			}
		}
		return false
	}
	at := d.atLine
	for optionIndex := d.option; optionIndex >= 0; {
		option := e.structure.options[optionIndex]
		if option.group < 0 {
			end := e.optionBranchEnd(optionIndex)
			if hasContent(at, end) {
				return 0, false
			}
			at = max(at, end)
			break
		}
		group := e.structure.groups[option.group]
		if hasContent(at, option.end) || hasContent(max(at, option.end), group.end) {
			return 0, false
		}
		at = max(at, group.end)
		optionIndex = e.structure.optionAt[group.start]
	}
	if d.sectionStart >= 0 {
		end := e.structure.sectionEnd[d.sectionStart]
		if hasContent(at, end) {
			return 0, false
		}
		at = max(at, end)
	}
	// Partially edited source can have an unmatched option or detached
	// indentation. A new root heading would capture any following indented
	// content, including annotations hidden in this projection.
	for i := at; i < len(e.Script.Lines); i++ {
		line := e.Script.Lines[i]
		if !skippedSectionLine(line, e.Text[line.ContentStart:line.End]) {
			return at, line.Indent == 0 || line.Kind == Section
		}
	}
	return at, true
}

func (e *Editor) transferAtCursor() (Block, bool) {
	block, ok := e.CursorBlock()
	return block, ok && e.Mode == Writing && e.Cursor.Field == StopField &&
		e.Anchor == e.Cursor && block.Line.IsTransfer()
}

func (e *Editor) editFlow(block Block, selectName bool) {
	kind := FlowJump
	if block.Kind == Call {
		kind = FlowCall
	}
	name := ""
	if selectName {
		name = e.Text[block.Line.BodyStart:block.Line.BodyEnd]
	}
	e.flow = &flowInput{kind: kind, id: block.ID, text: name, editing: true,
		allTargets: selectName, listOpen: true, selected: -1}
	e.project()
	e.place(Position{Block: block.ID, Field: FlowNameField, Offset: len(name)}, false)
	e.Anchor.Offset = 0
}

func (e *Editor) flowCanBreak() bool {
	if e.flow.editing {
		line := e.SourceLineIndex(e.flow.id)
		return e.Script.Lines[line].Kind == Break || e.inChoiceLoop(e.structure.optionAt[line])
	}
	return e.draft != nil && e.inChoiceLoop(e.draft.option)
}

// CancelFlow settles the temporary input when leaving the writing field.
// Incomplete prefixes fall back to ordinary speaker input.
func (e *Editor) CancelFlow() {
	f := e.flow
	if f == nil {
		return
	}
	if e.choiceInput() {
		e.finishChoiceUndo(f.id)
	}
	e.flow = nil
	e.SpeakerTyping = false
	e.closeCandidates()
	if f.editing {
		e.project()
		e.place(Position{Block: f.id, Field: StopField}, false)
		return
	}
	if f.origin != nil {
		e.draft = f.origin
	}
	e.project()
	e.place(Position{Block: f.id, Field: SpeakerField}, false)
	if f.kind == 0 && f.text != "/" {
		block, _ := e.CursorBlock()
		cell, _ := block.Cell(SpeakerField)
		e.typeSpeaker(block, cell, f.text, time.Time{}, 0, 0)
	}
}

var flowPrefixRunes = strings.NewReplacer("＝", "=", "－", "-", "＞", ">", "》", ">", "ー", "-", "＊", "*", "＋", "+")

func (e *Editor) insertFlowText(text string, at time.Time, paste bool) bool {
	f := e.flow
	if f != nil && f.kind != 0 {
		text = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(text)
		start, end := e.orderedSelection()
		e.replaceFlowText(start.Offset, end.Offset, text)
		return true
	}
	if e.Mode != Writing || e.draft == nil || e.Cursor.Block != e.draft.id ||
		e.Cursor.Field != SpeakerField || paste && f == nil || e.Anchor.Block != e.Cursor.Block ||
		e.Anchor.Field != e.Cursor.Field {
		return false
	}
	start, end := e.orderedSelection()
	value := text
	if f != nil {
		value = f.text[:start.Offset] + text + f.text[end.Offset:]
	}
	switch value {
	case "／":
		value = "/"
	}
	normalized := flowPrefixRunes.Replace(value)
	if normalized == "*" || normalized == "+" {
		switch {
		case e.draft.option < 0:
			e.closeCandidates()
			e.SpeakerTyping = false
			e.startChoiceInput(FlowChoice, normalized == "+")
			return true
		case e.canAddChoiceOption(*e.draft):
			kind := FlowChoiceOption
			if normalized == "+" {
				kind = FlowRepeatOption
			}
			e.startFlow(kind)
			return true
		}
	}
	for _, kind := range []FlowKind{FlowSection, FlowJump, FlowCall} {
		if normalized == kind.Prefix() {
			e.startFlow(kind)
			return true
		}
	}
	switch normalized {
	case "=", "==", "-", "/":
		e.flow = &flowInput{id: e.draft.id, text: value, listOpen: value == "/"}
		e.SpeakerTyping = true
		e.closeCandidates()
		e.project()
		e.place(Position{Block: e.draft.id, Field: SpeakerField, Offset: min(len(value), start.Offset+len(text))}, false)
		return true
	}
	if f == nil {
		return false
	}
	e.flow = nil
	e.SpeakerTyping = false
	e.project()
	block, _ := e.CursorBlock()
	cell, _ := block.Cell(SpeakerField)
	e.typeSpeaker(block, cell, value, at, 0, 0)
	return true
}

func (e *Editor) replaceFlowText(start, end int, text string) {
	f := e.flow
	value := f.text[:start] + text + f.text[end:]
	if e.choiceInput() && !e.validChoiceText(value) {
		return
	}
	f.text = value
	f.rejected = false
	f.selected = 0
	if f.editing && f.text == "" {
		f.selected = -1
	}
	f.allTargets = false
	f.listOpen = f.kind == FlowJump || f.kind == FlowCall || f.kind == 0 && f.text == "/"
	if f.kind == 0 && f.text == "" {
		e.flow = nil
		e.SpeakerTyping = false
	}
	cursor := e.Cursor
	cursor.Offset = start + len(text)
	e.project()
	e.place(cursor, false)
}

func (e *Editor) handleFlowKey(input KeyInput) bool {
	if e.choiceInput() {
		return e.handleChoiceKey(input)
	}
	f := e.flow
	if f == nil {
		switch input.Key {
		case Backspace, Delete, Rename:
			if block, ok := e.transferAtCursor(); ok {
				e.editFlow(block, input.Key == Rename)
				return true
			}
		}
		return false
	}
	rows, selected := e.FlowCandidates()
	switch input.Key {
	case Escape:
		if f.editing {
			e.CancelFlow()
		} else if f.kind != 0 && selected >= 0 && (f.listMoved || f.text != "") {
			f.listOpen = false
		} else if f.kind == 0 && f.text != "/" {
			e.replaceFlowText(0, len(f.text), "")
		} else {
			e.CancelFlow()
		}
		return true
	case Up, Down:
		if len(rows) > 0 {
			step := 1
			if input.Key == Up {
				step = -1
				if selected < 0 {
					selected = 0
				}
			}
			f.selected = (selected + step + len(rows)) % len(rows)
			f.listMoved = true
			return true
		}
	case Enter, Tab:
		if selected >= 0 {
			e.AcceptFlowCandidate(selected)
		} else if f.kind == 0 {
			e.CancelFlow()
			return false
		} else if input.Key == Enter {
			e.commitFlowName()
		}
		return true
	case Backspace, Delete:
		if f.text == "" {
			if input.Repeat {
				return true
			}
			if f.editing {
				direction := 1
				if input.Key == Backspace {
					direction = -1
				}
				e.commitFlowReplacement(f, direction)
				return true
			}
			if input.Key == Backspace {
				e.CancelFlow()
				return true
			}
		}
		start, end := e.orderedSelection()
		from, to := start.Offset, end.Offset
		if from == to {
			to = graphemeStep(f.text, from, input.Key == Delete)
			if input.Ctrl {
				to = wordStep(f.text, from, input.Key == Delete)
			}
			from, to = min(from, to), max(from, to)
		}
		e.replaceFlowText(from, to, "")
		return true
	}
	return false
}

func (e *Editor) commitFlowName() {
	f := e.flow
	if e.FlowError() != "" || f.text == "" && !f.editing {
		f.rejected = true
		e.flowRejected++
		return
	}
	if f.editing {
		e.commitFlowReplacement(f, 0)
		return
	}
	d := e.draft
	e.flow = nil
	e.project()
	e.record(0, time.Time{}, false)
	e.draft = nil
	value := f.kind.Prefix() + " " + f.text
	if f.kind == FlowSection {
		value += " ==="
		e.ensureSectionSpacing(d)
	}
	e.apply(e.draftSourceEdit(d, value))
	index := e.SourceLineIndex(d.id)
	indent := d.indent
	if f.kind == FlowSection {
		indent = "  "
	}
	e.makeDraft(index+1, indent, d.depth, e.structure.optionAt[index], SpeakerField)
}

func (e *Editor) ensureSectionSpacing(d *draftBeat) {
	lines := e.Script.Lines
	index := d.atLine - 1
	// An empty final parser line does not count as a source separator.
	if index >= 0 && lines[index].Start == d.at {
		index--
	}
	if index < 0 || lines[index].Kind == Blank {
		return
	}
	minimum := e.eol(index)
	if lines[index].Next == lines[index].End {
		minimum += minimum
	}
	if len(d.prefix) < len(minimum) {
		d.prefix = minimum
	}
}

func (e *Editor) commitFlowReplacement(f *flowInput, direction int) {
	block, _ := e.CursorBlock()
	line := block.Line
	indent := e.lineIndent(block.LineIndex)
	e.flow = nil
	e.project()
	e.place(Position{Block: f.id, Field: StopField}, false)
	at := block.LineIndex + 1
	depth, option := block.Depth, e.structure.optionAt[block.LineIndex]
	if f.text == "" {
		landing := e.Cursor
		if direction != 0 {
			landing = e.stopNear(block, direction, false)
			if landing == e.Cursor {
				landing = e.stopNear(block, -direction, false)
			}
		}
		e.record(0, time.Time{}, false)
		start := line.Start
		if start == 0 && strings.HasPrefix(e.Text, "\ufeff") {
			start = len("\ufeff")
		}
		e.apply(sourceEdit{start: start, end: line.Next, dropID: f.id})
		if landing.Block == f.id {
			landing = e.nearest(block.LineIndex)
		}
		e.place(landing, false)
		e.prepareEmptyDraft()
		return
	}
	if f.text != e.Text[line.BodyStart:line.BodyEnd] {
		e.record(0, time.Time{}, false)
		replacement := f.text
		if line.BodyStart == line.ContentStart+2 {
			replacement = " " + replacement
		}
		e.apply(sourceEdit{start: line.BodyStart, end: line.BodyEnd, text: replacement})
	}
	e.makeDraft(at, indent, depth, option, SpeakerField)
}

func (e *Editor) flowDraftBlock(block Block) Block {
	if f := e.flow; f != nil && f.id == block.ID {
		if f.kind == 0 {
			block.Fields[0].Text = f.text
		} else {
			switch f.kind {
			case FlowSection:
				block.Kind = Section
			case FlowJump:
				block.Kind = Jump
			case FlowCall:
				block.Kind = Call
			}
			block.Flow = f.kind
			block.Fields = []Cell{{Field: FlowNameField, Start: e.draft.at, End: e.draft.at, Text: f.text, Editable: true}}
		}
	}
	return block
}

func (e *Editor) flowExistingBlock(block Block) (Block, bool) {
	f := e.flow
	if f == nil || !f.editing || f.id != block.ID {
		return block, false
	}
	block.Flow = f.kind
	at := block.Line.BodyStart
	block.Fields = []Cell{{Field: FlowNameField, Start: at, End: at, Text: f.text, Editable: true}}
	return block, true
}

func (e *Editor) isFlowPosition(pos Position) bool {
	f := e.flow
	if f == nil || f.id != pos.Block {
		return false
	}
	if e.choiceInput() {
		return pos.Field == OptionField
	}
	return (f.kind == 0 && pos.Field == SpeakerField) || (f.kind != 0 && pos.Field == FlowNameField)
}

func (e *Editor) editableText(pos Position, cell Cell) string {
	if e.isFlowPosition(pos) {
		return cell.Text
	}
	if o := e.overlay; o != nil && o.blockID == pos.Block {
		return o.raw[cell.Start-o.baseStart : cell.End-o.baseStart]
	}
	return e.Text[cell.Start:cell.End]
}

func flowOffset(text string, offset int) int {
	offset = min(max(offset, 0), len(text))
	for offset > 0 && offset < len(text) && !utf8.RuneStart(text[offset]) {
		offset--
	}
	return offset
}
