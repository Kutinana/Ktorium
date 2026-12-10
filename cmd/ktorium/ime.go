package main

import (
	"runtime"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

// The native client sees one editable cell in UTF-16. Marked text overlays
// that cell, so composition neither changes the source nor adds undo entries.
type textClient struct {
	lab    *lab
	marked *markedText
}

type cellRange struct {
	start, end int
}

type markedText struct {
	base        string
	replace     cellRange
	text        string
	selection   cellRange // Byte offsets within text.
	replaceCell bool      // The input method named a range explicitly.
}

var _ ui.TextInputClient = (*textClient)(nil)
var _ ui.TextInputSelectionSetter = (*textClient)(nil)
var _ ui.TextInputScopeProvider = (*textClient)(nil)

func (c *textClient) eventTime() time.Time {
	if !c.lab.textEventTime.IsZero() {
		at := c.lab.textEventTime
		c.lab.textEventTime = time.Time{}
		return at
	}
	if c.lab.window != nil {
		return time.Now()
	}
	return c.lab.now
}

func (c *textClient) InputScope() ui.TextInputScope {
	if c.lab.doc.Editor.Cursor.Field == ktory.SpeakerField && c.lab.files.state.Settings.SpeakerEnglishInput {
		return ui.InputScopeAlphanumericHalfWidth
	}
	return ui.InputScopeDefault
}

func (c *textClient) atTransferStop() bool {
	e := c.lab.doc.Editor
	block, ok := e.CursorBlock()
	return ok && e.Mode == ktory.Writing && e.Cursor.Field == ktory.StopField && block.Line.IsTransfer()
}

func (c *textClient) cellText() (string, bool) {
	cell, ok := c.lab.currentCell()
	if !ok || !cell.Editable {
		return "", false
	}
	return cell.Text, true
}

func (c *textClient) atomicSpeaker() bool {
	e := c.lab.doc.Editor
	return e.Cursor.Field == ktory.SpeakerField && !e.SpeakerTyping
}

func (c *textClient) toDisplayOffset(offset, displayLength int) int {
	if c.atomicSpeaker() && offset > 0 {
		return displayLength
	}
	return min(max(0, offset), displayLength)
}

func (c *textClient) toSourceRange(r cellRange) cellRange {
	if c.atomicSpeaker() {
		if cell, ok := c.lab.currentCell(); ok {
			size := cell.End - cell.Start
			if r.start != r.end {
				return cellRange{0, size}
			}
			if r.start > 0 {
				return cellRange{size, size}
			}
		}
	}
	return r
}

func nativeRange(value string, r cellRange) ui.TextInputRange {
	return ui.TextInputRange{Start: ui.UTF16Len(value[:r.start]), End: ui.UTF16Len(value[:r.end])}
}

func byteRange(value string, r ui.TextInputRange) cellRange {
	start := ui.UTF16ByteOffset(value, r.Start)
	return cellRange{start, max(start, ui.UTF16ByteOffset(value, r.End))}
}

func (c *textClient) composedText() string {
	if mark := c.marked; mark != nil {
		return mark.base[:mark.replace.start] + mark.text + mark.base[mark.replace.end:]
	}
	value, _ := c.cellText()
	return value
}

func (c *textClient) TextForRange(r ui.TextInputRange) (string, ui.TextInputRange) {
	value := c.composedText()
	b := byteRange(value, r)
	return value[b.start:b.end], nativeRange(value, b)
}

func (c *textClient) selectionBytes(length int) (cellRange, bool) {
	e := c.lab.doc.Editor
	caret := c.toDisplayOffset(e.Cursor.Offset, length)
	anchor := caret
	if e.Anchor.Block == e.Cursor.Block && e.Anchor.Field == e.Cursor.Field {
		anchor = c.toDisplayOffset(e.Anchor.Offset, length)
	}
	return cellRange{min(anchor, caret), max(anchor, caret)}, caret < anchor
}

func (c *textClient) Selection() ui.TextInputSelection {
	value := c.composedText()
	if mark := c.marked; mark != nil {
		return ui.TextInputSelection{Range: nativeRange(value, cellRange{
			mark.replace.start + mark.selection.start, mark.replace.start + mark.selection.end,
		})}
	}
	r, reversed := c.selectionBytes(len(value))
	return ui.TextInputSelection{Range: nativeRange(value, r), Reversed: reversed}
}

func (c *textClient) MarkedRange() (ui.TextInputRange, bool) {
	if mark := c.marked; mark != nil {
		start := ui.UTF16Len(mark.base[:mark.replace.start])
		return ui.TextInputRange{Start: start, End: start + ui.UTF16Len(mark.text)}, true
	}
	return ui.TextInputRange{}, false
}

func (c *textClient) SetMarkedText(replace *ui.TextInputRange, text string, selection ui.TextInputRange) {
	at := c.eventTime()
	e := c.lab.doc.Editor
	if text == "" {
		c.marked = nil
		e.SetComposing("")
		return
	}
	e.CancelDeletionConfirmation()
	if c.marked == nil {
		value, ok := c.cellText()
		if !ok && e.Cursor.Block != 0 && !c.atTransferStop() {
			return
		}
		r, _ := c.selectionBytes(len(value))
		if replace != nil {
			r = byteRange(value, *replace)
		}
		if c.atomicSpeaker() {
			r = cellRange{0, len(value)}
		}
		c.marked = &markedText{base: value, replace: r, replaceCell: replace != nil}
	}
	c.marked.text, c.marked.selection = text, byteRange(text, selection)
	e.SetComposing(text)
	c.lab.paper.verticalSet = false
	c.lab.paper.userAction(at, true)
}

func (c *textClient) ReplaceText(replace *ui.TextInputRange, text string) {
	defer c.lab.recovery.recoverPanic("editor input")
	// On Windows, WM_CHAR comes through the paper's InputText observer.
	// IMM results go directly to the native client, even without preedit.
	nativeIME := runtime.GOOS == "windows" && c.lab.textEventTime.IsZero()
	at := c.eventTime()
	e := c.lab.doc.Editor
	e.CancelDeletionConfirmation()
	value, ok := c.cellText()
	if !ok && e.Cursor.Block != 0 && !c.atTransferStop() {
		return
	}
	mark := c.marked
	c.marked = nil
	before := len(e.Text)
	switch {
	case mark != nil && mark.replaceCell:
		r := c.toSourceRange(mark.replace)
		e.CommitWithinCell(r.start, r.end, text, at)
	case mark == nil && replace != nil:
		r := c.toSourceRange(byteRange(value, *replace))
		if nativeIME {
			e.CommitWithinCell(r.start, r.end, text, at)
		} else {
			e.ReplaceWithinCell(r.start, r.end, text, at)
		}
	case text == "\n" || text == "\r":
		if mark != nil {
			e.SetComposing("")
		}
		e.Handle(ktory.KeyInput{Key: ktory.Enter, At: at})
	case mark != nil || nativeIME:
		e.CommitText(text, at)
	case e.Mode == ktory.Performance && c.lab.stagingTyped(text, at):
	default:
		e.Type(text, at)
	}
	if mark != nil || nativeIME {
		c.lab.stagingCommittedText(text, len(e.Text)-before, at)
	}
	c.lab.paper.verticalSet = false
	c.lab.paper.userAction(at, true)
}

func (c *textClient) UnmarkText() {
	if c.marked != nil {
		c.ReplaceText(nil, c.marked.text)
	}
}

func (c *textClient) SetTextSelection(r ui.TextInputRange) {
	if c.marked != nil {
		return
	}
	value, ok := c.cellText()
	if !ok {
		return
	}
	b := c.toSourceRange(byteRange(value, r))
	lo, hi := c.lab.doc.Editor.Cursor, c.lab.doc.Editor.Cursor
	lo.Offset, hi.Offset = b.start, b.end
	c.lab.doc.Editor.SetCursor(lo, false)
	c.lab.doc.Editor.SetCursor(hi, true)
	c.lab.paper.userAction(c.lab.now, false)
}

func (c *textClient) preedit() paperPreedit {
	if mark := c.marked; mark != nil {
		r := c.toSourceRange(mark.replace)
		return paperPreedit{Text: mark.text, Start: r.start, End: r.end, Caret: mark.selection.end}
	}
	return paperPreedit{}
}

func (c *textClient) BoundsForRange(r ui.TextInputRange) (ui.Rect, ui.TextInputRange, bool) {
	value := c.composedText()
	b := byteRange(value, r)
	first, ok := c.boundary(b.start)
	if !ok {
		return ui.Rect{}, r, false
	}
	if b.start != b.end {
		if last, found := c.boundary(b.end); found && last.Y == first.Y {
			left := min(first.X, last.X)
			first.W = max(first.W, max(first.X, last.X)-left)
			first.X = left
		} else {
			b.end = b.start
		}
	}
	return first, nativeRange(value, b), true
}

func (c *textClient) boundary(offset int) (ui.Rect, bool) {
	if mark := c.marked; mark != nil {
		start, end := mark.replace.start, mark.replace.start+len(mark.text)
		switch {
		case offset >= start && offset <= end:
			if rect, ok := c.lab.paper.preeditCaret(offset - start); ok {
				return rect, true
			}
			offset = start
		case offset > end:
			offset = mark.replace.end + offset - end
		}
	}
	pos := c.lab.doc.Editor.Cursor
	pos.Offset = c.toSourceRange(cellRange{offset, offset}).start
	return c.lab.paper.caret(pos)
}

func (c *textClient) IndexForPoint(point ui.Point) (int, bool) {
	if c.marked != nil {
		if offset, ok := c.lab.paper.preeditIndexAt(point.X, point.Y); ok {
			value := c.composedText()
			return ui.UTF16Len(value[:min(offset, len(value))]), true
		}
		return 0, false
	}
	pos, ok := c.lab.paper.hit(point.X, point.Y)
	cursor := c.lab.doc.Editor.Cursor
	if !ok || pos.Block != cursor.Block || pos.Field != cursor.Field {
		return 0, false
	}
	value, ok := c.cellText()
	return ui.UTF16Len(value[:c.toDisplayOffset(pos.Offset, len(value))]), ok
}
