package main

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

func TestProgramSettingsPaperFont(t *testing.T) {
	const source = "@defaultLang: zh\n@speaker yue: zh=月岛 | ja=月島\nyue: 台词\n  @ja: 台詞"
	a, tt := openTestLab(t, source, 900)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	pos := positionAt(t, a, 2, ktory.BodyField, 0)
	prose := func(family string, mode ktory.Mode) {
		t.Helper()
		a.setMode(mode)
		tt.Frame()
		row := a.paper.byID[pos.Block]
		if len(row.texts) < 2 || !strings.HasPrefix(row.texts[0].font.Family, family) ||
			!strings.HasPrefix(row.texts[1].font.Family, family) {
			t.Fatalf("mode %d: body and speaker font family should start with %q, got %+v", mode, family, row.texts)
		}
	}
	prose("Noto Serif SC", ktory.Writing)
	a.files.state.Settings.PaperFont = "sans"
	prose("Noto Sans SC", ktory.Writing)
	prose("Noto Sans SC", ktory.Performance)
	a.setMode(ktory.TranslationMode)
	tt.Frame()
	row := a.paper.byID[pos.Block]
	for _, field := range []struct {
		field  ktory.Field
		family string
	}{
		{originalField, "Noto Sans SC"},
		{ktory.TranslationField, "Noto Sans JP"},
		{ktory.StopField, "Noto Sans JP"},
	} {
		found := false
		for _, label := range row.texts {
			if label.field == field.field && strings.HasPrefix(label.font.Family, field.family) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("translation field %d should use %q", field.field, field.family)
		}
	}
	a.setMode(ktory.ScriptMode)
	tt.Frame()
	if got := a.paper.byID[pos.Block].texts[0].font.Family; strings.HasPrefix(got, "Noto Sans") {
		t.Fatalf("script text picked up the manuscript font: %q", got)
	}
}

func TestProgramSettingsLineSpacing(t *testing.T) {
	const source = "@defaultLang: zh\n: " + longSettingsLine + "\n  @ja: " + longSettingsLine + "\n: 后面"
	a, tt := openTestLab(t, source, 740)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	pos := positionAt(t, a, 1, ktory.BodyField, 0)
	type rhythm struct{ advance, trailing float32 }
	measure := func(field ktory.Field) rhythm {
		t.Helper()
		row := a.paper.byID[pos.Block]
		for _, label := range row.texts {
			if label.field == field && len(label.lines) >= 2 {
				return rhythm{label.lines[1].Rect.Y - label.lines[0].Rect.Y, row.trailing}
			}
		}
		t.Fatalf("field %d did not wrap", field)
		return rhythm{}
	}
	closeTo := func(got, want float32) bool { return math.Abs(float64(got-want)) < 1.1 }
	writing := measure(ktory.BodyField)
	a.files.state.Settings.LineSpacing = "compact"
	tt.Frame()
	if r := measure(ktory.BodyField); !closeTo(r.advance, writing.advance*.9) || !closeTo(r.trailing, writing.trailing*.9) {
		t.Fatalf("compact writing rhythm %+v, standard %+v", r, writing)
	}
	a.files.state.Settings.LineSpacing = "standard"
	a.setMode(ktory.TranslationMode)
	tt.Frame()
	original, translated := measure(originalField), measure(ktory.TranslationField)
	a.files.state.Settings.LineSpacing = "loose"
	tt.Frame()
	if r := measure(originalField); !closeTo(r.advance, original.advance*1.12) || !closeTo(r.trailing, original.trailing*1.12) {
		t.Fatalf("loose original rhythm %+v, standard %+v", r, original)
	}
	if r := measure(ktory.TranslationField); !closeTo(r.advance, translated.advance*1.12) {
		t.Fatalf("loose translation rhythm %+v, standard %+v", r, translated)
	}
}

const longSettingsLine = "甲乙丙丁戊己庚辛壬癸甲乙丙丁戊己庚辛壬癸甲乙丙丁戊己庚辛壬癸甲乙丙丁戊己庚辛壬癸"

func TestProgramSettingsPaperWidth(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1400)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.previewClosed = true
	for _, tc := range []struct {
		width           string
		writing, script float32
	}{{"narrow", 600, 800}, {"standard", 680, 880}, {"wide", 800, 1000}} {
		a.files.state.Settings.PaperWidth = tc.width
		a.setMode(ktory.Writing)
		tt.Frame()
		if a.paper.width != tc.writing {
			t.Fatalf("writing width for %q = %v, want %v", tc.width, a.paper.width, tc.writing)
		}
		a.setMode(ktory.ScriptMode)
		tt.Frame()
		if a.paper.width != tc.script {
			t.Fatalf("script width for %q = %v, want %v", tc.width, a.paper.width, tc.script)
		}
	}
	if got, want := manuscriptWidthFor(590, ktory.ScriptMode, "wide"), float32(590)-2*paperMargin; got != want {
		t.Fatalf("paper should still leave margins: got %v, want %v", got, want)
	}
}

func TestProgramSettingsReduceMotion(t *testing.T) {
	a, tt, _ := stageLab(t)
	for _, tc := range []struct {
		choice       string
		system, want bool
	}{{"system", false, false}, {"system", true, true}, {"on", false, true}, {"off", true, false}} {
		a.files.state.Settings.ReduceMotion = tc.choice
		tt.SetPreferences(ui.Preferences{ReduceMotion: tc.system})
		tt.Frame()
		if a.paper.reduced != tc.want || a.preview.reduced != tc.want {
			t.Fatalf("%q with system %v gave paper %v and preview %v, want %v",
				tc.choice, tc.system, a.paper.reduced, a.preview.reduced, tc.want)
		}
	}
}

func TestProgramSettingsPairing(t *testing.T) {
	a, tt := openTestLab(t, ": ab()", 900)
	a.files.state.Settings.AutoPair = false
	place(t, a, tt, 0, ktory.BodyField, 3)
	tt.Key(0, ui.KeyTab)
	if a.doc.Editor.Cursor.Offset != 3 {
		t.Fatal("Tab skipped the closing bracket while pairing was off")
	}
	tt.Key(0, ui.KeyBackspace)
	requireSource(t, a, ": ab)")
	tt.Type("(")
	requireSource(t, a, ": ab()")
	tt.Key(0, ui.KeyDelete)
	requireSource(t, a, ": ab(")
	a.files.state.Settings.AutoPair = true
	tt.Frame()
	tt.Type("[")
	requireSource(t, a, ": ab([]")
}

func TestProgramSettingsSpeakerSuggestions(t *testing.T) {
	const declarations = "@speaker yue: zh=月岛\n"
	a, tt := openTestLab(t, declarations+": 海", 900)
	a.files.state.Settings.SpeakerSuggestions = false
	place(t, a, tt, 1, ktory.SpeakerField, 0)
	tt.Type("yue")
	tt.Key(ui.Alt, ui.KeyDown)
	if len(a.doc.Editor.Candidates) != 0 {
		t.Fatal("typing or Alt+Down opened suggestions while disabled")
	}
	tt.Type(":")
	requireSource(t, a, declarations+"yue: 海")
}

func TestProgramSettingsPhoneticSpeakers(t *testing.T) {
	const source = "@speaker moon: zh=月岛\n@speaker white: ja=シロ\n: 海"
	a, tt := openTestLab(t, source, 900)
	a.files.state.Settings.PhoneticSpeakers = false
	place(t, a, tt, 2, ktory.SpeakerField, 0)
	for _, prefix := range []string{"yuedao", "yd", "shiro", "しろ"} {
		a.doc.Editor.SetComposing(prefix)
		if len(a.doc.Editor.Candidates) != 0 {
			t.Fatalf("phonetic input %q still yielded suggestions", prefix)
		}
	}
	for _, prefix := range []string{"MO", "月", "シ"} {
		a.doc.Editor.SetComposing(prefix)
		if len(a.doc.Editor.Candidates) != 1 {
			t.Fatalf("literal input %q yielded %d suggestions", prefix, len(a.doc.Editor.Candidates))
		}
	}
	a.doc.Editor.SetComposing("")
	tt.Type("yuedao:")
	requireSource(t, a, strings.Replace(source, ": 海", "yuedao: 海", 1))
}

func TestProgramSettingsSpeakerInputScope(t *testing.T) {
	a, tt := openTestLab(t, ": text", 900)
	place(t, a, tt, 0, ktory.SpeakerField, 0)
	if a.client.InputScope() != ui.InputScopeAlphanumericHalfWidth {
		t.Fatal("speaker cell default should request Latin input")
	}
	a.files.state.Settings.SpeakerEnglishInput = false
	if a.client.InputScope() != ui.InputScopeDefault {
		t.Fatal("speaker cell still requested Latin input after disabling the setting")
	}
}

func TestProgramSettingsStageTyping(t *testing.T) {
	for _, tc := range []struct {
		speed string
		want  int
	}{{"15", 3}, {"slow", 6}, {"standard", 9}, {"60", 12}, {"fast", 15}, {"100", 20}, {"instant", 40}} {
		t.Run(tc.speed, func(t *testing.T) {
			a, tt, client := stageLab(t)
			a.files.state.Settings.StageSpeed = tc.speed
			tt.SetPreferences(ui.Preferences{})
			a.setStageMode(true)
			s := a.preview.stage
			s.readNext = true
			a.preview.active = true
			deliverStage(t, tt, client, coreReply{OK: true, CurrentIndex: 0,
				Items: []coreItem{{Kind: "line", Text: longSettingsLine}}})
			tt.Advance(200 * time.Millisecond)
			tt.Frame()
			if s.visible != tc.want || s.typing != (tc.speed != "instant") {
				t.Fatalf("visible %d, typing %t, want %d", s.visible, s.typing, tc.want)
			}
		})
	}
}

func TestProgramSettingsAutoPlayHold(t *testing.T) {
	for _, tc := range []struct {
		preference string
		minimum    float64
		want       time.Duration
		next       *float64
	}{
		{"500", 0, 500 * time.Millisecond, nil},
		{"1000", 0, 1000 * time.Millisecond, nil},
		{"short", 0, 1500 * time.Millisecond, nil},
		{"short", 1.8, 1800 * time.Millisecond, nil},
		{"standard", 0, 2 * time.Second, nil},
		{"long", 0, 3 * time.Second, nil},
		{"4000", 0, 4 * time.Second, nil},
		{"long", .5, 500 * time.Millisecond, new(.5)},
	} {
		a, tt, client := stageLab(t)
		a.files.state.Settings.AutoPlayHold = tc.preference
		a.previewAutoPlay = true
		deliverStage(t, tt, client, coreReply{OK: true, CurrentIndex: 0,
			Items:  []coreItem{{Kind: "line", Text: "Read this."}},
			Timing: &coreTiming{Kind: "line", Reading: 2, MinimumHold: tc.minimum, AutoAdvance: tc.next}})
		timingClick(t, tt, "播放")
		tt.Advance(tc.want - time.Millisecond)
		if client.latest().ExtraSteps != 0 {
			t.Fatalf("%+v advanced too early", tc)
		}
		tt.Advance(2 * time.Millisecond)
		if client.latest().ExtraSteps != 1 {
			t.Fatalf("%+v did not advance after its hold", tc)
		}
	}
}

func TestProgramSettingsStageVolume(t *testing.T) {
	a := newLab(ktory.NewDocument())
	effect := stageResource{"sound", "wave"}
	file := stageFile{path: "sound.wav"}
	sound := audio.NewSound(48000, 1, make([]float32, 48000))
	ready := make(chan struct{})
	close(ready)
	start := time.Unix(1, 0)
	player := sound.NewPlayer()
	s := &stageView{
		now: start, target: stageTarget{Music: stageMusic{Volume: .8}},
		locations: map[stageResource]stageLocation{effect: {file: file}},
		audio:     stageAudio{stageMusicChannel: stageMusicChannel{goal: stageMusic{Volume: .8}, voice: stageVoice{player: player, to: .8}}},
		pending:   []stageEffect{{Kind: "playse", ID: "wave", Volume: .5}},
	}
	s.assets.cache = map[stageAssetKey]*stageAsset{{file: file, kind: "sound"}: {done: ready, sound: sound}}
	t.Cleanup(s.audio.close)
	a.preview.stage = s
	settings := &a.files.state.Settings
	settings.MusicVolume, settings.EffectsVolume = 75, 40
	s.updateAudio(start, []stageResource{effect}, true, false, settings)
	if v := player.Volume(); math.Abs(v-.6) > .0001 {
		t.Fatalf("BGM volume %.4f, want .6", v)
	}
	if len(s.audio.sounds) != 1 || math.Abs(s.audio.sounds[0].Volume()-.2) > .0001 {
		t.Fatal("sound effect volume did not multiply the program and tag volumes")
	}
	settings.MusicVolume = 25
	a.programSettingsChanged()
	if v := player.Volume(); math.Abs(v-.2) > .0001 || s.audio.voice.player != player {
		t.Fatalf("dragging BGM volume should update the same player immediately, got %.4f", v)
	}
}

func TestProgramSettingsUntranslatedBadge(t *testing.T) {
	a, tt, client := stageLab(t)
	line := coreItem{Kind: "line", Text: "原文", ActualLocale: "zh", RequestedLocale: "ja"}
	deliverStage(t, tt, client, coreReply{OK: true, CurrentIndex: 0, Items: []coreItem{line}})
	row := a.preview.rows[0]
	if row.badge.label.layout == nil {
		t.Fatal("text preview did not initially show the badge")
	}
	a.files.state.Settings.MarkUntranslated = false
	tt.Frame()
	if row.badge.label.layout != nil {
		t.Fatal("text preview retained a cached badge while disabled")
	}
	a.setStageMode(true)
	tt.Frame()
	if a.preview.stage.caption.badge.label.layout != nil {
		t.Fatal("stage showed the badge while disabled")
	}
	a.files.state.Settings.MarkUntranslated = true
	tt.Frame()
	if a.preview.stage.caption.badge.label.layout == nil {
		t.Fatal("stage did not restore the badge after enabling it")
	}
}

func TestProgramSettingsKeepOldStateAndDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte(`{"appearance":"dark","hideChrome":false,"typewriter":false,"zoom":130}`), 0600); err != nil {
		t.Fatal(err)
	}
	state, err := loadFileState(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(state.Settings, defaultProgramSettings()) || state.HideChrome || state.Typewriter ||
		state.Zoom != 130 || state.Appearance != mygo.ThemeDark {
		t.Fatalf("legacy state lost values or defaults: %+v", state)
	}
	if err := os.WriteFile(path, []byte(`{"settings":{"autoPair":false,"musicVolume":0,"language":"en","keybindings":{"app.shortcutReference":["Alt+R"],"file.save":["Alt+S"]}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	state, err = loadFileState(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := state.Settings.Keybindings["app.shortcutReference"]; exists || !slices.Equal(state.Settings.Keybindings["file.save"], []string{"Alt+S"}) {
		t.Fatalf("unexpected keybindings after loading old state: %v", state.Settings.Keybindings)
	}
	if state.Settings.AutoPair || !state.Settings.SpeakerSuggestions || !state.Settings.Backup ||
		state.Settings.MusicVolume != 0 || state.Settings.EffectsVolume != 100 || state.Settings.Language != "en" {
		t.Fatalf("partial settings did not preserve explicit and default values: %+v", state.Settings)
	}
}

func TestProgramSettingsResetPreservesDocumentAndWindow(t *testing.T) {
	a, _ := openTestLab(t, ": 原稿", 900)
	a.files.location = filepath.Join(t.TempDir(), "state.json")
	recent := []recentFile{{Path: filepath.Join(t.TempDir(), "recent.ktr"), Line: 3}}
	windows := map[string]mygo.WindowState{"main": {X: 123, Y: 71}}
	a.files.state.Recent, a.files.state.Windows = recent, windows
	a.files.state.Settings.AutoPair = false
	a.files.state.Settings.Keybindings = map[string][]string{"file.save": {"Ctrl+F1"}}
	a.zoomPercent, a.typewriter, a.focus = 130, false, true
	before := a.doc.Editor.Cursor
	a.resetProgramSettings()
	state, err := loadFileState(a.files.location)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(state.Settings, defaultProgramSettings()) ||
		!reflect.DeepEqual(state.Recent, recent) || !reflect.DeepEqual(state.Windows, windows) {
		t.Fatalf("reset lost recent files or positions, or left settings changed: %+v", state)
	}
	if a.doc.Editor.Cursor != before || a.doc.Editor.Text != ": 原稿" || a.doc.Dirty() ||
		a.zoomPercent != 100 || !a.typewriter || a.focus {
		t.Fatal("reset changed the document, or left an old editor setting")
	}
}
