package main

import (
	"maps"
	"os"
	"path/filepath"
	"slices"

	ktory "ktorium"
	"ktorium/internal/project"
)

type projectSession struct {
	workspace    *project.Workspace
	scripts      []project.Script
	sidebar      bool
	scroll       panelScroll
	revealedPath string

	diskSymbols   map[string]project.FileSymbols
	symbols       *project.Symbols
	indexChanged  bool
	activeSymbols project.FileSymbols
	editor        *ktory.Editor
	path, text    string

	contextSymbols  *project.Symbols
	contextPath     string
	contextSections []project.ExternalSection
	contextSpeakers []project.SharedSpeakerSource
}

func isProjectFolder(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func startupWorkspace(requested string, state fileState, sample string) (*ktory.Document, projectSession, error) {
	folder := ""
	switch {
	case requested != "" && isProjectFolder(requested):
		folder = requested
	case requested == "" && state.Settings.Startup != "blank":
		folder = state.ProjectRoot
	}
	if folder != "" {
		session, doc, err := loadProject(folder, state.LastPath)
		if err == nil {
			return doc, session, nil
		}
		if requested != "" {
			return ktory.NewDocument(), projectSession{}, err
		}
		doc, _ = startupDocumentWithSettings("", state, sample)
		return doc, projectSession{}, err
	}
	doc, err := startupDocumentWithSettings(requested, state, sample)
	return doc, projectSession{}, err
}

func loadProject(folder, preferred string) (projectSession, *ktory.Document, error) {
	workspace, err := project.Open(folder)
	if err != nil {
		return projectSession{}, nil, err
	}
	scripts, err := workspace.Scripts()
	if err != nil {
		return projectSession{}, nil, err
	}
	session := projectSession{
		workspace: workspace, scripts: scripts, sidebar: true,
		diskSymbols: workspace.ReadFileSymbols(scripts), indexChanged: true,
	}
	if file, err := workspace.Script(preferred); err == nil {
		if doc, err := ktory.OpenDocument(file.Path); err == nil {
			return session, doc, nil
		}
	}
	for _, file := range scripts {
		if doc, err := ktory.OpenDocument(file.Path); err == nil {
			return session, doc, nil
		}
	}
	return session, ktory.NewDocument(), nil
}

func (a *lab) requestOpenProject() {
	if a.files.selecting || a.files.confirm != nil {
		return
	}
	a.pickPath(messages().CommandFileOpenProject(), "", nil, true, func(path string, err error) {
		if err != nil {
			a.showFileToast(openErrorMessage(err))
		} else if path != "" {
			a.requestProjectPath(path)
		}
	})
}

func (a *lab) requestProjectPath(path string) {
	a.confirmFileChange(func() {
		session, doc, err := loadProject(path, a.doc.Path)
		if err != nil {
			a.showFileToast(openErrorMessage(err))
			return
		}
		a.files.state.keepLine(a.doc.Path, fileCursorLine(a.doc.Editor))
		a.project = session
		a.replaceDocument(doc, a.files.state.recentLine(doc.Path), doc.Path != "")
	})
}

func (a *lab) requestProjectFile(path string) {
	a.requestProjectLocation(path, 0)
}

func (a *lab) requestProjectLocation(path string, line int) {
	workspace := a.project.workspace
	if workspace == nil || sameFilePath(path, a.doc.Path) {
		return
	}
	a.confirmFileChange(func() {
		file, err := workspace.Script(path)
		if err != nil {
			a.showFileToast(openErrorMessage(err))
			return
		}
		doc, err := ktory.OpenDocument(file.Path)
		if err != nil {
			a.showFileToast(openErrorMessage(err))
			return
		}
		a.files.state.keepLine(a.doc.Path, fileCursorLine(a.doc.Editor))
		if line == 0 {
			line = a.files.state.recentLine(doc.Path)
		}
		if a.settingsPage.open {
			a.closeSettingsPage()
		}
		a.replaceDocument(doc, line, true)
	})
}

func (a *lab) selectProjectDocument(doc *ktory.Document) {
	if a.project.workspace == nil || doc.Path == "" {
		return
	}
	file, err := a.project.workspace.Script(doc.Path)
	if err != nil {
		a.resetProject(doc.Editor)
		return
	}
	doc.Path = file.Path
}

func (a *lab) refreshProjectFiles(reportError bool) {
	p := &a.project
	if p.workspace == nil {
		return
	}
	scripts, err := p.workspace.Scripts()
	if err != nil {
		if reportError {
			a.showFileToast(openErrorMessage(err))
		}
		return
	}
	p.scripts = scripts
	p.diskSymbols = p.workspace.ReadFileSymbols(scripts)
	p.indexChanged = true
	a.previewSession.recalculate = true
	a.ui.Invalidate()
}

func (a *lab) rememberProjectDocument(doc *ktory.Document) {
	p := &a.project
	if p.workspace == nil || doc.Path == "" || doc.Dirty() {
		return
	}
	symbols := project.CollectSymbols(doc.Path, doc.Editor)
	if old, ok := p.diskSymbols[doc.Path]; !ok || !old.Equal(symbols) {
		p.diskSymbols[doc.Path] = symbols
		p.indexChanged = true
	}
}

func (a *lab) syncProjectSymbols() {
	p, e := &a.project, a.doc.Editor
	if p.workspace == nil {
		return
	}
	replaced := p.editor != e
	if replaced || p.path != a.doc.Path || p.text != e.Text {
		symbols := project.CollectSymbols(a.doc.Path, e)
		p.indexChanged = p.indexChanged || !p.activeSymbols.Equal(symbols)
		p.activeSymbols, p.editor, p.path, p.text = symbols, e, a.doc.Path, e.Text
	}
	changed := p.indexChanged
	if changed {
		files := slices.Collect(maps.Values(p.diskSymbols))
		p.symbols = project.NewSymbols(append(files, p.activeSymbols))
		p.indexChanged = false
	}
	if (changed || replaced) && e.SetSharedSpeakers(p.symbols.SharedSpeakers(a.doc.Path)) {
		a.paper.ready = false
	}
}

func (a *lab) withCoreProject(request coreRequest) coreRequest {
	p := &a.project
	request.Project = p.workspace != nil
	if !request.Project {
		request.ExternalSections, request.SharedSpeakers = nil, nil
		return request
	}
	if p.contextSymbols != p.symbols || p.contextPath != a.doc.Path {
		p.contextSymbols, p.contextPath = p.symbols, a.doc.Path
		p.contextSections, p.contextSpeakers = p.symbols.CoreContext(p.workspace.Root(), a.doc.Path)
	}
	request.ExternalSections, request.SharedSpeakers = p.contextSections, p.contextSpeakers
	return request
}

func (a *lab) resetProject(editor *ktory.Editor) {
	a.project = projectSession{}
	if editor.SetSharedSpeakers(nil) {
		a.paper.ready = false
	}
	a.previewSession.recalculate = true
}

func (a *lab) closeProject() {
	if a.project.workspace == nil || a.files.selecting || a.files.confirm != nil {
		return
	}
	a.resetProject(a.doc.Editor)
	a.persistFileState()
	a.ui.Invalidate()
}

func (a *lab) toggleProjectFiles() {
	if a.project.workspace == nil {
		return
	}
	a.project.sidebar = !a.project.sidebar
	a.project.revealedPath = ""
	a.ui.Invalidate()
}

func (a *lab) projectName() string {
	return filepath.Base(a.project.workspace.Root())
}

func (a *lab) relativeProjectPath(path string) string {
	if p := a.project.workspace; p != nil {
		if relative, err := filepath.Rel(p.Root(), path); err == nil {
			return filepath.ToSlash(relative)
		}
	}
	return path
}
