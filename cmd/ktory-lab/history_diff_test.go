package main

import (
	"math/rand"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	ktory "ktory-lab"
)

func TestScriptHistoryDiffHunksInlineAndFold(t *testing.T) {
	const unchanged = "  : unchanged 1\r\n  : unchanged 2\r\n  : unchanged 3\r\n  : unchanged 4\r\n  : unchanged 5\r\n"
	old := "=== Sea ===\r\n  p: 山与海等月亮\r\n" + unchanged + "  : only in snapshot"
	next := "=== Sea ===\r\n  p: 云与海等太阳\r\n" + unchanged + "  : only in draft\r\n"
	diff := compareScriptHistory(old, next)
	if len(diff.Hunks) != 2 || len(diff.Rows) != 10 {
		t.Fatalf("diff = %+v", diff)
	}
	removed, added := diff.Rows[1], diff.Rows[2]
	if removed.Kind != historyRemoved || added.Kind != historyAdded ||
		removed.OldLine != 2 || added.NewLine != 2 ||
		!slices.Equal(historyHighlightedTexts(removed), []string{"山", "月亮"}) ||
		!slices.Equal(historyHighlightedTexts(added), []string{"云", "太阳"}) {
		t.Fatalf("inline changes are %+v and %+v", removed, added)
	}
	fold := diff.Rows[5]
	if fold.Kind != historyFolded || fold.Omitted != 1 || len(fold.Hidden) != 1 || fold.Hidden[0].NewLine != 5 {
		t.Fatalf("folded context = %+v", fold)
	}
	if full := historySourceRows(old); len(full) != 8 || full[7].Text != "  : only in snapshot" {
		t.Fatalf("full source = %+v", full)
	}
	for i := len(diff.Hunks) - 1; i >= 0; i-- {
		hunk := diff.Hunks[i]
		if hunk.Section != "Sea" {
			t.Fatalf("hunk section = %q", hunk.Section)
		}
		for _, edit := range slices.Backward(hunk.Edits) {
			next = next[:edit.Start] + edit.Text + next[edit.End:]
		}
	}
	if next != old {
		t.Fatalf("restored hunks produced %q, want %q", next, old)
	}
}

func historyHighlightedTexts(row historyDiffRow) []string {
	var value []string
	for _, span := range row.Changes {
		value = append(value, row.Text[span.Start:span.End])
	}
	return value
}

func TestScriptHistoryListGroupingAndStoryWordChanges(t *testing.T) {
	zone := time.FixedZone("local", 2*60*60)
	now := time.Date(2026, 12, 6, 0, 5, 0, 0, zone)
	if scriptHistoryDay(now.UTC(), now) != historyToday ||
		scriptHistoryDay(now.Add(-10*time.Minute).UTC(), now) != historyYesterday ||
		scriptHistoryDay(now.AddDate(0, 0, -2), now) != historyEarlier {
		t.Fatal("history did not group in the current local calendar")
	}
	const prev = "@defaultLang: zh\n=== Sea ===\n  p: 你好世界 .shake(1) // previous\n    @en: Previous\n=== Land ===\n  : 青\n"
	const next = "@defaultLang: zh\n=== Sea ===\n  q: 晚安世界 .shake(2) // next\n    @en: Next\n=== Land ===\n  : 青山\n"
	root, path := t.TempDir(), filepath.Join(t.TempDir(), "draft.ktr")
	saveHistoryTestSnapshot(t, root, path, prev, "", snapshotSave, now)
	saveHistoryTestSnapshot(t, root, path, next, "", snapshotManual, now.Add(time.Second))
	snapshots := requireScriptHistory(t, root, path, 2)
	got, err := summarizeScriptHistory(root, path, snapshots)
	want := historySummary{Added: 3, Removed: 2, FirstSection: "Sea", Sections: 2}
	if err != nil || len(got) != 2 || got[0] != want || got[1] != (historySummary{Oldest: true, Total: 5}) {
		t.Fatalf("summary = %+v, %v, want %+v", got, err, want)
	}
}

func TestHistoryListLabelsForOldestAndPunctuationOnly(t *testing.T) {
	const previous = ": 山，海。"
	const latest = ": 山 海！"
	summary := summarizeHistoryChange(previous, latest)
	if summary.Added != 0 || summary.Removed != 0 || historyListChange(summary) != tr("historyNoWordChanges") {
		t.Fatalf("punctuation-only summary = %+v, %q", summary, historyListChange(summary))
	}
	root, path := t.TempDir(), filepath.Join(t.TempDir(), "draft.ktr")
	saveHistoryTestSnapshot(t, root, path, ": "+strings.Repeat("山", 1234), "", snapshotSave, time.Now())
	snapshots := requireScriptHistory(t, root, path, 1)
	summaries, err := summarizeScriptHistory(root, path, snapshots)
	if err != nil || len(summaries) != 1 || historyListChange(summaries[0]) != "共 1,234 字" {
		t.Fatalf("single snapshot summary = %+v, %v", summaries, err)
	}
}

func TestHistoryMergedHunkKeepsContextLineIdentity(t *testing.T) {
	const before = ": prefix 1\n: prefix 2\n: prefix 3\n"
	const context = ": keep 1\n: keep 2\n: keep 3\n"
	const after = ": gap 1\n: gap 2\n: gap 3\n: gap 4\n"
	old := before + ": insert\n" + context + ": replace old\n: keep 4\n" + after + ": last old"
	current := before + context + ": replace new\n: keep 4\n: delete\n" + after + ": last new"
	diff := compareScriptHistory(old, current)
	if len(diff.Hunks) != 2 || len(diff.Hunks[0].Edits) != 3 || len(diff.Hunks[1].Edits) != 1 {
		t.Fatalf("wrong merge boundaries: %+v", diff.Hunks)
	}
	layout := newHistoryDiffLayout(diff, nil)
	first := layout.slots[layout.slotAt(layout.hunks[historyHunkKey(0)].y)]
	if !first.header || diff.Rows[first.row].Kind != historyEqual || diff.Rows[first.row].NewLine != 2 {
		t.Fatalf("first header is not above both context lines: %+v, %+v", first, diff.Rows[first.row])
	}
	editor := ktory.NewEditor(current)
	contextID := editor.SourceLineID(3)
	if !editor.ApplyScriptSettingsEdits(diff.Hunks[0].Edits...) ||
		editor.Text != old[:len(old)-len("old")]+"new" || editor.SourceLineID(4) != contextID {
		t.Fatalf("partial restore changed context or another hunk: %q", editor.Text)
	}
	if !editor.Undo() || editor.Text != current {
		t.Fatalf("merged restore was not one undo step: %q", editor.Text)
	}
}

func TestHistoryMyersIsShortestAndHunksRestore(t *testing.T) {
	rng := rand.New(rand.NewSource(16))
	makeLines := func() []string {
		lines := make([]string, rng.Intn(30))
		for i := range lines {
			lines[i] = []string{"a\n", "b\n", "c\n", "d\n", "e\n"}[rng.Intn(5)]
		}
		return lines
	}
	for range 4000 {
		old, next := makeLines(), makeLines()
		ops := myersHistory(old, next)
		o, n, edits := 0, 0, 0
		for _, op := range ops {
			switch op.kind {
			case historyEqual:
				if !slices.Equal(old[o:o+op.count], next[n:n+op.count]) {
					t.Fatalf("equal run mismatch: %v -> %v, ops %v", old, next, ops)
				}
				o, n = o+op.count, n+op.count
			case historyRemoved:
				o, edits = o+op.count, edits+op.count
			case historyAdded:
				n, edits = n+op.count, edits+op.count
			}
		}
		if o != len(old) || n != len(next) || edits != len(old)+len(next)-2*historyTestLCS(old, next) {
			t.Fatalf("nonminimal script: %v -> %v, ops %v", old, next, ops)
		}
		oldText, nextText := strings.Join(old, ""), strings.Join(next, "")
		diff := compareScriptHistory(oldText, nextText)
		for i := len(diff.Hunks) - 1; i >= 0; i-- {
			hunk := diff.Hunks[i]
			for _, edit := range slices.Backward(hunk.Edits) {
				nextText = nextText[:edit.Start] + edit.Text + nextText[edit.End:]
			}
		}
		if nextText != oldText {
			t.Fatalf("restored %q, want %q", nextText, oldText)
		}
	}
}

func historyTestLCS(old, next []string) int {
	row := make([]int, len(next)+1)
	for _, a := range old {
		diagonal := 0
		for j, b := range next {
			above := row[j+1]
			if a == b {
				row[j+1] = diagonal + 1
			} else {
				row[j+1] = max(row[j], above)
			}
			diagonal = above
		}
	}
	return row[len(next)]
}
