package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"ktorium/internal/project"
	"ktorium/locales"
)

type bundledSample struct {
	id          string
	labelKey    string
	defaultName string
	path        string
	isDir       bool
}

type newProjectDialog struct {
	open        bool
	motion      overlayMotion
	template    project.TemplateKind
	samples     []bundledSample
	sampleIndex int
	projectName string
	parent      string
	problem     string
	preedit     string
	pending     <-chan func()
	cancel      context.CancelFunc
}

func (d *newProjectDialog) clearProblem() {
	d.problem = ""
}

func (d *newProjectDialog) selectedSample() (bundledSample, bool) {
	if len(d.samples) == 0 || d.sampleIndex < 0 || d.sampleIndex >= len(d.samples) {
		return bundledSample{}, false
	}
	return d.samples[d.sampleIndex], true
}

func bundledSamplesRoot() string {
	candidates := []string{"samples"}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "..", "samples"))
	}
	candidates = append(candidates, filepath.Join("..", "..", "samples"))
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			if abs, err := filepath.Abs(candidate); err == nil {
				return abs
			}
			return candidate
		}
	}
	return ""
}

func discoverBundledSamples() []bundledSample {
	root := bundledSamplesRoot()
	if root == "" {
		return nil
	}
	specs := []struct {
		id          string
		rel         string
		labelKey    string
		defaultName string
		expectDir   bool
	}{
		{"phosphorescence", "phosphorescence", "newProjectSamplePhosphorescence", "phosphorescence", true},
		{"lab", "lab.ktr", "newProjectSampleLab", "lab", false},
		{"scarborough", "scarborough.ktr", "newProjectSampleScarborough", "scarborough", false},
	}
	var out []bundledSample
	for _, spec := range specs {
		full := filepath.Join(root, spec.rel)
		info, err := os.Stat(full)
		if err != nil || info.IsDir() != spec.expectDir {
			continue
		}
		out = append(out, bundledSample{
			id:          spec.id,
			labelKey:    spec.labelKey,
			defaultName: spec.defaultName,
			path:        full,
			isDir:       spec.expectDir,
		})
	}
	return out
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
	a.menu.open = false
	a.closeStaging(false)
	if a.commandPalette.open {
		a.closeCommandPalette()
	}
	if a.settingsPage.open {
		a.closeSettingsPage()
	}
	samples := discoverBundledSamples()
	a.files.newProject = newProjectDialog{
		open:     true,
		template: project.TemplateVisualNovel,
		samples:  samples,
		parent:   a.defaultNewProjectParent(),
	}
	a.ui.Invalidate()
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
	if kind == project.TemplateSample && strings.TrimSpace(d.projectName) == "" {
		if sample, ok := d.selectedSample(); ok {
			d.projectName = sample.defaultName
		}
	}
}

func (a *lab) selectBundledSample(index int) {
	d := &a.files.newProject
	if d.pending != nil || index < 0 || index >= len(d.samples) {
		return
	}
	prevDefault := ""
	if prev, ok := d.selectedSample(); ok {
		prevDefault = prev.defaultName
	}
	d.sampleIndex = index
	d.clearProblem()
	if strings.TrimSpace(d.projectName) == "" || d.projectName == prevDefault {
		d.projectName = d.samples[index].defaultName
	}
}

func (a *lab) openBundledSampleDirectly() {
	d := &a.files.newProject
	if !d.open || d.pending != nil || a.files.selecting {
		return
	}
	sample, ok := d.selectedSample()
	if !ok {
		d.problem = tr("newProjectSampleUnavailable")
		return
	}
	d.open = false
	d.preedit = ""
	if sample.isDir {
		a.requestProjectPath(sample.path)
	} else {
		a.confirmFileChange(func() {
			a.openFilePath(sample.path, false)
		})
	}
}

func formatLocale(key string, args map[string]any) string {
	return locales.Catalog.Format(currentInterfaceLanguage(), key, args)
}

func (a *lab) createNewProject() {
	d := &a.files.newProject
	if !d.open || d.pending != nil || d.preedit != "" || a.files.selecting {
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

	opts := project.ScaffoldOptions{
		ParentDir: parent,
		Name:      name,
		Template:  d.template,
	}
	switch d.template {
	case project.TemplateVisualNovel:
		opts.AssetDirs = a.newProjectAssetDirs()
	case project.TemplateSample:
		sample, ok := d.selectedSample()
		if !ok {
			d.problem = tr("newProjectSampleUnavailable")
			return
		}
		opts.SamplePath = sample.path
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
