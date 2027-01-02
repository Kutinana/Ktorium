package ktory

import (
	"strings"

	"ktorium/internal/locale"
	"unicode/utf8"
)

func addLanguage(languages []string, language string) []string {
	language = locale.Normalize(language)
	for _, current := range languages {
		if strings.EqualFold(current, language) {
			return languages
		}
	}
	return append(languages, language)
}

type speakerPart struct {
	language                 string
	start, end               int
	valueStart, valueEnd     int
	literalStart, literalEnd int
	quoted                   bool
	quote                    byte
}

func speakerParts(text string, line Line) (id string, start int, parts []speakerPart) {
	id, _, start, parts, _ = speakerDeclarationParts(text, line)
	return
}

// speakerDeclarationParts uses the Core's first-colon and pipe-separated
// declaration grammar, keeping the source ranges needed to edit one field.
func speakerDeclarationParts(text string, line Line) (id string, idStart, start int, parts []speakerPart, problem error) {
	const prefix = "@speaker"
	if line.Kind != SpeakerDeclaration || !strings.HasPrefix(text[line.ContentStart:line.End], prefix) {
		return "", 0, 0, nil, ErrSpeakerDeclaration
	}
	head := line.ContentStart + len(prefix)
	syntaxEnd := scriptSyntaxEnd(text, head, line.End)
	colon := strings.IndexAny(text[head:syntaxEnd], ":：")
	if colon < 0 {
		return "", 0, 0, nil, ErrSpeakerDeclaration
	}
	colon += head
	idStart = skipSpace(text, head, colon)
	id = text[idStart:trimSpaceEnd(text, idStart, colon)]
	if id != "" && (idStart == head || !validSpeakerIdentifier(id)) {
		problem = ErrSpeakerID
	}
	_, size := utf8.DecodeRuneInString(text[colon:line.End])
	start = colon + size
	for at := start; at < syntaxEnd; {
		end := syntaxEnd
		if pipe := strings.IndexByte(text[at:end], '|'); pipe >= 0 {
			end = at + pipe
		}
		if strings.TrimSpace(text[at:end]) != "" {
			equals := strings.IndexByte(text[at:end], '=')
			if equals < 0 {
				equals = strings.IndexByte(text[at:end], ':')
			}
			if equals < 0 {
				problem = ErrSpeakerDeclaration
			} else {
				equals += at
				language := strings.TrimSpace(text[at:equals])
				literalStart, literalEnd := skipSpace(text, equals+1, end), trimSpaceEnd(text, equals+1, end)
				literalEnd = max(literalStart, literalEnd)
				from, to := literalBounds(text, literalStart, literalEnd)
				quoted := from > literalStart
				var quote byte
				if quoted {
					quote = text[literalStart]
				}
				from, to = skipSpace(text, from, to), trimSpaceEnd(text, from, to)
				to = max(from, to)
				if language == "" || from == to {
					problem = ErrSpeakerDeclaration
				}
				parts = append(parts, speakerPart{language, at, end, from, to, literalStart, literalEnd, quoted, quote})
			}
		}
		at = end + 1
	}
	if len(parts) == 0 && problem == nil {
		problem = ErrSpeakerNameRequired
	}
	return
}

func (part speakerPart) name(text string) string {
	name := text[part.valueStart:part.valueEnd]
	if part.quote != 0 {
		return unescapeName(name, part.quote)
	}
	return name
}

func unescapeName(text string, quote byte) string {
	var name strings.Builder
	for i := 0; i < len(text); i++ {
		if text[i] == '\\' && i+1 < len(text) && (text[i+1] == quote || text[i+1] == '\\' || text[i+1] == '"') {
			i++
		}
		name.WriteByte(text[i])
	}
	return name.String()
}

type optionLabel struct {
	language                 string
	start, end               int
	bracketStart, bracketEnd int
}

// A bracket inside a raw text span, or following an escape, is literal.
func inlineOptionLabels(text string, line Line) (labels []optionLabel, remainder string) {
	at := line.ContentStart + 1
	end := optionSyntaxEnd(text, at, line.End)
	if len(line.Tags) > 0 {
		end = line.Tags[0].Start
	}
	for at < end {
		left, right := inlineLabelBrackets(text, at, end)
		if right < 0 {
			return labels, strings.TrimSpace(text[at:end])
		}
		label, _ := bracketLabel(text, left, right+1)
		labels = append(labels, label)
		at = right + 1
	}
	return labels, ""
}

func inlineLabelBrackets(text string, start, end int) (int, int) {
	opening, escapedClose, fence := -1, -1, 0
	for at := start; at < end; {
		next := strings.IndexAny(text[at:end], "[]'\\")
		if next < 0 {
			break
		}
		at += next
		if text[at] == '\'' {
			after := singleQuoteRunEnd(text, at, end)
			if width := after - at; width == fence {
				fence = 0
			} else if fence == 0 && width >= 3 {
				fence = width
			}
			at = after
			continue
		}
		if fence == 0 {
			switch text[at] {
			case '\\':
				if opening >= 0 && escapedClose < 0 && at+1 < end && text[at+1] == ']' {
					escapedClose = at + 1
				}
				at++
			case '[':
				if opening < 0 {
					opening = at
				}
			case ']':
				if opening >= 0 {
					return opening, at
				}
				return -1, -1
			}
		}
		at++
	}
	// Keep the existing label editable if typing a backslash temporarily
	// escapes its only closing bracket.
	if escapedClose >= 0 && fence == 0 {
		return opening, escapedClose
	}
	return -1, -1
}

func optionSyntaxEnd(text string, start, end int) int {
	comment, _ := scanScriptComment(text, start, end, true, 0)
	return comment
}

func optionText(text string, start, end int) (lang string, bodyStart, bodyEnd int, ok bool) {
	label, ok := bracketLabel(text, start, end)
	return label.language, label.start, label.end, ok && label.language != ""
}

func bracketLabel(text string, start, end int) (optionLabel, bool) {
	end = trimSpaceEnd(text, start, end)
	if end-start < 2 || text[start] != '[' || text[end-1] != ']' {
		return optionLabel{}, false
	}
	label := optionLabel{bracketStart: start, bracketEnd: end}
	from, to := skipSpace(text, start+1, end-1), end-1
	if from < to && text[from] == '@' {
		colon := strings.IndexAny(text[from:to], ":：")
		if colon >= 0 {
			colon += from
			lang := strings.TrimSpace(text[from+1 : colon])
			if validLanguage(lang) {
				_, size := utf8.DecodeRuneInString(text[colon:to])
				label.language = locale.Normalize(lang)
				from = colon + size
			}
		}
	}
	label.start, label.end = literalBounds(text, from, to)
	return label, true
}

func literalBounds(text string, start, end int) (int, int) {
	start = skipSpace(text, start, end)
	end = trimSpaceEnd(text, start, end)
	if end-start >= 2 && (text[start] == '"' || text[start] == '\'') && text[end-1] == text[start] {
		return start + 1, end - 1
	}
	return start, end
}

// rawFence reports whether a Core raw span was seen and whether it is still
// open at the physical line boundary. Escaped quotes outside a span are text.
func rawFence(text string, open int) (int, bool) {
	found := open != 0
	for i := 0; i < len(text); {
		if open == 0 && text[i] == '\\' && i+1 < len(text) {
			i += 2
			continue
		}
		if text[i] != '\'' {
			i++
			continue
		}
		end := singleQuoteRunEnd(text, i, len(text))
		width := end - i
		if open != 0 && width == open {
			open = 0
		} else if open == 0 && width >= 3 {
			open, found = width, true
		}
		i = end
	}
	return open, found
}

func singleQuoteRunEnd(text string, start, end int) int {
	at := start + 1
	for at < end && text[at] == '\'' {
		at++
	}
	return at
}

// Keep source comments outside the text ranges that translation can replace.
// Core treats a double slash inside a quoted tag value or a URI as text.
func scriptSyntaxEnd(text string, start, end int) int {
	comment, _ := scanScriptComment(text, start, end, false, 0)
	return comment
}

func scanScriptComment(text string, start, end int, rawText bool, openFence int) (int, int) {
	quoted := false
	depth := 0
	for i := start; i < end; i++ {
		if !quoted && openFence == 0 {
			switch text[i] {
			case '(':
				name := i
				for name > start && tagNameByte(text[name-1]) {
					name--
				}
				if depth > 0 || name > start && text[name-1] == '.' {
					depth++
				}
			case ')':
				if depth > 0 {
					depth--
				}
			case '\'':
				if depth > 0 {
					prev := trimSpaceEnd(text, start, i)
					if prev > start && strings.ContainsRune("(,=:", rune(text[prev-1])) {
						after := quotedEnd(text, i, end)
						if after < 0 {
							return end, 0
						}
						i = after - 1
						continue
					}
				}
			}
		}
		if rawText && text[i] == '\'' {
			after := singleQuoteRunEnd(text, i, end)
			width := after - i
			if openFence > 0 && width == openFence {
				openFence = 0
			} else if openFence == 0 && width >= 3 {
				openFence = width
			}
			i = after - 1
			continue
		}
		if openFence > 0 || i+1 == end {
			continue
		}
		switch text[i] {
		case '\\':
			i++
		case '"':
			quoted = !quoted
		case '/':
			if quoted || text[i+1] != '/' {
				continue
			}
			if i > start && text[i-1] == ':' {
				scheme := i - 1
				for scheme > start {
					c := text[scheme-1]
					if !asciiLetter(rune(c)) && (c < '0' || c > '9') && c != '+' && c != '.' && c != '-' {
						break
					}
					scheme--
				}
				if scheme < i-1 && asciiLetter(rune(text[scheme])) {
					i++
					continue
				}
			}
			return i, openFence
		}
	}
	return end, openFence
}

// visitLanguageKeys reports only explicit locale tokens, in source order.
// The offsets exclude @, delimiters, and any whitespace around the key.
func (line Line) visitLanguageKeys(source string, visit func(string, int)) {
	at := line.ContentStart
	switch line.Kind {
	case LanguageDeclaration:
		if line.Language != "" {
			marker := strings.IndexAny(source[at:line.End], ":=")
			visit(line.Language, skipSpace(source, at+marker+1, line.End))
		}
	case Translation:
		visit(line.Language, skipSpace(source, at+1, line.End))
	case OptionTranslation:
		if line.Language != "" {
			at = skipSpace(source, at+1, line.End)
			visit(line.Language, skipSpace(source, at+1, line.End))
		}
	case SpeakerDeclaration:
		_, _, parts := speakerParts(source, line)
		for _, part := range parts {
			visit(part.language, skipSpace(source, part.start, part.end))
		}
	case Option:
		labels, _ := inlineOptionLabels(source, line)
		for _, label := range labels {
			if label.language != "" {
				at = skipSpace(source, label.bracketStart+1, label.bracketEnd)
				visit(label.language, skipSpace(source, at+1, label.bracketEnd))
			}
		}
	}
}

// UsesLegacyChinese ignores literal text, comments, and inherited languages.
func (line Line) UsesLegacyChinese(source string) bool {
	found := false
	line.visitLanguageKeys(source, func(code string, _ int) {
		found = found || locale.LegacyChinese(code)
	})
	return found
}
