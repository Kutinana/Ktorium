package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"ktorium/internal/locale"
	"ktorium/internal/project"
	"ktorium/locales"
	"ktorium/motion"
)

type wizardMode uint8

const (
	wizardModeStart wizardMode = iota
	wizardModeProject
)

type newProjectDialog struct {
	open           bool
	mode           wizardMode
	fromStart      bool
	motion         overlayMotion
	template       project.TemplateKind
	sourceLang     string // Empty selects the custom language field.
	customLang     string
	focusCustom    bool
	advanced       bool
	advancedMotion motion.Spring
	projectName    string
	parent         string
	problem        string
	preedit        string
	pending        <-chan func()
	cancel         context.CancelFunc
}

func (d *newProjectDialog) clearProblem() {
	d.problem = ""
}

func defaultNewProjectSourceLanguage() string {
	lang := locale.Normalize(currentInterfaceLanguage())
	if locale.LegacyChinese(lang) {
		return "zh-Hans"
	}
	if validScriptLanguage(lang) {
		return lang
	}
	return "en"
}

func (a *lab) defaultNewProjectParent() string {
	if a.files.state.LastDirectory != "" {
		return a.files.state.LastDirectory
	}
	if a.doc != nil && a.doc.Path != "" {
		return filepath.Dir(a.doc.Path)
	}
	if a.window != nil {
		if docs, err := mygo.App.Path(mygo.PathDocuments); err == nil && docs != "" {
			return docs
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		docs := filepath.Join(home, "Documents")
		if info, err := os.Stat(docs); err == nil && info.IsDir() {
			return docs
		}
		return home
	}
	return ""
}

func (a *lab) closeOverlaysForWizard() {
	a.menu.open = false
	a.closeStaging(false)
	if a.commandPalette.open {
		a.closeCommandPalette()
	}
	if a.settingsPage.open {
		a.closeSettingsPage()
	}
}

func (a *lab) openFirstRunWizard() {
	if a.transferBlocked() {
		return
	}
	a.closeOverlaysForWizard()
	a.files.newProject = newProjectDialog{
		open: true,
		mode: wizardModeStart,
	}
	a.ui.Invalidate()
}

func (a *lab) requestNewProject() {
	if a.transferBlocked() {
		return
	}
	a.confirmFileChange(func() {
		a.openNewProjectWizard()
	})
}

func (a *lab) openNewProjectWizard() {
	if a.transferBlocked() {
		return
	}
	a.closeOverlaysForWizard()
	a.files.newProject = newProjectDialog{
		open:       true,
		mode:       wizardModeProject,
		template:   project.TemplateBlank,
		sourceLang: defaultNewProjectSourceLanguage(),
		parent:     a.defaultNewProjectParent(),
	}
	a.ui.Invalidate()
}

func (a *lab) enterNewProjectMode() {
	d := &a.files.newProject
	if !d.open || d.pending != nil || a.files.selecting {
		return
	}
	d.mode = wizardModeProject
	d.fromStart = true
	d.problem = ""
	d.preedit = ""
	if d.template == "" {
		d.template = project.TemplateBlank
		d.sourceLang = defaultNewProjectSourceLanguage()
	}
	if strings.TrimSpace(d.parent) == "" {
		d.parent = a.defaultNewProjectParent()
	}
	a.ui.Invalidate()
}

func (a *lab) returnToFirstRunWizard() {
	d := &a.files.newProject
	if !d.open || d.pending != nil || a.files.selecting || !d.fromStart {
		return
	}
	d.mode = wizardModeStart
	d.problem = ""
	d.preedit = ""
	a.ui.Invalidate()
}

func (a *lab) startUntitledScript() {
	d := &a.files.newProject
	if !d.open || d.pending != nil || a.files.selecting {
		return
	}
	d.open = false
	d.preedit = ""
	if a.doc != nil && a.doc.Path == "" && !a.doc.Dirty() && a.doc.Editor.SourceText() == "" && a.project.workspace == nil {
		a.paperRef.Focus()
		a.ui.Invalidate()
		return
	}
	a.requestNew()
}

func (a *lab) openScriptFromWizard() {
	d := &a.files.newProject
	if !d.open || d.pending != nil || a.files.selecting {
		return
	}
	d.open = false
	d.preedit = ""
	a.requestOpen()
}

func (a *lab) openFolderFromWizard() {
	d := &a.files.newProject
	if !d.open || d.pending != nil || a.files.selecting {
		return
	}
	d.open = false
	d.preedit = ""
	a.requestOpenProject()
}

func (a *lab) dismissNewProject() {
	d := &a.files.newProject
	if a.files.selecting {
		return
	}
	if d.pending != nil {
		if d.cancel != nil {
			d.cancel()
			d.cancel = nil
		}
		return
	}
	d.open = false
	d.preedit = ""
	a.ui.Invalidate()
}

func (a *lab) syncNewProject() {
	d := &a.files.newProject
	if d.pending != nil {
		select {
		case done := <-d.pending:
			d.pending, d.cancel = nil, nil
			done()
		default:
		}
	}
}

func (a *lab) chooseNewProjectParent() {
	d := &a.files.newProject
	if a.files.selecting || d.pending != nil {
		return
	}
	opts := mygo.OpenDialogOptions{
		Title:             tr("newProjectParentTitle"),
		Directory:         true,
		CreateDirectories: true,
		DefaultPath:       d.parent,
	}
	a.pickPath(opts, "", func(path string, err error) {
		if err != nil {
			d.problem = openErrorMessage(err)
		} else if path != "" {
			d.parent, d.problem = path, ""
		}
		a.ui.Invalidate()
	})
}

func (a *lab) newProjectAssetDirs() []string {
	var dirs []string
	seen := make(map[string]bool)
	for _, kind := range []string{"background", "portrait", "music"} {
		if list := a.stageConfig.Folders[kind]; len(list) > 0 && list[0] != "" {
			dir := filepath.ToSlash(filepath.Clean(list[0]))
			if !seen[dir] {
				seen[dir] = true
				dirs = append(dirs, dir)
			}
		}
	}
	if len(dirs) == 0 {
		return project.DefaultVisualNovelAssetDirs
	}
	return dirs
}

func (a *lab) selectNewProjectTemplate(kind project.TemplateKind) {
	d := &a.files.newProject
	if d.pending != nil {
		return
	}
	d.template = kind
	d.clearProblem()
}

func formatLocale(key string, args map[string]any) string {
	return locales.Catalog.Format(currentInterfaceLanguage(), key, args)
}

func (a *lab) createNewProject() {
	d := &a.files.newProject
	if !d.open || d.mode != wizardModeProject || d.pending != nil || d.preedit != "" || a.files.selecting {
		return
	}
	d.clearProblem()

	name := d.projectName
	if !project.ValidName(name) {
		d.problem = tr("newProjectInvalidName")
		return
	}
	parent := strings.TrimSpace(d.parent)
	if parent == "" {
		d.problem = tr("newProjectParentMissing")
		return
	}
	sourceLang := d.sourceLang
	if sourceLang == "" {
		sourceLang = resolveLanguageSearch(d.customLang)
	}
	sourceLang = locale.Normalize(strings.TrimSpace(sourceLang))
	if locale.LegacyChinese(sourceLang) || sourceLang == "" && locale.LegacyChinese(strings.TrimSpace(d.customLang)) {
		d.advanced = true
		d.problem = tr("problemLegacyChinese")
		return
	}
	if !validScriptLanguage(sourceLang) {
		d.advanced = true
		d.problem = tr("newProjectInvalidSourceLang")
		return
	}

	opts := project.ScaffoldOptions{
		ParentDir:      parent,
		Name:           name,
		Template:       d.template,
		SourceLanguage: sourceLang,
	}
	if d.template == project.TemplateVisualNovel {
		opts.AssetDirs = a.newProjectAssetDirs()
	}

	// Pre-check target collision synchronously for immediate feedback without touching disk.
	if _, err := os.Lstat(filepath.Join(parent, name)); err == nil {
		d.problem = formatLocale("newProjectExists", map[string]any{"name": name})
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan func(), 1)
	d.pending, d.cancel = ready, cancel
	invalidate := a.ui.Invalidate

	go func() {
		defer a.recovery.recoverPanic("new project scaffold")
		defer invalidate()
		defer cancel()

		res, err := project.Scaffold(ctx, opts)
		ready <- func() {
			if errors.Is(err, context.Canceled) {
				d.open = false
				return
			}
			if err != nil {
				switch {
				case errors.Is(err, fs.ErrExist):
					d.problem = formatLocale("newProjectExists", map[string]any{"name": name})
				case errors.Is(err, fs.ErrInvalid):
					d.problem = tr("newProjectInvalidName")
				default:
					d.problem = formatLocale("newProjectFailed", map[string]any{"reason": err.Error()})
				}
				return
			}
			session, doc, loadErr := loadProject(res.Workspace.Root(), res.EntryScript)
			if loadErr != nil {
				d.problem = formatLocale("newProjectFailed", map[string]any{"reason": loadErr.Error()})
				return
			}
			a.files.state.keepLine(a.doc.Path, fileCursorLine(a.doc.Editor))
			a.closingProjectSidebar = nil
			a.project = session
			a.project.sidebar = true
			d.open = false
			d.preedit = ""
			a.replaceDocument(doc, 0, doc.Path != "")
			a.showFileToast(formatLocale("newProjectCreated", map[string]any{"name": name}))
		}
	}()
	invalidate()
}
