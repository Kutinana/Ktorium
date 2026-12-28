package main

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"ktorium/internal/project"
	"ktorium/internal/stage"
)

type importRow struct {
	stage.AssetSource
	included, audio bool
	copiedUntil     time.Time
}

type transferDialog struct {
	open                     bool
	canceled                 bool
	motion                   overlayMotion
	status, problem, preedit string
	pending                  <-chan func()
	cancel                   context.CancelFunc
	zipPath                  string

	edit                *assetEdit
	rows                []importRow
	list                ui.ListState
	skipped             int
	parent, projectName string
	useCurrent          bool
	previews            stageAssets
	invalid             *importRow
}

func (a *lab) transferBlocked() bool {
	return a.files.selecting || a.files.confirm != nil || a.files.transfer.open || a.files.newProject.open || a.webExport.dialog.open || a.search.review.open || a.files.translationPreview.open || a.files.translationReport.open
}

// Only immutable selections cross the worker boundary. The returned
// continuation runs during the next frame on the window thread.
func (a *lab) runTransfer(status string, work func(context.Context) func()) {
	d := &a.files.transfer
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan func(), 1)
	d.open, d.canceled, d.pending, d.cancel, d.status, d.problem = true, false, ready, cancel, status, ""
	invalidate := a.ui.Invalidate
	go func() {
		defer a.recovery.recoverPanic("project files")
		defer invalidate()
		defer cancel()
		ready <- work(ctx)
	}()
	invalidate()
}

func (a *lab) syncTransfer() {
	d := &a.files.transfer
	if d.pending != nil {
		select {
		case done := <-d.pending:
			d.pending, d.cancel, d.status = nil, nil, ""
			done()
		default:
		}
	}
	if len(a.files.openQueue) > 0 && !a.transferBlocked() {
		paths := a.files.openQueue
		a.files.openQueue = nil
		a.requestFileDrop(paths)
	}
}

func (a *lab) dismissTransfer() {
	d := &a.files.transfer
	if a.files.selecting {
		return
	}
	if d.pending != nil {
		if d.cancel != nil {
			d.canceled = true
			d.cancel()
			d.cancel = nil
			d.status = "webExportCancelling"
		}
		return
	}
	a.stopImportPreview()
	d.open = false
	a.ui.Invalidate()
}

func (a *lab) chooseAssets(folder bool) {
	a.chooseAssetsFor(folder, "")
}

func (a *lab) chooseAssetsFor(folder bool, category string) {
	if a.transferBlocked() {
		return
	}
	opts := mygo.OpenDialogOptions{Title: tr("commandFileImportAssets"), Multiple: !folder, Directory: folder}
	if folder {
		opts.Title = tr("commandFileImportAssetFolder")
	} else {
		filter := mygo.FileFilter{Name: tr("importSupported")}
		kinds := []string{"background", "music"}
		if category == "audio" {
			kinds = kinds[1:]
		} else if category != "" {
			kinds = kinds[:1]
		}
		for _, kind := range kinds {
			for _, ext := range stage.Extensions(kind) {
				filter.Extensions = append(filter.Extensions, strings.TrimPrefix(ext, "."))
			}
		}
		opts.Filters = []mygo.FileFilter{filter}
	}
	a.pickPaths(opts, "", func(paths []string, err error) {
		if err != nil {
			a.showFileToast(openErrorMessage(err))
		} else if len(paths) > 0 {
			a.scanImportFor(paths, false, category)
		}
	})
}

func (a *lab) scanImport(paths []string, drop bool) {
	a.scanImportFor(paths, drop, "")
}

func (a *lab) scanImportFor(paths []string, drop bool, category string) {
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
	a.stopImportPreview()
	a.files.transfer = transferDialog{}
	a.runTransfer("importScanning", func(ctx context.Context) func() {
		result, err := stage.ScanImport(ctx, paths, drop)
		return func() {
			d := &a.files.transfer
			switch {
			case errors.Is(err, context.Canceled):
				d.open = false
			case err != nil:
				d.problem = openErrorMessage(err)
			case result.Project != "":
				d.open = false
				a.requestProjectPath(result.Project)
			case len(result.Assets) == 0:
				d.problem = tr("importEmpty")
			default:
				d.skipped = result.Skipped
				for _, asset := range result.Assets {
					if category == "portrait" && !stage.IsAudioAsset(asset.Kind) {
						asset.Kind = "portrait"
					} else if category == "background" && asset.Kind == "portrait" {
						asset.Kind = "background"
					}
					d.rows = append(d.rows, importRow{AssetSource: asset, included: true, audio: stage.IsAudioAsset(asset.Kind)})
				}
				if a.project.workspace == nil {
					d.projectName = strings.TrimSuffix(a.fileName(), filepath.Ext(a.fileName()))
					d.parent = a.files.state.LastDirectory
					if a.doc.Path != "" {
						d.useCurrent = category != ""
						d.parent = filepath.Dir(a.doc.Path)
					}
					if d.parent == "" && a.window != nil {
						d.parent, _ = mygo.App.Path(mygo.PathDocuments)
					}
				}
			}
		}
	})
}

func (a *lab) chooseImportParent() {
	d := &a.files.transfer
	a.pickPath(mygo.OpenDialogOptions{Title: tr("importParent"), Directory: true, CreateDirectories: true, DefaultPath: d.parent}, "", func(path string, err error) {
		if err != nil {
			d.problem = openErrorMessage(err)
		} else if path != "" {
			d.parent, d.problem = path, ""
		}
	})
}

func (d *transferDialog) clearProblem() {
	d.problem, d.invalid = "", nil
}

func (d *transferDialog) rowError(i int, message string) string {
	d.invalid = &d.rows[i]
	if len(d.rows) > 1 {
		d.list.ScrollIntoView(i)
	}
	return message
}

func validImportID(id string) bool {
	if !fs.ValidPath(id) || strings.Contains(filepath.Base(id), ".") || strings.EqualFold(id, "none") {
		return false
	}
	for part := range strings.SplitSeq(id, "/") {
		if !project.ValidName(part) {
			return false
		}
	}
	return true
}

func (a *lab) importPlan() (project.ImportPlan, string) {
	d := &a.files.transfer
	p := project.ImportPlan{Workspace: a.project.workspace}
	if p.Workspace == nil {
		if d.useCurrent && a.doc.Path != "" {
			current, err := project.Open(filepath.Dir(a.doc.Path))
			if err != nil {
				return p, openErrorMessage(err)
			}
			script, err := current.Script(a.doc.Path)
			if err != nil {
				return p, openErrorMessage(err)
			}
			p.Manuscript = script.Relative
			p.Workspace = current
		} else {
			if !project.ValidName(d.projectName) {
				return p, tr("importInvalidName")
			}
			if d.parent == "" {
				return p, tr("importParent")
			}
			p.NewFolder = filepath.Join(d.parent, d.projectName)
			p.Manuscript = a.fileName()
			if a.doc.Path == "" {
				p.Manuscript = d.projectName + ".ktr"
			}
			p.Text = a.doc.Editor.Text
		}
	}
	for i, row := range d.rows {
		if !row.included {
			continue
		}
		if !validImportID(row.ID) {
			return p, d.rowError(i, tr("importInvalidID"))
		}
		target := row.Destination(a.stageConfig.Folders)
		if target == "" {
			return p, d.rowError(i, tr("importNoFolder"))
		}
		p.Files = append(p.Files, project.Copy{Source: row.Path, Destination: target})
	}
	return p, ""
}

func (a *lab) importAssets() {
	d := &a.files.transfer
	if !d.open || d.pending != nil || d.preedit != "" || a.files.selecting {
		return
	}
	a.doc.Editor.FinishWritingInput()
	d.clearProblem()
	plan, problem := a.importPlan()
	if problem != "" || len(plan.Files) == 0 {
		d.problem = problem
		return
	}
	a.assetBrowser.stopAudio()
	attach := a.project.workspace == nil
	var sources []stage.AssetSource
	for _, row := range d.rows {
		if row.included {
			sources = append(sources, row.AssetSource)
		}
	}
	folders := maps.Clone(a.stageConfig.Folders)
	a.runTransfer("importCopying", func(ctx context.Context) func() {
		var workspace *project.Workspace
		root := ""
		if plan.Workspace != nil {
			root = plan.Workspace.Root()
		}
		err := stage.CheckImportIDs(ctx, root, sources, folders)
		if err == nil {
			workspace, err = plan.Import(ctx)
		}
		return func() {
			if errors.Is(err, context.Canceled) {
				a.stopImportPreview()
				d.open = false
				return
			}
			if err != nil {
				var fileErr *fs.PathError
				if errors.Is(err, fs.ErrExist) && errors.As(err, &fileErr) {
					// Prefer the later entry when two rows request the same target.
					for i := len(d.rows) - 1; i >= 0; i-- {
						row := d.rows[i]
						if row.included && row.Destination(folders) == fileErr.Path {
							d.problem = d.rowError(i, messages().ImportIDConflict(row.ID))
							return
						}
					}
					d.problem = messages().ImportConflict(filepath.ToSlash(fileErr.Path))
				} else {
					d.problem = messages().ImportFailed(err.Error())
				}
				return
			}
			a.stopImportPreview()
			if attach {
				a.closingProjectSidebar = nil
				a.project = newProjectSession(workspace)
				path := filepath.Join(workspace.Root(), filepath.FromSlash(plan.Manuscript))
				if plan.NewFolder != "" {
					a.doc.AdoptSavedCopy(path, plan.Text)
					a.recovery.clear()
					a.files.notice = nil
				} else {
					a.doc.Path = path
				}
				a.recovery.watch(a.doc)
				a.files.state.recordFile(a.doc.Path, fileCursorLine(a.doc.Editor))
				a.persistFileState()
				a.resetPreview()
			}
			d.open = false
			a.assetsChanged()
			a.showFileToast(counted("importComplete", len(plan.Files)))
			target := filepath.Join(workspace.Root(), plan.Files[0].Destination)
			a.files.toast.Actions = []fileNoticeAction{{tr("assetsReveal"), func() { a.openOverviewPath(target, true) }}}
		}
	})
}

func (a *lab) exportProjectZip() {
	workspace := a.project.workspace
	if workspace == nil || a.transferBlocked() {
		return
	}
	a.doc.Editor.FinishWritingInput()
	if a.doc.Path == "" && a.doc.Dirty() {
		a.saveCurrent(func(saved bool) {
			if saved && a.project.workspace == workspace {
				a.exportProjectZip()
			}
		})
		return
	}
	root := workspace.Root()
	options := mygo.OpenDialogOptions{Title: tr("commandFileExportZip"), DefaultPath: filepath.Dir(root), Filters: []mygo.FileFilter{{Name: tr("zipFormat"), Extensions: []string{"zip"}}}}
	a.pickPath(options, filepath.Base(root)+".zip", func(path string, err error) {
		if err != nil {
			a.showFileToast(saveErrorMessage(err))
			return
		}
		if path == "" || workspace != a.project.workspace {
			return
		}
		if !strings.EqualFold(filepath.Ext(path), ".zip") {
			path += ".zip"
			if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
				a.showFileToast(messages().ImportConflict(filepath.Base(path)))
				return
			}
		}
		a.files.transfer = transferDialog{zipPath: path}
		text, active := a.doc.Editor.Text, a.doc.Path
		a.runTransfer("zipWriting", func(ctx context.Context) func() {
			err := workspace.ExportZip(ctx, path, active, text)
			return func() {
				if err != nil && !errors.Is(err, context.Canceled) {
					a.files.transfer.problem = messages().ZipFailed(err.Error())
					return
				}
				a.files.transfer.open = false
				if err == nil {
					a.showFileToast(messages().ZipComplete(filepath.Base(path)))
					a.files.toast.Actions = []fileNoticeAction{{tr("assetsReveal"), func() { a.openOverviewPath(path, true) }}}
				}
			}
		})
	})
}
