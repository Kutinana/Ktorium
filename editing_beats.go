package ktory

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type draftBeat struct {
	id, at, atLine, depth, option, columns, sectionStart int
	prefix, suffix, indent, separator, section           string
	shorthand                                            bool
}

func (e *Editor) lineIndent(index int) string {
	line := e.Script.Lines[index]
	return strings.TrimPrefix(e.Text[line.Start:line.ContentStart], "\ufeff")
}

func (e *Editor) eol(index int) string {
	lines := e.Script.Lines
	for distance := 0; distance < len(lines); distance++ {
		for _, i := range []int{index - distance, index + distance} {
			if i >= 0 && i < len(lines) && lines[i].Next > lines[i].End {
				return e.Text[lines[i].End:lines[i].Next]
			}
		}
	}
	return "\n"
}

func (e *Editor) blankSpacing(index int) bool {
	before := index - 1
	after := e.structure.lastOwned[index] + 1
	lines := e.Script.Lines
	return before > 0 && lines[before].Kind == Blank ||
		after < len(lines)-1 && lines[after].Kind == Blank
}

func (e *Editor) makeDraft(atLine int, indent string, depth, option int, initialField Field) *draftBeat {
	e.materialize()
	lines := e.Script.Lines
	eol := e.eol(atLine - 1)
	var id int
	if e.draft != nil {
		id = e.draft.id
	} else {
		id = e.allocateID()
	}
	d := &draftBeat{id: id, atLine: atLine, depth: depth, option: option, indent: indent,
		separator: e.defaultSeparator(), columns: indentColumns(indent), sectionStart: -1}
	for i := atLine - 1; i >= 0; i-- {
		line := lines[i]
		if skippedSectionLine(line, e.Text[line.ContentStart:line.End]) {
			continue
		}
		if start := line.SectionStart; start >= 0 && d.columns > lines[start].Indent {
			d.sectionStart = start
			d.section = lines[start].Section
		}
		break
	}
	if atLine < len(lines) {
		d.at = lines[atLine].Start
		if d.at == 0 && strings.HasPrefix(e.Text, "\ufeff") {
			d.at = len("\ufeff")
		}
		d.suffix = eol
	} else {
		d.at = len(e.Text)
		if d.at > 0 && !strings.HasSuffix(e.Text, "\n") && !strings.HasSuffix(e.Text, "\r") &&
			e.Text != "\ufeff" {
			d.prefix = eol
		}
	}
	e.draft = d
	e.project()
	e.place(Position{Block: d.id, Field: initialField}, false)
	return d
}

func (e *Editor) commitDraft(speaker, body string, discrete bool, at time.Time) {
	d := e.draft
	if d == nil {
		return
	}
	e.record(0, at, !discrete)
	field := e.Cursor.Field
	offset := len(speaker)
	if field == BodyField {
		offset = len(body)
	}
	e.materializeDraft(speaker, body, field, offset)
}

func (e *Editor) materializeDraft(speaker, body string, field Field, offset int) {
	d := e.draft
	e.draft = nil
	separator := d.separator
	if d.shorthand && speaker == "" && body == strings.TrimLeft(body, " \t") {
		separator = shorthandSeparator(body)
	}
	if separator != "" {
		_, width := utf8.DecodeRuneInString(separator)
		e.separators[d.id] = len(separator) - width
	}
	e.apply(e.draftSourceEdit(d, speaker+separator+body))
	e.place(Position{Block: d.id, Field: field, Offset: offset}, false)
}

func (e *Editor) draftSourceEdit(d *draftBeat, content string) sourceEdit {
	start := d.at + len(d.prefix)
	if d.at == len("\ufeff") && strings.HasPrefix(e.Text, "\ufeff") {
		start -= len("\ufeff")
	}
	return sourceEdit{start: d.at, end: d.at, text: d.prefix + d.indent + content + d.suffix,
		beforeLine: true, newID: d.id, newStart: start}
}

func (e *Editor) draftForBeat(block Block, before bool, initialField Field) {
	index := block.LineIndex
	at := e.structure.lastOwned[index] + 1
	if before {
		at = index
	}
	d := e.makeDraft(at, e.lineIndent(index), block.Depth, e.structure.optionAt[index], initialField)
	d.shorthand = block.Line.shorthandNarration()
	if !e.blankSpacing(index) {
		return
	}
	lines := e.Script.Lines
	eol := e.eol(at - 1)
	if before || at < len(lines) && lines[at].IsBeat() {
		d.suffix += eol
	}
	if !before {
		d.prefix += eol
	}
}

func (e *Editor) splitBeat(block Block, keepSpeaker bool) {
	body, _ := block.Cell(BodyField)
	speaker := block.Line.Speaker
	field := SpeakerField
	if keepSpeaker || speaker == "" {
		field = BodyField
	}
	if !keepSpeaker {
		speaker = ""
	}
	pos := body.Start + e.Cursor.Offset
	if pos == body.Start || pos == body.End {
		if speaker != "" {
			e.record(0, time.Time{}, false)
		}
		e.draftForBeat(block, pos < body.End, field)
		if speaker != "" {
			e.materializeDraft(speaker, "", field, 0)
		}
		return
	}
	suffix := e.Text[pos:body.End]
	edit := sourceEdit{start: pos, end: body.End}
	if block.Line.shorthandNarration() {
		var valid bool
		edit, valid = e.bodyEdit(block, edit.start, edit.end, "")
		if !valid {
			return
		}
	}
	e.record(0, time.Time{}, false)
	e.keepSeparator(block)
	e.apply(edit)
	block, _ = e.block(block.ID)
	e.draftForBeat(block, false, field)
	e.materializeDraft(speaker, suffix, field, 0)
}

// GhostSpeaker returns the previous beat's source speaker ID in the
// current section and branch, when the cursor is in an idle empty speaker field.
func (e *Editor) GhostSpeaker() string {
	if !e.Mode.editsBeats() || e.Cursor.Field != SpeakerField || e.SpeakerTyping || e.Candidate >= 0 {
		return ""
	}
	block, ok := e.CursorBlock()
	if !ok || !block.Draft && !block.Line.IsBeat() {
		return ""
	}
	if cell, ok := block.Cell(SpeakerField); !ok || cell.Start != cell.End {
		return ""
	}
	option := -1
	if block.Draft {
		option = e.draft.option
	} else {
		option = e.structure.optionAt[block.LineIndex]
	}
	for i := block.LineIndex - 1; i >= 0; i-- {
		line := e.Script.Lines[i]
		// These lines have no section ownership or structural indentation.
		if skippedSectionLine(line, e.Text[line.ContentStart:line.End]) {
			continue
		}
		if line.Kind == Section || line.SectionStart != block.Line.SectionStart ||
			line.Kind == Option || line.Indent < block.Line.Indent {
			break
		}
		if line.IsBeat() {
			if e.structure.optionAt[i] == option {
				return line.Speaker
			}
			break
		}
	}
	return ""
}

func (e *Editor) acceptGhostSpeaker() bool {
	speaker := e.GhostSpeaker()
	if speaker == "" {
		return false
	}
	e.finishSpeaker(speaker, false)
	e.SetCursor(Position{Block: e.Cursor.Block, Field: BodyField}, false)
	return true
}

func (e *Editor) optionIndent(option choiceOption) string {
	lineIndex := e.structure.groups[option.group].options[0]
	for _, index := range e.structure.groups[option.group].options {
		if e.structure.options[index].afterText == option.afterText {
			lineIndex = index
			break
		}
	}
	indent := e.lineIndent(lineIndex)
	for i := option.afterText + 1; i < option.end; i++ {
		if e.Script.Lines[i].Kind == Blank {
			continue
		}
		if e.Script.Lines[i].Indent > e.Script.Lines[lineIndex].Indent {
			return e.lineIndent(i)
		}
		break
	}
	parentIndent := e.lineIndent(e.structure.groups[option.group].start)
	if step, ok := strings.CutPrefix(indent, parentIndent); ok && step != "" {
		return indent + step
	}
	return indent + "  "
}

func (e *Editor) atBranchEnd(d *draftBeat) bool {
	if _, exists := e.structure.options[d.option]; !exists {
		return false
	}
	for i, end := d.atLine, e.optionBranchEnd(d.option); i < end; i++ {
		if e.Script.Lines[i].Kind != Blank {
			return false
		}
	}
	return true
}

func (e *Editor) emptyChoiceBranch(d *draftBeat) bool {
	option, exists := e.structure.options[d.option]
	if !exists || option.group < 0 {
		return false
	}
	for i := option.afterText + 1; i < option.end; i++ {
		if e.Script.Lines[i].Kind != Blank {
			return false
		}
	}
	return true
}

func (e *Editor) exitChoice() {
	option := e.structure.options[e.draft.option]
	group := e.structure.groups[option.group]
	e.makeDraft(group.end, e.lineIndent(group.start), group.depth-1, e.structure.optionAt[group.start], SpeakerField)
}

func (e *Editor) exitDraftScope() bool {
	d := e.draft
	if e.atBranchEnd(d) && e.structure.options[d.option].group >= 0 {
		e.exitChoice()
	} else if d.option < 0 && d.sectionStart >= 0 && d.atLine >= e.structure.sectionEnd[d.sectionStart] {
		e.makeDraft(e.structure.sectionEnd[d.sectionStart], e.lineIndent(d.sectionStart), 0, -1, SpeakerField)
	} else {
		return false
	}
	e.closeCandidates()
	return true
}

func (e *Editor) draftAfterStop(block Block, before bool) {
	site := e.stopDraftSite(block, before)
	e.makeDraft(site.atLine, site.indent, site.depth, site.option, SpeakerField)
}

func (e *Editor) stopDraftSite(block Block, before bool) draftBeat {
	index := block.LineIndex
	at := index + 1
	if before {
		at = index
	}
	indent := e.lineIndent(index)
	if block.Kind == Section {
		indent = e.sectionBodyIndent(index)
		at = e.sectionDraftLine(index)
	}
	return draftBeat{atLine: at, indent: indent, depth: block.Depth, option: e.structure.optionAt[index]}
}

// Insert editable content after the entire section language preamble.
func (e *Editor) sectionDraftLine(index int) int {
	at := index + 1
	for i := at; i < e.structure.sectionEnd[index]; i++ {
		line := e.Script.Lines[i]
		if line.Kind == LanguageDeclaration {
			at = i + 1
		} else if !skippedSectionLine(line, e.Text[line.ContentStart:line.End]) {
			break
		}
	}
	return at
}

func (e *Editor) sectionBodyIndent(index int) string {
	for i := index + 1; i < e.structure.sectionEnd[index]; i++ {
		if e.Script.Lines[i].SectionStart == index {
			return e.lineIndent(i)
		}
	}
	return e.lineIndent(index) + "  "
}

func (e *Editor) pasteSource(block Block, raw string, from, to int) {
	e.record(0, time.Time{}, false)
	if block.Draft {
		d := e.draft
		e.draft = nil
		e.apply(sourceEdit{start: d.at, end: d.at, text: d.prefix + raw + ensureLineBreak(raw, d.suffix), beforeLine: true})
		e.place(e.positionAt(d.at+len(d.prefix)+len(raw), BodyField), false)
		return
	}
	index := block.LineIndex
	eol := e.eol(index)
	tail := ""
	if e.Cursor.Field == BodyField {
		body, _ := block.Cell(BodyField)
		pos := body.Start + from
		tail = e.Text[body.Start+to : body.End]
		if pos != body.End {
			edit := sourceEdit{start: pos, end: body.End}
			valid := true
			if block.Line.shorthandNarration() {
				edit, valid = e.bodyEdit(block, edit.start, edit.end, "")
			}
			if valid {
				e.keepSeparator(block)
				e.apply(edit)
			} else {
				tail = ""
			}
		}
	}
	if e.Cursor.Field == OptionField {
		cell, _ := block.Cell(OptionField)
		if from != to {
			e.apply(sourceEdit{start: cell.Start + from, end: cell.Start + to})
		}
		if option, ok := e.structure.options[index]; ok {
			index = option.afterText
		}
	} else {
		index = e.structure.lastOwned[index]
	}
	last := e.Script.Lines[index]
	at := last.Next
	prefix, suffix := "", ""
	if last.Next == last.End {
		prefix = eol
	} else {
		suffix = eol
	}
	if tail != "" {
		end := suffix
		separator := e.defaultSeparator()
		if block.Line.shorthandNarration() && tail == strings.TrimLeft(tail, " \t") {
			separator = shorthandSeparator(tail)
		}
		suffix = ensureLineBreak(raw, eol) + e.lineIndent(block.LineIndex) + separator + tail + end
	} else {
		suffix = ensureLineBreak(raw, suffix)
	}
	e.apply(sourceEdit{start: at, end: at, text: prefix + raw + suffix, beforeLine: true})
	e.place(e.positionAt(at+len(prefix)+len(raw)+len(suffix), BodyField), false)
}

func ensureLineBreak(raw, eol string) string {
	if strings.HasSuffix(raw, "\n") || strings.HasSuffix(raw, "\r") {
		return ""
	}
	return eol
}

func (e *Editor) stopNear(block Block, direction int, speaker bool) Position {
	i := e.blockIndex[block.ID]
	for i += direction; i >= 0 && i < len(e.Blocks); i += direction {
		if pos := e.stopOnBlock(e.Blocks[i], direction, speaker); pos.Block != 0 {
			return pos
		}
	}
	return e.Cursor
}

func (e *Editor) stopOnBlock(block Block, direction int, speaker bool) Position {
	field := BodyField
	if speaker {
		field = SpeakerField
	}
	if _, ok := block.Cell(field); !ok {
		if _, ok := block.Cell(StopField); ok {
			return Position{Block: block.ID, Field: StopField}
		}
		if speaker || len(block.Fields) == 0 {
			return Position{}
		}
		field = block.Fields[0].Field
	}
	pos := Position{Block: block.ID, Field: field}
	if direction < 0 && !speaker {
		pos = e.atEnd(pos)
	}
	return pos
}

func (e *Editor) canMerge(left, right Block) bool {
	if left.Draft || right.Draft || !left.Line.IsBeat() || !right.Line.IsBeat() ||
		right.LineIndex <= left.LineIndex || right.Line.Speaker != "" || left.Line.Multiline || right.Line.Multiline ||
		left.Line.SectionStart != right.Line.SectionStart ||
		e.structure.optionAt[left.LineIndex] != e.structure.optionAt[right.LineIndex] {
		return false
	}
	// Translations and trailing tags move with the merged text. Attachment lines
	// and multiline originals stay a barrier: they have no single place to go.
	for i := right.LineIndex + 1; i <= e.structure.lastOwned[right.LineIndex]; i++ {
		if kind := e.Script.Lines[i].Kind; kind != Translation && kind != Blank {
			return false
		}
	}
	for i := e.structure.lastOwned[left.LineIndex] + 1; i < right.LineIndex; i++ {
		if e.Script.Lines[i].Kind != Blank {
			return false
		}
	}
	return true
}

func (e *Editor) joinBeats(left, right Block) bool {
	e.materialize()
	a, _ := left.Cell(BodyField)
	b, _ := right.Cell(BodyField)
	text := e.Text[b.Start:b.End]
	edit, valid := e.bodyEdit(left, a.End, a.End, joinSpace(e.Text[a.Start:a.End], text)+text)
	if !valid || e.Mode != Writing && !e.validBodyEdit(left, edit.start, edit.end, edit.text) {
		return false
	}
	e.record(0, time.Time{}, false)
	e.keepSeparator(left)
	removal := e.removeBeat(right)
	last := e.Script.Lines[e.structure.lastOwned[left.LineIndex]]
	rightLast := e.Script.Lines[e.structure.lastOwned[right.LineIndex]]
	removal.end = rightLast.Next
	// Like removeBeat, a protected last line (translation or tags) keeps its terminator.
	if rightLast.Next == len(e.Text) && rightLast.Next == rightLast.End && left.LineIndex == e.structure.lastOwned[left.LineIndex] && len(left.Line.Tags) == 0 {
		removal.start = last.End
	} else {
		removal.start = last.Next
	}
	// Edits at one position apply in slice order, each inserting before the
	// previous one: removal, added translation lines, joined translations,
	// moved tags, then the body edit.
	var joins []sourceEdit
	translations := map[string]Line{}
	for i := left.LineIndex + 1; i <= e.structure.lastOwned[left.LineIndex]; i++ {
		if line := e.Script.Lines[i]; line.Kind == Translation && line.Owner == left.LineIndex {
			if _, seen := translations[line.Language]; !seen {
				translations[line.Language] = line
			}
		}
	}
	var added []string
	for i := right.LineIndex + 1; i <= e.structure.lastOwned[right.LineIndex]; i++ {
		line := e.Script.Lines[i]
		if line.Kind != Translation {
			continue
		}
		body := e.Text[line.BodyStart:line.BodyEnd]
		if target, ok := translations[line.Language]; ok {
			joins = append(joins, sourceEdit{start: target.BodyEnd, end: target.BodyEnd,
				text: joinSpace(e.Text[target.BodyStart:target.BodyEnd], body) + body})
		} else {
			added = append(added, e.Text[line.Start:line.End])
		}
	}
	edits := []sourceEdit{removal}
	if len(added) > 0 {
		newline := e.Text[last.End:last.Next]
		if newline == "" {
			newline = "\n"
		}
		edits = append(edits, sourceEdit{start: last.End, end: last.End, text: newline + strings.Join(added, newline)})
	}
	edits = append(edits, joins...)
	if tags := right.Line.Tags; len(tags) > 0 {
		at := a.End
		if own := left.Line.Tags; len(own) > 0 {
			at = own[len(own)-1].End
		}
		edits = append(edits, sourceEdit{start: at, end: at, text: " " + e.Text[tags[0].Start:tags[len(tags)-1].End]})
	}
	e.apply(append(edits, edit)...)
	e.SetCursor(Position{Block: left.ID, Field: BodyField, Offset: a.End - a.Start}, false)
	e.markEmpty(left.ID)
	return true
}

// joinSpace keeps a word space when two scripts that use spaces meet, as in
// English translations. CJK text and punctuation join directly.
func joinSpace(left, right string) string {
	l, _ := utf8.DecodeLastRuneInString(left)
	r, _ := utf8.DecodeRuneInString(right)
	if left == "" || right == "" || unicode.IsSpace(l) || unicode.IsSpace(r) || unspaced(l) || unspaced(r) {
		return ""
	}
	return " "
}

func unspaced(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) ||
		r >= 0x3000 && r <= 0x303F || r >= 0xFF00 && r <= 0xFFEF || r == 0x30FC
}

func (e *Editor) draftUndoTarget() Position {
	index := e.blockIndex[e.draft.id]
	for i := index - 1; i >= 0; i-- {
		block := e.Blocks[i]
		if len(block.Fields) != 0 {
			return e.atEnd(Position{Block: block.ID, Field: block.Fields[len(block.Fields)-1].Field})
		}
	}
	for i := index + 1; i < len(e.Blocks); i++ {
		block := e.Blocks[i]
		if cell, ok := block.Cell(BodyField); ok {
			return Position{Block: block.ID, Field: cell.Field}
		}
		if len(block.Fields) != 0 {
			return Position{Block: block.ID, Field: block.Fields[0].Field}
		}
	}
	return Position{}
}
