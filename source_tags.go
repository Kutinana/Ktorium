package ktory

import (
	"strconv"
	"strings"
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
	Positional []any
	Named      map[string]any
	Duplicate  string
}

// Arguments returns the scalar values used by Core's tag syntax.
func (tag Tag) Arguments(text string) TagArguments {
	args := TagArguments{Named: make(map[string]any)}
	open := strings.IndexByte(text[tag.Start:tag.End], '(')
	if open < 0 {
		return args
	}
	end := tag.End - 1
	for at := tag.Start + open + 1; at < end; {
		stop := tagArgumentEnd(text, at, end, ",")
		from, to := skipSpace(text, at, stop), trimSpaceEnd(text, at, stop)
		at = stop + 1
		if from >= to {
			continue
		}
		delimiter := tagArgumentEnd(text, from, to, "=:")
		if delimiter == to {
			args.Positional = append(args.Positional, tagScalar(text[from:to]))
			continue
		}
		name := strings.ToLower(strings.TrimSpace(text[from:delimiter]))
		if _, exists := args.Named[name]; exists && args.Duplicate == "" {
			args.Duplicate = name
		}
		args.Named[name] = tagScalar(strings.TrimSpace(text[delimiter+1 : to]))
	}
	return args
}

func tagScalar(text string) any {
	if len(text) > 1 && (text[0] == '"' || text[0] == '\'') && text[len(text)-1] == text[0] {
		return unescapeTagArg(text[1:len(text)-1], text[0])
	}
	switch strings.ToLower(text) {
	case "true":
		return true
	case "false":
		return false
	}
	if value, err := strconv.ParseFloat(text, 64); err == nil {
		return value
	}
	return text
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
