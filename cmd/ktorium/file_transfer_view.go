package main

import (
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/stage"
)

func (a *lab) renderTransfer(c *ui.Context, pal palette) {
	d := &a.files.transfer
	if !d.open && d.motion.fade.Value == 0 {
		if d.rows != nil {
			*d = transferDialog{}
		}
		return
	}
	_, height := c.Size()
	title := tr("importTitle")
	switch {
	case d.zipPath != "":
		title = tr("commandFileExportZip")
	case d.status == "translationCSVProjectExporting":
		title = tr("commandFileExportProjectTranslations")
	case d.status == "translationCSVProjectPreparing", d.status == "translationCSVProjectImporting":
		title = tr("commandFileImportTranslations")
	}
	style := scriptDialogStyle{pad: 22, gap: 15, maxHeight: height - 36, dismiss: a.dismissTransfer}
	a.scriptSettingsDialogLook(c, pal, &d.open, &d.motion, "transfer-dialog", title, 672, func(width float32) {
		ready := len(d.rows) > 0 && d.pending == nil
		selected := 0
		if ready {
			d.previews.onReady, d.previews.recovery = c.Services().Invalidate, a.recovery
			d.previews.frameStart = d.previews.tick + 1
			defer d.previews.cancelInvisible()
			a.assetBrowser.updateAudio(c)
			for i := range d.rows {
				if d.rows[i].included {
					selected++
				}
			}
			if len(d.rows) == 1 {
				a.renderSingleImport(c, pal, width, &d.rows[0])
			} else {
				d.renderBatch(c, pal, width, selected)
				a.renderImportList(c, pal, width, height)
			}
			if a.project.workspace == nil {
				a.renderImportTarget(c, pal, width)
			}
		} else if d.status != "" {
			ui.Text(c, tr(d.status)).FontSize(13).TextColor(pal.speaker)
		}
		if d.problem != "" {
			ui.Text(c, d.problem).FontSize(12).TextColor(errorInk(pal.dark)).MaxHeight(56)
		}
		if ready {
			ui.Box(c).Size(width, 1).Background(pal.rule).Shrink(0)
		}
		ui.Row(c).Width(width).Gap(8).Shrink(0).AlignItems(ui.Center).Children(func() {
			if ready && a.project.workspace != nil {
				root := a.project.workspace.Root()
				ui.Text(c, messages().ImportDestination(filepath.Base(root))).Tooltip(root).SingleLine().TruncateMiddle().MinWidth(0).FontSize(12.5).TextColor(pal.speaker)
			}
			if ready && d.skipped > 0 {
				ui.Text(c, counted("importSkipped", d.skipped)).FontSize(12).SingleLine().TextColor(pal.speaker).MinWidth(0)
			}
			ui.Box(c).Grow(1)
			label := tr("settingsCancel")
			if !ready && d.pending == nil {
				label = tr("webExportDone")
			}
			barButton(c, label, pal, false, a.dismissTransfer).Disabled(a.files.selecting || d.pending != nil && d.cancel == nil)
			if ready {
				start := counted("importStart", selected)
				if len(d.rows) == 1 {
					start = tr("importStartOne")
				}
				barButton(c, start, pal, true, a.importAssets).Tooltip(tr("importCopyNote")).PaddingX(16).Disabled(a.files.selecting || selected == 0 || d.preedit != "")
			}
		})
	}, style)
}

// A single asset gets a large, uncropped preview and all applicable
// categories at once. Only batches need checkboxes and dropdowns.
func (a *lab) renderSingleImport(c *ui.Context, pal palette, width float32, row *importRow) {
	const previewWidth, gap = 202, 20
	editorWidth := width - previewWidth - gap
	d := &a.files.transfer
	ui.Row(c).Width(width).Gap(gap).AlignItems(ui.Center).Shrink(0).Children(func() {
		a.importPreview(c, pal, row, previewWidth, 144)
		ui.Column(c).Width(editorWidth).Gap(7).Children(func() {
			ui.Text(c, tr("importKind")).FontSize(13).TextColor(pal.text)
			kinds := stage.AssetKinds(row.Path)
			ui.Row(c).Size(editorWidth, 34).Padding(3).Radius(8).Background(pal.text.Alpha(.07)).Children(func() {
				for _, kind := range kinds {
					name := assetKindLabel(kind)
					active := kind == row.Kind
					button := ui.ButtonBase(c).Key(kind).Label(name).Role(ui.RoleRadio).Checked(active).
						Size((editorWidth-6)/float32(len(kinds)), 28).Radius(6).OnClick(func() {
						row.Kind = kind
						row.copiedUntil = time.Time{}
						d.clearProblem()
					})
					ink := pal.text
					if active {
						button.Background(pal.text)
						ink = pal.paper
					} else if button.Hovered() {
						button.Background(pal.text.Alpha(.09))
					}
					button.Children(func() { ui.Text(c, name).FontSize(13).SingleLine().TextColor(ink) })
				}
			})
			ui.Box(c).Height(1)
			if d.idEditor(c, pal, row, editorWidth, 38).Submitted() && d.preedit == "" {
				a.importAssets()
			}
		})
	})
}

func (a *lab) renderImportList(c *ui.Context, pal palette, width, height float32) {
	d := &a.files.transfer
	const rowHeight = 92
	available := height - 252
	if a.project.workspace == nil {
		available -= 133
	}
	if d.problem != "" {
		available -= 55
	}
	listHeight := min(rowHeight*float32(min(len(d.rows), 5)), max(rowHeight, available))
	ui.List(c, &d.list, len(d.rows), func(i int) {
		row := &d.rows[i]
		ui.Row(c).Key(i).Size(width-12, rowHeight).Gap(12).AlignItems(ui.Center).Children(func() {
			if ui.Checkbox(c, &row.included, "").Label(row.ID).Shrink(0).Changed() {
				d.clearProblem()
			}
			a.importPreview(c, pal, row, 106, 70)
			ui.Column(c).Width(132).Gap(5).Children(func() {
				ui.Text(c, tr("importKind")).FontSize(12).TextColor(pal.speaker).Height(20)
				if d.categoryPicker(c, pal, &row.Kind, stage.AssetKinds(row.Path), assetKindLabel(row.Kind), !row.included) {
					row.copiedUntil = time.Time{}
				}
			})
			ui.Column(c).Width(width - 310).Gap(5).Children(func() { d.idEditor(c, pal, row, width-310, 32) })
		})
	}).Size(width, listHeight).Shrink(0)
}

func (d *transferDialog) idEditor(c *ui.Context, pal palette, row *importRow, width, height float32) ui.Element {
	name := assetTagNames[row.Kind]
	label := messages().ImportCopyTag(name)
	call := "." + name + "(" + strconv.Quote(row.ID) + ")"
	ui.Row(c).Size(width, 20).AlignItems(ui.Center).Children(func() {
		ink := pal.text
		if height < 38 {
			ink = pal.speaker
		}
		ui.Text(c, tr("importID")).FontSize(13).TextColor(ink).Grow(1)
		if remaining := row.copiedUntil.Sub(c.Now()); remaining > 0 {
			label = tr("previewErrorCopied")
			c.After(remaining)
		}
		button := ui.ButtonBase(c).Label(label).Tooltip(call).Height(22).PaddingX(4).Radius(5).KeepFocus().
			Disabled(!row.included || d.preedit != "" || !validImportID(row.ID)).OnClick(func() {
			c.Services().WriteClipboard(call)
			row.copiedUntil = c.Now().Add(previewCopiedFor)
		})
		if button.Hovered() {
			button.Background(pal.text.Alpha(.08))
		}
		button.Children(func() { ui.Text(c, label).FontSize(12).SingleLine().TextColor(pal.script.tags[ktory.Audio]) })
	})
	input := d.nameInput(c, pal, &row.ID, messages().ImportIDFor(filepath.Base(row.Path))).Size(width, height).
		FontSize(14).PaddingX(11).Placeholder(tr("importIDHint")).PlaceholderColor(pal.speaker).Disabled(!row.included)
	if input.Changed() {
		row.copiedUntil = time.Time{}
	}
	if d.invalid == row {
		input.Border(1.5, errorInk(pal.dark))
	}
	return input
}

func (d *transferDialog) nameInput(c *ui.Context, pal palette, value *string, label string) ui.Element {
	input := ui.TextInputBase(c, value).Label(label).Height(30).PaddingX(8).Radius(6).FontSize(13).TextColor(pal.text).
		CaretColor(pal.text).Background(pal.paper).Border(1, pal.text.Alpha(.30)).
		ObserveInput(func(ev ui.InputEvent) { trackSearchPreedit(ev, &d.preedit) }).
		OnChange(d.clearProblem)
	if input.Focused() {
		input.Border(1.5, pal.text.Alpha(.85))
	}
	return input
}

func (a *lab) renderImportTarget(c *ui.Context, pal palette, width float32) {
	d := &a.files.transfer
	ui.Column(c).Width(width).Gap(7).Shrink(0).Children(func() {
		ui.Box(c).Size(width, 1).Background(pal.rule).MarginBottom(4)
		if a.doc.Path != "" {
			if ui.Checkbox(c, &d.useCurrent, tr("importUseCurrent")).Changed() {
				d.clearProblem()
			}
		}
		root := a.projectContext().root()
		if !d.useCurrent {
			root = filepath.Join(d.parent, d.projectName)
			ui.Row(c).Width(width).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr("importNewProject")).FontSize(13).TextColor(pal.text).Shrink(0)
				d.nameInput(c, pal, &d.projectName, tr("importNewProject")).Grow(1).MinWidth(0)
				barButton(c, tr("importChangeLocation"), pal, false, a.chooseImportParent).Disabled(a.files.selecting)
			})
			ui.Text(c, tr("importNewNote")).FontSize(12).TextColor(pal.speaker)
		}
		ui.Text(c, messages().ImportTarget(root)).Tooltip(root).SingleLine().TruncateMiddle().Width(width).FontSize(12).TextColor(pal.speaker)
	})
}

func (d *transferDialog) renderBatch(c *ui.Context, pal palette, width float32, selected int) {
	ui.Row(c).Width(width).Height(30).Gap(8).AlignItems(ui.Center).Children(func() {
		all := selected == len(d.rows)
		if ui.Checkbox(c, &all, tr("importSelectAll")).Changed() {
			for i := range d.rows {
				d.rows[i].included = all
			}
			d.clearProblem()
		}
		ui.Box(c).Grow(1)
		for _, group := range []struct{ kind, label string }{{"background", "importAllImages"}, {"music", "importAllAudio"}} {
			audio := stage.IsAudioAsset(group.kind)
			index := slices.IndexFunc(d.rows, func(r importRow) bool { return r.audio == audio })
			if index < 0 {
				continue
			}
			c.Key(group.kind)
			var choice string
			d.categoryPicker(c, pal, &choice, stage.AssetKinds(d.rows[index].Path), tr(group.label), selected == 0)
			if choice != "" {
				for i := range d.rows {
					row := &d.rows[i]
					if row.included && row.audio == audio {
						row.Kind = choice
						row.copiedUntil = time.Time{}
					}
				}
			}
		}
	})
}

func (d *transferDialog) categoryPicker(c *ui.Context, pal palette, value *string, kinds []string, label string, disabled bool) bool {
	picker := ui.SelectBase(c, value)
	button := picker.Trigger.Label(label).Size(132, 28).PaddingX(10).Radius(7).Row().AlignItems(ui.Center).
		Border(1, pal.text.Alpha(.17)).Disabled(disabled)
	if button.Hovered() || picker.Open() {
		button.Background(pal.text.Alpha(.07))
	}
	settingDropdownChevron(button, pal.speaker)
	button.Children(func() { ui.Text(c, label).TextColor(pal.text).FontSize(12).SingleLine() })
	picker.Popup(func(panel ui.Element) {
		panel.Padding(5).Width(165).Background(popupFill(pal)).Border(1, pal.text.Alpha(.12)).Radius(9).
			Shadow(0, 3, 14, 0, ui.Hex("#000000").Alpha(.17))
		for _, kind := range kinds {
			name := assetKindLabel(kind)
			item := picker.Item(kind).Label(name).Height(30).PaddingX(9).Row().AlignItems(ui.Center).Radius(5)
			if item.Highlighted() {
				item.Background(pal.text.Alpha(.10))
			}
			item.Children(func() {
				ui.Text(c, name).FontSize(13).TextColor(pal.text).Grow(1)
				if kind == *value {
					ui.Text(c, "✓").FontSize(12).TextColor(pal.speaker)
				}
			})
		}
	})
	if button.Changed() {
		d.clearProblem()
		return true
	}
	return false
}
