package main

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/preview"
)

func previewTester(pane *previewPane) *ui.Tester {
	return ui.NewTesterWith(func(c *ui.Context) {
		width, height := c.Size()
		pane.render(c, ui.Box(c).Fill(), width, height, true)
	}, 700, 640, ui.TesterOptions{Now: time.Unix(1, 0)})
}

func TestPreviewActivityFollowsManuscriptAndKeepsPausedBeat(t *testing.T) {
	a, tt, client := stageLab(t)
	first := coreReply{OK: true, CurrentIndex: 0, Items: []coreItem{{Kind: "line", Text: "海。", LineNumber: 1}}}
	next := coreReply{OK: true, CurrentIndex: 1, Items: []coreItem{first.Items[0], {Kind: "line", Text: "船靠岸了。", LineNumber: 2}}}
	deliverStage(t, tt, client, first)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if a.preview.active {
		t.Fatal("text preview started active")
	}
	tt.ClickAt(a.editorWidth+dividerWidth+a.preview.left+20, a.preview.historyY+100)
	if !a.preview.active || !a.previewFocused || client.latest().ExtraSteps != 1 {
		t.Fatal("frozen text click did not activate and advance")
	}
	deliverStage(t, tt, client, next)
	req := client.latest()
	tt.Advance(time.Second)
	if a.preview.current != 1 || client.latest() != req {
		t.Fatal("active preview advanced without input")
	}
	click("暂停")
	if a.preview.active || a.preview.current != 1 || client.latest() != req {
		t.Fatal("pause moved the preview away from the current beat")
	}
	for i, key := range []ui.Key{ui.KeySpace, ui.KeyEnter} {
		if i != 0 {
			click("暂停")
		}
		tt.Key(0, key)
		if !a.preview.active || client.latest().ExtraSteps != i+2 {
			t.Fatalf("key %v did not activate and advance", key)
		}
		deliverStage(t, tt, client, next)
	}
	click("舞台")
	if !a.preview.active {
		t.Fatal("switching to stage froze preview")
	}
	click("文字")
	if !a.preview.active {
		t.Fatal("switching to text froze preview")
	}
	cursor := a.doc.Editor.Cursor
	tt.ClickAt(a.editorWidth/2, a.paper.viewportTop+a.paper.viewportHeight-20)
	if a.preview.active || a.doc.Editor.Cursor != cursor || client.latest().ExtraSteps != 0 {
		t.Fatal("manuscript click did not freeze and return to the cursor")
	}
	deliverStage(t, tt, client, first)
	click("播放")
	tt.Type("字")
	if a.preview.active || !strings.Contains(a.doc.Editor.Text, "字") {
		t.Fatal("manuscript typing did not freeze preview")
	}
	tt.Advance(previewEditDelay + time.Millisecond)
	deliverStage(t, tt, client, first)
	click("播放")
	tt.Key(0, ui.KeyLeft)
	if a.preview.active {
		t.Fatal("moving within the same beat did not freeze preview")
	}
}

func TestPreviewPanePreservesHistoryOnEditsAndErrors(t *testing.T) {
	var pane previewPane
	tt := previewTester(&pane)
	client := realCoreClient(t)
	apply := func(text string) {
		t.Helper()
		req := coreRequest{Text: strings.Repeat("\n", 7) + ": 远处有一点微光。\n" + text, TargetLine: 9}
		if !client.submit(req) {
			t.Fatal("preview request was not queued")
		}
		pane.follow(req)
		pane.apply(waitCoreReply(t, client))
	}
	apply(": 那是船吗？")
	tt.Frame()
	tt.Advance(time.Second)
	stable, previous := pane.rows[0], pane.rows[1]
	stableShape, stableOpacity := stable.line.layout, stable.opacity

	apply(": 那是船吧？")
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

	apply("#.wait(seconds=bad)")
	tt.Frame()
	tt.Advance(time.Second)
	issue := pane.errorBar.issue
	wantSummary := messages().PreviewErrorLineColumn("9", "1", messages().ProblemSyntaxError())
	if issue.Code != preview.SyntaxError || issue.Message == "" || pane.errorBar.fullMessage() != wantSummary+"\n"+issue.Message ||
		pane.errorBar.summary.layout == nil || pane.historyDim.Value != .4 {
		t.Fatalf("error state = %q, dim = %g", pane.errorBar.fullMessage(), pane.historyDim.Value)
	}
	if pane.rows[0] != stable || pane.rows[1] != current || pane.hint.layout != nil {
		t.Fatal("error discarded the accepted history or offered to continue reading")
	}

	apply(": 那是船吧？")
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
		p.historyY != toolbarHeight || p.historyBottom != bar.Y ||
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
	if b.scroll.viewport.Value == 0 || p.manual {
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
	if b.expanded || b.scroll.viewport.Value != 0 || b.rect(p.width, p.height).H != 32 {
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
	reply := coreReply{OK: true, Items: []coreItem{line}, CurrentIndex: 0, Languages: []string{"zh-Hans", "ja", "en"}, Locale: "zh-Hans"}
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
	for _, language := range pane.toolbar.segments {
		if language.locale == "ja" {
			if action := click(language.label.box.X+2, previewControlY+14); action.locale != "ja" {
				t.Fatalf("Japanese label did not respond to pointer: %+v", action)
			}
			return
		}
	}
	t.Fatal("Japanese locale was missing from the toolbar")
}

func TestPreviewToolbarSwitchesByPaneWidthAndLanguageCount(t *testing.T) {
	var pane previewPane
	tt := previewTester(&pane)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	reply := coreReply{OK: true, CurrentIndex: -1, Locale: "zh-Hans",
		Languages: []string{"zh-Hans", "ja"}}
	pane.follow(coreRequest{Locale: new("zh-Hans")})
	pane.apply(reply)
	tt.Frame()
	toolbar := &pane.toolbar
	if pane.historyY != toolbarHeight+36 || toolbar.track.Y+(toolbar.track.H/2) != toolbarHeight+18 ||
		len(toolbar.segments) != 3 || toolbar.segments[0].locale != "" || toolbar.track.X != pane.left ||
		toolbar.secondary.hit.X+toolbar.secondary.hit.W != pane.left+pane.columnWidth {
		t.Fatalf("controls do not align with the content column: %+v", toolbar)
	}
	x, y := toolbar.secondary.hit.X+8, previewControlY+14
	if got := pane.clickAction(x, y); !got.changeSecondary || got.secondaryLocale != "ja" || got.menu != noPreviewMenu {
		t.Fatalf("two languages should enable the secondary language directly: %+v", got)
	}
	reply.SecondaryLocale = new("ja")
	pane.apply(reply)
	tt.Frame()
	if got := pane.clickAction(toolbar.secondary.hit.X+8, y); got != (previewAction{}) {
		t.Fatalf("two languages should leave the secondary language label inert: %+v", got)
	}
	if got := pane.clickAction(toolbar.close.hit.X+8, y); !got.changeSecondary || got.secondaryLocale != "" {
		t.Fatalf("secondary language close control did not clear the locale: %+v", got)
	}
	tt.SetSize(475, 640) // 419 px after the two side insets.
	if len(toolbar.segments) != 0 || toolbar.main.hit.W == 0 {
		t.Fatal("a narrow column must use the language dropdown")
	}
	if got := pane.clickAction(toolbar.main.hit.X+8, y); got.menu != previewMainMenu {
		t.Fatalf("main dropdown action = %+v", got)
	}
	tt.SetSize(700, 640)
	reply.Languages = []string{"zh-Hans", "ja", "en", "zh-Hant"}
	pane.apply(reply)
	tt.Frame()
	if len(toolbar.segments) != 0 || toolbar.main.hit.W == 0 || pane.localeEntries(previewMainMenu)[4].label != "繁體中文" {
		t.Fatal("four languages must use a menu with full language names")
	}
	reply.Languages, reply.SecondaryLocale = []string{"zh-Hans"}, nil
	pane.follow(coreRequest{})
	pane.apply(reply)
	tt.Frame()
	if pane.historyY != toolbarHeight || toolbar.main.hit.W != 0 || toolbar.secondary.hit.W != 0 || len(toolbar.segments) != 0 {
		t.Fatal("single-language preview reserved a second toolbar row")
	}
	reply.HasUnlabeledText = true
	pane.apply(reply)
	tt.Frame()
	if len(toolbar.segments) != 2 || toolbar.segments[0].locale != "" || toolbar.segments[1].locale != "zh-Hans" {
		t.Fatal("one shared language and a file with no default must still allow a choice")
	}
}

func TestPreviewTitleDragAreaHandlesDoubleClick(t *testing.T) {
	clicks := 0
	pane := previewPane{onTitleDoubleClick: func() { clicks++ }, titleRightInset: 138}
	tt := ui.NewTesterWith(func(c *ui.Context) {
		width, height := c.Size()
		surface := ui.Box(c).Fill().HandleInput(func(ev ui.InputEvent) bool {
			_, handled := pane.input(ev)
			return handled
		})
		pane.render(c, surface, width, height, true)
	}, 700, 640, ui.TesterOptions{Now: time.Unix(1, 0)})
	tt.ClickAt(16, 18)
	tt.ClickAt(16, 18)
	if clicks != 1 {
		t.Fatalf("double click on title blank triggered %d window actions", clicks)
	}
	for _, x := range []float32{pane.left + 5, 600} {
		tt.ClickAt(x, 18)
		tt.ClickAt(x, 18)
	}
	if clicks != 1 {
		t.Fatal("clicking the title text or caption controls was treated as a window drag")
	}
}

func TestPreviewFallbackBadgeFollowsLastLineAndScalesWithContent(t *testing.T) {
	var pane previewPane
	tt := previewTester(&pane)
	reply := coreReply{OK: true, CurrentIndex: 1, Locale: "en", Languages: []string{"zh", "ja", "en"}, Items: []coreItem{
		{Kind: "line", Text: "你怎么知道？海上什么都看不见。", ActualLocale: "zh", RequestedLocale: "en", SecondaryText: new("どうして？")},
		{Kind: "choice", Options: []coreOption{
			{Text: "Please let him in", ActualLocale: "en", RequestedLocale: "en"},
			{Text: "说不用了", ActualLocale: "zh", RequestedLocale: "en"},
		}},
		{Kind: "line", Text: "Current host has no requested locale", ActualLocale: "zh"},
	}}
	pane.apply(reply)
	tt.Frame()
	first, choice, legacy := pane.rows[0], pane.rows[1], pane.rows[2]
	line := first.line.layout.Lines()[0].Rect
	if first.name.layout != nil || first.badge.bounds.X != line.X+line.W+6 ||
		first.badge.label.layout == nil || first.badge.bounds.Y+first.badge.bounds.H > first.secondary.box.Y {
		t.Fatalf("narration badge is not after the primary text: %+v", first.badge)
	}
	if choice.options[0].badge.label.layout != nil || choice.options[1].badge.label.layout == nil || legacy.badge.label.layout != nil {
		t.Fatal("expected a badge only for known fallback languages")
	}
	originalHeight, originalBadge := first.height, first.badge.bounds.H
	originalTrack := pane.toolbar.track
	pane.zoom = 1.5
	tt.Frame()
	if first.height <= originalHeight || first.badge.bounds.H <= originalBadge || pane.toolbar.track != originalTrack {
		t.Fatal("preview zoom did not scale content without scaling the controls")
	}
	reply.Items[0].RequestedLocale = "zh"
	pane.apply(reply)
	tt.Frame()
	if pane.rows[0] == first || pane.rows[0].badge.label.layout != nil {
		t.Fatal("a reply changing only the line's requested locale failed to remove the badge")
	}
	first = pane.rows[0]
	reply.Items[1].Options = append([]coreOption(nil), reply.Items[1].Options...)
	reply.Items[1].Options[1].RequestedLocale = "zh"
	pane.apply(reply)
	tt.Frame()
	if pane.rows[0] != first || pane.rows[1] == choice || pane.rows[1].options[1].badge.label.layout != nil {
		t.Fatal("a reply changing only the option's requested locale failed to update only the choice")
	}
}

func TestPreviewSpeakerLanguageIsIndependentOfUnlabeledDialogue(t *testing.T) {
	var pane previewPane
	tt := previewTester(&pane)
	reply := coreReply{OK: true, Languages: []string{"zh-Hant"}, HasUnlabeledText: true, Items: []coreItem{{
		Kind: "line", SpeakerID: new("saki"), SpeakerName: new("丰川 祥子"), SpeakerLocale: "zh-Hant", Text: "bla bla",
	}}}
	pane.apply(reply)
	tt.Frame()
	original := pane.rows[0]
	if original.badge.label.layout != nil || original.item.ActualLocale != "" || pane.activeLocale() != "" {
		t.Fatalf("the speaker name mislabeled the original dialogue: %+v", original.item)
	}
	if name, language := pane.stageSpeakerName(&original.item); name != "丰川 祥子" || language != "zh-Hant" {
		t.Fatalf("stage name = %q (%s)", name, language)
	}
	reply.Items[0].SpeakerLocale = "ja"
	pane.apply(reply)
	if pane.rows[0] == original {
		t.Fatal("a change to only the speaker language retained the previous name layout")
	}
}

func TestPreviewFixedPrimaryUsesCoreSecondaryLanguageWithGlobalSecondaryLanguageOff(t *testing.T) {
	var pane previewPane
	tt := previewTester(&pane)
	for _, step := range []struct {
		locale, secondary string
	}{
		{"zh", `"你要去斯卡伯勒集市吗？"`},
		{"en", "null"},
	} {
		t.Run(step.locale, func(t *testing.T) {
			wire := `{"ok":true,"currentIndex":0,"locale":"` + step.locale + `","secondaryLocale":null,
				"languages":["ja","en","zh"],"items":[{"kind":"line","lineNumber":95,
				"text":"Are you going to Scarborough Fair?","actualLocale":"en","requestedLocale":"en",
				"secondaryText":` + step.secondary + `}]}`
			var reply coreReply
			if err := json.Unmarshal([]byte(wire), &reply); err != nil {
				t.Fatal(err)
			}
			pane.follow(coreRequest{EntryBlock: new("ScarboroughLyrics"), TargetLine: 95, Locale: new(step.locale)})
			pane.apply(reply)
			tt.Frame()
			row := pane.rows[0]
			if row.item.Text != "Are you going to Scarborough Fair?" || row.line.layout == nil || row.badge.label.layout != nil {
				t.Fatalf("fixed English primary line did not render as translated: %+v", row)
			}
			if pane.activeSecondaryLocale() != "" {
				t.Fatal("the per-item secondary language altered the reader's global controls")
			}
			if step.locale == "zh" {
				if got := row.item.SecondaryText; got == nil || *got != "你要去斯卡伯勒集市吗？" ||
					row.secondary.layout == nil || row.secondary.box.Y != row.line.box.Y+row.line.box.H {
					t.Fatalf("Core's secondary Chinese text was not directly under the English line: %+v", row)
				}
			} else if row.secondary.layout != nil || row.height != row.line.box.H {
				t.Fatal("an English-only Core reply rendered secondary text")
			}
		})
	}
}

func TestPreviewMisplacedParagraphLanguageShowsCoreLineInBottomErrorBar(t *testing.T) {
	var pane previewPane
	tt := previewTester(&pane)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	client := realCoreClient(t)
	for _, source := range []string{
		"@defaultLang: zh\n=== Lyrics ===\n  : 歌词",
		misplacedParagraphLanguage,
	} {
		editor := ktory.NewEditor(source)
		moveCoreCursor(t, editor, 3, ktory.BodyField)
		request := coreRequestAt(editor)
		pane.follow(request)
		if !client.submit(request) {
			t.Fatal("preview did not send the edited document to Core")
		}
		pane.apply(waitCoreReply(t, client))
		tt.Frame()
	}
	errorBar := &pane.errorBar
	bar := errorBar.rect(pane.width, pane.height)
	wantSummary := messages().PreviewErrorLineColumn("4", "3", messages().ProblemSyntaxError())
	if !errorBar.active || errorBar.issue.Line != 4 || errorBar.issue.Code != preview.SyntaxError ||
		errorBar.fullMessage() != wantSummary+"\n"+errorBar.issue.Message ||
		errorBar.summary.layout == nil || bar.Y+bar.H != pane.height || pane.historyBottom != bar.Y || len(pane.rows) != 1 {
		t.Fatalf("preview did not preserve history and show the Core diagnostic at the bottom: %+v", errorBar)
	}
}

func TestPreviewSecondaryTextUsesReplyTranslations(t *testing.T) {
	var pane previewPane
	tt := previewTester(&pane)
	reply := coreReply{OK: true, CurrentIndex: 2, Locale: "zh", SecondaryLocale: new("ja"), Items: []coreItem{
		{Kind: "line", Text: "有译文", SpeakerName: new("月岛"), SecondaryText: new("翻訳あり")},
		{Kind: "line", Text: "没有译文"},
		{Kind: "choice", Options: []coreOption{
			{Text: "请他上来", SecondaryText: new("乗せる")},
			{Text: "说不用了"},
		}},
	}}
	pane.apply(reply)
	tt.Frame()
	translated, untranslated := pane.rows[0], pane.rows[1]
	if translated.name.layout == nil || translated.secondary.layout == nil ||
		translated.secondary.box.Y != translated.line.box.Y+translated.line.box.H ||
		translated.height != translated.secondary.box.Y+translated.secondary.box.H {
		t.Fatalf("secondary dialogue was not laid out directly below the primary dialogue: %+v", translated)
	}
	if untranslated.secondary.layout != nil || untranslated.height != untranslated.line.box.H {
		t.Fatal("an absent secondary translation used vertical space")
	}
	choice := pane.rows[2]
	first, second := choice.options[0], choice.options[1]
	if first.secondary.layout == nil || second.secondary.layout != nil ||
		first.secondary.box.Y != first.box.Y+first.box.H || second.box.Y != first.secondary.box.Y+first.secondary.box.H+6 {
		t.Fatalf("unexpected secondary option layout: %+v", choice.options)
	}
	// Each Core reply owns its own decoded strings. Equal translations keep the same rows.
	reply.Items[0].SecondaryText = new("翻訳あり")
	reply.Items[2].Options = append([]coreOption(nil), reply.Items[2].Options...)
	reply.Items[2].Options[0].SecondaryText = new("乗せる")
	pane.apply(reply)
	if pane.rows[0] != translated || pane.rows[2] != choice {
		t.Fatal("equivalent secondary strings replaced stable history")
	}
	reply.Items[2].Options = append([]coreOption(nil), reply.Items[2].Options...)
	reply.Items[2].Options[0].SecondaryText = new("船に乗せる")
	pane.apply(reply)
	if pane.rows[0] != translated || pane.rows[2] == choice {
		t.Fatal("a changed secondary option failed to replace the changed row only")
	}
}

func TestPendingChoiceHoverFollowsPointer(t *testing.T) {
	var pane previewPane
	tt := previewTester(&pane)
	pane.apply(coreReply{OK: true, CurrentIndex: 0, Locale: "zh", SecondaryLocale: new("ja"), Items: []coreItem{
		{Kind: "choice", Pending: true, Options: []coreOption{
			{LineNumber: 5, Text: "不可选"},
			{LineNumber: 7, Text: "请他上来", CanSelect: true, SecondaryText: new("乗せる")},
		}},
	}})
	tt.Frame()
	tt.Advance(time.Second)
	row := pane.pending
	x := pane.left + 30
	y := pane.historyY + row.y - pane.scrollY()
	tt.Move(x, y+row.options[0].box.Y+2)
	if tt.Cursor() == ui.CursorPointer || row.options[0].hover.Target != 0 {
		t.Fatal("non-selectable option highlighted or changed the pointer")
	}
	option := &row.options[1]
	optionY := y + option.secondary.box.Y + 2
	tt.Move(x, optionY)
	tt.Advance(20 * time.Millisecond)
	if tt.Cursor() != ui.CursorPointer || option.hover.Target != 1 || option.hover.Value <= 0 || option.hover.Value >= 1 {
		t.Fatalf("hover did not begin fading in over the secondary option: %+v, cursor %v", option.hover, tt.Cursor())
	}
	if action := pane.clickAction(x, optionY); action.choiceLine != 7 {
		t.Fatalf("secondary option did not share the primary hit target: %+v", action)
	}
	tt.Advance(time.Second)
	if option.hover.Value != 1 {
		t.Fatalf("hover did not settle to full brightness: %+v", option.hover)
	}
	tt.Move(-1, optionY)
	tt.Advance(20 * time.Millisecond)
	if tt.Cursor() == ui.CursorPointer || option.hover.Target != 0 || option.hover.Value <= 0 || option.hover.Value >= 1 {
		t.Fatalf("leaving the pane did not start fading out: %+v, cursor %v", option.hover, tt.Cursor())
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Move(x, optionY)
	if option.hover.Value != 1 || tt.Cursor() != ui.CursorPointer {
		t.Fatal("hover did not snap into place with reduced motion")
	}
}

func TestPreviewErrorBarJumpAndRetry(t *testing.T) {
	a, tt := openTestLab(t, ": 第一行\n: 第二行\n: 第三行\n", 1200)
	client := newPreviewTestClient()
	a.previewSession = previewSession{started: true, client: client}
	tt.Frame()
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	t.Cleanup(a.closeStage)
	a.goToSourceLine(0)
	tt.Frame()

	// Deliver an error on line 3.
	firstReq := client.latest()
	if firstReq == nil {
		t.Fatal("initial preview request was not submitted")
	}
	prevID := firstReq.ID
	issue := coreError{Line: 3, Column: 2, Code: preview.RuntimeError, Message: "Boom"}
	deliverStage(t, tt, client, coreReply{Error: &issue})
	tt.Frame()

	p := &a.preview
	b := &p.errorBar
	if !b.active || !b.canJump || b.jumpBox.W <= 0 || b.retryBox.W <= 0 {
		t.Fatalf("error bar did not expose jump and retry actions: active=%v canJump=%v jump=%+v retry=%+v",
			b.active, b.canJump, b.jumpBox, b.retryBox)
	}

	originX := a.editorWidth + dividerWidth
	bar := b.rect(p.width, p.height)

	// Clicking Retry re-submits a preview request even when the script did not change.
	tt.ClickAt(originX+b.retryBox.X+b.retryBox.W/2, bar.Y+b.retryBox.Y+b.retryBox.H/2)
	tt.Frame()
	retryReq := client.latest()
	if retryReq == nil || retryReq.ID <= prevID {
		t.Fatalf("retry button did not re-submit preview request: prevID=%d retryReq=%+v", prevID, retryReq)
	}

	// Clicking Jump moves cursor to line 3 without showing "1 / 0" in the toast.
	tt.ClickAt(originX+b.jumpBox.X+b.jumpBox.W/2, bar.Y+b.jumpBox.Y+b.jumpBox.H/2)
	tt.Frame()
	if block, ok := a.doc.Editor.CursorBlock(); !ok || block.LineIndex != 2 {
		t.Fatalf("jump button moved cursor to line %d (ok=%v), want 2", block.LineIndex, ok)
	}
	if strings.Contains(a.files.toast.Text, "/ 0") {
		t.Fatalf("ad-hoc error jump produced a 1 / 0 toast: %q", a.files.toast.Text)
	}

	// Hide Jump when Line <= 0.
	noLine := coreError{Line: 0, Code: preview.RuntimeError, Message: "No line"}
	p.apply(coreReply{Error: &noLine})
	tt.Frame()
	if b.canJump || b.jumpBox.W != 0 {
		t.Fatalf("jump button should be hidden when Line <= 0: canJump=%v jumpBox=%+v", b.canJump, b.jumpBox)
	}

	// Hide Jump when ExternalSection lacks a resolvable project file.
	extMissing := coreError{Line: 2, Code: preview.ExternalSection}
	extMissing.Params.Path = "missing.ktr"
	p.apply(coreReply{Error: &extMissing})
	tt.Frame()
	if b.canJump || b.jumpBox.W != 0 {
		t.Fatalf("jump button should be hidden for unresolvable ExternalSection: canJump=%v jumpBox=%+v", b.canJump, b.jumpBox)
	}
}
