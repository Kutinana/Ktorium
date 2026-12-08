package history

import (
	"math/rand"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestScriptHistoryDiffHunksInlineAndFold(t *testing.T) {
	const unchanged = "  : unchanged 1\r\n  : unchanged 2\r\n  : unchanged 3\r\n  : unchanged 4\r\n  : unchanged 5\r\n"
	old := "=== Sea ===\r\n  p: 山与海等月亮\r\n" + unchanged + "  : only in snapshot"
	next := "=== Sea ===\r\n  p: 云与海等太阳\r\n" + unchanged + "  : only in draft\r\n"
	diff := Compare(old, next)
	if len(diff.Hunks) != 2 || len(diff.Rows) != 10 {
		t.Fatalf("diff = %+v", diff)
	}
	removed, added := diff.Rows[1], diff.Rows[2]
	if removed.Kind != Removed || added.Kind != Added ||
		removed.OldLine != 2 || added.NewLine != 2 ||
		!slices.Equal(historyHighlightedTexts(removed), []string{"山", "月亮"}) ||
		!slices.Equal(historyHighlightedTexts(added), []string{"云", "太阳"}) {
		t.Fatalf("inline changes are %+v and %+v", removed, added)
	}
	fold := diff.Rows[5]
	if fold.Kind != Folded || fold.Omitted != 1 || len(fold.Hidden) != 1 || fold.Hidden[0].NewLine != 5 {
		t.Fatalf("folded context = %+v", fold)
	}
	if full := sourceRows(old); len(full) != 8 || full[7].Text != "  : only in snapshot" {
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

func historyHighlightedTexts(row DiffRow) []string {
	var value []string
	for _, span := range row.Changes {
		value = append(value, row.Text[span.Start:span.End])
	}
	return value
}

func TestScriptHistoryListGroupingAndStoryWordChanges(t *testing.T) {
	zone := time.FixedZone("local", 2*60*60)
	now := time.Date(2026, 12, 6, 0, 5, 0, 0, zone)
	if DayOf(now.UTC(), now) != Today ||
		DayOf(now.Add(-10*time.Minute).UTC(), now) != Yesterday ||
		DayOf(now.AddDate(0, 0, -2), now) != Earlier {
		t.Fatal("history did not group in the current local calendar")
	}
	const prev = "@defaultLang: zh\n=== Sea ===\n  p: 你好世界 .shake(1) // previous\n    @en: Previous\n=== Land ===\n  : 青\n"
	const next = "@defaultLang: zh\n=== Sea ===\n  q: 晚安世界 .shake(2) // next\n    @en: Next\n=== Land ===\n  : 青山\n"
	root, path := t.TempDir(), filepath.Join(t.TempDir(), "draft.ktr")
	saveHistoryTestSnapshot(t, root, path, prev, "", Save, now)
	saveHistoryTestSnapshot(t, root, path, next, "", Manual, now.Add(time.Second))
	snapshots := requireScriptHistory(t, root, path, 2)
	got, err := Summarize(root, path, snapshots)
	want := Summary{Added: 3, Removed: 2, FirstSection: "Sea", Sections: 2}
	if err != nil || len(got) != 2 || got[0] != want || got[1] != (Summary{Oldest: true, Total: 5}) {
		t.Fatalf("summary = %+v, %v, want %+v", got, err, want)
	}
}

func TestHistorySummaryIgnoresPunctuationOnlyChanges(t *testing.T) {
	summary := summarizeHistoryChange(": 山，海。", ": 山 海！")
	if summary.Added != 0 || summary.Removed != 0 {
		t.Fatalf("punctuation-only summary = %+v", summary)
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
			case Equal:
				if !slices.Equal(old[o:o+op.count], next[n:n+op.count]) {
					t.Fatalf("equal run mismatch: %v -> %v, ops %v", old, next, ops)
				}
				o, n = o+op.count, n+op.count
			case Removed:
				o, edits = o+op.count, edits+op.count
			case Added:
				n, edits = n+op.count, edits+op.count
			}
		}
		if o != len(old) || n != len(next) || edits != len(old)+len(next)-2*historyTestLCS(old, next) {
			t.Fatalf("nonminimal script: %v -> %v, ops %v", old, next, ops)
		}
		oldText, nextText := strings.Join(old, ""), strings.Join(next, "")
		diff := Compare(oldText, nextText)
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
