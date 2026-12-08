package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	ktory "ktorium"
	"ktorium/internal/history"
)

func TestHistoryListLabelsForOldestAndPunctuationOnly(t *testing.T) {
	if label := historyListChange(history.Summary{}); label != tr("historyNoWordChanges") {
		t.Fatalf("no word changes label = %q", label)
	}
	root, path := t.TempDir(), filepath.Join(t.TempDir(), "draft.ktr")
	if saved, err := history.Create(root, path, ": "+strings.Repeat("山", 1234), "", history.Save, time.Now()); !saved || err != nil {
		t.Fatalf("snapshot not saved: %v", err)
	}
	snapshots := requireScriptHistory(t, root, path, 1)
	summaries, err := history.Summarize(root, path, snapshots)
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
	diff := history.Compare(old, current)
	if len(diff.Hunks) != 2 || len(diff.Hunks[0].Edits) != 3 || len(diff.Hunks[1].Edits) != 1 {
		t.Fatalf("wrong merge boundaries: %+v", diff.Hunks)
	}
	layout := newHistoryDiffLayout(diff, nil)
	first := layout.slots[layout.slotAt(layout.hunks[historyHunkKey(0)].y)]
	if !first.header || diff.Rows[first.row].Kind != history.Equal || diff.Rows[first.row].NewLine != 2 {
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
