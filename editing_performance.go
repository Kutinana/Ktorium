package ktory

import (
	"strings"
	"time"
	"unicode/utf8"
)

func (e *Editor) continuePerformance(block Block) bool {
	line := block.Line
	if block.ID == e.performanceRaw {
		// Classify a completed opener as we leave its raw editing row.
		line = classifyLine(e.Text, line.Start, line.End, line.Next)
		if line.Kind != Section && line.Kind != Option && !isChoice(e.Text, line) {
			return false
		}
		e.finishPerformanceRaw()
	}
	index := block.LineIndex
	switch {
	case line.Kind == Section:
		draft := e.makeDraft(e.sectionDraftLine(index), e.sectionBodyIndent(index), 0, -1, SpeakerField)
		draft.shorthand = true
	case line.Kind == Option:
		option := e.structure.options[index]
		end := e.optionBranchEnd(index)
		indent := e.lineIndent(index) + "  "
		for i := option.afterText + 1; i < end; i++ {
			if candidate := e.Script.Lines[i]; candidate.Kind != Blank && candidate.Indent > line.Indent {
				indent = e.lineIndent(i)
				break
			}
		}
		e.makeDraft(option.afterText+1, indent, e.structure.depth[index], index, SpeakerField)
	case isChoice(e.Text, line):
		e.makeDraft(index+1, e.lineIndent(index)+"  ", 0, -1, SpeakerField)
		e.materializePerformanceRaw("* ", time.Time{}, false, false)
	default:
		return false
	}
	return true
}

func (e *Editor) startPerformanceRaw(text string, at time.Time, paste bool) bool {
	const ascii, fullwidth = "#*+.@/[=-", "＃＊＋．＠／［＝－"
	first, size := utf8.DecodeRuneInString(text)
	if index := strings.IndexRune(fullwidth, first); index >= 0 {
		first = rune(ascii[utf8.RuneCountInString(fullwidth[:index])])
	}
	if !strings.ContainsRune(ascii, first) {
		return false
	}
	text = string(first) + text[size:]
	sibling := (first == '*' || first == '+') && e.atBranchEnd(e.draft)
	if sibling {
		e.draft.indent = e.lineIndent(e.draft.option)
		text = string(first) + " " + strings.TrimLeft(text[1:], " \t")
	}
	e.materializePerformanceRaw(text, at, !paste, !sibling)
	return true
}

func (e *Editor) materializePerformanceRaw(text string, at time.Time, typing, provisional bool) {
	draft := e.draft
	e.record(0, at, typing)
	e.draft = nil
	if provisional {
		e.performanceRaw = draft.id
	}
	if typing {
		e.typing.field = RawField
	}
	edit := e.draftSourceEdit(draft, text)
	e.apply(edit)
	atEnd := draft.at + len(draft.prefix) + len(draft.indent) + len(text)
	e.place(e.positionAt(atEnd, RawField), false)
}

func (e *Editor) finishPerformanceRaw() {
	if e.performanceRaw == 0 {
		return
	}
	e.performanceRaw = 0
	e.Script = parseWithBareTags(e.Text, -1, e.allowsBareStageTag)
	e.structure = buildStructure(e.Text, e.Script)
	e.project()
}

// optionBranchEnd also recognizes a branch under an unmatched option while
// its #choice opener is still being written.
func (e *Editor) optionBranchEnd(index int) int {
	option := e.structure.options[index]
	if option.group >= 0 {
		return option.end
	}
	lines := e.Script.Lines
	for i := index + 1; i < len(lines); i++ {
		line := lines[i]
		if !skippedSectionLine(line, e.Text[line.ContentStart:line.End]) && line.Indent <= lines[index].Indent &&
			(line.Kind != OptionTranslation || line.Owner != index) {
			return i
		}
	}
	return len(lines)
}
