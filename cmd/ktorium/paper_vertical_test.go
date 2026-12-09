package main

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

func TestVerticalEdgesOnWrappedBody(t *testing.T) {
	const unit = "用Ktory写剧本"
	value := strings.Repeat(unit, 25)
	for _, mode := range []struct {
		name string
		key  ui.Key
	}{{"writing", ui.Key1}, {"performance", ui.Key2}} {
		t.Run(mode.name, func(t *testing.T) {
			source := ": " + value
			if mode.key == ui.Key2 {
				source += " .voice(sound)"
			}
			a, tt := openTestLab(t, source, 496)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Key(ui.Ctrl, mode.key)
			first := positionAt(t, a, 0, ktory.BodyField, 0)
			last := positionAt(t, a, 0, ktory.BodyField, -1)
			row := a.paper.byID[first.Block]
			body := autospaceField(t, row, ktory.BodyField)
			if len(body.lines) < 3 || body.spacingEnd != len(value) {
				t.Fatal("fixture needs several wrapped lines with mixed-script spacing")
			}
			second := body.sourcePosition(row.id, body.lines[1].Start)

			place(t, a, tt, 0, ktory.BodyField, len("用"))
			tt.Key(0, ui.KeyUp)
			requireVerticalEdge(t, a, first)
			tt.Key(0, ui.KeyUp)
			requireVerticalEdge(t, a, first)
			tt.Key(0, ui.KeyDown)
			if got := a.doc.Editor.Cursor; got != second || a.paper.affinityFor(got) != ui.TextDownstream {
				t.Fatalf("Down after reaching the start landed at %+v, want the second visual line at %+v", got, second)
			}

			_, size := utf8.DecodeLastRuneInString(value)
			place(t, a, tt, 0, ktory.BodyField, last.Offset-size)
			tt.Key(0, ui.KeyDown)
			requireVerticalEdge(t, a, last)
			tt.Key(0, ui.KeyDown)
			requireVerticalEdge(t, a, last)
			requireSource(t, a, source)
		})
	}
}

func requireVerticalEdge(t *testing.T, a *lab, want ktory.Position) {
	t.Helper()
	if got := a.doc.Editor.Cursor; got != want {
		t.Fatalf("caret at %+v, want %+v", got, want)
	}
	box, _, ok := a.paper.documentGeometry(want)
	if !ok || !a.paper.verticalSet || abs(a.paper.verticalX-box.X) > .02 {
		t.Fatalf("remembered X = %g, caret X = %g", a.paper.verticalX, box.X)
	}
}

func TestVerticalEdgesExtendSelection(t *testing.T) {
	for _, test := range []struct {
		name   string
		key    ui.Key
		offset int
		copy   string
	}{
		{"up", ui.KeyUp, 0, "用Ktory"},
		{"down", ui.KeyDown, -1, "写剧本"},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, tt := openTestLab(t, ": 用Ktory写剧本", 860)
			place(t, a, tt, 0, ktory.BodyField, len("用Ktory"))
			e := a.doc.Editor
			anchor := e.Cursor
			tt.Key(ui.Shift, test.key)
			requireVerticalEdge(t, a, positionAt(t, a, 0, ktory.BodyField, test.offset))
			if e.Anchor != anchor || e.Copy() != test.copy {
				t.Fatalf("anchor = %+v, copy = %q, want %+v and %q", e.Anchor, e.Copy(), anchor, test.copy)
			}
		})
	}
}

func TestVerticalEdgesInSpeakerTranslationAndScript(t *testing.T) {
	for _, test := range []struct {
		name, source string
		mode         ui.Key
		field        ktory.Field
		first, last  int
		middle       int
	}{
		{"writing speaker", "@speaker name: zh=名字\nname: 正文", ui.Key1, ktory.SpeakerField, 1, 1, -1},
		{"performance speaker", "@speaker name: zh=名字\nname: 正文", ui.Key2, ktory.SpeakerField, 1, 1, -1},
		{"translation", "@defaultLang: zh\n: 正文\n  @ja: 訳Aです\n: 带译文\n  @ja: 訳Bです", ui.Key3, ktory.TranslationField, 1, 3, len("訳A")},
		{"script", "  // " + strings.Repeat("indented source ", 12), ui.Key4, ktory.RawField, 0, 0, 8},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, tt := openTestLab(t, test.source, 496)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Key(ui.Ctrl, test.mode)
			if test.mode == ui.Key3 {
				a.doc.Editor.SetTranslationLanguages("zh", "ja")
				tt.Frame()
			}
			first := positionAt(t, a, test.first, test.field, 0)
			last := positionAt(t, a, test.last, test.field, -1)
			place(t, a, tt, test.first, test.field, test.middle)
			tt.Key(0, ui.KeyUp)
			requireVerticalEdge(t, a, first)

			from := test.middle
			switch test.field {
			case ktory.SpeakerField:
				from = 0
			case ktory.RawField:
				row := a.paper.byID[last.Block]
				raw := autospaceField(t, row, last.Field)
				if len(raw.wraps) == 0 {
					t.Fatal("fixture needs a wrapped raw line with repeated indentation")
				}
				from = raw.wraps[len(raw.wraps)-1].at + 1
			}
			place(t, a, tt, test.last, test.field, from)
			anchor := a.doc.Editor.Anchor
			tt.Key(ui.Shift, ui.KeyDown)
			requireVerticalEdge(t, a, last)
			if a.doc.Editor.Anchor != anchor {
				t.Fatalf("Shift+Down moved the anchor from %+v to %+v", anchor, a.doc.Editor.Anchor)
			}
			requireSource(t, a, test.source)
		})
	}
}

func TestVerticalEdgesLeaveStopsInPlace(t *testing.T) {
	for _, source := range []string{"#.wait(2)", "=== Watch ===", "-> Watch"} {
		t.Run(source, func(t *testing.T) {
			a, tt := openTestLab(t, source, 860)
			place(t, a, tt, 0, ktory.StopField, 0)
			e := a.doc.Editor
			stop := e.Cursor
			tt.Key(0, ui.KeyUp)
			tt.Key(ui.Shift, ui.KeyDown)
			if e.Cursor != stop || e.Anchor != stop {
				t.Fatalf("arrows moved the stop: caret %+v, anchor %+v, want %+v", e.Cursor, e.Anchor, stop)
			}
		})
	}
}

func TestVerticalEdgesRespectInputOwners(t *testing.T) {
	t.Run("speaker candidates", func(t *testing.T) {
		a, tt := openTestLab(t, "@speaker alpha: zh=甲\n@speaker amber: zh=乙\n: 正文", 860)
		place(t, a, tt, 2, ktory.SpeakerField, 0)
		tt.Type("a")
		e := a.doc.Editor
		before := e.Cursor
		tt.Key(ui.Shift, ui.KeyUp)
		if len(e.Candidates) != 2 || e.Candidate != 1 || e.Cursor != before || a.paper.verticalSet {
			t.Fatalf("Up left speaker input at %+v with candidate %d of %d", e.Cursor, e.Candidate, len(e.Candidates))
		}
		tt.Key(0, ui.KeyEscape)
		tt.Key(0, ui.KeyUp)
		requireVerticalEdge(t, a, positionAt(t, a, 2, ktory.SpeakerField, 0))
	})
	t.Run("insertion list", func(t *testing.T) {
		a, tt := openTestLab(t, ": 正文", 860)
		place(t, a, tt, 0, ktory.BodyField, -1)
		tt.Key(0, ui.KeyEnter)
		tt.Key(ui.Shift, ui.KeyTab)
		tt.Type("/")
		e := a.doc.Editor
		before := e.Cursor
		tt.Key(0, ui.KeyDown)
		rows, selected := e.FlowCandidates()
		if len(rows) < 2 || selected != 1 || e.Cursor != before || a.paper.verticalSet {
			t.Fatalf("Down left insertion input at %+v with candidate %d of %d", e.Cursor, selected, len(rows))
		}
	})
	t.Run("menu and composition", func(t *testing.T) {
		a, tt := openTestLab(t, ": 正文", 860)
		place(t, a, tt, 0, ktory.BodyField, len("正"))
		before := a.doc.Editor.Cursor
		tt.Key(ui.Alt, ui.Key1)
		selected := a.menu.selected
		tt.Key(0, ui.KeyDown)
		if !a.menu.open || a.menu.selected == selected || a.doc.Editor.Cursor != before {
			t.Fatal("Down did not stay in the menu")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Compose("かな", 2)
		tt.Key(ui.Shift, ui.KeyUp)
		tt.Key(0, ui.KeyDown)
		if a.client.marked == nil || a.doc.Editor.Cursor != before || a.doc.Editor.Anchor != before {
			t.Fatal("arrows changed composition or manuscript selection")
		}
	})
}

func TestVerticalEdgeUsesCaretMotionAndTypewriter(t *testing.T) {
	a, tt := openTestLab(t, ": 用Ktory写剧本", 860)
	place(t, a, tt, 0, ktory.BodyField, len("用Ktory"))
	tt.Advance(400 * time.Millisecond)
	before := a.paper.caretX.Value
	tt.Key(0, ui.KeyUp)
	requireVerticalEdge(t, a, positionAt(t, a, 0, ktory.BodyField, 0))
	x := float64(a.paper.verticalX)
	tt.Advance(16 * time.Millisecond)
	if got := a.paper.caretX.Value; got <= x || got >= before {
		t.Fatalf("caret X = %g during slide from %g to %g", got, before, x)
	}
	tt.Advance(400 * time.Millisecond)
	_, mid, _ := a.paper.documentGeometry(a.doc.Editor.Cursor)
	if abs(float32(a.paper.caretX.Value)-float32(x)) > .1 ||
		abs(mid-a.paper.scrollY()-a.paper.viewportHeight/2) > 1 {
		t.Fatal("caret or typewriter did not settle on the destination")
	}
}
