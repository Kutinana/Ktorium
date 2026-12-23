package ktory

import (
	"unicode"
	"unicode/utf8"

	"ktorium/internal/locale"
)

type Mode uint8

const (
	Writing Mode = iota
	Performance
	TranslationMode
	ScriptMode
)

type Field uint8

const (
	SpeakerField Field = iota + 1
	BodyField
	TagField
	RawField
	OptionField
	StopField
	TranslationField
	FlowNameField
)

// Position indexes a projected field. Offset is measured in source bytes.
// Block IDs survive edits to the block and insertions above it.
type Position struct {
	Block  int
	Field  Field
	Offset int
}

type Cell struct {
	Field      Field
	Start, End int
	Text       string
	Editable   bool
}

type Block struct {
	ID               int
	Kind             Kind
	Line             Line
	LineIndex        int
	Depth            int
	Rule             bool
	Choice           ChoiceMarker
	ChoiceID         int
	ChoiceLoop       bool
	ChoiceLoopLimit  int
	RepeatOption     bool
	Draft            bool
	OptionLine       int
	Fields           []Cell
	Original         string
	SourceLocale     string
	SpeakerName      string
	SpeakerLocale    string
	Multiline        bool
	SourceFallback   bool
	TargetIsOriginal bool
	Untranslated     bool
	Flow             FlowKind
}

type ChoiceMarker uint8

const (
	ChoiceStart ChoiceMarker = iota + 1
	ChoiceGap
	ChoiceEnd
)

func (b Block) Cell(field Field) (Cell, bool) {
	for _, cell := range b.Fields {
		if cell.Field == field {
			return cell, true
		}
	}
	return Cell{}, false
}

type choiceGroup struct {
	start, end, depth int
	options           []int
	loop              bool
	loopLimit         int
}

type choiceOption struct {
	group, textLine        int
	startInLine, endInLine int    // Label byte range relative to textLine.
	language               string // Language of the projected label. Empty for an untagged original with no baseline.
	afterText, end         int
}

func (option choiceOption) textRange(lines []Line) (start, end int) {
	base := lines[option.textLine].Start
	return base + option.startInLine, base + option.endInLine
}

func (option choiceOption) usesMarkerBody(marker int, line Line) bool {
	return option.textLine == marker && !line.Multiline &&
		option.startInLine == line.BodyStart-line.Start && option.endInLine == line.BodyEnd-line.Start
}

type structure struct {
	groups          []choiceGroup
	options         map[int]choiceOption
	depth           []int
	groupAt         []int
	optionAt        []int
	lastOwned       []int
	protected       []bool
	sectionEnd      map[int]int // Exclusive index after the last source line owned by a section.
	optionWordDelta int         // Replace raw option bodies in Script.WordCount with their original labels.
}

func isChoice(source string, line Line) bool {
	return line.Kind == Command && len(line.Tags) > 0 && line.Tags[0].Name == "choice" && source[line.BodyStart] != '.'
}

func buildStructure(source string, sc Script) structure {
	lines := sc.Lines
	s := structure{
		options: make(map[int]choiceOption), depth: make([]int, len(lines)),
		groupAt: make([]int, len(lines)), optionAt: make([]int, len(lines)),
		lastOwned: make([]int, len(lines)), protected: make([]bool, len(lines)),
		sectionEnd: make(map[int]int),
	}
	var stack []int
	for i, line := range lines {
		if line.SectionStart >= 0 {
			s.sectionEnd[line.SectionStart] = i + 1
		}
		if !skippedSectionLine(line, source[line.ContentStart:line.End]) {
			for len(stack) > 0 {
				g := &s.groups[stack[len(stack)-1]]
				if len(g.options) == 0 {
					if line.Kind == Option && line.Indent >= lines[g.start].Indent {
						break
					}
				} else {
					indent := lines[g.options[len(g.options)-1]].Indent
					if line.Indent > indent || line.Kind == Option && line.Indent == indent ||
						line.Kind == OptionTranslation && line.Indent == indent {
						break
					}
				}
				g.end = i
				stack = stack[:len(stack)-1]
			}
		}

		s.groupAt[i], s.optionAt[i], s.lastOwned[i] = -1, -1, i
		if len(stack) > 0 {
			group := stack[len(stack)-1]
			g := &s.groups[group]
			s.groupAt[i], s.depth[i] = group, g.depth
			if line.Kind == Option && (len(g.options) == 0 || line.Indent == lines[g.options[0]].Indent) {
				g.options = append(g.options, i)
			}
			if len(g.options) > 0 {
				s.optionAt[i] = g.options[len(g.options)-1]
			}
		}
		if isChoice(source, line) {
			group := len(s.groups)
			stack = append(stack, group)
			loop, limit := choiceLoop(source, line)
			s.groups = append(s.groups, choiceGroup{start: i, end: len(lines), depth: len(stack), loop: loop, loopLimit: limit})
		}

		if line.Kind == Attachment || line.Kind == Translation || line.Kind == RawContinuation {
			owner := line.Owner
			if owner >= 0 && lines[owner].Kind == Translation {
				owner = lines[owner].Owner
			}
			if owner >= 0 && lines[owner].IsBeat() {
				s.protected[owner] = true
				last := s.lastOwned[owner]
				adjacent := true
				for j := last + 1; j < i; j++ {
					if lines[j].Kind != Blank {
						adjacent = false
						break
					}
				}
				if adjacent {
					s.lastOwned[owner] = i
				}
			}
		}
		if len(line.Tags) > 0 && line.IsBeat() {
			s.protected[i] = true
		}
	}
	for gi, g := range s.groups {
		for oi, lineIndex := range g.options {
			end := g.end
			if oi+1 < len(g.options) {
				end = g.options[oi+1]
			}
			s.options[lineIndex] = optionFields(source, sc, lineIndex, end, gi, nil)
		}
	}
	// Unfinished source can contain option rows without their group opener.
	// Resolve their original labels the same way as grouped options.
	for i, line := range lines {
		if line.Kind != Option {
			continue
		}
		if _, exists := s.options[i]; !exists {
			s.options[i] = optionFields(source, sc, i, len(lines), -1, nil)
		}
	}
	view := Editor{Text: source, Script: sc, structure: s}
	for marker, option := range s.options {
		line := lines[marker]
		if !option.usesMarkerBody(marker, line) {
			s.optionWordDelta += view.originalOptionWords(marker) - storyRunes(source[line.BodyStart:line.BodyEnd])
		}
	}
	return s
}

func optionFields(source string, sc Script, index, end, group int, editing *string) choiceOption {
	line := sc.Lines[index]
	option := choiceOption{group: group, textLine: -1, afterText: index, end: end, language: line.OriginalLocale}
	// Prefer the declared original, then an untagged label. A script without
	// either can still edit its first nonempty localized label in place.
	best := -1
	consider := func(i, start, stop int, language string) {
		rank := 0
		switch {
		case language == "":
			language = line.OriginalLocale
			rank = 2
		case locale.Equal(language, line.OriginalLocale):
			rank = 3
		case line.OriginalLocale != "":
			return
		default:
			rank = 1
		}
		if start == stop {
			rank = 0
			if editing != nil && locale.Equal(language, *editing) {
				rank = 4
			}
		}
		if rank > best {
			best = rank
			option.language, option.textLine = language, i
			option.startInLine, option.endInLine = start-sc.Lines[i].Start, stop-sc.Lines[i].Start
		}
	}
	labels, _ := inlineOptionLabels(source, line)
	if len(labels) == 0 && line.BodyStart != line.BodyEnd {
		consider(index, line.BodyStart, line.BodyEnd, line.Language)
	}
	for _, label := range labels {
		consider(index, label.start, label.end, label.language)
	}
	for i := index + 1; i < end; i++ {
		line := sc.Lines[i]
		if skippedSectionLine(line, source[line.ContentStart:line.End]) {
			continue
		}
		if line.Kind != OptionTranslation || line.Owner != index {
			break
		}
		option.afterText = i
		consider(i, line.BodyStart, line.BodyEnd, line.Language)
	}
	if len(labels) == 0 && option.textLine < 0 && option.afterText == index {
		consider(index, line.BodyStart, line.BodyEnd, line.Language)
	}
	return option
}

func (e *Editor) bodyBounds(index int) (start, end int) {
	line := e.Script.Lines[index]
	start, end = line.BodyStart, line.BodyEnd
	if line.shorthandNarration() {
		return start, end
	}
	colon := line.ContentStart + len(line.Speaker)
	_, width := utf8.DecodeRuneInString(e.beatSlice(index, colon, line.End))
	colonEnd := colon + width
	if n, ok := e.separators[e.ids[index]]; ok {
		start = min(colonEnd+n, end)
		if end == colonEnd && len(line.Tags) > 0 {
			start = min(colonEnd+n, line.Tags[0].Start)
			end = start
		}
	} else if end == colonEnd && len(line.Tags) > 0 {
		// In an inherited tags-only line a single space is the tag separator.
		// If there are multiple spaces, keep the first with the colon.
		beginTags := line.Tags[0].Start
		_, size := utf8.DecodeRuneInString(e.beatSlice(index, colonEnd, beginTags))
		if size < beginTags-colonEnd {
			start, end = colonEnd+size, colonEnd+size
		}
	}
	return start, end
}

func (e *Editor) cell(field Field, start, end int) Cell {
	return Cell{Field: field, Start: start, End: end, Text: e.Text[start:end], Editable: true}
}

func (e *Editor) beatCell(lineIndex int, field Field, start, end int) Cell {
	return Cell{Field: field, Start: start, End: end, Text: e.beatSlice(lineIndex, start, end), Editable: true}
}

func (e *Editor) projectBeatFields(block *Block) {
	line := block.Line
	speaker := e.beatCell(block.LineIndex, SpeakerField, line.ContentStart, line.ContentStart+len(line.Speaker))
	block.SpeakerLocale = ""
	if e.projectedSpeaker != block.ID {
		speaker.Text, block.SpeakerLocale = e.SpeakerDisplayNameFor(line.Speaker, line.OriginalLocale)
	}
	start, end := e.bodyBounds(block.LineIndex)
	held := e.Mode == Performance && e.stageTagEdit.block == block.ID
	if held {
		end = min(end, max(start, line.Start+e.stageTagEdit.start))
	}
	fields := []Cell{speaker, e.beatCell(block.LineIndex, BodyField, start, end)}
	if e.Mode == Performance && (held || len(line.Tags) > 0) {
		fields = append(fields, e.beatCell(block.LineIndex, TagField, end, line.End))
	}
	block.Fields = fields
}

// OriginalOption returns the label's source range, including when it lives on
// a separate line or follows another language's label on the same line.
func (e *Editor) OriginalOption(block Block) (text string, start, end int) {
	e.materialize()
	option, ok := e.structure.options[block.LineIndex]
	if !ok || option.textLine < 0 {
		return "", block.Line.BodyStart, block.Line.BodyEnd
	}
	start, end = option.textRange(e.Script.Lines)
	return e.Text[start:end], start, end
}

// An inline marker may have a different first label from the visible one.
// Use the actual field's syntax when escaping quotes or matching delimiters.
func (e *Editor) optionFieldLanguage(block Block, cell Cell) string {
	line := e.Script.Lines[block.OptionLine]
	if line.Kind == Option && line.BodyStart != cell.Start {
		labels, _ := inlineOptionLabels(e.Text, line)
		for _, label := range labels {
			if label.start == cell.Start {
				return label.language
			}
		}
	}
	return line.Language
}

// SourceChoice describes an option independently of the current editor view.
// Parent is the source line of the enclosing option, or -1 at the top level.
// Loop is the group's opening line plus one, or zero for ordinary options.
type SourceChoice struct {
	Line, Parent, Depth, Loop int
	Text                      string
	Repeat                    bool
}

// SourceChoices returns choices in source order and the innermost option
// owning each source line (-1 outside a choice branch).
func (e *Editor) SourceChoices() ([]SourceChoice, []int) {
	e.materialize()
	var choices []SourceChoice
	owners := make([]int, len(e.Script.Lines))
	for i, line := range e.Script.Lines {
		owners[i] = e.structure.optionAt[i]
		if line.Kind != Option {
			continue
		}
		owners[i] = i
		option := e.structure.options[i]
		choice := SourceChoice{Line: i, Parent: -1, Depth: 1, Repeat: e.Text[line.ContentStart] == '+'}
		if option.group >= 0 {
			group := e.structure.groups[option.group]
			choice.Depth, choice.Parent = group.depth, e.structure.optionAt[group.start]
			if group.loop {
				choice.Loop = group.start + 1
			}
		}
		if option.textLine >= 0 {
			start, end := option.textRange(e.Script.Lines)
			choice.Text = e.Text[start:end]
		} else {
			choice.Text = e.Text[line.BodyStart:line.BodyEnd]
		}
		choices = append(choices, choice)
	}
	return choices, owners
}

// ProjectionRevision changes when the editor updates its projected blocks.
func (e *Editor) ProjectionRevision() uint64 { return e.projectionRevision }

// SingleBlockChangeSince returns the block whose display fields changed after
// revision, or zero if the intervening projection requires reconciliation.
func (e *Editor) SingleBlockChangeSince(revision uint64) int {
	if e.projectionRevision == revision+1 {
		return e.localProjectionBlock
	}
	return 0
}

func (e *Editor) speakerProjectionBlock() int {
	if (e.Mode == Writing || e.Mode == Performance) && e.SpeakerTyping && e.Cursor.Field == SpeakerField {
		return e.Cursor.Block
	}
	return 0
}

func (e *Editor) project() {
	e.materialize()
	var editingOption Block
	if e.Mode == Writing && e.Cursor.Field == OptionField {
		editingOption, _ = e.CursorBlock()
	}
	e.projectionRevision++
	e.localProjectionBlock = 0
	e.projectedSpeaker = e.speakerProjectionBlock()
	e.Blocks = e.Blocks[:0]
	e.slots = e.slots[:0]
	clear(e.blockIndex)
	appendBlock := func(block Block) {
		e.blockIndex[block.ID] = len(e.Blocks)
		e.Blocks = append(e.Blocks, block)
		for _, cell := range block.Fields {
			e.slots = append(e.slots, Position{Block: block.ID, Field: cell.Field})
		}
	}
	if e.Mode == ScriptMode {
		for i, line := range e.Script.Lines {
			appendBlock(Block{ID: e.ids[i], Kind: line.Kind, Line: line, LineIndex: i, OptionLine: -1,
				Depth: e.structure.depth[i], Fields: []Cell{e.cell(RawField, line.Start, line.End)}})
		}
		return
	}
	var translation *translationProjection
	if e.Mode == TranslationMode {
		translation = e.newTranslationProjection(appendBlock)
	}
	addDraft := func() {
		d := e.draft
		originalLocale := e.Script.Language
		if d.sectionStart >= 0 {
			originalLocale = e.Script.Lines[d.sectionStart].OriginalLocale
		}
		block := Block{ID: d.id, Kind: Narration, LineIndex: d.atLine, Depth: d.depth, Draft: true,
			OptionLine: -1, Line: Line{Section: d.section, SectionStart: d.sectionStart, Indent: d.columns, Owner: -1, OriginalLocale: originalLocale},
			Fields: []Cell{
				{Field: SpeakerField, Start: d.at, End: d.at, Editable: true},
				{Field: BodyField, Start: d.at, End: d.at, Editable: true},
			}}
		if e.choiceInput() {
			e.projectChoiceInput(block, appendBlock)
		} else {
			appendBlock(e.flowDraftBlock(block))
		}
	}
	addBoundaries := func(lineIndex int) {
		draftHere := e.draft != nil && e.draft.atLine == lineIndex
		for gi := len(e.structure.groups) - 1; gi >= 0; gi-- {
			g := e.structure.groups[gi]
			if g.end == lineIndex {
				if draftHere && e.draft.depth >= g.depth {
					addDraft()
					draftHere = false
				}
				id := e.ids[g.start]
				appendBlock(Block{ID: -id*2 - 1, LineIndex: lineIndex, Depth: g.depth, Rule: true, Choice: ChoiceEnd, ChoiceID: id})
			}
		}
		if draftHere {
			addDraft()
		}
	}
	for i, line := range e.Script.Lines {
		if e.Mode != Performance {
			addBoundaries(i)
		} else if e.draft != nil && e.draft.atLine == i {
			addDraft()
		}
		block := Block{ID: e.ids[i], Kind: line.Kind, Line: line, LineIndex: i, Depth: e.structure.depth[i], OptionLine: -1}
		if flowBlock, editing := e.flowExistingBlock(block); editing {
			appendBlock(flowBlock)
			continue
		}
		switch {
		case line.IsBeat():
			if translation != nil {
				translation.beat(&block)
				break
			}
			e.projectBeatFields(&block)
		case e.Mode == Performance:
			block.Depth = 0
			block.Fields = []Cell{e.cell(RawField, line.Start, line.End)}
			if line.Kind == Option {
				option := e.structure.options[i]
				block.OptionLine, block.SourceLocale = option.textLine, option.language
			}
		case isChoice(e.Text, line):
			for _, g := range e.structure.groups {
				if g.start == i {
					appendBlock(Block{ID: -block.ID * 2, Kind: Command, Line: line, LineIndex: i, Depth: g.depth,
						Rule: true, Choice: ChoiceStart, ChoiceID: block.ID, ChoiceLoop: g.loop, ChoiceLoopLimit: g.loopLimit})
					break
				}
			}
			continue
		case line.Kind == Option:
			option := e.structure.options[i]
			// Deleting the last character must not move the field under the
			// caret to the next (otherwise hidden) translation.
			if editingOption.ID == block.ID && editingOption.Line.OriginalLocale == "" && line.OriginalLocale == "" && option.language != editingOption.SourceLocale {
				option = optionFields(e.Text, e.Script, i, option.end, option.group, &editingOption.SourceLocale)
			}
			block.RepeatOption = e.Text[line.ContentStart] == '+'
			if option.group >= 0 {
				g := e.structure.groups[option.group]
				if len(g.options) > 0 && i != g.options[0] {
					appendBlock(Block{ID: -block.ID * 2, Kind: Command, Line: line, LineIndex: i, Depth: g.depth,
						Rule: true, Choice: ChoiceGap})
				}
			}
			block.OptionLine, block.SourceLocale = option.textLine, option.language
			if translation != nil {
				translation.option(&block, option)
			} else if option.textLine >= 0 {
				start, end := option.textRange(e.Script.Lines)
				block.Fields = []Cell{e.cell(OptionField, start, end)}
			} else {
				block.Fields = []Cell{{Field: StopField, Start: line.Start, End: line.End}}
			}
		case line.Kind == Command, line.IsTransfer(), line.Kind == Section:
			block.Fields = []Cell{{Field: StopField, Start: line.Start, End: line.End}}
		default:
			continue
		}
		appendBlock(block)
	}
	if e.Mode != Performance {
		addBoundaries(len(e.Script.Lines))
	} else if e.draft != nil && e.draft.atLine == len(e.Script.Lines) {
		addDraft()
	}
}

// ChoiceGroupRange returns the source range [start, end) of an option's group.
// Both indexes are zero if the line is not an option in a group.
func (e *Editor) ChoiceGroupRange(optionLine int) (start, end int) {
	if option, ok := e.structure.options[optionLine]; ok && option.group >= 0 {
		group := e.structure.groups[option.group]
		return group.start, group.end
	}
	return 0, 0
}

// PaperBlocks adds the performance view's choice padding without adding
// positions to the editable source projection.
func (e *Editor) PaperBlocks() []Block {
	e.materialize()
	if e.Mode != Performance || len(e.structure.groups) == 0 {
		return e.Blocks
	}
	starts := make(map[int]Block)
	ends := make(map[int][]Block)
	for i := len(e.structure.groups) - 1; i >= 0; i-- {
		group := e.structure.groups[i]
		if len(group.options) == 0 {
			continue
		}
		end := group.end
		for e.Script.Lines[end-1].Kind == Blank {
			end--
		}
		if d := e.draft; d != nil && d.depth >= group.depth && d.atLine <= group.end && d.atLine > end {
			end = d.atLine
		}
		anchor := e.Script.Lines[group.options[0]]
		id := e.ids[group.start]
		starts[group.start+1] = Block{ID: -id * 2, Line: anchor, Rule: true, Choice: ChoiceStart, ChoiceID: id, ChoiceLoop: group.loop}
		ends[end] = append(ends[end], Block{ID: -id*2 - 1, Line: anchor, Depth: group.depth, Rule: true, Choice: ChoiceEnd, ChoiceID: id})
	}
	blocks := make([]Block, 0, len(e.Blocks)+2*len(starts))
	for _, block := range e.Blocks {
		boundaries := ends[block.LineIndex]
		if block.Draft {
			for len(boundaries) > 0 && boundaries[0].Depth > block.Depth {
				blocks = append(blocks, boundaries[0])
				boundaries = boundaries[1:]
			}
			ends[block.LineIndex] = boundaries
		} else {
			blocks = append(blocks, boundaries...)
			delete(ends, block.LineIndex)
		}
		if boundary, ok := starts[block.LineIndex]; ok {
			blocks = append(blocks, boundary)
			delete(starts, block.LineIndex)
		}
		blocks = append(blocks, block)
	}
	return append(blocks, ends[len(e.Script.Lines)]...)
}

// WordCount counts only visible story text and the default-language options.
func (e *Editor) WordCount() int {
	return e.Script.WordCount + e.structure.optionWordDelta
}

func storyRunes(value string) int {
	count := 0
	for _, r := range value {
		if !unicode.IsSpace(r) {
			count++
		}
	}
	return count
}
