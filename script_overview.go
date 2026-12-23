package ktory

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// ScriptStatistics describes the original text, independently of the active view.
type ScriptStatistics struct {
	Words, Dialogue, Narration, Options int
	Speakers                            []SpeakerStatistics
	Sections                            []SectionStatistics
}

type SpeakerStatistics struct {
	Name  string
	Words int
	Lines []int
}

type SectionStatistics struct {
	Name        string
	Words, Line int
}

func (e *Editor) Statistics() ScriptStatistics {
	e.materialize()
	stats := ScriptStatistics{Words: e.WordCount()}
	sections := make(map[int]int)
	speakers := make(map[string]int)
	declared := make(map[int]ScriptSpeaker)
	declarations, _ := e.speakerSources(false)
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
				name, _ = entry.DisplayName(e.Script.Language, "")
			} else if shared, ok := e.sharedSpeakerAliases[line.Speaker]; ok && e.sharedSpeakerAlias(line.Speaker) {
				key = "\x01" + strconv.Itoa(shared)
				name, _ = e.sharedSpeakers[shared].DisplayName(e.Script.Language, "")
			}
			index, ok := speakers[key]
			if !ok {
				index = len(stats.Speakers)
				speakers[key] = index
				stats.Speakers = append(stats.Speakers, SpeakerStatistics{Name: name})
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

// OriginalStoryLines gives the non-space original story text of each logical
// beat or option, in source order, using the same content as WordCount.
func (e *Editor) OriginalStoryLines() []string {
	e.materialize()
	var story []string
	for i, line := range e.Script.Lines {
		var text strings.Builder
		part := func(value string) {
			for _, r := range value {
				if !unicode.IsSpace(r) {
					text.WriteRune(r)
				}
			}
		}
		switch {
		case line.IsBeat():
			visitBeatText(e.Text, e.Script.Lines, i, part)
		case line.Kind == Option:
			option, found := e.structure.options[i]
			if !found || option.usesMarkerBody(i, line) {
				part(e.Text[line.BodyStart:line.BodyEnd])
			} else {
				e.visitOptionText(i, part)
			}
		}
		if text.Len() != 0 {
			story = append(story, text.String())
		}
	}
	return story
}

func (e *Editor) originalOptionWords(index int) int {
	count := 0
	e.visitOptionText(index, func(value string) { count += storyRunes(value) })
	return count
}

func (e *Editor) visitOptionText(index int, visit func(string)) {
	if option, ok := e.structure.options[index]; ok {
		if option.textLine >= 0 {
			start, end := option.textRange(e.Script.Lines)
			text := e.localizedText(&localizedSpan{line: option.textLine, start: start, end: end})
			visitTextWithoutFences(text, 0, visit)
		}
		return
	}
	line := e.Script.Lines[index]
	visit(e.Text[line.BodyStart:line.BodyEnd])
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
	e.materialize()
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
	e.materialize()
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
	count := 0
	visitBeatText(text, lines, index, func(value string) { count += storyRunes(value) })
	return count
}

// beatWordCountRaw computes the word count of a single non-multiline beat from
// its zero-based raw text and line classification.
func beatWordCountRaw(raw string, line Line) int {
	if !strings.Contains(raw[line.BodyStart:line.End], "//") {
		return storyRunes(raw[line.BodyStart:line.BodyEnd])
	}
	end, pending := scanScriptComment(raw, line.BodyStart, line.End, true, 0)
	if pending == 0 {
		end, _ = trailingTags(raw, line.BodyStart, end)
		end = min(end, line.BodyEnd)
	}
	count := 0
	visitTextWithoutFences(raw[line.BodyStart:end], 0, func(value string) { count += storyRunes(value) })
	return count
}

func visitBeatText(text string, lines []Line, index int, visit func(string)) {
	first := lines[index]
	if !first.Multiline && !strings.Contains(text[first.BodyStart:first.End], "//") {
		visit(text[first.BodyStart:first.BodyEnd])
		return
	}
	fence := 0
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
		visitTextWithoutFences(text[start:end], fence, visit)
		fence = pending
	}
}

// Quote runs that open or close a raw text span are syntax, not story text.
func visitTextWithoutFences(text string, fence int, visit func(string)) {
	if !strings.ContainsRune(text, '\'') {
		visit(text)
		return
	}
	from := 0
	for at := 0; at < len(text); {
		if text[at] != '\'' {
			at++
			continue
		}
		to := singleQuoteRunEnd(text, at, len(text))
		width := to - at
		switch {
		case fence == 0 && width >= 3:
			visit(text[from:at])
			from, fence = to, width
		case fence != 0 && width == fence:
			visit(text[from:at])
			from, fence = to, 0
		}
		at = to
	}
	visit(text[from:])
}
