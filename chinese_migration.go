package ktory

import (
	"strings"

	"ktorium/internal/locale"
)

// ChineseMigration is a preview for one version of the current manuscript.
// Conflicts count skipped keys. FirstConflict is a one-based source line.
type ChineseMigration struct {
	Conflicts, FirstConflict int
	source, target           string
	offsets                  []int
}

func (m ChineseMigration) Count() int { return len(m.offsets) }

// PlanChineseMigration never infers a writing system from the interface language.
// A beat or option may hold several translations on different physical lines.
// Keep all of its old keys untouched if the rename would make two keys equal.
func (e *Editor) PlanChineseMigration(target string) ChineseMigration {
	target = locale.Normalize(target)
	if target != "zh-Hans" && target != "zh-Hant" {
		return ChineseMigration{}
	}
	m := ChineseMigration{source: e.SourceText(), target: target}
	type key struct{ owner, line, offset int }
	var legacy []key
	used := make(map[int]int)
	for i, line := range e.Script.Lines {
		owner := i
		if (line.Kind == Translation || line.Kind == OptionTranslation) && line.Owner >= 0 {
			owner = line.Owner
		}
		line.visitLanguageKeys(m.source, func(code string, at int) {
			if locale.LegacyChinese(code) {
				legacy = append(legacy, key{owner, i + 1, at})
				used[owner]++
			} else if locale.Equal(code, target) {
				used[owner]++
			}
		})
	}
	for _, k := range legacy {
		if used[k.owner] > 1 {
			if m.Conflicts == 0 {
				m.FirstConflict = k.line
			}
			m.Conflicts++
		} else {
			m.offsets = append(m.offsets, k.offset)
		}
	}
	return m
}

// Apply rewrites only the two bytes of each legacy key. There can be thousands
// of translations, so build the new text and line offsets in one pass.
func (m ChineseMigration) Apply(e *Editor) bool {
	if len(m.offsets) == 0 || e.SourceText() != m.source {
		return false
	}
	var text strings.Builder
	delta := len(m.target) - len("zh")
	text.Grow(len(m.source) + delta*len(m.offsets))
	ids := make([]sourceLineID, len(e.Script.Lines))
	from, n := 0, 0
	for i, line := range e.Script.Lines {
		ids[i] = sourceLineID{start: line.Start + n*delta, id: e.ids[i]}
		for n < len(m.offsets) && m.offsets[n] < line.End {
			at := m.offsets[n]
			text.WriteString(m.source[from:at])
			text.WriteString(m.target)
			from = at + len("zh")
			n++
		}
	}
	text.WriteString(m.source[from:])
	view := e.tableProjection()
	view.stageBareTags = e.stageBareTags
	view.setText(text.String())
	view.reparse(ids)
	e.commitSettingsProjection(view, false)
	return true
}
