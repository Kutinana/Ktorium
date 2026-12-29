package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

func TestFollowPreviewSetting(t *testing.T) {
	a, tt := openTestLab(t, ": Draft", 960)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.files.location = filepath.Join(t.TempDir(), "state.json")
	a.openSettingsPage("stage", "FollowPreview")
	tt.Frame()
	b, ok := tt.AccessByRole(ui.RoleSwitch, tr("settingsFollowPreview"))
	if !ok || a.files.state.Settings.FollowPreview {
		t.Fatal("expected a disabled-by-default follow switch in preview settings")
	}
	tt.ClickAt(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
	state, err := loadFileState(a.files.location)
	if err != nil || !state.Settings.FollowPreview {
		t.Fatal("follow setting was not saved", err)
	}
	a.resetProgramSettings()
	if a.files.state.Settings.FollowPreview {
		t.Fatal("reset should disable follow")
	}
}

func TestFollowPreviewPreservesSelectionAndManualScroll(t *testing.T) {
	const far = 40
	source := ": Opening\n" + strings.Repeat(": Middle\n", far-2) + ": Far\n#.wait(1)\n: End"
	for _, mode := range []string{"text", "stage"} {
		t.Run(mode, func(t *testing.T) {
			a, tt := openTestLab(t, source, 1080)
			t.Cleanup(a.closePreview)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			a.files.state.Settings.FollowPreview = true
			a.setStageMode(mode == "stage")
			a.typewriter = mode == "text"
			e := a.doc.Editor
			e.SetCursor(positionAt(t, a, 0, ktory.BodyField, 0), false)
			e.SetCursor(positionAt(t, a, 0, ktory.BodyField, 3), true)
			cursor, anchor := e.Cursor, e.Anchor
			client := attachPositionTestClient(a, tt)
			first := coreItem{Kind: "line", LineNumber: 1, Text: "Opening"}
			next := coreItem{Kind: "line", LineNumber: far, Text: "Far"}
			showPositionTestReply(t, client, tt, 0, first)
			before := a.paper.scrollY()
			a.applyPreviewAction(previewAction{advance: true}, tt.Now())
			req := client.latest()
			showPositionTestReply(t, client, tt, 0, first, next)
			tt.Frame()
			p := &a.paper
			check := func(line int) {
				t.Helper()
				pos := a.previewPosition()
				r, ok := p.caret(pos)
				if !ok || pos.Block != e.SourceLineID(line-1) || r.Y < 0 || r.Y+r.H > p.viewportHeight ||
					a.typewriter && !nearStage(p.previewMarkerRect().Y+previewMarkerHeight/2, p.viewportHeight/2) {
					t.Fatalf("line %d was not revealed: caret %+v, marker %+v", line, r, p.previewMarkerRect())
				}
				if !a.preview.active || client.latest() != req || e.Cursor != cursor || e.Anchor != anchor || e.Text != source || a.doc.Dirty() {
					t.Fatal("following changed playback, selection or source")
				}
			}
			check(far)
			if p.scrollY() == before {
				t.Fatal("expected an offscreen target")
			}
			tt.Scroll(250, 250, 0, -220)
			manual := p.scrollY()
			tt.Advance(time.Second)
			if p.scrollY() != manual || p.previewMarkerRect().Y < p.viewportHeight/2+180 {
				t.Fatal("the same beat took over manual scrolling")
			}
			a.applyPreviewAction(previewAction{advance: true, automatic: true}, tt.Now())
			req = client.latest()
			deliverStage(t, tt, client, coreReply{OK: true, CurrentIndex: 1, Items: []coreItem{first, next}, StopLine: new(far + 1)})
			check(far + 1)
			timingClick(t, tt, tr("stagePause"))
			tt.Scroll(250, 250, 0, -180)
			paused := p.scrollY()
			tt.Advance(time.Second)
			if p.scrollY() != paused || a.preview.active {
				t.Fatal("pause did not release the manuscript")
			}
			timingClick(t, tt, tr("stageRestart"))
			req = client.latest()
			showPositionTestReply(t, client, tt, 0, first)
			check(1)
		})
	}
}

func TestFollowPreviewWrappedBeatAndEscapeAfterPause(t *testing.T) {
	for _, tc := range []struct {
		name string
		size int
	}{{"wrapped", 90}, {"oversize", 900}} {
		t.Run(tc.name, func(t *testing.T) {
			body := strings.Repeat("句", tc.size)
			a, tt := openTestLab(t, strings.Repeat(": test\n", 45)+": "+body+"\n: End", 1080)
			t.Cleanup(a.closePreview)
			a.files.state.Settings.FollowPreview = true
			a.typewriter = false
			cursor := a.doc.Editor.Cursor
			client := attachPositionTestClient(a, tt)
			first := coreItem{Kind: "line", LineNumber: 1, Text: "test"}
			showPositionTestReply(t, client, tt, 0, first)
			tt.ClickAt(a.editorWidth+60, a.preview.historyY+20)
			showPositionTestReply(t, client, tt, 0, first, coreItem{Kind: "line", LineNumber: 46, Text: body})
			p := &a.paper
			row := p.byID[a.previewPosition().Block]
			tt.Advance(20 * time.Millisecond)
			if !p.viewport.Active() || p.scrollY() <= 0 || row == nil || len(row.texts[1].lines) < 2 {
				t.Fatal("expected animated scroll to a wrapped beat")
			}
			tt.Advance(time.Second)
			y := row.y - p.scrollY()
			if y < 0 || tc.name == "wrapped" && y+row.height > p.viewportHeight ||
				tc.name == "oversize" && (row.height <= p.viewportHeight || !nearStage(y, revealMargin)) {
				t.Fatalf("beat at y=%v height=%v, viewport height=%v", y, row.height, p.viewportHeight)
			}
			timingClick(t, tt, tr("stagePause"))
			tt.Key(0, ui.KeyEscape)
			tt.Advance(time.Second)
			r, ok := p.caret(cursor)
			if a.previewFocused || a.doc.Editor.Cursor != cursor || !ok || r.Y < 0 || r.Y+r.H > p.viewportHeight {
				t.Fatalf("Escape after pausing did not reveal the original cursor: %+v", r)
			}
		})
	}
}

func TestPreviewJumpButton(t *testing.T) {
	for _, mode := range []string{"text", "stage"} {
		t.Run(mode, func(t *testing.T) {
			a, tt := openTestLab(t, strings.Repeat(": test\n", 48), 1080)
			t.Cleanup(a.closePreview)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			a.setStageMode(mode == "stage")
			client := attachPositionTestClient(a, tt)
			before := a.paper.scrollY()
			a.applyPreviewAction(previewAction{advance: true}, tt.Now())
			showPositionTestReply(t, client, tt, 0, coreItem{Kind: "line", LineNumber: 45, Text: "test"})
			label := messages().CommandNavPreview()
			r, ok := tt.Find(label)
			if !ok || r.X != a.previewOrigin()+14 || r.Y+r.H != a.preview.historyBottom-12 || a.paper.scrollY() != before {
				t.Fatal("wrong button bounds or automatic scrolling enabled by default", r)
			}
			if mode == "stage" {
				a.openStructureView()
				tt.Frame()
			}
			timingClick(t, tt, label)
			want := positionAt(t, a, 44, ktory.BodyField, 0)
			if e := a.doc.Editor; e.Cursor != want || e.Anchor != want || a.preview.active || a.previewFocused || a.structure.active ||
				a.paper.scrollY() == before || client.latest().TargetLine != 45 || client.latest().ExtraSteps != 0 {
				t.Fatalf("jump moved playback or failed to focus the current beat: %+v, %+v", e.Cursor, client.latest())
			}
		})
	}
}

func TestPreviewJumpUnavailable(t *testing.T) {
	a, tt, client := stageLab(t)
	a.files.state.Settings.FollowPreview = true
	e := a.doc.Editor
	cursor := e.Cursor
	check := func() {
		t.Helper()
		request := client.latest()
		r := a.previewJumpRect()
		tt.ClickAt(r.X+16, r.Y+16)
		if e.Cursor != cursor || client.latest() != request || a.preview.active {
			t.Fatal("unavailable jump moved the cursor or advanced preview")
		}
	}
	check()
	showPositionTestReply(t, client, tt, 0, coreItem{Kind: "line", FilePath: "other.ktr", LineNumber: 2})
	check()
	showPositionTestReply(t, client, tt, 0, coreItem{Kind: "line", LineNumber: 2})
	tt.Compose("ni", 2)
	check()
	if a.client.marked == nil {
		t.Fatal("jump interrupted IME composition")
	}
}
