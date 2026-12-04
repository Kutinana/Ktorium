package ktory

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// 样机用，正式版由 Ktory Core 的编辑器分析入口替代。

type Kind uint8

const (
	Unknown Kind = iota
	Blank
	Header
	SpeakerDeclaration
	Dialogue
	Narration
	Translation
	Command
	Option
	OptionTranslation
	Jump
	Section
	Attachment
)

type TagCategory uint8

const (
	Visual TagCategory = iota
	Audio
	Timing
	Flow
	Other
)

type Tag struct {
	Start, End int
	Name       string
	Category   TagCategory
}

type Line struct {
	Kind               Kind
	Start, End, Next   int // Next includes the line terminator.
	ContentStart       int // First byte after the indentation and any initial BOM.
	BodyStart, BodyEnd int
	Indent, Depth      int // Source indentation columns and visual branch depth.
	Owner              int // Line index of the owning beat, option, or declaration, or -1.
	Speaker, Language  string
	Section            string
	SectionStart       int // Declaration line index, or -1 for root and skipped lines.
	Tags               []Tag
}

func (line Line) IsBeat() bool {
	return line.Kind == Dialogue || line.Kind == Narration
}

func (line Line) HiddenInWriting() bool {
	switch line.Kind {
	case Header, SpeakerDeclaration, Translation, Command, OptionTranslation, Attachment:
		return true
	}
	return false
}

type Speaker struct {
	ID    string
	Names map[string]string
}

type Script struct {
	Lines     []Line
	Speakers  []Speaker
	Language  string
	WordCount int // Non-space Unicode characters in dialogue, narration, and option text.
}

func (script Script) DisplayName(id string) string {
	for _, speaker := range script.Speakers {
		if speaker.ID == id {
			if name := speaker.Names[strings.ToLower(script.Language)]; name != "" {
				return name
			}
			break
		}
	}
	return id
}

// Parse builds a projection of the source. All ranges refer to byte offsets in
// text, including when a line is displayed using a replacement.
func Parse(text string) Script {
	script := Script{Language: "zh"}
	speakerIndices := make(map[string]int)
	lastBeat, attachmentOwner := -1, -1
	var options []int
	section := -1
	for start := 0; ; {
		end, next := len(text), len(text)
		breakAt := strings.IndexAny(text[start:], "\r\n")
		if breakAt >= 0 {
			end = start + breakAt
			next = end + 1
			if text[end] == '\r' && next < len(text) && text[next] == '\n' {
				next++
			}
		}

		line := classifyLine(text, start, end, next)
		content := text[line.ContentStart:line.End]
		index := len(script.Lines)
		scopeLine := !skippedSectionLine(line, content)
		if scopeLine && section >= 0 && line.Indent <= script.Lines[section].Indent {
			section = -1
		}

		if line.Kind != Blank {
			for len(options) > 0 {
				parent := script.Lines[options[len(options)-1]]
				if line.Indent > parent.Indent || line.Kind == OptionTranslation && line.Indent == parent.Indent {
					break
				}
				options = options[:len(options)-1]
			}
		}
		line.Depth = len(options) * 2

		switch line.Kind {
		case Header:
			if language, ok := strings.CutPrefix(content, "@defaultLang:"); ok && strings.TrimSpace(language) != "" {
				script.Language = strings.TrimSpace(language)
			}
		case SpeakerDeclaration:
			speaker := parseSpeaker(text, line)
			if speaker.ID != "" {
				if existing, ok := speakerIndices[speaker.ID]; ok {
					for language, name := range speaker.Names {
						script.Speakers[existing].Names[language] = name
					}
				} else {
					speakerIndices[speaker.ID] = len(script.Speakers)
					script.Speakers = append(script.Speakers, speaker)
				}
			}
		case Section:
			section = index
			line.Section = text[line.BodyStart:line.BodyEnd]
		case Option:
			line.Depth++
			options = append(options, index)
		case OptionTranslation:
			if len(options) > 0 {
				line.Owner = options[len(options)-1]
				line.Depth = script.Lines[line.Owner].Depth
			} else {
				line.Kind, line.Language = Unknown, ""
				line.BodyStart, line.BodyEnd = line.ContentStart, line.End
			}
		case Translation:
			line.Owner = lastBeat
		case Attachment:
			if attachmentOwner >= 0 && line.Indent > script.Lines[attachmentOwner].Indent {
				line.Owner = attachmentOwner
				if script.Lines[attachmentOwner].Kind == SpeakerDeclaration {
					line.Kind = SpeakerDeclaration
				}
			} else {
				line.Kind, line.Tags = Unknown, nil
			}
		}

		switch {
		case line.IsBeat():
			lastBeat, attachmentOwner = index, index
		case line.Kind == SpeakerDeclaration && line.Owner == -1:
			attachmentOwner = index
		case line.Kind == Blank || line.Kind == Attachment || line.Kind == Translation || line.Owner >= 0:
			// Annotation runs and their separators leave the owner in scope.
		default:
			attachmentOwner = -1
		}

		if scopeLine {
			line.SectionStart = section
			if section >= 0 && section != index {
				line.Section = script.Lines[section].Section
			}
		}
		if line.IsBeat() || line.Kind == Option {
			for _, r := range text[line.BodyStart:line.BodyEnd] {
				if !unicode.IsSpace(r) {
					script.WordCount++
				}
			}
		}
		script.Lines = append(script.Lines, line)
		if breakAt < 0 {
			break
		}
		start = next
	}
	return script
}

func classifyLine(text string, start, end, next int) Line {
	line := Line{Start: start, End: end, Next: next, Owner: -1, SectionStart: -1}
	indentStart := start
	if start == 0 && strings.HasPrefix(text, "\ufeff") {
		indentStart += len("\ufeff")
	}
	line.ContentStart = skipSpace(text, indentStart, end)
	line.BodyStart, line.BodyEnd = line.ContentStart, end
	line.Indent = indentColumns(text[indentStart:line.ContentStart])

	content := text[line.ContentStart:end]
	switch {
	case content == "":
		line.Kind = Blank
	case strings.HasPrefix(content, "//"), strings.HasPrefix(content, "@defaultLang:"), strings.HasPrefix(content, "@tagCheck:"):
		line.Kind = Header
	case strings.HasPrefix(content, "@speaker ") || strings.HasPrefix(content, "@speaker\t"):
		line.Kind = SpeakerDeclaration
	case strings.HasPrefix(content, "#"):
		line.Kind = Command
		line.BodyStart = skipSpace(text, line.ContentStart+1, end)
		if tags, stop := tagChain(text, line.BodyStart, end, false); stop == end && len(tags) > 0 {
			line.Tags = tags
		} else if name := strings.TrimSpace(text[line.BodyStart:end]); validTagName(name) {
			line.Tags = []Tag{{
				Start: line.BodyStart, End: line.BodyStart + len(name), Name: name, Category: tagCategory(name),
			}}
		}
	case strings.HasPrefix(content, "->"), strings.HasPrefix(content, "=>"):
		line.Kind = Jump
		line.BodyStart = skipSpace(text, line.ContentStart+2, end)
	case strings.HasPrefix(content, "==="):
		trimmed := strings.TrimRightFunc(content, unicode.IsSpace)
		if len(trimmed) >= 6 && strings.HasSuffix(trimmed, "===") {
			line.Kind = Section
			line.BodyEnd = trimSpaceEnd(text, line.ContentStart+3, line.ContentStart+len(trimmed)-3)
			line.BodyStart = skipSpace(text, line.ContentStart+3, line.BodyEnd)
		}
	case strings.HasPrefix(content, "*"), strings.HasPrefix(content, "+"):
		line.Kind = Option
		afterMarker := line.ContentStart + 1
		line.BodyEnd, line.Tags = trailingTags(text, afterMarker, end)
		line.BodyStart = skipSpace(text, afterMarker, line.BodyEnd)
		if language, bodyStart, bodyEnd, ok := optionText(text, line.BodyStart, line.BodyEnd); ok {
			line.Language, line.BodyStart, line.BodyEnd = language, bodyStart, bodyEnd
		}
	case strings.HasPrefix(content, "[@"):
		if language, bodyStart, bodyEnd, ok := optionText(text, line.ContentStart, end); ok {
			line.Kind = OptionTranslation
			line.Language, line.BodyStart, line.BodyEnd = language, bodyStart, bodyEnd
		}
	case strings.HasPrefix(content, "."):
		line.Kind = Attachment
		if tags, stop := tagChain(text, line.ContentStart, end, false); stop == end {
			line.Tags = tags
		}
	default:
		colon := strings.IndexAny(content, ":：")
		if colon < 0 {
			return line
		}
		prefix := content[:colon]
		_, colonSize := utf8.DecodeRuneInString(content[colon:])
		afterColon := line.ContentStart + colon + colonSize
		switch {
		case strings.HasPrefix(prefix, "@"):
			if validLanguage(prefix[1:]) {
				line.Kind = Translation
				line.Language = prefix[1:]
				line.BodyStart = skipSpace(text, afterColon, end)
			}
		case strings.ContainsFunc(prefix, unicode.IsSpace):
			// An identifier ends at the first colon and has no whitespace.
		default:
			line.Kind, line.Speaker = Dialogue, prefix
			if prefix == "" {
				line.Kind = Narration
			}
			line.BodyEnd, line.Tags = trailingTags(text, afterColon, end)
			line.BodyStart = skipSpace(text, afterColon, line.BodyEnd)
		}
	}
	return line
}

func skippedSectionLine(line Line, content string) bool {
	return line.Kind == Blank || strings.HasPrefix(content, "//")
}

func indentColumns(indent string) int {
	columns := 0
	for _, r := range indent {
		switch r {
		case ' ':
			columns++
		case '\t':
			columns += 2
		default:
			return columns
		}
	}
	return columns
}

func parseSpeaker(text string, line Line) Speaker {
	content := text[line.ContentStart+len("@speaker") : line.End]
	id, declarations, ok := strings.Cut(content, ":")
	id = strings.TrimSpace(id)
	if !ok || id == "" || strings.ContainsFunc(id, unicode.IsSpace) {
		return Speaker{}
	}
	speaker := Speaker{ID: id, Names: make(map[string]string)}
	for _, declaration := range strings.Split(declarations, "|") {
		language, name, ok := strings.Cut(declaration, "=")
		if ok {
			language = strings.ToLower(strings.TrimSpace(language))
			speaker.Names[language] = strings.TrimSpace(name)
		}
	}
	return speaker
}

func skipSpace(text string, start, end int) int {
	return end - len(strings.TrimLeftFunc(text[start:end], unicode.IsSpace))
}

func trimSpaceEnd(text string, start, end int) int {
	return start + len(strings.TrimRightFunc(text[start:end], unicode.IsSpace))
}

func validLanguage(language string) bool {
	primary, rest, more := strings.Cut(language, "-")
	if len(primary) < 2 || len(primary) > 3 || strings.ContainsFunc(primary, func(r rune) bool {
		return !asciiLetter(r)
	}) {
		return false
	}
	for more {
		var part string
		part, rest, more = strings.Cut(rest, "-")
		if len(part) == 0 || len(part) > 8 || strings.ContainsFunc(part, func(r rune) bool {
			return !asciiLetter(r) && !(r >= '0' && r <= '9')
		}) {
			return false
		}
	}
	return true
}

func optionText(text string, start, end int) (lang string, bodyStart, bodyEnd int, ok bool) {
	content := text[start:end]
	if !strings.HasPrefix(content, "[@") {
		return
	}
	colon := strings.IndexByte(content, ':')
	if colon < 0 || !validLanguage(content[2:colon]) {
		return
	}
	quote := skipSpace(text, start+colon+1, end)
	if quote == end || text[quote] != '"' {
		return
	}
	afterQuote := quotedEnd(text, quote, end)
	if afterQuote == -1 || strings.TrimSpace(text[afterQuote:end]) != "]" {
		return
	}
	return content[2:colon], quote + 1, afterQuote - 1, true
}

func trailingTags(text string, start, end int) (int, []Tag) {
	space := false
	checked := start
	for offset, r := range text[start:end] {
		index := start + offset
		if index >= checked && r == '.' && space {
			tags, stop := tagChain(text, index, end, true)
			if stop == end && len(tags) > 0 {
				return trimSpaceEnd(text, start, index), tags
			}
			// A later start inside the parsed part would encounter the same failure.
			checked = stop
		}
		space = unicode.IsSpace(r)
	}
	return end, nil
}

func tagChain(text string, start, end int, inline bool) ([]Tag, int) {
	var tags []Tag
	for pos := start; pos < end; pos = skipSpace(text, pos, end) {
		tagStart := pos
		if text[pos] != '.' {
			return tags, pos
		}
		pos++
		nameStart := pos
		for pos < end && tagNameByte(text[pos]) {
			pos++
		}
		name := text[nameStart:pos]
		if !validTagName(name) {
			return tags, tagStart
		}
		if pos < end && text[pos] == '(' {
			pos = argumentsEnd(text, pos, end)
			if pos < 0 {
				return tags, tagStart
			}
		} else if inline && name != "next" && name != "skippable" {
			// An unparenthesized dot-word may be part of the prose (e.g. ".txt").
			return tags, tagStart
		}
		tags = append(tags, Tag{Start: tagStart, End: pos, Name: name, Category: tagCategory(name)})
	}
	return tags, end
}

func tagNameByte(b byte) bool {
	return asciiLetter(rune(b)) || b >= '0' && b <= '9' || b == '_' || b == '-'
}

func asciiLetter(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

func validTagName(name string) bool {
	if name == "" || !(asciiLetter(rune(name[0])) || name[0] == '_') {
		return false
	}
	for i := 1; i < len(name); i++ {
		if !tagNameByte(name[i]) {
			return false
		}
	}
	return true
}

func argumentsEnd(text string, start, end int) int {
	depth := 1
	for pos := start + 1; pos < end; {
		switch text[pos] {
		case '"', '\'', '`':
			pos = quotedEnd(text, pos, end)
			if pos == -1 {
				return -1
			}
			continue
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return pos + 1
			}
		}
		pos++
	}
	return -1
}

func quotedEnd(text string, start, end int) int {
	for pos := start + 1; pos < end; pos++ {
		switch text[pos] {
		case text[start]:
			return pos + 1
		case '\\':
			pos++
		}
	}
	return -1
}

func tagCategory(name string) TagCategory {
	switch name {
	case "portrait", "bg", "cg", "shake":
		return Visual
	case "playBgm", "stopBgm", "playSe", "voice":
		return Audio
	case "wait", "next", "skippable", "at", "duration", "clock":
		return Timing
	case "track", "stopTrack", "awaitTrack", "choice":
		return Flow
	default:
		return Other
	}
}
