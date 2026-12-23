package ktory

import (
	"strings"
	"time"
)

func (e *Editor) choiceInput() bool {
	if e.flow == nil {
		return false
	}
	switch e.flow.kind {
	case FlowChoice, FlowChoiceOption, FlowLoopChoice, FlowRepeatOption:
		return true
	}
	return false
}

// InsertionCandidates is shared by the Edit menu and the slash list.
func (e *Editor) InsertionCandidates() []FlowCandidate {
	if e.Mode != Writing {
		return nil
	}
	site := e.flowInsertionSite()
	rows := make([]FlowCandidate, 0, 8)
	choiceHint := FlowChoice.Prefix()
	add := func(kind FlowKind) {
		rows = append(rows, FlowCandidate{Label: kind.Label(), Hint: kind.Prefix(), Kind: kind})
	}
	if e.canAddChoiceOption(site) {
		add(FlowChoiceOption)
		add(FlowRepeatOption)
		choiceHint = ""
	}
	rows = append(rows, FlowCandidate{Label: FlowChoice.Label(), Hint: choiceHint, Kind: FlowChoice})
	add(FlowLoopChoice)
	add(FlowSection)
	if e.inChoiceLoop(site.option) {
		add(FlowBreak)
	}
	add(FlowJump)
	add(FlowCall)
	return rows
}

func (e *Editor) flowInsertionSite() draftBeat {
	if e.draft != nil {
		return *e.draft
	}
	block, ok := e.CursorBlock()
	if !ok {
		return draftBeat{atLine: len(e.Script.Lines), option: -1}
	}
	index := block.LineIndex
	switch {
	case block.Line.IsBeat():
		return draftBeat{atLine: e.structure.lastOwned[index] + 1, indent: e.lineIndent(index),
			depth: block.Depth, option: e.structure.optionAt[index]}
	case block.Kind == Option:
		option := e.structure.options[index]
		indent := e.lineIndent(index) + "  "
		if option.group >= 0 {
			indent = e.optionIndent(option)
		}
		return draftBeat{atLine: option.afterText + 1, indent: indent, depth: block.Depth, option: index}
	default:
		return e.stopDraftSite(block, false)
	}
}

func (e *Editor) canAddChoiceOption(d draftBeat) bool {
	return e.atBranchEnd(&d) && e.structure.options[d.option].group >= 0
}

func (e *Editor) startChoiceInput(kind FlowKind, repeat bool) {
	d := e.draft
	f := &flowInput{kind: kind, id: d.id, origin: d, choiceLocale: e.newChoiceLocale(d),
		choiceFlags: choiceFlags{loop: kind == FlowLoopChoice, repeat: repeat || kind == FlowRepeatOption}}
	if kind == FlowChoice || kind == FlowLoopChoice {
		f.choiceID = e.allocateID()
	} else if !e.canAddChoiceOption(*d) {
		e.project()
		e.place(Position{Block: d.id, Field: SpeakerField}, false)
		return
	}
	e.flow = f
	e.project()
	e.place(Position{Block: f.id, Field: OptionField}, false)
}

func (e *Editor) projectChoiceInput(block Block, appendBlock func(Block)) {
	f, d := e.flow, e.draft
	block.Kind, block.Flow = Option, f.kind
	block.RepeatOption = f.repeat
	block.Fields = []Cell{{Field: OptionField, Start: d.at, End: d.at, Text: f.text, Editable: true}}
	marker := Block{Kind: Command, LineIndex: block.LineIndex, Depth: block.Depth, Rule: true}
	if f.choiceID == 0 {
		marker.ID, marker.Choice = -2*d.id, ChoiceGap
		block.Line.Indent = e.Script.Lines[d.option].Indent
		appendBlock(marker)
		appendBlock(block)
		return
	}
	block.Depth++
	block.Line.Indent += 2
	marker.ID, marker.Depth, marker.Choice, marker.ChoiceID = -2*f.choiceID, block.Depth, ChoiceStart, f.choiceID
	marker.ChoiceLoop = f.loop
	appendBlock(marker)
	appendBlock(block)
	marker.ID--
	marker.Choice = ChoiceEnd
	appendBlock(marker)
}

func (e *Editor) handleChoiceKey(input KeyInput) bool {
	switch input.Key {
	case Escape:
		e.CancelPairDeletion()
		e.CancelFlow()
	case Enter:
		if !e.commitChoiceInput(true) {
			e.flowRejected++
		}
	case Tab:
		// Tab is available to the paired-symbol rules without leaving this field.
	case Up, Down:
		e.FinishChoiceInput()
		e.navigate(input)
	case Backspace, Delete:
		if input.Key == Backspace && e.flow.text == "" {
			e.CancelFlow()
			return true
		}
		start, end := e.orderedSelection()
		from, to := start.Offset, end.Offset
		if from == to {
			if input.Ctrl {
				to = wordStep(e.flow.text, from, input.Key == Delete)
			} else {
				to = graphemeStep(e.flow.text, from, input.Key == Delete)
			}
		}
		e.replaceFlowText(min(from, to), max(from, to), "")
	default:
		return false
	}
	return true
}

// FinishChoiceInput settles an option before leaving the field without creating a branch draft.
func (e *Editor) FinishChoiceInput() {
	if e.choiceInput() && !e.commitChoiceInput(false) {
		e.CancelFlow()
	}
}

// FinishWritingInput settles the writing fields before running an external action.
func (e *Editor) FinishWritingInput() {
	e.CancelDeletionConfirmation()
	e.FinishChoiceInput()
	e.CancelFlow()
	e.materialize()
}

func (e *Editor) choiceInputEdits() (edits []sourceEdit, optionIndent string) {
	f, d := e.flow, e.draft
	text := strings.TrimSpace(f.text)
	if text == "" {
		return nil, ""
	}
	optionIndent = d.indent + "  "
	if f.choiceID == 0 {
		optionIndent = e.lineIndent(d.option)
	}
	label := choiceSourceLabel(f.choiceLocale, text)
	prefix, suffix := d.prefix, d.suffix
	eol := e.eol(d.atLine - 1)
	marker := "*"
	if f.repeat {
		marker = "+"
	}
	optionSource := marker + " " + label
	if strings.ContainsRune(text, ']') {
		// Put newly typed literal brackets on a separate label line so they
		// do not need escaping.
		optionSource = marker + eol + optionIndent + "  " + label
	}
	optionPrefix := prefix
	if f.choiceID != 0 {
		optionPrefix = ""
	}
	optionEdit := sourceEdit{start: d.at, end: d.at, text: optionPrefix + optionIndent + optionSource + suffix,
		beforeLine: true, newID: d.id, newStart: d.at + len(optionPrefix)}
	if f.choiceID != 0 {
		start := d.at + len(prefix)
		if d.at == len("\ufeff") && strings.HasPrefix(e.Text, "\ufeff") {
			start -= len("\ufeff")
		}
		group := "#choice"
		if f.loop {
			group += ".loop"
		}
		groupEdit := sourceEdit{start: d.at, end: d.at, text: prefix + d.indent + group + eol,
			beforeLine: true, newID: f.choiceID, newStart: start}
		// Both insert at the same offset. Insert the option first so adding
		// the group opener shifts its line and its ID into place together.
		return []sourceEdit{optionEdit, groupEdit}, optionIndent
	} else {
		return []sourceEdit{optionEdit}, optionIndent
	}
}

// PreviewChoiceInput returns a serialized snapshot without committing the draft,
// changing the caret, or affecting undo. The option line is zero-based.
func (e *Editor) PreviewChoiceInput() (string, int, bool) {
	if !e.choiceInput() {
		return "", 0, false
	}
	edits, _ := e.choiceInputEdits()
	if len(edits) == 0 {
		return "", 0, false
	}
	source := e.Text
	for _, edit := range edits {
		source = source[:edit.start] + edit.text + source[edit.end:]
	}
	offset := edits[0].newStart
	if len(edits) == 2 {
		offset += len(edits[1].text)
	}
	return source, strings.Count(source[:offset], "\n"), true
}

func (e *Editor) commitChoiceInput(enterBranch bool) bool {
	edits, optionIndent := e.choiceInputEdits()
	if len(edits) == 0 {
		return false
	}
	f, d := e.flow, e.draft
	text := strings.TrimSpace(f.text)
	e.finishChoiceUndo(f.id)
	e.record(0, time.Time{}, false)
	e.flow, e.draft = nil, nil
	e.apply(edits...)
	position := Position{Block: d.id, Field: OptionField, Offset: len(text)}
	e.place(position, false)
	if enterBranch {
		index := e.SourceLineIndex(d.id)
		e.makeDraft(e.structure.options[index].afterText+1, optionIndent+"  ", e.structure.depth[index], index, SpeakerField)
	}
	return true
}

func (e *Editor) newChoiceLocale(d *draftBeat) string {
	localized, plain := 0, 0
	for i, line := range e.Script.Lines {
		if line.Kind != Option {
			continue
		}
		option := e.structure.options[i]
		if line.Language != "" || option.textLine >= 0 && e.Script.Lines[option.textLine].Language != "" {
			localized++
		} else {
			plain++
		}
	}
	if localized <= plain {
		return ""
	}
	language := e.Script.Language
	if d.sectionStart >= 0 {
		language = e.Script.Lines[d.sectionStart].OriginalLocale
	}
	return language
}

func (e *Editor) validChoiceText(text string) bool {
	text = strings.TrimSpace(text)
	return text == "" || choiceSourceLabel(e.flow.choiceLocale, text) != ""
}

func choiceSourceLabel(locale, text string) string {
	variants := []string{text, `"` + text + `"`, `'` + text + `'`}
	prefix := "["
	if locale != "" {
		variants = variants[1:]
		prefix += "@" + locale + ": "
	}
	for _, value := range variants {
		// A raw fence can consume later source lines, as it can in an
		// existing option. Use the source view to enter raw spans.
		if _, found := rawFence(value, 0); found {
			continue
		}
		source := prefix + value + "]"
		label, ok := bracketLabel(source, 0, scriptSyntaxEnd(source, 0, len(source)))
		if ok && label.language == locale && source[label.start:label.end] == text {
			return source
		}
	}
	return ""
}
