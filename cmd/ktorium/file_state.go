package main

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	ktory "ktorium"
	"ktorium/internal/locale"
)

const recentLimit = 10

type recentFile struct {
	Path string `json:"path"`
	Line int    `json:"line"`
}

type fileState struct {
	LastUpdateCheck time.Time                   `json:"lastUpdateCheck,omitzero"`
	UpdateReminders []string                    `json:"notifiedUpdateVersions,omitempty"`
	StageMode       bool                        `json:"stageMode"`
	StageMuted      bool                        `json:"stageMuted"`
	Recent          []recentFile                `json:"recent"`
	LastPath        string                      `json:"lastPath"`
	LastDirectory   string                      `json:"lastDirectory"`
	ProjectRoot     string                      `json:"projectRoot,omitempty"`
	Windows         map[string]mygo.WindowState `json:"windows"`
	PreviewFraction float32                     `json:"previewFraction"`
	ProjectWidth    float32                     `json:"projectWidth"`
	PreviewClosed   bool                        `json:"previewClosed"`
	Mode            ktory.Mode                  `json:"mode"`
	Appearance      mygo.ThemeSource            `json:"appearance"`
	Typewriter      bool                        `json:"typewriter"`
	Focus           bool                        `json:"focus"`
	HideChrome      bool                        `json:"hideChrome"`
	Zoom            int                         `json:"zoom"`
	TranslateFrom   string                      `json:"translateFrom"`
	TranslateTo     string                      `json:"translateTo"`

	LastWebExportDir string `json:"lastWebExportDir,omitempty"`

	Settings programSettings `json:"settings"`
}

func defaultFileState() fileState {
	return fileState{PreviewFraction: .44, ProjectWidth: projectFilesWidth, Appearance: mygo.ThemeSystem, Typewriter: true, HideChrome: true, Zoom: 100,
		Settings: defaultProgramSettings()}
}

func loadFileState(location string) (fileState, error) {
	state := defaultFileState()
	if location == "" {
		return state, nil
	}
	data, err := os.ReadFile(location)
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return defaultFileState(), err
	}
	if state.PreviewFraction <= 0 || state.PreviewFraction >= 1 || math.IsNaN(float64(state.PreviewFraction)) {
		state.PreviewFraction = .44
	}
	if state.ProjectWidth < projectFilesMinimum || state.ProjectWidth > projectFilesMaximum {
		state.ProjectWidth = projectFilesWidth
	}
	if state.Mode != ktory.Writing && state.Mode != ktory.Performance && state.Mode != ktory.TranslationMode && state.Mode != ktory.ScriptMode {
		state.Mode = ktory.Writing
	}
	if state.Appearance != mygo.ThemeLight && state.Appearance != mygo.ThemeDark {
		state.Appearance = mygo.ThemeSystem
	}
	if state.Zoom < 80 || state.Zoom > 150 || state.Zoom%10 != 0 {
		state.Zoom = 100
	}
	state.Settings.normalize()
	state.Recent = state.Recent[:min(recentLimit, len(state.Recent))]
	return state, nil
}

func sameFilePath(a, b string) bool {
	if a == "" || b == "" {
		return a == b
	}
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		if strings.EqualFold(a, b) {
			return true
		}
	} else if a == b {
		return true
	}
	if !filepath.IsAbs(a) || !filepath.IsAbs(b) {
		return false
	}
	infoA, errA := os.Stat(a)
	if errA != nil {
		return false
	}
	infoB, errB := os.Stat(b)
	if errB != nil {
		return false
	}
	return os.SameFile(infoA, infoB)
}

func (s *fileState) recentLine(path string) int {
	for _, file := range s.Recent {
		if sameFilePath(file.Path, path) {
			return file.Line
		}
	}
	return 0
}

func (s *fileState) keepLine(path string, line int) {
	for i := range s.Recent {
		if sameFilePath(s.Recent[i].Path, path) {
			s.Recent[i].Line = line
			return
		}
	}
}

func (s *fileState) removeRecent(path string) {
	s.Recent = slices.DeleteFunc(s.Recent, func(file recentFile) bool { return sameFilePath(file.Path, path) })
}

func (s *fileState) recordFile(path string, line int) {
	s.removeRecent(path)
	s.Recent = slices.Insert(s.Recent, 0, recentFile{Path: path, Line: line})
	s.Recent = s.Recent[:min(recentLimit, len(s.Recent))]
	s.LastPath, s.LastDirectory = path, filepath.Dir(path)
}

func (f *fileController) persist() error {
	if f.location == "" {
		return nil
	}
	dir := filepath.Dir(f.location)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	staged, err := os.CreateTemp(dir, ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(staged.Name())
	defer staged.Close()
	if err := json.NewEncoder(staged).Encode(f.state); err != nil {
		return err
	}
	if err := staged.Close(); err != nil {
		return err
	}
	return os.Rename(staged.Name(), f.location)
}

func (f *fileController) LoadWindowStates() (map[string]mygo.WindowState, error) {
	return f.state.Windows, nil
}

func (f *fileController) SaveWindowStates(states map[string]mygo.WindowState) error {
	f.state.Windows = states
	return f.persist()
}

func (a *lab) applyFileState(state fileState, location string, themeOverride mygo.ThemeSource) {
	a.files.location, a.files.state = location, state
	a.files.themeOverride = themeOverride != ""
	a.appearance = state.Appearance
	if a.files.themeOverride {
		a.appearance = themeOverride
	}
	a.stageMode, a.stageMuted = state.StageMode, state.StageMuted
	a.previewFraction, a.previewClosed = state.PreviewFraction, state.PreviewClosed
	a.projectWidth = state.ProjectWidth
	a.focus, a.typewriter, a.hideChrome, a.zoomPercent = state.Focus, state.Typewriter, state.HideChrome, state.Zoom
	a.applyEditingSettings()
	e := a.doc.Editor
	restoreTranslationPreferences(e, state.TranslateFrom, state.TranslateTo)
	a.setMode(state.Mode)
	placeFileCursor(e, state.recentLine(a.doc.Path))
	if a.doc.Path != "" {
		a.files.state.recordFile(a.doc.Path, fileCursorLine(e))
	}
}

func (a *lab) captureFileState() {
	state := &a.files.state
	state.ProjectRoot = ""
	if a.project.workspace != nil {
		state.ProjectRoot = a.project.workspace.Root()
	}
	state.StageMode, state.StageMuted = a.stageMode, a.stageMuted
	state.PreviewFraction, state.PreviewClosed = a.previewFraction, a.previewClosed
	state.ProjectWidth = a.projectWidth
	state.Focus, state.Typewriter, state.HideChrome, state.Zoom = a.focus, a.typewriter, a.hideChrome, a.zoomPercent
	state.Mode = a.doc.Editor.Mode
	state.TranslateFrom, state.TranslateTo = a.doc.Editor.SelectedTranslationLanguages()
	if !a.files.themeOverride {
		state.Appearance = a.appearance
	}
	state.keepLine(a.doc.Path, fileCursorLine(a.doc.Editor))
}

func (a *lab) setAppearance(source mygo.ThemeSource) {
	a.applyAppearance(source)
	a.persistFileState()
	a.ui.Invalidate()
}

func (a *lab) applyAppearance(source mygo.ThemeSource) {
	a.appearance, a.files.themeOverride = source, false
	if a.window != nil {
		mygo.Theme.SetSource(source)
		a.window.SetWindowButtonsTheme(source)
	}
}

func (a *lab) persistFileState() {
	a.captureFileState()
	_ = a.files.persist()
}

func restoreTranslationPreferences(e *ktory.Editor, from, to string) {
	if !slices.ContainsFunc(e.Script.Languages, func(language string) bool { return locale.Equal(language, from) }) {
		from = ""
	}
	e.SetTranslationLanguages(from, to)
}
