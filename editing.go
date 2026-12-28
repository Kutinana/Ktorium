package ktory

import (
	"cmp"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type Key uint8

const (
	Enter Key = iota + 1
	Tab
	Backspace
	Delete
	Left
	Right
	Up
	Down
	Home
	End
	Escape
	Indent
	Outdent
	Rename
)

type KeyInput struct {
	Key                         Key
	Shift, Ctrl, Alt, Composing bool
	Repeat                      bool
	Vertical                    *Position
	At                          time.Time
}

// Editor projects the original source into addressable fields. In writing
// mode every edit is built from an editable cell, a whole, unannotated beat,
// or an insertion between lines. Read-only rows never have editable ranges.
type Editor struct {
	Text          string
	Script        Script
	Mode          Mode
	Blocks        []Block
	Cursor        Position
	Anchor        Position
	Candidates    []Speaker
	Candidate     int
	SpeakerTyping bool
	textObserver  func(string)

	textPatchObserver func(TextPatch)
	textRevision      uint64
	overlay           *beatOverlay

	ids                  []int
	nextID               int
	separators           map[int]int
	blockIndex           map[int]int
	slots                []Position
	projectionRevision   uint64
	localProjectionBlock int
	projectedSpeaker     int
	liveProjection       bool
	structure            structure
	draft                *draftBeat
	emptyBeat            int
	typing               typingRun
	past                 []editorState
	future               []editorState
	restoreSerial        uint64
	restoreAt            uint64
	performanceRaw       int // Line ID of an unfinished raw draft.
	stageBareTags        map[string]bool
	stageTagEdit         stageTagEdit

	replacingSelection bool

	pairConfirmation         deletionConfirmation
	pairingDisabled          bool
	projectFlowTargets       []string
	suggestionsDisabled      bool
	phoneticsDisabled        bool
	projectLanguage          string
	sharedSpeakers           []Speaker
	sharedSpeakerAliases     map[string]int
	pairComposing            bool
	pairJumps, pairDeletions uint64
	blockDeletion            blockDeletionConfirmation
	confirmedBlockDeletions  uint64

	translationFrom, translationTo string
	translationDefaultTo           string
	translationSlots               map[int]translationSlot
	translationEmpty               int
	translationSpaces              string

	flow         *flowInput
	flowRejected uint64
	flowNotice   string
}

type editorState struct {
	text                string
	ids                 []int
	separators          map[int]int
	cursor              Position
	anchor              Position
	emptyBeat           int
	mode                Mode
	translationEmpty    int
	performanceRawStart int
	stageTagEdit        stageTagEdit
	choice              *choiceUndo
	blockDeletion       *blockDeletionUndo
	scriptSettings      bool
	asset               *assetHistory
	restoreAt           uint64
}

type typingRun struct {
	block int
	field Field
	at    time.Time
	key   Key
}

type sourceEdit struct {
	start, end int
	text       string
	// Insertions before existing lines preserve those lines' identities.
	beforeLine bool
	dropID     int
	newID      int
	newStart   int
}

func NewEditor(text string) *Editor {
	e := &Editor{Text: text, Candidate: -1, separators: make(map[int]int), blockIndex: make(map[int]int),
		translationSlots: make(map[int]translationSlot)}
	e.reparse(nil)
	if e.prepareEmptyDraft() {
		return e
	}
	if first := e.firstBody(); first.Block != 0 {
		e.Cursor, e.Anchor = first, first
	}
	return e
}

// TextPatch describes an immutable source snapshot, optionally represented as a
// single byte-range replacement over Base. When HasPatch is false, Base is the
// complete source text.
type TextPatch struct {
	Base     string
	Start    int
	End      int
	Text     string
	HasPatch bool
}

// Materialize returns the full UTF-8 source text represented by the patch.
func (p TextPatch) Materialize() string {
	if !p.HasPatch {
		return p.Base
	}
	return p.Base[:p.Start] + p.Text + p.Base[p.End:]
}

// SetTextObserver sets a callback for source changes made by editor commands.
// It receives the current text immediately and runs on the editor's owner
// thread before the changed source is reparsed.
func (e *Editor) SetTextObserver(observe func(string)) {
	e.textObserver = observe
	if observe != nil {
		observe(e.SourceText())
	}
}

// SetTextPatchObserver sets a callback for source changes made by editor
// commands. During active-beat typing bursts it receives an immutable patch
// against the base text without copying the full manuscript.
func (e *Editor) SetTextPatchObserver(observe func(TextPatch)) {
	e.textPatchObserver = observe
	if observe != nil {
		observe(e.currentTextPatch())
	}
}

// TextPatch returns the current immutable source snapshot without
// materializing an active-beat overlay.
func (e *Editor) TextPatch() TextPatch {
	return e.currentTextPatch()
}

func (e *Editor) currentTextPatch() TextPatch {
	if o := e.overlay; o != nil {
		return TextPatch{Base: o.base, Start: o.baseStart, End: o.baseEnd, Text: o.raw, HasPatch: true}
	}
	return TextPatch{Base: e.Text}
}

// TextRevision changes whenever the logical manuscript source text changes.
func (e *Editor) TextRevision() uint64 { return e.textRevision }

// TextLen returns the current byte length of the manuscript without
// materializing an active-beat overlay.
func (e *Editor) TextLen() int {
	if o := e.overlay; o != nil {
		return len(o.base) + o.shift
	}
	return len(e.Text)
}

// TextEmpty reports whether the manuscript is currently empty without
// materializing an active-beat overlay.
func (e *Editor) TextEmpty() bool {
	return e.TextLen() == 0
}

// TextEquals reports whether the logical manuscript text equals other without
// materializing an active-beat overlay.
func (e *Editor) TextEquals(other string) bool {
	o := e.overlay
	if o == nil {
		return e.Text == other
	}
	if len(o.base)+o.shift != len(other) {
		return false
	}
	tailStart := o.baseStart + len(o.raw)
	return other[o.baseStart:tailStart] == o.raw &&
		other[:o.baseStart] == o.base[:o.baseStart] &&
		other[tailStart:] == o.base[o.baseEnd:]
}

// SourceText flushes any active-beat overlay and returns the canonical
// manuscript source string.
func (e *Editor) SourceText() string {
	e.materialize()
	return e.Text
}

// LineSlice returns a slice of source text for the given line without
// materializing an active-beat overlay when reading the active beat.
func (e *Editor) LineSlice(lineIndex, start, end int) string {
	if o := e.overlay; o != nil && o.lineIndex == lineIndex {
		s, t := start-o.baseStart, end-o.baseStart
		if s < 0 || t < s || t > len(o.raw) {
			return ""
		}
		return o.raw[s:t]
	}
	if start < 0 || end < start || end > len(e.Text) {
		return ""
	}
	return e.Text[start:end]
}

func (e *Editor) beatSlice(lineIndex, start, end int) string {
	if o := e.overlay; o != nil && o.lineIndex == lineIndex {
		return o.raw[start-o.baseStart : end-o.baseStart]
	}
	return e.Text[start:end]
}

func (e *Editor) setText(text string) {
	e.Text = text
	e.textRevision++
	if e.textObserver != nil {
		e.textObserver(text)
	}
	if e.textPatchObserver != nil {
		e.textPatchObserver(TextPatch{Base: text})
	}
}

func (e *Editor) prepareEmptyDraft() bool {
	if e.Mode != Writing || e.Text != "" {
		return false
	}
	e.makeDraft(len(e.Script.Lines), "", 0, -1, SpeakerField)
	return true
}

func (e *Editor) firstBody() Position {
	for _, position := range e.slots {
		if position.Field == BodyField || position.Field == OptionField || position.Field == RawField {
			return position
		}
		if position.Field == TranslationField && e.Blocks[e.blockIndex[position.Block]].Kind != SpeakerDeclaration {
			return position
		}
	}
	if len(e.slots) > 0 {
		return e.slots[0]
	}
	return Position{}
}

func (e *Editor) allocateID() int {
	e.nextID++
	return e.nextID
}

func (e *Editor) parseScript(rawStart int) {
	e.Script = parseWithBareTags(e.Text, rawStart, e.allowsBareStageTag, e.projectLanguage)
}

func (e *Editor) reparse(lineIDs []sourceLineID) {
	rawStart := -1
	if e.performanceRaw != 0 {
		for _, line := range lineIDs {
			if line.id == e.performanceRaw {
				rawStart = line.start
				break
			}
		}
		if rawStart < 0 {
			e.performanceRaw = 0
		}
	}
	e.parseScript(rawStart)
	e.ids = make([]int, len(e.Script.Lines))
	next := 0
	for i, line := range e.Script.Lines {
		for next < len(lineIDs) && lineIDs[next].start < line.Start {
			next++
		}
		if next < len(lineIDs) && lineIDs[next].start == line.Start {
			e.ids[i] = lineIDs[next].id
		} else {
			e.ids[i] = e.allocateID()
		}
	}
	e.structure = buildStructure(e.Text, e.Script)
	e.project()
}

func (e *Editor) block(id int) (Block, bool) {
	index, ok := e.blockIndex[id]
	if !ok {
		return Block{}, false
	}
	return e.Blocks[index], true
}

// CursorBlock returns the projected block containing the editor cursor.
func (e *Editor) CursorBlock() (Block, bool) {
	return e.block(e.Cursor.Block)
}

// SourceLineID identifies a zero-based source line across edits and views.
// Zero means the source line does not exist.
func (e *Editor) SourceLineID(index int) int {
	if index < 0 || index >= len(e.ids) {
		return 0
	}
	return e.ids[index]
}

// SourceLineIndex returns the current index of a source line, or -1 if removed.
func (e *Editor) SourceLineIndex(id int) int {
	return slices.Index(e.ids, id)
}

// ChoicePath returns the zero-based source indexes of the options containing
// block, outermost first. An option block also includes its own index.
func (e *Editor) ChoicePath(block Block) []int {
	option := -1
	if block.Draft {
		if e.draft != nil && e.draft.id == block.ID {
			option = e.draft.option
		}
	} else if block.LineIndex >= 0 && block.LineIndex < len(e.structure.optionAt) {
		option = e.structure.optionAt[block.LineIndex]
	}
	var path []int
	for option >= 0 {
		choice := e.structure.options[option]
		if choice.group < 0 {
			break
		}
		path = append(path, option)
		option = e.structure.optionAt[e.structure.groups[choice.group].start]
	}
	slices.Reverse(path)
	return path
}

func (e *Editor) positionCell(p Position) (Cell, bool) {
	block, ok := e.block(p.Block)
	if !ok {
		return Cell{}, false
	}
	return block.Cell(p.Field)
}

func (e *Editor) normalize(p Position) Position {
	cell, ok := e.positionCell(p)
	if !ok {
		if block, exists := e.block(p.Block); exists && len(block.Fields) > 0 {
			return Position{Block: p.Block, Field: block.Fields[0].Field}
		}
		return e.firstBody()
	}
	if e.isFlowPosition(p) {
		p.Offset = flowOffset(cell.Text, p.Offset)
		return p
	}
	p.Offset = min(max(p.Offset, 0), cell.End-cell.Start)
	if !cell.Editable {
		p.Offset = 0
	} else if p.Field == SpeakerField && (!e.SpeakerTyping || p.Block != e.Cursor.Block) {
		if p.Offset > 0 {
			p.Offset = cell.End - cell.Start
		}
	} else {
		raw := e.Text
		base := 0
		if o := e.overlay; o != nil && o.blockID == p.Block {
			raw, base = o.raw, o.baseStart
		}
		for p.Offset > 0 && p.Offset < cell.End-cell.Start && !utf8.RuneStart(raw[cell.Start-base+p.Offset]) {
			p.Offset--
		}
		if p.Field == OptionField {
			p.Offset = escapeBoundary(raw[cell.Start-base:cell.End-base], p.Offset, false)
		}
	}
	return p
}

func (e *Editor) SetCursor(p Position, extend bool) {
	e.CancelDeletionConfirmation()
	e.flowNotice = ""
	if e.overlay != nil && p.Block != e.overlay.blockID {
		e.materialize()
	}
	p = e.normalize(p)
	if e.flow != nil && !e.isFlowPosition(p) {
		e.FinishWritingInput()
		extend = false
	}
	old := e.Cursor
	if e.Mode == TranslationMode {
		e.translationSpaces = ""
		if p.Block != old.Block {
			e.finishTranslation()
		}
	}
	if old.Field == SpeakerField && (p.Field != SpeakerField || p.Block != old.Block) {
		e.finishSpeaker("", false)
	}
	if p.Block != old.Block {
		e.leaveBeat(old.Block)
	}
	e.typing = typingRun{}
	e.place(p, extend)
}

func (e *Editor) place(p Position, extend bool) {
	if p.Block != e.performanceRaw {
		e.finishPerformanceRaw()
	}
	if edit := e.stageTagEdit; edit.block != 0 && (p.Block != edit.block || p.Field != TagField) {
		e.stageTagEdit = stageTagEdit{}
		e.project()
	}
	e.Cursor = e.normalize(p)
	if !extend {
		e.Anchor = e.Cursor
	} else {
		e.Anchor = e.normalize(e.Anchor)
	}
	// Draft, flow, and translation commands refresh their projection when they
	// change its input. Only the raw speaker name depends on the cursor itself.
	if e.projectedSpeaker != e.speakerProjectionBlock() {
		e.project()
	}
}

// SetMode changes the projection and settles temporary input in the previous view.
func (e *Editor) SetMode(mode Mode) {
	if mode == e.Mode {
		return
	}
	e.CancelDeletionConfirmation()
	e.FinishWritingInput()
	e.flowNotice = ""
	oldMode := e.Mode
	if oldMode == TranslationMode {
		e.finishTranslation()
		e.translationDefaultTo = ""
	}
	oldBlock, _ := e.block(e.Cursor.Block)
	oldField := e.Cursor.Field
	oldCell, _ := oldBlock.Cell(oldField)
	source := oldCell.Start + e.Cursor.Offset
	e.finishPerformanceRaw()
	e.stageTagEdit = stageTagEdit{}
	e.Mode = mode
	if mode == TranslationMode {
		_, e.translationDefaultTo = e.TranslationLanguages()
	}
	e.draft, e.emptyBeat = nil, 0
	e.typing, e.SpeakerTyping = typingRun{}, false
	e.closeCandidates()
	e.project()
	if e.prepareEmptyDraft() {
		return
	}
	if mode == ScriptMode {
		if oldBlock.Draft {
			line := e.Script.Lines[max(0, oldBlock.LineIndex-1)]
			source = line.End
			if oldBlock.LineIndex == 0 {
				source = line.Start
			}
		}
		e.place(e.positionAt(source, RawField), false)
		return
	}
	if oldMode == ScriptMode {
		if mode == Performance {
			e.place(e.positionAt(source, RawField), false)
		} else {
			e.place(e.compactScriptPosition(oldBlock.LineIndex, source), false)
		}
		return
	}

	if mode == TranslationMode {
		id := oldBlock.ID
		owner := oldBlock.Line.Owner
		for owner >= 0 && owner < len(e.ids) && oldBlock.ID != 0 {
			if _, ok := e.block(id); ok {
				break
			}
			id = e.ids[owner]
			owner = e.Script.Lines[owner].Owner
		}
		if block, ok := e.block(id); ok {
			if p := translationPosition(block); p.Block != 0 {
				e.place(p, false)
				return
			}
		}
		e.place(e.nearest(oldBlock.LineIndex), false)
		return
	}
	if oldMode == TranslationMode {
		if block, ok := e.block(oldBlock.ID); ok {
			for _, field := range []Field{BodyField, OptionField, RawField, StopField} {
				if _, exists := block.Cell(field); exists {
					e.place(Position{Block: block.ID, Field: field}, false)
					return
				}
			}
		}
	}
	if cell, ok := e.positionCell(e.Cursor); ok {
		e.place(Position{Block: e.Cursor.Block, Field: oldField, Offset: source - cell.Start}, false)
		return
	}
	if mode == Writing && oldBlock.Line.Owner >= 0 {
		owner := e.ids[oldBlock.Line.Owner]
		if _, ok := e.positionCell(Position{Block: owner, Field: BodyField}); ok {
			e.place(Position{Block: owner, Field: BodyField}, false)
			return
		}
	}
	if mode == Writing {
		for marker, option := range e.structure.options {
			if option.textLine >= 0 && option.textLine == oldBlock.LineIndex {
				start, _ := option.textRange(e.Script.Lines)
				e.place(Position{Block: e.ids[marker], Field: OptionField, Offset: source - start}, false)
				return
			}
		}
	}
	if mode == Performance && oldField == OptionField && oldBlock.OptionLine >= 0 {
		i := oldBlock.OptionLine
		e.place(Position{Block: e.ids[i], Field: RawField, Offset: source - e.Script.Lines[i].Start}, false)
		return
	}
	e.place(e.nearest(oldBlock.LineIndex), false)
}

func (e *Editor) nearest(lineIndex int) Position {
	var before, after Position
	for _, block := range e.Blocks {
		if len(block.Fields) == 0 {
			continue
		}
		cell := block.Fields[0]
		if body, ok := block.Cell(BodyField); ok {
			cell = body
		}
		pos := Position{Block: block.ID, Field: cell.Field}
		if block.LineIndex == lineIndex {
			return pos
		}
		if block.LineIndex < lineIndex {
			before = pos
		} else if after.Block == 0 {
			after = pos
		}
	}
	if before.Block != 0 {
		return before
	}
	return after
}

func (e *Editor) state() editorState {
	e.materialize()
	cursor, anchor := e.Cursor, e.Anchor
	if e.draft != nil && e.draft.id == cursor.Block {
		cursor, anchor = e.draftUndoTarget(), e.draftUndoTarget()
	}
	rawStart := -1
	if block, ok := e.block(e.performanceRaw); ok {
		rawStart = block.Line.Start
	}
	return editorState{e.Text, e.ids, maps.Clone(e.separators), cursor, anchor, e.emptyBeat, e.Mode, e.translationEmpty, rawStart, e.stageTagEdit, nil, nil, false, nil, e.restoreAt}
}

func (s editorState) canRestoreIn(mode Mode) bool {
	return s.scriptSettings || s.mode.undoScope() == mode.undoScope()
}

func (e *Editor) record(key Key, at time.Time, group bool) {
	if !group || at.IsZero() || e.typing.at.IsZero() ||
		e.typing.block != e.Cursor.Block || e.typing.field != e.Cursor.Field ||
		e.typing.key != key || at.Before(e.typing.at) || at.Sub(e.typing.at) >= 500*time.Millisecond {
		e.recordPast(e.state())
	}
	e.future = nil
	e.typing = typingRun{}
	if group {
		e.typing = typingRun{e.Cursor.Block, e.Cursor.Field, at, key}
	}
}

func (e *Editor) restore(state editorState) {
	if state.asset != nil && state.asset.fileOnly {
		return
	}
	e.overlay = nil
	e.restoreAt = state.restoreAt
	e.setText(state.text)
	e.ids, e.separators = state.ids, maps.Clone(state.separators)
	e.Cursor, e.Anchor, e.emptyBeat = state.cursor, state.anchor, state.emptyBeat
	e.translationEmpty, e.translationSpaces = state.translationEmpty, ""
	e.draft, e.typing, e.SpeakerTyping = nil, typingRun{}, false
	e.closeCandidates()
	rawStart := -1
	e.performanceRaw = 0
	e.stageTagEdit = stageTagEdit{}
	if e.Mode == Performance && state.mode == Performance {
		e.stageTagEdit = state.stageTagEdit
	}
	if e.Mode == Performance && state.mode == Performance && state.performanceRawStart >= 0 {
		e.performanceRaw, rawStart = state.cursor.Block, state.performanceRawStart
	}
	e.parseScript(rawStart)
	e.structure = buildStructure(e.Text, e.Script)
	if saved := state.blockDeletion; saved != nil && e.Mode == state.mode {
		e.draft, e.flow, e.SpeakerTyping = saved.draft, saved.flow, saved.speakerTyping
	}
	e.project()
	if e.draft == nil && e.prepareEmptyDraft() {
		return
	}
	e.Cursor, e.Anchor = e.normalize(e.Cursor), e.normalize(e.Anchor)
}

// CanUndo reports whether Undo can restore an edit in the current mode.
func (e *Editor) CanUndo() bool {
	return e.activeChoiceUndo(e.past) || e.hasUncommittedChoiceText() ||
		len(e.past) > 0 && e.past[len(e.past)-1].canRestoreIn(e.Mode)
}

// CanRedo reports whether Redo can restore an edit in the current mode.
func (e *Editor) CanRedo() bool {
	if e.activeChoiceUndo(e.future) {
		return true
	}
	if len(e.future) == 0 {
		return false
	}
	state := e.future[len(e.future)-1]
	return state.canRestoreIn(e.Mode) &&
		(state.blockDeletion != nil || !e.hasUncommittedChoiceText())
}

func (e *Editor) hasUncommittedChoiceText() bool {
	return e.choiceInput() && strings.TrimSpace(e.flow.text) != ""
}

func (e *Editor) Undo() bool {
	e.CancelDeletionConfirmation()
	e.materialize()
	if e.activeChoiceUndo(e.past) {
		return e.restoreChoiceUndo(&e.past, &e.future)
	}
	e.FinishWritingInput()
	e.flowNotice = ""
	if len(e.past) == 0 {
		return false
	}
	i := len(e.past) - 1
	if !e.past[i].canRestoreIn(e.Mode) {
		return false
	}
	state := e.past[i]
	if state.asset != nil && !state.asset.swap() {
		return false
	}
	e.future = limitEditorHistory(append(e.future, e.historyState(state)))
	e.past[i] = editorState{}
	e.past = e.past[:i]
	e.restore(state)
	return true
}

func (e *Editor) Redo() bool {
	e.CancelDeletionConfirmation()
	e.materialize()
	if e.activeChoiceUndo(e.future) {
		return e.restoreChoiceUndo(&e.future, &e.past)
	}
	if len(e.future) == 0 || e.future[len(e.future)-1].blockDeletion == nil {
		e.FinishWritingInput()
	}
	e.flowNotice = ""
	if len(e.future) == 0 {
		return false
	}
	i := len(e.future) - 1
	if !e.future[i].canRestoreIn(e.Mode) {
		return false
	}
	state := e.future[i]
	if state.asset != nil && !state.asset.swap() {
		return false
	}
	e.recordPast(e.historyState(state))
	e.future[i] = editorState{}
	e.future = e.future[:i]
	e.restore(state)
	return true
}

func (e *Editor) apply(edits ...sourceEdit) {
	if len(edits) == 0 {
		return
	}
	if len(edits) == 1 && e.applyBeatEdit(edits[0]) {
		return
	}
	e.materialize()
	slices.SortStableFunc(edits, func(a, b sourceEdit) int { return cmp.Compare(b.start, a.start) })
	starts := make([]sourceLineID, len(e.ids), len(e.ids)+1)
	for i, line := range e.Script.Lines {
		starts[i] = sourceLineID{start: line.Start, id: e.ids[i]}
	}
	text := e.Text
	for _, edit := range edits {
		shift := len(edit.text) - (edit.end - edit.start)
		afterBOM := edit.start == len("\ufeff") && strings.HasPrefix(text, "\ufeff")
		moved := starts[:0]
		for _, line := range starts {
			start, id := line.start, line.id
			switch {
			case id == edit.dropID || edit.start < start && start < edit.end,
				start == edit.start && start < edit.end && edit.dropID != 0:
				delete(e.separators, id)
				continue
			case afterBOM && start == 0 && edit.beforeLine:
				start = edit.start + shift
			case afterBOM && start == edit.end && edit.dropID != 0 && start+shift == edit.start:
				start = 0
			case start > edit.start || start == edit.start && edit.beforeLine:
				start += shift
			}
			// Joining two lines keeps the earlier identity unless it was
			// explicitly dropped by the edit.
			if len(moved) == 0 || moved[len(moved)-1].start != start {
				moved = append(moved, sourceLineID{start: start, id: id})
			}
		}
		// Public source edits may supply beforeLine on a replacement as
		// well as on an insertion. A shortening replacement can move that
		// line's identity before an earlier start.
		if edit.beforeLine && shift < 0 {
			slices.SortStableFunc(moved, func(a, b sourceLineID) int { return cmp.Compare(a.start, b.start) })
			moved = slices.CompactFunc(moved, func(a, b sourceLineID) bool { return a.start == b.start })
		}
		if edit.newID != 0 {
			at, found := slices.BinarySearchFunc(moved, edit.newStart, func(line sourceLineID, start int) int {
				return cmp.Compare(line.start, start)
			})
			if found {
				moved[at].id = edit.newID
			} else {
				moved = slices.Insert(moved, at, sourceLineID{start: edit.newStart, id: edit.newID})
			}
		}
		starts = moved
		text = text[:edit.start] + edit.text + text[edit.end:]
	}
	e.setText(text)
	e.reparse(starts)
}

type sourceLineID struct {
	start, id int
}

func (e *Editor) closeCandidates() {
	e.Candidates = nil
	e.Candidate = -1
}

func (e *Editor) candidates(prefix string, all bool) {
	e.closeCandidates()
	if e.suggestionsDisabled {
		return
	}
	speakers := e.KnownSpeakers()
	if all {
		e.Candidates = slices.Clone(speakers)
	} else {
		e.Candidates = matchingSpeakersWithReadings(speakers, prefix, !e.phoneticsDisabled)
	}
	if len(e.Candidates) > 0 {
		e.Candidate = 0
	}
}

// SetSpeakerSuggestions controls the candidate list and phonetic matching
// without changing how a colon writes a valid speaker ID.
func (e *Editor) SetSpeakerSuggestions(enabled, phonetic bool) {
	disableSuggestions, disablePhonetics := !enabled, !phonetic
	if e.suggestionsDisabled == disableSuggestions && e.phoneticsDisabled == disablePhonetics {
		return
	}
	e.suggestionsDisabled, e.phoneticsDisabled = disableSuggestions, disablePhonetics
	e.closeCandidates()
}

func (e *Editor) SetComposing(text string) {
	e.pairComposing = text != ""
	if e.pairComposing {
		e.CancelDeletionConfirmation()
	}
	if e.Cursor.Field != SpeakerField || e.isFlowPosition(e.Cursor) {
		return
	}
	if text == "" {
		e.closeCandidates()
		return
	}
	if e.SpeakerTyping {
		if cell, ok := e.positionCell(e.Cursor); ok {
			start, end := e.Cursor.Offset, e.Cursor.Offset
			if e.Anchor.Block == e.Cursor.Block && e.Anchor.Field == SpeakerField {
				start, end = min(start, e.Anchor.Offset), max(end, e.Anchor.Offset)
			}
			text = cell.Text[:start] + text + cell.Text[end:]
		}
	}
	e.candidates(text, false)
}

func (e *Editor) AcceptCandidate(index int) {
	if e.Cursor.Field == SpeakerField && index >= 0 && index < len(e.Candidates) {
		e.finishSpeaker(e.Candidates[index].ID, false)
		e.SetCursor(Position{Block: e.Cursor.Block, Field: BodyField}, false)
	}
}

func (e *Editor) exactSpeaker(input string, phonetic bool) string {
	speakers := e.KnownSpeakers()
	for _, speaker := range speakers {
		if input == speaker.ID {
			return speaker.ID
		}
	}
	for _, speaker := range speakers {
		for _, name := range speaker.Names {
			if input != "" && input == name {
				return speaker.ID
			}
		}
	}
	if phonetic && !e.phoneticsDisabled && input != "" {
		reading := strings.ToLower(input)
		var alternate string
		for _, speaker := range speakers {
			for _, name := range speaker.Names {
				switch speakerReadingRank(strings.ToLower(name), reading, true) {
				case speakerReadingMatch:
					return speaker.ID
				case speakerAlternateReadingMatch:
					if alternate == "" {
						alternate = speaker.ID
					}
				}
			}
		}
		if alternate != "" {
			return alternate
		}
	}
	return input
}

func (e *Editor) finishSpeaker(explicit string, colon bool) {
	e.closeCandidates()
	cell, exists := e.positionCell(e.Cursor)
	if !exists || e.Cursor.Field != SpeakerField {
		e.SpeakerTyping = false
		return
	}
	e.materialize()
	raw := e.Text[cell.Start:cell.End]
	id := explicit
	if explicit == "" && e.SpeakerTyping {
		id = e.exactSpeaker(raw, colon)
	}
	if id != "" && id != raw {
		block, _ := e.block(e.Cursor.Block)
		if block.Draft {
			e.commitDraft(id, "", true, time.Time{})
		} else if e.validSpeaker(id) {
			if explicit != "" || e.typing.block != e.Cursor.Block || e.typing.field != SpeakerField {
				e.record(0, time.Time{}, false)
			}
			e.apply(e.speakerEdit(block, cell.Start, cell.End, id))
			e.Cursor.Offset = len(id)
			e.Anchor = e.Cursor
		}
	}
	e.SpeakerTyping = false
	if e.projectedSpeaker != 0 {
		e.project()
	}
}

func (e *Editor) validSpeaker(id string) bool {
	probe := id + ":"
	line := classifyLine(probe, 0, len(probe), len(probe))
	return line.IsBeat() && line.Speaker == id
}

func (e *Editor) leaveBeat(id int) {
	if e.overlay != nil {
		e.materialize()
	}
	if e.draft != nil && e.draft.id == id {
		e.draft = nil
		e.project()
	}
	if e.emptyBeat != id || id == 0 {
		return
	}
	e.emptyBeat = 0
	block, exists := e.block(id)
	if !exists || !block.Line.IsBeat() || e.structure.protected[block.LineIndex] {
		return
	}
	if block.emptyBeatFields() {
		e.apply(e.removeBeat(block))
	}
}

func (block Block) emptyBeatFields() bool {
	speaker, hasSpeaker := block.Cell(SpeakerField)
	body, hasBody := block.Cell(BodyField)
	return hasSpeaker && hasBody && speaker.End == speaker.Start && body.End == body.Start
}

func (e *Editor) markEmpty(blockID int) {
	if e.Mode == ScriptMode {
		return
	}
	block, ok := e.block(blockID)
	if !ok || !block.Line.IsBeat() || block.Draft || e.structure.protected[block.LineIndex] {
		return
	}
	if block.emptyBeatFields() {
		e.emptyBeat = blockID
	} else if e.emptyBeat == blockID {
		e.emptyBeat = 0
	}
}

// InSelection reports whether a selection spanning several blocks covers the
// block, so views can show its source the way they do for the caret block.
func (e *Editor) InSelection(id int) bool {
	if e.Anchor.Block == e.Cursor.Block {
		return false
	}
	at, ok := e.blockIndex[id]
	a, okA := e.blockIndex[e.Anchor.Block]
	b, okB := e.blockIndex[e.Cursor.Block]
	if !ok || !okA || !okB {
		return false
	}
	return min(a, b) <= at && at <= max(a, b)
}

func (e *Editor) orderedSelection() (start, end Position) {
	start, end = e.Anchor, e.Cursor
	if start.Block == end.Block && start.Field == end.Field {
		if start.Offset > end.Offset {
			return end, start
		}
		return start, end
	}
	a, b := e.slotIndex(start), e.slotIndex(end)
	if a > b || a == b && start.Offset > end.Offset {
		return end, start
	}
	return start, end
}

func (e *Editor) slotIndex(p Position) int {
	return slices.IndexFunc(e.slots, func(slot Position) bool {
		return slot.Block == p.Block && slot.Field == p.Field
	})
}

func (e *Editor) atEnd(p Position) Position {
	cell, ok := e.positionCell(p)
	if ok && cell.Editable {
		p.Offset = len(e.editableText(p, cell))
	}
	return p
}

func (e *Editor) SelectAll() {
	if e.isFlowPosition(e.Cursor) {
		start, end := e.Cursor, e.atEnd(e.Cursor)
		start.Offset = 0
		e.place(start, false)
		e.place(end, true)
		return
	}
	if len(e.slots) == 0 {
		return
	}
	e.SetCursor(e.slots[0], false)
	e.SetCursor(e.atEnd(e.slots[len(e.slots)-1]), true)
}

func (e *Editor) Copy() string {
	if e.Anchor == e.Cursor {
		return ""
	}
	e.materialize()
	a, b := e.orderedSelection()
	if e.isFlowPosition(a) && e.isFlowPosition(b) {
		return e.flow.text[a.Offset:b.Offset]
	}
	if e.Mode == TranslationMode {
		return e.copyTranslations(a, b)
	}
	head, first := e.positionCell(a)
	tail, last := e.positionCell(b)
	if !first || !last {
		return ""
	}
	start, end := head.Start+a.Offset, tail.Start+b.Offset
	if b.Field == StopField {
		end = tail.End
	}
	if start > end {
		return ""
	}
	return e.Text[start:end]
}

func (e *Editor) Cut() string {
	e.CancelDeletionConfirmation()
	text := e.Copy()
	if e.Anchor != e.Cursor {
		e.eraseSelection()
	}
	return text
}

func (e *Editor) removeBeat(block Block) sourceEdit {
	line := block.Line
	start := line.Start
	if start == 0 && strings.HasPrefix(e.Text, "\ufeff") {
		start += len("\ufeff")
	}
	if line.End == len(e.Text) && block.LineIndex > 0 {
		prev := e.Script.Lines[block.LineIndex-1]
		// Remove an adjacent beat separator only when its previous line is
		// another beat. All protected lines keep their terminators.
		if prev.IsBeat() && len(prev.Tags) == 0 {
			start = prev.End
		}
	}
	return sourceEdit{start: start, end: line.Next, dropID: block.ID}
}

func (e *Editor) eraseSelection() bool {
	return e.eraseSelectionKeepingStart(false)
}

func (e *Editor) eraseSelectionKeepingStart(keepStart bool) bool {
	if e.Anchor == e.Cursor {
		return false
	}
	if e.isFlowPosition(e.Cursor) {
		start, end := e.orderedSelection()
		e.replaceFlowText(start.Offset, end.Offset, "")
		return true
	}
	if e.Mode == TranslationMode {
		return e.eraseTranslations(keepStart)
	}
	if e.Mode == ScriptMode {
		e.replaceScriptSelection("", time.Time{}, false)
		return true
	}
	start, end := e.orderedSelection()
	return e.eraseProjectedSelection(start, end, keepStart)
}

// Bounds may be clipped to the only touched beat. The original anchor and
// cursor stay in place until the edit is recorded for undo.
func (e *Editor) eraseProjectedSelection(start, end Position, keepStart bool) bool {
	if start.Block != end.Block {
		e.materialize()
	}
	first, last := e.slotIndex(start), e.slotIndex(end)
	if first < 0 || last < 0 {
		return false
	}
	if e.Mode == Performance && first != last {
		a, _ := e.positionCell(start)
		b, _ := e.positionCell(end)
		head, tail := a.Start+start.Offset, b.Start+end.Offset
		if head < tail {
			e.record(0, time.Time{}, false)
			e.apply(sourceEdit{start: head, end: tail})
		}
		e.SetCursor(start, false)
		return true
	}
	var edits []sourceEdit
	erased := make(map[int]Block)
	for _, pos := range e.slots[first : last+1] {
		block, _ := e.block(pos.Block)
		cell, _ := block.Cell(pos.Field)
		edit, ok := e.selectedFieldEdit(block, cell, start, end)
		if !ok {
			continue
		}
		erased[pos.Block] = block
		edits = append(edits, edit)
	}

	if len(edits) == 0 {
		e.SetCursor(start, false)
		return true
	}

	if start.Block == end.Block && e.Anchor.Block != e.Cursor.Block {
		e.recordBlockDeletion()
	} else {
		e.record(0, time.Time{}, false)
	}
	for _, block := range erased {
		e.keepSeparator(block)
	}
	keepTyping := e.SpeakerTyping && start.Block == end.Block && start.Field == SpeakerField && end.Field == SpeakerField
	e.SpeakerTyping = keepTyping
	e.closeCandidates()
	e.apply(edits...)

	// Only touched, originally nonempty beats can disappear. Checking both
	// editable fields after the field edits keeps all protected spans intact.
	var remove []sourceEdit
	for id := range erased {
		if id == start.Block && (keepStart || start.Block == end.Block) {
			continue
		}
		block, ok := e.block(id)
		if !ok || !erased[id].Line.IsBeat() || !block.Line.IsBeat() || e.structure.protected[block.LineIndex] {
			continue
		}
		speaker, _ := block.Cell(SpeakerField)
		body, _ := block.Cell(BodyField)
		if speaker.Start == speaker.End && body.Start == body.End {
			edit := e.removeBeat(block)
			// A batch of removals owns its own terminating newline, never
			// overlaps another removal at EOF.
			edit.start = block.Line.Start
			if edit.start == 0 && strings.HasPrefix(e.Text, "\ufeff") {
				edit.start = len("\ufeff")
			}
			remove = append(remove, edit)
		}
	}
	startLine := 0
	if block, ok := e.block(start.Block); ok {
		startLine = block.LineIndex
	}
	e.apply(remove...)
	if _, ok := e.positionCell(start); !ok {
		start = e.nearest(startLine)
	}
	e.emptyBeat = 0
	if keepTyping {
		cell, ok := e.positionCell(start)
		e.SpeakerTyping = ok && cell.Start < cell.End
		if e.SpeakerTyping {
			e.candidates(e.Text[cell.Start:cell.End], false)
		}
	}
	e.place(start, false)
	e.markEmpty(e.Cursor.Block)
	return true
}

// selectedFieldEdit trims the field to the selection and validates the resulting source line.
func (e *Editor) selectedFieldEdit(block Block, cell Cell, start, end Position) (sourceEdit, bool) {
	from, to := cell.Start, cell.End
	if block.ID == start.Block && cell.Field == start.Field {
		from += start.Offset
	}
	if block.ID == end.Block && cell.Field == end.Field {
		to = cell.Start + end.Offset
	}
	if !cell.Editable || from == to {
		return sourceEdit{}, false
	}
	switch cell.Field {
	case BodyField:
		return e.bodyEdit(block, from, to, "")
	case SpeakerField:
		if !e.validSpeaker(e.beatSlice(block.LineIndex, cell.Start, from) + e.beatSlice(block.LineIndex, to, cell.End)) {
			return sourceEdit{}, false
		}
	}
	return sourceEdit{start: from, end: to}, true
}

func (e *Editor) keepSeparator(block Block) {
	if e.Mode == ScriptMode {
		delete(e.separators, block.ID)
		return
	}
	if !block.Line.IsBeat() || block.Draft {
		return
	}
	if block.Line.shorthandNarration() {
		// If the edit adds a separator, only its first space is structural.
		e.separators[block.ID] = 1
		return
	}
	start, _ := e.bodyBounds(block.LineIndex)
	colon := block.Line.ContentStart + len(block.Line.Speaker)
	_, size := utf8.DecodeRuneInString(e.beatSlice(block.LineIndex, colon, block.Line.End))
	e.separators[block.ID] = max(0, start-colon-size)
}

func (e *Editor) defaultSeparator() string {
	counts := make(map[string]int)
	var choices []string
	for i, line := range e.Script.Lines {
		if !line.IsBeat() || line.shorthandNarration() {
			continue
		}
		start, _ := e.bodyBounds(i)
		separator := e.Text[line.ContentStart+len(line.Speaker) : start]
		if counts[separator] == 0 {
			choices = append(choices, separator)
		}
		counts[separator]++
	}
	best := ": "
	for _, separator := range choices {
		if counts[separator] > counts[best] {
			best = separator
		}
	}
	return best
}

func (e *Editor) ReplaceWithinCell(start, end int, text string, at time.Time) {
	e.replaceWithinCell(start, end, text, at, false)
}

// CommitWithinCell commits IME text into an explicit range in the active cell.
func (e *Editor) CommitWithinCell(start, end int, text string, at time.Time) {
	if e.pairComposing {
		e.SetComposing("")
	}
	e.replaceWithinCell(start, end, text, at, true)
}

func (e *Editor) replaceWithinCell(start, end int, text string, at time.Time, ime bool) {
	e.CancelDeletionConfirmation()
	if text != "" {
		if _, ok := e.transferAtCursor(); ok {
			e.typeText(text, at, ime)
			return
		}
	}
	cell, ok := e.positionCell(e.Cursor)
	if !ok || !cell.Editable {
		return
	}
	if !ime && start == end && start == e.Cursor.Offset {
		e.typeText(text, at, ime)
		return
	}
	if e.Cursor.Field == SpeakerField && !e.SpeakerTyping && cell.Start != cell.End {
		e.typeText(text, at, ime)
		return
	}
	startPos, endPos := e.Cursor, e.Cursor
	startPos.Offset, endPos.Offset = start, end
	startPos, endPos = e.normalize(startPos), e.normalize(endPos)
	first, last := e.orderedSelection()
	if !ime || first != startPos || last != endPos {
		e.Anchor, e.Cursor = startPos, endPos
	}
	if text == "" {
		e.eraseSelection()
		return
	}
	e.typeText(text, at, ime)
}

func (e *Editor) Type(text string, at time.Time) {
	e.typeText(text, at, false)
}

// CommitText applies committed IME text to the cursor or the active selection.
func (e *Editor) CommitText(text string, at time.Time) {
	if e.pairComposing {
		e.SetComposing("")
	}
	e.typeText(text, at, true)
}

func (e *Editor) typeText(text string, at time.Time, ime bool) {
	text, handled := e.handlePairText(text, at, ime)
	if !handled {
		e.insertText(text, at, false)
	}
}

func (e *Editor) Paste(text string) {
	e.CancelDeletionConfirmation()
	e.materialize()
	e.insertText(text, time.Time{}, true)
}

var optionTextEscapes = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

func (e *Editor) insertText(text string, at time.Time, paste bool) {
	if text == "" {
		return
	}
	if e.Mode == TranslationMode {
		e.insertTranslation(text, at, paste)
		return
	}
	if e.Mode == ScriptMode {
		e.replaceScriptSelection(text, at, !paste)
		return
	}
	if e.Cursor.Block == 0 && len(e.slots) == 0 && e.Mode == Writing {
		e.makeDraft(len(e.Script.Lines), "", 0, -1, SpeakerField)
	}
	e.flowNotice = ""
	if e.insertFlowText(text, at, paste) {
		return
	}
	if !paste {
		if block, ok := e.transferAtCursor(); ok {
			e.editFlow(block, false)
			e.insertFlowText(text, at, false)
			return
		}
	}
	first, last := e.orderedSelection()
	if first.Block != last.Block || first.Field != last.Field {
		e.replaceSelectionInOneUndo(func() {
			e.eraseSelectionKeepingStart(true)
			e.insertText(text, at, paste)
		})
		return
	}
	cell, ok := e.positionCell(e.Cursor)
	if !ok || !cell.Editable {
		return
	}
	block, _ := e.block(e.Cursor.Block)
	if paste && e.Mode == Writing && sourcePaste(text) &&
		(e.Cursor.Field == BodyField || strings.ContainsAny(text, "\r\n")) {
		e.pasteSource(block, text, first.Offset, last.Offset)
		return
	}
	if e.Cursor.Field == SpeakerField {
		if e.Mode == Performance && block.Draft && e.startPerformanceRaw(text, at, paste) {
			return
		}
		e.typeSpeaker(block, cell, text, at, first.Offset, last.Offset)
		return
	}
	if e.Cursor.Field != RawField && e.Cursor.Field != TagField {
		text = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(text)
	}
	if e.Cursor.Field == OptionField && e.optionFieldLanguage(block, cell) != "" {
		text = optionTextEscapes.Replace(text)
	}
	if block.Draft {
		if strings.TrimSpace(text) == "" {
			return
		}
		e.commitDraft("", text, paste, at)
		return
	}
	start, end := cell.Start+first.Offset, cell.Start+last.Offset
	edit := sourceEdit{start: start, end: end, text: text}
	if e.Cursor.Field == BodyField {
		var valid bool
		edit, valid = e.bodyEdit(block, start, end, text)
		if !valid {
			return
		}
	}
	if edit.text == e.beatSlice(block.LineIndex, edit.start, edit.end) {
		e.place(last, false)
		return
	}
	e.record(0, at, !paste && first == last)
	e.keepSeparator(block)
	cursor := first
	e.apply(edit)
	if block.Line.shorthandNarration() && cursor.Field == BodyField || strings.ContainsAny(text, "\r\n") || !e.hasPosition(cursor) {
		e.place(e.positionAt(edit.start+len(edit.text), cursor.Field), false)
	} else {
		cursor.Offset += len(text)
		e.place(cursor, false)
	}
	e.markEmpty(block.ID)
}

func sourcePaste(text string) bool {
	if strings.ContainsAny(text, "\r\n") {
		return true
	}
	line := classifyLine(text, 0, len(text), len(text))
	switch line.Kind {
	case Header, LanguageDeclaration, SpeakerDeclaration, Translation, Command, Option, OptionTranslation, Jump, Call, Return, EndJump, Break, Section:
		return true
	case Attachment:
		return len(line.Tags) > 0
	}
	return false
}

func shorthandSeparator(body string) string {
	body = strings.TrimLeftFunc(body, unicode.IsSpace)
	header, _ := headerDirective(body)
	// A temporary empty beat keeps its translations and tags anchored and
	// lets the normal empty-beat cleanup run when the caret leaves.
	if body == "" || strings.ContainsAny(body, ":：") || header != "" {
		return ": "
	}
	for _, prefix := range [...]string{"#", "*", "+", "->", "=>", "===", ".", "[@", "@", "//"} {
		if strings.HasPrefix(body, prefix) {
			return ": "
		}
	}
	return ""
}

func (e *Editor) bodyEdit(block Block, start, end int, value string) (sourceEdit, bool) {
	edit := sourceEdit{start: start, end: end, text: value}
	if block.Line.shorthandNarration() {
		body := e.beatSlice(block.LineIndex, block.Line.ContentStart, start) + value + e.beatSlice(block.LineIndex, end, block.Line.BodyEnd)
		if separator := shorthandSeparator(body); separator != "" {
			edit.start = block.Line.ContentStart
			edit.text = separator + e.beatSlice(block.LineIndex, edit.start, start) + value
		} else if start == block.Line.ContentStart {
			// Leading spaces in shorthand belong to source indentation.
			// Keep an edit to the body from changing the beat's scope.
			edit.text = strings.TrimLeftFunc(edit.text, unicode.IsSpace)
			if edit.text == "" {
				raw := e.beatSlice(block.LineIndex, block.Line.Start, block.Line.BodyEnd)
				edit.end = block.Line.Start + skipSpace(raw, end-block.Line.Start, len(raw))
			}
		}
	}
	if e.Mode != Writing {
		return edit, true
	}
	return edit, e.validBodyEdit(block, edit.start, edit.end, edit.text)
}

func (e *Editor) validBodyEdit(block Block, start, end int, value string) bool {
	line := block.Line
	raw := e.beatSlice(block.LineIndex, line.Start, start) + value + e.beatSlice(block.LineIndex, end, line.End)
	next := classifyLineWithBareTags(raw, 0, len(raw), len(raw), e.allowsBareStageTag)
	oldTags := line.Tags
	if !next.IsBeat() || len(next.Tags) != len(oldTags) {
		return false
	}
	if e.Mode == Writing {
		oldOpen, oldFound := rawFence(e.beatSlice(block.LineIndex, line.BodyStart, line.BodyEnd), 0)
		newOpen, newFound := rawFence(raw[next.BodyStart:next.BodyEnd], 0)
		if oldOpen != newOpen || oldFound != newFound {
			return false
		}
	}
	if len(oldTags) == 0 {
		return true
	}
	oldStart := oldTags[0].Start
	newStart := next.Tags[0].Start
	return raw[newStart:] == e.beatSlice(block.LineIndex, oldStart, line.End)
}

func (e *Editor) speakerEdit(block Block, start, end int, id string) sourceEdit {
	if block.Line.shorthandNarration() {
		e.separators[block.ID] = 1
		id += ": "
	}
	return sourceEdit{start: start, end: end, text: id}
}

func (e *Editor) hasPosition(position Position) bool {
	_, ok := e.positionCell(position)
	return ok
}

func (e *Editor) positionAt(absolute int, preferred Field) Position {
	line := 0
	if o := e.overlay; o != nil {
		if absolute >= o.baseStart && absolute <= o.baseStart+len(o.raw) {
			line = o.lineIndex
		} else {
			e.materialize()
			line = max(0, sort.Search(len(e.Script.Lines), func(i int) bool { return e.Script.Lines[i].Start > absolute })-1)
		}
	} else {
		line = max(0, sort.Search(len(e.Script.Lines), func(i int) bool { return e.Script.Lines[i].Start > absolute })-1)
	}
	block, ok := e.block(e.ids[line])
	if !ok {
		return e.nearest(line)
	}
	if cell, exists := block.Cell(preferred); exists && cell.Start <= absolute && absolute <= cell.End {
		return Position{Block: block.ID, Field: preferred, Offset: absolute - cell.Start}
	}
	for _, cell := range block.Fields {
		if absolute <= cell.End {
			return e.normalize(Position{Block: block.ID, Field: cell.Field, Offset: absolute - cell.Start})
		}
	}
	if len(block.Fields) > 0 {
		return e.atEnd(Position{Block: block.ID, Field: block.Fields[len(block.Fields)-1].Field})
	}
	return e.nearest(line)
}

func (e *Editor) typeSpeaker(block Block, cell Cell, text string, at time.Time, from, to int) {
	var after string
	enter := false
	if i := strings.IndexAny(text, ":："); i >= 0 {
		_, size := utf8.DecodeRuneInString(text[i:])
		text, after, enter = text[:i], text[i+size:], true
	}
	text = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, text)
	if text != "" {
		raw := e.beatSlice(block.LineIndex, cell.Start, cell.End)
		size := len(text)
		if e.SpeakerTyping {
			text = raw[:from] + text + raw[to:]
			size += from
		}
		if e.validSpeaker(text) {
			e.SpeakerTyping = true
			if block.Draft {
				e.commitDraft(text, "", false, at)
			} else if raw != text {
				e.record(0, at, true)
				e.keepSeparator(block)
				e.apply(e.speakerEdit(block, cell.Start, cell.End, text))
				e.place(Position{Block: block.ID, Field: SpeakerField, Offset: size}, false)
			}
			e.markEmpty(block.ID)
			e.candidates(text, false)
		}
	}
	if enter {
		e.finishSpeaker("", true)
		e.SetCursor(Position{Block: e.Cursor.Block, Field: BodyField}, false)
		if after != "" {
			e.Type(after, at)
		}
	}
}
