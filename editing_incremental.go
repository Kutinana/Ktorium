package ktory

import (
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
)

// UseLiveProjection gives a single-owner client live line, tag and field ranges.
// Acquire them again after an editor command. Views acquired before the first call
// keep their original storage. Text remains an immutable version of the source.
func (e *Editor) UseLiveProjection() {
	if e.liveProjection {
		return
	}
	e.Script.Lines = slices.Clone(e.Script.Lines)
	e.Blocks = slices.Clone(e.Blocks)
	cloneLineTags(e.Script.Lines, 0)
	e.cloneBlockFields(0)
	e.liveProjection = true
}

// beatOverlay buffers consecutive edits to a single ordinary beat when
// liveProjection is enabled, deferring full-manuscript string concatenation
// and trailing source-range shifts until a flush boundary.
type beatOverlay struct {
	base       string
	lineIndex  int
	blockIndex int
	blockID    int
	baseStart  int
	baseEnd    int
	raw        string
	shift      int
}

func (e *Editor) materialize() {
	o := e.overlay
	if o == nil {
		return
	}
	e.overlay = nil
	if o.raw != o.base[o.baseStart:o.baseEnd] {
		e.Text = o.base[:o.baseStart] + o.raw + o.base[o.baseEnd:]
	}
	if o.shift != 0 {
		shiftSourceRanges(e.Script.Lines[o.lineIndex+1:], e.Blocks[o.blockIndex+1:], o.shift)
	}
	if e.textPatchObserver != nil {
		e.textPatchObserver(TextPatch{Base: e.Text})
	}
}

// applyBeatEdit reclassifies one ordinary beat while retaining the parser's
// context. Edits to declarations, options, raw spans and temporary input use
// the complete parse because they can change the interpretation of other lines.
func (e *Editor) applyBeatEdit(edit sourceEdit) bool {
	if e.Mode == TranslationMode || e.draft != nil || e.flow != nil || e.performanceRaw != 0 ||
		e.projectedSpeaker != e.speakerProjectionBlock() || edit.beforeLine || edit.dropID != 0 || edit.newID != 0 ||
		strings.ContainsAny(edit.text, "\r\n") {
		return false
	}
	lines := e.Script.Lines
	var index, blockIndex int
	var before Line
	var beforeRaw string
	if o := e.overlay; o != nil {
		cand := lines[o.lineIndex]
		if edit.start >= cand.Start && edit.end <= cand.End {
			index, blockIndex = o.lineIndex, o.blockIndex
			before = cand
			beforeRaw = o.raw
		} else {
			e.materialize()
			lines = e.Script.Lines
		}
	}
	if e.overlay == nil {
		index = sort.Search(len(lines), func(i int) bool { return lines[i].Start > edit.start }) - 1
		if index < 0 {
			return false
		}
		before = lines[index]
		if !before.IsBeat() || before.Multiline || edit.end > before.End {
			return false
		}
		var projected bool
		blockIndex, projected = e.blockIndex[e.ids[index]]
		if !projected {
			return false
		}
		beforeRaw = e.Text[before.Start:before.End]
	} else if !before.IsBeat() || before.Multiline || edit.end > before.End {
		return false
	}

	relStart, relEnd := edit.start-before.Start, edit.end-before.Start
	raw := beforeRaw[:relStart] + edit.text + beforeRaw[relEnd:]
	line := classifyLineWithBareTags(raw, 0, len(raw), len(raw), e.allowsBareStageTag)
	if line.Kind != before.Kind || line.Indent != before.Indent || line.Speaker != before.Speaker ||
		line.shorthandNarration() != before.shorthandNarration() || len(line.Tags) != len(before.Tags) {
		return false
	}
	// Only the real beginning of a script can hide a BOM from classification.
	if before.Start != 0 && strings.HasPrefix(raw, "\ufeff") {
		return false
	}
	if len(line.Tags) > 0 && raw[line.Tags[0].Start:] != beforeRaw[before.Tags[0].Start-before.Start:] {
		return false
	}
	if _, fence := rawFence(raw[line.BodyStart:line.BodyEnd], 0); fence {
		return false
	}
	if index > 0 && strings.HasPrefix(raw[line.ContentStart:], "[") {
		parent := lines[index-1]
		// The full parser can promote this form to a separate option label.
		if parent.Kind == Option && parent.BodyStart == parent.BodyEnd && line.Indent > parent.Indent {
			return false
		}
	}
	shift := len(raw) - (before.End - before.Start)
	words := beatWordCountRaw(beforeRaw, zeroBasedLine(before))
	newWords := beatWordCountRaw(raw, line)
	line.move(before.Start)
	line.Next = before.Next + shift
	line.Depth, line.Owner = before.Depth, before.Owner
	line.Section, line.SectionStart, line.OriginalLocale = before.Section, before.SectionStart, before.OriginalLocale

	if e.liveProjection {
		if e.overlay == nil {
			e.overlay = &beatOverlay{
				base:       e.Text,
				lineIndex:  index,
				blockIndex: blockIndex,
				blockID:    e.ids[index],
				baseStart:  before.Start,
				baseEnd:    before.End,
				raw:        raw,
				shift:      shift,
			}
		} else {
			e.overlay.raw = raw
			e.overlay.shift += shift
		}
		e.textRevision++
		lines[index] = line
		e.Script.WordCount += newWords - words
		block := &e.Blocks[blockIndex]
		block.Line = line
		if e.Mode == ScriptMode {
			block.Fields = []Cell{{Field: RawField, Start: line.Start, End: line.End, Text: raw, Editable: true}}
		} else {
			e.projectBeatFields(block)
			// Keep the edited line's compact storage. Otherwise each dirty
			// line would retain its own historical copy of the manuscript.
			for i := range block.Fields {
				cell := &block.Fields[i]
				if cell.Field != SpeakerField || e.projectedSpeaker == block.ID {
					cell.Text = raw[cell.Start-line.Start : cell.End-line.Start]
				}
			}
		}
		e.projectionRevision++
		e.localProjectionBlock = block.ID
		if e.textPatchObserver != nil {
			o := e.overlay
			e.textPatchObserver(TextPatch{Base: o.base, Start: o.baseStart, End: o.baseEnd, Text: o.raw, HasPatch: true})
		}
		if e.textObserver != nil {
			e.textObserver(e.currentTextPatch().Materialize())
		}
		return true
	}

	e.setText(e.Text[:edit.start] + edit.text + e.Text[edit.end:])
	// A standalone editor can have readers holding an earlier Script.
	lines = slices.Clone(lines)
	e.Script.Lines = lines
	if shift != 0 {
		cloneLineTags(lines, index+1)
		e.cloneBlockFields(blockIndex + 1)
	}
	lines[index] = line
	if shift != 0 {
		shiftSourceRanges(lines[index+1:], e.Blocks[blockIndex+1:], shift)
	}
	e.Script.WordCount += newWords - words
	block := &e.Blocks[blockIndex]
	block.Line = line
	if e.Mode == ScriptMode {
		block.Fields = []Cell{{Field: RawField, Start: line.Start, End: line.End, Text: raw, Editable: true}}
	} else {
		e.projectBeatFields(block)
		// Keep the edited line's compact storage. Otherwise each dirty
		// line would retain its own historical copy of the manuscript.
		for i := range block.Fields {
			cell := &block.Fields[i]
			if cell.Field != SpeakerField || e.projectedSpeaker == block.ID {
				cell.Text = raw[cell.Start-line.Start : cell.End-line.Start]
			}
		}
	}
	e.projectionRevision++
	e.localProjectionBlock = block.ID
	return true
}

func zeroBasedLine(line Line) Line {
	line.BodyStart -= line.Start
	line.BodyEnd -= line.Start
	line.ContentStart -= line.Start
	line.End -= line.Start
	line.Next -= line.Start
	line.Start = 0
	return line
}

func shiftSourceRanges(lines []Line, blocks []Block, shift int) {
	// At around 8K remaining lines, distributing the writes starts paying
	// for the scheduling cost. Most edits run entirely on the owner thread.
	workers := min(4, runtime.GOMAXPROCS(0))
	if len(lines) < 8192 || workers == 1 {
		moveRangeChunk(lines, blocks, shift)
		return
	}
	var pending sync.WaitGroup
	for remaining := workers; remaining > 1; remaining-- {
		lineCount, blockCount := len(lines)/remaining, len(blocks)/remaining
		lineChunk, blockChunk := lines[:lineCount], blocks[:blockCount]
		lines, blocks = lines[lineCount:], blocks[blockCount:]
		pending.Go(func() { moveRangeChunk(lineChunk, blockChunk, shift) })
	}
	moveRangeChunk(lines, blocks, shift)
	pending.Wait()
}

func moveRangeChunk(lines []Line, blocks []Block, shift int) {
	// Only the source rows move tags. Projected copies share those tags and
	// own their line offsets and cells, so the two partitions are independent.
	for i := range lines {
		lines[i].move(shift)
	}
	for i := range blocks {
		block := &blocks[i]
		if block.Choice != ChoiceEnd {
			block.Line.moveOffsets(shift)
		}
		for j := range block.Fields {
			block.Fields[j].Start += shift
			block.Fields[j].End += shift
		}
	}
}

// Copy offsets in fixed-size chunks. Existing snapshots keep their offsets,
// and edits at different positions cannot retain a manuscript-sized array
// through a single unchanged field or tag.
const projectedOffsetChunk = 256

func cloneLineTags(lines []Line, from int) {
	start := from / projectedOffsetChunk * projectedOffsetChunk
	for start < len(lines) {
		end := min(start+projectedOffsetChunk, len(lines))
		tagCount := 0
		for i := start; i < end; i++ {
			tagCount += len(lines[i].Tags)
		}
		tags := make([]Tag, tagCount)
		for i := start; i < end; i++ {
			line := &lines[i]
			if n := len(line.Tags); n != 0 {
				copy(tags, line.Tags)
				line.Tags, tags = tags[:n:n], tags[n:]
			}
		}
		start = end
	}
}

func (e *Editor) cloneBlockFields(from int) {
	start := from / projectedOffsetChunk * projectedOffsetChunk
	for start < len(e.Blocks) {
		end := min(start+projectedOffsetChunk, len(e.Blocks))
		fieldCount := 0
		for i := start; i < end; i++ {
			fieldCount += len(e.Blocks[i].Fields)
		}
		fields := make([]Cell, fieldCount)
		for i := start; i < end; i++ {
			block := &e.Blocks[i]
			n := len(block.Fields)
			if len(block.Line.Tags) != 0 {
				block.Line.Tags = e.Script.Lines[block.LineIndex].Tags
			}
			if n == 0 {
				continue
			}
			copy(fields, block.Fields)
			block.Fields, fields = fields[:n:n], fields[n:]
		}
		start = end
	}
}

// move updates all byte offsets together. The line's context uses line indexes.
func (line *Line) move(shift int) {
	line.moveOffsets(shift)
	for i := range line.Tags {
		line.Tags[i].Start += shift
		line.Tags[i].End += shift
	}
}

func (line *Line) moveOffsets(shift int) {
	line.Start += shift
	line.End += shift
	line.Next += shift
	line.ContentStart += shift
	line.BodyStart += shift
	line.BodyEnd += shift
}
