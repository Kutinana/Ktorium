package ktory

import "unsafe"

const (
	editorHistorySteps = 500
	editorHistoryBytes = 32 << 20
)

func (e *Editor) recordPast(state editorState) {
	e.past = append(e.past, state)
	if !e.replacingSelection {
		e.past = limitEditorHistory(e.past)
	}
}

// Limit each stack by steps and estimated snapshot storage. A single large
// snapshot remains undoable. Clear discarded entries so the backing slice
// doesn't keep their strings, line IDs or maps alive.
func limitEditorHistory(history []editorState) []editorState {
	if len(history) < 2 {
		return history
	}
	first := len(history) - 1
	remaining := editorHistoryBytes - history[first].estimatedBytes()
	for first > 0 && len(history)-first < editorHistorySteps {
		remaining -= history[first-1].estimatedBytes()
		if remaining < 0 {
			break
		}
		first--
	}
	if first == 0 {
		return history
	}
	kept := copy(history, history[first:])
	clear(history[kept:])
	return history[:kept]
}

func (s editorState) estimatedBytes() int {
	const word = int(unsafe.Sizeof(int(0)))
	// Count shared text once per snapshot for a conservative storage budget.
	// The map estimate allows for keys, values and unused slots.
	size := int(unsafe.Sizeof(s)) + len(s.text) + cap(s.ids)*word + len(s.separators)*4*word
	if saved := s.blockDeletion; saved != nil && saved.flow != nil {
		size += len(saved.flow.text)
	}
	return size
}
