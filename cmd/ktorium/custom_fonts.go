package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"ktorium/internal/storyfont"
)

const fontPollInterval = time.Second

type fontSelection struct {
	path string
	info fs.FileInfo
	face storyfont.Face
	err  error
}

func (s *fontSelection) load(source fs.FS, filename string) {
	if filename == "" {
		*s = fontSelection{}
		return
	}
	info, err := fs.Stat(source, filename)
	if err != nil {
		*s = fontSelection{path: filename, err: err}
		return
	}
	if s.info != nil && s.path == filename && os.SameFile(s.info, info) &&
		s.info.Size() == info.Size() && s.info.ModTime() == info.ModTime() && s.info.Mode() == info.Mode() {
		return
	}
	face, data, err := storyfont.ReadFace(source, filename)
	if err == nil {
		err = ui.RegisterFont(data, face.Family)
	}
	if err != nil {
		face = storyfont.Face{}
	}
	*s = fontSelection{path: filename, info: info, face: face, err: err}
}

func (s *fontSelection) loadProject(root *os.Root, filename string) {
	if filename != "" && !storyfont.ValidPath(filename) {
		*s = fontSelection{path: filename, err: errors.New("invalid project font path")}
		return
	}
	s.load(root.FS(), filename)
}

func (s fontSelection) detail() string {
	name := filepath.Base(s.path)
	if s.err != nil {
		return speakerMessage("settingsFontUnavailable", map[string]any{"name": name, "reason": s.err.Error()})
	}
	if s.face.Name != "" {
		return s.face.Name + " · " + name
	}
	if s.path != "" {
		return name
	}
	return tr("settingsDefaultFont")
}

type stageFonts struct {
	speaker, content storyfont.Face
}

func (f stageFonts) speakerFont(actual, fallback string, size float32) ui.Font {
	font := stageFont(actual, fallback, size)
	font.Weight = 600
	return applyFontFace(font, f.speaker)
}

func (f stageFonts) contentFont(actual, fallback string, size float32) ui.Font {
	return applyFontFace(stageFont(actual, fallback, size), f.content)
}

func applyFontFace(font ui.Font, face storyfont.Face) ui.Font {
	if face.Family != "" {
		font.Family = face.Family + ", " + font.Family
		font.Weight, font.Italic = face.Weight, face.Italic
	}
	return font
}

type customFonts struct {
	paperPath        string
	paper            fontSelection
	root             string
	configErr        error
	speaker, content fontSelection
	poll             time.Time
}

func (a *lab) syncCustomFonts(c *ui.Context) {
	fonts := &a.fonts
	paperPath := a.files.state.Settings.PaperFontFile
	root := a.projectContext().root()
	if fonts.root != root || fonts.paperPath != paperPath || !c.Now().Before(fonts.poll) {
		fonts.poll = c.Now().Add(fontPollInterval)
		fonts.paperPath = paperPath
		if paperPath == "" {
			fonts.paper = fontSelection{}
		} else if !filepath.IsAbs(paperPath) {
			fonts.paper = fontSelection{path: paperPath, err: errors.New("expected an absolute path")}
		} else {
			fonts.paper.load(os.DirFS(filepath.Dir(paperPath)), filepath.Base(paperPath))
		}
		fonts.loadProject(root)
	}
	a.paper.customFont = fonts.paper.face
	if stage := a.preview.stage; stage != nil {
		faces := stageFonts{speaker: fonts.speaker.face, content: fonts.content.face}
		if stage.fonts != faces {
			stage.fonts, stage.caption, stage.optionItem = faces, stageCaption{}, nil
		}
	}
	if paperPath != "" || root != "" && (a.preview.stage != nil || a.settingsPage.category == "projectFonts") {
		c.After(fonts.poll.Sub(c.Now()))
	}
}

func (s *customFonts) loadProject(path string) {
	if s.root != path {
		s.root = path
		s.speaker, s.content = fontSelection{}, fontSelection{}
	}
	s.configErr = nil
	if path == "" {
		return
	}
	root, err := os.OpenRoot(path)
	if err == nil {
		defer root.Close()
		var config storyfont.Config
		config, err = storyfont.ReadConfig(root)
		if err == nil {
			s.speaker.loadProject(root, config.Speaker)
			s.content.loadProject(root, config.Content)
			return
		}
	}
	s.configErr = err
	s.speaker, s.content = fontSelection{}, fontSelection{}
}

func (a *lab) pickCustomFont(apply func(string) error) {
	a.pickFile(tr("settingsChooseFont"), "", []mygo.FileFilter{{Name: "TrueType / OpenType", Extensions: []string{"ttf", "otf"}}},
		func(path string, err error) {
			if err == nil && path != "" {
				err = apply(path)
			}
			if err != nil {
				a.showAssetFileError("settingsFontError", err)
			}
		})
}

func (a *lab) setPaperFont(filename string) error {
	if filename != "" {
		var err error
		filename, err = filepath.Abs(filename)
		if err != nil {
			return err
		}
		var font fontSelection
		font.load(os.DirFS(filepath.Dir(filename)), filepath.Base(filename))
		if font.err != nil {
			return font.err
		}
		a.fonts.paper = font
	}
	a.files.state.Settings.PaperFontFile = filename
	a.fonts.poll = time.Time{}
	a.programSettingsChanged()
	return nil
}

func (a *lab) setProjectFont(projectPath string, role storyfont.Role, source string) error {
	if a.projectContext().root() != projectPath {
		return errors.New("the project changed while choosing the font")
	}
	root, err := os.OpenRoot(projectPath)
	if err != nil {
		return err
	}
	defer root.Close()
	var filename string
	if source != "" {
		face, data, err := storyfont.ReadFace(os.DirFS(filepath.Dir(source)), filepath.Base(source))
		if err != nil {
			return err
		}
		if err := ui.RegisterFont(data, face.Family); err != nil {
			return err
		}
		filename, err = storyfont.Import(root, source, data)
		if err != nil {
			return err
		}
	}
	if err := storyfont.Set(root, role, filename); err != nil {
		return err
	}
	a.fonts.poll = time.Time{}
	a.ui.Invalidate()
	return nil
}

func (a *lab) paperFontRow() settingRow {
	row := settingRow{id: "CustomPaperFont", detail: a.fonts.paper.detail(),
		buttons: []settingAction{{name: tr("settingsChooseFont"), run: func() { a.pickCustomFont(a.setPaperFont) }}}}
	if a.files.state.Settings.PaperFontFile != "" {
		row.buttons = append(row.buttons, settingAction{name: tr("settingsResetFont"), run: func() { _ = a.setPaperFont("") }})
	}
	return row
}

func (a *lab) projectFontRows() []settingRow {
	projectPath := a.projectContext().root()
	row := func(id string, role storyfont.Role, selected fontSelection) settingRow {
		result := settingRow{id: id, detail: selected.detail(), disabled: projectPath == ""}
		if a.fonts.configErr != nil {
			result.disabled = true
		}
		set := func(path string) error { return a.setProjectFont(projectPath, role, path) }
		result.buttons = []settingAction{{name: tr("settingsChooseFont"), run: func() { a.pickCustomFont(set) }}}
		if selected.path != "" {
			result.buttons = append(result.buttons, settingAction{name: tr("settingsResetFont"), run: func() {
				if err := set(""); err != nil {
					a.showAssetFileError("settingsFontError", err)
				}
			}})
		}
		return result
	}
	return []settingRow{
		row("ProjectSpeakerFont", storyfont.Speaker, a.fonts.speaker),
		row("ProjectContentFont", storyfont.Content, a.fonts.content),
	}
}

func (a *lab) projectFontSettings(c *ui.Context, pal palette, width float32, content *settingsContent, sections []settingsSection) {
	note := tr("settingsProjectFontNote")
	if a.projectContext().root() == "" {
		note = tr("settingsProjectFontUnsaved")
	} else if a.fonts.configErr != nil {
		note = speakerMessage("settingsFontError", map[string]any{"reason": a.fonts.configErr.Error()})
	}
	text := newPreviewText(note, interfaceFont(12, 16, 400), width, 0, 0)
	content.add("project-font-note", text.box.H+12, func() {
		settingsFormText(c, note, text, width, pal.speaker)
	})
	a.settingSections(c, pal, width, content, sections)
}
