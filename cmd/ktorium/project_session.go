package main

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo"
	ktory "ktorium"
	"ktorium/internal/preview"
	"ktorium/internal/project"
	"ktorium/motion"
)

type projectSession struct {
	workspace               *project.Workspace
	scripts                 []project.Script
	entries                 []project.Entry
	rows                    []project.Entry
	expanded                map[string]bool
	sidebar                 bool
	searchOpen              bool
	search                  projectSearchState
	showAllFiles            bool
	sidebarSlide            motion.Spring
	scroll                  panelScroll
	revealedPath            string
	selectedFile            string
	scriptInfo              map[string]fs.FileInfo
	nextScan                time.Time
	scan                    <-chan projectScanResult
	refreshing              bool
	refreshAt, refreshUntil time.Time
	refreshPress            motion.Spring

	diskSymbols   map[string]project.FileSymbols
	diskRevision  uint64
	symbols       *project.Symbols
	speakerIndex  *project.Symbols // Only the active file and the root project header.
	indexChanged  bool
	activeSymbols project.FileSymbols
	editor        *ktory.Editor
	path          string
	textRevision  uint64
	projRevision  uint64

	contextSymbols  *project.Symbols
	contextPath     string
	contextSections []project.ExternalSection
	contextSpeakers []project.SharedSpeakerSource
}

func isProjectFolder(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func shouldOfferNewProjectOnStartup(requested string, pending []string, state fileState, snapshot bool) bool {
	return !snapshot && requested == "" && len(pending) == 0 &&
		state.LastPath == "" && state.ProjectRoot == "" &&
		state.Settings.Startup != "blank"
}

func (a *lab) finishStartup(offerFirstRun bool) {
	a.promptRecovery()
	if offerFirstRun && a.files.confirm == nil {
		a.openFirstRunWizard()
	}
}

func startupWorkspace(requested string, state fileState) (*ktory.Document, projectSession, error) {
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
		doc, _ = startupDocumentWithSettings("", state)
		return doc, projectSession{}, err
	}
	doc, err := startupDocumentWithSettings(requested, state)
	return doc, projectSession{}, err
}

func newProjectSession(workspace *project.Workspace) projectSession {
	session := projectSession{
		workspace: workspace, sidebar: true, expanded: make(map[string]bool),
		diskSymbols: make(map[string]project.FileSymbols), diskRevision: 1, indexChanged: true,
	}
	session.sidebarSlide.Snap(1)
	return session
}

func loadProject(folder, preferred string) (projectSession, *ktory.Document, error) {
	workspace, err := project.Open(folder)
	if err != nil {
		return projectSession{}, nil, err
	}
	listing, err := workspace.Explore()
	if err != nil {
		return projectSession{}, nil, err
	}
	session := newProjectSession(workspace)
	session.scripts, session.entries, session.scriptInfo = listing.Scripts, listing.Entries, listing.ScriptInfo
	session.diskSymbols = workspace.ReadFileSymbols(listing.Scripts)
	session.rebuildProjectRows()
	if file, err := workspace.Script(preferred); err == nil {
		if doc, err := ktory.OpenDocument(file.Path); err == nil {
			return session, doc, nil
		}
	}
	for _, file := range listing.Scripts {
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
	a.pickPath(mygo.OpenDialogOptions{Title: messages().CommandFileOpenProject(), Directory: true}, "", func(path string, err error) {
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
		a.closingProjectSidebar = nil
		a.project = session
		a.replaceDocument(doc, a.files.state.recentLine(doc.Path), doc.Path != "")
	})
}

func (a *lab) requestProjectFile(path string) {
	a.requestProjectLocation(path, 0)
}

func (a *lab) requestProjectLocation(path string, line int) {
	a.openProjectLocation(path, line, nil)
}

func (a *lab) requestProjectProblem(path string, line int) {
	a.openProjectLocation(path, line, func() {
		a.jumpToLineNumber(line)
	})
}

func (a *lab) openProjectLocation(path string, line int, after func()) {
	workspace := a.project.workspace
	if workspace == nil {
		return
	}
	if sameFilePath(path, a.doc.Path) {
		if line > 0 {
			if a.settingsPage.open {
				a.closeSettingsPage()
			}
			placeFileCursor(a.doc.Editor, line)
			a.paper.manual = time.Time{}
			a.paper.verticalSet = false
			a.paper.userAction(a.now, false)
			a.paperRef.Focus()
			a.ui.Invalidate()
		}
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
		if after != nil {
			after()
		}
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
	p.scan = nil
	p.finishRefresh(a.now)
	p.nextScan = a.now.Add(projectScanInterval)
	listing, err := p.workspace.Explore()
	if err != nil {
		if reportError {
			a.showFileToast(openErrorMessage(err))
		}
		return
	}
	a.applyProjectScan(listing, p.workspace.ReadFileSymbols(listing.Scripts))
	a.ui.Invalidate()
}

func (a *lab) rememberProjectDocument(doc *ktory.Document) {
	p := &a.project
	if p.workspace == nil || doc.Path == "" || doc.Dirty() {
		return
	}
	symbols := project.CollectSymbols(doc.Path, doc.Editor)
	if old, ok := p.diskSymbols[doc.Path]; !ok || old.Source != symbols.Source || !old.Equal(symbols) {
		p.diskSymbols[doc.Path] = symbols
		p.diskRevision++
		if p.refreshing {
			a.startProjectScan(true)
		} else {
			p.scan = nil
		}
		p.indexChanged = true
	}
}

func (p *projectSession) projectHeader() (project.FileSymbols, bool) {
	if p.workspace == nil {
		return project.FileSymbols{}, false
	}
	path := filepath.Join(p.workspace.Root(), "_project.ktr")
	if sameFilePath(p.path, path) {
		return project.FileSymbols{}, false
	}
	header, ok := p.diskSymbols[path]
	return header, ok
}

// headerLanguages returns the declarations that would apply without local
// overrides. Editing the header itself must not inherit its saved version.
func (p *projectSession) headerLanguages() (original, primary, secondary string) {
	header, _ := p.projectHeader()
	return header.DefaultLanguage, header.PrimaryLanguage, header.SecondaryLanguage
}

func (a *lab) applyProjectDefaults(e *ktory.Editor, language string, speakers []ktory.Speaker) {
	if !e.SetProjectDefaults(language, speakers) {
		return
	}
	a.paper.ready = false
	// The inherited source language can change the automatic translation
	// target even when no manuscript text has changed.
	if e.Mode == ktory.TranslationMode {
		from, to := e.TranslationLanguages()
		a.setTranslationPreview(true, from, to, a.now)
	}
}

func (a *lab) syncProjectSymbols() {
	p, e := &a.project, a.doc.Editor
	if p.workspace == nil {
		return
	}
	replaced := p.editor != e
	if replaced || p.path != a.doc.Path || p.textRevision != e.TextRevision() {
		if !replaced && p.path == a.doc.Path && e.SingleBlockChangeSince(p.projRevision) != 0 {
			p.textRevision, p.projRevision = e.TextRevision(), e.ProjectionRevision()
		} else {
			symbols := project.CollectSymbols(a.doc.Path, e)
			p.indexChanged = p.indexChanged || !p.activeSymbols.Equal(symbols)
			p.activeSymbols, p.editor, p.path = symbols, e, a.doc.Path
			p.textRevision, p.projRevision = e.TextRevision(), e.ProjectionRevision()
		}
	}
	changed := p.indexChanged
	if changed {
		files := slices.Collect(maps.Values(p.diskSymbols))
		p.symbols = project.NewSymbols(append(files, p.activeSymbols))
		p.indexChanged = false
	}
	if changed || replaced {
		header, ok := p.projectHeader()
		p.speakerIndex = nil
		if ok {
			p.speakerIndex = project.NewSymbols([]project.FileSymbols{header, p.activeSymbols})
		}
		a.applyProjectDefaults(e, header.DefaultLanguage, p.speakerIndex.SharedSpeakers(a.doc.Path))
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
	if file, err := p.workspace.Script(a.doc.Path); err == nil {
		request.EntryPath = file.Relative
		request.ProjectEntry = request.Mode == preview.WebExportMode
		request.ProjectFiles = make(map[string]string, len(p.scripts))
		for _, manuscript := range p.scripts {
			if metadata, ok := p.diskSymbols[manuscript.Path]; ok {
				request.ProjectFiles[manuscript.Relative] = metadata.Source
			}
		}
		request.ProjectFiles[file.Relative] = request.Text
		// Project globals are declared by the root header.
		request.ExternalSections = nil
		request.SharedSpeakers = slices.DeleteFunc(slices.Clone(request.SharedSpeakers), func(s project.SharedSpeakerSource) bool {
			return s.Path != "_project.ktr"
		})
	}
	return request
}

func (a *lab) resetProject(editor *ktory.Editor) {
	if a.project.workspace != nil && a.project.sidebarSlide.Value > 0 {
		// Keep the departing sidebar drawable while the document and
		// commands return to single-file mode immediately.
		closing := a.project
		closing.sidebar, closing.scan = false, nil
		closing.finishRefresh(a.now)
		a.closingProjectSidebar = &closing
	}
	a.project = projectSession{}
	editor.SetProjectFlowTargets(nil)
	a.applyProjectDefaults(editor, "", nil)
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
	if a.project.sidebar {
		a.project.revealedPath = ""
	}
	a.ui.Invalidate()
}

func (a *lab) relativeProjectPath(path string) string {
	return a.project.relativePath(path)
}

func (p *projectSession) relativePath(path string) string {
	if p.workspace != nil {
		if relative, err := filepath.Rel(p.workspace.Root(), path); err == nil {
			return filepath.ToSlash(relative)
		}
	}
	return path
}
