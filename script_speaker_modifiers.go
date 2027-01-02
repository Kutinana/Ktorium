package ktory

import (
	"slices"
	"strings"
	"unicode"
)

type speakerModifierLine struct {
	index int
	tags  []Tag
}

func speakerModifierTags(text string, line Line) ([]Tag, bool) {
	end := scriptSyntaxEnd(text, line.ContentStart, line.End)
	tags, stop := tagChain(text, line.ContentStart, end, nil)
	if stop != end || len(tags) == 0 {
		return nil, false
	}
	for _, tag := range tags {
		// Core allows letters, digits and underscores in a decorator name.
		if strings.ContainsRune(tag.Name, '-') {
			return nil, false
		}
	}
	return tags, true
}

func isPortrait(tag Tag) bool { return strings.EqualFold(tag.Name, "portrait") }

func (item speakerSource) firstTag(name string) (Tag, bool) {
	for _, line := range item.modifierLines {
		for _, tag := range line.tags {
			if strings.EqualFold(tag.Name, name) {
				return tag, true
			}
		}
	}
	return Tag{}, false
}

type tagRun struct{ first, last int }

// Runs retain separators inside a sequence and identify its boundaries in the
// physical source line. Portraits divide the editable text into separate runs.
func modifierRuns(tags []Tag, match func(Tag) bool) []tagRun {
	var runs []tagRun
	for i, tag := range tags {
		if !match(tag) {
			continue
		}
		if len(runs) > 0 && runs[len(runs)-1].last == i-1 {
			runs[len(runs)-1].last = i
		} else {
			runs = append(runs, tagRun{i, i})
		}
	}
	return runs
}

func otherModifier(tag Tag) bool { return !isPortrait(tag) }

func (e *Editor) speakerOtherModifiers(lines []speakerModifierLine) string {
	display := make([]string, 0, len(lines))
	for _, line := range lines {
		var pieces []string
		for _, run := range modifierRuns(line.tags, otherModifier) {
			pieces = append(pieces, e.Text[line.tags[run.first].Start:line.tags[run.last].End])
		}
		if len(pieces) > 0 {
			display = append(display, strings.Join(pieces, " "))
		}
	}
	return strings.Join(display, "\n")
}

func (e *Editor) SetScriptSpeakerModifiers(key int, value string) error {
	item, _, err := e.speakerSource(key)
	if err != nil {
		return err
	}
	value = strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\r", "\n")
	if value == item.Modifiers {
		return nil
	}
	type modifierInput struct {
		source string
		tags   []Tag
	}
	var input []modifierInput
	for line := range strings.SplitSeq(value, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		tags, ok := speakerModifierTags(line, Line{End: len(line)})
		if !ok || tags[len(tags)-1].End != len(line) || slices.ContainsFunc(tags, isPortrait) {
			return ErrSpeakerModifiers
		}
		input = append(input, modifierInput{line, tags})
	}
	var edits []sourceEdit
	for _, line := range item.modifierLines {
		runs := modifierRuns(line.tags, otherModifier)
		if len(runs) == 0 {
			continue
		}
		if len(input) == 0 {
			if len(runs) == 1 && runs[0] == (tagRun{0, len(line.tags) - 1}) {
				edits = append(edits, e.removeSpeakerSyntaxLine(line.index))
			} else {
				for _, run := range runs {
					edits = append(edits, removeModifierRun(line.tags, run))
				}
			}
			continue
		}
		next := input[0]
		input = input[1:]
		at := 0
		for i, run := range runs {
			count := run.last - run.first + 1
			remainingRuns := len(runs) - 1 - i
			end := min(len(next.tags), at+count)
			if remainingRuns == 0 {
				end = len(next.tags)
			} else if end > at {
				// Leave at least one tag for the following editable run
				// when there are enough tags left to keep it occupied.
				end = min(end, max(at+1, len(next.tags)-remainingRuns))
			}
			if end == at {
				edits = append(edits, removeModifierRun(line.tags, run))
				continue
			}
			edits = append(edits, sourceEdit{start: line.tags[run.first].Start, end: line.tags[run.last].End,
				text: next.source[next.tags[at].Start:next.tags[end-1].End]})
			at = end
		}
	}
	if len(input) > 0 {
		after, indent := e.modifierInsertion(item)
		rows := make([]string, len(input))
		for i, next := range input {
			rows[i] = indent + next.source
		}
		edits = append(edits, e.insertTranslationLine(after, strings.Join(rows, e.eol(after))))
	}
	e.applyScriptSettings(edits...)
	return nil
}

func removeModifierRun(tags []Tag, run tagRun) sourceEdit {
	start, end := tags[run.first].Start, tags[run.last].End
	if run.first > 0 {
		start = tags[run.first-1].End
	} else if run.last+1 < len(tags) {
		end = tags[run.last+1].Start
	}
	return sourceEdit{start: start, end: end}
}

func (e *Editor) modifierInsertion(item speakerSource) (after int, indent string) {
	if len(item.modifierLines) > 0 {
		last := item.modifierLines[len(item.modifierLines)-1]
		return last.index, e.lineIndent(last.index)
	}
	return item.Line, e.lineIndent(item.Line) + "  "
}

type portraitArg struct {
	start, end int
	value      string
	quote      byte
	present    bool
}

type portraitArgs struct {
	id, side       portraitArg
	open, appendAt int
	hasArgs        bool
	named          bool
}

func firstTagArgument(text string, tag Tag) string {
	return parsePortrait(text, tag).id.value
}

func parsePortrait(text string, tag Tag) portraitArgs {
	return parseAssetArgs(text, tag, "id")
}

// AssetIDEdit preserves the source spelling around the argument, including
// its quotes and any named arguments before or after it.
func (tag Tag) AssetIDEdit(text, parameter, id string) (ScriptSettingsEdit, bool) {
	arg := parseAssetArgs(text, tag, parameter).id
	if !arg.present {
		return ScriptSettingsEdit{}, false
	}
	return ScriptSettingsEdit{Start: arg.start, End: arg.end, Text: portraitLiteral(id, arg.quote)}, true
}

func parseAssetArgs(text string, tag Tag, parameter string) portraitArgs {
	open := tag.Start + 1 + len(tag.Name)
	a := portraitArgs{open: open, appendAt: open}
	if open == tag.End {
		return a
	}
	end := tag.End - 1
	a.appendAt = end
	position := 0
	for at := open + 1; at < end; {
		stop := tagArgumentEnd(text, at, end, ",")
		from, to := skipSpace(text, at, stop), trimSpaceEnd(text, at, stop)
		at = stop + 1
		if from >= to {
			continue
		}
		a.hasArgs = true
		delimiter := tagArgumentEnd(text, from, to, "=:")
		var slot *portraitArg
		if delimiter < to {
			a.named = true
			switch strings.ToLower(strings.TrimSpace(text[from:delimiter])) {
			case parameter:
				slot = &a.id
			case "side":
				slot = &a.side
			}
			from = skipSpace(text, delimiter+1, to)
		} else if parameter == "speaker" || !strings.EqualFold(tag.Name, "portraitEnter") {
			switch position {
			case 0:
				slot = &a.id
			case 1:
				slot = &a.side
			}
			position++
		}
		if slot != nil {
			start, finish := literalBounds(text, from, to)
			var quote byte
			if start > from {
				quote = text[from]
			}
			*slot = portraitArg{from, to, unescapeTagArg(text[start:finish], quote), quote, true}
		}
	}
	return a
}

func tagArgumentEnd(text string, start, end int, separators string) int {
	for at := start; at < end; at++ {
		switch text[at] {
		case '"', '\'', '`':
			after := quotedEnd(text, at, end)
			if after < 0 {
				return end
			}
			at = after - 1
		case '(':
			if strings.ContainsRune(separators, '(') {
				return at
			}
			after := argumentsEnd(text, at, end)
			if after < 0 {
				return end
			}
			at = after - 1
		default:
			if strings.ContainsRune(separators, rune(text[at])) {
				return at
			}
		}
	}
	return end
}

func unescapeTagArg(text string, quote byte) string {
	if quote == 0 {
		return text
	}
	var arg strings.Builder
	for i := 0; i < len(text); i++ {
		if text[i] == '\\' && i+1 < len(text) {
			i++
		}
		arg.WriteByte(text[i])
	}
	return arg.String()
}

func portraitLiteral(value string, quote byte) string {
	if quote == 0 {
		_, literal := tagScalar(value).(string)
		if !literal || strings.ContainsAny(value, ",()\"'`=:") || strings.ContainsFunc(value, unicode.IsSpace) ||
			strings.Contains(value, "//") ||
			value != "" && (value[0] >= '0' && value[0] <= '9' || value[0] == '-' || value[0] == '+') {
			quote = '"'
		} else {
			return value
		}
	}
	return quotedSpeakerValue(value, quote)
}

func (e *Editor) SetScriptSpeakerPortrait(key int, id, side string) error {
	item, _, err := e.speakerSource(key)
	if err != nil {
		return err
	}
	if id == "" {
		var edits []sourceEdit
		for _, line := range item.modifierLines {
			for _, run := range modifierRuns(line.tags, isPortrait) {
				if run == (tagRun{0, len(line.tags) - 1}) {
					edits = append(edits, e.removeSpeakerSyntaxLine(line.index))
				} else {
					edits = append(edits, removeModifierRun(line.tags, run))
				}
			}
		}
		e.applyScriptSettings(edits...)
		return nil
	}
	if strings.ContainsAny(id, "\r\n") || side != "left" && side != "center" && side != "right" {
		return ErrSpeakerPortrait
	}
	tag, hasPortrait := item.firstTag("portrait")
	if !hasPortrait {
		tagText := ".portrait(" + portraitLiteral(id, 0) + ", " + side + ")"
		if len(item.modifierLines) == 0 {
			after, indent := e.modifierInsertion(item)
			e.applyScriptSettings(e.insertTranslationLine(after, indent+tagText))
		} else {
			line := item.modifierLines[len(item.modifierLines)-1]
			at := line.tags[len(line.tags)-1].End
			e.applyScriptSettings(sourceEdit{start: at, end: at, text: " " + tagText})
		}
		return nil
	}
	a := parsePortrait(e.Text, tag)
	if a.open == tag.End {
		e.applyScriptSettings(sourceEdit{start: tag.End, end: tag.End, text: "(" + portraitLiteral(id, 0) + ", " + side + ")"})
		return nil
	}
	var edits []sourceEdit
	var missing []string
	for _, param := range []struct {
		name, value string
		arg         portraitArg
	}{{"id", id, a.id}, {"side", side, a.side}} {
		if param.arg.present {
			if param.arg.value != param.value {
				edits = append(edits, sourceEdit{start: param.arg.start, end: param.arg.end,
					text: portraitLiteral(param.value, param.arg.quote)})
			}
			continue
		}
		prefix := ""
		if a.named {
			prefix = param.name + "="
		}
		missing = append(missing, prefix+portraitLiteral(param.value, 0))
	}
	if len(missing) > 0 {
		at := trimSpaceEnd(e.Text, a.open+1, a.appendAt)
		value := strings.Join(missing, ", ")
		if a.hasArgs {
			if e.Text[at-1] == ',' {
				value = " " + value
			} else {
				value = ", " + value
			}
		}
		edits = append(edits, sourceEdit{start: at, end: at, text: value})
	}
	e.applyScriptSettings(edits...)
	return nil
}
