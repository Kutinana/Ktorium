package main

import (
	"path/filepath"
	"slices"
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
		if !p.deferredScriptLayout {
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
	tt.Advance(time.Second)
	after := visible()
	if p.deferredScriptLayout || !slices.EqualFunc(before, after, func(a, b paintedLine) bool {
		return a.id == b.id && nearStage(a.y, b.y)
	}) {
		t.Fatalf("visible script moved after release: before %+v, after %+v", before, after)
	}
}
