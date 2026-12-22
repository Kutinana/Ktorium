package main

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"ktorium/locales"
)

type programSettings struct {
	AutoCheckUpdates    bool                `json:"autoCheckUpdates"`
	Startup             string              `json:"startup"`
	PaperFont           string              `json:"paperFont"`
	PaperFontFile       string              `json:"paperFontFile,omitempty"`
	LineSpacing         string              `json:"lineSpacing"`
	PaperWidth          string              `json:"paperWidth"`
	ReduceMotion        string              `json:"reduceMotion"`
	ShowAllProjectFiles bool                `json:"showAllProjectFiles,omitempty"`
	AutoPair            bool                `json:"autoPair"`
	SpeakerSuggestions  bool                `json:"speakerSuggestions"`
	PhoneticSpeakers    bool                `json:"phoneticSpeakers"`
	SpeakerEnglishInput bool                `json:"speakerEnglishInput"`
	FollowPreview       bool                `json:"followPreview,omitempty"`
	ShowStageCues       bool                `json:"showStageCues"`
	StageSpeed          string              `json:"stageSpeed"`
	AutoPlayHold        string              `json:"autoPlayHold"`
	MusicVolume         int                 `json:"musicVolume"`
	EffectsVolume       int                 `json:"effectsVolume"`
	MarkUntranslated    bool                `json:"markUntranslated"`
	AutoSave            string              `json:"autoSave"`
	Backup              bool                `json:"backup"`
	Keybindings         map[string][]string `json:"keybindings,omitempty"`
	Language            string              `json:"language"`
}

func defaultProgramSettings() programSettings {
	return programSettings{
		Startup: "last", AutoCheckUpdates: true, PaperFont: "serif", LineSpacing: "standard", PaperWidth: "standard",
		ReduceMotion: "system", AutoPair: true, SpeakerSuggestions: true, PhoneticSpeakers: true,
		SpeakerEnglishInput: true, StageSpeed: "standard", ShowStageCues: true, AutoPlayHold: "standard",
		MusicVolume: 100, EffectsVolume: 100, MarkUntranslated: true, AutoSave: "off", Backup: true,
		Language: "system",
	}
}

func (s *programSettings) normalize() {
	delete(s.Keybindings, "app.shortcutReference")
	enum := func(value *string, fallback string, options ...string) {
		if *value != fallback && !slices.Contains(options, *value) {
			*value = fallback
		}
	}
	enum(&s.Startup, "last", "blank")
	enum(&s.PaperFont, "serif", "sans")
	enum(&s.LineSpacing, "standard", "compact", "loose")
	enum(&s.PaperWidth, "standard", "narrow", "wide")
	enum(&s.ReduceMotion, "system", "on", "off")
	enum(&s.StageSpeed, "standard", "15", "slow", "60", "fast", "100", "instant")
	enum(&s.AutoPlayHold, "standard", "500", "1000", "short", "long", "4000")
	enum(&s.AutoSave, "off", "idle", "blur")
	s.Language = locales.MatchInterfaceLanguage(s.Language)
	enum(&s.Language, "system", locales.SupportedInterfaceLanguages()...)
	if s.MusicVolume < 0 || s.MusicVolume > 100 {
		s.MusicVolume = 100
	}
	if s.EffectsVolume < 0 || s.EffectsVolume > 100 {
		s.EffectsVolume = 100
	}
}

func reduceMotion(c *ui.Context, choice string) bool {
	switch choice {
	case "on":
		return true
	case "off":
		return false
	default:
		return c.Preferences().ReduceMotion
	}
}

func (a *lab) reduceMotion(c *ui.Context) bool {
	return reduceMotion(c, a.files.state.Settings.ReduceMotion)
}

func (a *lab) applyEditingSettings() {
	s := a.files.state.Settings
	e := a.doc.Editor
	e.SetPairing(s.AutoPair)
	e.SetSpeakerSuggestions(s.SpeakerSuggestions, s.PhoneticSpeakers)
}

func (a *lab) programSettingsChanged() {
	a.macMenu.valid = false
	a.applyEditingSettings()
	s := a.files.state.Settings
	if stage := a.preview.stage; stage != nil {
		stage.audio.setMusicGain(stage.now, s.musicGain(), stage.muted)
	}
	a.refreshLanguage()
	a.persistFileState()
	a.ui.Invalidate()
}

func (a *lab) resetProgramSettings() {
	defaults := defaultFileState()
	a.files.state.Settings = defaults.Settings
	a.typewriter, a.focus, a.hideChrome, a.zoomPercent = defaults.Typewriter, defaults.Focus, defaults.HideChrome, defaults.Zoom
	a.applyAppearance(defaults.Appearance)
	a.setStageAspect(0)
	a.programSettingsChanged()
}

func (s *programSettings) musicGain() float64 {
	if s == nil {
		return 1
	}
	return float64(s.MusicVolume) / 100
}

func (s *programSettings) effectsGain() float64 {
	if s == nil {
		return 1
	}
	return float64(s.EffectsVolume) / 100
}

func (s *programSettings) showUntranslated() bool {
	return s == nil || s.MarkUntranslated
}

func (s *programSettings) stageTypeSpeed() float64 {
	if s != nil {
		switch s.StageSpeed {
		case "15":
			return 15
		case "slow":
			return 30
		case "60":
			return 60
		case "fast":
			return 75
		case "100":
			return 100
		case "instant":
			return 0
		}
	}
	return 45
}
