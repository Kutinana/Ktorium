package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestFileDropHintFadesAcrossWorkspace(t *testing.T) {
	a, tt := openTestLab(t, ": Draft", 1120)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{})
	tt.Type("edit")
	script, caret := a.doc.Editor.Text, a.doc.Editor.Cursor
	hint := messages().ImportDropHint()
	tt.Move(110, 220)
	if tt.HasText(hint) || !tt.DragFiles(110, 220) {
		t.Fatal("ordinary pointer showed the hint or editor didn't accept a file")
	}
	frame := time.Second / 60
	tt.Advance(frame)
	if !tt.HasText(hint) || a.fileDropHint.Value <= 0 || a.fileDropHint.Value >= 1 {
		t.Fatal("expected a fade in", a.fileDropHint, tt.Texts())
	}
	for range 20 {
		tt.Advance(frame)
	}
	for _, p := range []ui.Point{{X: 560, Y: 320}, {X: 1030, Y: 320}, {X: 12, Y: 620}, {X: 560, Y: 12}} {
		if !tt.DragFiles(p.X, p.Y) || a.fileDropHint.Value != 1 || a.files.transfer.open {
			t.Fatal("moving across the hint or preview lost the window drop target", p, a.fileDropHint)
		}
	}
	tt.DragFilesOut()
	tt.Advance(frame)
	if a.fileDropHint.Value <= 0 || a.fileDropHint.Value >= 1 {
		t.Fatal("expected a fade out", a.fileDropHint)
	}
	for range 20 {
		tt.Advance(frame)
	}
	if tt.HasText(hint) || a.fileDropHint.Value != 0 || a.doc.Editor.Text != script || a.doc.Editor.Cursor != caret || a.transferBlocked() {
		t.Fatal("cancelled drag changed editor or left the hint up")
	}
}

func TestFileDropHintReducedMotionAndDelivery(t *testing.T) {
	a, tt := openTestLab(t, ": Draft", 760)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	hint := messages().ImportDropHint()
	if !tt.DragFiles(380, 320) || !tt.HasText(hint) || a.fileDropHint.Value != 1 {
		t.Fatal("missing immediate hint")
	}
	tt.DragFilesOut()
	if tt.HasText(hint) || a.fileDropHint.Value != 0 {
		t.Fatal("hint persisted after leaving")
	}

	dir := t.TempDir()
	pic := writeOverviewFile(t, dir, "coast.png", "image")
	sound := writeOverviewFile(t, dir, "beach.mp3", "audio")
	if !tt.DropFiles(380, 320, pic, sound) {
		t.Fatal("hint intercepted drop")
	}
	waitTransfer(t, a, tt)
	if tt.HasText(hint) || !a.files.transfer.open || len(a.files.transfer.rows) != 2 || len(a.files.openQueue) != 0 {
		t.Fatal("drop should reach one import dialog", tt.Texts())
	}
	tt.DragFiles(140, 100)
	if tt.HasText(hint) {
		t.Fatal("hint obscured active modal")
	}
	tt.DragFilesOut()
	tt.Key(0, ui.KeyEscape)
	if a.files.transfer.open || a.transferBlocked() {
		t.Fatal("import reopened after cancel")
	}
	script := writeOverviewFile(t, dir, "story.ktr", ": Next")
	if !tt.DropFiles(370, 12, script) {
		t.Fatal("script drop in title bar rejected")
	}
	waitTransfer(t, a, tt)
	if tt.HasText(hint) || a.files.transfer.open || a.doc.Editor.Text != ": Next" || filepath.Base(a.doc.Path) != "story.ktr" {
		t.Fatal("script did not open", tt.Texts())
	}
}
