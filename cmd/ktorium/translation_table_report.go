package main

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/project"
)

type translationImportPreviewDialog struct {
	open      bool
	motion    overlayMotion
	workspace *project.Workspace
	plan      ktory.ProjectTranslationImportPlan
	list      ui.ListState
	rows      []translationPreviewRow
}

type translationPreviewRowKind uint8

const (
	previewRowSection translationPreviewRowKind = iota
	previewRowFile
	previewRowChange
	previewRowSkip
)

type translationPreviewRow struct {
	kind     translationPreviewRowKind
	headline string
	detail   string
	isError  bool
}

type translationRecoveryState struct {
	result  ktory.TranslationImportResult
	backups []ktory.ProjectTranslationFilePlan
}

func (s *translationRecoveryState) active() bool {
	return len(s.backups) > 0 || len(s.result.RecoveryNeeded) > 0
}

func (s *translationRecoveryState) needsRecovery() bool {
	return len(s.result.RecoveryNeeded) > 0
}

func cloneTranslationImportResult(res ktory.TranslationImportResult) ktory.TranslationImportResult {
	res.ChangedFiles = slices.Clone(res.ChangedFiles)
	res.RestoredFiles = slices.Clone(res.RestoredFiles)
	res.RecoveryNeeded = slices.Clone(res.RecoveryNeeded)
	res.Changes = slices.Clone(res.Changes)
	res.Skips = slices.Clone(res.Skips)
	return res
}

type translationImportReportDialog struct {
	open        bool
	motion      overlayMotion
	result      ktory.TranslationImportResult
	backups     []ktory.ProjectTranslationFilePlan
	list        ui.ListState
	rows        []translationReportRow
	copiedUntil time.Time
}

type translationReportRowKind uint8

const (
	reportRowSection translationReportRowKind = iota
	reportRowChangedFile
	reportRowRestoredFile
	reportRowRecovery
	reportRowSkip
)

type translationReportRow struct {
	kind     translationReportRowKind
	headline string
	detail   string
	file     string
	skip     ktory.TranslationSkip
}

func (a *lab) openTranslationImportPreview(workspace *project.Workspace, plan ktory.ProjectTranslationImportPlan) {
	a.files.translationPreview = translationImportPreviewDialog{
		open:      true,
		workspace: workspace,
		plan:      plan,
		rows:      buildTranslationPreviewRows(plan),
	}
	a.ui.Invalidate()
}

func (a *lab) dismissTranslationImportPreview() {
	a.files.translationPreview.open = false
	a.ui.Invalidate()
}

func buildTranslationPreviewRows(plan ktory.ProjectTranslationImportPlan) []translationPreviewRow {
	msgs := messages()
	var rows []translationPreviewRow
	if len(plan.Files) > 0 {
		rows = append(rows, translationPreviewRow{
			kind:     previewRowSection,
			headline: msgs.TranslationCSVPreviewFiles(len(plan.Files)),
		})
		for _, file := range plan.Files {
			detail := msgs.TranslationCSVPreviewFileCounts(file.Changed, file.Added)
			if file.Active {
				detail += " · " + msgs.TranslationCSVPreviewActive()
			}
			rows = append(rows, translationPreviewRow{
				kind:     previewRowFile,
				headline: file.Relative,
				detail:   detail,
			})
		}
	}
	if len(plan.Result.Changes) > 0 {
		rows = append(rows, translationPreviewRow{
			kind:     previewRowSection,
			headline: msgs.TranslationCSVPreviewChanges(len(plan.Result.Changes)),
		})
		for _, change := range plan.Result.Changes {
			var parts []string
			if change.File != "" {
				parts = append(parts, change.File)
			}
			if change.CSVRow > 0 {
				parts = append(parts, msgs.TranslationCSVReportRow(change.CSVRow))
			}
			if change.ID != "" {
				parts = append(parts, change.ID)
			}
			if change.Locale != "" {
				parts = append(parts, change.Locale)
			}
			detail := "+ " + singleLinePreview(change.After)
			if !change.Added {
				detail = singleLinePreview(change.Before) + " → " + singleLinePreview(change.After)
			}
			rows = append(rows, translationPreviewRow{
				kind:     previewRowChange,
				headline: strings.Join(parts, " · "),
				detail:   detail,
			})
		}
	}
	if len(plan.Result.Skips) > 0 {
		rows = append(rows, translationPreviewRow{
			kind:     previewRowSection,
			headline: msgs.TranslationCSVPreviewSkips(len(plan.Result.Skips)),
		})
		for _, skip := range plan.Result.Skips {
			rows = append(rows, translationPreviewRow{
				kind:     previewRowSkip,
				headline: formatSkipHeadline(skip),
				detail:   skip.Reason,
				isError:  true,
			})
		}
	}
	return rows
}

func singleLinePreview(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", " ↵ "), "\n", " ↵ ")
	return strings.TrimSpace(s)
}

func formatSkipHeadline(skip ktory.TranslationSkip) string {
	var parts []string
	if skip.File != "" {
		parts = append(parts, skip.File)
	}
	if skip.CSVRow > 0 {
		parts = append(parts, messages().TranslationCSVReportRow(skip.CSVRow))
	}
	if skip.ID != "" {
		parts = append(parts, skip.ID)
	}
	if skip.Locale != "" {
		parts = append(parts, skip.Locale)
	}
	return strings.Join(parts, " · ")
}

func (a *lab) renderTranslationImportPreview(c *ui.Context, pal palette) {
	d := &a.files.translationPreview
	if !d.open && d.motion.fade.Value == 0 {
		if len(d.rows) != 0 || d.workspace != nil {
			*d = translationImportPreviewDialog{}
		}
		return
	}
	_, height := c.Size()
	style := scriptDialogStyle{
		pad:       22,
		gap:       12,
		maxHeight: height - 36,
		dismiss:   a.dismissTranslationImportPreview,
	}
	a.scriptSettingsDialogLook(c, pal, &d.open, &d.motion, "translation-import-preview-dialog", tr("translationCSVPreviewTitle"), 672, func(width float32) {
		summary := messages().TranslationCSVPreviewSummary(len(d.plan.Files), d.plan.Result.Changed, d.plan.Result.Added, d.plan.Result.Skipped)
		ui.Text(c, summary).FontSize(13).TextColor(pal.text)
		if len(d.plan.Files) == 0 {
			ui.Text(c, tr("translationCSVPreviewEmpty")).FontSize(12.5).TextColor(pal.speaker)
		}
		if len(d.rows) > 0 {
			ui.Box(c).Size(width, 1).Background(pal.rule).Shrink(0)
			const rowHeight = 48
			available := max(float32(rowHeight), height-270)
			listHeight := min(rowHeight*float32(min(len(d.rows), 8)), available)
			ui.List(c, &d.list, len(d.rows), func(i int) {
				row := d.rows[i]
				a.renderTranslationPreviewRow(c, pal, width-12, rowHeight, i, row)
			}).Size(width, listHeight).Shrink(0)
		}
		ui.Box(c).Size(width, 1).Background(pal.rule).Shrink(0)
		ui.Row(c).Width(width).Gap(8).Shrink(0).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Grow(1)
			barButton(c, tr("settingsCancel"), pal, false, a.dismissTranslationImportPreview)
			barButton(c, tr("translationCSVPreviewConfirm"), pal, true, a.confirmProjectTranslationImport).
				Disabled(len(d.plan.Files) == 0 || a.project.workspace != d.workspace)
		})
	}, style)
}

func (a *lab) renderTranslationPreviewRow(c *ui.Context, pal palette, width, height float32, index int, row translationPreviewRow) {
	if row.kind == previewRowSection {
		ui.Row(c).Key(index).Size(width, height).PaddingX(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, row.headline).FontSize(12.5).FontWeight(600).TextColor(pal.speaker).SingleLine().Width(width - 16)
		})
		return
	}
	detailColor := pal.speaker
	if row.isError {
		detailColor = errorInk(pal.dark)
	}
	ui.Column(c).Key(index).Size(width, height).PaddingX(10).Justify(ui.Center).Gap(2).Children(func() {
		ui.Text(c, row.headline).FontSize(12.5).TextColor(pal.text).SingleLine().TruncateMiddle().Width(width - 20)
		ui.Text(c, row.detail).FontSize(12).TextColor(detailColor).SingleLine().TruncateMiddle().Width(width - 20)
	})
}

func (a *lab) openTranslationImportReport(result ktory.TranslationImportResult, backups []ktory.ProjectTranslationFilePlan) {
	clonedResult := cloneTranslationImportResult(result)
	clonedBackups := slices.Clone(backups)
	a.files.translationReport = translationImportReportDialog{
		open:    true,
		result:  clonedResult,
		backups: clonedBackups,
		rows:    buildTranslationReportRows(clonedResult),
	}
	if !a.files.translationRecovery.needsRecovery() && (len(clonedBackups) > 0 || len(clonedResult.RecoveryNeeded) > 0) {
		a.files.translationRecovery = translationRecoveryState{
			result:  cloneTranslationImportResult(clonedResult),
			backups: slices.Clone(clonedBackups),
		}
	}
	a.ui.Invalidate()
}

func (a *lab) showTranslationImportRecoveryBlocked() {
	count := len(a.files.translationRecovery.result.RecoveryNeeded)
	a.showFileToastFor(messages().TranslationCSVRecoveryBlocked(count), actionToastHold)
	a.files.toast.Actions = []fileNoticeAction{{
		Label: tr("translationCSVRecoveryReopen"),
		Run:   a.reopenTranslationImportRecovery,
	}}
	a.files.toast.Valid = a.files.translationRecovery.needsRecovery
	a.ui.Invalidate()
}

func (a *lab) dismissTranslationImportReport() {
	a.files.translationReport.open = false
	a.ui.Invalidate()
}

func (a *lab) hasTranslationImportRecovery() bool {
	return a.files.translationRecovery.active()
}

func (a *lab) reopenTranslationImportRecovery() {
	if !a.files.translationRecovery.active() || a.transferBlocked() {
		return
	}
	res := cloneTranslationImportResult(a.files.translationRecovery.result)
	backups := slices.Clone(a.files.translationRecovery.backups)
	a.files.translationReport = translationImportReportDialog{
		open:    true,
		result:  res,
		backups: backups,
		rows:    buildTranslationReportRows(res),
	}
	a.ui.Invalidate()
}

func (a *lab) discardTranslationImportRecovery() {
	a.files.translationRecovery = translationRecoveryState{}
	d := &a.files.translationReport
	if d.open {
		d.backups = nil
		d.result.RecoveryNeeded = nil
		d.rows = buildTranslationReportRows(d.result)
	}
	a.ui.Invalidate()
}

func (a *lab) discardTranslationRecoveryFile(relative string) {
	if relative == "" {
		a.discardTranslationImportRecovery()
		return
	}
	filterBackups := func(list []ktory.ProjectTranslationFilePlan) []ktory.ProjectTranslationFilePlan {
		var out []ktory.ProjectTranslationFilePlan
		for _, b := range list {
			if b.Relative != relative {
				out = append(out, b)
			}
		}
		return out
	}
	filterRecovery := func(list []ktory.TranslationRecoveryIssue) []ktory.TranslationRecoveryIssue {
		var out []ktory.TranslationRecoveryIssue
		for _, issue := range list {
			if issue.File != relative {
				out = append(out, issue)
			}
		}
		return out
	}
	r := &a.files.translationRecovery
	r.backups = filterBackups(r.backups)
	r.result.RecoveryNeeded = filterRecovery(r.result.RecoveryNeeded)
	if !r.active() {
		*r = translationRecoveryState{}
	}
	d := &a.files.translationReport
	if d.open {
		d.backups = filterBackups(d.backups)
		d.result.RecoveryNeeded = filterRecovery(d.result.RecoveryNeeded)
		d.rows = buildTranslationReportRows(d.result)
	}
	a.ui.Invalidate()
}

func (a *lab) renderTranslationRecoveryStatus(c *ui.Context, pal palette, width float32) {
	count := len(a.files.translationRecovery.result.RecoveryNeeded)
	if count == 0 {
		return
	}
	ink := errorInk(pal.dark)
	ui.Row(c).Size(max(1, width-32), 40).Shrink(0).AlignItems(ui.Center).Children(func() {
		ui.Row(c).FillWidth().Height(32).PaddingX(8).Gap(4).Radius(8).Background(ink.Alpha(.10)).
			AlignItems(ui.Center).Children(func() {
			ui.Text(c, messages().TranslationCSVRecoveryPending(count)).FontSize(12).TextColor(ink).MinWidth(0).SingleLine().Grow(1)
			barButton(c, tr("translationCSVRecoveryReopen"), pal, false, a.reopenTranslationImportRecovery)
			barButton(c, tr("translationCSVReportDiscard"), pal, false, a.discardTranslationImportRecovery)
		})
	})
}

func buildTranslationReportRows(result ktory.TranslationImportResult) []translationReportRow {
	msgs := messages()
	var rows []translationReportRow
	if len(result.ChangedFiles) > 0 {
		rows = append(rows, translationReportRow{
			kind:     reportRowSection,
			headline: msgs.TranslationCSVReportChangedFiles(len(result.ChangedFiles)),
		})
		for _, file := range result.ChangedFiles {
			rows = append(rows, translationReportRow{
				kind:     reportRowChangedFile,
				headline: file,
				file:     file,
			})
		}
	}
	if len(result.RestoredFiles) > 0 {
		rows = append(rows, translationReportRow{
			kind:     reportRowSection,
			headline: msgs.TranslationCSVReportRestoredFiles(len(result.RestoredFiles)),
		})
		for _, file := range result.RestoredFiles {
			rows = append(rows, translationReportRow{
				kind:     reportRowRestoredFile,
				headline: file,
				file:     file,
			})
		}
	}
	if len(result.RecoveryNeeded) > 0 {
		rows = append(rows, translationReportRow{
			kind:     reportRowSection,
			headline: msgs.TranslationCSVReportRecoveryNeeded(len(result.RecoveryNeeded)),
		})
		for _, issue := range result.RecoveryNeeded {
			rows = append(rows, translationReportRow{
				kind:     reportRowRecovery,
				headline: issue.File,
				detail:   issue.Reason,
				file:     issue.File,
			})
		}
	}
	if len(result.Skips) > 0 {
		if len(rows) > 0 {
			rows = append(rows, translationReportRow{
				kind:     reportRowSection,
				headline: msgs.TranslationCSVPreviewSkips(len(result.Skips)),
			})
		}
		for _, skip := range result.Skips {
			rows = append(rows, translationReportRow{
				kind:     reportRowSkip,
				headline: formatSkipHeadline(skip),
				detail:   skip.Reason,
				file:     skip.File,
				skip:     skip,
			})
		}
	}
	return rows
}

func (d *translationImportReportDialog) hasBackup(relative string) bool {
	for _, b := range d.backups {
		if b.Relative == relative {
			return true
		}
	}
	return false
}

func (a *lab) renderTranslationImportReport(c *ui.Context, pal palette) {
	d := &a.files.translationReport
	if !d.open && d.motion.fade.Value == 0 {
		if len(d.rows) != 0 || len(d.backups) != 0 {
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
		msgColor := pal.text
		if d.result.Error != "" {
			msgColor = errorInk(pal.dark)
		}
		ui.Text(c, d.result.Message()).FontSize(13).TextColor(msgColor)
		if d.result.Project && d.result.FilesUpdated > 0 && !d.result.Canceled && d.result.Error == "" {
			ui.Text(c, messages().TranslationCSVReportFilesUpdated(d.result.FilesUpdated)).FontSize(12.5).TextColor(pal.speaker)
		}
		if len(d.rows) == 0 {
			ui.Text(c, tr("translationCSVReportNoSkips")).FontSize(12.5).TextColor(pal.speaker)
		} else {
			ui.Box(c).Size(width, 1).Background(pal.rule).Shrink(0)
			const rowHeight = 52
			available := max(float32(rowHeight), height-270)
			listHeight := min(rowHeight*float32(min(len(d.rows), 7)), available)
			ui.List(c, &d.list, len(d.rows), func(i int) {
				row := d.rows[i]
				a.renderTranslationReportRow(c, pal, width-12, rowHeight, i, row)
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
			if len(d.backups) > 0 {
				rollbackLabel := tr("translationCSVReportRollback")
				if len(d.result.RecoveryNeeded) > 0 {
					rollbackLabel = tr("translationCSVReportRetryRollback")
				}
				barButton(c, rollbackLabel, pal, false, a.rollbackProjectTranslationImport)
			}
			if len(d.backups) > 0 || len(d.result.RecoveryNeeded) > 0 {
				barButton(c, tr("translationCSVReportDiscard"), pal, false, a.discardTranslationImportRecovery)
			}
			ui.Box(c).Grow(1)
			barButton(c, tr("webExportDone"), pal, true, a.dismissTranslationImportReport)
		})
	}, style)
}

func (a *lab) renderTranslationReportRow(c *ui.Context, pal palette, width, height float32, index int, row translationReportRow) {
	if row.kind == reportRowSection {
		ui.Row(c).Key(index).Size(width, height).PaddingX(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, row.headline).FontSize(12.5).FontWeight(600).TextColor(pal.speaker).SingleLine().Width(width - 16)
		})
		return
	}

	var targetPath string
	if a.project.workspace != nil && row.file != "" {
		if path, _, err := validateProjectCSVScript(a.project.workspace, row.file); err == nil {
			targetPath = path
		}
	}

	detailColor := pal.speaker
	if row.kind == reportRowSkip || row.kind == reportRowRecovery {
		detailColor = errorInk(pal.dark)
	}

	if row.kind == reportRowRecovery && a.files.translationReport.hasBackup(row.file) {
		textWidth := max(float32(120), width-176)
		renderRecoveryText := func() {
			ui.Text(c, row.headline).FontSize(12.5).TextColor(pal.text).SingleLine().TruncateMiddle().Width(textWidth)
			if row.detail != "" {
				ui.Text(c, row.detail).FontSize(12).TextColor(detailColor).SingleLine().TruncateMiddle().Width(textWidth)
			}
		}
		ui.Row(c).Key(index).Size(width, height).AlignItems(ui.Center).Gap(8).Children(func() {
			if targetPath != "" {
				label := row.headline
				if row.detail != "" {
					label += " — " + row.detail
				}
				button := ui.ButtonBase(c).Label(label).
					Grow(1).Height(height).PaddingX(10).Radius(7).Column().Justify(ui.Center).Gap(2).
					OnClick(func() {
						a.dismissTranslationImportReport()
						a.requestProjectFile(targetPath)
					})
				if button.Hovered() {
					button.Background(pal.text.Alpha(.08))
				}
				button.Children(renderRecoveryText)
			} else {
				ui.Column(c).Grow(1).Height(height).PaddingX(10).Justify(ui.Center).Gap(2).Children(renderRecoveryText)
			}
			barButton(c, tr("translationCSVReportExportOriginal"), pal, false, func() {
				a.exportProjectTranslationBackup(row.file)
			})
		})
		return
	}

	renderBody := func() {
		ui.Text(c, row.headline).FontSize(12.5).TextColor(pal.text).SingleLine().TruncateMiddle().Width(width - 20)
		if row.detail != "" {
			ui.Text(c, row.detail).FontSize(12).TextColor(detailColor).SingleLine().TruncateMiddle().Width(width - 20)
		}
	}

	if targetPath != "" {
		label := row.headline
		if row.detail != "" {
			label += " — " + row.detail
		}
		button := ui.ButtonBase(c).Key(index).Label(label).
			Size(width, height).PaddingX(10).Radius(7).Column().Justify(ui.Center).Gap(2).
			OnClick(func() {
				a.dismissTranslationImportReport()
				a.requestProjectFile(targetPath)
			})
		if button.Hovered() {
			button.Background(pal.text.Alpha(.08))
		}
		button.Children(renderBody)
		return
	}

	ui.Column(c).Key(index).Size(width, height).PaddingX(10).Justify(ui.Center).Gap(2).Children(renderBody)
}
