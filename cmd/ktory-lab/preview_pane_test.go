package main

import (
	"math"
	"strings"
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
	if pane.errorBar.fullMessage() != "第 9 行，第 1 列：标签括号未关闭" || pane.errorBar.summary.layout == nil || pane.historyDim.Value != .4 {
		t.Fatalf("error state = %q, dim = %g", pane.errorBar.fullMessage(), pane.historyDim.Value)
	}
	if pane.rows[0] != stable || pane.rows[1] != current || pane.hint.layout != nil {
		t.Fatal("error discarded the accepted history or offered to continue reading")
	}

	apply("那是船吧？")
	tt.Frame()
	tt.Advance(time.Second)
	if pane.errorBar.active || pane.historyDim.Value != 1 || pane.rows[1] != current {
		t.Fatal("recovery failed to restore the previous successful history")
	}
}

func TestPreviewErrorBarAtBottomAndCopy(t *testing.T) {
	a, tt := openTestLab(t, ": 外面的拍", 1040)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	p := &a.preview
	b := &p.errorBar
	originX := a.editorWidth + dividerWidth
	reply := coreReply{OK: true, CurrentIndex: 0, Locale: "zh",
		Items: []coreItem{{Kind: "line", Text: "外面的拍"}}}
	p.apply(reply)
	issue := coreError{Line: 12, Column: 5, Message: strings.Repeat("找不到跳转目标。\n", 50)}
	p.apply(coreReply{Error: &issue})
	tt.Frame()
	bar := b.rect(p.width, p.height)
	if !b.active || b.expanded || bar.H != 32 || bar.Y+bar.H != p.height ||
		p.historyY != previewBarHeight || p.historyBottom != bar.Y ||
		len(b.summary.layout.Lines()) != 1 || b.summary.box.W > p.columnWidth-18 {
		t.Fatalf("collapsed error bar = %+v, history = %g–%g", bar, p.historyY, p.historyBottom)
	}

	tt.ClickAt(originX+p.left, bar.Y+12)
	bar = b.rect(p.width, p.height)
	if !b.expanded || bar.H != p.height*.4 || p.historyBottom != bar.Y {
		t.Fatalf("expanded error bar = %+v, history bottom = %g", bar, p.historyBottom)
	}
	row := p.rows[p.current]
	mid := p.historyY + row.y + row.height/2 - p.scrollY()
	if math.Abs(float64(mid-bar.Y*.6)) > .01 {
		t.Fatalf("current row center = %g, want %g", mid, bar.Y*.6)
	}
	tt.Scroll(originX+p.left+30, bar.Y+50, 0, 100)
	if b.scroll == 0 || p.manual {
		t.Fatal("scrolling the expanded error did not stay inside the error bar")
	}
	tt.ClickAt(originX+b.copyBox.X+8, bar.Y+b.copyBox.Y+8)
	want := "第 12 行，第 5 列：" + issue.Message
	if tt.Clipboard() != want || !b.expanded || b.copiedUntil.Sub(tt.Now()) != 1500*time.Millisecond {
		t.Fatal("copy did not put the full error on the clipboard and show feedback")
	}
	tt.Advance(1500 * time.Millisecond)
	if !b.copiedUntil.IsZero() {
		t.Fatal("copy feedback remained past 1.5 seconds")
	}

	tt.ClickAt(originX+p.left, bar.Y+12)
	if b.expanded || b.scroll != 0 || b.rect(p.width, p.height).H != 32 {
		t.Fatal("second click did not collapse the error bar")
	}
	tt.ClickAt(originX+p.left, p.historyBottom+12)
	tt.SetPreferences(ui.Preferences{})
	p.apply(reply)
	tt.Frame()
	tt.Advance(50 * time.Millisecond)
	if h := b.rect(p.width, p.height).H; h <= 0 || h >= bar.H || b.opacity.Value <= 0 || b.opacity.Value >= 1 {
		t.Fatal("error bar did not shrink and fade after recovery")
	}
	tt.Advance(time.Second)
	if b.active || b.expanded || b.opacity.Value != 0 || b.rect(p.width, p.height).H != 0 || p.historyBottom != p.height {
		t.Fatal("a successful reply did not hide the error bar and restore the history viewport")
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	p.apply(coreReply{Error: &issue})
	tt.Frame()
	if !b.active || b.expanded || b.rect(p.width, p.height).H != 32 {
		t.Fatal("a new error did not start collapsed")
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
