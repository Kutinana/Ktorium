package main

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/motion"
)

func TestLoopChoicePreviewCaptionAndUnavailableOption(t *testing.T) {
	var pane previewPane
	tt := previewTester(&pane)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	var reply coreReply
	err := json.Unmarshal([]byte(`{"ok":true,"currentIndex":0,"locale":"zh","items":[
		{"kind":"choice","loop":true,"loopLimit":3,"pending":true,"options":[
			{"lineNumber":2,"text":"已经选过","canSelect":false},
			{"lineNumber":4,"text":"可以再选","canSelect":true}
		]}]}`), &reply)
	if err != nil {
		t.Fatal(err)
	}
	pane.apply(reply)
	tt.Frame()
	limited := pane.pending
	if !limited.item.Loop || limited.item.LoopLimit == nil || *limited.item.LoopLimit != 3 {
		t.Fatalf("loop protocol = %+v", limited.item)
	}
	checkCaption := func(row *previewRow, label string) {
		t.Helper()
		box := row.loopCaption.box
		want := newPreviewText(label, interfaceFont(12, 16, 400), 0, 0, 0)
		if row.loopCaption.layout == nil || box.W != want.box.W ||
			box.X+box.W != pane.columnWidth-14 || row.options[0].box.Y != 24 || box.Y+box.H > row.options[0].box.Y {
			t.Fatalf("caption %q has wrong bounds: %+v, option %+v", label, box, row.options[0].box)
		}
	}
	checkCaption(limited, "循环 · 最多 3 次")
	reply.Items[0].LoopLimit = nil
	pane.apply(reply)
	tt.Frame()
	row := pane.pending
	if row == limited {
		t.Fatal("changing the loop limit reused the previous row")
	}
	checkCaption(row, "循环")
	x := pane.left + 30
	y := pane.historyY + row.y + row.options[0].box.Y + 2 - pane.scrollY()
	tt.Move(x, y)
	if tt.Cursor() == ui.CursorPointer || row.options[0].hover.Target != 0 ||
		pane.clickAction(x, y) != (previewAction{}) ||
		pane.pendingOptionColor(false, 1, 1) != pane.palette.speaker.Alpha(.3) {
		t.Fatal("an unavailable option must stay at 30% and ignore the pointer")
	}
	reply.Items[0].Loop = false
	pane.apply(reply)
	tt.Frame()
	if row := pane.pending; row.loopCaption.layout != nil || row.options[0].box.Y != 12 {
		t.Fatalf("ordinary choice has loop styling: %+v", row)
	}
}

func TestLoopChoicePaperAcrossViews(t *testing.T) {
	const source = "#choice.loop(count=3)\n  + [离开] -> break\n  * [走] -> Tower\n#choice\n  * [下一步]\n=== Tower ===\n  : 到达"
	a, tt := openTestLab(t, source, 940)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	for _, mode := range []ktory.Mode{ktory.Writing, ktory.TranslationMode, ktory.Performance} {
		a.setMode(mode)
		tt.Frame()
		p := &a.paper
		loop, ordinary := p.choices[0].top, p.choices[1].top
		pad := func(row *paperRow) float32 { return row.height - row.choiceOutside }
		if loop.loopStyle.Value != 1 || ordinary.loopStyle.Value != 0 || pad(ordinary) != 16 || ordinary.loopCaption.value != "" {
			t.Fatal("only the loop group should have the left rule")
		}
		repeat := p.byID[a.doc.Editor.SourceLineID(1)]
		once := p.byID[a.doc.Editor.SourceLineID(2)]
		if mode == ktory.Performance {
			if pad(loop) != 16 || loop.loopCaption.value != "" || repeat.repeat || once.repeat {
				t.Fatal("performance should add only the left rule")
			}
			place(t, a, tt, 6, ktory.BodyField, 0)
			if repeat.texts[0].value != "+" || once.texts[0].value != "*" {
				t.Fatal("performance should show the source markers")
			}
			continue
		}
		if pad(loop) != 28 || loop.loopCaption.value != "循环 · 最多 3 次" || loop.loopCaption.font.Size != 12 ||
			loop.loopCaption.color != p.palette.speaker.Alpha(.6) || loop.loopCaption.x+loop.loopCaption.width != loop.right {
			t.Fatalf("unexpected loop paper caption: %+v", loop.loopCaption)
		}
		if repeat.repeatStyle.Value != 1 || repeat.repeatIcon.W != 12 || once.repeatStyle.Value != 0 ||
			repeat.flow.kind != ktory.Break || once.flow.kind != ktory.Jump {
			t.Fatal("repeat icon or inline transfer missing")
		}
		for _, test := range []struct {
			row  *paperRow
			text string
		}{{repeat, "退出循环"}, {once, "Tower"}} {
			i := slices.IndexFunc(test.row.texts, func(text paperText) bool { return text.value == test.text })
			if i != 1 || test.row.texts[i].field != ktory.StopField || test.row.transfer.target != 0 ||
				test.row.texts[i].color != p.palette.muted {
				t.Fatalf("inline transfer %q was not drawn as read-only weak text: %+v", test.text, test.row.texts)
			}
			original, suffix := test.row.texts[0], test.row.texts[i]
			if suffix.x <= original.x+original.width || suffix.y >= original.height {
				t.Fatal("short transfer should be on the same row after the label")
			}
		}
		if mode == ktory.Writing {
			x := repeat.repeatIcon.X + 6 + repeat.shiftX()
			y := p.viewportTop + repeat.y - p.scrollY() + repeat.repeatIcon.Y + 6
			tt.Move(x, y)
			tt.Advance(599 * time.Millisecond)
			if _, shown := tt.Find("可重复"); shown {
				t.Fatal("repeat tooltip showed before 600 ms")
			}
			tt.Advance(time.Millisecond)
			if _, shown := tt.Find("可重复"); !shown {
				t.Fatal("repeat tooltip missing at 600 ms")
			}
			tt.Move(x-15, y)
			if _, shown := tt.Find("可重复"); shown {
				t.Fatal("repeat tooltip is still visible outside the icon")
			}
		}
	}
}

func TestChoiceStyleFadesWhileTheBlockHeightAnimates(t *testing.T) {
	a, tt := openTestLab(t, "#choice\n  * [第一项]\n    : 分支", 940)
	place(t, a, tt, 1, ktory.OptionField, 0)
	top := a.paper.choices[0].top
	option := a.paper.byID[a.doc.Editor.Cursor.Block]
	originalHeight := top.heightSpring.Value
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyL)
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyR)
	tt.Advance(60 * time.Millisecond)
	if top.loopStyle.Value <= 0 || top.loopStyle.Value >= 1 ||
		option.repeatStyle.Value <= 0 || option.repeatStyle.Value >= 1 ||
		top.heightSpring.Value <= originalHeight || top.heightSpring.Value >= float64(top.height) {
		t.Fatal("choice decorations and height should be in transition")
	}
	tt.Advance(2 * motion.Press)
	tt.Frame()
	if top.loopStyle.Value != 1 || option.repeatStyle.Value != 1 {
		t.Fatalf("choice decorations should finish fading in at the spring target: %g, %g", top.loopStyle.Value, option.repeatStyle.Value)
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyL)
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyR)
	tt.Advance(2 * motion.Control)
	tt.Frame()
	if top.loopStyle.Value != 0 || option.repeatStyle.Value != 0 {
		t.Fatal("choice decorations should finish fading out at the spring target")
	}
}

func TestChoiceMenuAndShortcutsShareWritingScope(t *testing.T) {
	const source = "#choice.foo\n  * [第一项]\n    : 分支\n: 外面"
	a, tt := openTestLab(t, source, 940)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	place(t, a, tt, 2, ktory.BodyField, -1)
	item := func(label string) int {
		return slices.IndexFunc(a.menu.entries, func(item menuItem) bool { return item.label == label })
	}
	clickItem := func(index int) {
		menu := &a.menu
		tt.ClickAt(menu.box.X+70, menu.box.Y+menuPadding+menu.tops[index]+menuRow/2-float32(menu.viewport.Value))
	}
	tt.Key(ui.Alt, ui.Key2)
	group, insert := item("选项组"), item("插入")
	loop, repeat := item("循环出现"), item("设为可重复选项")
	if group < 0 || loop != group+1 || repeat != group+2 || repeat >= insert ||
		a.menu.entries[loop].checked || a.menu.entries[repeat].checked {
		t.Fatalf("expected the choice toggles before Insert: %+v", a.menu.entries)
	}
	clickItem(loop)
	requireSource(t, a, "#choice.foo.loop\n  * [第一项]\n    : 分支\n: 外面")
	if !a.menu.open || !a.menu.entries[loop].checked {
		t.Fatal("loop toggle did not keep the menu open and checked")
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyR)
	requireSource(t, a, "#choice.foo.loop\n  + [第一项]\n    : 分支\n: 外面")
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyL)
	requireSource(t, a, "#choice.foo\n  + [第一项]\n    : 分支\n: 外面")
	for range 3 {
		if !a.doc.Editor.Undo() {
			t.Fatal("expected one undo per toggle")
		}
	}
	requireSource(t, a, source)

	place(t, a, tt, 3, ktory.BodyField, -1)
	tt.Key(ui.Alt, ui.Key2)
	if item("选项组") >= 0 {
		t.Fatal("choice menu appeared outside the group")
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyL)
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyR)
	requireSource(t, a, source)
	tt.Key(0, ui.KeyEscape)

	place(t, a, tt, 2, ktory.BodyField, -1)
	tt.Key(0, ui.KeyEnter)
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Type("/")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	e := a.doc.Editor
	row := a.paper.byID[e.Cursor.Block]
	if !row.choiceInput || !slices.ContainsFunc(a.paper.choices, func(choice paperChoice) bool {
		return choice.top.loop && choice.top.loopCaption.value == "循环" && choice.top.height-choice.top.choiceOutside == 28
	}) {
		t.Fatal("a new loop must show its decoration before commit")
	}
	tt.Key(ui.Alt, ui.Key2)
	repeat = item("设为可重复选项")
	if repeat < 0 {
		t.Fatal("opening the Edit menu discarded the uncommitted option")
	}
	clickItem(repeat)
	tt.Key(0, ui.KeyEscape)
	if row := a.paper.byID[e.Cursor.Block]; !row.choiceInput || row.repeatStyle.Value != 1 {
		t.Fatal("the pending option did not update its repeat icon")
	}
	requireSource(t, a, source)
	tt.Key(0, ui.KeyEscape)

	for _, mode := range []ktory.Mode{ktory.TranslationMode, ktory.Performance, ktory.ScriptMode} {
		a.setMode(mode)
		tt.Frame()
		tt.Key(ui.Alt, ui.Key2)
		if item("选项组") >= 0 {
			t.Fatalf("choice toggles in mode %v", mode)
		}
		tt.Key(ui.Ctrl|ui.Shift, ui.KeyL)
		tt.Key(ui.Ctrl|ui.Shift, ui.KeyR)
		requireSource(t, a, source)
		tt.Key(0, ui.KeyEscape)
	}
}

func TestPreviewRequestsPreserveRepeatedAuthorSelections(t *testing.T) {
	a, tt := openTestLab(t, loopPreviewScene, 1080)
	client := newPreviewTestClient()
	a.previewSession = previewSession{client: client, started: true}
	place(t, a, tt, 4, ktory.BodyField, 0)
	a.applyPreviewAction(previewAction{advance: true}, tt.Now())
	picks := []int{4, 2, 4}
	for i, line := range picks {
		a.applyPreviewAction(previewAction{choiceLine: line}, tt.Now())
		got := client.latest()
		if got == nil || got.ExtraSteps != i+2 || !slices.Equal(got.ChoicePath, append([]int{4}, picks[:i+1]...)) {
			t.Fatalf("click %d lost the target prefix or author selections: %+v", i+1, got)
		}
	}
}
