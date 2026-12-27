package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	webexport "ktorium/internal/export"
	"ktorium/internal/locale"
	"ktorium/motion"
)

const (
	webDialogWidth = 600
	webDialogInset = 20
	webSectionGap  = 16
)

var webSteps = [...]string{"webExportStepCheck", "webExportStepAppearance", "webExportStepOutput", "webExportStepFinished"}

func (a *lab) renderWebExportDialog(c *ui.Context, pal palette) {
	a.syncWebExport()
	d := &a.webExport.dialog
	if !d.open && d.motion.fade.Value == 0 {
		return
	}
	_, height := c.Size()
	limit := max(float32(1), min(560, height-64))
	style := scriptDialogStyle{pad: webDialogInset, gap: webSectionGap, maxHeight: limit, dismiss: a.dismissWebExport}
	a.scriptSettingsDialogLook(c, pal, &d.open, &d.motion, "web-export-dialog", tr("commandFileExportWeb"), webDialogWidth,
		func(width float32) {
			a.renderWebExportStepper(c, pal, width)
			if step(&d.transition, 1, a.frameDelta(), motion.Layout, false, a.reduceMotion(c)) {
				c.AnimationFrame()
			}
			ui.Scroll(c).Key(int(d.step)).Width(width).MaxHeight(max(1, limit-170)).Shrink(1).
				Opacity(float32(.45 + .55*d.transition.Value)).Children(func() {
				ui.Column(c).Width(width).Gap(webSectionGap).Children(func() {
					switch d.step {
					case webCheck:
						a.renderWebExportCheck(c, pal, width)
					case webAppearance:
						ui.Box(c).Width(width).Disabled(d.checkingOutput).Children(func() { a.renderWebExportAppearance(c, pal, width) })
					case webOutput:
						a.renderWebExportOutput(c, pal, width)
					case webFinished:
						a.renderWebExportFinished(c, pal)
					}
					if d.problem != "" {
						ui.Text(c, d.problem).FontSize(12).TextColor(errorInk(pal.dark))
					}
				})
			})
			a.renderWebExportActions(c, pal, width)
		}, style)
}

func (a *lab) renderWebExportStepper(c *ui.Context, pal palette, width float32) {
	d := &a.webExport.dialog
	const gap = 6
	slot := max(1, (width-gap*(float32(len(webSteps))-1))/float32(len(webSteps)))
	ui.Row(c).Width(width).MinHeight(31).Shrink(0).Gap(gap).AlignItems(ui.Center).Children(func() {
		for i, key := range webSteps {
			index := webExportStep(i)
			label := tr(key)
			ink := pal.speaker.Alpha(.5)
			if index <= d.step {
				ink = pal.text
			}
			if index < d.step {
				ink = webSuccessInk(pal)
			}
			render := func() {
				ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Children(func() {
					mark := strconv.Itoa(i + 1)
					if index < d.step {
						mark = "✓"
					}
					dot := ui.Box(c).Size(20, 20).Shrink(0).Radius(10).Center()
					markInk := ink
					if index == d.step {
						dot.Background(ink)
						markInk = pal.paper
					} else {
						dot.Background(ink.Alpha(.10))
					}
					dot.Children(func() { ui.Text(c, mark).FontSize(11).TextColor(markInk) })
					ui.Text(c, label).FontSize(12).MinWidth(0).TextColor(ink)
				})
			}
			if index < d.step && d.write == nil && d.check == nil && !a.files.selecting {
				ui.ButtonBase(c).Key(key).Label(label).Width(slot).MinWidth(0).Padding(4).Radius(6).
					OnClick(func() { d.goTo(index) }).Children(render)
			} else {
				ui.Box(c).Key(key).Width(slot).MinWidth(0).Padding(4).Children(render)
			}
		}
	})
}

func (a *lab) renderWebExportActions(c *ui.Context, pal palette, width float32) {
	d := &a.webExport.dialog
	ui.Row(c).Width(width).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
		switch {
		case d.step > webCheck && d.write == nil:
			barButton(c, tr("webExportBack"), pal, false, func() { d.goTo(d.step - 1) }).Disabled(a.files.selecting || d.checkingOutput)
		case d.step == webCheck && d.check == nil && d.checkError == nil && len(d.blockers) == 0:
			ui.Text(c, speakerMessage("webExportEstimated", map[string]any{"size": webSize(d.plan.EstimatedBytes)})).
				FontSize(11).TextColor(pal.speaker)
		}
		ui.Box(c).Grow(1)
		cancel := tr("settingsCancel")
		if d.write != nil && d.write.cancelling {
			cancel = tr("webExportCancelling")
		}
		barButton(c, cancel, pal, false, a.dismissWebExport).Disabled(a.files.selecting || d.write != nil && d.write.cancelling)
		switch d.step {
		case webCheck:
			barButton(c, tr("webExportNext"), pal, true, func() { d.goTo(webAppearance) }).
				Disabled(d.check != nil || d.checkError != nil || len(d.blockers) > 0)
		case webAppearance:
			next := tr("webExportNext")
			if d.checkingOutput {
				next = tr("webExportChecking")
			}
			barButton(c, next, pal, true, a.checkWebOutput).
				Disabled(strings.TrimSpace(d.title) == "" || d.preedit != "" || a.files.selecting || d.cover != nil || d.checkingOutput)
		case webOutput:
			_, err := webexport.Destination(d.options.Parent, d.title, d.options.CreateZip)
			barButton(c, tr("webExportStart"), pal, true, a.startWebExport).Disabled(err != nil || d.write != nil || a.files.selecting)
		case webFinished:
			barButton(c, tr("webExportDone"), pal, true, a.dismissWebExport)
		}
	})
}

func (a *lab) renderWebExportCheck(c *ui.Context, pal palette, width float32) {
	d := &a.webExport.dialog
	analysis := d.options.Analysis
	ready := d.check == nil && d.checkError == nil && len(d.blockers) == 0
	scope := d.scriptName
	if analysis.EntryPath != "" {
		scope = speakerMessage("webExportScopeProject", map[string]any{"entry": analysis.EntryPath, "count": webScriptCount(analysis.Files)})
	}
	languages := slices.Clone(analysis.Locales)
	if primary := analysis.DefaultLocale; primary != nil {
		languages = slices.DeleteFunc(languages, func(lang string) bool { return locale.Equal(lang, *primary) })
		languages = append([]string{speakerMessage("webExportDefaultLocale", map[string]any{"locale": *primary})}, languages...)
	} else if ready {
		languages = append([]string{tr("previewFollowScript")}, languages...)
	}
	style, assets := tr("webExportUnknown"), tr("webExportUnknown")
	if ready {
		assets = speakerMessage("webExportAssets", map[string]any{"count": d.plan.AssetCount, "size": webSize(d.plan.EstimatedBytes)})
		switch {
		case d.plan.HasCustomCSS:
			style = tr("webExportHasCSS")
			if d.plan.SpeakerFont || d.plan.ContentFont {
				style += " · " + tr("webExportHasFonts")
			}
		case d.plan.SpeakerFont || d.plan.ContentFont:
			style = tr("webExportHasFonts")
		default:
			style = tr("webExportSystemFonts")
		}
	}
	if len(languages) == 0 {
		languages = []string{tr("webExportUnknown")}
	}
	columns := (width - webSectionGap) / 2
	card := func(key, value string, ink ui.Color) {
		webCard(c, pal).Width(columns).MinHeight(53).Children(func() {
			ui.Text(c, tr(key)).FontSize(11).TextColor(pal.speaker)
			ui.Text(c, value).FontSize(13).TextColor(ink)
		})
	}
	ui.Column(c).Width(width).Gap(webSectionGap).Children(func() {
		ui.Row(c).Width(width).Gap(webSectionGap).AlignItems(ui.Stretch).Children(func() {
			card("webExportScope", scope, pal.text)
			card("webExportLanguages", strings.Join(languages, " · "), pal.text)
		})
		ui.Row(c).Width(width).Gap(webSectionGap).AlignItems(ui.Stretch).Children(func() {
			card("webExportAssetsTitle", assets, pal.text)
			ink := pal.text
			if d.plan.HasCustomCSS {
				ink = webSuccessInk(pal)
			}
			card("webExportStyleFonts", style, ink)
		})
	})
	switch {
	case d.check != nil:
		ui.Text(c, tr("webExportChecking")).FontSize(13).TextColor(pal.speaker)
	case !ready:
		webCard(c, pal).Width(width).Children(func() {
			ui.Text(c, tr("webExportBlockers")).FontSize(13).TextColor(errorInk(pal.dark))
			if d.checkError != nil {
				ui.Text(c, webCheckError(d.checkError)).FontSize(12).TextColor(pal.text)
			}
			for _, issue := range d.blockers {
				path, line := issue.Params.Path, issue.Line
				var onClick func()
				if a.canJumpDiagnosticLocation(path, line) {
					onClick = func() {
						a.dismissWebExport()
						a.jumpToDiagnosticLocation(path, line)
					}
				}
				webDiagnosticLine(c, diagnosticLocation(path, d.scriptName, line), webScriptDiagnostic(issue), pal, errorInk(pal.dark), onClick)
			}
			barButton(c, tr("webExportRecheck"), pal, false, a.checkWebExport).AlignSelf(ui.Start)
		})
	case len(d.plan.Warnings) == 0:
		ui.Text(c, "✓  "+tr("webExportCheckPassed")).FontSize(13).TextColor(webSuccessInk(pal))
	default:
		a.renderWebWarnings(c, pal, d.plan.Warnings)
	}
}

func webScriptDiagnostic(issue coreError) string {
	for _, rule := range []struct{ prefix, suffix, key string }{
		{"This condition needs a host evaluator: ", "", "webExportIssueCondition"},
		{"Unsupported external clock: ", "", "webExportIssueClock"},
		{"Section '", "' must be in the exported script.", "webExportIssueSection"},
		{"Speaker '", "' is declared in another manuscript. Copy its declaration into the exported script.", "webExportIssueSpeaker"},
	} {
		if detail, ok := strings.CutPrefix(issue.Message, rule.prefix); ok && strings.HasSuffix(detail, rule.suffix) {
			return speakerMessage(rule.key, map[string]any{"reason": strings.TrimSuffix(detail, rule.suffix)})
		}
	}
	return coreDiagnosticMessage(issue)
}

func webCheckError(err error) string {
	switch {
	case errors.Is(err, errEmptyWebScript):
		return tr("webExportEmpty")
	case errors.Is(err, errWebCoreClosed):
		return tr("webExportCoreError")
	}
	return speakerMessage("webExportCheckError", map[string]any{"reason": err.Error()})
}

func (a *lab) renderWebExportAppearance(c *ui.Context, pal palette, width float32) {
	d := &a.webExport.dialog
	layout := ui.Row(c).Width(width).Gap(webSectionGap).AlignItems(ui.Start)
	left, right := min(320, width-176), min(220, width-min(320, width-176)-webSectionGap)
	if width < 430 {
		layout = layout.Column()
		left, right = width, min(220, width)
	}
	layout.Children(func() {
		ui.Column(c).Width(left).Gap(webSectionGap).Shrink(0).Children(func() {
			ui.Column(c).Width(left).Gap(5).Children(func() {
				label := tr("webExportTitle")
				ui.Text(c, label).FontSize(13).TextColor(pal.speaker)
				input := ui.TextInputBase(c, &d.title).Label(label).Size(left, 32).Radius(6).PaddingX(8).
					FontSize(14).TextColor(pal.text).CaretColor(pal.text).Border(1, pal.text.Alpha(.28)).Background(popupFill(pal)).
					ObserveInput(func(event ui.InputEvent) { trackSearchPreedit(event, &d.preedit) }).
					OnChange(func() { d.titleEdited = true })
				if d.focus {
					input.Focus()
					d.focus = false
				}
				if len(d.options.Analysis.Titles) > 0 {
					ui.Text(c, tr("webExportTitleFallback")).FontSize(11).TextColor(pal.speaker)
				}
			})
			aspect := settingRow{id: "web-aspect", choiceLabel: func(s string) string { return s }}
			for i, value := range stageAspects {
				aspect.options = append(aspect.options, settingChoice{value.label, i == d.aspect, func() { d.aspect = i }})
			}
			webExportSegments(c, pal, "webExportAspect", aspect)
			webExportSegments(c, pal, "webExportTheme", settingRow{id: "web-theme", options: []settingChoice{
				{"webExportThemeDark", d.options.Theme == "cinema-dark", func() { d.options.Theme = "cinema-dark" }},
				{"webExportThemePaper", d.options.Theme == "warm-paper", func() { d.options.Theme = "warm-paper" }},
			}})
			a.renderWebExportCoverOptions(c, pal, left)
		})
		renderWebCoverPreview(c, pal, d, right)
	})
}

func webExportSegments(c *ui.Context, pal palette, label string, row settingRow) {
	ui.Column(c).Key(row.id).Gap(5).Children(func() {
		ui.Text(c, tr(label)).FontSize(13).TextColor(pal.speaker)
		settingSegments(c, pal, row, measureSettingControl(c, row), nil)
	})
}

func (a *lab) renderWebExportCoverOptions(c *ui.Context, pal palette, width float32) {
	d := &a.webExport.dialog
	ui.Column(c).Width(width).Gap(6).Children(func() {
		ui.Text(c, tr("webExportCoverOptional")).FontSize(13).TextColor(pal.speaker)
		label := tr("webExportCover")
		if d.cover != nil {
			label = tr("webExportCoverLoading")
		} else if d.coverImage != nil {
			label = tr("webExportCoverReplace")
		}
		const height = 78
		ink := ui.Hex("#ffffff")
		slot := ui.ButtonBase(c).Key("web-export-cover-picker").Label(label).Size(width, height).
			Radius(8).Clip().Background(ui.Hex("#0e0d0c")).Cursor(ui.CursorPointer).
			Disabled(a.files.selecting || d.cover != nil).OnClick(a.chooseWebExportCover)
		border := ink.Alpha(.32)
		if slot.Hovered() {
			border = ink.Alpha(.86)
		}
		slot.DrawOver(func(out *ui.Painter, box ui.Rect) {
			out.Stroke(box, border, 8, 1)
		}).Children(func() {
			if d.coverImage != nil {
				ui.Image(c, d.coverImage).Absolute().Size(width, height).Fit(ui.Cover)
				ui.Box(c).Absolute().Size(width, height).Gradient(ui.RGBA(0, 0, 0, .18), ui.RGBA(0, 0, 0, .75), 180)
			}
			ui.Column(c).Absolute().Size(width, height).AlignItems(ui.Center).Justify(ui.Center).Gap(3).Children(func() {
				if d.cover == nil {
					ui.Text(c, "+").FontSize(28).FixedLineHeight(27).TextColor(ink)
				}
				ui.Text(c, label).FontSize(12).FontWeight(600).TextColor(ink)
			})
		})
		if d.options.Cover != "" {
			ui.Row(c).Width(width).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, filepath.Base(d.options.Cover)).FontSize(12).MinWidth(0).Grow(1).SingleLine().Ellipsis("…").
					TextColor(pal.text).Tooltip(d.options.Cover)
				label := tr("webExportCoverClear")
				ink := errorInk(pal.dark)
				clear := ui.ButtonBase(c).Key("web-export-cover-clear").Label(label).Height(28).PaddingX(8).Radius(6).
					Center().Background(ink.Alpha(.11)).Cursor(ui.CursorPointer).
					Disabled(a.files.selecting || d.cover != nil).OnClick(func() { a.setWebExportCover("") })
				if clear.Hovered() {
					clear.Background(ink.Alpha(.20))
				}
				clear.Children(func() { ui.Text(c, label).FontSize(12).FontWeight(600).TextColor(ink) })
			})
		}
	})
}

func renderWebCoverPreview(c *ui.Context, pal palette, d *webExportDialog, width float32) {
	height := width / stageAspects[d.aspect].ratio
	fill, ink := ui.Hex("#1b1815"), ui.Hex("#f2eae0")
	if d.options.Theme == "warm-paper" {
		fill, ink = ui.Hex("#f0dfc5"), ui.Hex("#38281d")
	}
	ui.Column(c).Width(width).Gap(6).Shrink(0).Children(func() {
		ui.Box(c).Key("web-export-cover-preview").Size(width, height).Radius(8).Clip().Background(fill).
			Children(func() {
				titleInk := ink
				if d.coverImage != nil {
					titleInk = ui.Hex("#f2eae0")
					ui.Image(c, d.coverImage).Absolute().Size(width, height).Fit(ui.Cover)
					ui.Box(c).Absolute().Size(width, height).LinearGradient(ui.LinearGradient{From: ui.Hex("#100d0b").Alpha(.33),
						To: ui.Hex("#100d0b").Alpha(.88), Angle: 180})
				}
				ui.Column(c).Absolute().Size(width, height).Padding(12).Gap(7).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
					ui.Text(c, d.title).MaxWidth(max(1, width-24)).FontSize(17).FontWeight(600).MaxLines(2).
						Ellipsis("…").TextAlign(ui.Center).TextColor(titleInk)
					ui.Box(c).Radius(4).Padding(3, 7).Background(fill).Border(1, ink.Alpha(.34)).Children(func() {
						ui.Text(c, tr("webExportRead")).FontSize(10).TextColor(ink)
					})
				})
			})
		ui.Text(c, tr("webExportCoverSample")).FontSize(11).TextColor(pal.speaker).AlignSelf(ui.Center)
	})
}

func (a *lab) renderWebExportOutput(c *ui.Context, pal palette, width float32) {
	d := &a.webExport.dialog
	destination, err := webexport.Destination(d.options.Parent, d.title, d.options.CreateZip)
	ui.Column(c).Width(width).Gap(5).Children(func() {
		ui.Text(c, tr("webExportLocation")).FontSize(13).TextColor(pal.speaker)
		ui.Row(c).Width(width).Gap(6).AlignItems(ui.Center).Children(func() {
			parent := d.options.Parent
			if parent == "" {
				parent = tr("webExportNoFolder")
			}
			ui.Box(c).Grow(1).MinWidth(0).Height(32).PaddingX(8).Radius(6).Border(1, pal.text.Alpha(.24)).
				Justify(ui.Center).Children(func() {
				ui.Text(c, parent).FontSize(12).SingleLine().Ellipsis("…").TextColor(pal.text).Tooltip(parent)
			})
			barButton(c, tr("webExportChangeFolder"), pal, false, a.chooseWebExportDirectory).Disabled(a.files.selecting || d.write != nil)
		})
		if err == nil {
			ui.Text(c, destination+string(filepath.Separator)).FontSize(12).TextColor(pal.text)
			if d.options.CreateZip {
				ui.Text(c, speakerMessage("webExportZipPreview", map[string]any{"path": destination + ".zip"})).FontSize(12).TextColor(pal.text)
			}
		} else if d.options.Parent != "" {
			ui.Text(c, tr("webExportFolderUnavailable")).FontSize(12).TextColor(errorInk(pal.dark))
		}
		ui.Checkbox(c, &d.options.CreateZip, tr("webExportCreateZip")).Disabled(a.files.selecting || d.write != nil)
		ui.Text(c, tr("webExportLocationHelp")).FontSize(11).TextColor(pal.speaker)
	})
	theme := tr("webExportThemeDark")
	if d.options.Theme == "warm-paper" {
		theme = tr("webExportThemePaper")
	}
	summary := [][2]string{
		{"webExportTitle", d.title},
		{"webExportLook", stageAspects[d.aspect].label + " · " + theme},
		{"webExportSummaryContents", speakerMessage("webExportCounts", map[string]any{
			"scripts": webScriptCount(d.options.Analysis.Files), "assets": d.plan.AssetCount})},
		{"webExportSize", webSize(d.plan.EstimatedBytes)},
		{"webExportWarnings", strconv.Itoa(len(d.plan.Warnings))},
	}
	webCard(c, pal).Width(width).Children(func() {
		for _, item := range summary {
			ui.Row(c).Width(max(1, width-24)).Gap(8).Justify(ui.SpaceBetween).Children(func() {
				ui.Text(c, tr(item[0])).FontSize(12).MinWidth(0).TextColor(pal.speaker)
				ui.Text(c, item[1]).MaxWidth(width * .62).MinWidth(0).FontSize(12).TextColor(pal.text).TextAlign(ui.End)
			})
		}
	})
	if d.write != nil {
		fraction := min(.98, float32(d.write.progress.Load())/float32(max(1, d.plan.EstimatedBytes)))
		ui.Column(c).Width(width).Gap(6).Children(func() {
			ui.Text(c, tr("webExportWorking")).FontSize(13).TextColor(pal.text)
			ui.Box(c).Size(width, 5).Radius(2.5).Background(pal.text.Alpha(.12)).Children(func() {
				ui.Box(c).Size(width*fraction, 5).Radius(2.5).Background(pal.text)
			})
		})
	}
}

func (a *lab) renderWebExportFinished(c *ui.Context, pal palette) {
	d := &a.webExport.dialog
	name := filepath.Base(d.result.Path)
	zipName := ""
	if d.result.ZipPath != "" {
		zipName = filepath.Base(d.result.ZipPath)
	}
	webCard(c, pal).Children(func() {
		ui.Text(c, "✓  "+speakerMessage("webExportFinishedSummary", map[string]any{"name": name,
			"files": d.result.Files, "size": webSize(d.result.Bytes)})).FontSize(14).TextColor(webSuccessInk(pal))
		if zipName != "" {
			ui.Text(c, speakerMessage("webExportFinishedZip", map[string]any{"name": zipName,
				"size": webSize(d.result.ZipBytes)})).FontSize(12).TextColor(pal.speaker)
		}
		if len(d.result.Warnings) != 0 {
			mark := "  ▾"
			if d.detail {
				mark = "  ▴"
			}
			barButton(c, speakerMessage("webExportWarningCount", map[string]any{"count": len(d.result.Warnings)})+mark,
				pal, false, func() { d.detail = !d.detail }).AlignSelf(ui.Start)
		}
	})
	if d.detail && len(d.result.Warnings) > 0 {
		a.renderWebWarnings(c, pal, d.result.Warnings)
	}
	ui.Column(c).Gap(6).Children(func() {
		ui.Row(c).Gap(8).Children(func() {
			barButton(c, tr("webExportPreview"), pal, true, a.playWebExport)
			barButton(c, tr("webExportReveal"), pal, false, func() {
				if err := mygo.Shell.OpenPath(d.result.Path); err != nil {
					d.problem = speakerMessage("webExportErrorDetail", map[string]any{"reason": err.Error()})
				}
			})
			if d.result.ZipPath != "" {
				barButton(c, tr("webExportRevealZip"), pal, false, func() {
					mygo.Shell.ShowItemInFolder(d.result.ZipPath)
				})
			}
		})
		if a.webExport.previewPath == d.result.Path && a.webExport.previewURL != "" {
			ui.Text(c, tr("webExportPreviewRunning")+" · "+a.webExport.previewURL).FontSize(11).TextColor(webSuccessInk(pal))
		}
	})
	webCard(c, pal).Children(func() {
		ui.Text(c, tr("webExportUsage")).FontSize(13).TextColor(pal.text)
		ui.Text(c, tr("webExportUsageLocal")).FontSize(12).TextColor(pal.speaker)
		publish := speakerMessage("webExportUsagePublishFolder", map[string]any{"name": name})
		if zipName != "" {
			publish = speakerMessage("webExportUsagePublish", map[string]any{"name": name, "zip": zipName})
		}
		ui.Text(c, publish).FontSize(12).TextColor(pal.speaker)
	})
}

func (a *lab) renderWebWarnings(c *ui.Context, pal palette, warnings []webexport.Diagnostic) {
	webCard(c, pal).Children(func() {
		ink := untranslatedColor(pal.dark)
		ui.Text(c, tr("webExportWarnings")).FontSize(13).TextColor(ink)
		for _, warning := range warnings {
			path, line := warning.File, warning.Line
			var onClick func()
			if a.canJumpDiagnosticLocation(path, line) {
				onClick = func() {
					a.dismissWebExport()
					a.jumpToDiagnosticLocation(path, line)
				}
			}
			webDiagnosticLine(c, diagnosticLocation(path, a.webExport.dialog.scriptName, line),
				webWarningText(warning), pal, ink, onClick)
		}
	})
}

func webWarningText(w webexport.Diagnostic) string {
	params := map[string]any{"id": w.Params.ID, "path": w.Params.Path, "reason": w.Params.Detail}
	key := map[string]string{
		"asset.missing": "webExportWarnMissing", "asset.large-png": "webExportWarnPNG", "asset.large-wav": "webExportWarnWAV",
		"audio.ogg-only": "webExportWarnOgg", "story.music-clock": "webExportWarnMusic", "export.size": "webExportWarnSize",
		"css.asset-unavailable": "webExportWarnCSS", "stage.invalid-argument": "webExportWarnStage",
		"font.config": "webExportWarnFontConfig", "font.unavailable": "webExportWarnFont",
	}[w.Code]
	if key == "" {
		return w.Message
	}
	return speakerMessage(key, params)
}

func diagnosticLocation(file, fallback string, line int) string {
	if line <= 0 {
		return file
	}
	if file == "" {
		file = fallback
	}
	return fmt.Sprintf("%s:%d", file, line)
}

func webDiagnosticLine(c *ui.Context, location, message string, pal palette, accent ui.Color, onClick func()) {
	body := func() {
		ui.Box(c).Size(5, 5).Shrink(0).MarginTop(6).Radius(2.5).Background(accent)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			if location != "" {
				ui.Text(c, location).FontSize(11).TextColor(accent)
			}
			ui.Text(c, message).FontSize(12).TextColor(pal.text)
		})
	}
	if onClick == nil {
		ui.Row(c).Gap(6).AlignItems(ui.Start).Children(body)
		return
	}
	label := message
	if location != "" {
		label = location + " " + message
	}
	row := ui.ButtonBase(c).Label(label).FillWidth().Padding(4).Radius(6).
		Row().Gap(6).AlignItems(ui.Start).OnClick(onClick)
	if row.Hovered() {
		row.Background(pal.text.Alpha(.06))
	}
	row.Children(body)
}

func (a *lab) renderWebPreviewStatus(c *ui.Context, pal palette, width float32) {
	ui.Row(c).Size(max(1, width-32), 40).Shrink(0).AlignItems(ui.Center).Children(func() {
		ui.Row(c).FillWidth().Height(32).PaddingX(8).Gap(4).Radius(8).Background(webSuccessInk(pal).Alpha(.10)).
			AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("webExportPreviewRunning")).FontSize(12).TextColor(webSuccessInk(pal)).MinWidth(0).SingleLine().Grow(1)
			barButton(c, tr("webExportPreviewReopen"), pal, false, a.reopenWebPreview)
			barButton(c, tr("webExportPreviewStop"), pal, false, a.stopWebPreview)
		})
	})
}

func webCard(c *ui.Context, pal palette) ui.Element {
	return ui.Column(c).Radius(8).Background(pal.text.Alpha(.04)).Padding(12).Gap(6)
}

func webSuccessInk(pal palette) ui.Color {
	if pal.dark {
		return ui.Hex("#a2d7a7")
	}
	return ui.Hex("#287140")
}

func webScriptCount(files []string) int {
	count := 0
	for _, file := range files {
		if file != "_project.ktr" {
			count++
		}
	}
	return max(1, count)
}

func webSize(bytes int64) string {
	return fmt.Sprintf("%.1f MiB", float64(bytes)/(1024*1024))
}
