package ktory

import (
	"sort"
	"strings"
)

type Key uint8

const (
	Enter Key = iota + 1
	Tab
	Backspace
	Left
	Right
)

// KeyInput uses byte offsets into the original script. AutoStart is the start
// of the beat whose speaker was automatically filled, or -1.
type KeyInput struct {
	Key                       Key
	Shift, Composing, Writing bool
	Anchor, Cursor, AutoStart int
}

// KeyEdit is a single undoable replacement followed by a caret position.
// Start == -1 signifies a caret movement without a document change.
type KeyEdit struct {
	Start, End        int
	Text              string
	Cursor, AutoStart int
}

// EditKey handles script-specific keys. A false result leaves the event to
// the native editor, including ordinary movement within the visible body.
func EditKey(text string, script Script, input KeyInput) (KeyEdit, bool) {
	lines := script.Lines
	if input.Composing || len(lines) == 0 {
		return KeyEdit{}, false
	}
	if input.Key == Left || input.Key == Right {
		return moveCaret(lines, input)
	}
	if input.Anchor != input.Cursor {
		return KeyEdit{}, false
	}
	index := lineAt(lines, input.Cursor)
	line := lines[index]
	switch input.Key {
	case Enter:
		if input.Shift {
			if line.Owner >= 0 && lines[line.Owner].IsBeat() {
				index = line.Owner
			}
			return insertBeat(text, lines, index, ""), true
		}
		if line.Kind == Dialogue && input.Cursor == line.BodyEnd {
			speaker := line.Speaker
			if previous := previousBeat(lines, index); previous >= 0 && lines[previous].Kind == Dialogue {
				speaker = lines[previous].Speaker
			}
			return insertBeat(text, lines, index, speaker), true
		}
	case Tab:
		if line.Kind == Dialogue && line.Start == input.AutoStart && bodyEmpty(text, line) && len(script.Speakers) != 0 {
			return cycleSpeaker(script.Speakers, line, input.Shift), true
		}
	case Backspace:
		if !input.Shift && line.IsBeat() {
			if bodyEmpty(text, line) {
				return deleteBeat(text, lines, index), true
			}
			if input.Cursor <= line.BodyStart {
				return KeyEdit{Start: -1, Cursor: line.BodyStart, AutoStart: input.AutoStart}, true
			}
		}
	}
	return KeyEdit{}, false
}

func lineAt(lines []Line, position int) int {
	return max(0, sort.Search(len(lines), func(i int) bool { return lines[i].Start > position })-1)
}

func previousBeat(lines []Line, index int) int {
	for i := index - 1; i >= 0; i-- {
		if lines[i].IsBeat() {
			return i
		}
	}
	return -1
}

func lastBeatLine(lines []Line, index int) int {
	last := index
	for i := index + 1; i < len(lines); i++ {
		line := lines[i]
		if line.Kind == Blank {
			continue
		}
		if line.Owner != index || (line.Kind != Translation && line.Kind != Attachment) {
			break
		}
		last = i
	}
	return last
}

func bodyEmpty(text string, line Line) bool {
	return strings.TrimSpace(text[line.BodyStart:line.BodyEnd]) == ""
}

func insertBeat(text string, lines []Line, index int, speaker string) KeyEdit {
	line := lines[index]
	lastIndex := lastBeatLine(lines, index)
	last := lines[lastIndex]
	separator := ": "
	if line.IsBeat() {
		separator = text[line.ContentStart+len(line.Speaker) : line.BodyStart]
	}
	eol := text[last.End:last.Next]
	if eol == "" {
		// An insertion at EOF should use the nearest line's terminator.
		if lastIndex > 0 {
			before := lines[lastIndex-1]
			eol = text[before.End:before.Next]
		}
		if eol == "" {
			eol = "\n"
		}
	}
	indent := text[line.Start:line.ContentStart]
	indent = strings.TrimPrefix(indent, "\ufeff")
	insert := eol + indent + speaker + separator
	autoStart := -1
	if speaker != "" {
		autoStart = last.End + len(eol)
	}
	return KeyEdit{Start: last.End, End: last.End, Text: insert, Cursor: last.End + len(insert), AutoStart: autoStart}
}

func cycleSpeaker(speakers []Speaker, line Line, reverse bool) KeyEdit {
	step, next := 1, 0
	if reverse {
		step, next = -1, len(speakers)-1
	}
	for i, speaker := range speakers {
		if speaker.ID == line.Speaker {
			next = (i + step + len(speakers)) % len(speakers)
			break
		}
	}
	id := speakers[next].ID
	if id == line.Speaker {
		return KeyEdit{Start: -1, Cursor: line.BodyStart, AutoStart: line.Start}
	}
	return KeyEdit{
		Start: line.ContentStart, End: line.ContentStart + len(line.Speaker), Text: id,
		Cursor: line.BodyStart + len(id) - len(line.Speaker), AutoStart: line.Start,
	}
}

func deleteBeat(text string, lines []Line, index int) KeyEdit {
	line := lines[index]
	lastIndex := lastBeatLine(lines, index)
	last := lines[lastIndex]
	start := line.Start
	switch {
	case start == 0 && strings.HasPrefix(text, "\ufeff"):
		start = len("\ufeff")
	case index > 0 && last.End == len(text):
		start = lines[index-1].End
	}
	cursor := start
	if previous := previousBeat(lines, index); previous >= 0 {
		cursor = lines[previous].BodyEnd
	} else {
		for i := lastIndex + 1; i < len(lines); i++ {
			if lines[i].IsBeat() {
				cursor = lines[i].BodyStart - (last.Next - start)
				break
			}
		}
	}
	return KeyEdit{Start: start, End: last.Next, Cursor: cursor, AutoStart: -1}
}

func visibleBounds(line Line, writing bool) (start, end int) {
	switch line.Kind {
	case Dialogue, Narration:
		if !writing {
			return line.BodyStart, line.End
		}
		return line.BodyStart, line.BodyEnd
	case Option, Jump, Section, Translation, OptionTranslation, Command, Attachment:
		return line.BodyStart, line.BodyEnd
	case Blank:
		return line.End, line.End
	default:
		return line.Start, line.End
	}
}

func moveCaret(lines []Line, input KeyInput) (KeyEdit, bool) {
	cursor := input.Cursor
	step := 1
	if input.Key == Left {
		step = -1
	}
	collapse := !input.Shift && input.Anchor != cursor
	if collapse {
		if step < 0 {
			cursor = min(cursor, input.Anchor)
		} else {
			cursor = max(cursor, input.Anchor)
		}
	}
	index := lineAt(lines, cursor)
	line := lines[index]
	start, end := visibleBounds(line, input.Writing)
	visible := func(line Line) bool { return !input.Writing || !line.HiddenInWriting() }
	move := func(position int) (KeyEdit, bool) {
		return KeyEdit{Start: -1, Cursor: position, AutoStart: input.AutoStart}, true
	}
	if visible(line) {
		if collapse && start <= cursor && cursor <= end {
			return move(cursor)
		}
		if step < 0 && cursor > start {
			if cursor > end {
				return move(end)
			}
			return KeyEdit{}, false
		}
		if step > 0 && cursor < end {
			if cursor < start {
				return move(start)
			}
			return KeyEdit{}, false
		}
	}
	for i := index + step; 0 <= i && i < len(lines); i += step {
		// A blank line only has height when it contains the caret.
		if visible(lines[i]) && lines[i].Kind != Blank {
			start, end := visibleBounds(lines[i], input.Writing)
			if step < 0 {
				return move(end)
			}
			return move(start)
		}
	}
	if visible(line) {
		if step < 0 {
			return move(start)
		}
		return move(end)
	}
	for i := index - step; 0 <= i && i < len(lines); i -= step {
		if visible(lines[i]) && lines[i].Kind != Blank {
			start, end := visibleBounds(lines[i], input.Writing)
			if step < 0 {
				return move(start)
			}
			return move(end)
		}
	}
	return KeyEdit{}, false
}
