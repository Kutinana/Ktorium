package main

import (
	"bytes"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
)

func stageLab(t *testing.T) (*lab, *ui.Tester, *coreClient) {
	t.Helper()
	a, tt := openTestLab(t, ": 海。\n: 船靠岸了。", 1200)
	client := &coreClient{wake: make(chan struct{}, 1)}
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
	c.publish(r, nil)
	tt.Frame()
}
func TestStageSwitchMemoryAndPlaceholders(t *testing.T) {
	a, tt, client := stageLab(t)
	a.files.location = filepath.Join(t.TempDir(), "state.json")
	r := stageJSON(t, string(stageFixture(t, "lighthouse.json")))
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
	if s.frame.X != 28 || s.frame.W != p.width-56 || s.frame.Y != p.historyY || s.summary != "3 个资源找不到" {
		t.Fatal(s.frame, s.summary)
	}
	stageClick(tt, a, s.issuesBox)
	if !s.expanded || !strings.Contains(s.detail, filepath.Join("backgrounds", "lighthouse_night.webp")) || !strings.Contains(s.detail, "night_sea.mp3") {
		t.Fatal(s.detail)
	}
	stageClick(tt, a, s.muteBox)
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
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyBackslash)
	r := stageJSON(t, `{"ok":true,"currentIndex":1,"items":[
	{"kind":"line","speakerName":"白夜","text":"海。"},
	{"kind":"choice","pending":true,"options":[{"lineNumber":3,"text":"去海边","canSelect":true},{"lineNumber":5,"text":"看灯塔","canSelect":true}]}],"stage":{"events":[]}}`)
	deliverStage(t, tt, client, r)
	s := a.preview.stage
	if len(s.options) != 2 || s.line.Text != "海。" {
		t.Fatal(s.options, s.line)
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
	if a.previewFocused {
		t.Fatal("escape kept stage focus")
	}
}
func TestStageBaselinesEditLanguageOpenAndStale(t *testing.T) {
	a, tt, c := stageLab(t)
	r := stageJSON(t, `{"ok":true,"locale":"zh","languages":["zh","ja"],"currentIndex":0,"items":[{"kind":"line","text":"海"}],"stage":{"events":[
	{"beat":1,"kind":"directive","name":"shake","positionalArgs":[0.3,1],"afterItem":0,"reached":true,"atCurrent":true}]}}`)
	deliverStage(t, tt, c, r)
	tt.SetPreferences(ui.Preferences{})
	a.setStageMode(true)
	tt.Frame()
	s := a.preview.stage
	if len(s.pulses) != 0 || s.baseline.counts == nil {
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
	c.publish(r, nil)
	tt.Frame()
	if len(s.pulses) != 1 || s.baseline.counts != nil {
		t.Fatal("stale reply changed baseline")
	}
	deliverStage(t, tt, c, r)
	if len(s.pulses) != 1 || s.baseline.counts == nil {
		t.Fatal("language change replayed a shot")
	}
	a.replaceDocument(a.doc, 0, false)
	tt.Frame()
	deliverStage(t, tt, c, r)
	if next := a.preview.stage; next == s || len(next.pulses) != 0 || next.baseline.counts == nil {
		t.Fatal("opening identical text must establish a new baseline")
	}
}
func TestStageReloadsAssetsWithoutCoreReply(t *testing.T) {
	a, tt, client := stageLab(t)
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyBackslash)
	r := stageJSON(t, `{"ok":true,"currentIndex":-1,"stage":{"events":[{"kind":"directive","name":"bg","positionalArgs":["sea"],"lineNumber":8,"afterItem":-1,"reached":true}]}}`)
	deliverStage(t, tt, client, r)
	s := a.preview.stage
	if s.caption.item != nil || s.summary != "1 个资源找不到" {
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
	r.Stage.Events = append(r.Stage.Events, stageEvent{Beat: 2, Kind: "directive", AfterItem: 0, Name: "bg", Positional: []any{"cliff"}, Reached: true})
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
	start := s.layers[0].sprites[0].entered
	tt.Advance(500 * time.Millisecond)
	if slices.Equal(startPixels, imageSample()) {
		t.Fatal("cliff crop did not move on screen")
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if !slices.Equal(startPixels, imageSample()) {
		t.Fatal("reduced motion did not restore the starting crop")
	}
	stageClick(tt, a, s.settingsBox)
	stagePanelControl(t, tt, "phos 缩放")
	waitStageFrame(t, tt, func() bool {
		for key, entry := range s.assets.cache {
			if key.kind == "thumbnail" && key.file == s.thumbFiles["phos"] {
				select {
				case <-entry.done:
					return entry.image != nil
				default:
				}
			}
		}
		return false
	})
	stageClick(tt, a, s.settingsBox)
	player := s.audio.voice.player
	if !player.Playing() || !player.Loop() || player.Volume() != 0 || s.summary != "" {
		t.Fatal("stream or stage assets unavailable", s.summary)
	}
	r.Stage.Events[0].Positional = []any{"phosphorescence.mp3", .4, false}
	r.Stage.Events[1].Positional = []any{"hakumei", "left"}
	a.preview.apply(r)
	tt.Frame()
	waitStageFrame(t, tt, func() bool { return s.layers[1].target.bitmap != nil })
	if s.layers[0].sprites[0].entered != start || s.audio.voice.player != player || player.Loop() || s.audio.goal.Volume != .4 || s.layers[3].target.id != "" {
		t.Fatal("same track restarted or failed to update")
	}
	r.Stage.Events = append(r.Stage.Events, stageEvent{Beat: 2, Kind: "directive", Name: "pauseBgm", AfterItem: 0, Reached: true})
	a.preview.apply(r)
	tt.Frame()
	if player.Playing() {
		t.Fatal("pause did not stop the playback clock")
	}
	r.Stage.Events = r.Stage.Events[:3]
	a.preview.apply(r)
	tt.Frame()
	if !player.Playing() || s.audio.voice.player != player {
		t.Fatal("resume replaced the stream")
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
	raw, err := os.ReadFile(filepath.Join("..", "..", "third_party", "mygo", "audio", "vorbis", "testdata", "tone.ogg"))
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

func TestStagePerformanceEditFiresOnlyNewCurrentEffects(t *testing.T) {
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
	if len(s.pulses) != 1 || s.pulses[0].effect.Strength != .3 || s.typing {
		t.Fatal(s.pulses, s.typing)
	}
	original := s.pulses[0].start
	tt.Key(0, ui.KeyLeft)
	tt.Key(0, ui.KeyBackspace)
	tt.Type("6")
	tt.Advance(previewEditDelay + time.Millisecond)
	if req := c.latest(); req == nil || !strings.Contains(req.Text, "#.shake(0.6)") {
		t.Fatalf("edited target = %+v", req)
	}
	r.Stage.Events[0].Positional[0] = .6
	deliverStage(t, tt, c, r)
	if s.pulses[len(s.pulses)-1].effect.Strength != .6 || s.pulses[len(s.pulses)-1].start == original {
		t.Fatal(s.pulses)
	}
	// A parse failure retains the last valid scene and its shot baseline.
	baseline := s.baseline.counts
	a.preview.apply(stageJSON(t, `{"ok":false,"stage":null,"error":{"line":2,"message":"缺少右括号"}}`))
	tt.Frame()
	if !a.preview.errorBar.active || s.line.Text != "海。" || len(s.baseline.counts) != len(baseline) {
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
	if len(s.audio.sounds) != 1 || s.audio.sounds[0].Volume() != 0 || s.assets.cache[key] != entry {
		t.Fatal("current sound did not use cached clip")
	}
	player := s.audio.sounds[0]
	a.preview.apply(r)
	tt.Frame()
	if len(s.audio.sounds) > 1 {
		t.Fatal("same sound replayed")
	}
	a.setStageMode(false)
	if player.Playing() {
		t.Fatal("sound survived mode change")
	}

	var layer stageLayer
	now := tt.Now()
	layer.change(now, stagePicture{id: "left"}, false, 0, false)
	if len(layer.sprites) != 1 || layer.sprites[0].rise != portraitRise || layer.sprites[0].alpha(now) != 0 || layer.sprites[0].alpha(now.Add(300*time.Millisecond)) != 1 {
		t.Fatal(layer)
	}
	now = now.Add(time.Second)
	layer.change(now, stagePicture{id: "center"}, false, 0, false)
	if len(layer.sprites) != 2 || layer.sprites[0].alpha(now.Add(250*time.Millisecond)) != 0 || layer.sprites[1].alpha(now.Add(100*time.Millisecond)) != 0 || layer.sprites[1].alpha(now.Add(200*time.Millisecond)) <= 0 {
		t.Fatal("portrait overlap", layer)
	}
	layer.change(now.Add(time.Second), stagePicture{id: "center"}, false, 0, false)
	if len(layer.sprites) != 1 {
		t.Fatal("exited sprite was retained")
	}
}

func TestStageCaptionAndChoiceMeasurements(t *testing.T) {
	a, tt, c := stageLab(t)
	a.previewFraction = 1016. / 2048 // 960 px frame plus 28 px either side
	tt.SetSize(2048, 850)
	a.setStageMode(true)
	r := stageJSON(t, `{"ok":true,"locale":"zh","currentIndex":1,"items":[
	{"kind":"line","text":"","speakerName":"白夜"},
	{"kind":"choice","pending":true,"options":[{"text":"海边","canSelect":true},{"text":"灯塔","secondaryText":"Tower","canSelect":true}]}]}`)
	r.Items[0].Text = strings.Repeat("海", 100)
	deliverStage(t, tt, c, r)
	s := a.preview.stage
	cap := s.caption
	lines := cap.body.layout.Lines()
	if s.frame.W != 960 || s.frame.H != 540 || len(lines) != 3 {
		t.Fatal(s.frame, lines)
	}
	// Measure the shaped CJK advances and baseline distances, then check
	// that pixels from all three rows actually make it through the clip.
	advance := lines[0].Rect.W / float32(lines[0].End-lines[0].Start)
	wantAdvance, _ := ui.ShapeText("海", stageFont("zh", "", 19.44), 0).Size()
	if !nearStage(advance, wantAdvance) || !nearStage(cap.size, 19.44) || !nearStage(lines[1].Baseline-lines[0].Baseline, 34.02) {
		t.Fatal(advance, wantAdvance, cap.size, lines)
	}
	if cap.box != (ui.Rect{X: 32, Y: 386, W: 896, H: 130}) || cap.body.box.X != 64 || cap.body.box.Y != 413 ||
		cap.plate.X != cap.body.box.X || cap.plate.Y+cap.plate.H/2 != cap.box.Y || cap.body.box.Y+cap.body.box.H > cap.box.Y+cap.box.H || s.dialogueScroll != 0 {
		t.Fatal(cap, s.dialogueScroll)
	}
	img := tt.Image()
	ox, oy := int(a.editorWidth+dividerWidth+s.frame.X), int(s.frame.Y)
	for _, line := range lines {
		ink := false
		for y := int(cap.body.box.Y + line.Rect.Y); y < int(cap.body.box.Y+line.Rect.Y+line.Rect.H); y++ {
			for x := 64; x < 90; x++ {
				if img.RGBAAt(ox+x, oy+y).R > 150 {
					ink = true
				}
			}
		}
		if !ink {
			t.Fatal("clipped dialogue line", line)
		}
	}
	t.Logf("H=%.0f font=%.2f first advance=%.2f baseline distance=%.2f body/plate x=%.0f/%.0f body bottom=%.2f box bottom=%.0f", s.frame.H, cap.size, advance, lines[1].Baseline-lines[0].Baseline, cap.body.box.X, cap.plate.X, cap.body.box.Y+cap.body.box.H, cap.box.Y+cap.box.H)
	b, sub := s.options[0], s.options[1]
	if b.box.W != 480 || b.box.H != 41 || sub.box.Y-(b.box.Y+b.box.H) != 12 || sub.box.H <= b.box.H ||
		!nearStage(b.main.box.X*2+b.main.box.W, b.box.W) || !nearStage(b.main.box.Y*2+b.main.box.H, b.box.H) ||
		!nearStage(sub.secondary.box.X*2+sub.secondary.box.W, sub.box.W) || !nearStage(b.box.Y, cap.box.Y-sub.box.Y-sub.box.H) {
		t.Fatal(s.options)
	}
	// The same physical frame on a 2x display must round at device resolution.
	a.previewFraction = 536. / 1152
	tt.SetSize(1152, 600)
	tt.SetScale(2)
	tt.Frame()
	hi := s.caption
	if hi.height*2 != 540 || !nearStage(hi.size*2, cap.size) || hi.body.box.X*2 != cap.body.box.X || hi.plate.X*2 != cap.plate.X || hi.box.H*2 != cap.box.H || len(hi.body.layout.Lines()) != 3 {
		t.Fatal("2x stage", hi)
	}
	r.Items = slices.Clone(r.Items)
	r.Items[0].Text += strings.Repeat("灯", 100)
	r.Items[0].SpeakerName = nil
	a.preview.apply(r)
	tt.Frame()
	if s.dialogueScroll <= 0 || s.dialogueScroll != s.dialogueLimit || s.caption.name.layout != nil || s.caption.body.box.X != hi.body.box.X || s.caption.body.box.Y != hi.body.box.Y {
		t.Fatal(s.caption, s.dialogueScroll)
	}
}

func stagePanelRect(t *testing.T, tt *ui.Tester, label string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("missing panel element %q", label)
	}
	return r
}

func stagePanelControl(t *testing.T, tt *ui.Tester, label string) ui.Rect {
	t.Helper()
	view := stagePanelRect(t, tt, "舞台设置内容")
	r := stagePanelRect(t, tt, label)
	x, y := view.X+view.W/2, view.Y+view.H/2
	// Find clips an element above the viewport to the top edge. Return to
	// the start to get its actual distance before scrolling it into view.
	if r.H == 0 && r.Y <= view.Y {
		tt.Scroll(x, y, 0, -math.MaxFloat32)
		r = stagePanelRect(t, tt, label)
	}
	if r.H == 0 {
		tt.Scroll(x, y, 0, r.Y-y)
		r = stagePanelRect(t, tt, label)
	}
	if r.W == 0 || r.H == 0 {
		t.Fatalf("%s inaccessible: %v viewport %v", label, r, view)
	}
	return r
}

func TestStagePanelMeasurements(t *testing.T) {
	a, tt, client := stageLab(t)
	a.previewFraction = 1056. / 2048 // 1000 px of stage, plus the preview margins
	tt.SetSize(2048, 1600)
	a.setStageMode(true)
	reply := stageJSON(t, `{"ok":true,"currentIndex":0,"items":[{"kind":"line","text":"海"}],"stage":{"events":[
	{"beat":0,"kind":"line","name":"portrait","positionalArgs":["phos","right"],"reached":true,"itemIndex":0}]}}`)
	deliverStage(t, tt, client, reply)
	s := a.preview.stage
	stageClick(tt, a, s.settingsBox)
	rect := func(label string) ui.Rect { return stagePanelRect(t, tt, label) }
	panel, aspect := rect("舞台设置面板"), rect("画面比例")
	if panel.W != 1000 || panel.W != s.frame.W || aspect.W >= 260 || aspect.H != 26 {
		t.Fatalf("stage %v, panel %v, aspect %v", s.frame, panel, aspect)
	}
	segmentEnd := aspect.X + 1
	for _, option := range []string{"16:9", "16:10", "4:3"} {
		part := rect(option)
		if !nearStage(part.X, segmentEnd) || part.W <= 24 {
			t.Fatalf("segment %q at %v, expected start %v", option, part, segmentEnd)
		}
		segmentEnd += part.W
	}
	if !nearStage(segmentEnd, aspect.X+aspect.W-1) {
		t.Fatalf("segments end at %v, track %v", segmentEnd, aspect)
	}
	duration, ok := tt.AccessByRole(ui.RoleSlider, "全程时长")
	if !ok || duration.Bounds.W != 220 {
		t.Fatalf("duration slider %v", duration.Bounds)
	}
	slider, value, field := duration.Bounds, rect("40 秒"), rect("背景文件夹")
	if field.W != 280 || field.H != 26 || field.X != aspect.X || slider.X != aspect.X ||
		value.W != 52 || value.X != slider.X+slider.W+8 {
		t.Fatalf("control columns: aspect %v, slider %v, value %v, field %v", aspect, slider, value, field)
	}
	centerY := func(r ui.Rect) float32 { return r.Y + r.H/2 }
	for _, pair := range [][2]string{{"背景文件夹", "按剧本所在文件夹，逗号分隔"}, {"换背景标签", stageEffects[0].hint}} {
		input, hint := rect(pair[0]), rect(pair[1])
		if hint.X != input.X+input.W+8 || !nearStage(centerY(input), centerY(hint)) {
			t.Fatalf("inline hint: input %v, hint %v", input, hint)
		}
	}
	previous := rect("phos 缩放")
	for _, name := range []string{"phos 上下", "phos 左右"} {
		next := rect(name)
		if next.X != slider.X || next.W != 220 || next.Y-previous.Y != 34 {
			t.Fatalf("portrait rows: %v, %v", previous, next)
		}
		previous = next
	}

	t.Logf("1000 px panel: aspect %.2f px, slider %.0f px, field %.0f px", aspect.W, slider.W, field.W)
}

func TestStagePanelPanToggle(t *testing.T) {
	a, tt, _ := stageLab(t)
	a.setStageMode(true)
	tt.Frame()
	s := a.preview.stage
	stageClick(tt, a, s.settingsBox)
	sw, ok := tt.AccessByRole(ui.RoleSwitch, "背景缓慢移动")
	if !ok {
		t.Fatal("missing pan switch")
	}
	togglePan := func() { tt.ClickAt(sw.Bounds.X+sw.Bounds.W/2, sw.Bounds.Y+sw.Bounds.H/2) }
	togglePan()
	for _, control := range []struct {
		role ui.Role
		name string
	}{{ui.RoleRadio, "向上"}, {ui.RoleSlider, "全程时长"}} {
		info, ok := tt.AccessByRole(control.role, control.name)
		if !ok || !info.Disabled {
			t.Fatalf("%s should be disabled: found %t, disabled %t", control.name, ok, info.Disabled)
		}
		r := info.Bounds
		tt.ClickAt(r.X+r.W*.75, r.Y+r.H/2)
	}
	if s.cfg.pan.enabled || s.cfg.pan.direction != 0 || s.cfg.pan.seconds != 40 {
		t.Fatalf("disabled pan changed: %+v", s.cfg.pan)
	}
	togglePan()
	if err := tt.Click("向上"); err != nil {
		t.Fatal(err)
	}
	duration, ok := tt.AccessByRole(ui.RoleSlider, "全程时长")
	if !ok || duration.Disabled {
		t.Fatal("duration slider did not re-enable")
	}
	r := duration.Bounds
	tt.ClickAt(r.X+r.W*.75, r.Y+r.H/2)
	if !s.cfg.pan.enabled || s.cfg.pan.direction != 1 || s.cfg.pan.seconds <= 40 {
		t.Fatalf("re-enabled pan: %+v", s.cfg.pan)
	}
}

func TestStagePanelControlsAndSessionLifetime(t *testing.T) {
	a, tt, c := stageLab(t)
	a.setStageMode(true)
	r := stageJSON(t, `{"ok":true,"currentIndex":0,"items":[{"kind":"line","text":"海"}],"stage":{"events":[
	{"beat":0,"kind":"directive","name":"switchBgImage","positionalArgs":["cliff"],"reached":true},
	{"beat":1,"kind":"line","name":"portrait","positionalArgs":["phos","right"],"reached":true,"itemIndex":0}]}}`)
	deliverStage(t, tt, c, r)
	s := a.preview.stage
	stageClick(tt, a, s.settingsBox)
	if !s.panelOpen || !tt.HasText("恢复默认") {
		t.Fatal("settings closed")
	}
	if err := tt.Click("4:3"); err != nil {
		t.Fatal(err)
	}
	if s.cfg.aspect != 2 || !nearStage(s.frame.W/s.frame.H, 4./3) {
		t.Fatal(s.frame, s.cfg.aspect)
	}
	ctrl := stagePanelControl(t, tt, "换背景标签")
	tt.ClickAt(ctrl.X+ctrl.W/2, ctrl.Y+ctrl.H/2)
	tt.Key(0, ui.KeyEnd)
	tt.Type(", switchBgImage")
	if s.target.Background != "cliff" {
		t.Fatal(s.cfg.aliases, s.target)
	}
	ctrl = stagePanelControl(t, tt, "phos 缩放")
	rect := func() ui.Rect { return portraitRect(s.frame, 2, "phos", portraitSilhouetteAspect, s.cfg) }
	before := rect()
	// A pixel just outside the original silhouette will be covered while
	// dragging, before the pointer is released.
	pixelX, pixelY := int(a.editorWidth+dividerWidth+before.X-8), int(before.Y+before.H*.12)
	beforeColor := tt.Image().RGBAAt(pixelX, pixelY)
	entered := s.layers[3].sprites[0].entered
	tt.Press(ctrl.X+ctrl.W*.25, ctrl.Y+ctrl.H/2)
	tt.Move(ctrl.X+ctrl.W*.75, ctrl.Y+ctrl.H/2)
	after := rect()
	if tt.Image().RGBAAt(pixelX, pixelY) == beforeColor {
		t.Fatalf("drag at %v did not repaint pixel (%d, %d), portrait %v -> %v", ctrl, pixelX, pixelY, before, after)
	}
	tt.Release(ctrl.X+ctrl.W*.75, ctrl.Y+ctrl.H/2)
	if after.H <= before.H || after.W <= before.W || after.Y != before.Y || len(s.layers[3].sprites) != 1 || entered != s.layers[3].sprites[0].entered {
		t.Fatal(before, after, s.cfg.portraits["phos"])
	}
	stagePanelControl(t, tt, "重置 phos")
	if err := tt.Click("重置 phos"); err != nil {
		t.Fatal(err)
	}
	if rect() != before {
		t.Fatal("individual reset", rect(), before)
	}
	ctrl = stagePanelControl(t, tt, "phos 缩放")
	tt.ClickAt(ctrl.X+ctrl.W*.75, ctrl.Y+ctrl.H/2)
	if fresh := newLab(a.doc).stageConfig; fresh.aspect != 0 || len(fresh.portraits) != 0 || fresh.Tags["switchbgimage"] != nil {
		t.Fatal("new editor inherited settings")
	}
	stageClick(tt, a, s.settingsBox)
	if s.panelOpen || tt.HasText("恢复默认") {
		t.Fatal("panel not collapsed")
	}
	a.replaceDocument(ktory.NewDocument(), 0, false)
	tt.Frame()
	s = a.preview.stage
	if s.cfg.aspect != 2 || s.cfg.portraits["phos"].scale <= 100 || s.base != "" {
		t.Fatal(s.cfg)
	}
	stageClick(tt, a, s.settingsBox)
	if err := tt.Click("恢复默认"); err != nil {
		t.Fatal(err)
	}
	if s.cfg.aspect != 0 || len(s.cfg.portraits) != 0 || s.cfg.Tags["switchbgimage"] != nil || s.cfg.pan.seconds != 40 || !s.cfg.pan.enabled {
		t.Fatal(s.cfg)
	}
}
