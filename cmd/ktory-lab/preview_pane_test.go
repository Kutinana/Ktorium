package main

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func previewTester(pane *previewPane) *ui.Tester {
	return ui.NewTesterWith(func(c *ui.Context) {
		width, height := c.Size()
		pane.render(c, width, height)
		ui.Box(c).Fill().Draw(pane.draw)
	}, 700, 640, ui.TesterOptions{Now: time.Unix(1, 0)})
}

func TestPreviewPanePreservesHistoryOnEditsAndErrors(t *testing.T) {
	var pane previewPane
	tt := previewTester(&pane)
	client, _ := testCoreClient(t, "history")
	apply := func(text string) {
		t.Helper()
		req := coreRequest{Text: text, TargetLine: 9}
		if !client.submit(req) {
			t.Fatal("fake core request was not queued")
		}
		pane.follow(req)
		pane.apply(waitCoreReply(t, client))
	}
	apply("那是船吗？")
	tt.Frame()
	tt.Advance(time.Second)
	stable, previous := pane.rows[0], pane.rows[1]
	stableShape, stableOpacity := stable.line.layout, stable.opacity

	apply("那是船吧？")
	if next := pane.rows[1]; next.rise.Value != 8 || next.opacity.Value != 0 {
		t.Fatal("new row did not begin eight pixels below its destination at zero opacity")
	}
	tt.Frame()
	if pane.rows[0] != stable || stable.line.layout != stableShape || stable.opacity != stableOpacity {
		t.Fatal("unchanged prefix lost its row, text layout or animation state")
	}
	if pane.rows[1] == previous || len(pane.leaving) != 1 || pane.leaving[0] != previous {
		t.Fatal("changed tail did not replace the old row and preserve it for fade-out")
	}
	tt.Advance(time.Second)
	if len(pane.leaving) != 0 {
		t.Fatal("old tail remained after fading out")
	}
	current := pane.rows[1]

	apply("invalid")
	tt.Frame()
	tt.Advance(time.Second)
	if pane.message != "第 9 行：标签括号未关闭" || pane.notice.layout == nil || pane.historyDim.Value != .4 {
		t.Fatalf("error state = %q, dim = %g", pane.message, pane.historyDim.Value)
	}
	if pane.rows[0] != stable || pane.rows[1] != current || pane.hint.layout != nil {
		t.Fatal("error discarded the accepted history or offered to continue reading")
	}

	apply("那是船吧？")
	tt.Frame()
	tt.Advance(time.Second)
	if pane.message != "" || pane.historyDim.Value != 1 || pane.rows[1] != current {
		t.Fatal("recovery failed to restore the previous successful history")
	}
}

func TestPreviewPaneScrollFollowsTargetChanges(t *testing.T) {
	var pane previewPane
	tt := previewTester(&pane)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	var items []coreItem
	for line := 1; line <= 10; line++ {
		items = append(items, coreItem{Kind: "line", Text: "文字拍", LineNumber: line})
	}
	request := coreRequest{Text: "before", TargetLine: 8}
	pane.follow(request)
	pane.apply(coreReply{OK: true, Items: items[:8], CurrentIndex: 7, Locale: "zh"})
	tt.Frame()
	row := pane.rows[pane.current]
	mid := pane.historyY + row.y + row.height/2 - pane.scrollY()
	if math.Abs(float64(mid-640*.6)) > .01 || pane.columnWidth != 520 || pane.left != 90 {
		t.Fatalf("current center = %g, column width = %g, left = %g", mid, pane.columnWidth, pane.left)
	}
	pane.input(ui.InputEvent{Kind: ui.InputScroll, DY: -50, Precise: true, Time: tt.Now()})
	manual := pane.scrollY()
	request.Text = "after"
	japanese := "ja"
	request.Locale = &japanese
	pane.follow(request)
	pane.apply(coreReply{OK: true, Items: items[:8], CurrentIndex: 7, Locale: japanese})
	tt.Frame()
	if !pane.manual || pane.scrollY() != manual {
		t.Fatal("editing the same beat or changing language snapped manual scroll")
	}

	request.TargetLine = 9
	pane.follow(request)
	pane.apply(coreReply{OK: true, Items: items[:9], CurrentIndex: 8, Locale: japanese})
	tt.Frame()
	row = pane.rows[pane.current]
	mid = pane.historyY + row.y + row.height/2 - pane.scrollY()
	if pane.manual || math.Abs(float64(mid-640*.6)) > .01 {
		t.Fatalf("changed target failed to reveal the current row at 60%%: %g", mid)
	}
}

func TestPreviewPaneAdvanceChoiceAndLanguage(t *testing.T) {
	var pane previewPane
	tt := previewTester(&pane)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	line := coreItem{Kind: "line", LineNumber: 4, Text: "来选一个吧。"}
	reply := coreReply{OK: true, Items: []coreItem{line}, CurrentIndex: 0, Languages: []string{"zh", "ja", "en"}, Locale: "zh"}
	request := coreRequest{TargetLine: 4}
	pane.follow(request)
	pane.apply(reply)
	tt.Frame()

	action, handled := pane.input(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeySpace})
	if !handled || !action.advance || pane.hint.layout == nil {
		t.Fatal("Space failed to continue available history")
	}
	request.ExtraSteps++
	pane.follow(request)
	action, _ = pane.input(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyEnter})
	if action.advance {
		t.Fatal("Enter continued while the previous action was awaiting a reply")
	}
	choice := coreItem{Kind: "choice", LineNumber: 5, Pending: true, Options: []coreOption{
		{LineNumber: 6, Text: "请他上来", CanSelect: false},
		{LineNumber: 8, Text: "说不用了", CanSelect: true},
	}}
	reply.Items = append(reply.Items, choice)
	pane.apply(reply)
	tt.Frame()
	if pane.current != 1 || pane.rows[pane.current] != pane.pending {
		t.Fatal("continuation did not reveal the pending choice")
	}
	for key, want := range map[ui.Key]int{ui.Key1: 0, ui.Key2: 8, ui.KeyEnter: 0} {
		action, _ = pane.input(ui.InputEvent{Kind: ui.InputKeyDown, Key: key})
		if action.choiceLine != want || action.advance {
			t.Fatalf("key %v gave action %+v, want choice line %d", key, action, want)
		}
	}
	click := func(x, y float32) previewAction {
		pane.input(ui.InputEvent{Kind: ui.InputPointerDown, X: x, Y: y})
		action, _ := pane.input(ui.InputEvent{Kind: ui.InputPointerUp, X: x, Y: y})
		return action
	}
	row := pane.pending
	if action := click(pane.left+20, pane.historyY+row.y+row.options[1].box.Y+2-pane.scrollY()); action.choiceLine != 8 {
		t.Fatalf("pending option did not respond to pointer: %+v", action)
	}
	for _, language := range pane.languageHits {
		if language.locale == "ja" {
			if action := click(language.label.box.X+2, 18); action.locale != "ja" {
				t.Fatalf("Japanese label did not respond to pointer: %+v", action)
			}
			return
		}
	}
	t.Fatal("Japanese locale was missing from the toolbar")
}
