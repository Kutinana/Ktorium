package ktory

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"ktorium/internal/tagdef"
)

// ScriptTokenKind identifies a script fragment independently of its visual style.
type ScriptTokenKind uint8

const (
	ScriptTokenText ScriptTokenKind = iota
	ScriptTokenTranslation
	ScriptTokenSpeaker
	ScriptTokenLanguage
	ScriptTokenKeyword
	ScriptTokenTagName
	ScriptTokenArgKey
	ScriptTokenArgValue
	ScriptTokenSection
	ScriptTokenFlow
	ScriptTokenPunctuation
	ScriptTokenComment
)

// ScriptToken is a byte range in the source. Category applies to tag names
// and their argument keys and values.
type ScriptToken struct {
	Start, End int
	Kind       ScriptTokenKind
	Category   TagCategory
}

// ScriptTokens splits a physical line from Parse, excluding its line terminator.
func ScriptTokens(text string, line Line) []ScriptToken {
	if line.Start < 0 || line.End > len(text) || line.Start >= line.End {
		return nil
	}
	t := scriptTokenWriter{at: line.Start, end: line.End}
	if line.Kind == RawContinuation || line.ContentStart < line.Start || line.ContentStart > line.End ||
		line.BodyStart < line.ContentStart || line.BodyStart > line.BodyEnd || line.BodyEnd > line.End {
		t.add(line.Start, line.End, ScriptTokenText)
		return t.tokens
	}
	start, end := line.ContentStart, scriptTokenCommentStart(text, line)
	if end < line.End && (line.IsBeat() || line.Kind == Command || line.Kind == Attachment ||
		line.Kind == SpeakerDeclaration && line.Owner >= 0) {
		// The line classifier does not always remove comments before finding tags.
		line.Tags = classifyLine(text, line.Start, end, end).Tags
	}
	if line.Multiline && len(line.Tags) > 0 && line.Tags[0].Start >= line.BodyStart {
		if open, _ := rawFence(text[line.BodyStart:line.Tags[0].Start], 0); open != 0 {
			line.Tags = nil
		}
	}

	switch line.Kind {
	case Dialogue, Narration, Translation:
		if !line.shorthandNarration() {
			colon := start + strings.IndexAny(text[start:end], ":：")
			if colon >= start {
				after := t.colon(text, start, colon, line.Kind)
				if line.Kind == Translation {
					bodyEnd := end
					if len(line.Tags) > 0 {
						bodyEnd = min(bodyEnd, line.Tags[0].Start)
					}
					if after <= bodyEnd {
						t.add(skipSpace(text, after, bodyEnd), trimSpaceEnd(text, after, bodyEnd), ScriptTokenTranslation)
					}
				}
			}
		}
	case Header, LanguageDeclaration:
		if marker := strings.IndexAny(text[start:end], ":="); marker >= 0 {
			marker += start
			t.add(start, trimSpaceEnd(text, start, marker), ScriptTokenKeyword)
			t.add(marker, marker+1, ScriptTokenPunctuation)
			if line.Language != "" {
				value := skipSpace(text, marker+1, end)
				t.add(value, value+len(line.Language), ScriptTokenLanguage)
			}
		}
	case SpeakerDeclaration:
		if line.Owner < 0 {
			t.speakerDeclaration(text, line, end)
		}
	case Command:
		line.Tags = t.command(text, line, end)
	case Section:
		t.add(start, start+3, ScriptTokenFlow)
		t.add(line.BodyStart, line.BodyEnd, ScriptTokenSection)
		close := trimSpaceEnd(text, line.BodyEnd, end)
		t.add(close-3, close, ScriptTokenFlow)
	case Jump, Call, Return, EndJump, Break:
		t.transfer(text, start, end)
	case Option:
		t.add(start, start+1, ScriptTokenKeyword)
		labels, _ := inlineOptionLabels(text, line)
		at := start + 1
		for i, label := range labels {
			body := ScriptTokenTranslation // Later labels on the same line are translations.
			if i == 0 {
				body = ScriptTokenText
			}
			t.optionLabel(text, label, body)
			at = label.bracketEnd
		}
		if line.OptionTransfer.Kind != Unknown {
			endOfTransfer := end
			if len(line.Tags) > 0 {
				endOfTransfer = min(end, line.Tags[0].Start)
			}
			if at < endOfTransfer {
				t.transfer(text, skipSpace(text, at, endOfTransfer), endOfTransfer)
			}
		}
	case OptionTranslation:
		if label, ok := bracketLabel(text, start, end); ok {
			t.optionLabel(text, label, ScriptTokenTranslation)
		}
	}
	for _, tag := range line.Tags {
		if tag.Start < t.at || tag.End > end || tag.Start >= tag.End {
			continue
		}
		t.tag(text, tag)
	}
	t.add(end, line.End, ScriptTokenComment)
	t.add(t.at, line.End, ScriptTokenText)
	return t.tokens
}

func scriptTokenCommentStart(text string, line Line) int {
	if line.IsBeat() || line.Multiline {
		end := line.End
		if len(line.Tags) > 0 {
			end = line.Tags[0].Start
		}
		if comment, _ := scanScriptComment(text, line.ContentStart, end, true, 0); comment < end {
			return comment
		}
		if len(line.Tags) > 0 {
			return scriptSyntaxEnd(text, line.Tags[len(line.Tags)-1].End, line.End)
		}
		return line.End
	}
	at := line.ContentStart
	switch {
	case line.Kind == Header, line.Kind == LanguageDeclaration, line.Kind == SpeakerDeclaration && line.Owner < 0,
		line.Kind == Translation, line.Kind == Option, line.Kind == OptionTranslation:
		return line.CommentStart(text)
	case len(line.Tags) > 0:
		at = line.Tags[len(line.Tags)-1].End
	case line.Kind == Command:
		anchorEnd := scriptAnchorEnd(text, line.BodyStart, line.End)
		_, at = tagChain(text, skipSpace(text, anchorEnd, line.End), line.End, nil)
	case line.Kind == Attachment, line.Kind == SpeakerDeclaration && line.Owner >= 0:
		// Skip a valid chain even when a comment prevented its classification.
		_, at = tagChain(text, line.BodyStart, line.End, nil)
	}
	return scriptSyntaxEnd(text, at, line.End)
}

func scriptAnchorEnd(text string, start, end int) int {
	at := start
	for at < end && tagNameByte(text[at]) {
		at++
	}
	if validTagName(text[start:at]) {
		return at
	}
	return start
}

type scriptTokenWriter struct {
	at, end int
	tokens  []ScriptToken
}

func (t *scriptTokenWriter) add(start, end int, kind ScriptTokenKind) {
	t.addCategory(start, end, kind, 0)
}

func (t *scriptTokenWriter) addCategory(start, end int, kind ScriptTokenKind, category TagCategory) {
	if start < t.at || end > t.end || start >= end {
		return
	}
	if start > t.at {
		t.add(t.at, start, ScriptTokenText)
	}
	if n := len(t.tokens); n > 0 && t.tokens[n-1].Kind == kind && t.tokens[n-1].Category == category {
		t.tokens[n-1].End = end
	} else {
		t.tokens = append(t.tokens, ScriptToken{start, end, kind, category})
	}
	t.at = end
}

func (t *scriptTokenWriter) colon(text string, start, colon int, kind Kind) int {
	switch kind {
	case Dialogue:
		t.add(start, colon, ScriptTokenSpeaker)
	case Translation, OptionTranslation:
		t.add(start, trimSpaceEnd(text, start, colon), ScriptTokenLanguage)
	}
	_, size := utf8.DecodeRuneInString(text[colon:])
	t.add(colon, colon+size, ScriptTokenPunctuation)
	return colon + size
}

func (t *scriptTokenWriter) command(text string, line Line, end int) []Tag {
	start, body, tags := line.ContentStart, min(line.BodyStart, end), line.Tags
	anchorEnd := body
	if len(tags) > 0 && text[tags[0].Start] != '.' {
		anchorEnd, tags = tags[0].End, tags[1:]
	} else if len(tags) == 0 {
		// The classifier synthesizes a tag for a bare anchor or #choice.
		// Other named anchors can also have a dot-tag suffix.
		if prefixEnd := scriptAnchorEnd(text, body, end); prefixEnd > body {
			if suffix, stop := tagChain(text, skipSpace(text, prefixEnd, end), end, nil); stop == end {
				anchorEnd, tags = prefixEnd, suffix
			}
		}
	}
	if anchorEnd > body {
		t.add(start, start+1, ScriptTokenKeyword)
		t.add(body, anchorEnd, ScriptTokenKeyword)
	} else if len(tags) > 0 || body == end {
		t.add(start, start+1, ScriptTokenPunctuation)
	}
	return tags
}

func (t *scriptTokenWriter) speakerDeclaration(text string, line Line, end int) {
	head := line.ContentStart + len("@speaker")
	if head < end {
		r, _ := utf8.DecodeRuneInString(text[head:end])
		if !unicode.IsSpace(r) && r != ':' && r != '：' {
			return
		}
	}
	t.add(line.ContentStart, head, ScriptTokenKeyword)
	id, idStart, mapping, parts, _ := speakerDeclarationParts(text, line)
	if mapping == 0 {
		return
	}
	if validSpeakerIdentifier(id) {
		t.add(idStart, idStart+len(id), ScriptTokenSpeaker)
	}
	_, size := utf8.DecodeLastRuneInString(text[:mapping])
	t.add(mapping-size, mapping, ScriptTokenPunctuation)
	for _, part := range parts {
		if part.start > mapping {
			t.add(part.start-1, part.start, ScriptTokenPunctuation)
		}
		key := skipSpace(text, part.start, part.end)
		keyEnd := key + len(part.language)
		t.add(key, keyEnd, ScriptTokenLanguage)
		separator := skipSpace(text, keyEnd, part.literalStart)
		t.add(separator, separator+1, ScriptTokenPunctuation)
		if part.end < end {
			t.add(part.end, part.end+1, ScriptTokenPunctuation)
		}
	}
}

// body is Text on the option line and Translation on its translation lines.
func (t *scriptTokenWriter) optionLabel(text string, label optionLabel, body ScriptTokenKind) {
	t.add(label.bracketStart, label.bracketStart+1, ScriptTokenPunctuation)
	if label.language != "" {
		start := skipSpace(text, label.bracketStart+1, label.start)
		colon := start + strings.IndexAny(text[start:label.start], ":：")
		if colon >= start {
			t.colon(text, start, colon, OptionTranslation)
		}
		t.add(label.start, label.end, body)
	}
	t.add(label.bracketEnd-1, label.bracketEnd, ScriptTokenPunctuation)
}

func (t *scriptTokenWriter) transfer(text string, start, end int) {
	if !strings.HasPrefix(text[start:end], "->") && !strings.HasPrefix(text[start:end], "=>") {
		return
	}
	t.add(start, start+2, ScriptTokenFlow)
	from, to := skipSpace(text, start+2, end), trimSpaceEnd(text, start+2, end)
	if from >= to {
		return
	}
	target := text[from:to]
	if jumpKind(target) != Jump {
		t.add(from, to, ScriptTokenKeyword)
	} else if ValidSectionName(target) || IsProjectFlowTarget(target) {
		t.add(from, to, ScriptTokenSection)
	}
}

func (t *scriptTokenWriter) tag(text string, tag Tag) {
	nameEnd := tag.Start + 1 + len(tag.Name)
	t.addCategory(tag.Start, nameEnd, ScriptTokenTagName, tag.Category)
	if nameEnd >= tag.End {
		return
	}
	t.arguments(text, nameEnd, tag.End-1, tag.Category, false)
}

func (t *scriptTokenWriter) arguments(text string, open, close int, category TagCategory, inner bool) {
	t.add(open, open+1, ScriptTokenPunctuation)
	for at := open + 1; at < close; {
		end := tagArgumentEnd(text, at, close, ",")
		start, stop := skipSpace(text, at, end), trimSpaceEnd(text, at, end)
		if start < stop {
			separator := tagArgumentEnd(text, start, stop, "=:")
			if separator < stop {
				keyEnd := trimSpaceEnd(text, start, separator)
				key := text[start:keyEnd]
				if inner && tagdef.ValidValueName(key) || !inner && validTagName(key) {
					t.addCategory(start, keyEnd, ScriptTokenArgKey, category)
					t.add(separator, separator+1, ScriptTokenPunctuation)
					start = skipSpace(text, separator+1, stop)
				} else {
					start = stop // Leave the unrecognized argument as text.
				}
			}
			if start < stop {
				if name := tagdef.ValueName(text[start:stop]); !inner && name != "" && argumentsEnd(text, start+len(name), stop) == stop {
					t.addCategory(start, start+len(name), ScriptTokenArgValue, category)
					t.arguments(text, start+len(name), stop-1, category, true)
				} else if scriptTagValue(text, start, stop) {
					t.addCategory(start, stop, ScriptTokenArgValue, category)
				}
			}
		}
		if end < close {
			t.add(end, end+1, ScriptTokenPunctuation)
		}
		at = end + 1
	}
	t.add(close, close+1, ScriptTokenPunctuation)
}

func scriptTagValue(text string, start, end int) bool {
	switch text[start] {
	case '"', '\'', '`':
		return quotedEnd(text, start, end) == end
	default:
		return !strings.ContainsAny(text[start:end], "()")
	}
}
