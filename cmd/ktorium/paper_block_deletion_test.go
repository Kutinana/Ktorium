package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

func TestPaperBlockDeletionFrameAndCollapse(t *testing.T) {
	const source = "#choice.loop\n  + [唯一]\n    : 分支\n: 外面"
	a, tt := openTestLab(t, source, 900)
	place(t, a, tt, 1, ktory.OptionField, 0)
	frame := &a.paper.blockDeletion
	tt.KeyDown(ui.KeyBackspace)
	tt.KeyRepeat(0, ui.KeyBackspace)
	tt.KeyUp(ui.KeyBackspace)
	tt.Advance(200 * time.Millisecond)
	group := a.paper.choices[0].rect()
	want := ui.Rect{X: group.X - 4, Y: group.Y - 4, W: group.W + 8, H: group.H + 8}
	if frame.opacity.Value != 1 || frame.key != ktory.Backspace || frame.frames[0].box != want {
		t.Fatalf("group frame = %+v, want %+v and the Backspace keycap", frame, want)
	}
	requireSource(t, a, source)

	tt.Key(0, ui.KeyEscape)
	if frame.opacity.Value <= 0 || frame.opacity.Target != 0 {
		t.Fatal("cancelling should start a fade")
	}
	tt.Advance(400 * time.Millisecond)
	if frame.opacity.Value != 0 {
		t.Fatal("the frame did not fade out")
	}
	requireSource(t, a, source)

	tt.Key(0, ui.KeyBackspace)
	tt.Advance(200 * time.Millisecond)
	height := frame.frames[0].box.H
	tt.Key(0, ui.KeyBackspace)
	requireSource(t, a, ": 外面")
	tt.Advance(45 * time.Millisecond)
	if !frame.collapsing || !frame.frames[0].first.exiting || frame.frames[0].box.H >= height || frame.frames[0].box.H <= 8 {
		t.Fatalf("the frame should collapse with the departing group: %+v", frame)
	}
	tt.Advance(400 * time.Millisecond)
	if frame.opacity.Value != 0 || frame.collapsing {
		t.Fatal("frame survived the collapse")
	}
}

func TestSettledPaperBlockDeletionReusesFrame(t *testing.T) {
	const source = "=== Tall ===\n  : 决定\n  : 正文\n: 外面"
	a, tt := openTestLab(t, source, 900)
	place(t, a, tt, 0, ktory.StopField, 0)
	tt.Key(0, ui.KeyDelete)
	tt.Advance(time.Second)
	frame := &a.paper.blockDeletion
	if frame.opacity.Value != 1 || len(frame.frames) != 1 {
		t.Fatalf("section deletion frame was not shown: %+v", frame)
	}
	first := &frame.frames[0]
	for range 8 {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		if len(frame.frames) != 1 || &frame.frames[0] != first {
			t.Fatal("settled section deletion frame was rebuilt")
		}
	}
	if first.box != a.paper.blockDeletionBox(*first) {
		t.Fatal("cached deletion frame does not match the row geometry")
	}
}

func TestPaperBlockDeletionDelKeycapAndCancellation(t *testing.T) {
	source := "=== Tall ===\n" + strings.Repeat("  : 这是一行\n", 24) + ": 外面"
	a, tt := openTestLab(t, source, 900)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	place(t, a, tt, 0, ktory.StopField, 0)
	frame := &a.paper.blockDeletion
	tt.Key(0, ui.KeyDelete)
	if frame.key != ktory.Delete || frame.opacity.Value != 1 || frame.frames[0].box.H <= a.paper.viewportHeight {
		t.Fatalf("section frame should span the tall section: %+v", frame)
	}
	viewport := ui.Rect{Y: 3, W: 800, H: a.paper.viewportHeight}
	box := blockDeletionKeycap(frame.frames[0].box, viewport, 24)
	if box.Y != viewport.Y || box.X+box.W != frame.frames[0].box.X+frame.frames[0].box.W || box.H != 16 {
		t.Fatalf("tall-section keycap = %+v", box)
	}
	short := ui.Rect{X: 10, Y: 40, W: 60, H: 30}
	if cap := blockDeletionKeycap(short, viewport, 24); cap.Y+8 != short.Y || cap.X+cap.W != 70 {
		t.Fatalf("normal keycap placement = %+v", cap)
	}

	tt.Compose("あ", 1)
	if frame.opacity.Value != 0 || a.doc.Editor.BlockDeletionHint().Key != 0 {
		t.Fatal("composition left the block framed")
	}
	tt.Type("あ")
	tt.Key(0, ui.KeyDelete)
	tt.Key(ui.Ctrl, ui.KeyS)
	if a.doc.Editor.BlockDeletionHint().Key != 0 {
		t.Fatal("Save left the block framed")
	}
}

func TestNavigationDeletesNearestOptionOrGroup(t *testing.T) {
	const source = ": 前\n#choice\n  * [外层一]\n    : 内组之前\n    #choice.loop(count=2)\n      + [内层一]\n        : 内文\n      * [内层二]\n        -> break\n    : 内组之后\n  * [外层二]\n    : 外文\n: 后"
	for _, test := range []struct {
		label, removed string
	}{
		{"删除当前选项", "      + [内层一]\n        : 内文\n"},
		{"删除选项组", "    #choice.loop(count=2)\n      + [内层一]\n        : 内文\n      * [内层二]\n        -> break\n"},
	} {
		t.Run(test.label, func(t *testing.T) {
			a, tt := openTestLab(t, source, 940)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			place(t, a, tt, 6, ktory.BodyField, len("内"))
			before := a.doc.Editor.Cursor
			landing := positionAt(t, a, 3, ktory.BodyField, -1)
			tt.Key(ui.Alt, ui.Key2)
			menu := &a.menu
			heading := slices.IndexFunc(menu.entries, func(item menuItem) bool { return item.label == "选项组" })
			index := slices.IndexFunc(menu.entries, func(item menuItem) bool { return item.label == test.label })
			if heading < 0 || index < heading+3 || index > heading+4 || menu.entries[index].shortcut != "" ||
				menu.entries[index].keepOpen || menu.entries[index].disabled ||
				menu.entries[heading+3].label != "删除当前选项" || menu.entries[heading+4].label != "删除选项组" {
				t.Fatalf("choice deletion entries: %+v", menu.entries)
			}
			tt.ClickAt(menu.box.X+70, menu.box.Y+menuPadding+menu.tops[index]+menuRow/2-float32(menu.viewport.Value))
			requireSource(t, a, strings.Replace(source, test.removed, "", 1))
			if a.doc.Editor.BlockDeletionHint().Key != 0 || menu.open || a.doc.Editor.Cursor != landing {
				t.Fatalf("direct menu deletion landed at %+v, want %+v", a.doc.Editor.Cursor, landing)
			}
			if !a.doc.Editor.Undo() || a.doc.Editor.Cursor != before || a.doc.Editor.Undo() {
				t.Fatal("expected one undo to restore the previous cursor")
			}
			requireSource(t, a, source)
		})
	}
}

func TestCoreParsesLabAfterOptionDeletion(t *testing.T) {
	client := realCoreClient(t)
	editor := sampleCoreEditor(t)
	moveCoreCursor(t, editor, 41, ktory.OptionField)
	before := editor.Cursor
	editor.Handle(ktory.KeyInput{Key: ktory.Backspace})
	editor.ReleaseKey(ktory.Backspace)
	editor.Handle(ktory.KeyInput{Key: ktory.Backspace})
	if editor.Cursor == before || strings.Contains(editor.Text, "请他上来") {
		t.Fatal("first lab option survived deletion")
	}
	moveCoreCursor(t, editor, 44, ktory.BodyField)
	reply := checkedLoopReply(t, client, coreRequestAt(editor))
	choices := 0
	for _, item := range reply.Items {
		if item.Kind == "choice" {
			choices++
			if len(item.Options) != 1 || item.Options[0].Text != "说不用了" || !item.Options[0].Chosen {
				t.Fatalf("remaining choice did not parse: %+v", item)
			}
		}
	}
	if choices != 1 || !strings.Contains(reply.Items[reply.CurrentIndex].Text, "不用了") {
		t.Fatalf("Core did not reach the remaining branch: %+v", reply)
	}
}

func TestCoreReportsMissingSectionAfterDeletion(t *testing.T) {
	client := realCoreClient(t)
	editor := ktory.NewEditor("-> Gone\n: 根部\n=== Gone ===\n  : 节内")
	moveCoreCursor(t, editor, 3, ktory.StopField)
	editor.Handle(ktory.KeyInput{Key: ktory.Backspace})
	editor.ReleaseKey(ktory.Backspace)
	editor.Handle(ktory.KeyInput{Key: ktory.Backspace})
	if editor.Text != "-> Gone\n: 根部\n" {
		t.Fatalf("unexpected source after section deletion: %q", editor.Text)
	}
	moveCoreCursor(t, editor, 2, ktory.BodyField)
	if !client.submit(coreRequestAt(editor)) {
		t.Fatal("Core did not accept the request")
	}
	reply := waitCoreReply(t, client)
	if reply.OK || reply.Error == nil || reply.Error.Line != 1 || !strings.Contains(reply.Error.Message, "Gone") {
		t.Fatalf("expected Core to report the unresolved jump: %+v", reply)
	}
}

func TestPaperFramesOnlyTheSelectedOptionBranch(t *testing.T) {
	const source = "#choice\n  * [第一项]\n    : 内文\n  * [第二项]\n    : 别的"
	a, tt := openTestLab(t, source, 900)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	place(t, a, tt, 1, ktory.OptionField, 0)
	tt.Key(0, ui.KeyBackspace)
	frame := &a.paper.blockDeletion
	first := a.paper.byID[a.doc.Editor.SourceLineID(1)]
	last := a.paper.byID[a.doc.Editor.SourceLineID(2)]
	next := a.paper.byID[a.doc.Editor.SourceLineID(3)]
	if frame.frames[0].first != first || frame.frames[0].last != last || frame.frames[0].box.Y+frame.frames[0].box.H > next.y {
		t.Fatalf("single option frame extended into a sibling: %+v", frame)
	}
	tt.ClickAt(first.body+8, a.paper.viewportTop+first.y-a.paper.scrollY()+8)
	if frame.opacity.Value != 0 || a.doc.Editor.BlockDeletionHint().Key != 0 {
		t.Fatal("clicking the same option left the frame active")
	}
	requireSource(t, a, source)
}

func TestPaperFramesEmptyBeatVisibleRows(t *testing.T) {
	const source = "a: 甲\n    : \n      @ja: 訳\n      @en: '''\ntext\n'''\n      .voice(x)\nc: 丙"
	for _, mode := range []ktory.Mode{ktory.Writing, ktory.Performance} {
		a, tt := openTestLab(t, source, 900)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		a.setMode(mode)
		tt.Frame()
		place(t, a, tt, 1, ktory.BodyField, 0)
		tt.Key(0, ui.KeyDelete)
		requireSource(t, a, source)

		p, e := &a.paper, a.doc.Editor
		lastLine := 1
		if mode == ktory.Performance {
			lastLine = 6
		}
		first := p.byID[e.SourceLineID(1)]
		last := p.byID[e.SourceLineID(lastLine)]
		frame := &p.blockDeletion
		if frame.opacity.Value != 1 || frame.key != ktory.Delete || frame.frames[0].first != first || frame.frames[0].last != last {
			t.Fatalf("mode %d: expected Del frame on visible lines 1..%d, got %+v", mode, lastLine, frame)
		}
		left := first.x
		if mode == ktory.Performance {
			// The translation's unindented raw continuation extends left of the beat.
			left = p.byID[e.SourceLineID(4)].x
		}
		if frame.frames[0].box.X != left-4 || frame.frames[0].box.X+frame.frames[0].box.W != first.right+4 ||
			frame.frames[0].box.Y != first.y-4 || frame.frames[0].box.Y+frame.frames[0].box.H != last.y+last.height-last.trailing+4 {
			t.Fatalf("mode %d: box %+v does not enclose the visible rows", mode, frame.frames[0].box)
		}
		text, width := p.keycapText(frame.key)
		del := p.shape("Del", interfaceFont(10, keycapHeight, 400), 0, ui.Start)
		cap := blockDeletionKeycap(frame.frames[0].box, ui.Rect{H: p.viewportHeight}, width)
		if text.layout != del.layout || cap.X+cap.W != frame.frames[0].box.X+frame.frames[0].box.W || cap.Y+cap.H/2 != frame.frames[0].box.Y {
			t.Fatalf("mode %d: expected Del keycap at top right, got %+v", mode, cap)
		}
		tt.Key(0, ui.KeyDelete)
		requireSource(t, a, "a: 甲\nc: 丙")
	}
}

func TestPaperSelectionDeletionFramesAndVisibleKeycap(t *testing.T) {
	const source = "a: 前\n#choice\n  * [甲]\n    : 分支\n    : 支尾\n    : 保留\n  * [乙]\n    : 留下"
	a, tt := openTestLab(t, source, 900)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	place(t, a, tt, 0, ktory.BodyField, 0)
	e, p := a.doc.Editor, &a.paper
	e.SetCursor(positionAt(t, a, 4, ktory.BodyField, len("支")), true)
	tt.Frame()
	tt.Key(0, ui.KeyDelete)
	requireSource(t, a, source)
	if !slices.Equal(e.BlockDeletionHint().Ranges, []ktory.LineRange{{StartLine: 0, EndLine: 1}, {StartLine: 3, EndLine: 5}}) {
		t.Fatalf("unexpected source ranges %+v", e.BlockDeletionHint())
	}
	state := &p.blockDeletion
	if len(state.frames) != 2 || len(p.selection) == 0 || state.key != ktory.Delete {
		t.Fatalf("expected selection, two frames, and Del; got %+v", state)
	}
	for index, lines := range [][2]int{{0, 0}, {3, 4}} {
		f := state.frames[index]
		if f.first != p.byID[e.SourceLineID(lines[0])] || f.last != p.byID[e.SourceLineID(lines[1])] {
			t.Fatalf("frame %d covers the wrong rows", index)
		}
	}
	first, second := state.frames[0].box, state.frames[1].box
	for _, tc := range []struct {
		scroll float32
		boxes  []ui.Rect
	}{{0, []ui.Rect{first, second}}, {first.Y + first.H, []ui.Rect{second}}, {second.Y + second.H, nil}} {
		viewport := ui.Rect{W: 900, H: p.viewportHeight}
		for _, keycap := range []bool{false, true} {
			want := tc.boxes
			if keycap && len(want) > 0 {
				want = want[:1]
			}
			var got []ui.Rect
			for r := range state.visibleBoxes(viewport, -tc.scroll, keycap) {
				got = append(got, offsetRect(r, 0, tc.scroll))
			}
			if !slices.Equal(want, got) {
				t.Fatalf("scroll %v, keycap %t: got %v, want %v", tc.scroll, keycap, got, want)
			}
		}
	}
}

func TestCoreParsesAfterWholeGroupSelectionDeletion(t *testing.T) {
	client := realCoreClient(t)
	editor := ktory.NewEditor(": 前\n#choice.loop\n  + [走]\n    : 分支\n    -> break\n: 后")
	moveCoreCursor(t, editor, 1, ktory.BodyField)
	p := editor.Cursor
	p.Offset = len("前")
	editor.SetCursor(p, false)
	editor.SetCursor(ktory.Position{Block: editor.SourceLineID(5), Field: ktory.BodyField}, true)
	editor.Handle(ktory.KeyInput{Key: ktory.Delete})
	editor.ReleaseKey(ktory.Delete)
	editor.Handle(ktory.KeyInput{Key: ktory.Delete})
	if editor.Text != ": 前\n: 后" {
		t.Fatalf("residual choice source: %q", editor.Text)
	}
	moveCoreCursor(t, editor, 2, ktory.BodyField)
	reply := checkedLoopReply(t, client, coreRequestAt(editor))
	if len(reply.Items) != 2 || reply.Items[0].Text != "前" || reply.Items[reply.CurrentIndex].Text != "后" {
		t.Fatalf("Core did not read the surviving beats: %+v", reply)
	}
}
