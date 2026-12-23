package main

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

type translationImportReportDialog struct {
	open        bool
	motion      overlayMotion
	result      ktory.TranslationImportResult
	list        ui.ListState
	copiedUntil time.Time
}

func (a *lab) openTranslationImportReport(result ktory.TranslationImportResult) {
	a.files.translationReport = translationImportReportDialog{
		open:   true,
		result: result,
	}
	a.ui.Invalidate()
}

func (a *lab) dismissTranslationImportReport() {
	a.files.translationReport.open = false
	a.ui.Invalidate()
}

func (a *lab) renderTranslationImportReport(c *ui.Context, pal palette) {
	d := &a.files.translationReport
	if !d.open && d.motion.fade.Value == 0 {
		if len(d.result.Skips) != 0 {
			*d = translationImportReportDialog{}
		}
		return
	}
	_, height := c.Size()
	style := scriptDialogStyle{
		pad:       22,
		gap:       12,
		maxHeight: height - 36,
		dismiss:   a.dismissTranslationImportReport,
	}
	a.scriptSettingsDialogLook(c, pal, &d.open, &d.motion, "translation-import-report-dialog", tr("translationCSVReportTitle"), 640, func(width float32) {
		ui.Text(c, d.result.Message()).FontSize(13).TextColor(pal.text)
		if d.result.Project && d.result.FilesUpdated > 0 {
			ui.Text(c, messages().TranslationCSVReportFilesUpdated(d.result.FilesUpdated)).FontSize(12.5).TextColor(pal.speaker)
		}
		if len(d.result.Skips) == 0 {
			ui.Text(c, tr("translationCSVReportNoSkips")).FontSize(12.5).TextColor(pal.speaker)
		} else {
			ui.Box(c).Size(width, 1).Background(pal.rule).Shrink(0)
			const rowHeight = 52
			available := max(float32(rowHeight), height-260)
			listHeight := min(rowHeight*float32(min(len(d.result.Skips), 7)), available)
			ui.List(c, &d.list, len(d.result.Skips), func(i int) {
				skip := d.result.Skips[i]
				a.renderTranslationSkipRow(c, pal, width-12, rowHeight, i, skip)
			}).Size(width, listHeight).Shrink(0)
		}
		ui.Box(c).Size(width, 1).Background(pal.rule).Shrink(0)
		ui.Row(c).Width(width).Gap(8).Shrink(0).AlignItems(ui.Center).Children(func() {
			copyLabel := tr("translationCSVReportCopy")
			if remaining := d.copiedUntil.Sub(c.Now()); remaining > 0 {
				copyLabel = tr("previewErrorCopied")
				c.After(remaining)
			}
			barButton(c, copyLabel, pal, false, func() {
				c.Services().WriteClipboard(d.result.FormatReport())
				d.copiedUntil = c.Now().Add(previewCopiedFor)
			})
			ui.Box(c).Grow(1)
			barButton(c, tr("webExportDone"), pal, true, a.dismissTranslationImportReport)
		})
	}, style)
}

func (a *lab) renderTranslationSkipRow(c *ui.Context, pal palette, width, height float32, index int, skip ktory.TranslationSkip) {
	var headerParts []string
	if skip.File != "" {
		headerParts = append(headerParts, skip.File)
	}
	if skip.CSVRow > 0 {
		headerParts = append(headerParts, messages().TranslationCSVReportRow(skip.CSVRow))
	}
	if skip.ID != "" {
		headerParts = append(headerParts, skip.ID)
	}
	if skip.Locale != "" {
		headerParts = append(headerParts, skip.Locale)
	}
	headline := strings.Join(headerParts, " · ")

	var targetPath string
	if a.project.workspace != nil && skip.File != "" {
		if path, _, err := validateProjectCSVScript(a.project.workspace, skip.File); err == nil {
			targetPath = path
		}
	}

	if targetPath != "" {
		button := ui.ButtonBase(c).Key(index).Label(headline + " — " + skip.Reason).
			Size(width, height).PaddingX(10).Radius(7).Column().Justify(ui.Center).Gap(2).
			OnClick(func() {
				a.dismissTranslationImportReport()
				a.requestProjectFile(targetPath)
			})
		if button.Hovered() {
			button.Background(pal.text.Alpha(.08))
		}
		button.Children(func() {
			ui.Text(c, headline).FontSize(12.5).TextColor(pal.text).SingleLine().TruncateMiddle().Width(width - 20)
			ui.Text(c, skip.Reason).FontSize(12).TextColor(errorInk(pal.dark)).SingleLine().Width(width - 20)
		})
		return
	}

	ui.Column(c).Key(index).Size(width, height).PaddingX(10).Justify(ui.Center).Gap(2).Children(func() {
		ui.Text(c, headline).FontSize(12.5).TextColor(pal.text).SingleLine().TruncateMiddle().Width(width - 20)
		ui.Text(c, skip.Reason).FontSize(12).TextColor(errorInk(pal.dark)).SingleLine().Width(width - 20)
	})
}
