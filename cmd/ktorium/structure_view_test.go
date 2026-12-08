package main

import (
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/preview"
)

const structureViewExample = ": Opening summary\n-> Atrium\n=== Atrium ===\n  : Atrium summary\n  #choice\n    * [Find the gate] -> Gate\n=== Gate ===\n  : Final summary"

func TestStructureViewSelectsCaretAndReturnsToPreviousView(t *testing.T) {
	a, tt := openTestLab(t, structureViewExample, 940)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.Key4)
	e := a.doc.Editor
	place(t, a, tt, 3, ktory.RawField, 5)
	entry := e.Cursor
	tt.Key(ui.Ctrl, ui.Key5)
	s := &a.structure
	if a.viewMode() != structureMode || e.Mode != ktory.ScriptMode || !s.positioned {
		t.Fatalf("structure mode = %v, editor mode = %v, centered = %v", a.viewMode(), e.Mode, s.positioned)
	}
	node := s.graph.nodeAtLine(2)
	box := s.card(node)
	if bounds := s.graphBounds(); bounds.W <= s.canvas.W && bounds.H <= s.canvas.H {
		view := s.rect(bounds)
		if s.zoom.Value != 1 || view.X+view.W/2 != s.canvas.X+s.canvas.W/2 ||
			view.Y+view.H/2 != s.canvas.Y+s.canvas.H/2 {
			t.Fatalf("first opening did not fit the graph at 100%%: %+v", view)
		}
	} else if box.X+box.W/2 != s.canvas.X+s.canvas.W/2 || box.Y != s.canvas.Y+48 {
		t.Fatalf("first opening did not place the cursor section near the top: %+v", box)
	}
	tt.ClickAt(box.X+20, toolbarHeight+box.Y+12)
	if a.viewMode() != structureMode || s.selected != node || e.Cursor.Block != e.SourceLineID(2) ||
		s.poses[node].border.Value != 1 {
		t.Fatalf("node selection = %d, editor caret = %+v, view = %v", s.selected, e.Cursor, a.viewMode())
	}
	if req := coreRequestAt(e); req.TargetLine != 3 || req.EntryBlock == nil || *req.EntryBlock != "Atrium" {
		t.Fatalf("preview request after selecting section: %+v", req)
	}
	tt.Key(0, ui.KeyEscape)
	if s.selected >= 0 {
		t.Fatal("Escape did not clear selection")
	}
	tt.Key(ui.Ctrl, ui.Key4)
	if e.Cursor != entry || a.viewMode() != ktory.ScriptMode {
		t.Fatalf("ordinary switch did not restore original caret: %+v", e.Cursor)
	}
	tt.Key(ui.Ctrl, ui.Key5)
	if s.card(node) != box {
		t.Fatalf("switch reset structure viewport: %+v instead of %+v", s.card(node), box)
	}
	rowY := toolbarHeight + box.Y + s.poses[node].optionTops[0] + 10
	tt.ClickAt(box.X+36, rowY)
	if a.viewMode() != structureMode || e.Cursor.Block != e.SourceLineID(5) || s.option != 0 {
		t.Fatalf("option selection = %d, caret = %+v", s.option, e.Cursor)
	}
	if req := coreRequestAt(e); req.TargetLine != 5 || len(req.ChoicePath) != 0 {
		t.Fatalf("preview request after selecting option: %+v", req)
	}
	tt.ClickAt(box.X+36, rowY)
	if a.viewMode() != ktory.ScriptMode || e.Cursor.Block != e.SourceLineID(5) ||
		a.paper.problemLine != e.SourceLineID(5) || a.paper.problemAlpha.Value != 1 {
		t.Fatalf("double click did not reveal the option in the previous view: mode=%v caret=%+v", a.viewMode(), e.Cursor)
	}
	tt.Key(ui.Ctrl, ui.Key5)
	tt.ClickAt(box.X+20, toolbarHeight+box.Y+12)
	tt.Key(0, ui.KeyEnter)
	if a.viewMode() != ktory.ScriptMode || e.Cursor.Block != e.SourceLineID(2) {
		t.Fatalf("Enter did not return to heading: mode=%v caret=%+v", a.viewMode(), e.Cursor)
	}
}

func TestStructureViewRefreshesAndOpensExternalSection(t *testing.T) {
	root := t.TempDir()
	const chapter = "chapters/later.ktr"
	writeOverviewFile(t, root, "opening.ktr", ": Opening\n-> Finale")
	a, tt := openTestLab(t, "", 940)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.requestProjectPath(root)
	a.project.sidebar = false
	tt.Frame()
	tt.Key(ui.Ctrl, ui.Key5)
	s := &a.structure
	if len(s.graph.Nodes) != 2 || !s.graph.Nodes[1].Missing {
		t.Fatalf("target should be missing before the sibling is added: %+v", s.graph.Nodes)
	}
	e := a.doc.Editor
	writeOverviewFile(t, root, filepath.FromSlash(chapter), "// Chapter\n=== Finale ===\n  : Ending")
	file, err := a.project.workspace.Script(chapter)
	if err != nil {
		t.Fatal(err)
	}
	a.refreshProjectFiles(true)
	tt.Frame()
	if a.doc.Editor != e || s.graph.Nodes[1].External.Path != file.Path || s.graph.Nodes[1].Missing || !tt.HasText(chapter) {
		t.Fatalf("same source did not acquire an external target: %+v, visible text = %v", s.graph.Nodes, tt.Texts())
	}
	box := s.card(1)
	cursor := e.Cursor
	tt.ClickAt(box.X+20, toolbarHeight+box.Y+12)
	if s.selected != 1 || a.doc.Editor != e || e.Cursor != cursor {
		t.Fatal("selecting an external card moved the local caret")
	}
	tt.Key(0, ui.KeyEnter)
	if a.doc.Path != file.Path || fileCursorLine(a.doc.Editor) != 2 {
		t.Fatalf("did not open the sibling at its target section: %q:%d", a.doc.Path, fileCursorLine(a.doc.Editor))
	}
}

func TestStructureViewFindZoomAndReadOnly(t *testing.T) {
	a, tt := openTestLab(t, structureViewExample, 940)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	place(t, a, tt, 3, ktory.BodyField, 2)
	tt.Key(ui.Ctrl, ui.Key5)
	s := &a.structure
	if !tt.HasText("Atrium summary") || !tt.HasText("Find the gate") {
		t.Fatalf("expanded card did not show details: %v", tt.Texts())
	}
	tt.Key(ui.Ctrl, ui.KeyF)
	tt.Type("gate")
	if len(a.search.matches) != 2 || a.search.matches[0].node != s.graph.nodeAtLine(2) ||
		a.search.matches[1].node != s.graph.nodeAtLine(6) {
		t.Fatalf("search matched wrong cards: %+v", a.search.matches)
	}
	tt.Key(0, ui.KeyEnter)
	if box := s.card(s.graph.nodeAtLine(6)); math.Abs(float64(box.X+box.W/2-(s.canvas.X+s.canvas.W/2))) > .5 ||
		math.Abs(float64(box.Y+box.H/2-(s.canvas.Y+s.canvas.H/2))) > .5 {
		t.Fatalf("Enter did not center next match: %+v", box)
	}
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("Final summary")
	if len(a.search.matches) != 0 {
		t.Fatalf("search unexpectedly included summaries: %+v", a.search.matches)
	}
	tt.Key(0, ui.KeyEscape)
	tt.SetClipboard(": Changed")
	tt.Key(ui.Ctrl, ui.KeyV)
	tt.Type("changed")
	tt.Key(ui.Ctrl, ui.KeyZ)
	requireSource(t, a, structureViewExample)
	if err := tt.Click(messages().StructureLocate()); err != nil {
		t.Fatal(err)
	}
	center := ui.Point{X: s.size.X / 2, Y: s.size.Y / 2}
	worldX := (float64(center.X) - s.x.Value) / s.zoom.Value
	worldY := (float64(center.Y) - s.y.Value) / s.zoom.Value
	tt.HoldModifiers(ui.Ctrl)
	tt.Scroll(center.X, toolbarHeight+center.Y, 0, 2500)
	if s.zoom.Value != .25 || s.detailed() {
		t.Fatalf("zoomed out scale = %v, details = %v", s.zoom.Value, s.detailed())
	}
	if tt.HasText("Atrium summary") || tt.HasText("Find the gate") || !tt.HasText("Atrium") {
		t.Fatalf("compact card details: %v", tt.Texts())
	}
	if x := worldX*s.zoom.Value + s.x.Value; x != float64(center.X) {
		t.Fatalf("zoom moved pointer anchor horizontally: %v", x)
	}
	if y := worldY*s.zoom.Value + s.y.Value; y != float64(center.Y) {
		t.Fatalf("zoom moved pointer anchor vertically: %v", y)
	}
	tt.Scroll(center.X, toolbarHeight+center.Y, 0, -2500)
	tt.HoldModifiers(0)
	if s.zoom.Value != 2 || !s.detailed() {
		t.Fatalf("zoomed in scale = %v, details = %v", s.zoom.Value, s.detailed())
	}
}

func TestStructureProblemsShareFilteringDedupAndNavigation(t *testing.T) {
	const source = ": Opening\n-> Reachable\n=== Reachable ===\n  -> end\n=== Duplicate ===\n  : first\n=== duplicate ===\n  : second"
	a, tt := openTestLab(t, source, 940)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.preview.errorSource = source
	a.preview.errorBar.set(coreError{Line: 7, Code: preview.DuplicateSection,
		Params: preview.ErrorParams{Target: "duplicate", Line: 7, RelatedLine: 5}})
	showTestAnalysis(t, a, tt, true, []coreError{
		{Line: 5, Code: preview.UnreachableSection, Severity: preview.SeverityWarning, Params: preview.ErrorParams{Target: "Duplicate", Line: 5}},
		{Line: 7, Code: preview.UnreachableSection, Severity: preview.SeverityWarning, Params: preview.ErrorParams{Target: "duplicate", Line: 7}},
		{Line: 7, Code: preview.DuplicateSection, Params: preview.ErrorParams{Target: "duplicate", Line: 7, RelatedLine: 5}},
	})
	errCount, reminderCount, hints := a.problems.counts()
	if errCount != 1 || reminderCount != 2 || hints != 0 {
		t.Fatalf("expected one Core error and two Core reminders, got %+v", a.problems.visible)
	}
	a.problems.filter = errorProblems
	duplicate := a.problems.filtered()[0]
	if duplicate.reason != messages().StructureDuplicateProblem("duplicate") || !duplicate.structure || !duplicate.core {
		t.Fatalf("duplicate issue = %+v", duplicate)
	}
	tt.Key(ui.Ctrl, ui.Key5)
	a.openProblems()
	tt.Frame()
	if err := tt.Click(duplicate.reason); err != nil {
		t.Fatal(err)
	}
	s := &a.structure
	index := s.graph.nodeAtLine(6)
	if a.viewMode() != structureMode || a.settingsPage.open || s.selected != index || s.poses[index].problem != 2 ||
		a.doc.Editor.Cursor.Block != a.doc.Editor.SourceLineID(6) {
		t.Fatalf("issue did not select the duplicate card: mode=%v selected=%v problems=%v", a.viewMode(), s.selected, a.problems.visible)
	}
	box := s.card(index)
	if box.X+box.W/2 != (s.canvas.X+s.canvas.W/2) || box.Y+box.H/2 != (s.canvas.Y+s.canvas.H/2) {
		t.Fatalf("problem card not centered: %+v", box)
	}
	tt.Key(ui.Ctrl, ui.Key1)
	a.jumpToProblem(duplicate)
	tt.Frame()
	if a.viewMode() != ktory.Writing || a.paper.problemLine != a.doc.Editor.SourceLineID(6) {
		t.Fatalf("normal problem jump did not stay in writing: mode=%v", a.viewMode())
	}
}

func TestStructureViewDebouncesRelayout(t *testing.T) {
	a, tt := openTestLab(t, structureViewExample, 940)
	tt.Key(ui.Ctrl, ui.Key5)
	s, e := &a.structure, a.doc.Editor
	changed := ": Opening summary\n-> Gate\n=== Atrium ===\n  : Atrium summary\n  #choice\n    * [Find the gate] -> Gate\n=== Gate ===\n  : Final summary"
	e.SetMode(ktory.ScriptMode)
	e.SelectAll()
	e.Paste(changed)
	e.FinishWritingInput()
	tt.Frame()
	tt.Advance(problemEditDelay - time.Millisecond)
	if s.source == changed {
		t.Fatal("structure layout rebuilt before typing stopped")
	}
	tt.Advance(2 * time.Millisecond)
	if s.source != changed || len(s.graph.Unreachable) != 1 {
		t.Fatalf("structure didn't update after debounce: %q, %+v", s.source, s.graph.Unreachable)
	}
}

func TestStructureViewMenuPaletteAndManualViewport(t *testing.T) {
	source := ": Opening\n-> Atrium\n=== Atrium ===\n" + strings.Repeat("  : Atrium passage\n", 44) +
		"  -> Gate\n=== Gate ===\n  : Ending"
	a, tt := openTestLab(t, source, 940)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.typewriter = false
	place(t, a, tt, 4, ktory.BodyField, 3)
	tt.Scroll(450, 300, 0, 270)
	entry, scroll := a.doc.Editor.Cursor, a.paper.viewport.Value
	if scroll <= 0 {
		t.Fatal("test did not scroll the manuscript")
	}
	tt.Key(ui.Alt, ui.Key5)
	menu := &a.menu
	index := slices.IndexFunc(menu.entries, func(item menuItem) bool { return item.id == "view.structure" })
	if !menu.open || menu.chrome != chromeDisplay || index < 0 {
		t.Fatal("Display did not list the Structure view")
	}
	tt.ClickAt(menu.box.X+70, menu.box.Y+menuPadding+menu.tops[index]+menuRow/2)
	s := &a.structure
	if a.viewMode() != structureMode || !menu.open || !menu.entries[index].checked {
		t.Fatalf("Display did not select Structure: mode=%v open=%v", a.viewMode(), menu.open)
	}
	tt.Key(0, ui.KeyEscape)
	if menu.open {
		t.Fatal("Escape did not close the Display menu after switching to Structure")
	}
	x, y := s.x.Value, s.y.Value
	tt.Scroll(450, 310, 0, 30)
	if s.x.Value != x || s.y.Value != y-30 {
		t.Fatalf("vertical pan = (%v,%v), want (%v,%v)", s.x.Value, s.y.Value, x, y-30)
	}
	tt.HoldModifiers(ui.Shift)
	tt.Scroll(450, 310, 0, 40)
	tt.HoldModifiers(0)
	if s.x.Value != x-40 || s.y.Value != y-30 {
		t.Fatalf("horizontal pan = (%v,%v), want (%v,%v)", s.x.Value, s.y.Value, x-40, y-30)
	}
	tt.Press(810, 125)
	tt.Move(838, 158)
	tt.Release(838, 158)
	if s.x.Value != x-12 || s.y.Value != y+3 || s.dragging {
		t.Fatalf("drag pan = (%v,%v), dragging=%v", s.x.Value, s.y.Value, s.dragging)
	}
	issue := s.graph.Edges[0]
	point := s.route(issue)[0].at(.5)
	tt.Move(point.X, point.Y+toolbarHeight)
	if !tt.HasText(messages().StructureEdgeTooltip("2", "-> Atrium")) {
		t.Fatalf("edge tooltip missing, visible text: %v", tt.Texts())
	}
	box := s.card(s.graph.nodeAtLine(2))
	tt.ClickAt(box.X+20, toolbarHeight+box.Y+12)
	tt.Key(0, ui.KeyDown)
	if s.selected != s.graph.nodeAtLine(48) {
		t.Fatalf("arrow key did not select the lower card: index %d", s.selected)
	}
	tt.Key(ui.Ctrl, ui.Key1)
	if a.doc.Editor.Cursor != entry || a.paper.viewport.Value != scroll {
		t.Fatalf("ordinary view switch did not preserve cursor and scroll: %v, %v", a.doc.Editor.Cursor, a.paper.viewport.Value)
	}
	tt.Key(ui.Ctrl, ui.KeyP)
	tt.Type(messages().CommandViewStructure())
	tt.Key(0, ui.KeyEnter)
	if a.viewMode() != structureMode || a.commandPalette.open {
		t.Fatal("command palette command failed to open structure")
	}
}

func TestStructureCameraFitsVisibleCanvasAndStartsAtCursor(t *testing.T) {
	for _, test := range []struct {
		name, source string
		small        bool
	}{
		{"small", ": Opening", true},
		{"tall", structureViewExample + "\n  -> Extra\n=== Extra ===\n  : More", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, tt := openTestLab(t, test.source, 940)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			if !test.small {
				place(t, a, tt, 3, ktory.BodyField, 2)
			}
			tt.Key(ui.Ctrl, ui.Key5)
			s := &a.structure
			button := a.chromeButtonRect(chromeFile)
			if s.canvas.X-(button.X+button.W) != button.X || s.canvas.Y != 0 ||
				s.canvas.Y+s.canvas.H != structureToolTop(s.size.Y)-12 {
				t.Fatalf("visible canvas = %+v, viewport = %+v", s.canvas, s.size)
			}
			index := 0
			if !test.small {
				index = s.graph.nodeAtLine(3)
				if s.zoom.Value != 1 || s.card(index).Y != s.canvas.Y+48 {
					t.Fatalf("large graph did not start at the cursor section: %+v", s.card(index))
				}
			}
			for _, label := range []string{messages().StructureFit(), messages().StructureLocate()} {
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				point := s.card(index)
				if label == messages().StructureFit() {
					point = s.rect(s.graphBounds())
					if s.zoom.Value > 1 || test.small && s.zoom.Value != 1 ||
						point.X < s.canvas.X-.01 || point.X+point.W > s.canvas.X+s.canvas.W+.01 ||
						point.Y < s.canvas.Y-.01 || point.Y+point.H > s.canvas.Y+s.canvas.H+.01 {
						t.Fatalf("fit escaped visible canvas at scale %v: %+v", s.zoom.Value, point)
					}
				}
				if math.Abs(float64(point.X+point.W/2-s.canvas.X-s.canvas.W/2)) > .01 ||
					math.Abs(float64(point.Y+point.H/2-s.canvas.Y-s.canvas.H/2)) > .01 {
					t.Fatalf("%s did not center within visible canvas: %+v", label, point)
				}
			}
		})
	}
}

func TestStructureLoopLabelShowsOnlyAtDetailedZoom(t *testing.T) {
	const source = ": 开篇\n#choice.loop\n  + [等候]\n  * [离开] -> break\n-> end"
	a, tt := openTestLab(t, source, 940)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.Key5)
	s := &a.structure
	if !tt.HasText(messages().StructureLoop()) || !tt.HasText(messages().StructureBreak()) {
		t.Fatalf("loop label or break label missing: %v", tt.Texts())
	}
	pose := s.poses[0]
	if len(pose.loops) != 1 || pose.loops[0].top >= pose.optionTops[0] ||
		pose.loops[0].bottom < pose.optionTops[1]+structureOptionRow ||
		pose.loops[0].bottom >= s.cardHeight(0, true) {
		t.Fatalf("loop frame does not enclose both rows inside the card: %+v", pose.loops)
	}
	s.setCamera(s.x.Value, s.y.Value, .59, true)
	tt.Frame()
	if tt.HasText(messages().StructureLoop()) {
		t.Fatal("compact card still shows loop details")
	}
}
