package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

func stageLab(t *testing.T) (*lab, *ui.Tester, *coreClient) {
	t.Helper()
	a, tt := openTestLab(t, ": 海。\n: 船靠岸了。", 1200)
	client := newPreviewTestClient()
	a.previewSession = previewSession{started: true, client: client}
	tt.Frame()
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	t.Cleanup(a.closeStage)
	return a, tt, client
}
func stageClick(tt *ui.Tester, a *lab, b ui.Rect) {
	tt.ClickAt(a.editorWidth+dividerWidth+b.X+b.W/2, b.Y+b.H/2)
}
func deliverStage(t *testing.T, tt *ui.Tester, c *coreClient, r coreReply) {
	t.Helper()
	req := c.latest()
	if req == nil {
		t.Fatal("no current request")
	}
	r.ID = new(req.ID)
	c.Accept(r)
	tt.Frame()
}
func TestStageSwitchMemoryAndPlaceholders(t *testing.T) {
	a, tt, client := stageLab(t)
	a.files.location = filepath.Join(t.TempDir(), "state.json")
	a.doc.Path = filepath.Join(t.TempDir(), "stage.ktr")
	a.doc.Editor = ktory.NewEditor("#.bg(lighthouse_night)\n#.portrait(byakuya_smile)\n#.playBgm(night_sea.mp3)")
	tt.Frame()
	tt.Advance(previewEditDelay + time.Millisecond)
	r := stageJSON(t, string(stageFixture(t, "lighthouse.json")))
	r.SecondaryLocale = new("ja")
	deliverStage(t, tt, client, r)
	p := &a.preview
	history := slices.Clone(p.rows)
	firstRequest := client.latest()
	if a.stageMode {
		t.Fatal("stage is not the default")
	}
	if err := tt.Click("舞台"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	s := p.stage
	if s == nil || p.current != 2 || client.latest() != firstRequest {
		t.Fatal("switch changed the preview request")
	}
	if s.layers[0].target != (stagePicture{id: "lighthouse_night"}) || s.layers[3].target != (stagePicture{id: "byakuya_smile"}) || s.layers[1].target.id != "" {
		t.Fatal(s.layers)
	}
	if s.caption.item != s.line || *s.line.SpeakerName != "白夜" || s.line.Text != "灯不能灭。今晚有船要回来。" || s.caption.name.layout == nil || s.caption.secondary.layout == nil || s.typing {
		t.Fatal(s.caption)
	}
	if s.frame.X != 28 || s.frame.W != p.width-56 || s.frame.Y != p.historyY+8 ||
		s.frame.Y+s.frame.H+stageStatusHeight > stageButtonColumn(p.width, p.historyBottom).Y-8 ||
		s.summary != messages().StageMissingAssets(3) {
		t.Fatal(s.frame, s.summary)
	}
	stageClick(tt, a, s.issuesBox)
	if !s.expanded || !strings.Contains(s.detail, filepath.Join("backgrounds", "lighthouse_night.webp")) || !strings.Contains(s.detail, "night_sea.mp3") {
		t.Fatal(s.detail)
	}
	if err := tt.Click("声音：开"); err != nil {
		t.Fatal(err)
	}
	state, err := loadFileState(a.files.location)
	if err != nil || !state.StageMuted || !state.StageMode {
		t.Fatal(state, err)
	}
	restored := newLab(a.doc)
	restored.applyFileState(state, "", "")
	if !restored.stageMode || !restored.stageMuted {
		t.Fatal("stage preferences not restored")
	}
	frameX := int(a.editorWidth + dividerWidth + s.frame.X + 12)
	frameY := int(s.frame.Y + 12)
	img := tt.Image()
	bg := img.RGBAAt(frameX, frameY)
	paper := img.RGBAAt(frameX-20, frameY)
	a.appearance = mygo.ThemeDark
	tt.Frame()
	img = tt.Image()
	if bg != (color.RGBA{14, 13, 12, 255}) || img.RGBAAt(frameX, frameY) != bg || img.RGBAAt(frameX-20, frameY) == paper {
		t.Fatalf("theme colors stage %v/%v, surround %v/%v", bg, img.RGBAAt(frameX, frameY), paper, img.RGBAAt(frameX-20, frameY))
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyBackslash)
	if a.stageMode || p.stage != nil || !slices.Equal(history, p.rows) || p.rows[2].line.layout == nil || p.current != 2 || client.latest() != firstRequest {
		t.Fatal("text history or request changed")
	}
	items := a.displayMenu()
	i := slices.IndexFunc(items, func(i menuItem) bool { return i.label == "试读区：文字" })
	if i < 0 || !items[i].checked || items[i+1].checked {
		t.Fatal("mode menu radio state")
	}
	items[i+1].action()
	tt.Frame()
	if p.stage == nil {
		t.Fatal("display menu did not switch")
	}
	tt.Key(ui.Ctrl, ui.KeyBackslash)
	if p.stage != nil || !a.stageMode {
		t.Fatal("collapsed stage remained active")
	}
	tt.Key(ui.Ctrl, ui.KeyBackslash)
	if p.stage == nil || !p.stage.muted {
		t.Fatal("reopening did not restore stage")
	}
}
func TestStageChoiceClickTypingAndKeys(t *testing.T) {
	a, tt, client := stageLab(t)
	a.previewFraction = .55
	tt.SetSize(1800, 480)
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyBackslash)
	r := stageJSON(t, `{"ok":true,"currentIndex":1,"items":[
	{"kind":"line","speakerName":"白夜","text":"海。"},
	{"kind":"choice","pending":true,"options":[{"lineNumber":3,"text":"去海边","canSelect":true},{"lineNumber":5,"text":"看灯塔","canSelect":true}]}],"stage":{"events":[]}}`)
	deliverStage(t, tt, client, r)
	s := a.preview.stage
	if len(s.options) != 2 || s.line.Text != "海。" {
		t.Fatal(s.options, s.line)
	}
	if s.frame.X <= previewSide || a.preview.clickAction(previewSide, s.frame.Y+10) != (previewAction{}) {
		t.Fatal("click in the side margin hit the stage", s.frame)
	}
	stageClick(tt, a, offsetRect(s.options[1].box, s.frame.X, s.frame.Y))
	if req := client.latest(); !slices.Equal(req.ChoicePath, []int{5}) || req.ExtraSteps != 1 {
		t.Fatal(req)
	}
	tt.SetPreferences(ui.Preferences{})
	r = stageJSON(t, `{"ok":true,"currentIndex":0,"items":[{"kind":"line","text":"船靠岸了，今夜可以回家了。"}],"stage":{"events":[]}}`)
	deliverStage(t, tt, client, r)
	if s.typing {
		t.Fatal("choosing an option isn't a next-line keypress")
	}
	tt.Key(0, ui.KeyEnter)
	r.Items = append(r.Items, coreItem{Kind: "line", Text: "第二盏灯也亮起来了。"})
	deliverStage(t, tt, client, r)
	tt.Advance(100 * time.Millisecond)
	if !s.typing || s.visible != 4 || s.caption.visible != 4 {
		t.Fatalf("typing=%v characters=%d", s.typing, s.visible)
	}
	before := client.latest()
	tt.Key(0, ui.KeySpace)
	if s.typing || s.visible != len([]rune(r.Items[1].Text)) || client.latest() != before {
		t.Fatal("space skipped a beat instead of revealing")
	}
	tt.Key(0, ui.KeyEnter)
	if client.latest().ExtraSteps != 3 {
		t.Fatal("enter did not advance")
	}
	r.Ended = true
	deliverStage(t, tt, client, r)
	if s.typing {
		t.Fatal("reaching the end retyped the last line")
	}
	tt.Key(0, ui.KeyEscape)
	if a.previewFocused || a.preview.active || client.latest().ExtraSteps != 0 {
		t.Fatal("escape did not freeze and return to the manuscript cursor")
	}
}
func TestStageBaselinesEditLanguageOpenAndStale(t *testing.T) {
	a, tt, c := stageLab(t)
	r := stageJSON(t, `{"ok":true,"locale":"zh","languages":["zh","ja"],"currentIndex":0,"items":[{"kind":"line","text":"海"}],"stage":{"events":[
	{"beat":1,"kind":"directive","name":"shake","positionalArgs":[0.3,1],"afterItem":0,"reached":true,"atCurrent":true}]}}`)
	deliverStage(t, tt, c, r)
	tt.SetPreferences(ui.Preferences{})
	if err := tt.Click("播放"); err != nil {
		t.Fatal(err)
	}
	a.setStageMode(true)
	tt.Frame()
	s := a.preview.stage
	if len(s.pulses) != 0 || !s.baseline.Active() {
		t.Fatal("switch replayed a shot")
	}
	a.preview.apply(r)
	tt.Frame()
	if len(s.pulses) != 0 {
		t.Fatal("same beat replayed")
	}
	r.Stage.Events[0].Positional[0] = .6
	a.preview.apply(r)
	tt.Frame()
	if len(s.pulses) != 1 || s.pulses[0].effect.Strength != .6 {
		t.Fatal("changed strength did not fire")
	}
	a.preview.apply(r)
	tt.Frame()
	if len(s.pulses) != 1 {
		t.Fatal("unchanged arguments replayed")
	}
	old := c.latest().ID
	a.applyPreviewAction(previewAction{locale: "ja"}, tt.Now())
	r.Locale, r.Items[0].Text = "ja", "海だ"
	r.Stage.Events[0].Positional[0] = .9
	r.ID = &old
	c.Accept(r)
	tt.Frame()
	if len(s.pulses) != 1 || s.baseline.Active() {
		t.Fatal("stale reply changed baseline")
	}
	deliverStage(t, tt, c, r)
	if len(s.pulses) != 1 || !s.baseline.Active() {
		t.Fatal("language change replayed a shot")
	}
	a.replaceDocument(a.doc, 0, false)
	tt.Frame()
	deliverStage(t, tt, c, r)
	if next := a.preview.stage; next == s || len(next.pulses) != 0 || !next.baseline.Active() {
		t.Fatal("opening identical text must establish a new baseline")
	}
}
func TestStageReloadsAssetsWithoutCoreReply(t *testing.T) {
	a, tt, client := stageLab(t)
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyBackslash)
	a.doc.Editor = ktory.NewEditor("#.bg(sea)")
	tt.Frame()
	tt.Advance(previewEditDelay + time.Millisecond)
	r := stageJSON(t, `{"ok":true,"currentIndex":-1,"stage":{"events":[{"kind":"directive","name":"bg","positionalArgs":["sea"],"lineNumber":8,"afterItem":-1,"reached":true}]}}`)
	deliverStage(t, tt, client, r)
	s := a.preview.stage
	if s.caption.item != nil || s.summary != messages().StageMissingAssets(1) {
		t.Fatal(s.summary)
	}
	dir := filepath.Dir(a.doc.Path)
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	bg := filepath.Join(dir, "backgrounds", "sea.png")
	if err := os.Mkdir(filepath.Dir(bg), 0700); err != nil {
		t.Fatal(err)
	}
	write(bg, stageFixture(t, "sea.png"))
	tt.Advance(time.Second)
	waitStageFrame(t, tt, func() bool { return s.layers[0].target.bitmap != nil })
	first := s.layers[0].target.bitmap
	write(bg, []byte("broken image"))
	tt.Advance(time.Second)
	waitStageFrame(t, tt, func() bool { return strings.Contains(s.summary, "无法读取") })
	write(bg, stageFixture(t, "sea.png"))
	tt.Advance(time.Second)
	waitStageFrame(t, tt, func() bool { return s.layers[0].target.bitmap != nil && s.layers[0].target.bitmap != first })

}

func TestStageResizeReusesBackground(t *testing.T) {
	a, tt, client := stageLab(t)
	a.setStageMode(true)
	writeStageBackground(t, a, "sea", color.RGBA{R: 20, G: 80, B: 100, A: 255})
	a.doc.Editor = ktory.NewEditor("#.bg(sea)")
	tt.Frame()
	tt.Advance(previewEditDelay + time.Millisecond)
	deliverStage(t, tt, client, stageJSON(t, `{"ok":true,"currentIndex":-1,"stage":{"events":[{"kind":"directive","name":"bg","positionalArgs":["sea"],"lineNumber":1,"afterItem":-1,"reached":true}]}}`))
	s := a.preview.stage
	waitStageFrame(t, tt, func() bool { return s.layers[0].target.bitmap != nil })
	original := s.layers[0].target.bitmap
	entries := len(s.assets.cache)
	initialFrame := s.frame
	for _, width := range []int{1300, 1460, 1560, 1300} {
		tt.SetSize(width, 960)
		tt.Advance(time.Second / 60)
		if a.preview.stage != s || s.layers[0].target.bitmap != original || len(s.assets.cache) != entries {
			t.Fatal("live resize replaced or decoded the displayed picture")
		}
	}
	if s.frame == initialFrame {
		t.Fatal("stage frame did not follow the window")
	}
	// The larger size is only requested after the final size is stable.
	tt.Advance(windowResizeQuiet)
	waitStageFrame(t, tt, func() bool { return s.layers[0].target.bitmap != original })
	larger := s.layers[0].target.bitmap
	entries = len(s.assets.cache)
	if larger == nil {
		t.Fatal("settled stage lost its image")
	}
	tt.SetSize(1200, 960)
	tt.Advance(windowResizeQuiet + time.Second/60)
	if s.layers[0].target.bitmap != larger || len(s.assets.cache) != entries {
		t.Fatal("shrinking requested or substituted another background")
	}
}

func TestStageResizeScalesCaptionAndChoice(t *testing.T) {
	a, tt, client := stageLab(t)
	a.setStageMode(true)
	deliverStage(t, tt, client, stageJSON(t, `{"ok":true,"locale":"zh","currentIndex":1,"items":[
		{"kind":"line","speakerName":"薄明","text":"去灯塔吧。"},
		{"kind":"choice","pending":true,"options":[{"text":"海边","canSelect":true,"lineNumber":7}]}
	]}`))
	tt.Advance(time.Second)
	s := a.preview.stage
	caption, option, ref := s.caption.body.layout, s.options[0].main.layout, s.overlayFrame
	tt.SetSize(1400, 960)
	tt.Advance(time.Second / 60)
	if s.frame.W == ref.W || s.overlayFrame != ref || s.caption.body.layout != caption || s.options[0].main.layout != option {
		t.Fatal("stage resize did not reuse the caption and choice layout")
	}
	b := s.options[0].box
	sx, sy := s.overlayScale()
	x := s.frame.X + sx*(b.X+b.W/2)
	y := s.frame.Y + sy*(b.Y+b.H/2-s.optionScroll+float32(s.optionsOffset.Value)) - s.scroll
	if action := s.action(&a.preview, x, y); action.choiceLine != 7 {
		t.Fatalf("scaled choice hit test returned %+v", action)
	}
	tt.Advance(windowResizeQuiet)
	if s.overlayFrame.W != s.frame.W || s.overlayFrame.H != s.frame.H || s.caption.body.layout == caption || s.options[0].main.layout == option {
		t.Fatal("stage did not restore exact-size overlay layout after resize")
	}
}

func writeStageBackground(t *testing.T, a *lab, id string, ink color.RGBA) {
	t.Helper()
	dir := filepath.Join(filepath.Dir(a.doc.Path), "backgrounds")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 320, 80))
	draw.Draw(img, img.Bounds(), image.NewUniform(ink), image.Point{}, draw.Src)
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id+".png"), data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestStageBackgroundTransitionFrames(t *testing.T) {
	a, tt, client := stageLab(t)
	a.setStageMode(true)
	tt.SetPreferences(ui.Preferences{})
	oldInk, newInk := color.RGBA{R: 240, A: 255}, color.RGBA{B: 240, A: 255}
	writeStageBackground(t, a, "old", oldInk)
	writeStageBackground(t, a, "new", newInk)
	tt.Frame()
	transition := stageJSON(t, `{"ok":true,"currentIndex":-1,"stopLine":3,"stage":{"events":[
		{"beat":0,"kind":"directive","name":"bg","positionalArgs":["old"],"afterItem":-1,"reached":true},
		{"beat":0,"kind":"directive","name":"portrait","positionalArgs":["a","right"],"afterItem":-1,"reached":true},
		{"beat":1,"kind":"directive","name":"bgPan","positionalArgs":["left",2],"afterItem":-1,"reached":true},
		{"beat":2,"kind":"directive","name":"bg","positionalArgs":["new"],"namedArgs":{"transition":"black"},"afterItem":-1,"reached":true,"atCurrent":true},
		{"beat":2,"kind":"directive","name":"portrait","positionalArgs":["b","right"],"afterItem":-1,"reached":true,"atCurrent":true}]}}`)
	old := transition
	old.StopLine = new(2)
	old.Stage = &coreStage{Events: transition.Stage.Events[:3]}
	deliverStage(t, tt, client, old)
	s := a.preview.stage
	waitStageFrame(t, tt, func() bool { return s.layers[0].target.bitmap != nil })
	deliverStage(t, tt, client, transition)
	waitStageFrame(t, tt, func() bool { return s.layers[0].target.bitmap != nil })
	sample := func(x float32) color.RGBA {
		px := int(a.editorWidth + dividerWidth + s.frame.X + x*s.frame.W)
		return tt.Image().RGBAAt(px, int(s.frame.Y+s.frame.H*.025))
	}
	if sample(.2) != newInk || s.layers[3].target.id != "b" || !s.backgroundAt.IsZero() {
		t.Fatal("frozen beat did not show the completed stage")
	}
	timingClick(t, tt, "播放")
	seek := func(elapsed time.Duration) {
		t.Helper()
		tt.Advance(a.preview.backgroundAt.Add(elapsed).Sub(tt.Now()))
		tt.Frame()
	}
	seek(250 * time.Millisecond)
	pixel := sample(.2)
	if pixel.R < 100 || pixel.R > 180 || pixel.B > 3 || s.layers[0].target.id != "old" || s.layers[3].target.id != "a" {
		t.Fatal("quarterway through black", pixel, s.layers[0].target.id, s.layers[3].target.id)
	}
	seek(500 * time.Millisecond)
	if sample(.2) != (color.RGBA{A: 255}) || s.layers[0].target.id != "new" || s.layers[3].target.id != "b" ||
		len(s.layers[3].sprites) != 1 || s.layers[3].sprites[0].alpha(s.now) != 1 {
		t.Fatal("full cover did not swap the scenery", sample(.2), s.layers[0], s.layers[3])
	}
	seek(750 * time.Millisecond)
	pixel = sample(.2)
	if pixel.B < 100 || pixel.B > 180 || pixel.R > 3 {
		t.Fatal("black did not lift off the new background", pixel)
	}
	seek(time.Second)
	if sample(.2) != newInk || !s.backgroundAt.IsZero() {
		t.Fatal("black persisted after the transition", sample(.2))
	}

	a.applyPreviewAction(previewAction{advance: true}, tt.Now())
	deliverStage(t, tt, client, old)
	pan := s.layers[0].sprites[0].pan
	tt.Advance(300 * time.Millisecond)
	a.applyPreviewAction(previewAction{advance: true}, tt.Now())
	transition.Stage.Events[3].Named["transition"] = "wipe"
	deliverStage(t, tt, client, transition)
	seek(500 * time.Millisecond)
	if left, edge, right := sample(.2), sample(.5), sample(.8); left != newInk || right != oldInk ||
		edge.R < 70 || edge.R > 170 || edge.B < 70 || edge.B > 170 {
		t.Fatal("wipe did not reveal the left half with a soft edge", left, edge, right)
	}
	if outgoing := s.outgoing.sprites[0].pan; outgoing != pan || s.layers[0].sprites[0].pan.pan != (stagePan{}) {
		t.Fatal("wipe changed the outgoing pan or carried it to the new background", outgoing, pan, s.layers[0].sprites[0].pan)
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if sample(.8) != newInk || !s.backgroundAt.IsZero() {
		t.Fatal("reduced motion did not complete the transition", sample(.8))
	}

	tt.SetPreferences(ui.Preferences{})
	a.applyPreviewAction(previewAction{advance: true}, tt.Now())
	clear := stageJSON(t, `{"ok":true,"currentIndex":-1,"stopLine":4,"stage":{"events":[
		{"beat":0,"kind":"directive","name":"bg","positionalArgs":["new"],"afterItem":-1,"reached":true},
		{"beat":1,"kind":"directive","name":"bg","positionalArgs":["none"],"namedArgs":{"transition":"white"},"afterItem":-1,"reached":true,"atCurrent":true}]}}`)
	deliverStage(t, tt, client, clear)
	seek(500 * time.Millisecond)
	if sample(.2) != (color.RGBA{R: 255, G: 255, B: 255, A: 255}) || s.layers[0].target.id != "" {
		t.Fatal("white did not cover the stage and clear the background", sample(.2))
	}
	stageClick(tt, a, s.frame)
	tt.Frame()
	if sample(.2) != (color.RGBA{R: 14, G: 13, B: 12, A: 255}) || !s.backgroundAt.IsZero() {
		t.Fatal("manual continuation did not finish the white transition", sample(.2))
	}
	cut := clear
	cut.StopLine = new(5)
	cut.Stage = &coreStage{Events: slices.Clone(clear.Stage.Events)}
	cut.Stage.Events[1].Positional = []any{"old", 0.0}
	deliverStage(t, tt, client, cut)
	if sample(.2) != oldInk || !s.backgroundAt.IsZero() {
		t.Fatal("a zero-second transition did not cut to the new background", sample(.2))
	}
}

func TestStageBackgroundClearFramesAndTiming(t *testing.T) {
	for _, tc := range []struct {
		name            string
		frozen, reduced bool
		seconds         float64
	}{
		{"active arrival", false, false, 1.5},
		{"play from frozen", true, false, 1.5},
		{"reduced motion", false, true, 1.5},
		{"zero seconds", false, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt, client := stageLab(t)
			a.setStageMode(true)
			tt.SetPreferences(ui.Preferences{ReduceMotion: tc.reduced})
			oldInk := color.RGBA{R: 240, A: 255}
			writeStageBackground(t, a, "old", oldInk)
			tt.Frame()
			old := stageJSON(t, `{"ok":true,"currentIndex":-1,"stopLine":1,"stage":{"events":[
				{"beat":0,"kind":"directive","name":"bg","positionalArgs":["old"],"afterItem":-1,"reached":true},
				{"beat":0,"kind":"directive","name":"bgPan","positionalArgs":["left"],"afterItem":-1,"reached":true},
				{"beat":0,"kind":"directive","name":"portrait","positionalArgs":["a","right"],"afterItem":-1,"reached":true}]}}`)
			deliverStage(t, tt, client, old)
			s := a.preview.stage
			waitStageFrame(t, tt, func() bool { return s.layers[0].target.bitmap != nil })
			sample := func() color.RGBA {
				return tt.Image().RGBAAt(int(a.editorWidth+dividerWidth+s.frame.X+.2*s.frame.W), int(s.frame.Y+.025*s.frame.H))
			}
			if sample() != oldInk {
				t.Fatal("old background was not painted", sample())
			}
			if !tc.frozen {
				a.applyPreviewAction(previewAction{advance: true}, tt.Now())
			}
			request := client.latest()
			clear := old
			clear.StopLine = new(2)
			clear.Timing = &coreTiming{Kind: "directive", AutoAdvance: new(0.0)}
			clear.Stage = &coreStage{Events: append(slices.Clone(old.Stage.Events), stageEvent{
				Beat: 1, Kind: "directive", Name: "bgClear", Named: map[string]any{"seconds": tc.seconds}, AfterItem: -1, Reached: true, AtCurrent: true,
			})}
			deliverStage(t, tt, client, clear)
			empty := color.RGBA{R: 14, G: 13, B: 12, A: 255}
			if tc.frozen {
				if sample() != empty || !s.backgroundAt.IsZero() || client.latest() != request {
					t.Fatal("frozen clear should be immediate and hold the beat", sample(), client.latest())
				}
				timingClick(t, tt, "播放")
			}
			if tc.seconds > 0 && !tc.reduced {
				start := a.preview.backgroundAt
				seek := func(elapsed time.Duration) {
					tt.Advance(start.Add(elapsed).Sub(tt.Now()))
					tt.Frame()
				}
				if start.IsZero() || sample() != oldInk {
					t.Fatal("clear did not start from the old background", start, sample())
				}
				seek(750 * time.Millisecond)
				if pixel := sample(); pixel.R < 120 || pixel.R > 135 || pixel.G > 9 || pixel.B > 9 {
					t.Fatal("old background was not half transparent", pixel)
				}
				seek(1499 * time.Millisecond)
				if client.latest() != request {
					t.Fatal("clear advanced before the fade finished", client.latest())
				}
				seek(1500 * time.Millisecond)
			}
			if sample() != empty || s.layers[0].target.id != "" || len(s.outgoing.sprites) != 0 || !s.backgroundAt.IsZero() || s.layers[3].target.id != "a" {
				t.Fatal("clear did not leave an empty background and keep the portrait", sample(), s.layers[0], s.layers[3])
			}
			if client.latest().ExtraSteps != request.ExtraSteps+1 {
				t.Fatal("did not advance when the clear finished", client.latest())
			}
		})
	}
}

func TestStageEndingFrames(t *testing.T) {
	for _, tc := range []struct {
		name, play string
		reduced    bool
	}{
		{"play from frozen", "播放", false},
		{"play from start", "从头播放", false},
		{"frozen", "", false},
		{"reduced motion", "播放", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt, client := stageLab(t)
			a.setStageMode(true)
			tt.SetPreferences(ui.Preferences{ReduceMotion: tc.reduced})
			oldInk := color.RGBA{R: 240, A: 255}
			writeStageBackground(t, a, "old", oldInk)
			tt.Frame()
			scene := stageJSON(t, `{"ok":true,"locale":"zh","currentIndex":1,"items":[
				{"kind":"line","text":"最后一句","lineNumber":1},
				{"kind":"choice","options":[{"text":"离开","chosen":true}],"lineNumber":2}],"stage":{"events":[
				{"beat":0,"kind":"line","name":"bg","positionalArgs":["old"],"itemIndex":0,"afterItem":-1,"reached":true},
				{"beat":0,"kind":"line","name":"portrait","positionalArgs":["a","right"],"itemIndex":0,"afterItem":-1,"reached":true}]}}`)
			if tc.play == "从头播放" {
				timingClick(t, tt, tc.play)
			}
			deliverStage(t, tt, client, scene)
			s := a.preview.stage
			waitStageFrame(t, tt, func() bool { return s.layers[0].target.bitmap != nil })
			if tc.play == "播放" {
				timingClick(t, tt, tc.play)
			}
			if tc.play != "" {
				a.applyPreviewAction(previewAction{advance: true}, tt.Now())
				tt.Advance(300 * time.Millisecond)
			}
			x := int(a.editorWidth + dividerWidth + s.frame.X)
			y := int(s.frame.Y)
			bounds := image.Rect(x+10, y+10, x+int(s.frame.W)-10, y+int(s.frame.H)-10)
			frame := func() *image.RGBA {
				im := image.NewRGBA(bounds)
				draw.Draw(im, bounds, tt.Image(), bounds.Min, draw.Src)
				return im
			}
			peak := func(im *image.RGBA) uint8 {
				var value uint8
				for i := 0; i < len(im.Pix); i += 4 {
					value = max(value, im.Pix[i], im.Pix[i+1], im.Pix[i+2])
				}
				return value
			}
			if s.caption.item == nil || len(s.options) != 1 || s.layers[3].target.id != "a" || frame().RGBAAt(x+10, y+10) != oldInk {
				t.Fatal("scene needs a background, portrait, dialogue and choice")
			}
			end := scene
			end.Ended = true
			deliverStage(t, tt, client, end)
			first := frame()
			if tc.play == "" || tc.reduced {
				tt.Advance(3 * time.Second)
				tt.Frame()
				if brightness := peak(first); brightness == 0 || brightness > 160 ||
					first.RGBAAt(x+10, y+10) != (color.RGBA{A: 255}) || !bytes.Equal(first.Pix, frame().Pix) {
					t.Fatal("first frame should show the fully visible title on black", first.RGBAAt(x+10, y+10), brightness)
				}
				return
			}

			start := tt.Now()
			seek := func(elapsed time.Duration) *image.RGBA {
				tt.Advance(start.Add(elapsed).Sub(tt.Now()))
				tt.Frame()
				return frame()
			}
			quarter := seek(300*time.Millisecond).RGBAAt(x+10, y+10)
			if quarter.R < 200 || quarter.R > 204 {
				t.Fatal("ending fade did not ease in", quarter)
			}
			half := seek(600 * time.Millisecond)
			for i, original := range first.Pix {
				if delta := int(original) - 2*int(half.Pix[i]); i%4 != 3 && (delta < -2 || delta > 2) {
					t.Fatalf("stage pixel channel %d at 0.6s = %d, want half of %d", i, half.Pix[i], original)
				}
			}
			for _, at := range []time.Duration{1200 * time.Millisecond, 1350 * time.Millisecond, 1500 * time.Millisecond} {
				if brightness := peak(seek(at)); brightness != 0 {
					t.Fatalf("stage at %v should be pure black, brightest channel = %d", at, brightness)
				}
			}
			midTitle := seek(1800 * time.Millisecond)
			fullTitle := seek(2100 * time.Millisecond)
			if mid, full := int(peak(midTitle)), int(peak(fullTitle)); mid == 0 || full <= mid || full > 160 || 2*mid < full-2 || 2*mid > full+2 {
				t.Fatal("title should fade in over the black stage", mid, full)
			}
			if !bytes.Equal(fullTitle.Pix, seek(3*time.Second).Pix) {
				t.Fatal("ending did not stay visible")
			}
			timingClick(t, tt, "从头播放")
			if a.preview.ended || !a.preview.active || !a.preview.endingAt.IsZero() || frame().RGBAAt(x+10, y+10) != (color.RGBA{R: 14, G: 13, B: 12, A: 255}) {
				t.Fatal("restarting from the ending should clear the black stage")
			}
		})
	}
}

func waitStageFrame(t *testing.T, tt *ui.Tester, ready func() bool) {
	t.Helper()
	end := time.Now().Add(4 * time.Second)
	for !ready() {
		if time.Now().After(end) {
			t.Fatal("stage decoder did not finish")
		}
		time.Sleep(time.Millisecond)
		tt.Advance(time.Second / 60)
	}
}

func TestStageSampleStreamsAndPortraits(t *testing.T) {
	a, tt, c := stageLab(t)
	a.doc.Path = filepath.Join("..", "..", "samples", "phosphorescence", "phosphorescence.ktr")
	a.stageMuted = true
	a.setStageMode(true)
	r := stageJSON(t, `{"ok":true,"currentIndex":0,"items":[{"kind":"line","speakerId":"phos","speakerName":"磷光","text":"你好。"}],"stage":{"events":[
	{"beat":0,"kind":"directive","name":"playBgm","positionalArgs":["phosphorescence.mp3",0.6,true],"afterItem":-1,"reached":true},
	{"beat":1,"kind":"line","name":"portrait","positionalArgs":["phos","right"],"itemIndex":0,"afterItem":-1,"reached":true}]}}`)
	r.Stage.Events = append(r.Stage.Events, stageEvent{Beat: 2, Kind: "directive", AfterItem: 0, Name: "bg", Positional: []any{"cliff"}, Reached: true},
		stageEvent{Beat: 2, Kind: "directive", AfterItem: 0, Name: "bgPan", Positional: []any{"down"}, Reached: true})
	deliverStage(t, tt, c, r)
	s := a.preview.stage
	waitStageFrame(t, tt, func() bool {
		return s.audio.voice.player != nil && s.layers[3].target.bitmap != nil && s.layers[0].target.bitmap != nil
	})
	bg := s.layers[0].target.bitmap
	bw, bh := bg.Size()
	if bw < int(s.frame.W) || bh <= int(2*s.frame.H) {
		t.Fatalf("cliff decode %dx%d for frame %v", bw, bh, s.frame)
	}
	imageSample := func() []byte {
		img := tt.Image()
		x, y := int(a.editorWidth+dividerWidth+s.frame.X+10), int(s.frame.Y+s.frame.H*.25)
		offset := img.PixOffset(x, y)
		return slices.Clone(img.Pix[offset : offset+160])
	}
	startPixels := imageSample()
	tt.SetPreferences(ui.Preferences{})
	player := s.audio.voice.player
	if a.preview.active || player.Playing() || s.musicLabel() == "" || s.typing {
		t.Fatal("initial stage is not showing the frozen beat")
	}
	tt.Advance(500 * time.Millisecond)
	if !slices.Equal(startPixels, imageSample()) {
		t.Fatal("cliff crop moved while initially frozen")
	}
	if err := tt.Click("播放"); err != nil {
		t.Fatal(err)
	}
	start := s.layers[0].sprites[0].pan.started
	tt.Advance(500 * time.Millisecond)
	if slices.Equal(startPixels, imageSample()) {
		t.Fatal("cliff crop did not move on screen")
	}
	player.Seek(2 * time.Second)
	if err := tt.Click("暂停"); err != nil {
		t.Fatal(err)
	}
	stillPixels := imageSample()
	tt.Advance(time.Second)
	if a.preview.active || player.Playing() || player.Position() < 2*time.Second || !slices.Equal(stillPixels, imageSample()) {
		t.Fatal("pause changed the crop or playback position")
	}
	if err := tt.Click("播放"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(100 * time.Millisecond)
	if slices.Equal(stillPixels, imageSample()) || player.Position() < 2*time.Second {
		t.Fatal("play did not resume the crop and music")
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if !slices.Equal(startPixels, imageSample()) {
		t.Fatal("reduced motion did not restore the starting crop")
	}
	if !player.Playing() || !player.Loop() || player.Volume() != 0 || s.summary != "" {
		t.Fatal("stream or stage assets unavailable", s.summary)
	}
	r.Stage.Events[0].Positional = []any{"phosphorescence.mp3", .4, false}
	r.Stage.Events[1].Positional = []any{"hakumei", "left"}
	a.preview.apply(r)
	tt.Frame()
	waitStageFrame(t, tt, func() bool { return s.layers[1].target.bitmap != nil })
	if s.layers[0].sprites[0].pan.started != start || s.audio.voice.player != player || player.Loop() || s.audio.goal.Volume != .4 || s.layers[3].target.id != "" {
		t.Fatal("same track restarted or failed to update")
	}
	r.Stage.Events = append(r.Stage.Events, stageEvent{Beat: 2, Kind: "directive", Name: "pauseBgm", AfterItem: 0, Reached: true})
	a.preview.apply(r)
	tt.Frame()
	if player.Playing() {
		t.Fatal("pause did not stop the playback clock")
	}
	r.Stage.Events = r.Stage.Events[:4]
	a.preview.apply(r)
	tt.Frame()
	if !player.Playing() || s.audio.voice.player != player {
		t.Fatal("resume replaced the stream")
	}
	if err := tt.Click("暂停"); err != nil {
		t.Fatal(err)
	}
	tt.SetPreferences(ui.Preferences{})
	r.Stage.Events[3].Positional = []any{"up"}
	a.preview.apply(r)
	tt.Frame()
	newPan := s.layers[0].sprites[0].pan
	got, _ := newPan.crop(s.frame, float32(bw), float32(bh), s.now, false)
	want, _ := backgroundCrop(s.frame, float32(bw), float32(bh), stagePan{Direction: "up", Seconds: 40}, 0, false)
	tt.Advance(time.Second)
	still, _ := s.layers[0].sprites[0].pan.crop(s.frame, float32(bw), float32(bh), s.now, false)
	if got != want || still != want {
		t.Fatal("a new pan did not stay at its starting crop while frozen", got, still, want)
	}
	a.setStageMode(false)
	if player.Playing() || s.audio.voice.player != nil {
		t.Fatal("leaving stage did not close the stream")
	}
}
func TestStageSoundCacheAndScale(t *testing.T) {
	var a stageAssets
	defer func() {
		if a.cancel != nil {
			a.cancel()
		}
	}()
	dir := filepath.Join("..", "..", "testdata", "stage")
	for _, test := range []struct{ name, kind string }{{"sea.png", "portrait"}, {"wave.wav", "sound"}} {
		key := stageAssetKey{existingStageFile(filepath.Join(dir, test.name)), test.kind, 4, 2}
		a.get(key)
		entry := a.cache[key]
		select {
		case <-entry.done:
		case <-time.After(4 * time.Second):
			t.Fatal("asset timeout")
		}
		cached, ready := a.get(key)
		if !ready || cached != entry || entry.err != nil {
			t.Fatal(ready, entry.err)
		}
		if test.kind == "portrait" {
			if w, h := entry.image.Size(); w != 4 || h != 2 {
				t.Fatalf("decode bounds %dx%d", w, h)
			}
		} else if entry.sound.Duration() != 50*time.Millisecond {
			t.Fatal(entry.sound.Duration())
		}
	}
	// The same registered codecs are used by streaming music and memory sounds.
	raw, err := os.ReadFile(filepath.Join(dir, "tone.ogg"))
	if err != nil {
		t.Fatal(err)
	}
	sound, err := audio.DecodeSound(raw)
	if err != nil || sound.Duration() <= 0 {
		t.Fatal(err)
	}
	stream, err := audio.OpenStream(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	stream.Close()
}

func TestStagePerformanceEditFreezesCurrentEffects(t *testing.T) {
	a, tt, c := stageLab(t)
	a.setStageMode(true)
	tt.Key(ui.Ctrl, ui.Key2)
	place(t, a, tt, 0, ktory.BodyField, -1)
	base := stageJSON(t, `{"ok":true,"currentIndex":0,"items":[{"kind":"line","text":"海。","lineNumber":1}],"stage":{"events":[]}}`)
	deliverStage(t, tt, c, base)
	tt.SetPreferences(ui.Preferences{})
	tt.Key(0, ui.KeyEnter)
	tt.Type("#.shake(0.3)")
	tt.Advance(previewEditDelay + time.Millisecond)
	if req := c.latest(); req == nil || req.TargetLine != 2 || !strings.Contains(req.Text, "#.shake(0.3)") {
		t.Fatalf("directive target = %+v", req)
	}
	s := a.preview.stage
	r := stageJSON(t, `{"ok":true,"currentIndex":0,"items":[{"kind":"line","text":"海。","lineNumber":1}],"stage":{"events":[
	{"beat":1,"kind":"directive","name":"shake","positionalArgs":[0.3],"afterItem":0,"lineNumber":2,"reached":true,"atCurrent":true}]}}`)
	deliverStage(t, tt, c, r)
	if a.preview.active || len(s.pulses) != 0 || s.typing {
		t.Fatal(s.pulses, s.typing)
	}
	if err := tt.Click("播放"); err != nil {
		t.Fatal(err)
	}
	if len(s.pulses) != 1 || s.pulses[0].effect.Strength != .3 || s.typing {
		t.Fatal("playing did not fire the current shake once", s.pulses, s.typing)
	}
	tt.Key(0, ui.KeyLeft)
	tt.Key(0, ui.KeyBackspace)
	tt.Type("6")
	tt.Advance(previewEditDelay + time.Millisecond)
	if req := c.latest(); req == nil || !strings.Contains(req.Text, "#.shake(0.6)") {
		t.Fatalf("edited target = %+v", req)
	}
	r.Stage.Events[0].Positional[0] = .6
	deliverStage(t, tt, c, r)
	if a.preview.active || len(s.pulses) != 0 || s.visible != len(s.runes) {
		t.Fatal("manuscript editing left the stage active", s.pulses)
	}
	// A parse failure retains the last valid scene and its shot baseline.
	if len(s.target.Shots) != 1 || !s.baseline.Active() {
		t.Fatal("edited stage has no shot baseline")
	}
	shot := s.target.Shots[0]
	baseline := s.baseline.Count(shot)
	a.preview.apply(stageJSON(t, `{"ok":false,"stage":null,"error":{"line":2,"message":"缺少右括号"}}`))
	tt.Frame()
	if !a.preview.errorBar.active || s.line.Text != "海。" || s.baseline.Count(shot) != baseline {
		t.Fatal("error discarded stage")
	}
}

func TestStageSoundWarmupAndTransitions(t *testing.T) {
	a, tt, c := stageLab(t)
	dir := filepath.Join(filepath.Dir(a.doc.Path), "audio")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "wave.wav")
	if err := os.WriteFile(path, stageFixture(t, "wave.wav"), 0600); err != nil {
		t.Fatal(err)
	}
	a.setStageMode(true)
	r := stageJSON(t, `{"ok":true,"currentIndex":0,"items":[{"kind":"line","text":"海"}],"stage":{"events":[
	{"beat":1,"kind":"directive","afterItem":0,"name":"playSe","positionalArgs":["wave",0],"reached":false,"atCurrent":false}]}}`)
	deliverStage(t, tt, c, r)
	s := a.preview.stage
	key := stageAssetKey{file: existingStageFile(path), kind: "sound"}
	entry := s.assets.cache[key]
	if entry == nil {
		t.Fatal("lookahead did not preload sound")
	}
	select {
	case <-entry.done:
	case <-time.After(4 * time.Second):
		t.Fatal("sound decode timeout")
	}
	if len(s.audio.sounds) != 0 || entry.sound == nil || s.summary != "" {
		t.Fatal("lookahead played or reported a sound")
	}
	r.Stage.Events[0].Reached, r.Stage.Events[0].AtCurrent = true, true
	a.preview.apply(r)
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	if len(s.pending) != 0 || len(s.audio.sounds) != 0 {
		t.Fatal("the current sound was queued or played while frozen")
	}
	if err := tt.Click("播放"); err != nil {
		t.Fatal(err)
	}
	if len(s.audio.sounds) != 1 || s.audio.sounds[0].Volume() != 0 || s.assets.cache[key] != entry {
		t.Fatal("current sound did not use cached clip")
	}
	player := s.audio.sounds[0]
	a.preview.apply(r)
	tt.Frame()
	if len(s.audio.sounds) > 1 || len(s.audio.sounds) == 1 && s.audio.sounds[0] != player {
		t.Fatal("same sound replayed")
	}
	a.setStageMode(false)
	if player.Playing() {
		t.Fatal("sound survived mode change")
	}

	var layer stageLayer
	now := tt.Now()
	layer.change(now, stagePicture{id: "left"}, false, 0, stagePlacement{Scale: 100}, false, false)
	if len(layer.sprites) != 1 || layer.sprites[0].rise != portraitRise || layer.sprites[0].alpha(now) != 0 || layer.sprites[0].alpha(now.Add(300*time.Millisecond)) != 1 {
		t.Fatal(layer)
	}
	now = now.Add(time.Second)
	layer.change(now, stagePicture{id: "center"}, false, 0, stagePlacement{Scale: 100}, false, false)
	if len(layer.sprites) != 2 || layer.sprites[0].alpha(now.Add(150*time.Millisecond)) != 0 || layer.sprites[1].alpha(now) != 0 || layer.sprites[1].alpha(now.Add(75*time.Millisecond)) != .5 {
		t.Fatal("portrait overlap", layer)
	}
	layer.change(now.Add(time.Second), stagePicture{id: "center"}, false, 0, stagePlacement{Scale: 100}, false, false)
	if len(layer.sprites) != 1 {
		t.Fatal("exited sprite was retained")
	}
}

func TestStageCaptionAndChoiceMeasurements(t *testing.T) {
	a, tt, c := stageLab(t)
	a.previewFraction = 1016. / 2048
	tt.SetSize(2048, 890)
	a.setStageMode(true)
	r := stageJSON(t, `{"ok":true,"locale":"zh","currentIndex":1,"items":[
	{"kind":"line","speakerName":"白夜","text":""},
	{"kind":"choice","pending":true,"options":[{"text":"海边","canSelect":true},{"text":"灯塔","canSelect":true}]}]}`)
	r.Items[0].Text = strings.Repeat("海", 100)
	for _, showSecondary := range []bool{false, true} {
		if showSecondary {
			// Section-level secondary text is independent of the toolbar toggle.
			r.Items = slices.Clone(r.Items)
			r.Items[0].SecondaryText = new(strings.Repeat("Tower ", 90))
			r.Items[1].Options = slices.Clone(r.Items[1].Options)
			r.Items[1].Options[1].SecondaryText = new("Tower")
		}
		deliverStage(t, tt, c, r)
		s := a.preview.stage
		cap := s.caption
		lines := cap.body.layout.Lines()
		bgH, nameY, buttonH := float32(227), float32(373), float32(38)
		if showSecondary {
			bgH, nameY, buttonH = 281, 321, 51
		}
		if s.frame.W != 960 || s.frame.H != 540 || cap.box != (ui.Rect{Y: 540 - bgH, W: 960, H: bgH}) ||
			cap.name.box.X != 115 || cap.name.box.Y != nameY || cap.body.box.X != 115 || cap.body.box.Y != nameY+27 || cap.bodyClip.W != 730 ||
			!nearStage(cap.size, 18.36) || len(lines) != 3 || !nearStage(lines[1].Baseline-lines[0].Baseline, 18.36*1.72) || cap.bodyScroll != 0 {
			t.Fatal(showSecondary, s.frame, cap, lines)
		}
		if showSecondary && (len(cap.secondary.layout.Lines()) != 2 || cap.secondary.box.X != 115 || !nearStage(cap.secondary.box.Y, cap.body.box.Y+cap.bodyClip.H+8)) {
			t.Fatal(cap.secondary)
		}
		if !showSecondary && cap.secondary.layout != nil {
			t.Fatal(cap.secondary)
		}
		b, sub := s.options[0], s.options[1]
		if (sub.secondary.layout != nil) != showSecondary || b.box.W != 422 || b.box.H != buttonH || sub.box.H != buttonH || sub.box.Y-(b.box.Y+b.box.H) != 11 ||
			!nearStage(b.main.box.X*2+b.main.box.W, b.box.W) || !nearStage(b.main.box.Y*2+b.main.box.H, b.box.H) ||
			!nearStage(b.box.Y, cap.box.Y-sub.box.Y-sub.box.H) {
			t.Fatal(s.options)
		}
		img := tt.Image()
		ox, oy := int(a.editorWidth+dividerWidth+s.frame.X+cap.body.box.X), int(s.frame.Y+cap.body.box.Y)
		for _, line := range lines {
			ink := false
			for y := int(line.Rect.Y); y < int(line.Rect.Y+line.Rect.H); y++ {
				for x := 0; x < 22; x++ {
					if img.RGBAAt(ox+x, oy+y).R > 150 {
						ink = true
					}
				}
			}
			if !ink {
				t.Fatal("clipped body line", showSecondary, line)
			}
		}
	}
	s := a.preview.stage
	old := s.caption
	a.previewFraction = 536. / 1152
	tt.SetSize(1152, 640)
	tt.SetScale(2)
	tt.Frame()
	hi := s.caption
	if hi.height*2 != 540 || !nearStage(hi.size*2, old.size) || hi.body.box.X*2 != old.body.box.X || hi.name.box.Y*2 != old.name.box.Y || hi.box.H*2 != old.box.H || len(hi.body.layout.Lines()) != 3 {
		t.Fatal(hi)
	}
	r.Items = slices.Clone(r.Items)
	r.Items[0].Text += strings.Repeat("灯", 160)
	r.Items[0].SpeakerName = nil
	a.preview.apply(r)
	tt.Frame()
	cap := s.caption
	lines := cap.body.layout.Lines()
	if cap.bodyScroll <= 0 || cap.bodyScroll != lines[len(lines)-3].Rect.Y || cap.name.layout != nil || cap.bodyClip.X != hi.bodyClip.X || cap.bodyClip.Y != hi.bodyClip.Y || !nearStage(cap.bodyClip.H, hi.bodyClip.H) {
		t.Fatal(cap, hi)
	}
	a.previewFraction = .38
	tt.SetSize(1000, 600)
	tt.SetScale(1)
	tt.Frame()
	cap = s.caption
	lines = cap.body.layout.Lines()
	if cap.size != 12 || cap.bodyScroll != lines[len(lines)-2].Rect.Y || cap.secondary.box.Y+cap.secondary.box.H > cap.height {
		t.Fatal("minimum-width stage clipped its latest line", cap)
	}
}

func TestPreviewCirclesAndPopups(t *testing.T) {
	a, tt, c := stageLab(t)
	a.previewFraction = .55
	tt.SetSize(1800, 680)
	tt.SetTitleBar(ui.TitleBar{Right: 132, Height: 32})
	r := stageJSON(t, `{"ok":true,"locale":"zh","languages":["zh","ja","en"],"currentIndex":0,"items":[{"kind":"line","text":"海"}]}`)
	deliverStage(t, tt, c, r)
	rect := func(label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		return r
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	mode, textMode := rect("舞台"), rect("文字")
	if mode.X+mode.W != 1800-132 {
		t.Fatal(mode)
	}
	checkAbsent := func() {
		t.Helper()
		for _, l := range []string{"素材文件夹", "画面比例", "对话记录", "声音：开", "已静音"} {
			if _, ok := tt.Find(l); ok {
				t.Fatal(l)
			}
		}
	}
	checkAbsent()
	if got, want := rect("播放"), a.previewButtonRect(0, len(previewButtonLists[false])); got != want {
		t.Fatal("text preview button", got, want)
	}
	secondary := func() {
		t.Helper()
		stageClick(tt, a, a.preview.toolbar.secondary.hit)
		tt.Frame()
		m := a.menu
		if !m.open || m.id != "preview-secondary" || !nearStage(m.box.X+m.box.W, m.anchor.X+m.anchor.W) || m.box.X < 0 || m.box.X+m.box.W > 1800 || m.box.Y+m.box.H > 680 {
			t.Fatal(m.box, m.anchor, m.id)
		}
		tt.Key(0, ui.KeyEscape)
	}
	secondary()
	setRatio := func(label string) {
		t.Helper()
		a.openSettingsPage("stage", "")
		tt.Frame()
		click(label)
		a.closeSettingsPage()
		tt.Frame()
	}
	setRatio("16:10")
	click("舞台")
	if rect("舞台") != mode || rect("文字") != textMode {
		t.Fatal(mode, rect("舞台"))
	}
	if f := a.preview.stage.frame; !nearStage(f.W/f.H, 16./10) {
		t.Fatalf("stage did not use the ratio set in text mode: %+v", f)
	}
	secondary()
	for _, label := range []string{"素材文件夹", "画面比例"} {
		if _, ok := tt.Find(label); ok {
			t.Fatalf("%s is still in the stage controls", label)
		}
	}
	for i, label := range []string{"播放", "回退一步", "从头播放", "自动播放：关", "对话记录", "声音：开"} {
		want := ui.Rect{X: 1800 - 14 - 32, Y: 680 - 12 - 32 - float32(len(stagePreviewButtons)-1-i)*40, W: 32, H: 32}
		if got := rect(label); got != want {
			t.Fatal(label, got, want)
		}
	}
	setRatio("4:3")
	if a.stageConfig.aspect != 2 || !nearStage(a.preview.stage.frame.W/a.preview.stage.frame.H, 4./3) {
		t.Fatal(a.preview.stage.frame)
	}
	click("声音：开")
	rect("已静音")
	a.preview.apply(stageJSON(t, `{"ok":false,"error":{"line":2,"message":"缺少右括号"}}`))
	tt.Frame()
	mute := rect("已静音")
	if mute.Y+mute.H != a.preview.historyBottom-12 || a.preview.historyBottom >= 680 {
		t.Fatal(mute, a.preview.historyBottom)
	}
	f, status := a.preview.stage.frame, a.preview.stage.issuesBox
	first := rect("播放")
	if status.X != f.X || status.W != f.W || status.Y != f.Y+f.H || status.H != 28 ||
		status.Y+status.H > a.preview.historyBottom-12 ||
		(a.editorWidth+dividerWidth+f.X+f.W > first.X-8 && status.Y+status.H > first.Y-8) {
		t.Fatal("stage status or button clearance above error bar", f, status, first)
	}
	click("文字")
	checkAbsent()
	if rect("舞台") != mode || rect("文字") != textMode {
		t.Fatal("mode switch moved")
	}
}

func TestStageIssuesAndFallbackName(t *testing.T) {
	a, tt, c := stageLab(t)
	doc := ktory.NewDocument()
	doc.Editor = ktory.NewEditor("@speaker phos: zh=\"磷光\" | en=\"Phosphorescence\"\nphos: 磷光\n#.bgPan(north)\n#.portrait(phos, front)\n#.flash(seconds=\"1\")")
	a.replaceDocument(doc, 0, false)
	a.setStageMode(true)
	tt.Advance(previewEditDelay + time.Millisecond)
	r := stageJSON(t, `{"ok":true,"locale":"en","currentIndex":0,"items":[{"kind":"line","speakerId":"phos","speakerName":"Phosphorescence","requestedLocale":"en","actualLocale":"zh","text":"磷光"}],"stage":{"events":[
	{"beat":0,"kind":"directive","name":"bgPan","positionalArgs":["north"],"reached":true,"lineNumber":5},
	{"beat":1,"kind":"directive","name":"portrait","positionalArgs":["phos","front"],"reached":true,"lineNumber":7},
	{"beat":2,"kind":"directive","name":"flash","namedArgs":{"seconds":"1"},"reached":true,"lineNumber":9}]}}`)
	deliverStage(t, tt, c, r)
	s := a.preview.stage
	if name, language := a.preview.stageSpeakerName(s.line); name != "磷光" || language != "zh" || s.caption.badge.label.layout == nil {
		t.Fatal(a.preview.speakers, s.line)
	}
	if s.summary != "3 个标签参数有误" || len(s.target.Shots) != 0 {
		t.Fatal(s.summary)
	}
	stageClick(tt, a, s.issuesBox)
	if !s.expanded {
		t.Fatal("details closed")
	}
	for _, msg := range []string{"bgPan · 第 3 行：direction", "portrait · 第 4 行：side", "flash · 第 5 行：seconds"} {
		if !strings.Contains(s.detail, msg) {
			t.Fatal(s.detail)
		}
	}
}

func TestPreviewCirclesTypingAndHover(t *testing.T) {
	a, tt, _ := stageLab(t)
	a.setStageMode(true)
	tt.Frame()
	tt.Move(330, 300)
	tt.Type("字")
	if a.chrome.previewOpacity.Value != 0 {
		t.Fatal(a.chrome.previewOpacity)
	}
	tt.Advance(2*time.Second + time.Millisecond)
	if a.chrome.previewOpacity.Value != .35 {
		t.Fatal(a.chrome.previewOpacity)
	}
	locate := a.previewJumpRect()
	tt.Move(locate.X+16, locate.Y+16)
	if a.chrome.previewOpacity.Value != 1 || a.chrome.opacity.Value != .35 {
		t.Fatal("hovering the lower left corner did not reveal the preview controls")
	}
	tt.Move(330, 300)
	r := a.previewButtonRect(len(stagePreviewButtons)-1, len(stagePreviewButtons))
	tt.Move(r.X+16, r.Y+16)
	if a.chrome.previewOpacity.Value != 1 || a.chrome.opacity.Value != .35 {
		t.Fatal("wrong edge revealed controls")
	}
	tt.Advance(599 * time.Millisecond)
	labels := func() int {
		n := 0
		for _, label := range tt.Texts() {
			if label == "声音：开" {
				n++
			}
		}
		return n
	}
	if labels() != 1 {
		t.Fatal("early tooltip")
	}
	tt.Advance(time.Millisecond)
	if labels() != 2 {
		t.Fatal("missing tooltip")
	}
	a.hideChrome = false
	tt.Frame()
	if a.chrome.previewOpacity.Value != 1 {
		t.Fatal("hiding disabled")
	}
}

// The cursor on a leading directive leaves an empty history; the stage can
// still be clicked on from there.
func TestStageAdvancesFromEmptyHistory(t *testing.T) {
	a, tt, c := stageLab(t)
	a.setStageMode(true)
	tt.Frame()
	deliverStage(t, tt, c, coreReply{OK: true, CurrentIndex: -1, StopLine: new(2)})
	stageClick(tt, a, a.preview.stage.frame)
	if req := c.latest(); req.ExtraSteps != 1 || !a.preview.active {
		t.Fatalf("stage click = %+v", req)
	}
}

func TestStageCuesModeAndSetting(t *testing.T) {
	a, tt, client := stageLab(t)
	writeOverviewFile(t, filepath.Dir(a.doc.Path), tagCatalogName, `{"tags":{"timeline":{}}}`)
	a.setStageMode(true)
	tt.Frame()
	core := realCoreClient(t)
	core.submit(coreRequest{TargetLine: 1, Text: ": Hello .cg(ending) .timeline(door_open) .unknown(1) .extra() .extra2()"})
	r := waitCoreReply(t, core)
	if !r.OK {
		t.Fatalf("Core refused the cue fixture: %+v", r.Error)
	}
	deliverStage(t, tt, client, r)
	tt.Advance(3 * time.Second)
	s := a.preview.stage
	rows, more := s.cues.Folded()
	if s.cueAlpha != 1 || len(rows) != 3 || more != 1 || s.cueMore.W <= 0 ||
		strings.Contains(s.detail, "timeline") || !strings.Contains(s.detail, "unknown") {
		t.Fatalf("cues=%v more=%d visible=%v details=%q", rows, more, s.cueAlpha, s.detail)
	}
	img := tt.Image()
	x := int(a.editorWidth + dividerWidth + s.frame.X + 12 + 11)
	y := int(s.frame.Y + 12 + 12 - s.scroll)
	if color := img.RGBAAt(x, y); color.R != 141 || color.G != 180 || color.B != 226 {
		t.Fatalf("%s cue dot pixel=%v at %d,%d", rows[0].Name, color, x, y)
	}
	if s.cg.current.id != "ending" {
		t.Fatalf("standard CG did not reach native visual layer: %+v", s.cg)
	}
	stageClick(tt, a, offsetRect(s.cueMore, 0, -s.scroll))
	if !s.cues.Expanded || !strings.Contains(s.shownDetail, "extra2") || !strings.Contains(s.shownDetail, tr("stageCueUndeclared")) {
		t.Fatalf("details=%q expanded=%t", s.shownDetail, s.cues.Expanded)
	}
	a.files.state.Settings.ShowStageCues = false
	tt.Frame()
	if s.cueAlpha > 0 || s.cueMore.W > 0 || s.cues.Expanded {
		t.Fatal("disabled cues remained visible or interactive")
	}
}
