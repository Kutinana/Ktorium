package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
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
	if frame.opacity.Value != 1 || frame.key != ktory.Backspace || frame.box != want {
		t.Fatalf("group frame = %+v, want %+v and the Backspace keycap", frame, want)
	}
	requireSource(t, a, source)

	tt.Key(0, ui.KeyEscape)
	if frame.opacity.Value <= 0 || frame.opacity.Target != 0 {
		t.Fatal("cancelling should start a fade")
	}
	tt.Advance(200 * time.Millisecond)
	if frame.opacity.Value != 0 {
		t.Fatal("the frame did not fade out")
	}
	requireSource(t, a, source)

	tt.Key(0, ui.KeyBackspace)
	tt.Advance(200 * time.Millisecond)
	height := frame.box.H
	tt.Key(0, ui.KeyBackspace)
	requireSource(t, a, ": 外面")
	tt.Advance(45 * time.Millisecond)
	if !frame.collapsing || !frame.first.exiting || frame.box.H >= height || frame.box.H <= 8 {
		t.Fatalf("the frame should collapse with the departing group: %+v", frame)
	}
	tt.Advance(400 * time.Millisecond)
	if frame.opacity.Value != 0 || frame.collapsing {
		t.Fatal("frame survived the collapse")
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
	if frame.key != ktory.Delete || frame.opacity.Value != 1 || frame.box.H <= a.paper.viewportHeight {
		t.Fatalf("section frame should span the tall section: %+v", frame)
	}
	viewport := ui.Rect{Y: 3, W: 800, H: a.paper.viewportHeight}
	box := blockDeletionKeycap(frame.box, viewport, 24)
	if box.Y != viewport.Y || box.X+box.W != frame.box.X+frame.box.W || box.H != 16 {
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
		{"删除这个选项", "      + [内层一]\n        : 内文\n"},
		{"删除整个选项组", "    #choice.loop(count=2)\n      + [内层一]\n        : 内文\n      * [内层二]\n        -> break\n"},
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
				menu.entries[heading+3].label != "删除这个选项" || menu.entries[heading+4].label != "删除整个选项组" {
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
	if frame.first != first || frame.last != last || frame.box.Y+frame.box.H > next.y {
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
		if frame.opacity.Value != 1 || frame.key != ktory.Delete || frame.first != first || frame.last != last {
			t.Fatalf("mode %d: expected Del frame on visible lines 1..%d, got %+v", mode, lastLine, frame)
		}
		left := first.x
		if mode == ktory.Performance {
			// The translation's unindented raw continuation extends left of the beat.
			left = p.byID[e.SourceLineID(4)].x
		}
		if frame.box.X != left-4 || frame.box.X+frame.box.W != first.right+4 ||
			frame.box.Y != first.y-4 || frame.box.Y+frame.box.H != last.y+last.height-last.trailing+4 {
			t.Fatalf("mode %d: box %+v does not enclose the visible rows", mode, frame.box)
		}
		text, width := p.keycapText(frame.key)
		del := p.shape("Del", interfaceFont(10, keycapHeight, 400), 0, ui.Start)
		cap := blockDeletionKeycap(frame.box, ui.Rect{H: p.viewportHeight}, width)
		if text.layout != del.layout || cap.X+cap.W != frame.box.X+frame.box.W || cap.Y+cap.H/2 != frame.box.Y {
			t.Fatalf("mode %d: expected Del keycap at top right, got %+v", mode, cap)
		}
		tt.Key(0, ui.KeyDelete)
		requireSource(t, a, "a: 甲\nc: 丙")
	}
}
