package main

import (
	"path"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"ktorium/internal/stage"
)

// The edit sheet shares the import sheet's modal focus, preview jobs and
// file picker, but never changes the project or imports a second asset.
type assetEdit struct {
	snapshot              assetSnapshot
	revision              uint64
	file                  scriptAsset
	original, replacement assetVersion
	name                  string
	deleting              bool
}

func (a *lab) openAssetEditor(file scriptAsset) {
	b, snapshot := &a.assetBrowser, a.currentAssetSnapshot()
	if a.transferBlocked() || file.external || !b.matchesSnapshot(snapshot) {
		return
	}
	e := snapshot.editor
	e.FinishWritingInput()
	original, ok := readAssetVersion(file.file.path)
	if !ok || original.file != file.file || !localAssetPath(snapshot.base, file.file.path) || b.pagesText != e.Text {
		a.showFileToast(tr("assetsEditStale"))
		a.files.toast.aboveSettings = true
		return
	}
	a.menu.open = false
	b.stopAudio()
	b.hoverAnchor = ui.Rect{}
	edit := &assetEdit{snapshot: snapshot, revision: e.TextRevision(), file: file, original: original, name: path.Base(file.stem)}
	row := importRow{AssetSource: stage.AssetSource{Path: file.file.path, ID: file.id, Kind: assetPrimaryKind(file)}, included: true, audio: file.kind == "audio"}
	a.files.transfer = transferDialog{open: true, edit: edit, rows: []importRow{row}}
	a.ui.Invalidate()
}

func (a *lab) validAssetEdit(edit *assetEdit) bool {
	return edit.snapshot == a.currentAssetSnapshot() && edit.revision == edit.snapshot.editor.TextRevision() &&
		localAssetPath(edit.snapshot.base, edit.original.file.path) && edit.original.current()
}

func (a *lab) chooseReplacement() {
	d := &a.files.transfer
	edit := d.edit
	if edit == nil || a.files.selecting || d.pending != nil {
		return
	}
	kind := d.rows[0].Kind
	filter := mygo.FileFilter{Name: tr("importSupported")}
	for _, ext := range stage.Extensions(kind) {
		filter.Extensions = append(filter.Extensions, strings.TrimPrefix(ext, "."))
	}
	a.pickPath(mygo.OpenDialogOptions{Title: tr("assetsReplaceFile"), Filters: []mygo.FileFilter{filter}}, "", func(file string, err error) {
		if !d.open || d.edit != edit {
			return
		}
		if err != nil {
			d.problem = openErrorMessage(err)
		} else if file != "" {
			v, ok := readAssetVersion(file)
			if !ok || !slices.Contains(stage.AssetKinds(file), kind) {
				d.problem = tr("assetsEditFormat")
				return
			}
			if sameAssetPath(file, edit.original.file.path) {
				v = assetVersion{}
			}
			a.previewReplacement(v)
		}
	})
}

func (a *lab) previewReplacement(v assetVersion) {
	d := &a.files.transfer
	a.stopImportPreview()
	d.previews = stageAssets{}
	d.clearProblem()
	d.edit.replacement = v
	d.rows[0].Path = v.file.path
	if v.file.path == "" {
		d.rows[0].Path = d.edit.file.file.path
	}
}

func (a *lab) renderAssetEditor(c *ui.Context, pal palette) {
	d := &a.files.transfer
	edit := d.edit
	file := edit.file
	cancel := func() {
		if edit.deleting {
			edit.deleting = false
			a.ui.Invalidate()
			return
		}
		a.dismissTransfer()
	}
	style := scriptDialogStyle{pad: 20, gap: 14, dismiss: cancel}
	title := tr("assetsEdit")
	if edit.deleting {
		title = messages().AssetsDeleteTitle(file.id)
	}
	a.scriptSettingsDialogLook(c, pal, &d.open, &d.motion, "asset-editor", title, 548, func(width float32) {
		if d.pending != nil {
			ui.Text(c, tr(d.status)).FontSize(13).TextColor(pal.speaker)
			barButton(c, tr("settingsCancel"), pal, false, cancel).AlignSelf(ui.End).Disabled(d.cancel == nil)
			return
		}
		d.previews.onReady, d.previews.recovery = c.Services().Invalidate, a.recovery
		d.previews.frameStart = d.previews.tick + 1
		defer d.previews.cancelInvisible()
		a.assetBrowser.updateAudio(c)
		replacing := edit.replacement.file.path != ""
		changed := edit.name != path.Base(file.stem) || replacing
		disabled := a.files.selecting || d.preedit != "" || !changed
		if edit.deleting {
			ui.Text(c, tr("assetsDeleteNote")).FontSize(13).TextColor(pal.text)
			if len(file.lines) > 0 {
				ui.Text(c, assetUseLabel(len(file.lines))).FontSize(12).TextColor(pal.speaker)
			}
		} else {
			preview := min(float32(194), width*.38)
			right := width - preview - 18
			ui.Row(c).Width(width).Gap(18).AlignItems(ui.Center).Children(func() {
				a.importPreview(c, pal, &d.rows[0], preview, 142)
				ui.Column(c).Width(right).Gap(8).Children(func() {
					ui.Text(c, assetKindLabel(assetPrimaryKind(file))+" · "+assetUseLabel(len(file.lines))).FontSize(12).TextColor(pal.speaker).SingleLine()
					label := ui.Row(c).Width(right).AlignItems(ui.Center).Gap(8).Cursor(ui.CursorText)
					label.Children(func() {
						ui.Text(c, tr("assetsEditID")).FontSize(13).TextColor(pal.text).Shrink(0)
						if dir := path.Dir(file.stem); dir != "." {
							ui.Text(c, dir+"/").FontSize(12).TextColor(pal.speaker).SingleLine().TruncateMiddle().MinWidth(0).Tooltip(dir + "/")
						}
					})
					input := d.nameInput(c, pal, &edit.name, messages().ImportIDFor(file.id)).AutoFocus().Size(right, 36).PaddingX(10).FontSize(14)
					label.OnClick(func() { input.Focus() })
					if input.Submitted() && !disabled {
						a.saveAssetEdit()
					}
					ui.Row(c).Width(right).Gap(4).AlignItems(ui.Center).Children(func() {
						barButton(c, tr("assetsReplaceFile"), pal, false, a.chooseReplacement).Border(1, pal.text.Alpha(.16)).Disabled(a.files.selecting)
						if replacing {
							barButton(c, tr("assetsKeepOriginal"), pal, false, func() { a.previewReplacement(assetVersion{}) }).Disabled(a.files.selecting)
						}
					})
				})
			})
			note := tr("assetsEditScope")
			if replacing {
				note = tr("assetsReplaceNote")
				if edit.name != path.Base(file.stem) {
					note += " " + tr("assetsEditScope")
				}
			}
			ui.Text(c, note).FontSize(12).TextColor(pal.speaker).Width(width)
		}
		if d.problem != "" {
			ui.Text(c, d.problem).FontSize(12).TextColor(errorInk(pal.dark)).Width(width)
		}
		ui.Box(c).Size(width, 1).Background(pal.rule)
		ui.Row(c).Width(width).Gap(8).AlignItems(ui.Center).Children(func() {
			if !edit.deleting {
				button := ui.ButtonBase(c).Label(tr("assetsDelete")).Height(30).PaddingX(6).Radius(7).Disabled(a.files.selecting).OnClick(func() {
					a.assetBrowser.stopAudio()
					d.clearProblem()
					edit.deleting = true
				})
				if button.Hovered() {
					button.Background(errorInk(pal.dark).Alpha(.08))
				}
				button.Children(func() { ui.Text(c, tr("assetsDelete")).FontSize(13).TextColor(errorInk(pal.dark)).SingleLine() })
			}
			ui.Spacer(c)
			barButton(c, tr("settingsCancel"), pal, false, cancel).Disabled(a.files.selecting)
			if edit.deleting {
				barButton(c, tr("assetsTrash"), pal, true, func() {
					if !a.validAssetEdit(edit) {
						d.problem = tr("assetsEditStale")
						return
					}
					a.dismissTransfer()
					a.trashAssets(edit.snapshot.base, []stageFile{file.file})
				}).PaddingX(14)
			} else {
				b := barButton(c, tr("commandFileSave"), pal, true, a.saveAssetEdit).PaddingX(16).Disabled(disabled)
				if disabled {
					b.Opacity(.42)
				}
			}
		})
	}, style)
}
