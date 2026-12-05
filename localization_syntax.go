package ktory

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

func addLanguage(languages []string, language string) []string {
	for _, current := range languages {
		if strings.EqualFold(current, language) {
			return languages
		}
	}
	return append(languages, language)
}

type speakerPart struct {
	language             string
	start, end           int
	valueStart, valueEnd int
	quoted               bool
}

func speakerParts(text string, line Line) (id string, start int, parts []speakerPart) {
	if line.Kind != SpeakerDeclaration || !strings.HasPrefix(text[line.ContentStart:line.End], "@speaker") {
		return "", 0, nil
	}
	idStart := line.ContentStart + len("@speaker")
	syntaxEnd := scriptSyntaxEnd(text, idStart, line.End)
	colon := strings.IndexAny(text[idStart:syntaxEnd], ":：")
	if colon < 0 {
		return "", 0, nil
	}
	colon += idStart
	id = strings.TrimSpace(text[idStart:colon])
	if id == "" || strings.ContainsFunc(id, unicode.IsSpace) {
		return "", 0, nil
	}
	_, size := utf8.DecodeRuneInString(text[colon:line.End])
	start = colon + size
	for at := start; at < syntaxEnd; {
		end := syntaxEnd
		if pipe := strings.IndexByte(text[at:end], '|'); pipe >= 0 {
			end = at + pipe
		}
		equals := strings.IndexByte(text[at:end], '=')
		if equals < 0 {
			equals = strings.IndexByte(text[at:end], ':')
		}
		if equals >= 0 {
			equals += at
			language := strings.TrimSpace(text[at:equals])
			if language != "" {
				from, to := literalBounds(text, equals+1, end)
				quoted := from > skipSpace(text, equals+1, end)
				from, to = skipSpace(text, from, to), trimSpaceEnd(text, from, to)
				to = max(from, to)
				parts = append(parts, speakerPart{language, at, end, from, to, quoted})
			}
		}
		at = end + 1
	}
	return id, start, parts
}

type optionLabel struct {
	language                 string
	start, end               int
	bracketStart, bracketEnd int
}

// Inline labels end at the first closing bracket. In contrast, a label on its
// own line takes everything between the opening and final closing brackets.
func inlineOptionLabels(text string, line Line) (labels []optionLabel, remainder string) {
	at := line.ContentStart + 1
	end := scriptSyntaxEnd(text, at, line.End)
	if len(line.Tags) > 0 {
		end = line.Tags[0].Start
	}
	for at < end {
		left := strings.IndexByte(text[at:end], '[')
		right := strings.IndexByte(text[at:end], ']')
		if left < 0 || right <= left {
			return labels, strings.TrimSpace(text[at:end])
		}
		label, _ := bracketLabel(text, at+left, at+right+1)
		labels = append(labels, label)
		at += right + 1
	}
	return labels, ""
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
				label.language = lang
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
// Core treats a double slash inside a double-quoted value or a URI as text.
func scriptSyntaxEnd(text string, start, end int) int {
	comment, _ := scanScriptComment(text, start, end, false, 0)
	return comment
}

func scanScriptComment(text string, start, end int, rawText bool, openFence int) (int, int) {
	quoted := false
	for i := start; i < end; i++ {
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
