package ktory

import (
	"fmt"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

const writingSequenceCount = 2500

type protectedFragment struct {
	kind Kind
	raw  string
}

// Parse independently from the editor's visible cells. The protected portions
// of option lines are retained even though their default-language quotes are
// editable. On dialogue lines the exact tag chain is retained, including any
// spaces between tags and padding after the last tag.
func protectedFragments(text string) []protectedFragment {
	return protectedFragmentsExcept(text)
}

func protectedFragmentsExcept(text string, excludeLines ...int) []protectedFragment {
	script := Parse(text)
	defaultOptions := make(map[int]int)
	for i, line := range script.Lines {
		if line.Language != "" && !strings.EqualFold(line.Language, line.OriginalLocale) {
			continue
		}
		if line.Kind == Option {
			// An empty marker can take its label on a separate line.
			if labels, _ := inlineOptionLabels(text, line); len(labels) != 0 || line.BodyStart != line.BodyEnd {
				defaultOptions[i] = i
			}
		} else if line.Kind == OptionTranslation {
			if _, found := defaultOptions[line.Owner]; !found {
				defaultOptions[line.Owner] = i
			}
		}
	}
	var fragments []protectedFragment
	for i, line := range script.Lines {
		if slices.Contains(excludeLines, i) {
			continue
		}
		switch line.Kind {
		case Header, LanguageDeclaration, SpeakerDeclaration, Command, Translation, Attachment, Section, Jump, Call, Return, EndJump, Break, RawContinuation:
			fragments = append(fragments, protectedFragment{line.Kind, text[line.Start:line.End]})
		case Option, OptionTranslation:
			owner := line.Owner
			if line.Kind == Option {
				owner = i
			}
			raw := text[line.Start:line.End]
			if chosen, found := defaultOptions[owner]; found && chosen == i {
				start, end := line.BodyStart, line.BodyEnd
				if line.Language == "" {
					// The parser trims whitespace inside a plain label. Users
					// can still write that whitespace within its brackets.
					if line.Kind == Option {
						if labels, _ := inlineOptionLabels(text, line); len(labels) > 0 {
							start, end = labels[0].bracketStart+1, labels[0].bracketEnd-1
						}
					} else if label, ok := bracketLabel(text, line.ContentStart, scriptSyntaxEnd(text, line.ContentStart, line.End)); ok {
						start, end = label.bracketStart+1, label.bracketEnd-1
					}
				}
				raw = text[line.Start:start] + text[end:line.End]
			}
			fragments = append(fragments, protectedFragment{line.Kind, raw})
		case Dialogue, Narration:
			if len(line.Tags) > 0 {
				fragments = append(fragments, protectedFragment{Attachment, text[line.Tags[0].Start:line.End]})
			}
		}
	}
	return fragments
}

func changedFragment(want, got []protectedFragment) string {
	for i := range min(len(want), len(got)) {
		if want[i] != got[i] {
			return fmt.Sprintf("protected fragment %d changed: want %q (kind %d), got %q (kind %d)",
				i, want[i].raw, want[i].kind, got[i].raw, got[i].kind)
		}
	}
	if len(got) > len(want) {
		return fmt.Sprintf("unexpected protected fragment %d: %q", len(want), got[len(want)].raw)
	}
	if len(got) < len(want) {
		return fmt.Sprintf("missing protected fragment %d: %q", len(got), want[len(got)].raw)
	}
	return ""
}

type writingKey struct {
	label            string
	key              Key
	shift, ctrl, alt bool
	burst            bool
}

var writingKeys = []writingKey{
	{label: "Backspace", key: Backspace},
	{label: "Delete", key: Delete},
	{label: "Backspace burst", key: Backspace, burst: true},
	{label: "Delete burst", key: Delete, burst: true},
	{label: "Left", key: Left},
	{label: "Right", key: Right},
	{label: "Up", key: Up},
	{label: "Down", key: Down},
	{label: "Home", key: Home},
	{label: "End", key: End},
	{label: "Ctrl+Left", key: Left, ctrl: true},
	{label: "Ctrl+Right", key: Right, ctrl: true},
	{label: "Ctrl+Home", key: Home, ctrl: true},
	{label: "Ctrl+End", key: End, ctrl: true},
	{label: "Shift+Left", key: Left, shift: true},
	{label: "Shift+Right", key: Right, shift: true},
	{label: "Shift+Up", key: Up, shift: true},
	{label: "Shift+Down", key: Down, shift: true},
	{label: "Shift+Home", key: Home, shift: true},
	{label: "Shift+End", key: End, shift: true},
	{label: "Ctrl+Shift+Home", key: Home, ctrl: true, shift: true},
	{label: "Ctrl+Shift+End", key: End, ctrl: true, shift: true},
	{label: "Enter", key: Enter},
	{label: "Shift+Enter", key: Enter, shift: true},
	{label: "Tab", key: Tab},
	{label: "Shift+Tab", key: Tab, shift: true},
	{label: "Alt+Down", key: Down, alt: true},
	{label: "Esc", key: Escape},
	{label: "Enter burst", key: Enter, burst: true},
	{label: "Shift+Tab burst", key: Tab, shift: true, burst: true},
}

type writingAction uint8

const (
	pressWritingKey writingAction = iota
	clickWriting
	extendWriting
	clickStop
	clickOption
	typeWriting
	pasteWriting
	cutWriting
	copyWriting
	switchWriting
	clickSectionTail
	insertWritingFlow
	typeWritingTransfer
	indentInSourceView
	insertWritingChoice
	appendWritingChoiceOption
	eraseWritingTransfer
	appendWritingRepeatOption
	toggleWritingLoop
	toggleWritingRepeat
	exitWritingLoop
	deleteWritingOption
	deleteWritingSection
	deleteWritingMenu
	deleteEmptyBeat
	deleteWritingSelection
	writingActionCount
)

type writingOperation struct {
	action writingAction
	a, b   int
	at     time.Time
}

var writingText = []string{
	"字", "潮風", "A", " e\u0301", "👩‍🚀", "月岛", "クトリ", "yu", ":", "：", " ", string('"'), "\\",
}

var writingPaste = []string{"剪贴板", "複数文字", "𠮷祥", " sea ", "🕯️"}

func (op writingOperation) String() string {
	switch op.action {
	case pressWritingKey:
		return writingKeys[op.a%len(writingKeys)].label
	case clickWriting:
		return fmt.Sprintf("click cell #%d byte-choice #%d", op.a, op.b)
	case extendWriting:
		return fmt.Sprintf("extend selection to cell #%d byte-choice #%d", op.a, op.b)
	case clickStop:
		return fmt.Sprintf("click stop #%d", op.a)
	case clickOption:
		return fmt.Sprintf("click option text #%d byte-choice #%d", op.a, op.b)
	case typeWriting:
		return fmt.Sprintf("type %q", writingText[op.a%len(writingText)])
	case pasteWriting:
		return fmt.Sprintf("paste %q", writingPaste[op.a%len(writingPaste)])
	case cutWriting:
		return "Cut"
	case copyWriting:
		return "Copy"
	case switchWriting:
		return fmt.Sprintf("Writing → Performance, click cell #%d, click offset-choice #%d → Writing", op.a, op.b)
	case clickSectionTail:
		return "click the last stop or beat in a named section"
	case insertWritingFlow:
		return fmt.Sprintf("insert %s in writing at cell #%d", generatedFlowKind(op.a).Label(), op.b)
	case typeWritingTransfer:
		return fmt.Sprintf("type a replacement target on transfer #%d", op.a)
	case eraseWritingTransfer:
		return fmt.Sprintf("clear target on transfer #%d with Backspace, then commit", op.a)
	case insertWritingChoice:
		return fmt.Sprintf("insert a choice group in writing at cell #%d", op.b)
	case appendWritingChoiceOption:
		return fmt.Sprintf("type * to add an option at the end of branch #%d", op.a)
	case appendWritingRepeatOption:
		return fmt.Sprintf("type + to add a repeatable option at the end of branch #%d", op.a)
	case toggleWritingLoop:
		return "toggle the choice loop at the cursor"
	case toggleWritingRepeat:
		return "toggle repeatability at the cursor"
	case exitWritingLoop:
		return fmt.Sprintf("insert a loop exit in branch #%d", op.a)
	case deleteWritingOption:
		return fmt.Sprintf("Backspace twice at the start of option #%d", op.a)
	case deleteWritingSection:
		return fmt.Sprintf("%s twice on section #%d", writingKeys[op.b%2].label, op.a)
	case deleteWritingMenu:
		return fmt.Sprintf("delete %s containing cell #%d from the menu", []string{"option", "group"}[op.b%2], op.a)
	case deleteWritingSelection:
		return fmt.Sprintf("%s twice between beats #%d and #%d", writingKeys[op.b%2].label, op.a, op.b)
	case deleteEmptyBeat:
		return fmt.Sprintf("%s on empty beat #%d (confirm %t)", writingKeys[op.b%2].label, op.a, op.b%3 != 0)
	case indentInSourceView:
		return fmt.Sprintf("indent selection in source view at cells #%d and #%d", op.a, op.b)
	}
	panic("unknown writing operation")
}

func offsetChoice(e *Editor, cell Cell, b int) int {
	if cell.Start < 0 || cell.End > len(e.Text) || cell.Start == cell.End || !cell.Editable {
		return 0
	}
	if cell.Field == SpeakerField && !e.SpeakerTyping {
		return b % 2 * (cell.End - cell.Start)
	}
	var offsets []int
	for i := range e.Text[cell.Start:cell.End] {
		offsets = append(offsets, i)
	}
	offsets = append(offsets, cell.End-cell.Start)
	return offsets[b%len(offsets)]
}

func randomClick(e *Editor, a, b int, only Field, filter, extend bool) {
	type target struct {
		block int
		cell  Cell
	}
	var targets []target
	for _, block := range e.Blocks {
		for _, cell := range block.Fields {
			if !filter || cell.Field == only {
				targets = append(targets, target{block.ID, cell})
			}
		}
	}
	if len(targets) == 0 {
		return
	}
	picked := targets[a%len(targets)]
	e.SetCursor(Position{Block: picked.block, Field: picked.cell.Field, Offset: offsetChoice(e, picked.cell, b)}, extend)
}

func generatedFlowKind(value int) FlowKind {
	return []FlowKind{FlowSection, FlowJump, FlowCall}[value%3]
}

func (op writingOperation) optionText() string {
	return fmt.Sprintf("选项%d", op.at.UnixNano())
}

func (op writingOperation) transferTarget() string {
	return fmt.Sprintf("Edited_%d", op.at.UnixNano())
}

// The returned ID identifies the explicit flow edit or the newly added option.
func (op writingOperation) perform(e *Editor, deletion *randomBlockDeletion) int {
	switch op.action {
	case pressWritingKey:
		key := writingKeys[op.a%len(writingKeys)]
		e.Handle(KeyInput{Key: key.key, Shift: key.shift, Ctrl: key.ctrl, Alt: key.alt, At: op.at})
	case clickWriting, extendWriting:
		randomClick(e, op.a, op.b, BodyField, false, op.action == extendWriting)
	case clickStop:
		randomClick(e, op.a, op.b, StopField, true, false)
	case clickOption:
		randomClick(e, op.a, op.b, OptionField, true, false)
	case typeWriting:
		e.Type(writingText[op.a%len(writingText)], op.at)
	case pasteWriting:
		e.Paste(writingPaste[op.a%len(writingPaste)])
	case cutWriting:
		e.Cut()
	case copyWriting:
		e.Copy()
	case switchWriting:
		e.SetMode(Performance)
		randomClick(e, op.a, op.b, RawField, false, false)
		e.SetMode(Writing)
	case clickSectionTail:
		for i := len(e.Blocks) - 1; i >= 0; i-- {
			block := e.Blocks[i]
			if block.Line.Section == "" {
				continue
			}
			if body, ok := block.Cell(BodyField); ok {
				e.SetCursor(Position{Block: block.ID, Field: BodyField, Offset: body.End - body.Start}, false)
				break
			}
			if _, ok := block.Cell(StopField); ok {
				e.SetCursor(Position{Block: block.ID, Field: StopField}, false)
				break
			}
		}
	case insertWritingFlow:
		e.CancelFlow()
		randomClick(e, op.b, op.a, BodyField, false, false)
		kind := generatedFlowKind(op.a)
		e.BeginFlow(kind)
		if e.flow != nil && e.flow.kind == kind {
			id := e.Cursor.Block
			e.Type(fmt.Sprintf("Added_%d", op.at.UnixNano()), op.at)
			e.Handle(KeyInput{Key: Enter, At: op.at})
			return id
		}
	case typeWritingTransfer, eraseWritingTransfer:
		e.CancelFlow()
		var transfers []int
		for _, block := range e.Blocks {
			if _, ok := block.Cell(StopField); ok && block.Line.IsTransfer() {
				transfers = append(transfers, block.ID)
			}
		}
		if len(transfers) > 0 {
			id := transfers[op.a%len(transfers)]
			e.SetCursor(Position{Block: id, Field: StopField}, false)
			if op.action == eraseWritingTransfer {
				e.Handle(KeyInput{Key: Backspace, At: op.at})
			} else {
				e.Type(op.transferTarget(), op.at)
			}
			e.Handle(KeyInput{Key: Enter, At: op.at})
			return id
		}
	case insertWritingChoice:
		e.CancelFlow()
		randomClick(e, op.b, op.a, BodyField, false, false)
		e.BeginFlow(FlowChoice)
		return op.commitChoice(e, FlowChoice)
	case appendWritingChoiceOption, appendWritingRepeatOption, exitWritingLoop:
		if op.action == exitWritingLoop && e.flow != nil {
			return 0
		}
		e.CancelFlow()
		var options []int
		for i := range e.Script.Lines {
			if option, ok := e.structure.options[i]; ok && option.group >= 0 {
				if op.action == exitWritingLoop && (!e.inChoiceLoop(i) || e.Script.Lines[i].OptionTransfer.Kind != 0) {
					continue
				}
				options = append(options, i)
			}
		}
		if len(options) > 0 {
			index := options[op.a%len(options)]
			option := e.structure.options[index]
			e.makeDraft(option.end, e.optionIndent(option), e.structure.groups[option.group].depth, index, SpeakerField)
			if op.action == exitWritingLoop {
				id := e.draft.id
				e.BeginFlow(FlowBreak)
				return id
			}
			if op.action == appendWritingRepeatOption {
				e.Type([]string{"+", "＋"}[op.b%2], op.at)
				return op.commitChoice(e, FlowRepeatOption)
			}
			e.Type("*", op.at)
			return op.commitChoice(e, FlowChoiceOption)
		}
	case toggleWritingLoop, toggleWritingRepeat:
		option, group := e.choiceAtCursor()
		if op.action == toggleWritingLoop {
			if e.ToggleChoiceLoop() && group >= 0 {
				return e.SourceLineID(e.structure.groups[group].start)
			}
		} else if e.ToggleRepeatOption() && option >= 0 {
			return e.SourceLineID(option)
		}
	case deleteWritingOption, deleteWritingSection, deleteWritingMenu:
		op.deleteBlock(e, deletion)
	case indentInSourceView:
		mode := Performance
		if op.a%2 == 0 {
			mode = ScriptMode
		}
		e.SetMode(mode)
		randomClick(e, op.a, op.b, RawField, false, false)
		if op.a%3 == 0 {
			randomClick(e, op.b, op.a, RawField, false, true)
		}
		key := Indent
		if op.b%2 == 0 {
			key = Outdent
		}
		e.Handle(KeyInput{Key: key, Ctrl: true, At: op.at})
		e.SetMode(Writing)
	}
	return 0
}

type randomBlockDeletion struct {
	start, end        int
	firstOptionHeader int
	active            bool
}

// Include real empty beats with different kinds of owned content in the
// in-memory samples so the targeted random actions have candidates from step one.
const randomEmptyBeats = "\n: \n\n: .wait(1)\n: \n  @ja: 訳\n  @en: '''\ntext\n'''\n  .voice(x)\n: 邻拍\n  @ja: 残す\n"

func (op writingOperation) checkEmptyBeatKey(e *Editor) string {
	if e.flow != nil || e.SpeakerTyping || e.emptyBeat != 0 {
		return ""
	}
	var beats []Block
	for _, block := range e.Blocks {
		body, ok := block.Cell(BodyField)
		if !block.Draft && block.Line.IsBeat() && block.Line.Speaker == "" && ok && body.Start == body.End {
			beats = append(beats, block)
		}
	}
	if len(beats) == 0 {
		return ""
	}
	block := beats[op.a%len(beats)]
	index := block.LineIndex
	lines := e.Script.Lines
	end := index + 1
	// Derive the contiguous owned rows from the parser, independently of
	// the editor's lastOwned index and the range advertised by the frame.
	for i := end; i < len(lines); i++ {
		line := lines[i]
		if line.Kind == Blank {
			continue
		}
		owner := line.Owner
		if line.Kind == RawContinuation && owner >= 0 && lines[owner].Kind == Translation {
			owner = lines[owner].Owner
		}
		if owner != index {
			break
		}
		end = i + 1
	}
	key := writingKeys[op.b%2].key
	field := SpeakerField
	if key == Delete && op.a%2 == 0 {
		field = BodyField
	}
	before := e.Text
	caret := Position{Block: block.ID, Field: field}
	e.SetCursor(caret, false)
	e.Handle(KeyInput{Key: key, At: op.at})
	e.ReleaseKey(key)
	if end > index+1 || len(block.Line.Tags) > 0 {
		hint := e.BlockDeletionHint()
		if e.Text != before || e.Cursor != caret || hint.Key != key || !slices.Equal(hint.Ranges, []LineRange{{index, end}}) {
			return fmt.Sprintf("first press on protected empty beat %d changed source, caret or frame: %+v", index, hint)
		}
		if op.b%3 == 0 {
			e.Handle(KeyInput{Key: Escape})
			if e.Text != before || e.BlockDeletionHint().Key != 0 {
				return "cancelling an empty beat frame changed the source or retained the frame"
			}
			return ""
		}
		e.Handle(KeyInput{Key: key, At: op.at})
		e.ReleaseKey(key)
	}
	d := randomBlockDeletion{start: index, end: end, firstOptionHeader: -1}
	return d.check(before, e.Text, lines)
}

// Use real beat endpoints in either direction. Independently verify the
// ownership of every hidden row in the preview, then check the source line
// identities, bytes and order after confirming it.
func (op writingOperation) checkSelectionKey(e *Editor) string {
	if e.flow != nil || e.SpeakerTyping || e.emptyBeat != 0 {
		return ""
	}
	var beats []Block
	for _, block := range e.Blocks {
		if !block.Draft && block.Line.IsBeat() && !block.Rule {
			beats = append(beats, block)
		}
	}
	if len(beats) < 2 {
		return ""
	}
	a := op.a % len(beats)
	b := (a + 1 + op.b%(len(beats)-1)) % len(beats)
	for j, index := range []int{a, b} {
		block := beats[index]
		body, _ := block.Cell(BodyField)
		offset := offsetChoice(e, body, []int{op.b, op.a}[j])
		e.SetCursor(Position{block.ID, BodyField, offset}, j == 1)
	}
	first, last := e.orderedSelection()
	head, _ := e.block(first.Block)
	tail, _ := e.block(last.Block)
	original, ids, lines := e.Text, e.ids, e.Script.Lines
	lo, hi := head.LineIndex, tail.LineIndex+1
	if first == e.atEnd(first) {
		lo++
	}
	if last.Offset == 0 {
		hi--
	}
	touched, singleBeat := 0, -1
	for i := lo; i < hi; i++ {
		line := lines[i]
		switch {
		case line.IsBeat():
			singleBeat = i
		case line.Kind == Option, line.Kind == Section, line.IsTransfer(), line.Kind == Command && !isChoice(original, line):
		default:
			continue
		}
		touched++
	}
	if touched != 1 {
		singleBeat = -1
	}
	anchor, cursor := e.Anchor, e.Cursor
	key := writingKeys[op.b%2].key
	e.Handle(KeyInput{Key: key})
	hint := e.BlockDeletionHint()
	removed := make([]bool, len(lines))
	var excluded []int
	if hint.Key != 0 {
		if singleBeat >= 0 {
			return fmt.Sprintf("single touched beat %d was framed", singleBeat)
		}
		if hint.Key != key || e.Text != original || anchor != e.Anchor || cursor != e.Cursor {
			return "first selection press changed source or selection, or framed the wrong key"
		}
		for _, r := range hint.Ranges {
			for i := r.StartLine; i < r.EndLine; i++ {
				removed[i] = true
				excluded = append(excluded, i)
			}
		}
		// A fully covered section or option owns all its hidden rows.
		structural := make([]bool, len(lines))
		for i := head.LineIndex + 1; i <= tail.LineIndex; i++ {
			if !removed[i] {
				continue
			}
			var r randomBlockDeletion
			switch {
			case lines[i].Kind == Section:
				r = expectedRandomDeletion(e, i, true, false)
			case lines[i].Kind == Option:
				r = expectedRandomDeletion(e, i, false, false)
			case isChoice(original, lines[i]):
				group := slices.IndexFunc(e.structure.groups, func(g choiceGroup) bool { return g.start == i })
				if group < 0 || len(e.structure.groups[group].options) == 0 {
					continue
				}
				r = expectedRandomDeletion(e, e.structure.groups[group].options[0], false, true)
			default:
				continue
			}
			for j := r.start; j < r.end; j++ {
				if !removed[j] {
					return fmt.Sprintf("frame split the structure on line %d at line %d", i, j)
				}
				structural[j] = true
			}
		}
		for _, i := range excluded {
			line := lines[i]
			switch {
			case structural[i], line.Kind == Blank:
			case line.IsBeat():
				if i < lo || i >= hi {
					return fmt.Sprintf("frame included untouched beat %d", i)
				}
			case (line.Kind == Command && !isChoice(original, line) || line.IsTransfer()) && i > head.LineIndex && i < tail.LineIndex:
			case line.Kind == Translation || line.Kind == RawContinuation || line.Kind == Attachment:
				owner := line.Owner
				if owner >= 0 && lines[owner].Kind == Translation {
					owner = lines[owner].Owner
				}
				if owner < 0 || !lines[owner].IsBeat() || !removed[owner] {
					return fmt.Sprintf("hidden line %d framed without its beat", i)
				}
			default:
				return fmt.Sprintf("framed unowned hidden line %d", i)
			}
		}
		e.ReleaseKey(key)
		e.Handle(KeyInput{Key: key})
	}
	for i := lo; i < hi; i++ {
		line := lines[i]
		if i != singleBeat && (line.IsBeat() || line.IsTransfer() || line.Kind == Command && !isChoice(original, line)) && !removed[i] {
			return fmt.Sprintf("touched beat or stop %d missing from frame", i)
		}
	}
	e.ReleaseKey(key)
	if err := changedFragment(protectedFragmentsExcept(original, excluded...), protectedFragments(e.Text)); err != "" {
		return err
	}
	previousLine := -1
	for i, line := range lines {
		if line.Start == len(original) {
			continue
		}
		j := e.SourceLineIndex(ids[i])
		if removed[i] {
			if j >= 0 {
				return fmt.Sprintf("framed line %d survived", i)
			}
			continue
		}
		if j <= previousLine {
			return fmt.Sprintf("unframed line %d moved or vanished", i)
		}
		previousLine = j
		if i != singleBeat {
			next := e.Script.Lines[j]
			want := original[line.Start:line.Next]
			got := e.Text[next.Start:next.Next]
			if j == 0 && i != 0 && strings.HasPrefix(original, "\ufeff") {
				got = strings.TrimPrefix(got, "\ufeff")
			}
			if got != want {
				return fmt.Sprintf("unframed line %d changed bytes", i)
			}
		}
	}
	return ""
}

func (op writingOperation) deleteBlock(e *Editor, deletion *randomBlockDeletion) {
	// Keep positioning separate from operations that settle a speaker name
	// or an uncommitted flow field when the caret leaves it.
	if e.flow != nil || e.SpeakerTyping || e.emptyBeat != 0 {
		return
	}
	var positions []Position
	for _, block := range e.Blocks {
		if block.Draft || len(block.Fields) == 0 {
			continue
		}
		switch op.action {
		case deleteWritingOption:
			if _, ok := block.Cell(OptionField); ok {
				positions = append(positions, Position{Block: block.ID, Field: OptionField})
			}
		case deleteWritingSection:
			if block.Kind == Section {
				positions = append(positions, Position{Block: block.ID, Field: StopField})
			}
		case deleteWritingMenu:
			if choice, ok := e.structure.options[e.structure.optionAt[block.LineIndex]]; ok && choice.group >= 0 {
				positions = append(positions, Position{Block: block.ID, Field: block.Fields[0].Field})
			}
		}
	}
	if len(positions) == 0 {
		return
	}
	e.SetCursor(positions[op.a%len(positions)], false)
	block, _ := e.CursorBlock()
	if op.action == deleteWritingSection {
		*deletion = expectedRandomDeletion(e, block.LineIndex, true, false)
	} else {
		index := block.LineIndex
		if op.action == deleteWritingMenu {
			index = e.structure.optionAt[index]
		}
		*deletion = expectedRandomDeletion(e, index, false, op.action == deleteWritingMenu && op.b%2 == 1)
	}
	if op.action == deleteWritingMenu {
		e.DeleteChoice(op.b%2 == 1)
		return
	}
	key := Backspace
	if op.action == deleteWritingSection {
		key = writingKeys[op.b%2].key
	}
	e.Handle(KeyInput{Key: key, At: op.at})
	e.ReleaseKey(key)
	e.Handle(KeyInput{Key: key, At: op.at})
	e.ReleaseKey(key)
}

// Find the expected end from the last member's ownership, independently of
// the deletion hint and the byte edit it produces.
func expectedRandomDeletion(e *Editor, index int, section, wholeGroup bool) randomBlockDeletion {
	lines := e.Script.Lines
	start, last := index, index
	firstOptionHeader := -1
	if !section {
		if option := e.structure.options[index]; option.group >= 0 {
			group := e.structure.groups[option.group]
			if wholeGroup || len(group.options) == 1 {
				start, last = group.start, group.options[len(group.options)-1]
			} else if index == group.options[0] {
				firstOptionHeader = group.start
			}
		}
	}
	end := last + 1
	for i := end; i < len(lines); i++ {
		line := lines[i]
		raw := e.Text[line.ContentStart:line.End]
		owned := false
		switch {
		case line.Kind == Blank:
			continue
		case line.Kind == RawContinuation:
			owned = line.Owner >= last
		case strings.HasPrefix(raw, "//"):
			owned = line.Indent > lines[last].Indent
			if !owned {
				continue
			}
		case section:
			owned = line.SectionStart == last
		default:
			owned = line.Indent > lines[last].Indent || line.Kind == OptionTranslation && line.Owner == last
		}
		if !owned {
			break
		}
		end = i + 1
	}
	return randomBlockDeletion{start: start, end: end, firstOptionHeader: firstOptionHeader, active: true}
}

func (d randomBlockDeletion) check(before, after string, lines []Line) string {
	var want strings.Builder
	if strings.HasPrefix(before, "\ufeff") {
		want.WriteString("\ufeff")
	}
	left, right := d.start, d.end
	for left > 0 && lines[left-1].Kind == Blank {
		left--
	}
	for right < len(lines) && lines[right].Kind == Blank {
		right++
	}
	dropHeaderGap := d.firstOptionHeader >= 0 && left == d.firstOptionHeader+1
	for i, line := range lines {
		if i >= d.start && i < d.end {
			continue
		}
		if i >= left && i < right && (right == len(lines) || left < d.start && d.end < right && i != left) {
			continue
		}
		if d.firstOptionHeader >= 0 && (i >= d.end && i < right || dropHeaderGap && i >= left && i < d.start) {
			continue
		}
		start := line.Start
		if i == 0 && strings.HasPrefix(before, "\ufeff") {
			start += len("\ufeff")
		}
		want.WriteString(before[start:line.Next])
	}
	if want.String() != after {
		expected := want.String()
		common := 0
		for common < min(len(expected), len(after)) && expected[common] == after[common] {
			common++
		}
		return fmt.Sprintf("expected only whole block [%d, %d) and its surplus blank lines to disappear, at byte %d: want %q got %q, original block and neighbours %q",
			d.start, d.end, common, expected[common:min(len(expected), common+100)], after[common:min(len(after), common+100)],
			before[lines[max(0, d.start-2)].Start:lines[min(len(lines)-1, d.end+2)].Next])
	}
	return ""
}

func (op writingOperation) commitChoice(e *Editor, kind FlowKind) int {
	block, ok := e.CursorBlock()
	if !ok || !block.Draft || block.Flow != kind || e.Cursor.Field != OptionField {
		panic(fmt.Sprintf("choice insertion did not open the option text: %+v", block))
	}
	e.Type(op.optionText(), op.at)
	e.Handle(KeyInput{Key: Enter, At: op.at})
	return block.ID
}

// Expand repeated key presses before replay so the minimizer can shorten a
// failing burst all the way down to the offending individual keystrokes.
func expandWritingBursts(ops []writingOperation) []writingOperation {
	expanded := make([]writingOperation, 0, len(ops))
	for _, op := range ops {
		keyIndex := op.a % len(writingKeys)
		if op.action != pressWritingKey || !writingKeys[keyIndex].burst {
			expanded = append(expanded, op)
			continue
		}
		repeats := op.b%50 + 2
		pressed := writingKeys[keyIndex]
		op.a = slices.IndexFunc(writingKeys, func(key writingKey) bool {
			return !key.burst && key.key == pressed.key && key.shift == pressed.shift && key.ctrl == pressed.ctrl && key.alt == pressed.alt
		})
		for range repeats {
			expanded = append(expanded, op)
		}
	}
	return expanded
}

func replayWriting(original string, protected []protectedFragment, ops []writingOperation) (failure string, index int) {
	index = -1
	defer func() {
		if recovered := recover(); recovered != nil {
			failure = fmt.Sprintf("panic: %v", recovered)
		}
	}()
	editor := NewEditor(original)
	previous := original
	for i, op := range ops {
		index = i
		if op.action == deleteEmptyBeat || op.action == deleteWritingSelection {
			var err string
			if op.action == deleteEmptyBeat {
				err = op.checkEmptyBeatKey(editor)
			} else {
				err = op.checkSelectionKey(editor)
			}
			if err != "" {
				return err, index
			}
			previous = editor.Text
			protected = protectedFragments(previous)
			continue
		}
		beforeIDs := editor.ids
		beforeLines := editor.Script.Lines
		flow := editor.flow
		var deletion randomBlockDeletion
		flowID := op.perform(editor, &deletion)
		if deletion.active {
			if err := deletion.check(previous, editor.Text, beforeLines); err != "" {
				return err, index
			}
			protected = protectedFragments(editor.Text)
			previous = editor.Text
			continue
		}
		if flowID != 0 {
			line := editor.SourceLineIndex(flowID)
			switch op.action {
			case typeWritingTransfer:
				if line < 0 {
					return "typing a transfer target removed the line", index
				}
				transfer := editor.Script.Lines[line]
				if !transfer.IsTransfer() || editor.Text[transfer.BodyStart:transfer.BodyEnd] != op.transferTarget() {
					return "typing a transfer target did not replace the target", index
				}
			case eraseWritingTransfer:
				if line >= 0 {
					return "committing a cleared transfer target did not delete the line", index
				}
			case insertWritingChoice, appendWritingChoiceOption, appendWritingRepeatOption:
				if editor.Text == previous {
					return "committing an option did not change the source", index
				}
			}
		}
		if editor.Text != previous {
			beforeLine := slices.Index(beforeIDs, flowID)
			switch op.action {
			case toggleWritingLoop, toggleWritingRepeat:
				afterLine := editor.SourceLineIndex(flowID)
				if beforeLine < 0 || afterLine != beforeLine ||
					!sameOutsideChoiceToggle(previous, editor.Text, beforeLines[beforeLine], editor.Script.Lines[afterLine], op.action) {
					return "a choice toggle changed bytes outside its loop tag or option marker", index
				}
			case exitWritingLoop:
				line := editor.SourceLineIndex(flowID)
				if beforeLine >= 0 || line < 0 || !onlyInsertedLoopExit(previous, editor.Text, editor.Script.Lines[line]) {
					return "exiting a loop changed more than one new break line", index
				}
			}
			if op.action == switchWriting {
				return "changing views or moving the caret in Performance edited the source", index
			}
			if op.action == copyWriting {
				return "copy edited the source", index
			}
			if !utf8.ValidString(editor.Text) {
				return "writing produced invalid UTF-8", index
			}
			if op.action == indentInSourceView {
				if !slices.Equal(withoutSourceIndent(previous), withoutSourceIndent(editor.Text)) {
					return "indent changed non-indent bytes or moved source lines", index
				}
			} else {
				if flowID == 0 && flow != nil && flow.editing && editor.flow == nil && op.action == pressWritingKey {
					switch writingKeys[op.a%len(writingKeys)].key {
					case Enter, Tab:
						flowID = flow.id
					case Backspace, Delete:
						line := beforeLines[slices.Index(beforeIDs, flow.id)]
						start := line.Start
						if start == 0 && strings.HasPrefix(previous, "\ufeff") {
							start = len("\ufeff")
						}
						if flow.text != "" || !line.IsTransfer() || editor.SourceLineIndex(flow.id) >= 0 ||
							editor.Text != previous[:start]+previous[line.Next:] {
							return "erase key changed more than the transfer with an empty target", index
						}
						flowID = flow.id
					}
				}
				want, got := protected, protectedFragments(editor.Text)
				if flowID == 0 && op.action == pressWritingKey {
					if key := writingKeys[op.a%len(writingKeys)].key; key == Backspace || key == Delete {
						oldExcluded, newExcluded, failure := mergedBeats(previous, beforeLines, beforeIDs, editor)
						if failure != "" {
							return failure, index
						}
						if oldExcluded != nil {
							want, got = protectedFragmentsExcept(previous, oldExcluded...), protectedFragmentsExcept(editor.Text, newExcluded...)
						}
					}
				}
				if flowID != 0 {
					want = protectedFragmentsExcept(previous, slices.Index(beforeIDs, flowID))
					line := editor.SourceLineIndex(flowID)
					excluded := []int{line}
					if op.action == insertWritingChoice || op.action == appendWritingChoiceOption || op.action == appendWritingRepeatOption {
						if line < 0 || slices.Contains(beforeIDs, flowID) {
							return "choice insertion did not add a new source line", index
						}
						option := editor.Script.Lines[line]
						marker := byte('*')
						if op.action == appendWritingRepeatOption {
							marker = '+'
						}
						if option.Kind != Option || editor.Text[option.ContentStart] != marker ||
							editor.Text[option.BodyStart:option.BodyEnd] != op.optionText() {
							return "choice insertion produced the wrong option", index
						}
						if op.action == insertWritingChoice {
							if line == 0 || slices.Contains(beforeIDs, editor.SourceLineID(line-1)) {
								return "choice insertion did not add a new group opener", index
							}
							opener := editor.Script.Lines[line-1]
							if opener.Kind != Command || editor.Text[opener.ContentStart:opener.End] != "#choice" {
								return "choice insertion produced the wrong group opener", index
							}
							excluded = append(excluded, line-1)
						}
					}
					got = protectedFragmentsExcept(editor.Text, excluded...)
				}
				if failure := changedFragment(want, got); failure != "" {
					return failure, index
				}
			}
			protected = protectedFragments(editor.Text)
			previous = editor.Text
		}
	}
	editor.CancelFlow()
	for count := 0; len(editor.past) > 0; count++ {
		if count > max(1, len(ops))*120 {
			return "undo never exhausted the history", index
		}
		editor.SetMode(editor.past[len(editor.past)-1].mode)
		if !editor.Undo() {
			return "undo failed in the view where the edit was made", index
		}
	}
	if editor.Text != original {
		offset := 0
		for offset < min(len(editor.Text), len(original)) && editor.Text[offset] == original[offset] {
			offset++
		}
		return fmt.Sprintf("undo differs from original at byte %d: got %q, want %q",
			offset, editor.Text[offset:min(len(editor.Text), offset+40)], original[offset:min(len(original), offset+40)]), index
	}
	return "", index
}

func sameOutsideChoiceToggle(before, after string, old, updated Line, action writingAction) bool {
	if action == toggleWritingRepeat {
		return old.Kind == Option && updated.Kind == Option &&
			before[:old.ContentStart]+before[old.ContentStart+1:] == after[:updated.ContentStart]+after[updated.ContentStart+1:] &&
			(before[old.ContentStart] == '*' && after[updated.ContentStart] == '+' ||
				before[old.ContentStart] == '+' && after[updated.ContentStart] == '*')
	}
	withoutLoop := func(source string, line Line) (string, bool) {
		loop := false
		for i := len(line.Tags) - 1; i >= 1; i-- {
			tag := line.Tags[i]
			if strings.EqualFold(tag.Name, "loop") {
				source = source[:tag.Start] + source[tag.End:]
				loop = true
			}
		}
		return source, loop
	}
	left, wasLoop := withoutLoop(before, old)
	right, isLoop := withoutLoop(after, updated)
	return isChoice(before, old) && isChoice(after, updated) && wasLoop != isLoop && left == right
}

func onlyInsertedLoopExit(before, after string, line Line) bool {
	if line.Kind != Break || after[line.ContentStart:line.End] != "-> break" {
		return false
	}
	if after[:line.Start]+after[line.Next:] == before {
		return true
	}
	// Appending to a file without a final newline also adds the separator.
	if line.Next == len(after) && line.Start >= len(before) && after[:len(before)] == before {
		switch after[len(before):line.Start] {
		case "\n", "\r", "\r\n":
			return true
		}
	}
	return false
}

func withoutSourceIndent(source string) []string {
	var out []string
	for _, line := range Parse(source).Lines {
		value := source[line.Start:line.Next]
		if line.Kind != Section {
			bom := ""
			if line.Start == 0 && strings.HasPrefix(value, "\ufeff") {
				bom = "\ufeff"
				value = strings.TrimPrefix(value, bom)
			}
			value = bom + strings.TrimLeft(value, " \t")
		}
		out = append(out, value)
	}
	return out
}

// Shorten a failing prefix, then remove contiguous chunks of diminishing size
// until every individual operation is needed to reproduce the failure.
func minimizeWritingFailure(original string, protected []protectedFragment, ops []writingOperation, failingIndex int, message string) []writingOperation {
	if failingIndex >= 0 {
		ops = ops[:failingIndex+1]
	}
	for size := len(ops) / 2; size > 0; size /= 2 {
		for i := 0; i+size <= len(ops); {
			candidate := slices.Concat(ops[:i], ops[i+size:])
			failure, _ := replayWriting(original, protected, candidate)
			if failure == message {
				ops = candidate
				i = 0
			} else {
				i++
			}
		}
	}
	return ops
}

func loadSample(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name+".ktr"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestRandomWritingProtection(t *testing.T) {
	const seed = 169331
	for _, name := range []string{"lab", "scarborough"} {
		t.Run(name, func(t *testing.T) {
			source := loadSample(t, name)
			if name == "lab" {
				source += "\n=== Shorthand ===\n  远处亮了。 .wait(1)\n    @ja: 遠くが明るくなった。\n    .voice(x)\n  灯亮了。\n  海平静了。\n"
				source += "\n#choice.foo.loop(count=3).bar // keep\n  + [再来]\n    : 又一回。\n  * [离开]\n    -> break\n"
			}
			source += randomEmptyBeats
			protected := protectedFragments(source)
			if len(protected) < 10 {
				t.Fatalf("sample has only %d protected fragments", len(protected))
			}
			random := rand.New(rand.NewSource(seed))
			for sequence := range writingSequenceCount {
				length := 16 + random.Intn(49)
				ops := make([]writingOperation, length)
				at := time.Unix(1, 0)
				for i := range ops {
					at = at.Add(time.Duration(1+random.Intn(750)) * time.Millisecond)
					op := writingOperation{action: writingAction(random.Intn(int(writingActionCount))), a: random.Intn(997), b: random.Intn(997), at: at}
					// Prefer repeated editing and adjacent moves while still
					// including room to jump, select, and change viewpoints.
					if random.Intn(3) == 0 {
						op.action = pressWritingKey
					}
					ops[i] = op
				}
				// Exercise stops, cross-beat edits, scope exits and structural
				// insertions alongside the random mix.
				switch sequence % 16 {
				case 0:
					ops[0].action, ops[1].action = clickStop, typeWriting
				case 1:
					ops[0].action, ops[1].action = clickStop, pasteWriting
				case 2:
					ops[0].action, ops[1].action = clickStop, pressWritingKey
					ops[1].a %= 4 // A Backspace/Delete key or burst.
				case 3, 4:
					ops[0].action, ops[1].action = clickWriting, extendWriting
					ops[2].action = cutWriting
					if sequence%16 == 4 {
						ops[2].action, ops[2].a = pressWritingKey, 1
					}
				case 5:
					ops[0].action, ops[1].action = clickOption, typeWriting
				case 6, 7:
					ops[0].action = clickSectionTail
					ops[1].action, ops[1].a = pressWritingKey, slices.IndexFunc(writingKeys, func(key writingKey) bool {
						return key.label == "Enter"
					})
					label := "Enter burst"
					if sequence%16 == 7 {
						label = "Shift+Tab burst"
					}
					ops[2].action, ops[2].a = pressWritingKey, slices.IndexFunc(writingKeys, func(key writingKey) bool {
						return key.label == label
					})
				case 8, 9:
					ops[0].action, ops[1].action = insertWritingChoice, appendWritingChoiceOption
				case 10:
					ops[0].action = typeWritingTransfer
				case 11:
					ops[0].action = eraseWritingTransfer
				case 12:
					ops[0].action = appendWritingRepeatOption
				case 13:
					ops[0].action, ops[1].action = clickOption, toggleWritingLoop
				case 14:
					ops[0].action, ops[1].action = clickOption, toggleWritingRepeat
				case 15:
					ops[0].action = exitWritingLoop
				}
				ops = expandWritingBursts(ops)
				failure, index := replayWriting(source, protected, ops)
				if failure != "" {
					short := minimizeWritingFailure(source, protected, ops, index, failure)
					var steps []string
					for i, op := range short {
						steps = append(steps, fmt.Sprintf("  %d. %s (t=%s)", i+1, op, op.at.Sub(time.Unix(1, 0))))
					}
					t.Fatalf("sequence %d, seed %d: %s\nMinimized reproduction (%d steps):\n%s",
						sequence, seed, failure, len(short), strings.Join(steps, "\n"))
				}
			}
			t.Logf("%d random writing sequences passed", writingSequenceCount)
		})
	}
}

func TestStopMarkerRejectsWritingEdits(t *testing.T) {
	source := loadSample(t, "lab")
	editor := NewEditor(source)
	stops := map[Kind]int{}
	for _, block := range editor.Blocks {
		if _, ok := block.Cell(StopField); !ok || block.Line.IsTransfer() {
			continue
		}
		stops[block.Kind]++
		position := Position{Block: block.ID, Field: StopField}
		for _, action := range []func(){
			func() { editor.Handle(KeyInput{Key: Backspace}) },
			func() { editor.Handle(KeyInput{Key: Delete}) },
			func() { editor.Type("正文", time.Unix(1, 0)) },
			func() { editor.Paste("#.voice(something)\n@ja: 台詞") },
		} {
			editor.SetCursor(position, false)
			action()
			if editor.Text != source {
				t.Fatalf("editing stop marker at original offset %d changed the source", block.Line.Start)
			}
		}
	}
	if stops[Command] < 2 || stops[Section] == 0 {
		t.Fatalf("expected command and section stops, exercised %v", stops)
	}
}

func TestTerminalCommandSurvivesFiftyDeletesAndBackspaces(t *testing.T) {
	source := loadSample(t, "lab")
	protected := protectedFragments(source)
	if !strings.Contains(protected[len(protected)-1].raw, "#.stopBgm(") {
		t.Fatal("terminal command fixture changed")
	}
	for _, key := range []struct {
		name string
		key  Key
	}{
		{"Delete before terminal command", Delete},
		{"Backspace after terminal command", Backspace},
	} {
		t.Run(key.name, func(t *testing.T) {
			editor := NewEditor(source)
			var marker Block
			previousBody := Position{Block: -1}
			for _, block := range editor.Blocks {
				if block.Kind == Command && !block.Rule && strings.Contains(source[block.Line.Start:block.Line.End], "#.stopBgm(") {
					marker = block
					break
				}
				for _, field := range block.Fields {
					if field.Field == BodyField {
						previousBody = Position{Block: block.ID, Field: BodyField, Offset: field.End - field.Start}
					}
				}
			}
			if marker.Kind != Command || previousBody.Block < 0 {
				t.Fatal("terminal command or preceding body missing")
			}
			editor.SetCursor(previousBody, false)
			if key.key == Backspace {
				editor.SetCursor(Position{Block: marker.ID, Field: StopField}, false)
				editor.Handle(KeyInput{Key: Enter})
				editor.Handle(KeyInput{Key: Tab})
				editor.Type("后", time.Unix(1, 0))
				if strings.LastIndex(editor.Text, "后") <= strings.Index(editor.Text, "#.stopBgm(") {
					t.Fatal("expected new body text after the terminal command")
				}
				editor.Handle(KeyInput{Key: Home})
				editor.Handle(KeyInput{Key: Backspace})
				if editor.Cursor.Field != SpeakerField {
					t.Fatal("expected empty speaker field after the terminal command")
				}
			}
			for range 50 {
				editor.Handle(KeyInput{Key: key.key})
			}
			if err := changedFragment(protected, protectedFragments(editor.Text)); err != "" {
				t.Fatal(err)
			}
			for editor.Undo() {
			}
			if editor.Text != source {
				t.Fatal("undo did not restore the original sample bytes")
			}
		})
	}
}

func TestWritingCopyAndCutAcrossProtectedRows(t *testing.T) {
	const prefix = "// keep the header\r\n"
	const copied = "山  .voice(sound)\t\r\n  @ja: 山\r\n  .wait(1)\r\n#.wait(2)\r\n光: 海"
	const original = prefix + ":  " + copied + "边\r\n"
	const cutSource = prefix + ":    .voice(sound)\t\r\n  @ja: 山\r\n  .wait(1)\r\n#.wait(2)\r\n: 边\r\n"

	editor := NewEditor(original)
	var bodies []Block
	for _, block := range editor.Blocks {
		if _, ok := block.Cell(BodyField); ok {
			bodies = append(bodies, block)
		}
	}
	if len(bodies) != 2 {
		t.Fatalf("want two beats, got %d", len(bodies))
	}
	editor.SetCursor(Position{Block: bodies[0].ID, Field: BodyField}, false)
	editor.SetCursor(Position{Block: bodies[1].ID, Field: BodyField, Offset: len("海")}, true)
	if text := editor.Copy(); text != copied || editor.Text != original {
		t.Fatalf("copy returned %q with source %q; want %q and unchanged source", text, editor.Text, copied)
	}
	if text := editor.Cut(); text != copied || editor.Text != cutSource {
		t.Fatalf("cut returned %q with source %q; want %q with source %q", text, editor.Text, copied, cutSource)
	}
	if !editor.Undo() || editor.Text != original || editor.Undo() {
		t.Fatal("one undo must restore the exact original bytes")
	}
}

func TestWritingProtectsNewRawPaste(t *testing.T) {
	const source = ": 旧\r\n#.wait(1)\r\n: 尾"
	const pasted = "#.bg(stage)\r\n: 新 .voice(take)\r\n  @ja: 新\r\n  .wait(2)"
	editor := NewEditor(source)
	for _, block := range editor.Blocks {
		if cell, ok := block.Cell(BodyField); ok {
			editor.SetCursor(Position{Block: block.ID, Field: BodyField, Offset: cell.End - cell.Start}, false)
			break
		}
	}
	editor.Paste(pasted)
	withPaste := editor.Text
	if !strings.Contains(withPaste, pasted) {
		t.Fatalf("paste changed the clipboard bytes: %q", withPaste)
	}
	protected := protectedFragments(withPaste)
	for _, raw := range []string{"#.bg(stage)", ".voice(take)", "  @ja: 新", "  .wait(2)", "#.wait(1)"} {
		if !slices.ContainsFunc(protected, func(part protectedFragment) bool { return part.raw == raw }) {
			t.Fatalf("missing protected fragment %q in %q", raw, withPaste)
		}
	}
	editor.SelectAll()
	confirmWritingDeletion(t, editor, Delete, 0, len(editor.Script.Lines))
	wantText(t, editor, "")
	for editor.Undo() {
	}
	if editor.Text != source {
		t.Fatalf("undo did not restore %q; got %q", source, editor.Text)
	}
}

func TestWritingSelectionCannotSplitQuotedOptionEscape(t *testing.T) {
	const source = "#choice\n  * [@zh: \"请\\\\他\"]\n    [@ja: \"別の言語\"]\n    : 分支\n    -> break\n"
	editor := NewEditor(source)
	var option, body Position
	for _, block := range editor.Blocks {
		if _, ok := block.Cell(OptionField); ok {
			option = Position{Block: block.ID, Field: OptionField, Offset: len("请") + 1}
		}
		if cell, ok := block.Cell(BodyField); ok {
			body = Position{Block: block.ID, Field: BodyField, Offset: cell.End - cell.Start}
		}
	}
	if option.Block == 0 || body.Block == 0 {
		t.Fatal("option or branch body missing")
	}
	editor.SetCursor(option, false)
	editor.SetCursor(body, true)
	confirmWritingDeletion(t, editor, Delete, 3, 4)
	wantText(t, editor, strings.Replace(source, "    : 分支\n", "", 1))
}

// mergedBeats checks beats that Backspace or Delete merged into an earlier
// beat. Their translations join the earlier beat's translations language by
// language, and their tags follow its tags. It returns the lines to leave out
// of the protected-fragment comparison before and after the edit.
func mergedBeats(previous string, before []Line, beforeIDs []int, editor *Editor) (oldExcluded, newExcluded []int, failure string) {
	beatOf := func(lines []Line, i int) int {
		owner := lines[i].Owner
		if owner >= 0 && lines[owner].Kind == Translation {
			owner = lines[owner].Owner
		}
		return owner
	}
	translations := func(text string, lines []Line, beat int) ([]string, map[string]string, []int) {
		var order []string
		bodies := map[string]string{}
		var indexes []int
		for i, line := range lines {
			if line.Kind == Translation && beatOf(lines, i) == beat {
				indexes = append(indexes, i)
				if _, seen := bodies[line.Language]; !seen {
					order = append(order, line.Language)
					bodies[line.Language] = text[line.BodyStart:line.BodyEnd]
				}
			}
		}
		return order, bodies, indexes
	}
	tags := func(text string, line Line) string {
		if len(line.Tags) == 0 {
			return ""
		}
		return text[line.Tags[0].Start:line.Tags[len(line.Tags)-1].End]
	}
	root := map[int]int{}
	var roots []int
	merged := map[int][]int{}
	for i, line := range before {
		if !line.IsBeat() || editor.SourceLineIndex(beforeIDs[i]) >= 0 {
			continue
		}
		j := i - 1
		for j >= 0 && (before[j].Kind == Blank || before[j].Kind == Translation || before[j].Kind == Attachment || before[j].Kind == RawContinuation) {
			j--
		}
		if j < 0 || !before[j].IsBeat() {
			return nil, nil, ""
		}
		if r, removed := root[j]; removed {
			j = r
		} else if editor.SourceLineIndex(beforeIDs[j]) < 0 {
			return nil, nil, ""
		}
		root[i] = j
		if _, seen := merged[j]; !seen {
			roots = append(roots, j)
		}
		merged[j] = append(merged[j], i)
	}
	for _, left := range roots {
		after := editor.SourceLineIndex(beforeIDs[left])
		order, want, owned := translations(previous, before, left)
		wantTags := tags(previous, before[left])
		oldExcluded = append(append(oldExcluded, left), owned...)
		for _, right := range merged[left] {
			rightOrder, bodies, rightOwned := translations(previous, before, right)
			oldExcluded = append(append(oldExcluded, right), rightOwned...)
			for _, language := range rightOrder {
				if body, ok := want[language]; ok {
					want[language] = body + joinSpace(body, bodies[language]) + bodies[language]
				} else {
					order = append(order, language)
					want[language] = bodies[language]
				}
			}
			if t := tags(previous, before[right]); t != "" {
				if wantTags != "" {
					wantTags += " "
				}
				wantTags += t
			}
		}
		gotOrder, got, newOwned := translations(editor.Text, editor.Script.Lines, after)
		newExcluded = append(append(newExcluded, after), newOwned...)
		if !slices.Equal(order, gotOrder) || !maps.Equal(want, got) {
			return nil, nil, fmt.Sprintf("merge did not join translations: want %q %v, got %q %v", order, want, gotOrder, got)
		}
		if gotTags := tags(editor.Text, editor.Script.Lines[after]); gotTags != wantTags {
			return nil, nil, fmt.Sprintf("merge did not move tags: want %q, got %q", wantTags, gotTags)
		}
	}
	return oldExcluded, newExcluded, ""
}
