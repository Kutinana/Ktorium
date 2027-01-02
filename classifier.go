package ktory

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"ktorium/internal/locale"
	"ktorium/internal/tagdef"
)

// Go classifies lines in real time and incrementally projects the editor.
// Rust Core is the source of truth for script semantics and diagnostics.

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
	Call
	Return
	EndJump
	Break
	RawContinuation
	LanguageDeclaration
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

type OptionTransfer struct {
	Kind   Kind
	Target string
}

type Line struct {
	Kind               Kind
	Start, End, Next   int // Next includes the line terminator.
	ContentStart       int // First byte after the indentation and any initial BOM.
	BodyStart, BodyEnd int
	Indent, Depth      int // Source indentation columns and visual branch depth.
	Owner              int // Line index of the owning beat, option, or declaration, or -1.
	Speaker, Language  string
	OriginalLocale     string
	Section            string
	SectionStart       int // Declaration line index, or -1 for root and skipped lines.
	Tags               []Tag
	Multiline          bool
	OptionTransfer     OptionTransfer
}

func (line Line) IsBeat() bool {
	return line.Kind == Dialogue || line.Kind == Narration
}

func (line Line) shorthandNarration() bool {
	return line.Kind == Narration && line.BodyStart == line.ContentStart
}

func (line Line) IsTransfer() bool {
	switch line.Kind {
	case Jump, Call, Return, EndJump, Break:
		return true
	}
	return false
}

// CommentStart returns the start of the comment, or End when there is none.
func (line Line) CommentStart(text string) int {
	switch line.Kind {
	case Option, OptionTranslation:
		return optionSyntaxEnd(text, line.ContentStart, line.End)
	case Header, LanguageDeclaration, SpeakerDeclaration, Translation:
		return scriptSyntaxEnd(text, line.ContentStart, line.End)
	default:
		return line.End
	}
}

func (line Line) HiddenInWriting() bool {
	switch line.Kind {
	case Header, LanguageDeclaration, SpeakerDeclaration, Translation, Command, OptionTranslation, Attachment, RawContinuation:
		return true
	}
	return false
}

type Speaker struct {
	ID            string // Writable dialogue prefix, or empty if none can be inserted.
	Names         map[string]string
	NameLanguages []string // Source order, independent of the file's language list.
	Aliases       []string // All literal references, including the declared identifier.
	LineIndex     int      // Zero-based declaration line in the source file.
}

type Script struct {
	Lines              []Line
	Speakers           []Speaker
	speakerAliases     map[string]int
	Language           string // Effective file default, including an inherited project default.
	PrimaryLanguage    string // Explicit file-level playback overrides.
	SecondaryLanguage  string
	Languages          []string // Default language first, then the order of first occurrence.
	HasDefaultLanguage bool     // This file declares its own default.
	WordCount          int      // Non-space Unicode characters in dialogue, narration, and option text.
}

func (script Script) DisplayName(id string) string {
	name, _ := script.displayName(id, script.Language)
	return name
}

func (script Script) displayName(id, language string) (name, actual string) {
	if index, ok := script.speakerAliases[id]; ok {
		return script.Speakers[index].DisplayName(language, script.Language)
	}
	return id, ""
}

// Parse builds a projection of the source. All ranges refer to byte offsets in
// text, including when a line is displayed using a replacement.
func Parse(text string) Script {
	return parse(text, -1)
}

func parse(text string, provisionalStart int) Script {
	return parseWithBareTags(text, provisionalStart, tagdef.AllowsBareCore, "")
}

func parseWithBareTags(text string, provisionalStart int, bare func(string) bool, projectLanguage string) Script {
	script := Script{Language: projectLanguage}
	lastBeat, attachmentOwner := -1, -1
	var options []int
	section := -1
	sectionLast := -1 // Last scoped line of the open section.
	headerOpen, sectionOpen := true, false
	fence, fenceLine := 0, -1
	var languages []string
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

		line := classifyLineWithBareTags(text, start, end, next, bare)
		content := text[line.ContentStart:line.End]
		index := len(script.Lines)
		if index > 0 && strings.HasPrefix(content, "[") {
			previous := script.Lines[index-1]
			if previous.Kind == Option && previous.BodyStart == previous.BodyEnd && line.Indent > previous.Indent {
				label, ok := bracketLabel(text, line.ContentStart, optionSyntaxEnd(text, line.ContentStart, line.End))
				if ok {
					// A standalone option label can be plain as well as localized.
					line.Kind, line.Speaker, line.Language, line.Tags = OptionTranslation, "", label.language, nil
					line.BodyStart, line.BodyEnd = label.start, label.end
				}
			}
		}
		if start == provisionalStart {
			// A raw line started in an empty performance draft stays raw while editing.
			line.Kind, line.Speaker, line.Language, line.Tags = Unknown, "", "", nil
			line.BodyStart, line.BodyEnd = line.ContentStart, line.End
		} else if fence != 0 {
			line.Kind, line.Owner, line.Tags, line.Language = RawContinuation, fenceLine, nil, ""
			line.BodyStart, line.BodyEnd = line.ContentStart, line.End
			fence, _ = rawFence(text[start:end], fence)
		} else if line.IsBeat() || line.Kind == Translation || line.Kind == Option || line.Kind == OptionTranslation {
			fence, line.Multiline = rawFence(text[line.BodyStart:line.BodyEnd], 0)
			fenceLine = index
		}
		scopeLine := !skippedSectionLine(line, content)
		if scopeLine && section >= 0 && line.Indent <= script.Lines[section].Indent {
			section = -1
		}

		if scopeLine {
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
		case LanguageDeclaration:
			if section < 0 && !headerOpen || section >= 0 && !sectionOpen {
				// Core diagnoses the location. A misplaced declaration has no
				// effect on the editor's language projection.
				line.Kind, line.Language = Unknown, ""
				break
			}
			name, _ := headerDirective(content)
			if !ValidLanguageDeclarationValue(line.Language) || name != "secondaryLang" && strings.EqualFold(line.Language, "off") {
				line.Language = ""
				break
			}
			switch name {
			case "defaultLang":
				if section < 0 {
					script.Language = line.Language
					script.HasDefaultLanguage = true
				} else {
					script.Lines[section].OriginalLocale = line.Language
				}
			case "primaryLang":
				if section < 0 {
					script.PrimaryLanguage = line.Language
				}
			case "secondaryLang":
				if section < 0 {
					script.SecondaryLanguage = line.Language
				}
			}
			if name != "secondaryLang" || !strings.EqualFold(line.Language, "off") {
				languages = addLanguage(languages, line.Language)
			}
		case SpeakerDeclaration:
			speaker, declaredLanguages := parseSpeaker(text, line)
			for _, language := range declaredLanguages {
				languages = addLanguage(languages, language)
			}
			if len(speaker.Aliases) > 0 {
				speaker.LineIndex = index
				script.addSpeaker(speaker)
			}
		case Section:
			section = index
			sectionOpen = true
			line.Section = text[line.BodyStart:line.BodyEnd]
		case Option:
			line.Depth++
			options = append(options, index)
			labels, _ := inlineOptionLabels(text, line)
			for _, label := range labels {
				if label.language != "" {
					languages = addLanguage(languages, label.language)
				}
			}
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
		if (line.Kind == Translation || line.Kind == OptionTranslation) && line.Language != "" {
			languages = addLanguage(languages, line.Language)
		}
		if scopeLine {
			switch line.Kind {
			case Header, SpeakerDeclaration, LanguageDeclaration:
			default:
				headerOpen = false
			}
			if line.Kind != Section && line.Kind != LanguageDeclaration {
				sectionOpen = false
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
				// Blank and comment lines between two lines of a section belong to it,
				// so a cursor there previews that section (as in Avalonia's classifier).
				for gap := max(sectionLast, section) + 1; gap < index; gap++ {
					script.Lines[gap].Section = line.Section
				}
			}
			sectionLast = index
		}

		script.Lines = append(script.Lines, line)
		if breakAt < 0 {
			break
		}
		start = next
	}
	for i := range script.Lines {
		line := &script.Lines[i]
		switch {
		case line.IsBeat():
			script.WordCount += beatWordCount(text, script.Lines, i)
		case line.Kind == Option:
			script.WordCount += storyRunes(text[line.BodyStart:line.BodyEnd])
		}
		if line.OriginalLocale == "" {
			if line.SectionStart >= 0 && line.SectionStart != i {
				line.OriginalLocale = script.Lines[line.SectionStart].OriginalLocale
			} else {
				line.OriginalLocale = script.Language
			}
		}
	}
	if script.Language != "" {
		script.Languages = []string{script.Language}
	}
	for _, language := range languages {
		script.Languages = addLanguage(script.Languages, language)
	}
	return script
}

func classifyLine(text string, start, end, next int) Line {
	return classifyLineWithBareTags(text, start, end, next, tagdef.AllowsBareCore)
}

func classifyLineWithBareTags(text string, start, end, next int, bare func(string) bool) Line {
	line := Line{Start: start, End: end, Next: next, Owner: -1, SectionStart: -1}
	indentStart := start
	if start == 0 && strings.HasPrefix(text, "\ufeff") {
		indentStart += len("\ufeff")
	}
	line.ContentStart = skipSpace(text, indentStart, end)
	line.BodyStart, line.BodyEnd = line.ContentStart, end
	line.Indent = indentColumns(text[indentStart:line.ContentStart])

	content := text[line.ContentStart:end]
	header, value := headerDirective(content)
	switch {
	case content == "":
		line.Kind = Blank
	case strings.HasPrefix(content, "//"), header == "tagCheck":
		line.Kind = Header
	case header != "":
		line.Kind, line.Language = LanguageDeclaration, locale.Normalize(value)
	case strings.HasPrefix(content, "@speaker"):
		line.Kind = SpeakerDeclaration
	case strings.HasPrefix(content, "#"):
		line.Kind = Command
		line.BodyStart = skipSpace(text, line.ContentStart+1, end)
		if tags, ok := choiceTags(text, line.BodyStart, end); ok {
			line.Tags = tags
		} else if tags, stop := tagChain(text, line.BodyStart, end, nil); stop == end && len(tags) > 0 {
			line.Tags = tags
		} else if name := strings.TrimSpace(text[line.BodyStart:end]); validTagName(name) {
			line.Tags = []Tag{{
				Start: line.BodyStart, End: line.BodyStart + len(name), Name: name, Category: tagCategory(name),
			}}
		}
	case strings.HasPrefix(content, "=>"):
		line.Kind = Call
		line.BodyStart = skipSpace(text, line.ContentStart+2, end)
		line.BodyEnd = trimSpaceEnd(text, line.BodyStart, end)
	case strings.HasPrefix(content, "->"):
		line.BodyStart = skipSpace(text, line.ContentStart+2, end)
		line.BodyEnd = trimSpaceEnd(text, line.BodyStart, end)
		targetEnd := scriptSyntaxEnd(text, line.BodyStart, line.BodyEnd)
		line.Kind = jumpKind(strings.TrimSpace(text[line.BodyStart:targetEnd]))
	case strings.HasPrefix(content, "==="):
		syntaxEnd := scriptSyntaxEnd(text, line.ContentStart, end)
		trimmed := strings.TrimRightFunc(text[line.ContentStart:syntaxEnd], unicode.IsSpace)
		if len(trimmed) >= 6 && strings.HasSuffix(trimmed, "===") {
			// Keep malformed headings editable as sections so diagnostics can point to the name.
			line.Kind = Section
			line.BodyEnd = trimSpaceEnd(text, line.ContentStart+3, line.ContentStart+len(trimmed)-3)
			line.BodyStart = skipSpace(text, line.ContentStart+3, line.BodyEnd)
		}
	case strings.HasPrefix(content, "*"), strings.HasPrefix(content, "+"):
		line.Kind = Option
		afterMarker := line.ContentStart + 1
		line.BodyEnd, line.Tags = trailingTagsWithBareTags(text, afterMarker, optionSyntaxEnd(text, afterMarker, end), bare)
		line.BodyStart = skipSpace(text, afterMarker, line.BodyEnd)
		labels, tail := inlineOptionLabels(text, line)
		if len(labels) != 0 {
			first := labels[0]
			line.Language, line.BodyStart, line.BodyEnd = first.language, first.start, first.end
		}
		if target, ok := strings.CutPrefix(tail, "->"); ok {
			target = strings.TrimSpace(target)
			line.OptionTransfer = OptionTransfer{Kind: jumpKind(target), Target: target}
		} else if target, ok := strings.CutPrefix(tail, "=>"); ok {
			line.OptionTransfer = OptionTransfer{Kind: Call, Target: strings.TrimSpace(target)}
		}
		if len(labels) == 0 && line.OptionTransfer.Kind != 0 {
			line.BodyEnd = line.BodyStart
		}
	case strings.HasPrefix(content, "[@"):
		if language, bodyStart, bodyEnd, ok := optionText(text, line.ContentStart, optionSyntaxEnd(text, line.ContentStart, end)); ok {
			line.Kind = OptionTranslation
			line.Language, line.BodyStart, line.BodyEnd = language, bodyStart, bodyEnd
		}
	case strings.HasPrefix(content, "."):
		line.Kind = Attachment
		if tags, stop := tagChain(text, line.ContentStart, end, nil); stop == end {
			line.Tags = tags
		}
	default:
		colon := strings.IndexAny(content, ":：")
		if colon < 0 {
			// Core falls back to anonymous narration after structural syntax.
			line.Kind = Narration
			line.BodyEnd, line.Tags = trailingTagsWithBareTags(text, line.ContentStart, end, bare)
			return line
		}
		prefix := content[:colon]
		_, colonSize := utf8.DecodeRuneInString(content[colon:])
		afterColon := line.ContentStart + colon + colonSize
		switch {
		case strings.HasPrefix(prefix, "@"):
			if language := strings.TrimSpace(prefix[1:]); validLanguage(language) {
				line.Kind = Translation
				line.Language = locale.Normalize(language)
				line.BodyEnd, line.Tags = trailingTagsWithBareTags(text, afterColon, scriptSyntaxEnd(text, afterColon, end), bare)
				line.BodyStart = skipSpace(text, afterColon, line.BodyEnd)
			}
		case strings.ContainsFunc(prefix, unicode.IsSpace):
			// An identifier ends at the first colon and has no whitespace.
		default:
			line.Kind, line.Speaker = Dialogue, prefix
			if prefix == "" {
				line.Kind = Narration
			}
			line.BodyEnd, line.Tags = trailingTagsWithBareTags(text, afterColon, end, bare)
			line.BodyStart = skipSpace(text, afterColon, line.BodyEnd)
		}
	}
	return line
}

// ValidSectionName reports whether a name uses Ktory Core's section-name characters.
func ValidSectionName(name string) bool {
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsNumber(r) && r != '_' && r != '-' {
			return false
		}
	}
	return name != ""
}

func jumpKind(target string) Kind {
	switch strings.ToLower(target) {
	case "return":
		return Return
	case "end":
		return EndJump
	case "break":
		return Break
	default:
		return Jump
	}
}

func choiceTags(text string, start, end int) ([]Tag, bool) {
	const name = "choice"
	if !strings.HasPrefix(text[start:end], name) {
		return nil, false
	}
	end = scriptSyntaxEnd(text, start, end)
	nameEnd := start + len(name)
	tags, stop := tagChain(text, skipSpace(text, nameEnd, end), end, nil)
	if stop != end {
		return nil, false
	}
	return append([]Tag{{Start: start, End: nameEnd, Name: name, Category: Flow}}, tags...), true
}

func headerDirective(content string) (name, value string) {
	marker := strings.IndexAny(content, ":=")
	if marker < 0 {
		return "", ""
	}
	key := strings.TrimRightFunc(content[:marker], unicode.IsSpace)
	switch strings.ToLower(key) {
	case "defaultlang", "@defaultlang":
		name = "defaultLang"
	case "primarylang", "@primarylang":
		name = "primaryLang"
	case "secondarylang", "@secondarylang":
		name = "secondaryLang"
	case "@tagcheck":
		if content[marker] == ':' {
			return "tagCheck", ""
		}
	}
	if name == "" {
		return "", ""
	}
	syntaxEnd := scriptSyntaxEnd(content, marker+1, len(content))
	value = strings.TrimSpace(content[marker+1 : syntaxEnd])
	return name, value
}

func skippedSectionLine(line Line, content string) bool {
	return line.Kind == Blank || line.Kind == RawContinuation || strings.HasPrefix(content, "//")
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

func parseSpeaker(text string, line Line) (Speaker, []string) {
	id, _, _, parts, problem := speakerDeclarationParts(text, line)
	if problem != nil {
		return Speaker{}, nil
	}
	speaker := Speaker{ID: id, Names: make(map[string]string)}
	if id != "" {
		speaker.Aliases = append(speaker.Aliases, id)
	}
	for _, part := range parts {
		name := part.name(text)
		tag := locale.Normalize(part.language)
		if !slices.Contains(speaker.Aliases, name) {
			speaker.Aliases = append(speaker.Aliases, name)
		}
		speaker.Names[tag] = name
		if len(parts) != 1 || !IsSpeakerFallbackName(id, tag, name) {
			speaker.NameLanguages = addLanguage(speaker.NameLanguages, tag)
		}
	}
	return speaker, speaker.NameLanguages
}

func skipSpace(text string, start, end int) int {
	return end - len(strings.TrimLeftFunc(text[start:end], unicode.IsSpace))
}

func trimSpaceEnd(text string, start, end int) int {
	return start + len(strings.TrimRightFunc(text[start:end], unicode.IsSpace))
}

func validLanguage(language string) bool {
	return ValidScriptLanguage(locale.Normalize(language))
}

func trailingTags(text string, start, end int) (int, []Tag) {
	return trailingTagsWithBareTags(text, start, end, tagdef.AllowsBareCore)
}

func trailingTagsWithBareTags(text string, start, end int, bare func(string) bool) (int, []Tag) {
	space := false
	checked := start
	for offset, r := range text[start:end] {
		index := start + offset
		if index >= checked && r == '.' && space {
			tags, stop := tagChain(text, index, end, bare)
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

func tagChain(text string, start, end int, bare func(string) bool) ([]Tag, int) {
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
		} else if bare != nil && !bare(name) {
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
	if strings.EqualFold(name, "bgClear") || strings.EqualFold(name, "bgPan") ||
		strings.EqualFold(name, "portraitEnter") || strings.EqualFold(name, "portraitExit") {
		return Visual
	}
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
