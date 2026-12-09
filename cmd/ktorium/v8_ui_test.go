package main

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

func TestV8SlashKeyOpensChoiceFieldOnPaper(t *testing.T) {
	for _, text := range []string{"/", "／"} {
		t.Run(text, func(t *testing.T) {
			a, tt := openTestLab(t, ": 前一拍", 940)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			place(t, a, tt, 0, ktory.BodyField, -1)
			tt.Key(0, ui.KeyEnter)
			tt.Key(ui.Shift, ui.KeyTab)
			tt.KeyDown(ui.KeySlash)
			tt.Type(text)
			tt.KeyUp(ui.KeySlash)
			popup := a.paper.popup
			if !popup.open || !popup.flow || len(popup.items) != 5 {
				t.Fatalf("slash key produced no insertion popup: %+v", popup)
			}
			x, y := popup.box.X+18, popup.box.Y+12
			if index, ok := a.paper.candidateAt(x, y); !ok || index != 0 {
				t.Fatal("first insertion item is not clickable")
			}
			tt.ClickAt(x, a.paper.viewportTop+y)
			e := a.doc.Editor
			row := a.paper.byID[e.Cursor.Block]
			if row == nil || !row.choiceInput || len(row.texts) != 2 || row.texts[1].value != "选项内容…" ||
				row.texts[0].font.Size != 19 || !row.texts[0].font.Italic || len(a.paper.choices) != 1 ||
				a.client.InputScope() != ui.InputScopeDefault {
				t.Fatalf("choice field did not use §4 geometry and normal input scope: %+v", row)
			}
			if a.doc.Dirty() {
				t.Fatal("opening the choice field changed the file")
			}
			tt.Type("请他上来")
			tt.Key(0, ui.KeyEnter)
			requireSource(t, a, ": 前一拍\n#choice\n  * [请他上来]")
			branch, ok := e.CursorBlock()
			if !ok || !branch.Draft || e.Cursor.Field != ktory.SpeakerField || branch.Line.Indent != 4 {
				t.Fatalf("first option left no branch draft: %+v / %v", branch, e.Cursor)
			}
		})
	}
}

func TestV8InsertionMenuMatchesSlashAtBranchEnd(t *testing.T) {
	const source = "#choice\n  * [第一项]\n    : 分支"
	a, tt := openTestLab(t, source, 940)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	place(t, a, tt, 2, ktory.BodyField, -1)
	tt.Key(0, ui.KeyEnter)
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Type("/")
	rows, _ := a.doc.Editor.FlowCandidates()
	if len(rows) != 7 || rows[0].Label != "添加新选项" || rows[0].Hint != "*" || rows[2].Label != "新建选项组" || rows[2].Hint != "" {
		t.Fatalf("branch-end list = %v", rows)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Alt, ui.Key2)
	first := 0
	for first < len(a.menu.entries) && a.menu.entries[first].label != "插入" {
		first++
	}
	if first+len(rows) >= len(a.menu.entries) {
		t.Fatalf("Edit menu has no matching insert group: %v", a.menu.entries)
	}
	for i, row := range rows {
		item := a.menu.entries[first+i+1]
		if item.label != row.Label || item.detail != row.Hint {
			t.Fatalf("menu row %d = %q %q, want %q %q", i, item.label, item.detail, row.Label, row.Hint)
		}
	}
	index := first + 1
	tt.ClickAt(a.menu.box.X+70, a.menu.box.Y+menuPadding+a.menu.tops[index]+menuRow/2-float32(a.menu.viewport.Value))
	tt.Type("第二项")
	tt.Key(0, ui.KeyEnter)
	requireSource(t, a, source+"\n  * [第二项]")
}

func TestV8ChoiceFieldFinishesOnOutsideClickAndFileActions(t *testing.T) {
	const source = ": 前一拍"
	for _, test := range []struct {
		name, label string
		wantCommit  bool
		act         func(*lab, *ui.Tester)
	}{
		{"empty click", "", false, clickPreviousBeat},
		{"nonempty click", "选择", true, clickPreviousBeat},
		{"empty save", "", false, func(_ *lab, tt *ui.Tester) { tt.Key(ui.Ctrl, ui.KeyS) }},
		{"nonempty save", "选择", true, func(_ *lab, tt *ui.Tester) { tt.Key(ui.Ctrl, ui.KeyS) }},
		{"close", "选择", true, func(a *lab, _ *ui.Tester) { a.requestFileClose() }},
		{"switch", "选择", true, func(_ *lab, tt *ui.Tester) { tt.Key(ui.Ctrl, ui.Key2) }},
		{"escape", "选择", false, func(_ *lab, tt *ui.Tester) { tt.Key(0, ui.KeyEscape) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, tt := openTestLab(t, source, 940)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			place(t, a, tt, 0, ktory.BodyField, -1)
			tt.Key(0, ui.KeyEnter)
			tt.Key(ui.Shift, ui.KeyTab)
			tt.Type("＊")
			if test.label != "" {
				tt.Type(test.label)
			}
			test.act(a, tt)
			if test.name == "close" && a.files.confirm == nil {
				t.Fatal("closing should ask to save the committed choice")
			}
			want := source
			if test.wantCommit {
				want += "\n#choice\n  * [" + test.label + "]"
			}
			requireSource(t, a, want)
			if test.name == "nonempty save" || test.name == "empty save" {
				got, err := os.ReadFile(a.doc.Path)
				if err != nil || string(got) != want || a.doc.Dirty() {
					t.Fatalf("save wrote %q, dirty %v, error %v", got, a.doc.Dirty(), err)
				}
			}
			if test.wantCommit {
				for _, block := range a.doc.Editor.Blocks {
					if block.Draft {
						t.Fatalf("committing on departure left a branch draft: %+v", block)
					}
				}
			}
			if a.doc.Editor.Undo() != test.wantCommit || a.doc.Editor.Text != source || a.doc.Editor.Undo() {
				t.Fatal("choice departure produced an incorrect undo entry")
			}
		})
	}
}

func TestV8EmptyChoiceShakesInPlace(t *testing.T) {
	a, tt := openTestLab(t, ": 前一拍", 940)
	place(t, a, tt, 0, ktory.BodyField, -1)
	tt.Key(0, ui.KeyEnter)
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Type("*")
	id := a.doc.Editor.Cursor.Block
	tt.Key(0, ui.KeyEnter)
	tt.Advance(22 * time.Millisecond)
	if row := a.paper.byID[id]; row == nil || !row.choiceInput || row.shake == 0 {
		t.Fatalf("empty choice did not shake: %+v", row)
	}
	if a.doc.Editor.Cursor.Block != id || a.doc.Dirty() {
		t.Fatal("empty confirmation moved the cursor or changed the file")
	}
}

func clickPreviousBeat(a *lab, tt *ui.Tester) {
	e := a.doc.Editor
	box, _ := a.paper.caret(ktory.Position{Block: e.SourceLineID(0), Field: ktory.BodyField})
	tt.ClickAt(box.X, a.paper.viewportTop+box.Y+box.H/2)
}

func TestV8TransferNameReceivesNativeTextAndShowsUnselectedList(t *testing.T) {
	const source = "-> Old\n=== One ===\n  : 第一拍\n=== Two ===\n  : 第二拍"
	a, tt := openTestLab(t, source, 940)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	place(t, a, tt, 0, ktory.StopField, 0)
	if a.client.InputScope() != ui.InputScopeDefault {
		t.Fatal("transfer stop did not allow normal input methods")
	}
	tt.Key(0, ui.KeyF2)
	if a.doc.Editor.Copy() != "Old" || len(a.paper.popup.items) != 4 {
		t.Fatalf("F2 did not select the old name and list all targets: %+v", a.paper.popup)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Type("Tw")
	if !a.paper.popup.open || len(a.paper.popup.items) != 1 {
		t.Fatalf("committed native text did not open the filtered name popup: %+v", a.paper.popup)
	}
	tt.Key(0, ui.KeyEnter)
	requireSource(t, a, "-> Two"+source[len("-> Old"):])
	place(t, a, tt, 0, ktory.StopField, 0)
	tt.Key(0, ui.KeyBackspace)
	if !a.paper.popup.open || a.paper.popup.selected || len(a.paper.popup.items) != 4 {
		t.Fatalf("clear should show all targets without a highlight: %+v", a.paper.popup)
	}
	tt.Key(0, ui.KeyDown)
	if !a.paper.popup.selected {
		t.Fatal("arrow key did not select a target")
	}
	tt.Key(0, ui.KeyEnter)
	requireSource(t, a, "-> One"+source[len("-> Old"):])
	place(t, a, tt, 0, ktory.StopField, 0)
	tt.Key(0, ui.KeyDelete)
	tt.Advance(100 * time.Millisecond)
	tt.Key(0, ui.KeyEnter)
	requireSource(t, a, source[len("-> Old\n"):])
}
