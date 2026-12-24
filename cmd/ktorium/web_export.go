package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	webexport "ktorium/internal/export"
	"ktorium/internal/locale"
	"ktorium/internal/preview"
	"ktorium/internal/project"
	"ktorium/motion"
)

type webExportStep int

const (
	webCheck webExportStep = iota
	webAppearance
	webOutput
	webFinished
)

type webExportState struct {
	browser                 webexport.BrowserPreview
	previewPath, previewURL string
	dialog                  webExportDialog
}

type webExportDialog struct {
	open, focus    bool
	motion         overlayMotion
	transition     motion.Spring
	step           webExportStep
	options        webexport.Options
	aspect         int
	title, preedit string
	titleEdited    bool
	checkingOutput bool
	scriptName     string
	plan           webexport.ExportPlan
	blockers       []coreError
	checkError     error
	check          <-chan webCheckResponse
	cancelCheck    context.CancelFunc
	write          *webWriteTask
	result         webexport.Result
	problem        string
	detail         bool
	coverImage     *ui.Bitmap
	cover          <-chan webCoverResponse
}

type webCheckResponse struct {
	options  webexport.Options
	plan     webexport.ExportPlan
	blockers []coreError
	err      error
}

type webWriteTask struct {
	cancel     context.CancelFunc
	cancelling bool
	progress   atomic.Int64
	done       chan webWriteResponse
}

type webWriteResponse struct {
	result webexport.Result
	err    error
}

type webCoverResponse struct {
	path  string
	image *ui.Bitmap
	err   error
}

func (a *lab) exportWeb() {
	if a.webExport.dialog.open || a.files.selecting || a.files.confirm != nil {
		return
	}
	parent := a.files.state.LastWebExportDir
	if parent == "" {
		parent = a.projectContext().root()
		if parent == "" {
			parent = a.files.state.LastDirectory
		}
		if parent == "" {
			parent, _ = mygo.App.Path(mygo.PathDocuments)
		}
	}
	motion := a.webExport.dialog.motion
	a.webExport.dialog = webExportDialog{
		open: true, motion: motion, aspect: a.stageConfig.aspect,
		options: webexport.Options{Parent: parent, Theme: "cinema-dark", CreateZip: true},
	}
	a.webExport.dialog.transition.Snap(1)
	a.checkWebExport()
}

func (a *lab) checkWebExport() {
	d := &a.webExport.dialog
	if d.cancelCheck != nil {
		d.cancelCheck()
	}
	a.doc.Editor.FinishWritingInput()
	d.scriptName = a.fileName()
	if !d.titleEdited {
		d.title = strings.TrimSuffix(d.scriptName, filepath.Ext(d.scriptName))
		if d.title == "" {
			d.title = d.scriptName
		}
	}
	request := a.withCoreProject(coreRequest{Mode: preview.WebExportMode, Text: a.doc.Editor.Text})
	options := d.options
	options.Source, options.Title, options.Root = request.Text, d.title, a.projectContext().root()
	d.options = options
	options.Folders = make(map[string][]string, len(a.stageConfig.Folders))
	for kind, paths := range a.stageConfig.Folders {
		options.Folders[kind] = slices.Clone(paths)
	}
	d.plan, d.blockers, d.checkError, d.problem = webexport.ExportPlan{}, nil, nil, ""
	ctx, cancel := context.WithCancel(context.Background())
	reply := make(chan webCheckResponse, 1)
	d.check, d.cancelCheck = reply, cancel
	recovery, invalidate, workspace := a.recovery, a.ui.Invalidate, a.project.workspace
	go func() {
		defer recovery.recoverPanic("H5 export check")
		defer invalidate()
		defer cancel()
		reply <- analyzeWebExport(ctx, recovery, workspace, request, options)
	}()
	a.ui.Invalidate()
}

func analyzeWebExport(ctx context.Context, recovery *draftRecovery, workspace *project.Workspace, request coreRequest, opts webexport.Options) webCheckResponse {
	out := webCheckResponse{options: opts}
	if strings.TrimSpace(opts.Source) == "" && request.ProjectFiles == nil {
		out.err = errEmptyWebScript
		return out
	}
	if request.ProjectFiles != nil && workspace != nil {
		scripts, err := workspace.Scripts()
		if err != nil {
			out.err = err
			return out
		}
		root, err := os.OpenRoot(workspace.Root())
		if err != nil {
			out.err = err
			return out
		}
		defer root.Close()
		request.ProjectFiles = make(map[string]string, len(scripts))
		for _, script := range scripts {
			if err := ctx.Err(); err != nil {
				out.err = err
				return out
			}
			if script.Relative == request.EntryPath {
				continue
			}
			if data, err := root.ReadFile(filepath.FromSlash(script.Relative)); err == nil {
				request.ProjectFiles[script.Relative] = string(data)
			}
		}
		request.ProjectFiles[request.EntryPath] = request.Text
	}
	core, err := recovery.openPreviewCore(ctx)
	if err != nil {
		out.err = err
		return out
	}
	defer core.Close()
	if err := core.Send(request); err != nil {
		out.err = err
		return out
	}
	select {
	case <-ctx.Done():
		out.err = ctx.Err()
	case response, ok := <-core.Replies():
		switch {
		case !ok:
			out.err = errWebCoreClosed
		case response.Err != nil:
			out.err = response.Err
		case response.Reply.Export == nil || !response.Reply.OK:
			out.blockers = response.Reply.Diagnostics
			if len(out.blockers) == 0 && response.Reply.Error != nil {
				out.blockers = []coreError{*response.Reply.Error}
			}
			if len(out.blockers) == 0 {
				out.err = errWebCoreClosed
			}
		default:
			out.options.Analysis = *response.Reply.Export
			out.options.ProjectFiles = request.ProjectFiles
			out.plan, out.err = webexport.Plan(ctx, out.options)
		}
	}
	return out
}

var (
	errEmptyWebScript = errors.New("empty manuscript")
	errWebCoreClosed  = errors.New("Core did not return export analysis")
)

func (a *lab) syncWebExport() {
	d := &a.webExport.dialog
	select {
	case check := <-d.check:
		d.check, d.cancelCheck = nil, nil
		if d.checkingOutput {
			d.checkingOutput = false
			if check.err == nil {
				d.plan = check.plan
				d.goTo(webOutput)
			} else {
				d.problem = webCheckError(check.err)
			}
		} else {
			d.plan, d.blockers, d.checkError = check.plan, check.blockers, check.err
			d.options = check.options
			if primary := check.options.Analysis.DefaultLocale; !d.titleEdited && primary != nil {
				for language, title := range check.options.Analysis.Titles {
					if locale.Equal(language, *primary) && title != "" {
						d.title = title
						break
					}
				}
			}
		}
	default:
	}
	select {
	case cover := <-d.cover:
		d.cover = nil
		if cover.err != nil {
			d.problem = speakerMessage("webExportCoverError", map[string]any{"reason": cover.err.Error()})
		} else {
			d.options.Cover, d.coverImage = cover.path, cover.image
		}
	default:
	}
	if task := d.write; task != nil {
		select {
		case written := <-task.done:
			d.write = nil
			switch {
			case errors.Is(written.err, context.Canceled):
				d.problem = tr("webExportCancelled")
			case written.err != nil:
				d.problem = speakerMessage("webExportErrorDetail", map[string]any{"reason": written.err.Error()})
			default:
				d.result = written.result
				d.goTo(webFinished)
			}
		default:
		}
	}
}

func (d *webExportDialog) goTo(step webExportStep) {
	d.step, d.problem = step, ""
	d.focus = step == webAppearance
	d.transition.Snap(0)
}

func (a *lab) checkWebOutput() {
	d := &a.webExport.dialog
	if d.check != nil || d.cover != nil || d.preedit != "" || strings.TrimSpace(d.title) == "" {
		return
	}
	opts := d.options
	opts.Title, opts.AspectRatio = strings.TrimSpace(d.title), stageAspects[d.aspect].label
	ctx, cancel := context.WithCancel(context.Background())
	reply := make(chan webCheckResponse, 1)
	d.check, d.cancelCheck, d.checkingOutput, d.problem = reply, cancel, true, ""
	recovery, invalidate := a.recovery, a.ui.Invalidate
	go func() {
		defer recovery.recoverPanic("H5 output estimate")
		defer invalidate()
		defer cancel()
		plan, err := webexport.Plan(ctx, opts)
		reply <- webCheckResponse{plan: plan, err: err}
	}()
}

func (a *lab) dismissWebExport() {
	d := &a.webExport.dialog
	if a.files.selecting {
		return
	}
	if task := d.write; task != nil {
		task.cancelling = true
		task.cancel()
		return
	}
	if d.cancelCheck != nil {
		d.cancelCheck()
		d.cancelCheck, d.check = nil, nil
	}
	d.open, d.cover = false, nil
	a.ui.Invalidate()
}

func (a *lab) chooseWebExportDirectory() {
	d := &a.webExport.dialog
	a.pickPath(mygo.OpenDialogOptions{Title: tr("webExportFolder"), Directory: true, CreateDirectories: true,
		DefaultPath: d.options.Parent}, "", func(dir string, err error) {
		if err != nil {
			d.problem = speakerMessage("webExportErrorDetail", map[string]any{"reason": err.Error()})
		} else if dir != "" {
			d.problem, d.options.Parent = "", dir
			a.files.state.LastWebExportDir = dir
			a.persistFileState()
		}
	})
}

func (a *lab) chooseWebExportCover() {
	d := &a.webExport.dialog
	folder := d.options.Root
	if d.options.Cover != "" {
		folder = filepath.Dir(d.options.Cover)
	}
	a.pickPath(mygo.OpenDialogOptions{Title: tr("webExportCover"), DefaultPath: folder,
		Filters: []mygo.FileFilter{{Name: tr("webExportCover"), Extensions: []string{"png", "jpg", "jpeg", "webp"}}}},
		"", func(path string, err error) {
			if err != nil {
				d.problem = speakerMessage("webExportCoverError", map[string]any{"reason": err.Error()})
			} else if path != "" {
				a.setWebExportCover(path)
			}
		})
}

func (a *lab) setWebExportCover(path string) {
	d := &a.webExport.dialog
	d.problem = ""
	if path == "" {
		d.options.Cover, d.coverImage, d.cover = "", nil, nil
		return
	}
	path, err := filepath.Abs(path)
	if err != nil {
		d.problem = speakerMessage("webExportCoverError", map[string]any{"reason": err.Error()})
		return
	}
	reply := make(chan webCoverResponse, 1)
	d.cover = reply
	recovery, invalidate := a.recovery, a.ui.Invalidate
	go func() {
		defer recovery.recoverPanic("H5 cover thumbnail")
		defer invalidate()
		cover := webCoverResponse{path: path}
		file, _, err := webexport.OpenCover(path)
		if err == nil {
			defer file.Close()
			var data []byte
			if data, err = io.ReadAll(file); err == nil {
				cover.image, err = ui.DecodeBitmapScaled(data, 480)
			}
		}
		cover.err = err
		reply <- cover
	}()
}

func (a *lab) startWebExport() {
	d := &a.webExport.dialog
	if d.write != nil || d.step != webOutput || d.check != nil || d.checkError != nil || len(d.blockers) > 0 {
		return
	}
	opts := d.options
	opts.Title = strings.TrimSpace(d.title)
	opts.AspectRatio = stageAspects[d.aspect].label
	if _, err := webexport.Destination(opts.Parent, opts.Title, opts.CreateZip); err != nil {
		d.problem = speakerMessage("webExportErrorDetail", map[string]any{"reason": err.Error()})
		return
	}
	d.problem = ""
	ctx, cancel := context.WithCancel(context.Background())
	task := &webWriteTask{cancel: cancel, done: make(chan webWriteResponse, 1)}
	d.write = task
	invalidate, recovery := a.ui.Invalidate, a.recovery
	opts.Progress = func(_ int, bytes int64) {
		task.progress.Store(bytes)
		invalidate()
	}
	go func() {
		defer recovery.recoverPanic("H5 export")
		defer invalidate()
		defer cancel()
		result, err := webexport.Write(ctx, opts)
		task.done <- webWriteResponse{result, err}
	}()
}

func (a *lab) playWebExport() {
	s := &a.webExport
	url, err := s.browser.Open(s.dialog.result.Path)
	if err == nil {
		s.previewPath, s.previewURL = s.dialog.result.Path, url
		err = mygo.Shell.OpenExternal(url)
	}
	if err != nil {
		s.dialog.problem = speakerMessage("webExportErrorDetail", map[string]any{"reason": err.Error()})
	}
}

func (a *lab) reopenWebPreview() {
	if err := mygo.Shell.OpenExternal(a.webExport.previewURL); err != nil {
		a.showFileToast(err.Error())
	}
}

func (a *lab) stopWebPreview() {
	a.webExport.browser.Close()
	a.webExport.previewPath, a.webExport.previewURL = "", ""
	a.ui.Invalidate()
}
