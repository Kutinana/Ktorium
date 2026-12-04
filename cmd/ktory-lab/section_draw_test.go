package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
)

func TestSectionRuleFollowsTheDraftInBothViews(t *testing.T) {
	a, tt := openTestLab(t, "=== Watch ===\n  : Inside\n: Root\n=== Empty ===\n", 860)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	e := a.doc.Editor
	place(t, a, tt, 1, ktory.BodyField, -1)
	headerID := positionAt(t, a, 0, ktory.StopField, 0).Block
	inside := a.paper.byID[e.Cursor.Block]
	rule := a.paper.sectionRules[headerID]
	if rule.alpha.Value != .28 || rule.lastEnd != inside.y+inside.height-inside.trailing {
		t.Fatalf("focused section rule = %+v, inside row = %+v", rule, inside)
	}
	for id, other := range a.paper.sectionRules {
		if id != headerID && (other.alpha.Value != 0 || other.lastEnd != other.start) {
			t.Fatalf("empty section has a line: %+v", other)
		}
	}
	tt.Key(0, ui.KeyEnter)
	draft := a.paper.byID[e.Cursor.Block]
	if draft.sectionID != headerID || rule.lastRow != draft.id || rule.lastEnd <= inside.y+inside.height {
		t.Fatalf("section rule didn't extend to draft: %+v", rule)
	}
	tt.SetPreferences(ui.Preferences{})
	tt.Key(0, ui.KeyEnter)
	if got := a.paper.byID[e.Cursor.Block]; got.id != draft.id || got.sectionID != 0 {
		t.Fatalf("exit should move the same draft to the root: %+v", got)
	}
	if rule.adjustment.Value == 0 || rule.alpha.Target != .10 {
		t.Fatalf("section rule didn't animate back: %+v", rule)
	}
	tt.Advance(650 * time.Millisecond)
	if rule.lastEnd != inside.y+inside.height-inside.trailing || rule.alpha.Value != .10 {
		t.Fatalf("unfocused section rule = %+v", rule)
	}
	tt.Key(ui.Ctrl, ui.Key2)
	place(t, a, tt, 2, ktory.BodyField, 0)
	tt.Advance(650 * time.Millisecond)
	if rule.start != a.paper.byID[headerID].y+a.paper.byID[headerID].height || rule.lastRow != inside.id || rule.alpha.Value != .10 {
		t.Fatalf("performance view rule extends beyond the source section: %+v", rule)
	}
}
