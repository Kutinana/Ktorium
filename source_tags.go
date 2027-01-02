package ktory

import (
	"iter"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"ktorium/internal/tagdef"
)

// SourceLineTags reads tags on a physical line, accounting for comments and
// for tags written after the closing fence of a multiline text span.
func SourceLineTags(text string, lines []Line, index int) []Tag {
	line := lines[index]
	if line.Kind == RawContinuation && line.Owner >= 0 {
		if index+1 < len(lines) && lines[index+1].Kind == RawContinuation {
			return nil
		}
		owner := lines[line.Owner]
		fence, _ := rawFence(text[owner.BodyStart:owner.BodyEnd], 0)
		for _, continuation := range lines[line.Owner+1 : index] {
			fence, _ = rawFence(text[continuation.Start:continuation.End], fence)
		}
		end, pending := scanScriptComment(text, line.Start, line.End, true, fence)
		if pending == 0 {
			_, tags := trailingTags(text, line.Start, end)
			return tags
		}
		return nil
	}
	if line.Kind == Header || line.Kind == LanguageDeclaration {
		return nil
	}
	raw := line.IsBeat() || line.Kind == Translation || line.Kind == Option || line.Kind == OptionTranslation
	end, pending := scanScriptComment(text, line.ContentStart, line.End, raw, 0)
	if pending != 0 {
		return nil
	}
	if end < line.End {
		parsed := classifyLine(text, line.Start, trimSpaceEnd(text, line.ContentStart, end), line.Next)
		return parsed.Tags
	}
	return line.Tags
}

type TagArguments struct {
	Positional      []any
	Named           map[string]any
	Duplicate       string
	NestedDuplicate string
	TooDeep         bool
	Malformed       bool
	NonFinite       bool
}

// Arguments mirrors the shape of Core's JSON values for source-side checks.
func (tag Tag) Arguments(text string) TagArguments {
	args, _ := tag.arguments(text, false)
	return args
}

// SourceLineArguments scans a tag chain for diagnostics. Once a structured
// value occurs, Core checks separators in the following tags as well.
func SourceLineArguments(text string, lines []Line, index int) iter.Seq2[string, TagArguments] {
	return func(yield func(string, TagArguments) bool) {
		tags := SourceLineTags(text, lines, index)
		if len(tags) == 0 {
			if name := incompleteParameterizedTag(text, lines[index]); name != "" {
				yield(name, TagArguments{Malformed: true})
			}
			return
		}
		structured := false
		for _, tag := range tags {
			args, next := tag.arguments(text, structured)
			if !yield(tag.Name, args) {
				return
			}
			structured = next
		}
	}
}

func (tag Tag) arguments(text string, structured bool) (TagArguments, bool) {
	args := TagArguments{Named: make(map[string]any)}
	open := strings.IndexByte(text[tag.Start:tag.End], '(')
	if open < 0 {
		return args, structured
	}
	start, end := tag.Start+open+1, tag.End-1
	if text[end] != ')' {
		args.Malformed = true
		return args, structured
	}
	structured = structured || tagArgumentEnd(text, start, end, "(") < end
	args.parse(text, start, end, false, structured)
	return args, structured
}

func (args *TagArguments) parse(text string, start, end int, inner, structured bool) {
	if structured {
		end = trimSpaceEnd(text, start, end)
		if end == start {
			return
		}
		if text[end-1] == ',' {
			args.Malformed = true
		}
	}
	// Keep project keys in their original spelling, folding only for
	// duplicate detection. The editor looks up outer keys by folded name.
	var innerKeys map[string]bool
	if inner {
		innerKeys = make(map[string]bool)
	}
	for at := start; at < end; {
		stop := tagArgumentEnd(text, at, end, ",")
		from, to := skipSpace(text, at, stop), trimSpaceEnd(text, at, stop)
		at = stop + 1
		if from >= to {
			args.Malformed = args.Malformed || structured
			continue
		}
		delimiter := tagArgumentEnd(text, from, to, "=:")
		if delimiter == to {
			args.Positional = append(args.Positional, args.value(text[from:to], inner, structured))
			continue
		}
		key := strings.TrimSpace(text[from:delimiter])
		if structured && (key == "" || strings.ContainsRune(key, '(') || inner && !tagdef.ValidValueName(key)) {
			args.Malformed = true
		}
		name := strings.ToLower(key)
		_, exists := args.Named[name]
		if inner {
			exists = innerKeys[name]
			innerKeys[name] = true
		} else {
			key = name
		}
		if exists && args.Duplicate == "" {
			args.Duplicate = name
		}
		args.Named[key] = args.value(strings.TrimSpace(text[delimiter+1:to]), inner, structured)
	}
}

func (args *TagArguments) value(raw string, inner, structured bool) any {
	if !structured {
		return tagScalar(raw)
	}
	if raw == "" {
		args.Malformed = true
		return nil
	}
	if raw[0] == '"' || raw[0] == '\'' {
		if quotedEnd(raw, 0, len(raw)) != len(raw) {
			args.Malformed = true
			return nil
		}
		return tagScalar(raw)
	}
	if !strings.ContainsRune(raw, '(') {
		if strings.ContainsRune(raw, '=') {
			args.Malformed = true
			return nil
		}
		value, nonFinite := scanTagScalar(raw)
		if inner && nonFinite {
			args.NonFinite = true
			return nil
		}
		return value
	}
	name := tagdef.ValueName(raw)
	if name == "" || argumentsEnd(raw, len(name), len(raw)) != len(raw) {
		args.Malformed = true
		return nil
	}
	if inner {
		args.TooDeep = true
		return nil
	}
	nested := TagArguments{Positional: []any{}, Named: make(map[string]any)}
	nested.parse(raw, len(name)+1, len(raw)-1, true, true)
	if nested.Duplicate != "" && args.NestedDuplicate == "" {
		args.NestedDuplicate = name + "." + nested.Duplicate
	}
	args.TooDeep = args.TooDeep || nested.TooDeep
	args.Malformed = args.Malformed || nested.Malformed
	args.NonFinite = args.NonFinite || nested.NonFinite
	return map[string]any{"name": name, "positionalArgs": nested.Positional, "namedArgs": nested.Named}
}

func tagScalar(text string) any {
	value, _ := scanTagScalar(text)
	return value
}

// Core serializes non-finite outer scalars as strings and rejects them inside
// parameterized values. Inf, hex floats and numeric underscores are plain text.
func scanTagScalar(text string) (any, bool) {
	if len(text) > 1 && (text[0] == '"' || text[0] == '\'') && text[len(text)-1] == text[0] {
		return unescapeTagArg(text[1:len(text)-1], text[0]), false
	}
	switch strings.ToLower(text) {
	case "true":
		return true, false
	case "false":
		return false, false
	case "nan", "+nan", "-nan", "infinity", "+infinity", "-infinity":
		return text, true
	}
	for _, c := range text {
		if !(c >= '0' && c <= '9' || c == '.' || c == 'e' || c == 'E' || c == '+' || c == '-') {
			return text, false
		}
	}
	n, err := strconv.ParseFloat(text, 64)
	if math.IsInf(n, 0) || math.IsNaN(n) {
		return text, true
	}
	if err == nil {
		return n, false
	}
	return text, false
}

// A partial chain cannot be returned by SourceLineTags: refactoring and asset
// lookup must only see complete tags. Recover its name for diagnostics alone.
func incompleteParameterizedTag(text string, line Line) string {
	start := line.ContentStart
	switch line.Kind {
	case Command, Attachment, Dialogue, Narration, Translation, Option, OptionTranslation:
	default:
		return ""
	}
	if strings.Count(text[start:line.End], "(") < 2 {
		return ""
	}
	raw := line.Kind != Command && line.Kind != Attachment
	end, _ := scanScriptComment(text, start, line.End, raw, 0)
	fence := 0
	for at := start; at < end; at++ {
		if raw && text[at] == '\'' {
			after := singleQuoteRunEnd(text, at, end)
			width := after - at
			if fence > 0 && width == fence {
				fence = 0
			} else if fence == 0 && width >= 3 {
				fence = width
			}
			at = after - 1
			continue
		}
		if fence == 0 && text[at] == '"' {
			if after := quotedEnd(text, at, end); after >= 0 {
				at = after - 1
				continue
			}
		}
		if fence > 0 || text[at] != '.' {
			continue
		}
		if at > start {
			prev, _ := utf8.DecodeLastRuneInString(text[start:at])
			if !unicode.IsSpace(prev) && prev != '#' && prev != ')' {
				continue
			}
		}
		open := at + 1
		for open < end && tagNameByte(text[open]) {
			open++
		}
		if open == end || text[open] != '(' || !validTagName(text[at+1:open]) {
			continue
		}
		close := argumentsEnd(text, open, end)
		until := end
		if close >= 0 {
			until = close - 1
		}
		if tagArgumentEnd(text, open+1, until, "(") < until && (close < 0 || skipSpace(text, close, end) < end) {
			return text[at+1 : open]
		}
		if close < 0 {
			return ""
		}
		at = close - 1
	}
	return ""
}

// TransferTarget returns the branch destination without a trailing comment.
func TransferTarget(text string, line Line) OptionTransfer {
	if line.Kind != Jump && line.Kind != Call && line.Kind != Option {
		return OptionTransfer{}
	}
	var end int
	if line.Kind == Option {
		end = optionSyntaxEnd(text, line.ContentStart, line.End)
	} else {
		end = scriptSyntaxEnd(text, line.ContentStart, line.End)
	}
	parsed := classifyLine(text, line.Start, end, line.Next)
	if parsed.Kind == Option {
		return parsed.OptionTransfer
	}
	return OptionTransfer{Kind: parsed.Kind, Target: text[parsed.BodyStart:parsed.BodyEnd]}
}
