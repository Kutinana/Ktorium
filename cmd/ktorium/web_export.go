package main

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	webexport "ktorium/internal/export"
	"ktorium/internal/preview"
)

type webExportState struct {
	busy    bool
	browser webexport.BrowserPreview
	dialog  webExportDialog
}

type webExportDialog struct {
	open, focus             bool
	motion                  overlayMotion
	request                 coreRequest
	options                 webexport.Options
	aspect                  int
	title, preedit, problem string
}

func (a *lab) exportWeb() {
	if a.webExport.busy || a.webExport.dialog.open || a.files.selecting || a.files.confirm != nil {
		return
	}
	a.doc.Editor.FinishWritingInput()
	source := a.doc.Editor.Text
	title := strings.TrimSuffix(a.fileName(), filepath.Ext(a.fileName()))
	if title == "" {
		title = a.fileName()
	}
	request := a.withCoreProject(coreRequest{Mode: preview.WebExportMode, Text: source})
	folders := make(map[string][]string, len(a.stageConfig.Folders))
	for kind, paths := range a.stageConfig.Folders {
		folders[kind] = slices.Clone(paths)
	}
	a.webExport.dialog = webExportDialog{
		open: true, focus: true, request: request, aspect: a.stageConfig.aspect, title: title,
		options: webexport.Options{Source: source, Root: a.projectContext().root(), Folders: folders,
			Theme: "cinema-dark"},
	}
	a.ui.Invalidate()
}

func (a *lab) chooseWebExportDirectory(dialog *webExportDialog) {
	request, options := dialog.request, dialog.options
	options.Title = strings.TrimSpace(dialog.title)
	options.AspectRatio = stageAspects[dialog.aspect].label
	dialog.open = false
	a.pickPath(mygo.OpenDialogOptions{Title: tr("webExportFolder"), Directory: true, CreateDirectories: true}, "", func(dir string, err error) {
		if err != nil {
			a.webExportError(err)
		} else if dir != "" {
			options.Parent = dir
			a.startWebExport(request, options)
		}
	})
}

func (a *lab) chooseWebExportCover(dialog *webExportDialog) {
	if dialog.options.Root == "" {
		return
	}
	a.pickFile(tr("webExportCover"), "", []mygo.FileFilter{{Name: tr("webExportCover"), Extensions: []string{"png", "jpg", "jpeg", "webp"}}}, func(path string, err error) {
		if err != nil {
			dialog.problem = err.Error()
		} else if path != "" {
			relative, err := filepath.Rel(dialog.options.Root, path)
			if err != nil || !filepath.IsLocal(relative) {
				dialog.problem = tr("webExportCoverOutside")
				return
			}
			dialog.problem, dialog.options.Cover = "", relative
		}
	})
}

func (a *lab) renderWebExportDialog(c *ui.Context, pal palette) {
	dialog := &a.webExport.dialog
	if !dialog.open && dialog.motion.fade.Value == 0 {
		return
	}
	a.scriptSettingsDialogLook(c, pal, &dialog.open, &dialog.motion, "web-export-dialog", tr("commandFileExportWeb"), 416, func(width float32) {
		label := tr("webExportTitle")
		ui.Text(c, label).FontSize(13).TextColor(pal.speaker)
		input := ui.TextInputBase(c, &dialog.title).Label(label).Size(width, 32).Radius(6).
			PaddingX(8).FontSize(14).TextColor(pal.text).CaretColor(pal.text).
			Border(1, pal.text.Alpha(.4)).Background(popupFill(pal)).
			ObserveInput(func(event ui.InputEvent) { trackSearchPreedit(event, &dialog.preedit) })
		if dialog.focus {
			input.Focus()
			dialog.focus = false
		}
		ui.Row(c).Width(width).Gap(8).AlignItems(ui.Center).Children(func() {
			barButton(c, stageAspects[dialog.aspect].label, pal, false, func() {
				dialog.aspect = (dialog.aspect + 1) % len(stageAspects)
			})
			theme := tr("webExportThemeDark")
			if dialog.options.Theme == "warm-paper" {
				theme = tr("webExportThemePaper")
			}
			barButton(c, theme, pal, false, func() {
				if dialog.options.Theme == "warm-paper" {
					dialog.options.Theme = "cinema-dark"
				} else {
					dialog.options.Theme = "warm-paper"
				}
			})
		})
		ui.Row(c).Width(width).Gap(8).AlignItems(ui.Center).Children(func() {
			barButton(c, tr("webExportCover"), pal, false, func() { a.chooseWebExportCover(dialog) }).
				Disabled(dialog.options.Root == "" || a.files.selecting)
			if dialog.options.Cover != "" {
				ui.Text(c, filepath.Base(dialog.options.Cover)).FontSize(13).TextColor(pal.speaker).SingleLine().MinWidth(0).Grow(1)
				barButton(c, "×", pal, false, func() { dialog.options.Cover = "" })
			}
		})
		if dialog.problem != "" {
			ui.Text(c, dialog.problem).FontSize(12).TextColor(errorInk(pal.dark))
		}
		ui.Row(c).Width(width).Gap(8).Justify(ui.End).Children(func() {
			barButton(c, messages().SettingsCancel(), pal, false, func() { dialog.open = false })
			barButton(c, tr("webExportChoose"), pal, true, func() { a.chooseWebExportDirectory(dialog) }).
				Disabled(strings.TrimSpace(dialog.title) == "" || dialog.preedit != "" || a.files.selecting)
		})
	})
}

func (a *lab) startWebExport(request coreRequest, options webexport.Options) {
	a.webExport.busy = true
	a.showFileToast(tr("webExportWorking"))
	go func() {
		defer a.recovery.recoverPanic("H5 export")
		result, err := a.writeWebExport(request, options)
		mygo.RunOnMain(func() {
			a.webExport.busy = false
			if err != nil {
				a.webExportError(err)
			} else {
				a.showWebExport(result)
			}
			a.ui.Invalidate()
		})
	}()
}

func (a *lab) writeWebExport(request coreRequest, options webexport.Options) (webexport.Result, error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	core, err := a.recovery.openPreviewCore(ctx)
	if err != nil {
		return webexport.Result{}, err
	}
	defer core.Close()
	if err := core.Send(request); err != nil {
		return webexport.Result{}, err
	}
	response, ok := <-core.Replies()
	if !ok {
		return webexport.Result{}, fmt.Errorf("Core closed before export analysis")
	}
	if response.Err != nil {
		return webexport.Result{}, response.Err
	}
	if response.Reply.Export == nil || !response.Reply.OK {
		var messages []string
		for _, issue := range response.Reply.Diagnostics {
			messages = append(messages, fmt.Sprintf("%d: %s", issue.Line, issue.Message))
		}
		if len(messages) == 0 && response.Reply.Error != nil {
			messages = append(messages, response.Reply.Error.Message)
		}
		if len(messages) == 0 {
			messages = append(messages, "Core export analysis failed")
		}
		return webexport.Result{}, fmt.Errorf("%s", strings.Join(messages, "\n"))
	}
	options.Analysis = *response.Reply.Export
	options.ProjectFiles = request.ProjectFiles
	return webexport.Write(ctx, options)
}

func (a *lab) webExportError(err error) {
	first, _, _ := strings.Cut(err.Error(), "\n")
	a.files.notice = &fileNotice{Text: tr("webExportFailed") + " · " + first, Error: true, Dismissible: true,
		Actions: []fileNoticeAction{a.webExportDetails(tr("webExportFailed"), err.Error(), mygo.MessageError)}}
	a.ui.Invalidate()
}

func (a *lab) webExportDetails(title, detail string, kind mygo.MessageType) fileNoticeAction {
	return fileNoticeAction{Label: tr("webExportDetails"), Run: func() {
		parent := a.window
		if parent == nil {
			return
		}
		go func() {
			defer a.recovery.recoverPanic("H5 export details")
			_, _ = mygo.Dialog.Message(mygo.MessageOptions{Parent: parent, Type: kind, Title: title,
				Message: title, Detail: detail})
		}()
	}}
}

func (a *lab) showWebExport(result webexport.Result) {
	message := speakerMessage("webExportSummary", map[string]any{
		"files": result.Files, "size": fmt.Sprintf("%.1f MiB", float64(result.Bytes)/(1024*1024)), "warnings": len(result.Warnings),
	})
	var details string
	if len(result.Warnings) > 0 {
		diagnostics := make([]string, 0, len(result.Warnings))
		for _, problem := range result.Warnings {
			item := problem.Message
			if problem.Line > 0 {
				item = fmt.Sprintf("%d: %s", problem.Line, item)
			}
			diagnostics = append(diagnostics, item)
		}
		details = strings.Join(diagnostics, "\n")
	}
	a.webExport.browser.Clear()
	a.files.notice = &fileNotice{Text: message, Dismissible: true, onDismiss: a.webExport.browser.Clear,
		Actions: []fileNoticeAction{
			{Label: tr("webExportReveal"), Run: func() {
				if err := mygo.Shell.OpenPath(result.Path); err != nil {
					a.showFileToastFor(err.Error(), 6*time.Second)
				}
			}},
			{Label: tr("webExportPreview"), Run: func() {
				url, err := a.webExport.browser.Open(result.Path)
				if err == nil {
					err = mygo.Shell.OpenExternal(url)
				}
				if err != nil {
					a.showFileToastFor(err.Error(), 6*time.Second)
				}
			}},
		}}
	if details != "" {
		a.files.notice.Actions = append(a.files.notice.Actions, a.webExportDetails(message, details, mygo.MessageWarning))
	}
}
