package ktory

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

func choiceLoop(source string, line Line) (bool, int) {
	for _, tag := range line.Tags[1:] {
		if !strings.EqualFold(tag.Name, "loop") {
			continue
		}
		args := source[tag.Start+len(".loop") : tag.End]
		if len(args) < 2 {
			return true, 0
		}
		value := strings.TrimSpace(args[1 : len(args)-1])
		if name, count, named := strings.Cut(value, "="); named {
			if !strings.EqualFold(strings.TrimSpace(name), "count") {
				return true, 0
			}
			value = strings.TrimSpace(count)
		}
		// Core accepts numeric literals that represent an integer. Explicit
		// counts at or below one keep its execute-once behavior.
		if n, err := strconv.ParseFloat(value, 64); err == nil && n >= -1<<31 && n <= 1<<31-1 && n == float64(int(n)) {
			return true, max(1, int(n))
		}
		return true, 0
	}
	return false, 0
}

func (e *Editor) inChoiceLoop(option int) bool {
	for option >= 0 {
		choice := e.structure.options[option]
		if choice.group < 0 {
			break
		}
		group := e.structure.groups[choice.group]
		if group.loop {
			return true
		}
		option = e.structure.optionAt[group.start]
	}
	return false
}

type choiceFlags struct {
	loop, repeat bool
}

// ChoiceToggles reports the nearest group and option at the writing cursor.
func (e *Editor) ChoiceToggles() (available, loop, repeat bool) {
	if e.Mode != Writing {
		return false, false, false
	}
	if e.choiceInput() && e.flow.choiceID != 0 {
		return true, e.flow.loop, e.flow.repeat
	}
	option, group := e.choiceAtCursor()
	if group < 0 {
		return false, false, false
	}
	line := e.Script.Lines[option]
	repeat = e.Text[line.ContentStart] == '+'
	if e.choiceInput() {
		repeat = e.flow.repeat
	}
	return true, e.structure.groups[group].loop, repeat
}

func (e *Editor) choiceAtCursor() (option, group int) {
	option = -1
	if block, ok := e.CursorBlock(); ok {
		if block.Draft {
			option = e.draft.option
		} else {
			option = e.structure.optionAt[block.LineIndex]
		}
	}
	if choice, ok := e.structure.options[option]; ok {
		return option, choice.group
	}
	return -1, -1
}

func (e *Editor) ToggleChoiceLoop() bool {
	available, loop, _ := e.ChoiceToggles()
	if !available {
		return false
	}
	if e.choiceInput() && e.flow.choiceID != 0 {
		e.recordChoiceToggle(true)
		e.flow.loop = !loop
		e.project()
		return true
	}
	_, group := e.choiceAtCursor()
	line := e.Script.Lines[e.structure.groups[group].start]
	var edits []sourceEdit
	if loop {
		for _, tag := range line.Tags[1:] {
			if strings.EqualFold(tag.Name, "loop") {
				edits = append(edits, sourceEdit{start: tag.Start, end: tag.End})
			}
		}
	} else {
		at := line.Tags[len(line.Tags)-1].End
		edits = append(edits, sourceEdit{start: at, end: at, text: ".loop"})
	}
	e.recordChoiceToggle(false)
	e.applyChoiceEdits(edits...)
	return true
}

func (e *Editor) ToggleRepeatOption() bool {
	available, _, repeat := e.ChoiceToggles()
	if !available {
		return false
	}
	if e.choiceInput() {
		e.recordChoiceToggle(true)
		e.flow.repeat = !repeat
		e.project()
		return true
	}
	option, _ := e.choiceAtCursor()
	at := e.Script.Lines[option].ContentStart
	marker := "+"
	if repeat {
		marker = "*"
	}
	e.recordChoiceToggle(false)
	e.applyChoiceEdits(sourceEdit{start: at, end: at + 1, text: marker})
	return true
}

func (e *Editor) applyChoiceEdits(edits ...sourceEdit) {
	// Toggle edits never change line indexes. Keep the draft's byte offset
	// in sync when the choice header gets longer or shorter.
	adjust := func(d *draftBeat) {
		if d == nil {
			return
		}
		at := d.at
		for _, edit := range edits {
			if edit.end <= at {
				d.at += len(edit.text) - (edit.end - edit.start)
			}
		}
	}
	adjust(e.draft)
	if e.flow != nil && e.flow.origin != e.draft {
		adjust(e.flow.origin)
	}
	e.apply(edits...)
}

type choiceUndo struct {
	draft draftBeat
	flags choiceFlags
	only  bool
}

func (e *Editor) recordChoiceToggle(temporary bool) {
	e.CancelDeletionConfirmation()
	e.record(0, time.Time{}, false)
	if e.choiceInput() {
		e.past[len(e.past)-1].choice = e.choiceUndoState(temporary)
	}
}

func (e *Editor) choiceUndoState(temporary bool) *choiceUndo {
	return &choiceUndo{draft: *e.draft, flags: e.flow.choiceFlags, only: temporary}
}

func (e *Editor) activeChoiceUndo(history []editorState) bool {
	if !e.choiceInput() || len(history) == 0 {
		return false
	}
	state := history[len(history)-1].choice
	return state != nil && state.draft.id == e.flow.id
}

func (e *Editor) finishChoiceUndo(id int) {
	// Pending-only toggles belong to the draft. After it leaves the paper,
	// undo only the actual source changes, including any saved group toggle.
	clean := func(history []editorState) []editorState {
		history = slices.DeleteFunc(history, func(state editorState) bool {
			return state.choice != nil && state.choice.draft.id == id && state.choice.only
		})
		for i := range history {
			if state := history[i].choice; state != nil && state.draft.id == id {
				history[i].choice = nil
			}
		}
		return history
	}
	e.past, e.future = clean(e.past), clean(e.future)
}

func (e *Editor) restoreChoiceUndo(from, to *[]editorState) bool {
	last := len(*from) - 1
	state := (*from)[last]
	current := e.state()
	current.choice = e.choiceUndoState(state.choice.only)
	*to = limitEditorHistory(append(*to, current))
	(*from)[last] = editorState{}
	*from = (*from)[:last]
	// Keep the author's live option text and selection while undoing its
	// style, even if they typed more text after toggling.
	cursor, anchor := e.Cursor, e.Anchor
	flow := e.flow
	e.flow = nil
	e.restore(state)
	draft := state.choice.draft
	e.draft, e.flow = &draft, flow
	flow.origin, flow.choiceFlags = &draft, state.choice.flags
	e.project()
	e.Cursor, e.Anchor = cursor, anchor
	return true
}
