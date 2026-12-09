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
)

func TestWorkspaceDividersDragAndPersistProjectWidth(t *testing.T) {
	a, tt := openTestLab(t, ": first\n: second", 1500)
	t.Cleanup(a.closePreview)
	path := filepath.Join(t.TempDir(), "state.json")
	a.files.location = path
	a.requestProjectPath(filepath.Dir(a.doc.Path))
	tt.Advance(time.Second)

	projectX, y := a.projectSidebarWidth()-.5, float32(300)
	previewX := a.previewOrigin()
	tt.Move(projectX, y)
	tt.Advance(dividerFadeDuration / 2)
	if mix, _ := a.projectDivider.highlight(tt.Now()); mix <= 0 || mix >= 1 || tt.Cursor() != ui.CursorResizeEW {
		t.Fatalf("project divider hover mix = %g, cursor = %v", mix, tt.Cursor())
	}
	tt.Press(projectX, y)
	tt.Move(projectX+80, y)
	tt.Advance(dividerFadeDuration)
	if mix, _ := a.projectDivider.highlight(tt.Now()); a.projectSidebarWidth() != projectFilesWidth+80 || mix != 1 {
		t.Fatalf("project width = %g, highlight = %g during drag", a.projectSidebarWidth(), mix)
	}
	if !nearStage(a.previewOrigin(), previewX) {
		t.Fatalf("project drag moved the preview divider from %g to %g", previewX, a.previewOrigin())
	}
	tt.Release(projectX+80, y)
	tt.Move(15, y)
	tt.Advance(dividerFadeDuration)
	if mix, _ := a.projectDivider.highlight(tt.Now()); mix != 0 {
		t.Fatalf("project divider remained highlighted after leaving: %g", mix)
	}
	state, err := loadFileState(path)
	if err != nil || state.ProjectWidth != projectFilesWidth+80 {
		t.Fatalf("persisted project width = %g, err = %v", state.ProjectWidth, err)
	}
	doc, session, err := startupWorkspace("", state, "")
	if err != nil || session.workspace == nil {
		t.Fatalf("could not restore project: %v", err)
	}
	reopened := newLab(doc)
	reopened.windowWidth, reopened.project = 1500, session
	reopened.applyFileState(state, path, "")
	if got := reopened.projectSidebarWidth(); got != state.ProjectWidth {
		t.Fatalf("restored project width = %g, want %g", got, state.ProjectWidth)
	}

	before := a.editorWidth
	x := a.previewOrigin() - .5
	tt.Press(x, y)
	tt.Move(x+60, y)
	if !nearStage(a.editorWidth, before+60) || a.projectSidebarWidth() != state.ProjectWidth {
		t.Fatalf("preview drag moved the wrong divider: editor = %g, project = %g", a.editorWidth, a.projectSidebarWidth())
	}
	tt.Release(x+60, y)

	x = a.projectSidebarWidth() - .5
	tt.Press(x, y)
	tt.Move(0, y)
	if a.projectSidebarWidth() != projectFilesMinimum {
		t.Fatalf("project minimum width = %g", a.projectSidebarWidth())
	}
	tt.Move(1499, y)
	if a.projectSidebarWidth() != projectFilesMaximum || !a.splitShown {
		t.Fatalf("project maximum width = %g, preview visible = %t", a.projectSidebarWidth(), a.splitShown)
	}
	tt.Release(1499, y)
}

func TestProjectSidebarUsesOneProgressForAllPanes(t *testing.T) {
	for _, test := range []struct {
		name  string
		width int
	}{{"preview fits in both layouts", 1500}, {"preview fits when sidebar is closed", 1040}} {
		t.Run(test.name, func(t *testing.T) {
			a, tt := openTestLab(t, ": text", test.width)
			t.Cleanup(a.closePreview)
			a.requestProjectPath(filepath.Dir(a.doc.Path))
			tt.Advance(time.Second)
			width := float32(test.width)
			fullSidebar := a.clampProjectWidth(a.projectWidth)
			closedEditor, _ := a.editorSplitTarget(width, 0)
			openEditor, _ := a.editorSplitTarget(width, fullSidebar)
			progress := func() float64 {
				if sidebar := a.visibleProjectSidebar(); sidebar != nil {
					return sidebar.sidebarSlide.Value
				}
				return 0
			}
			for _, transition := range []struct {
				destination  float64
				closeProject bool
			}{{0, false}, {1, false}, {0, true}} {
				before := a.projectSidebarWidth()
				if transition.closeProject {
					doc := a.doc
					a.closeProject()
					if a.project.workspace != nil || a.files.state.ProjectRoot != "" || a.doc != doc {
						t.Fatal("closing did not immediately leave the project with the document open")
					}
				} else {
					a.toggleProjectFiles()
				}
				tt.Frame()
				if got := a.projectSidebarWidth(); got != before {
					t.Fatalf("sidebar jumped at the start: %g → %g", before, got)
				}
				midTransition := false
				for range 50 {
					tt.Advance(time.Second / 60)
					current := progress()
					if current == transition.destination {
						break
					}
					midTransition = true
					editor := closedEditor + (openEditor-closedEditor)*float32(current)
					sidebar := fullSidebar * float32(current)
					if !nearStage(a.editorWidth, editor) || !nearStage(a.projectSidebarWidth(), sidebar) ||
						!nearStage(a.preview.width+dividerWidth, width-sidebar-editor) && width-sidebar-editor > dividerWidth ||
						a.split.Value != a.split.Target || !a.paper.splitResizing {
						t.Fatalf("pane geometry trails sidebar progress %g: sidebar=%g editor=%g preview=%g",
							current, a.projectSidebarWidth(), a.editorWidth, a.preview.width)
					}
				}
				if !midTransition || progress() != transition.destination {
					t.Fatalf("sidebar didn't slide to %g, ended at %g", transition.destination, progress())
				}
			}
			if a.closingProjectSidebar != nil {
				t.Fatal("closing retained a sidebar after the transition finished")
			}
		})
	}
}

func TestScriptDividerKeepsVisibleLayoutOnRelease(t *testing.T) {
	a, tt := openTestLab(t, benchmarkScript(t, 5000), 1280)
	t.Cleanup(a.closePreview)
	a.previewSession = previewSession{started: true}
	a.setMode(ktory.ScriptMode)
	tt.Frame()
	place(t, a, tt, 120, ktory.RawField, 0)
	tt.Advance(time.Second)
	p := &a.paper
	x := a.previewOrigin() - .5
	tt.Press(x, 350)
	for _, offset := range []float32{-140, 135, -120} {
		tt.Move(x+offset, 350)
		if !p.widthLayout.pending {
			t.Fatal("script resized without deferring offscreen layout")
		}
		for _, row := range p.rowsInViewport(-p.scrollY(), 0, p.viewportHeight) {
			run := row.texts[0]
			want := run
			shapeScript(&want, run.script.spans)
			if run.x != p.left+p.lineNumberWidth+p.s(16) ||
				run.room != max(1, p.left+p.width-run.x) ||
				!slices.Equal(run.lines, want.lines) || !slices.Equal(run.wraps, want.wraps) {
				t.Fatalf("visible line %d uses incorrect geometry at width %.1f", row.lineIndex+1, p.width)
			}
		}
	}
	type paintedLine struct {
		id int
		y  float32
	}
	visible := func() []paintedLine {
		var result []paintedLine
		for _, row := range p.rowsInViewport(-p.scrollY(), 0, p.viewportHeight) {
			result = append(result, paintedLine{row.id, row.y - p.scrollY()})
		}
		return result
	}
	before := visible()
	tt.Release(x-120, 350)
	if !p.widthLayout.pending {
		t.Fatal("release synchronously laid out the offscreen script")
	}
	for range len(p.rows) {
		after := visible()
		if !slices.EqualFunc(before, after, func(a, b paintedLine) bool {
			return a.id == b.id && nearStage(a.y, b.y)
		}) {
			t.Fatalf("visible script moved after release: before %+v, after %+v", before, after)
		}
		if !p.widthLayout.pending {
			break
		}
		tt.Advance(time.Second / 60)
	}
	if p.widthLayout.pending {
		t.Fatal("offscreen layout did not finish")
	}
	for _, row := range p.rows {
		if row.widthRevision != p.widthLayout.version {
			t.Fatalf("line %d was not rewrapped", row.lineIndex+1)
		}
	}
}

func TestWindowResizeDefersScriptLayout(t *testing.T) {
	a, tt := openTestLab(t, strings.Repeat(": "+strings.Repeat("绕过灯塔之后继续向前走", 8)+"\n", 600), 1500)
	t.Cleanup(a.closePreview)
	a.previewSession = previewSession{started: true}
	a.setMode(ktory.ScriptMode)
	tt.Frame()
	tt.Advance(time.Second)
	p := &a.paper
	for _, width := range []int{1450, 1400, 1350, 1500, 1420} {
		tt.SetSize(width, 800)
		tt.Advance(time.Second / 60)
		if !p.splitResizing || !p.widthLayout.pending || a.split.Value != a.split.Target {
			t.Fatalf("native window width %d did not snap and defer offscreen rows", width)
		}
		for _, row := range p.rowsInViewport(-p.scrollY(), 0, p.viewportHeight) {
			run := row.texts[0]
			want := run
			shapeScript(&want, run.script.spans)
			if row.widthRevision != p.widthLayout.version ||
				run.room != max(1, p.left+p.width-run.x) || !slices.Equal(run.lines, want.lines) ||
				!slices.Equal(run.wraps, want.wraps) {
				t.Fatalf("visible line %d has stale geometry at width %d", row.lineIndex+1, width)
			}
		}
	}
	tt.Advance(windowResizeQuiet)
	if p.splitResizing {
		t.Fatal("window resize did not settle without another input")
	}
	for range len(p.rows) {
		if !p.widthLayout.pending {
			break
		}
		tt.Advance(time.Second / 60)
	}
	if p.widthLayout.pending {
		t.Fatal("offscreen layout did not finish")
	}
	for _, row := range p.rows {
		if row.widthRevision != p.widthLayout.version {
			t.Fatalf("line %d was not rewrapped", row.lineIndex+1)
		}
	}
}

func TestWindowResizeDefersPreviewHistory(t *testing.T) {
	a, tt, client := stageLab(t)
	items := make([]coreItem, 100)
	for i := range items {
		items[i] = coreItem{Kind: "line", Text: strings.Repeat("绕过灯塔之后继续向前走", 2+i%5), LineNumber: i + 1}
	}
	deliverStage(t, tt, client, coreReply{OK: true, Locale: "zh", Items: items, CurrentIndex: 50})
	tt.Advance(time.Second)
	p := &a.preview
	visible := func() {
		t.Helper()
		if !p.manual {
			row := p.rows[p.current]
			mid := p.historyY + row.y + row.height/2 - float32(p.scroll.Value)
			if !nearStage(mid, .6*p.historyBottom) {
				t.Fatalf("reading anchor moved to %g, want %g", mid, .6*p.historyBottom)
			}
		}
		for _, row := range p.rows {
			y := p.historyY + row.y - float32(p.scroll.Value)
			if y < p.historyBottom && y+row.height > p.historyY && row.width != p.columnWidth {
				t.Fatalf("visible history row %d has stale wrapping", row.item.LineNumber)
			}
		}
	}
	for _, width := range []int{1100, 1160, 1050} {
		tt.SetSize(width, 820)
		tt.Advance(time.Second / 60)
		if !p.historyWidthPending {
			t.Fatal("distant history was rewrapped during resize")
		}
		visible()
	}
	tt.Advance(windowResizeQuiet)
	for range len(items) {
		visible()
		if !p.historyWidthPending {
			break
		}
		tt.Advance(time.Second / 60)
	}
	visible()
	if p.historyWidthPending {
		t.Fatal("history did not settle")
	}
	for _, row := range p.rows {
		if row.width != p.columnWidth {
			t.Fatalf("history row %d remains stale", row.item.LineNumber)
		}
	}
	tt.SetSize(1160, 820)
	tt.Frame()
	if !p.historyWidthPending {
		t.Fatal("fixture needs unfinished history before navigation")
	}
	tt.Scroll(a.previewOrigin()+30, 400, 0, -200)
	if p.historyWidthPending {
		t.Fatal("manual scroll did not finish layout before showing distant history")
	}
	visible()
}

func TestDeferredScriptLayoutHandlesNavigation(t *testing.T) {
	source := strings.Repeat(": "+strings.Repeat("绕过灯塔之后继续向前走", 13)+"\n", 900) + ": distant match"
	for _, action := range []string{"scroll", "jump", "search"} {
		t.Run(action, func(t *testing.T) {
			a, tt := openTestLab(t, source, 1280)
			t.Cleanup(a.closePreview)
			a.previewSession = previewSession{started: true}
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			a.setMode(ktory.ScriptMode)
			tt.Frame()
			x, y := a.previewOrigin()-.5, float32(350)
			tt.Press(x, y)
			tt.Move(x-135, y)
			tt.Release(x-135, y)
			p := &a.paper
			if !p.widthLayout.pending {
				t.Fatal("fixture needs unfinished offscreen layout")
			}

			switch action {
			case "scroll":
				tt.Scroll(p.left+20, y, 0, float32(p.limit)*2)
				if p.viewport.Value != p.limit {
					t.Fatalf("scroll reached %g, want end of document at %g", p.viewport.Value, p.limit)
				}
			case "jump":
				a.goToSourceLine(900)
				tt.Frame()
				if a.doc.Editor.Cursor.Block != p.rows[len(p.rows)-1].id {
					t.Fatal("jump did not move the caret to the last line")
				}
			case "search":
				tt.Key(ui.Ctrl, ui.KeyF)
				tt.Type("distant match")
				if _, ok := a.search.match(); !ok {
					t.Fatal("search did not find the last line")
				}
			}
			last := p.rows[len(p.rows)-1]
			if p.widthLayout.pending || last.y-p.scrollY() >= p.viewportHeight ||
				last.texts[0].room != max(1, p.left+p.width-last.body) {
				t.Fatalf("%s left stale geometry or failed to reveal the last line", action)
			}
		})
	}
}

func TestDeferredManuscriptLayoutMatchesFullPass(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "samples", "phosphorescence", "phosphorescence.ktr"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		mode ktory.Mode
	}{{"performance", ktory.Performance}, {"translation", ktory.TranslationMode}} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := openTestLab(t, string(source), 1280)
			t.Cleanup(a.closePreview)
			a.previewSession = previewSession{started: true}
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			a.setMode(tc.mode)
			tt.Frame()
			p := &a.paper
			x, y := a.previewOrigin()-.5, float32(350)
			tt.Press(x, y)
			tt.Move(x-150, y)
			if !p.widthLayout.pending {
				t.Fatal("divider did not defer offscreen layout")
			}
			tt.Release(x-150, y)
			tt.Advance(time.Second)
			e := a.doc.Editor
			full := &paper{width: p.width, left: p.left, zoom: p.zoom, reduced: true,
				viewportHeight: p.viewportHeight, settings: p.settings, errorLine: p.errorLine}
			full.updateLayout(e, p.layoutKey)
			full.placeRows(full.byID[e.Cursor.Block], nil, 0, 0, false, p.typewriter, 0)
			if p.widthLayout.pending || len(p.rows) != len(full.rows) || p.limit != full.limit {
				t.Fatalf("rows or scroll extent differ after settling: %d/%d rows, %g/%g extent", len(p.rows), len(full.rows), p.limit, full.limit)
			}
			for i, row := range p.rows {
				want := full.rows[i]
				if row.id != want.id || row.y != want.y || row.height != want.height ||
					row.x != want.x || row.body != want.body || row.right != want.right || row.trailing != want.trailing ||
					!slices.EqualFunc(row.chips, want.chips, func(a, b paperChip) bool {
						return a.box == b.box && a.label.width == b.label.width && a.label.height == b.label.height
					}) ||
					!slices.Equal(row.transfer.fragments, want.transfer.fragments) ||
					!slices.EqualFunc(row.texts, want.texts, func(a, b paperText) bool {
						return a.value == b.value && a.x == b.x && a.y == b.y && a.room == b.room && slices.Equal(a.lines, b.lines)
					}) {
					t.Fatalf("final geometry differs on row %d (source line %d)", i, row.lineIndex+1)
				}
			}
		})
	}
}
