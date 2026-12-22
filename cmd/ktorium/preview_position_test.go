package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

func TestPreviewAtChoiceOptionWaitsForSelection(t *testing.T) {
	const source = `@defaultLang: zh

: 你好，我是 Ktory。
  @en: Hello. I'm Ktory.

: Ktory 简单、有趣、优雅。希望你会喜欢。
  @en: Ktory is simple, delightful, and elegant.

: 想知道你是…… .wait(0.6).next
  @en: May I ask—are you…

#choice
  * [@zh: "我是剧作家"]
    [@en: "I'm a writer"]
    -> Writers
  * [@zh: "我是开发者"]
    [@en: "I'm a developer"]
    -> Developers

=== Writers ===
  #.enter(writer)
  -> end

=== Developers ===
  #.enter(developer)
  -> end`
	client := realCoreClient(t)
	// Keep the actual Core reply and the editor's marker mapping in the same test.
	a, _ := openTestLab(t, source, benchmarkViewport)
	e := a.doc.Editor
	for _, tc := range []struct {
		mode  ktory.Mode
		field ktory.Field
		lines []int
	}{
		{ktory.ScriptMode, ktory.RawField, []int{13, 14, 16, 17}},
		{ktory.Writing, ktory.OptionField, []int{13, 16}},
		{ktory.Performance, ktory.RawField, []int{13, 14, 16, 17}},
		{ktory.TranslationMode, ktory.TranslationField, []int{13, 16}},
	} {
		e.SetMode(tc.mode)
		for _, line := range tc.lines {
			moveCoreCursor(t, e, line, tc.field)
			a.preview.request = coreRequestAt(e)
			client.resetDocument()
			client.submit(a.preview.request)
			reply := waitCoreReply(t, client)
			a.preview.apply(reply)
			item, ok := a.preview.currentItem()
			if !reply.OK || reply.Ended || reply.StopLine != nil || !ok ||
				item.Kind != "choice" || !item.Pending || a.preview.pending == nil || len(item.Options) != 2 {
				t.Errorf("mode %v, source line %d: got %s at line %d, pending=%t, ended=%t, error=%+v",
					tc.mode, line, item.Kind, item.LineNumber, item.Pending, reply.Ended, reply.Error)
				continue
			}
			if target := a.previewTarget(); target.Block != e.SourceLineID(12) || !target.pendingChoice {
				t.Errorf("mode %v, line %d: marker = %+v, want first option at line 13", tc.mode, line, target)
			}
		}
	}
}

func TestPreviewPositionMapsVisibleAndCollapsedRows(t *testing.T) {
	const source = "yue: Alpha\n  @ja: A\n  .wait(1)\n#choice\n  * [@zh: \"First\"]\n    [@ja: \"One\"]\n    : Branch\n  + [@zh: \"Second\"]\n    : Other\n: End"
	a, tt := openTestLab(t, source, 1080)
	e := a.doc.Editor
	items := []struct {
		name            string
		item            coreItem
		writingLine     int
		writingField    ktory.Field
		performanceLine int
		performanceText string
	}{
		{"dialogue", coreItem{Kind: "line", LineNumber: 1}, 0, ktory.BodyField, 0, ""},
		{"hidden translation", coreItem{Kind: "line", LineNumber: 2}, 0, ktory.BodyField, 1, "A"},
		{"hidden attachment", coreItem{Kind: "line", LineNumber: 3}, 0, ktory.BodyField, 2, ".wait"},
		{"hidden choice opener", coreItem{Kind: "line", LineNumber: 4}, 4, ktory.OptionField, 3, "choice"},
		{"hidden option translation", coreItem{Kind: "line", LineNumber: 6}, 4, ktory.OptionField, 5, "One"},
		{"chosen", coreItem{Kind: "choice", LineNumber: 4, Options: []coreOption{{LineNumber: 5}, {LineNumber: 8, Chosen: true}}}, 7, ktory.OptionField, 7, "Second"},
		{"pending", coreItem{Kind: "choice", LineNumber: 4, Pending: true, Options: []coreOption{{LineNumber: 5}, {LineNumber: 8}}}, 4, ktory.OptionField, 4, "First"},
	}
	for _, mode := range []ktory.Mode{ktory.Writing, ktory.Performance} {
		e.SetMode(mode)
		tt.Frame()
		for _, tc := range items {
			line, field, offset := tc.writingLine, tc.writingField, 0
			if mode == ktory.Performance {
				line, field = tc.performanceLine, ktory.BodyField
				if tc.performanceText != "" {
					field = ktory.RawField
					offset = strings.Index(strings.Split(source, "\n")[line], tc.performanceText)
					if tc.name == "hidden attachment" {
						// BodyStart for an attachment points to its tag name.
						offset = e.Script.Lines[line].BodyStart - e.Script.Lines[line].Start
					}
				}
			}
			want := positionAt(t, a, line, field, offset)
			if got := manuscriptPosition(e, previewItemLine(tc.item)-1); got != want {
				t.Errorf("mode %v, %s: position = %+v, want %+v", mode, tc.name, got, want)
			}
		}
	}
	if got := manuscriptPosition(e, len(e.Script.Lines)); got.Block != 0 {
		t.Errorf("out-of-range position = %+v", got)
	}
}

func TestPreviewTargetTracksLineAcrossProjectionAndSourceChanges(t *testing.T) {
	const source = ": First\n  @ja: 最初\n: Last"
	a, _ := openTestLab(t, source, benchmarkViewport)
	e := a.doc.Editor
	line := 2
	a.preview.lastReply = &coreReply{StopLine: &line}
	a.preview.appliedRequest.Text = source
	id := e.SourceLineID(1)
	a.previewSession.lineID = id
	if got := a.previewPosition(); got.Block != e.SourceLineID(0) || got.Field != ktory.BodyField {
		t.Fatalf("writing did not target the owner of the hidden translation: %+v", got)
	}
	e.SetMode(ktory.ScriptMode)
	if got := a.previewPosition(); got.Block != id || got.Field != ktory.RawField {
		t.Fatalf("source view did not target the translation itself: %+v", got)
	}
	e.SetCursor(ktory.Position{Block: e.SourceLineID(0), Field: ktory.RawField}, false)
	e.Paste("// prelude\n")
	if e.SourceLineID(2) != id {
		t.Fatal("fixture edit did not move the translation down one line")
	}
	if got := a.previewPosition(); got.Block != id || got.Field != ktory.RawField {
		t.Fatalf("preview lost the translated row's identity after editing: %+v", got)
	}
}

func TestShorthandRowsShareSectionRuleAndPreviewPosition(t *testing.T) {
	const source = "=== LowerLadder ===\n  第一盏灯亮了。\n  第二盏灯亮了。\n根层级。"
	a, tt := openTestLab(t, source, 1080)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	e := a.doc.Editor
	for _, mode := range []ktory.Mode{ktory.Writing, ktory.Performance} {
		e.SetMode(mode)
		tt.Frame()
		field := ktory.StopField
		if mode == ktory.Performance {
			field = ktory.RawField
		}
		section := positionAt(t, a, 0, field, 0)
		last := positionAt(t, a, 2, ktory.BodyField, 0)
		rule := a.paper.sectionRules[section.Block]
		if rule == nil || rule.lastRow != last.Block || rule.lastEnd <= rule.start {
			t.Fatalf("mode %v, section rule = %+v", mode, rule)
		}
		for i := 1; i <= 3; i++ {
			pos := positionAt(t, a, i, ktory.BodyField, 0)
			row := a.paper.byID[pos.Block]
			wantSection := section.Block
			if i == 3 {
				wantSection = 0
			}
			if row.kind != ktory.Narration || row.sectionID != wantSection || manuscriptPosition(e, i) != pos {
				t.Fatalf("mode %v, line %d did not project as a narration beat in section %d", mode, i+1, wantSection)
			}
			e.SetCursor(pos, false)
			req := coreRequestAt(e)
			if req.TargetLine != i+1 || req.EntryBlock == nil && i < 3 || req.EntryBlock != nil && (i == 3 || *req.EntryBlock != "LowerLadder") {
				t.Fatalf("mode %v, line %d preview request: %+v", mode, i+1, req)
			}
		}
	}
}

func attachPositionTestClient(a *lab, tt *ui.Tester) *coreClient {
	if a.previewSession.client != nil {
		a.previewSession.client.close()
	}
	a.closeStage()
	client := newPreviewTestClient()
	a.preview = previewPane{}
	a.previewSession = previewSession{client: client, started: true}
	tt.Frame()
	return client
}

func showPositionTestReply(t *testing.T, client *coreClient, tt *ui.Tester, current int, items ...coreItem) {
	t.Helper()
	req := client.latest()
	if req == nil {
		t.Fatal("no preview request to answer")
	}
	client.Accept(coreReply{ID: &req.ID, OK: true, Locale: "zh", Items: items, CurrentIndex: current})
	tt.Frame()
}

func TestPreviewMarkerSlidesFadesAndCanBeClicked(t *testing.T) {
	a, tt := openTestLab(t, ": Alpha\n: "+strings.Repeat("后续", 80), 1080)
	client := attachPositionTestClient(a, tt)
	alpha := coreItem{Kind: "line", LineNumber: 1, Text: "Alpha"}
	beta := coreItem{Kind: "line", LineNumber: 2, Text: "后续"}
	m := &a.paper.previewMarker
	if m.alpha.Value != 0 || a.previewPosition().Block != 0 {
		t.Fatal("empty preview drew a marker")
	}
	showPositionTestReply(t, client, tt, 0, alpha)
	tt.Advance(20 * time.Millisecond)
	if m.alpha.Value <= 0 || m.alpha.Value >= .70 {
		t.Fatalf("marker did not fade in: %+v", m.alpha)
	}
	tt.Advance(300 * time.Millisecond)
	firstY := m.y.Value
	a.applyPreviewAction(previewAction{advance: true}, tt.Now())
	showPositionTestReply(t, client, tt, 0, alpha, beta)
	want := positionAt(t, a, 1, ktory.BodyField, 0)
	row := a.paper.byID[want.Block]
	body := row.texts[1]
	line := body.lines[0].Rect
	if m.y.Target != float64(row.y+body.y+line.Y+line.H/2) || len(body.lines) < 2 {
		t.Fatalf("marker target = %v, row = %+v", m.y.Target, row.paperRowLayout)
	}
	tt.Advance(20 * time.Millisecond)
	if m.y.Value <= firstY || m.y.Value >= m.y.Target {
		t.Fatalf("marker did not slide: %+v", m.y)
	}
	tt.Advance(300 * time.Millisecond)
	r := a.paper.previewMarkerRect()
	if r.X != a.paper.left-30 || r.W != 6 || r.H != 8 {
		t.Fatalf("marker geometry = %+v", r)
	}
	tt.Move(r.X+r.W/2, toolbarHeight+r.Y+r.H/2)
	if tt.Cursor() != ui.CursorPointer {
		t.Fatal("preview marker did not use the hand cursor")
	}
	tt.ClickAt(r.X+r.W/2, toolbarHeight+r.Y+r.H/2)
	if a.doc.Editor.Cursor != want || a.preview.current != 1 {
		t.Fatalf("marker click cursor = %+v, preview index = %v", a.doc.Editor.Cursor, a.preview.current)
	}
	if req := client.latest(); req == nil || req.TargetLine != 2 || req.ExtraSteps != 0 {
		t.Fatalf("jump request = %+v", req)
	}
	showPositionTestReply(t, client, tt, 1, alpha, beta)
	if item, ok := a.preview.currentItem(); !ok || item.LineNumber != beta.LineNumber {
		t.Fatalf("jump changed the current item: %+v", item)
	}
	showPositionTestReply(t, client, tt, 0, coreItem{Kind: "line", LineNumber: 99})
	tt.Advance(20 * time.Millisecond)
	if m.alpha.Value <= 0 || m.alpha.Value >= .70 || m.alpha.Target != 0 {
		t.Fatalf("unmapped marker did not fade out: %+v", m.alpha)
	}
}

func TestJumpKeepsPendingChoiceAndUsesLastResultWhenClosed(t *testing.T) {
	const source = ": Start\n#choice\n  * [@zh: \"First\"]\n    : A\n  + [@zh: \"Second\"]\n    : B\n: End"
	a, tt := openTestLab(t, source, 1080)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	client := attachPositionTestClient(a, tt)
	start := coreItem{Kind: "line", LineNumber: 1, Text: "Start"}
	choice := coreItem{Kind: "choice", LineNumber: 2, Pending: true, Options: []coreOption{{LineNumber: 3}, {LineNumber: 5}}}
	showPositionTestReply(t, client, tt, 0, start)
	a.applyPreviewAction(previewAction{advance: true}, tt.Now())
	showPositionTestReply(t, client, tt, 0, start, choice)
	req := client.latest()
	a.paper.manual = tt.Now()
	tt.Key(ui.Ctrl, ui.KeyJ)
	want := positionAt(t, a, 2, ktory.OptionField, 0)
	if a.doc.Editor.Cursor != want || a.doc.Editor.Anchor != want || a.preview.pending == nil || a.preview.current != 1 {
		t.Fatalf("pending jump cursor = %+v, pending = %v, current = %d", a.doc.Editor.Cursor, a.preview.pending != nil, a.preview.current)
	}
	if client.latest() != req || req.TargetLine != 1 || req.ExtraSteps != 1 {
		t.Fatalf("jump replaced the pending playback request: %+v", client.latest())
	}
	if !a.paper.manual.IsZero() || a.paper.previewMarker.y.Value-a.paper.viewport.Value != float64(a.paper.viewportHeight/2) {
		t.Fatal("jump did not center the destination after manual scrolling")
	}
	tt.Key(ui.Ctrl, ui.KeyBackslash)
	place(t, a, tt, 0, ktory.BodyField, -1)
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyTab)
	tt.Type("Inserted")
	if got := positionAt(t, a, 3, ktory.OptionField, 0); got != want {
		t.Fatalf("test insertion did not shift the option by one line: %+v", got)
	}
	tt.Key(ui.Ctrl, ui.KeyJ)
	if a.splitShown || a.doc.Editor.Cursor != want || a.preview.current != 1 {
		t.Fatalf("jump with closed preview cursor = %+v, shown = %v, current = %d", a.doc.Editor.Cursor, a.splitShown, a.preview.current)
	}
}

func TestJumpToSelectedChoiceFromPreviewFocusInPerformance(t *testing.T) {
	const opener = ": Start\n"
	const choiceSource = "#choice\n  * [@zh: \"First\"]\n    : A\n  + [@zh: \"Second\"]\n    : B\n: End"
	padding := strings.Repeat(": Before\n", 40)
	a, tt := openTestLab(t, opener+padding+choiceSource, 1080)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.Key2)
	tt.Key(ui.Ctrl, ui.KeyT)
	client := attachPositionTestClient(a, tt)
	start := coreItem{Kind: "line", LineNumber: 1, Text: "Start"}
	choice := coreItem{Kind: "choice", LineNumber: 42, Options: []coreOption{{LineNumber: 43}, {LineNumber: 45, Chosen: true}}}
	showPositionTestReply(t, client, tt, 0, start)
	// An actual preview click gives the pane keyboard focus and continues.
	tt.ClickAt(a.editorWidth+60, previewBarHeight+20)
	if !a.previewFocused {
		t.Fatal("preview did not take keyboard focus")
	}
	showPositionTestReply(t, client, tt, 0, start, choice)
	tt.Key(ui.Ctrl, ui.KeyJ)
	const rawPrefix = `  + [@zh: "`
	want := positionAt(t, a, 44, ktory.RawField, len(rawPrefix))
	caret, ok := a.paper.caret(want)
	if a.doc.Editor.Cursor != want || a.previewFocused || !ok || caret.Y < 8 || caret.Y+caret.H > a.paper.viewportHeight-8 {
		t.Fatalf("jump cursor = %+v, preview focused = %v, caret = %+v", a.doc.Editor.Cursor, a.previewFocused, caret)
	}
	if current, ok := a.preview.currentItem(); !ok || previewItemLine(current) != 45 {
		t.Fatalf("jump changed the selected option: %+v", current)
	}
}

func TestDirectiveStopMarkerAndJumpAcrossViews(t *testing.T) {
	a, tt := openTestLab(t, "#.bg(cliff)\n: First\n#.bgPan(down)\n: End", 1080)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	client := attachPositionTestClient(a, tt)
	a.setStageMode(true)
	tt.Frame()
	for _, mode := range []ktory.Mode{ktory.Writing, ktory.Performance, ktory.ScriptMode, ktory.TranslationMode} {
		a.doc.Editor.SetMode(mode)
		tt.Frame()
		field := ktory.StopField
		if mode == ktory.Performance || mode == ktory.ScriptMode {
			field = ktory.RawField
		}
		for _, line := range []int{1, 3} {
			req := client.latest()
			reply := coreReply{ID: &req.ID, OK: true, CurrentIndex: -1, StopLine: new(line)}
			if line == 3 {
				reply.Items = []coreItem{{Kind: "line", LineNumber: 2, Text: "First"}}
				reply.CurrentIndex = 0
			}
			client.Accept(reply)
			tt.Frame()
			want := manuscriptPosition(a.doc.Editor, line-1)
			if want.Block != a.doc.Editor.SourceLineID(line-1) || want.Field != field || a.previewPosition() != want {
				t.Fatalf("mode %v: marker position = %+v, want %+v", mode, a.previewPosition(), want)
			}
			row := a.paper.byID[want.Block]
			if row == nil || a.paper.previewMarker.alpha.Target != .70 ||
				a.paper.previewMarker.y.Target < float64(row.y) ||
				a.paper.previewMarker.y.Target > float64(row.y+row.height) {
				t.Fatalf("mode %v: marker not on directive row", mode)
			}
			tt.Key(ui.Ctrl, ui.KeyJ)
			if a.doc.Editor.Cursor != want {
				t.Fatalf("mode %v: Ctrl+J = %+v, want %+v", mode, a.doc.Editor.Cursor, want)
			}
		}
	}
}
func TestPreviewDebouncesUncommittedChoiceInput(t *testing.T) {
	a, tt := openTestLab(t, ": Alpha", benchmarkViewport)
	client := attachPositionTestClient(a, tt)
	e := a.doc.Editor
	place(t, a, tt, 0, ktory.BodyField, -1)
	tt.Key(0, ui.KeyEnter)
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Type("*")
	tt.Type("First")
	tt.Advance(previewEditDelay)
	tt.Frame()
	req := client.latest()
	if req == nil || !strings.Contains(req.Text, "#choice\n  * [First]") || len(req.ChoicePath) != 0 {
		t.Fatalf("draft choice request = %+v", req)
	}
	if e.Text != ": Alpha" {
		t.Fatalf("preview committed the draft: %q", e.Text)
	}
	real := realCoreClient(t)
	real.submit(*req)
	reply := waitCoreReply(t, real)
	if !reply.OK || reply.CurrentIndex < 0 || !reply.Items[reply.CurrentIndex].Pending {
		t.Fatalf("draft choice was not pending: %+v", reply)
	}
	tt.Type("!")
	tt.Advance(previewEditDelay)
	tt.Frame()
	req = client.latest()
	if req == nil || !strings.Contains(req.Text, "[First!]") || e.Text != ": Alpha" {
		t.Fatalf("draft update = %+v; document = %q", req, e.Text)
	}
}
