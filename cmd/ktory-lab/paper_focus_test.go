package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
)

func TestFocusFollowsPreviewContinueAcrossViews(t *testing.T) {
	const padding = 33
	source := ": Start\n  @ja: 最初\n" + strings.Repeat(": Between\n", padding-1) + ": Far\n: Collapsed\n  @ja: 訳\n: End"
	for _, mode := range []struct {
		name        string
		key         ui.Key
		field       ktory.Field
		hiddenField ktory.Field
		hiddenLine  int
	}{
		{"writing", ui.Key1, ktory.BodyField, ktory.BodyField, 2},
		{"performance", ui.Key2, ktory.BodyField, ktory.RawField, 3},
		{"translation", ui.Key3, ktory.TranslationField, ktory.TranslationField, 2},
	} {
		t.Run(mode.name, func(t *testing.T) {
			a, tt := openTestLab(t, source, 1080)
			e := a.doc.Editor
			tt.Key(ui.Ctrl, mode.key)
			if mode.key == ui.Key3 {
				e.SetTranslationLanguages("zh", "ja")
			}
			place(t, a, tt, 0, mode.field, 0)
			client := attachPositionTestClient(a, tt)
			tt.Key(ui.Ctrl|ui.Shift, ui.KeyF)
			tt.Advance(time.Second)
			cursor, anchor, viewport := e.Cursor, e.Anchor, a.paper.viewport
			caretRow := a.paper.byID[cursor.Block]
			far := positionAt(t, a, padding+1, mode.field, 0)
			farRow := a.paper.byID[far.Block]
			if a.paper.previewMarker.alpha.Target != 0 || caretRow.dim.Value != 1 || farRow.dim.Value != .35 {
				t.Fatal("focus with no preview result did not use the caret beat")
			}

			items := []coreItem{{Kind: "line", LineNumber: 1, Text: "Start"}}
			showPositionTestReply(t, client, tt, 0, items...)
			for i, beat := range []struct {
				sourceLine, markerLine int
				field                  ktory.Field
			}{
				{1, 1, mode.field},
				{3, mode.hiddenLine, mode.hiddenField},
				{4, 4, mode.field},
			} {
				req := client.latest()
				tt.ClickAt(a.editorWidth+60, a.preview.historyY+20)
				if next := client.latest(); next == req || next.ExtraSteps != i+1 {
					t.Fatalf("continue click %d did not advance: %+v", i+1, next)
				}
				items = append(items, coreItem{Kind: "line", LineNumber: padding + beat.sourceLine + 1, Text: "Continued"})
				showPositionTestReply(t, client, tt, 0, items...)
				want := positionAt(t, a, padding+beat.markerLine, beat.field, 0)
				row := a.paper.byID[want.Block]
				if got := a.previewPosition(); got.Block != want.Block || got.Field != want.Field {
					t.Fatalf("continue %d: marker = %+v, want row and field of %+v", i+1, got, want)
				}
				requireFocusRows(t, a, row.lineIndex)
				if i == 0 {
					tt.Advance(20 * time.Millisecond)
					if caretRow.dim.Value <= .35 || caretRow.dim.Value >= 1 || farRow.dim.Value <= .35 || farRow.dim.Value >= 1 {
						t.Fatalf("expected both focus springs in flight, caret %v, preview %v", caretRow.dim, farRow.dim)
					}
				}
				tt.Advance(time.Second)
				if row.dim.Value != 1 || caretRow.dim.Value != .35 {
					t.Fatalf("continue %d: emphasis did not settle on the marker row", i+1)
				}
				if a.paper.previewMarkerRect().Y <= a.paper.viewportHeight {
					t.Fatal("test marker must be below the viewport")
				}
				if e.Cursor != cursor || e.Anchor != anchor || a.paper.viewport != viewport {
					t.Fatalf("continue %d changed the cursor, selection or viewport", i+1)
				}
			}

			tt.Key(0, ui.KeyEscape)
			tt.Key(0, ui.KeyRight)
			if e.Cursor.Block != cursor.Block || e.Cursor.Offset == cursor.Offset {
				t.Fatalf("arrow key did not move within the caret beat: %+v", e.Cursor)
			}
			requireFocusRows(t, a, 0)

			tt.Key(ui.Ctrl, ui.KeyJ)
			if want := positionAt(t, a, padding+4, mode.field, 0); e.Cursor != want {
				t.Fatalf("Ctrl+J cursor = %+v, want %+v", e.Cursor, want)
			}
			requireFocusRows(t, a, padding+4)
		})
	}
}

func TestFocusHighlightsPendingChoiceAndFollowsSelection(t *testing.T) {
	const source = ": Start\n#choice\n  * [@zh: \"First\"]\n    : A\n  * [@zh: \"Second\"]\n    : B\n: End"
	for _, modeKey := range []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4} {
		t.Run(fmt.Sprint(modeKey-ui.Key1+1), func(t *testing.T) {
			a, tt := openTestLab(t, source, 1080)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Key(ui.Ctrl, modeKey)
			client := attachPositionTestClient(a, tt)
			tt.Key(ui.Ctrl|ui.Shift, ui.KeyF)
			cursor := a.doc.Editor.Cursor
			start := coreItem{Kind: "line", LineNumber: 1, Text: "Start"}
			choice := coreItem{Kind: "choice", LineNumber: 2, Pending: true,
				Options: []coreOption{{LineNumber: 3, Text: "First", CanSelect: true}, {LineNumber: 5, Text: "Second", CanSelect: true}}}
			showPositionTestReply(t, client, tt, 0, start)
			tt.ClickAt(a.editorWidth+60, a.preview.historyY+20)
			showPositionTestReply(t, client, tt, 0, start, choice)
			e := a.doc.Editor
			if a.previewPosition().Block != e.SourceLineID(2) {
				t.Fatal("pending choice marker must point to the first option")
			}
			want := []int{2, 3, 4, 5}
			if modeKey == ui.Key2 || modeKey == ui.Key4 {
				want = append(want, 1) // The choice opener is visible here.
			}
			requireFocusRows(t, a, want...)

			chosen := 1
			if modeKey == ui.Key4 {
				// Choosing the first option keeps the marker on the same row.
				chosen = 0
			}
			tt.Key(0, ui.Key1+ui.Key(chosen))
			req := client.latest()
			line := choice.Options[chosen].LineNumber
			if len(req.ChoicePath) != 1 || req.ChoicePath[0] != line {
				t.Fatalf("selection did not reach core: %+v", req)
			}
			choice.Options = slices.Clone(choice.Options)
			choice.Pending, choice.Options[chosen].Chosen = false, true
			showPositionTestReply(t, client, tt, 0, start, choice)
			if a.previewPosition().Block != e.SourceLineID(line-1) || e.Cursor != cursor {
				t.Fatal("selected option must move the marker and leave the caret in place")
			}
			requireFocusRows(t, a, line-1)
		})
	}
}

func TestFocusReturnsToCaretOnEditOrUnmappedPreview(t *testing.T) {
	a, tt := openTestLab(t, ": Start\n: Middle\n: End", 1080)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	place(t, a, tt, 0, ktory.BodyField, 0)
	client := attachPositionTestClient(a, tt)
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyF)
	e := a.doc.Editor
	cursor := e.Cursor
	start := coreItem{Kind: "line", LineNumber: 1, Text: "Start"}
	middle := coreItem{Kind: "line", LineNumber: 2, Text: "Middle"}
	end := coreItem{Kind: "line", LineNumber: 3, Text: "End"}
	showPositionTestReply(t, client, tt, 0, start)
	a.applyPreviewAction(previewAction{advance: true}, tt.Now())
	showPositionTestReply(t, client, tt, 0, start, middle)
	requireFocusRows(t, a, 1)

	tt.Key(0, ui.KeyDelete)
	requireSource(t, a, ": tart\n: Middle\n: End")
	if e.Cursor != cursor || a.previewPosition().Block != e.SourceLineID(1) {
		t.Fatal("test edit should leave both positions unchanged")
	}
	requireFocusRows(t, a, 0)

	tt.Advance(previewEditDelay)
	showPositionTestReply(t, client, tt, 0, start)
	requireFocusRows(t, a, 0)
	a.applyPreviewAction(previewAction{advance: true}, tt.Now())
	showPositionTestReply(t, client, tt, 0, start, end)
	requireFocusRows(t, a, 2)

	tt.Key(ui.Ctrl, ui.Key2)
	requireFocusRows(t, a, 2)

	a.applyPreviewAction(previewAction{locale: "ja"}, tt.Now())
	showPositionTestReply(t, client, tt, 0, start, coreItem{Kind: "line", LineNumber: 99})
	if a.paper.previewMarker.alpha.Target != 0 {
		t.Fatal("unmapped preview still had a marker")
	}
	requireFocusRows(t, a, 0)
}

func requireFocusRows(t *testing.T, a *lab, lines ...int) {
	t.Helper()
	edit := a.doc.Editor
	active := make(map[int]bool)
	for _, line := range lines {
		row := a.paper.byID[edit.SourceLineID(line)]
		if row == nil {
			t.Fatalf("no visible row for source line %d", line+1)
		}
		active[row.owner] = true
	}
	for _, row := range a.paper.rows {
		if row.rule || row.exiting {
			continue
		}
		want := .35
		if active[row.owner] {
			want = 1
		}
		if row.dim.Target != want {
			t.Errorf("source line %d focus opacity target = %v, want %v", row.lineIndex+1, row.dim.Target, want)
		}
	}
}
