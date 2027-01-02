package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/stage"
	"ktorium/internal/stagingux"
)

func TestStagingPanelInsertsBackgroundAndKeepsExistingChip(t *testing.T) {
	for _, tail := range []string{"", " .pauseBgm()"} {
		t.Run(tail, func(t *testing.T) {
			a, tt := openTestLab(t, ": Hello"+tail, 1050)
			root := filepath.Dir(a.doc.Path)
			writeOverviewFile(t, root, tagCatalogName, `{"tags":{"scene":{},"cue":{}}}`)
			if err := os.Mkdir(filepath.Join(root, "backgrounds"), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "backgrounds", "fog.png"), stageFixture(t, "sea.png"), 0600); err != nil {
				t.Fatal(err)
			}
			a.setMode(ktory.Performance)
			place(t, a, tt, 0, ktory.BodyField, -1)
			tt.Type(" ")
			tt.Type(".")
			if a.staging.Phase != stagingux.ChooseTag || len(a.staging.rows) != len((stage.Catalog{}).Tags())+2 || a.staging.hit.W <= 0 {
				t.Fatalf("tag panel phase=%v choices=%d hit=%v, source=%q, cursor=%+v", a.staging.Phase, len(a.staging.rows), a.staging.hit, a.doc.Editor.Text, a.doc.Editor.Cursor)
			}
			if tail != "" && a.paper.byID[a.doc.Editor.Cursor.Block].raw {
				t.Fatal("body trigger expanded existing chip")
			}
			tt.Type("bg")
			tt.Key(0, ui.KeyTab)
			if a.staging.Phase != stagingux.ChooseArgument || a.doc.Editor.Cursor.Field != ktory.TagField || !a.paper.byID[a.doc.Editor.Cursor.Block].raw {
				t.Fatalf("argument panel=%v cursor=%+v source=%q", a.staging.Phase, a.doc.Editor.Cursor, a.doc.Editor.Text)
			}
			for deadline := time.Now().Add(time.Second); !slices.ContainsFunc(a.staging.rows, func(row stagingRow) bool { return row.value == "fog" }) && time.Now().Before(deadline); {
				time.Sleep(time.Millisecond)
				tt.Advance(35 * time.Millisecond)
			}
			if len(a.staging.rows) < 2 || a.staging.rows[0].value != "fog" {
				t.Fatalf("asset rows: %+v", a.staging.rows)
			}
			tt.Key(0, ui.KeyEnter)
			requireSource(t, a, ": Hello .bg(fog)"+tail)
			if a.staging.Phase != stagingux.Closed || a.doc.Editor.Cursor.Field != ktory.BodyField || a.paper.byID[a.doc.Editor.Cursor.Block].raw {
				t.Fatal("completion did not collapse to chips")
			}
			if tail == "" {
				client := realCoreClient(t)
				client.submit(coreRequest{TargetLine: 1, Text: a.doc.Editor.Text})
				reply := waitCoreReply(t, client)
				if target := reduceStage(&reply, reply.CurrentIndex); !reply.OK || target.Background != "fog" {
					t.Fatalf("Core did not activate completed background: %+v (error %v)", target, reply.Error)
				}
			}
			if !a.doc.Editor.Undo() || !strings.Contains(a.doc.Editor.Text, ".bg()") {
				t.Fatal("asset completion was not a single undo")
			}
		})
	}
}

func TestStagingPanelScroll(t *testing.T) {
	a, tt := openTestLab(t, "#", 1050)
	a.setMode(ktory.Performance)
	place(t, a, tt, 0, ktory.RawField, -1)
	tt.Type(".")
	p := &a.staging
	if p.Phase != stagingux.ChooseTag || p.hit.W == 0 {
		t.Fatal("missing tag panel")
	}
	x, y := a.projectSidebarWidth()+p.hit.X+20, a.paper.viewportTop+p.hit.Y+20
	check := func(want int) {
		t.Helper()
		if p.Selected != want || want < p.firstRow || want >= p.firstRow+p.count {
			t.Fatalf("selected %d, visible [%d,%d), want %d visible", p.Selected, p.firstRow, p.firstRow+p.count, want)
		}
	}
	for range 9 {
		tt.Scroll(x, y, 0, 3)
	}
	check(0)
	tt.Scroll(x, y, 0, 1)
	check(1)
	if !a.input(ui.InputEvent{Kind: ui.InputScroll, X: p.hit.X + 20, Y: p.hit.Y + 20, DY: 90, Precise: true, Momentum: true}) {
		t.Fatal("momentum leaked through the panel")
	}
	check(1)
	tt.Wheel(x, y, 0, -40)
	tt.Wheel(x, y, 0, -40)
	check(0)
	tt.Key(0, ui.KeyUp)
	check(len(p.rows) - 1)
	tt.Wheel(x, y, 0, 99)
	check(len(p.rows) - 1)
	tt.Key(0, ui.KeyDown)
	check(0)
	tt.Wheel(x, y, 0, 99)
	check(1)
	tt.Key(0, ui.KeyEnter)
	requireSource(t, a, "#.bgClear()")
}

func TestStagingPanelEntryAndGuards(t *testing.T) {
	type sample struct {
		name, source string
		mode         ktory.Mode
		field        ktory.Field
		offset       int
		shortcut     bool
		open         bool
	}
	cases := []sample{
		{"hash", "#", ktory.Performance, ktory.RawField, -1, false, true},
		{"attachment-start", ": line\n  .bg(a)", ktory.Performance, ktory.RawField, 2, false, true},
		{"speaker-attachment-start", "@speaker phos: zh=磷光\n  .portrait(phos, right)", ktory.Performance, ktory.RawField, 2, false, true},
		{"after-tag", ": line .bg(a)", ktory.Performance, ktory.TagField, -1, false, true},
		{"tag-separator", ": line .bg(a)", ktory.Performance, ktory.TagField, 1, false, true},
		{"shortcut", ": line ", ktory.Performance, ktory.BodyField, -1, true, true},
		{"parameter-decimal", ": text .shake( )", ktory.Performance, ktory.TagField, len(" .shake( "), false, false},
		{"sentence", ": Hello", ktory.Performance, ktory.BodyField, -1, false, false},
		{"decimal", ": 0", ktory.Performance, ktory.BodyField, -1, false, false},
		{"body-middle", ": a b", ktory.Performance, ktory.BodyField, 2, false, false},
		{"comment", ": text // ", ktory.Performance, ktory.BodyField, -1, false, false},
		{"quote", ": \"a ", ktory.Performance, ktory.BodyField, -1, false, false},
		{"fence", ": '''a ", ktory.Performance, ktory.BodyField, -1, false, false},
		{"writing", ": line ", ktory.Writing, ktory.BodyField, -1, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := openTestLab(t, tc.source, 1050)
			a.setMode(tc.mode)
			line := strings.Count(tc.source, "\n")
			place(t, a, tt, line, tc.field, tc.offset)
			if tc.shortcut {
				tt.Key(ui.Ctrl, ui.KeyPeriod)
			} else {
				tt.Type(".")
			}
			if (a.staging.Phase != stagingux.Closed) != tc.open {
				t.Fatalf("panel phase=%v cursor=%+v source=%q", a.staging.Phase, a.doc.Editor.Cursor, a.doc.Editor.Text)
			}
			if tc.open {
				if tc.field == ktory.RawField {
					checkStagingSourceFont(t, a)
				}
				before := a.doc.Editor.Text
				tt.Key(0, ui.KeyEscape)
				requireSource(t, a, before)
			}
		})
	}
}

func TestStagingExistingArgumentAndProjectOverride(t *testing.T) {
	a, tt := openTestLab(t, ": text .bg(fog, lighting=false)", 1050)
	writeOverviewFile(t, filepath.Dir(a.doc.Path), tagCatalogName, `{"tags":{"bg":{"params":[{"name":"id","type":"string","positional":true},{"name":"lighting","type":"boolean"}]}}}`)
	a.setMode(ktory.Performance)
	place(t, a, tt, 0, ktory.TagField, len(" .bg(fog, lighting=")-1)
	tt.Key(0, ui.KeyRight)
	if a.staging.Phase != stagingux.ChooseArgument || len(a.staging.rows) != 2 || a.staging.rows[0].value != "true" {
		t.Fatalf("phase=%v arg=%+v rows=%+v", a.staging.Phase, a.staging.arg, a.staging.rows)
	}
	tt.Key(0, ui.KeyEnter)
	requireSource(t, a, ": text .bg(fog, lighting=true)")
}

func TestStagingChainsAfterCompleteBareTag(t *testing.T) {
	for _, tc := range []struct {
		source string
		field  ktory.Field
	}{
		{": line .next", ktory.TagField},
		{": line .wait", ktory.TagField},
		{": line .projectCue", ktory.TagField},
		{"#.wait", ktory.RawField},
	} {
		t.Run(tc.source, func(t *testing.T) {
			a, tt := openTestLab(t, tc.source, 1050)
			writeOverviewFile(t, filepath.Dir(a.doc.Path), tagCatalogName, `{"tags":{"projectCue":{"params":[{"name":"delay","type":"number"}]}}}`)
			a.setMode(ktory.Performance)
			tt.Frame()
			place(t, a, tt, 0, tc.field, -1)
			tt.Type(".")
			requireSource(t, a, tc.source+".")
			if a.staging.Phase != stagingux.ChooseTag || a.doc.Editor.Cursor.Field != tc.field {
				t.Fatalf("after typing dot: phase %v, cursor %+v", a.staging.Phase, a.doc.Editor.Cursor)
			}
			tt.Type("bg")
			tt.Key(0, ui.KeyTab)
			requireSource(t, a, tc.source+".bg()")
			if a.staging.Phase != stagingux.ChooseArgument || a.staging.arg.Tag != "bg" || a.staging.param.Name != "id" {
				t.Fatalf("following tag argument: phase %v, arg %+v", a.staging.Phase, a.staging.arg)
			}
		})
	}
}

func TestStagingRetainsIncompleteTagAfterEscape(t *testing.T) {
	a, tt := openTestLab(t, ": line .next", 1050)
	a.setMode(ktory.Performance)
	place(t, a, tt, 0, ktory.TagField, -1)
	tt.Type(".")
	tt.Key(0, ui.KeyEscape)
	requireSource(t, a, ": line .next.")
	if a.staging.Phase != stagingux.Closed || a.doc.Editor.Cursor.Field != ktory.TagField {
		t.Fatalf("Escape changed tag editing: phase %v, cursor %+v", a.staging.Phase, a.doc.Editor.Cursor)
	}
}

func TestStagingChainsWhileChoosingTag(t *testing.T) {
	a, tt := openTestLab(t, ": line", 1050)
	a.setMode(ktory.Performance)
	place(t, a, tt, 0, ktory.BodyField, -1)
	tt.Type(" ")
	tt.Type(".")
	tt.Type("next")
	tt.Type(".")
	requireSource(t, a, ": line .next.")
	if a.staging.Phase != stagingux.ChooseTag || a.doc.Editor.Cursor.Field != ktory.TagField ||
		a.doc.Editor.Text[a.staging.Start:a.staging.End] != "." {
		t.Fatalf("second dot did not start another selection: %+v, cursor %+v", a.staging.State, a.doc.Editor.Cursor)
	}
}

func TestStagingDraftAndIME(t *testing.T) {
	a, tt := openTestLab(t, "hero: Hello", 1050)
	a.setMode(ktory.Performance)
	place(t, a, tt, 0, ktory.BodyField, -1)
	tt.Key(0, ui.KeyEnter)
	tt.Type(".")
	if a.staging.Phase != stagingux.ChooseTag || a.doc.Editor.Cursor.Field != ktory.RawField {
		t.Fatalf("draft trigger %+v %+v", a.staging.State, a.doc.Editor.Cursor)
	}
	checkStagingSourceFont(t, a)
	tt.Key(0, ui.KeyEscape)
	place(t, a, tt, 0, ktory.BodyField, -1)
	tt.Type(" ")
	a.client.SetMarkedText(nil, ".", ui.TextInputRange{Start: 1, End: 1})
	a.client.ReplaceText(nil, ".")
	if a.staging.Phase != stagingux.Closed {
		t.Fatal("composition triggered panel")
	}
}

func checkStagingSourceFont(t *testing.T, a *lab) {
	t.Helper()
	row := a.paper.byID[a.doc.Editor.Cursor.Block]
	text := autospaceField(t, row, ktory.RawField)
	if text.font.Family != "monospace" || text.font.Size != a.paper.s(14) || text.color != a.paper.palette.muted {
		t.Fatalf("expanded tag source style = %v, %v", text.font, text.color)
	}
}

func TestStagingEditsOnlyInnerArgument(t *testing.T) {
	const source = `#.portraitEnter(saki, animation=slide(fr, seconds=1), side=left).wait(1)`
	a, tt := openTestLab(t, source, 1050)
	a.setMode(ktory.Performance)
	place(t, a, tt, 0, ktory.RawField, strings.Index(source, "fr,")+1)
	tt.Key(0, ui.KeyRight)
	if a.staging.Phase != stagingux.ChooseArgument || len(a.staging.rows) != 1 || a.staging.rows[0].value != "from=" {
		t.Fatalf("key completion = %+v (%+v)", a.staging.rows, a.staging.arg)
	}
	tt.Key(0, ui.KeyTab)
	requireSource(t, a, strings.Replace(source, "fr,", "from=,", 1))
	if a.staging.Phase != stagingux.ChooseArgument || len(a.staging.rows) != 4 || a.staging.rows[0].value != "left" {
		t.Fatalf("direction completion = %+v (%+v)", a.staging.rows, a.staging.arg)
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	requireSource(t, a, strings.Replace(source, "fr,", "from=right,", 1))
	if !a.doc.Editor.Undo() {
		t.Fatal("expected undo for value completion")
	}
	requireSource(t, a, strings.Replace(source, "fr,", "from=,", 1))
}

func TestStagingOffersSpeakerIDs(t *testing.T) {
	for _, prefix := range []string{"#.portraitExit(", "#.expression(smile,", "#.portraitMotion(nod,speaker="} {
		t.Run(prefix, func(t *testing.T) {
			source := "@speaker saki: zh=祥子\n@speaker yuki: zh=雪穗\n" + prefix + ")"
			a, tt := openTestLab(t, source, 1050)
			a.setMode(ktory.Performance)
			place(t, a, tt, 2, ktory.RawField, len(prefix)-1)
			tt.Key(0, ui.KeyRight)
			if a.staging.Phase != stagingux.ChooseArgument || len(a.staging.rows) != 2 || a.staging.rows[1].value != "yuki" {
				t.Fatalf("speakers = %+v", a.staging.rows)
			}
			tt.Key(0, ui.KeyDown)
			tt.Key(0, ui.KeyEnter)
			requireSource(t, a, strings.TrimSuffix(source, ")")+"yuki)")
		})
	}
}
