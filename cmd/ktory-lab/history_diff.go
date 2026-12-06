package main

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	ktory "ktory-lab"
)

type historyDiffKind uint8

const (
	historyEqual historyDiffKind = iota
	historyRemoved
	historyAdded
	historyFolded
)

type historyTextChange struct{ Start, End int }

type historyDiffRow struct {
	Kind             historyDiffKind
	Text             string
	OldLine, NewLine int // One-based physical line numbers. Zero means absent.
	Hunk             int // Index in Hunks, or -1 for rows outside a hunk.
	Changes          []historyTextChange
	Omitted          int
	Hidden           []historyDiffRow
}

type historyDiffHunk struct {
	Section string
	Edits   []ktory.ScriptSettingsEdit
}

type historyDiff struct {
	Rows  []historyDiffRow
	Hunks []historyDiffHunk
}

type historySource struct {
	text  string
	lines []ktory.Line
	raw   []string
}

func newHistorySource(text string) historySource {
	lines := ktory.Parse(text).Lines
	if lines[len(lines)-1].Start == len(text) {
		// The editor has a cursor slot after the last line terminator. It has
		// no source bytes and should not appear as an added or removed line.
		lines = lines[:len(lines)-1]
	}
	raw := make([]string, len(lines))
	for i, line := range lines {
		raw[i] = text[line.Start:line.Next]
	}
	return historySource{text: text, lines: lines, raw: raw}
}

func (s historySource) offset(line int) int {
	if line == len(s.lines) {
		return len(s.text)
	}
	return s.lines[line].Start
}

func (s historySource) lineText(line int) string {
	span := s.lines[line]
	return s.text[span.Start:span.End]
}

func historySourceRows(text string) []historyDiffRow {
	source := newHistorySource(text)
	rows := make([]historyDiffRow, len(source.lines))
	for i := range rows {
		rows[i] = historyDiffRow{Kind: historyEqual, Text: source.lineText(i), OldLine: i + 1, Hunk: -1}
	}
	return rows
}

func compareScriptHistory(snapshot, current string) historyDiff {
	old, next := newHistorySource(snapshot), newHistorySource(current)
	var result historyDiff
	const contextLines = 2
	const mergeGap = 3
	index := -1
	type equalRun struct{ old, next, count int }
	var pending equalRun
	addContext := func(from, to, hunk int) {
		for i := from; i < to; i++ {
			result.Rows = append(result.Rows, historyDiffRow{Kind: historyEqual, Text: old.lineText(pending.old + i),
				OldLine: pending.old + i + 1, NewLine: pending.next + i + 1, Hunk: hunk})
		}
	}
	addFold := func(from, to int) {
		if from >= to {
			return
		}
		hidden := make([]historyDiffRow, 0, to-from)
		for i := from; i < to; i++ {
			hidden = append(hidden, historyDiffRow{Kind: historyEqual, Text: old.lineText(pending.old + i),
				OldLine: pending.old + i + 1, NewLine: pending.next + i + 1, Hunk: -1})
		}
		result.Rows = append(result.Rows, historyDiffRow{
			Kind: historyFolded, OldLine: hidden[0].OldLine, NewLine: hidden[0].NewLine,
			Hunk: -1, Omitted: len(hidden), Hidden: hidden,
		})
	}
	walkHistoryDiff(myersHistory(old.raw, next.raw), func(o, oe, n, ne int, equal bool) {
		if equal {
			pending = equalRun{o, n, oe - o}
			return
		}

		if index >= 0 && pending.count <= mergeGap {
			addContext(0, pending.count, index)
		} else {
			tail := 0
			if index >= 0 {
				tail = min(contextLines, pending.count)
				addContext(0, tail, index)
			}
			head := max(tail, pending.count-contextLines)
			addFold(tail, head)
			section := ""
			if n < ne {
				section = next.lines[n].Section
			}
			if o < oe {
				section = old.lines[o].Section
			}
			index = len(result.Hunks)
			result.Hunks = append(result.Hunks, historyDiffHunk{Section: section})
			addContext(head, pending.count, index)
		}
		pending = equalRun{}
		start, end := next.offset(n), next.offset(ne)
		replacement := snapshot[old.offset(o):old.offset(oe)]
		result.Hunks[index].Edits = append(result.Hunks[index].Edits, ktory.ScriptSettingsEdit{
			Start: start, End: end, Text: replacement,
			BeforeLine: start == end && start < len(current) &&
				(strings.HasSuffix(replacement, "\n") || strings.HasSuffix(replacement, "\r")),
		})
		row := len(result.Rows)
		for i := o; i < oe; i++ {
			result.Rows = append(result.Rows, historyDiffRow{Kind: historyRemoved, Text: old.lineText(i), OldLine: i + 1, Hunk: index})
		}
		for i := n; i < ne; i++ {
			result.Rows = append(result.Rows, historyDiffRow{Kind: historyAdded, Text: next.lineText(i), NewLine: i + 1, Hunk: index})
		}
		for i := range min(oe-o, ne-n) {
			removed := &result.Rows[row+i]
			added := &result.Rows[row+oe-o+i]
			removed.Changes, added.Changes = historyInlineChanges(removed.Text, added.Text)
		}
	})
	if index >= 0 {
		tail := min(contextLines, pending.count)
		addContext(0, tail, index)
		addFold(tail, pending.count)
	} else if pending.count >= 5 {
		addFold(0, pending.count)
	} else {
		addContext(0, pending.count, -1)
	}
	return result
}

func historyInlineChanges(old, next string) ([]historyTextChange, []historyTextChange) {
	if old == next {
		// The line terminator changed. The visible words have no inline range.
		return nil, nil
	}
	oldRunes, nextRunes := []rune(old), []rune(next)
	ops := myersHistory(oldRunes, nextRunes)
	shared := 0
	for _, op := range ops {
		if op.kind == historyEqual {
			shared += op.count
		}
	}
	if shared == 0 || shared*2 < max(len(oldRunes), len(nextRunes)) {
		return nil, nil
	}
	removed, added := []historyTextChange{}, []historyTextChange{}
	oldOffsets, nextOffsets := historyRuneOffsets(old, len(oldRunes)), historyRuneOffsets(next, len(nextRunes))
	walkHistoryDiff(ops, func(o, oe, n, ne int, equal bool) {
		if !equal {
			if o < oe {
				removed = append(removed, historyTextChange{oldOffsets[o], oldOffsets[oe]})
			}
			if n < ne {
				added = append(added, historyTextChange{nextOffsets[n], nextOffsets[ne]})
			}
		}
	})
	return removed, added
}

func historyRuneOffsets(text string, count int) []int {
	offsets := make([]int, 0, count+1)
	for i := range text {
		offsets = append(offsets, i)
	}
	return append(offsets, len(text))
}

type historySummary struct {
	Added, Removed int
	Total          int
	Oldest         bool
	FirstSection   string
	Sections       int
}

func summarizeScriptHistory(root, path string, snapshots []scriptSnapshot) ([]historySummary, error) {
	summaries := make([]historySummary, len(snapshots))
	if len(snapshots) == 0 {
		return summaries, nil
	}
	oldest := len(snapshots) - 1
	summaries[oldest] = historySummary{Oldest: true, Total: snapshots[oldest].Words}
	if oldest == 0 {
		return summaries, nil
	}
	latest, err := readRawScriptSnapshot(root, path, snapshots[0].File)
	if err != nil {
		return nil, err
	}
	for i := 1; i < len(snapshots); i++ {
		previous, err := readRawScriptSnapshot(root, path, snapshots[i].File)
		if err != nil {
			return nil, err
		}
		summaries[i-1] = summarizeHistoryChange(previous, latest)
		latest = previous
	}
	return summaries, nil
}

func summarizeHistoryChange(previous, latest string) historySummary {
	if previous == latest || !validScriptSnapshotText(previous) || !validScriptSnapshotText(latest) {
		return historySummary{}
	}
	old, next := newHistorySource(previous), newHistorySource(latest)
	var summary historySummary
	sections := make(map[string]bool)
	addSection := func(name string) {
		if len(sections) == 0 {
			summary.FirstSection = name
		}
		sections[name] = true
	}
	walkHistoryDiff(myersHistory(old.raw, next.raw), func(o, oe, n, ne int, equal bool) {
		if equal {
			return
		}
		for _, line := range old.lines[o:oe] {
			addSection(line.Section)
		}
		for _, line := range next.lines[n:ne] {
			addSection(line.Section)
		}
	})
	summary.Sections = len(sections)

	oldStory := historyCountableStory(previous)
	newStory := historyCountableStory(latest)
	walkHistoryDiff(myersHistory(oldStory, newStory), func(o, oe, n, ne int, equal bool) {
		if equal {
			return
		}
		pairs := min(oe-o, ne-n)
		for i := range pairs {
			for _, op := range myersHistory([]rune(oldStory[o+i]), []rune(newStory[n+i])) {
				switch op.kind {
				case historyRemoved:
					summary.Removed += op.count
				case historyAdded:
					summary.Added += op.count
				}
			}
		}
		for _, text := range oldStory[o+pairs : oe] {
			summary.Removed += utf8.RuneCountInString(text)
		}
		for _, text := range newStory[n+pairs : ne] {
			summary.Added += utf8.RuneCountInString(text)
		}
	})
	return summary
}

func historyCountableStory(source string) []string {
	story := ktory.NewEditor(source).OriginalStoryLines()
	count := 0
	for _, line := range story {
		line = strings.Map(func(r rune) rune {
			if unicode.IsPunct(r) {
				return -1
			}
			return r
		}, line)
		if line != "" {
			story[count] = line
			count++
		}
	}
	return story[:count]
}

type historyDay uint8

const (
	historyToday historyDay = iota
	historyYesterday
	historyEarlier
)

func scriptHistoryDay(at, now time.Time) historyDay {
	year, month, day := now.Date()
	today := time.Date(year, month, day, 0, 0, 0, 0, now.Location())
	if !at.Before(today) {
		return historyToday
	}
	if !at.Before(today.AddDate(0, 0, -1)) {
		return historyYesterday
	}
	return historyEarlier
}

type historyDiffOp struct {
	kind  historyDiffKind
	count int
}

// Walk equal runs and contiguous change blocks, keeping indices in both texts.
func walkHistoryDiff(ops []historyDiffOp, visit func(old, oldEnd, next, nextEnd int, equal bool)) {
	old, next := 0, 0
	for len(ops) > 0 {
		previousOld, previousNext := old, next
		if first := ops[0]; first.kind == historyEqual {
			old, next = old+first.count, next+first.count
			visit(previousOld, old, previousNext, next, true)
			ops = ops[1:]
			continue
		}
		for len(ops) > 0 && ops[0].kind != historyEqual {
			if ops[0].kind == historyRemoved {
				old += ops[0].count
			} else {
				next += ops[0].count
			}
			ops = ops[1:]
		}
		visit(previousOld, old, previousNext, next, false)
	}
}

// Use the middle overlap of the forward and reverse Myers edit frontiers to
// recover a shortest edit script, without storing a trace for every distance.
func myersHistory[T comparable](old, next []T) []historyDiffOp {
	var ops []historyDiffOp
	appendOp := func(kind historyDiffKind, count int) {
		if count == 0 {
			return
		}
		if len(ops) > 0 && ops[len(ops)-1].kind == kind {
			ops[len(ops)-1].count += count
			return
		}
		ops = append(ops, historyDiffOp{kind, count})
	}
	var compare func([]T, []T)
	compare = func(a, b []T) {
		prefix := 0
		for prefix < min(len(a), len(b)) && a[prefix] == b[prefix] {
			prefix++
		}
		appendOp(historyEqual, prefix)
		a, b = a[prefix:], b[prefix:]
		suffix := 0
		for suffix < min(len(a), len(b)) && a[len(a)-1-suffix] == b[len(b)-1-suffix] {
			suffix++
		}
		a, b = a[:len(a)-suffix], b[:len(b)-suffix]
		switch {
		case len(a) == 0:
			appendOp(historyAdded, len(b))
		case len(b) == 0:
			appendOp(historyRemoved, len(a))
		default:
			x, y, found := historyMiddle(a, b)
			if found && (x != 0 || y != 0) && (x != len(a) || y != len(b)) {
				compare(a[:x], b[:y])
				compare(a[x:], b[y:])
			} else {
				appendOp(historyRemoved, len(a))
				appendOp(historyAdded, len(b))
			}
		}
		appendOp(historyEqual, suffix)
	}
	compare(old, next)
	return ops
}

func historyMiddle[T comparable](a, b []T) (int, int, bool) {
	if len(a)+len(b) > 4096 && !historySharesValue(a, b) {
		return 0, 0, false
	}
	delta := len(a) - len(b)
	odd := delta%2 != 0
	limit := (len(a) + len(b) + 1) / 2
	offset := limit + 1
	forward, reverse := make([]int, 2*limit+3), make([]int, 2*limit+3)
	for i := range forward {
		forward[i], reverse[i] = -1, -1
	}
	forward[offset+1], reverse[offset+1] = 0, 0
	for d := 0; d < limit; d++ {
		for k := -d; k <= d; k += 2 {
			x := historyAdvance(forward, offset, d, k)
			y := x - k
			for x < len(a) && y < len(b) && a[x] == b[y] {
				x, y = x+1, y+1
			}
			forward[offset+k] = x
			other := delta - k
			if odd && -d < other && other < d && x <= len(a) && y <= len(b) {
				back := reverse[offset+other]
				if back >= 0 && x >= len(a)-back {
					return x, y, true
				}
			}
		}
		for k := -d; k <= d; k += 2 {
			x := historyAdvance(reverse, offset, d, k)
			y := x - k
			for x < len(a) && y < len(b) && a[len(a)-1-x] == b[len(b)-1-y] {
				x, y = x+1, y+1
			}
			reverse[offset+k] = x
			other := delta - k
			if !odd && -d <= other && other <= d && x <= len(a) && y <= len(b) {
				front := forward[offset+other]
				if front >= len(a)-x && front <= len(a) && front-other <= len(b) {
					return front, front - other, true
				}
			}
		}
	}
	return 0, 0, false
}

func historyAdvance(frontier []int, offset, distance, diagonal int) int {
	if diagonal == -distance || diagonal != distance && frontier[offset+diagonal-1] < frontier[offset+diagonal+1] {
		return frontier[offset+diagonal+1]
	}
	return frontier[offset+diagonal-1] + 1
}

func historySharesValue[T comparable](a, b []T) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	values := make(map[T]struct{}, len(a))
	for _, value := range a {
		values[value] = struct{}{}
	}
	for _, value := range b {
		if _, ok := values[value]; ok {
			return true
		}
	}
	return false
}
