package ktory

import (
	"slices"
	"strconv"
	"strings"
)

// ScriptStatistics describes the original text, independently of the active view.
type ScriptStatistics struct {
	Words, Dialogue, Narration, Options int
	Speakers                            []SpeakerStatistics
	Sections                            []SectionStatistics
}

type SpeakerStatistics struct {
	Name       string
	Undeclared bool
	Words      int
	Lines      []int
}

type SectionStatistics struct {
	Name        string
	Words, Line int
}

func (e *Editor) Statistics() ScriptStatistics {
	stats := ScriptStatistics{Words: e.WordCount()}
	sections := make(map[int]int)
	speakers := make(map[string]int)
	declared := make(map[int]ScriptSpeaker)
	declarations, _ := e.speakerSources()
	for _, entry := range declarations {
		for _, occurrence := range entry.usage {
			declared[occurrence.line] = entry.ScriptSpeaker
		}
	}
	for i, line := range e.Script.Lines {
		words := 0
		switch line.Kind {
		case Section:
			sections[i] = len(stats.Sections)
			stats.Sections = append(stats.Sections, SectionStatistics{Name: line.Section, Line: i})
		case Dialogue:
			stats.Dialogue++
			words = beatWordCount(e.Text, e.Script.Lines, i)
			entry, found := declared[i]
			key, name := line.Speaker, line.Speaker
			if found {
				key = "\x00" + strconv.Itoa(entry.Key)
				locale := strings.ToLower(e.Script.Language)
				if locale == "" {
					locale = "zh"
				}
				if display := entry.Names[locale]; display != "" {
					name = display
				} else if entry.Reference != "" {
					name = entry.Reference
				}
			}
			index, ok := speakers[key]
			if !ok {
				index = len(stats.Speakers)
				speakers[key] = index
				stats.Speakers = append(stats.Speakers, SpeakerStatistics{Name: name, Undeclared: !found})
			}
			speaker := &stats.Speakers[index]
			speaker.Words += words
			speaker.Lines = append(speaker.Lines, i)
		case Narration:
			stats.Narration++
			words = beatWordCount(e.Text, e.Script.Lines, i)
		case Option:
			stats.Options++
			words = e.originalOptionWords(i)
		}
		if index, ok := sections[line.SectionStart]; ok {
			stats.Sections[index].Words += words
		}
	}
	slices.SortStableFunc(stats.Speakers, func(a, b SpeakerStatistics) int { return b.Words - a.Words })
	return stats
}

func (e *Editor) originalOptionWords(index int) int {
	if option, ok := e.structure.options[index]; ok {
		if option.textLine < 0 {
			return 0
		}
		text := e.localizedText(&localizedSpan{line: option.textLine, start: option.textStart, end: option.textEnd})
		return countTextWithoutFences(text, 0)
	}
	line := e.Script.Lines[index]
	return storyRunes(e.Text[line.BodyStart:line.BodyEnd])
}

// InsertStageAsset inserts a command after the current beat, including any
// annotations that belong to it. It returns the new physical line index.
func (e *Editor) InsertStageAsset(name, id string) (int, bool) {
	e.FinishWritingInput()
	line, ok := e.CursorBlock()
	index := line.LineIndex
	if ok {
		index = lineOwner(line)
	}
	indent := ""
	lines := e.Script.Lines
	if !ok || index < 0 || !lines[index].IsBeat() && lines[index].Kind != Command {
		index = len(lines) - 1
	} else {
		beat := lines[index]
		indent = strings.TrimPrefix(e.Text[beat.Start:beat.ContentStart], "\ufeff")
		owner := index
		for at := index + 1; at < len(lines); at++ {
			after := lines[at]
			if after.Owner == owner {
				index = at
				continue
			}
			if after.Kind != Blank && !(after.Kind == Header && strings.HasPrefix(e.Text[after.ContentStart:after.End], "//")) {
				break
			}
		}
	}
	value := indent + "#." + name + "(" + portraitLiteral(id, 0) + ")"
	last := lines[index]
	if index == len(lines)-1 && last.Start == last.End {
		return index, e.ApplyScriptSettingsEdits(ScriptSettingsEdit{Start: last.End, End: last.End, Text: value})
	}
	return index + 1, e.applyScriptSettings(e.insertTranslationLine(index, value))
}

func lineOwner(block Block) int {
	if block.Line.Owner >= 0 {
		return block.Line.Owner
	}
	return block.LineIndex
}

// DialoguePortrait finds the current dialogue and any portrait on its closing line.
func (e *Editor) DialoguePortrait() (int, Tag, bool) {
	block, ok := e.CursorBlock()
	if !ok {
		return -1, Tag{}, false
	}
	index := lineOwner(block)
	lines := e.Script.Lines
	if index < 0 || lines[index].Kind != Dialogue {
		return -1, Tag{}, false
	}
	for at := index; at < len(lines); at++ {
		line := lines[at]
		if at != index {
			switch {
			case line.Owner == index && (line.Kind == RawContinuation || line.Kind == Attachment):
			case line.Kind == Blank || line.Kind == Header || line.Owner == index:
				continue
			default:
				return index, Tag{}, false
			}
		}
		for _, tag := range SourceLineTags(e.Text, lines, at) {
			if isPortrait(tag) {
				return index, tag, true
			}
		}
	}
	return index, Tag{}, false
}

func (e *Editor) SetDialoguePortrait(id string) (int, bool) {
	e.FinishWritingInput()
	index, tag, found := e.DialoguePortrait()
	if index < 0 {
		return index, false
	}
	if found {
		args := parsePortrait(e.Text, tag)
		if a := args.id; a.present {
			return index, e.applyScriptSettings(sourceEdit{start: a.start, end: a.end, text: portraitLiteral(id, a.quote)})
		}
		at, value := args.appendAt, "id="+portraitLiteral(id, 0)
		switch {
		case args.open == tag.End:
			value = "(" + value + ")"
		case args.hasArgs:
			value = ", " + value
		}
		return index, e.applyScriptSettings(sourceEdit{start: at, end: at, text: value})
	}
	last := e.lastRawLine(index)
	line := e.Script.Lines[last]
	fence := 0
	for _, span := range e.Script.Lines[index:last] {
		fence, _ = rawFence(e.Text[span.BodyStart:span.BodyEnd], fence)
	}
	end, pending := scanScriptComment(e.Text, line.BodyStart, line.End, true, fence)
	if pending != 0 {
		return index, false
	}
	end = trimSpaceEnd(e.Text, line.ContentStart, end)
	return index, e.applyScriptSettings(sourceEdit{start: end, end: end, text: " .portrait(" + portraitLiteral(id, 0) + ")"})
}

// DialoguePreviewText gives a dialogue's original text without a tag or comment suffix.
func (e *Editor) DialoguePreviewText(index int) string {
	line := e.Script.Lines[index]
	end, fence := scanScriptComment(e.Text, line.BodyStart, line.End, true, 0)
	if fence == 0 {
		end, _ = trailingTags(e.Text, line.BodyStart, end)
	}
	text := e.localizedText(&localizedSpan{line: index, start: line.BodyStart, end: min(end, line.BodyEnd)})
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "'''") {
		n := singleQuoteRunEnd(trimmed, 0, len(trimmed))
		return strings.TrimSuffix(trimmed[n:], trimmed[:n])
	}
	return text
}

// beatWordCount uses the logical beat, including any raw continuation lines.
func beatWordCount(text string, lines []Line, index int) int {
	first := lines[index]
	if !first.Multiline && !strings.Contains(text[first.BodyStart:first.End], "//") {
		return storyRunes(text[first.BodyStart:first.BodyEnd])
	}
	count, fence := 0, 0
	for i := index; i < len(lines); i++ {
		line := lines[i]
		if i != index && (line.Kind != RawContinuation || line.Owner != index) {
			break
		}
		start := line.BodyStart
		end, pending := scanScriptComment(text, start, line.End, true, fence)
		if pending == 0 {
			end, _ = trailingTags(text, start, end)
			end = min(end, line.BodyEnd)
		}
		count += countTextWithoutFences(text[start:end], fence)
		fence = pending
	}
	return count
}

// Quote runs that open or close a raw text span are syntax, not story text.
func countTextWithoutFences(text string, fence int) int {
	if !strings.ContainsRune(text, '\'') {
		return storyRunes(text)
	}
	count, from := 0, 0
	for at := 0; at < len(text); {
		if text[at] != '\'' {
			at++
			continue
		}
		to := singleQuoteRunEnd(text, at, len(text))
		width := to - at
		switch {
		case fence == 0 && width >= 3:
			count += storyRunes(text[from:at])
			from, fence = to, width
		case fence != 0 && width == fence:
			count += storyRunes(text[from:at])
			from, fence = to, 0
		}
		at = to
	}
	return count + storyRunes(text[from:])
}
