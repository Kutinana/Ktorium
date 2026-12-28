package ktory

import (
	"cmp"
	"slices"
	"unicode/utf8"
)

// ScriptSettingsEdit replaces a byte range of the current script source.
// BeforeLine preserves the identity of the line after an insertion. DropLine
// identifies a removed physical line by its one-based number (zero if none).
type ScriptSettingsEdit struct {
	Start, End int
	Text       string
	BeforeLine bool
	DropLine   int
}

// ApplyScriptSettingsEdits applies related changes as one manuscript edit.
func (e *Editor) ApplyScriptSettingsEdits(changes ...ScriptSettingsEdit) bool {
	edits := make([]sourceEdit, 0, len(changes))
	for _, change := range changes {
		edits = append(edits, sourceEdit{start: change.Start, end: change.End, text: change.Text,
			beforeLine: change.BeforeLine, dropID: e.SourceLineID(change.DropLine - 1)})
	}
	return e.applyScriptSettings(edits...)
}

func (e *Editor) applyScriptSettings(edits ...sourceEdit) bool {
	return e.applyScriptSettingsChange(false, edits...)
}

func (e *Editor) applyScriptSettingsChange(restoringSnapshot bool, edits ...sourceEdit) bool {
	slices.SortStableFunc(edits, func(left, right sourceEdit) int { return cmp.Compare(left.start, right.start) })
	previousStart, previousEnd := -1, 0
	changes := edits[:0]
	boundary := func(at int) bool { return at == len(e.Text) || utf8.RuneStart(e.Text[at]) }
	for _, edit := range edits {
		if edit.start < previousEnd || edit.start == previousStart || edit.end < edit.start || edit.end > len(e.Text) ||
			!boundary(edit.start) || !boundary(edit.end) || !utf8.ValidString(edit.text) {
			return false
		}
		previousStart, previousEnd = edit.start, edit.end
		if e.Text[edit.start:edit.end] != edit.text {
			changes = append(changes, edit)
		}
	}
	if len(changes) == 0 {
		return false
	}
	view := e.tableProjection()
	view.apply(changes...)
	e.commitSettingsProjection(view, restoringSnapshot)
	return true
}

func (e *Editor) commitSettingsProjection(view *Editor, restoringSnapshot bool) {
	e.CancelDeletionConfirmation()
	e.commitSourceProjection(view, restoringSnapshot)
	e.past[len(e.past)-1].scriptSettings = true
	e.closeCandidates()
	if _, exists := e.block(e.translationEmpty); !exists {
		e.translationEmpty = 0
	}
}
