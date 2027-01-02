package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func standardStageReply(t *testing.T, client *coreClient, text string, line int) coreReply {
	t.Helper()
	client.submit(coreRequest{Text: text, TargetLine: line})
	reply := waitCoreReply(t, client)
	if !reply.OK {
		t.Fatalf("line %d: Core error %+v", line, reply.Error)
	}
	return reply
}

func TestStageStandardPicturesAndEffects(t *testing.T) {
	a, tt, client := stageLab(t)
	a.setStageMode(true)
	write := func(folder, id string, img image.Image) {
		t.Helper()
		dir := filepath.Join(filepath.Dir(a.doc.Path), folder)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		var data bytes.Buffer
		if err := png.Encode(&data, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, id+".png"), data.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	red, blue := color.RGBA{R: 223, A: 255}, color.RGBA{B: 214, A: 255}
	actor := image.NewRGBA(image.Rect(0, 0, 80, 160))
	draw.Draw(actor, image.Rect(0, 0, 40, 160), image.NewUniform(red), image.Point{}, draw.Src)
	draw.Draw(actor, image.Rect(40, 0, 80, 160), image.NewUniform(blue), image.Point{}, draw.Src)
	write("portraits", "hero_smile", actor)
	green := color.RGBA{G: 205, A: 255}
	cg := image.NewRGBA(image.Rect(0, 0, 320, 180))
	draw.Draw(cg, cg.Bounds(), image.NewUniform(green), image.Point{}, draw.Src)
	write("cg", "ending", cg)
	core := realCoreClient(t)
	const script = "a: A .portrait(hero, left, flip=true) .expression(smile)\n" +
		"#.cg(ending, 0.6, transition=white).tint(night,0.3).cameraZoom(125,0.5,25,75).fadeOut(black,0.8,coverUi=true).hideUi().wait(1.5)\n" +
		"b: B .cgClear().tint(none).cameraZoom().fadeIn().flash(0.3,red)\n" +
		"b: C .showUi()"
	first := standardStageReply(t, core, script, 1)
	deliverStage(t, tt, client, first)
	s := a.preview.stage
	waitStageFrame(t, tt, func() bool { return s.layers[1].target.bitmap != nil })
	if pic := s.layers[1].target; pic.id != "hero_smile" || !pic.flip || s.summary != "" {
		t.Fatalf("portrait = %+v, issues %q", pic, s.detail)
	}
	sprite := s.layers[1].sprites[0]
	rect := portraitRect(s.frame, 0, .5, sprite.placement)
	img := tt.Image()
	origin := a.editorWidth + dividerWidth
	at := func(x, y float32) color.RGBA { return img.RGBAAt(int(origin+x), int(y-s.scroll)) }
	if left, right := at(rect.X+rect.W*.25, rect.Y+rect.H*.3), at(rect.X+rect.W*.75, rect.Y+rect.H*.3); left != blue || right != red {
		t.Fatalf("mirrored pixels left=%v right=%v, portrait=%+v", left, right, rect)
	}

	directive := standardStageReply(t, core, script, 2)
	deliverStage(t, tt, client, directive)
	waitStageFrame(t, tt, func() bool { return s.cg.current.bitmap != nil })
	if s.cg.current.id != "ending" || s.cg.progress != 1 || !s.target.UIHidden ||
		s.visuals.dialogue.value(s.now, stageMix) != 0 || s.visuals.mask.target.alpha != 1 ||
		s.visuals.camera.target != (stagePlacement{X: 25, Y: 75, Scale: 125}) || !s.target.Mask.CoverUI ||
		s.target.DirectiveSeconds != .8 || directive.Timing.AutoAdvance == nil || *directive.Timing.AutoAdvance != 1.5 {
		t.Fatalf("frozen directive = %+v, visuals=%+v timing=%+v", s.target, s.visuals, directive.Timing)
	}

	tt.SetPreferences(ui.Preferences{})
	a.playPreviewBeat(tt.Now())
	tt.Frame()
	start := a.preview.cgAt
	if start.IsZero() || s.cg.progress != 0 || s.visuals.camera.value(s.now, mixStageCamera).Scale != 100 {
		t.Fatalf("starting the current cue did not replay the animations: %+v %+v", s.cg, s.visuals)
	}
	tt.Advance(start.Add(400 * time.Millisecond).Sub(tt.Now()))
	scale := s.visuals.camera.value(s.now, mixStageCamera).Scale
	if s.cg.progress <= .5 || s.cg.progress >= 1 || scale <= 100 || scale >= 125 {
		t.Fatalf("intermediate CG or zoom missing: progress %v, scale %v", s.cg.progress, scale)
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if s.cg.progress != 1 || s.visuals.camera.target.Scale != 125 || s.visuals.mask.value(s.now, mixStageOverlay).alpha != 1 {
		t.Fatalf("Reduced Motion did not snap the scene: %+v %+v", s.cg, s.visuals)
	}

	next := standardStageReply(t, core, script, 3)
	tt.SetPreferences(ui.Preferences{})
	deliverStage(t, tt, client, next)
	if !s.target.UIHidden || s.target.CG != "" || s.target.Mask.Opacity != 0 || s.target.Camera.Scale != 100 || s.flash == 0 || s.flashColor != 0xd93838 {
		t.Fatalf("restored scene or red flash missing: %+v, flash=%v/%x", s.target, s.flash, s.flashColor)
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if s.flash != 0 || s.visuals.dialogue.value(s.now, stageMix) != 0 || s.visuals.mask.value(s.now, mixStageOverlay).alpha != 0 {
		t.Fatal("Reduced Motion did not clear the mask and suppress flash while keeping the dialogue hidden")
	}
	deliverStage(t, tt, client, standardStageReply(t, core, script, 4))
	if s.target.UIHidden || s.visuals.dialogue.value(s.now, stageMix) != 1 {
		t.Fatal("showUi did not restore dialogue")
	}
}

func TestStageStandardAmbienceAndVoice(t *testing.T) {
	a, tt, client := stageLab(t)
	a.setStageMode(true)
	dir := filepath.Join(filepath.Dir(a.doc.Path), "audio")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	// Long silent PCM keeps all players alive while their transport states
	// are inspected without requiring an audible device.
	var body bytes.Buffer
	pcm := make([]byte, 48000*2*4)
	add := func(v any) {
		if err := binary.Write(&body, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	body.WriteString("RIFF")
	add(uint32(36 + len(pcm)))
	body.WriteString("WAVEfmt ")
	add(uint32(16))
	add(uint16(1))
	add(uint16(1))
	add(uint32(48000))
	add(uint32(48000 * 2))
	add(uint16(2))
	add(uint16(16))
	body.WriteString("data")
	add(uint32(len(pcm)))
	body.Write(pcm)
	for _, id := range []string{"theme", "rain", "one", "two", "step"} {
		if err := os.WriteFile(filepath.Join(dir, id+".wav"), body.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	core := realCoreClient(t)
	const script = "a: First .playBgm(theme) .playAmbience(rain,0.6,0.5) .voice(one) .playSe(step)\n" +
		"a: Second .voice(two)\na: Third .stopAmbience(0.5)"
	deliverStage(t, tt, client, standardStageReply(t, core, script, 1))
	s := a.preview.stage
	waitStageFrame(t, tt, func() bool { return s.audio.voice.player != nil && s.audio.ambience.voice.player != nil })
	music, ambience := s.audio.voice.player, s.audio.ambience.voice.player
	if music.Playing() || ambience.Playing() || s.audio.speech != nil {
		t.Fatal("frozen preview played audio")
	}
	a.playPreviewBeat(tt.Now())
	waitStageFrame(t, tt, func() bool { return s.audio.speech != nil && len(s.audio.sounds) == 1 })
	first, step := s.audio.speech, s.audio.sounds[0]
	tt.Advance(600 * time.Millisecond)
	if !music.Playing() || !music.Loop() || !ambience.Playing() || !ambience.Loop() || math.Abs(ambience.Volume()-.6) > .0001 {
		t.Fatal("music and ambience did not loop and mix independently")
	}
	deliverStage(t, tt, client, standardStageReply(t, core, script, 2))
	waitStageFrame(t, tt, func() bool { return s.audio.speech != nil && s.audio.speech != first })
	if first.Playing() || !step.Playing() || s.audio.voice.player != music || s.audio.ambience.voice.player != ambience {
		t.Fatal("new voice did not interrupt the previous one independently of other audio")
	}
	second := s.audio.speech
	deliverStage(t, tt, client, standardStageReply(t, core, script, 3))
	if second.Playing() || s.audio.speech != nil || len(s.audio.ambience.leaving) != 1 {
		t.Fatal("advance did not cut voice or begin ambience fade")
	}
	tt.Advance(600 * time.Millisecond)
	if ambience.Playing() || !music.Playing() || s.audio.voice.player != music {
		t.Fatal("stopping ambience affected BGM")
	}
}

func TestStageStandardPortraitMotionClearAndChoice(t *testing.T) {
	a, tt, client := stageLab(t)
	a.setStageMode(true)
	tt.SetPreferences(ui.Preferences{})
	core := realCoreClient(t)
	const script = "#.portraitEnter(a,id=lead,side=left,animation=instant).portraitEnter(b,id=guest,side=right,animation=instant)\na: Today .portraitMotion(hop,a,0.3)\n" +
		"#.portraitClear(left,0.4).hideUi()\n" +
		"#choice\n  * [Continue]\n    : Done"
	deliverStage(t, tt, client, standardStageReply(t, core, script, 2))
	s := a.preview.stage
	a.playPreviewBeat(tt.Now())
	tt.Frame()
	tt.Advance(120 * time.Millisecond)
	if s.portraitMotion[0].y >= 0 || s.portraitMotion[2].y != 0 {
		t.Fatalf("motion affected the wrong slot: %+v", s.portraitMotion)
	}
	deliverStage(t, tt, client, standardStageReply(t, core, script, 3))
	if s.layers[1].target.id != "" || s.layers[3].target.id != "guest" ||
		len(s.layers[1].sprites) != 1 || s.layers[1].sprites[0].duration != .4 {
		t.Fatalf("expected a gradual exit of only the left portrait: %+v", s.layers)
	}
	tt.Advance(450 * time.Millisecond)
	if len(s.layers[1].sprites) != 0 || s.visuals.dialogue.value(s.now, stageMix) != 0 {
		t.Fatal("portrait or dialogue did not finish fading out")
	}
	deliverStage(t, tt, client, standardStageReply(t, core, script, 4))
	if s.target.UIHidden || s.choice == nil || !s.choice.Pending || len(s.options) != 1 {
		t.Fatalf("dialogue did not restore for choice: target=%+v choice=%+v", s.target, s.choice)
	}
	box := s.options[0].box
	x, y := s.frame.X+box.X+box.W/2, s.frame.Y+box.Y+box.H/2-s.scroll
	if action := s.action(&a.preview, x, y); action.choiceLine <= 0 {
		t.Fatalf("choice could not be selected while dialogue was restoring: %+v", action)
	}
}
