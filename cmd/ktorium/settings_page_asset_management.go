package main

import (
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"ktorium/internal/stage"
)

func (a *lab) assetAddButton(c *ui.Context, pal palette, width, height float32, category string) {
	label := tr("assetsAdd")
	b := ui.ButtonBase(c).Key("asset-add").Label(label).Size(width, height).Gap(8).Radius(7).
		Border(1, pal.text.Alpha(.22)).BorderStyle(ui.BorderDashed).Cursor(ui.CursorPointer).
		Bind(a.settingsPage.focusControl("asset-add")).HandleInput(func(ev ui.InputEvent) bool {
		return a.assetInput(ev, 0)
	}).OnClick(func() { a.chooseAssetsFor(false, category) })
	if category != "audio" {
		b.Column().AlignSelf(ui.Start)
	}
	ink := pal.speaker
	if b.Hovered() || b.Pressed() {
		b.Background(pal.text.Alpha(.06))
		ink = pal.text
	}
	b.Children(func() {
		ui.Box(c).Size(18, 18).Role(ui.RoleNone).Draw(func(p *ui.Painter, box ui.Rect) {
			x, y := box.X+9, box.Y+9
			p.StrokePolyline([][2]float32{{x - 7, y}, {x + 7, y}}, 1.6, ink)
			p.StrokePolyline([][2]float32{{x, y - 7}, {x, y + 7}}, 1.6, ink)
		})
		ui.Text(c, label).FontSize(12).SingleLine().TextColor(ink)
	})
}

func (a *lab) assetManagementBar(c *ui.Context, pal palette, left, top, width float32, files []scriptAsset) {
	s, b := a.settingsPage, &a.assetBrowser
	ui.Row(c).Absolute().Left(left).Top(top).Size(width, 28).Gap(12).AlignItems(ui.Center).Children(func() {
		label := tr("assetsFolders")
		if s.assetFoldersOpen {
			label = tr("assetsReturn")
		}
		a.settingTextButton(c, pal, "asset-folders", label, func() {
			s.assetFoldersOpen = !s.assetFoldersOpen
			s.resetAssetResults()
		})
		if s.assetFoldersOpen {
			return
		}
		ui.Spacer(c)
		if len(s.assetSelection) == 1 {
			for _, file := range files {
				if s.assetSelection[file.file.path] == file.file {
					a.settingTextButton(c, pal, "asset-edit", tr("assetsEditShort"), func() { a.openAssetEditor(file) })
					break
				}
			}
		}
		if len(files) > 0 {
			available := 0
			for _, file := range files {
				if !file.external {
					available++
				}
			}
			all := available > 0 && len(s.assetSelection) == available
			label := tr("assetsSelectAll")
			if all {
				label = tr("assetsDeselect")
			}
			a.settingTextButton(c, pal, "asset-select-all", label, func() {
				s.assetSelection = nil
				if !all {
					s.assetSelection = make(map[string]stageFile, len(files))
					for _, file := range files {
						if !file.external {
							s.assetSelection[file.file.path] = file.file
						}
					}
				}
			}).Disabled(available == 0)
		}
		remove := settingAction{name: counted("assetsRemoveSelected", len(s.assetSelection)), risk: true, run: func() { a.confirmAssetRemoval(files) }}
		a.settingActionButton(c, pal, "asset-delete", remove, 26, 9, 12, len(s.assetSelection) == 0 || !b.matchesPages(a.doc.Editor, a.projectContext().root(), a.stageConfig))
	})
}

func (a *lab) assetSelectionTile(c *ui.Context, pal palette, width, height float32, file scriptAsset, index int, thumbnail stageAssetKey) {
	s := a.settingsPage
	key := assetKey(file)
	path := file.file.path
	selected := s.assetSelection[path] == file.file
	snapshot := a.currentAssetSnapshot()
	b := ui.ButtonBase(c).Key(key).Label(file.id).Role(ui.RoleCheckBox).Checked(selected).Size(width, height).
		Radius(7).Disabled(file.external).Bind(s.focusControl(key, file.external)).
		HandleInput(func(ev ui.InputEvent) bool { return a.assetInput(ev, index) }).
		OnClick(func() {
			if !s.assetManaging || s.assetFoldersOpen || a.currentAssetSnapshot() != snapshot || !a.assetBrowser.matchesSnapshot(snapshot) {
				return
			}
			if s.assetSelection == nil {
				s.assetSelection = make(map[string]stageFile)
			}
			if selected {
				delete(s.assetSelection, path)
			} else {
				s.assetSelection[path] = file.file
			}
		})
	if file.external {
		b.Opacity(.55).Tooltip(tr("assetsExternal"))
	}
	if selected {
		b.Background(pal.text.Alpha(.11))
	} else if b.Hovered() {
		b.Background(pal.text.Alpha(.055))
	}
	check := func() {
		mark := ui.Box(c).Size(18, 18).Radius(9).Shrink(0).Background(popupFill(pal)).Border(1.5, pal.speaker)
		if file.kind != "audio" {
			mark.Absolute().Top(7).Right(7)
		}
		if selected {
			mark.Background(pal.text).Border(0, pal.text).Draw(func(p *ui.Painter, r ui.Rect) {
				p.StrokePolyline([][2]float32{{r.X + 4.5, r.Y + 9}, {r.X + 8, r.Y + 12.5}, {r.X + 14, r.Y + 5.5}}, 1.8, pal.paper)
			})
		}
	}
	usage := assetUseLabel(len(file.lines))
	if file.kind == "audio" {
		b.PaddingX(8).Gap(10).Children(func() {
			check()
			ui.Text(c, file.id).FontSize(13).TextColor(pal.text).SingleLine().Ellipsis("…").MinWidth(0).Grow(1)
			ui.Text(c, file.folder).FontSize(11).TextColor(pal.speaker).SingleLine().MinWidth(0)
			ui.Text(c, usage).FontSize(11).TextColor(pal.speaker).Shrink(0)
		})
		return
	}
	b.Column().AlignItems(ui.Start).Children(func() {
		a.assetBitmap(c, pal, thumbnail, width, height-34)
		ui.Text(c, file.id).Size(width, 17).PaddingX(4).FontSize(11).TextColor(pal.text).SingleLine().Ellipsis("…")
		ui.Text(c, usage).Size(width, 17).PaddingX(4).FontSize(11).TextColor(pal.speaker).SingleLine()
		check()
	})
}

func (a *lab) confirmAssetRemoval(visible []scriptAsset) {
	s, b := a.settingsPage, &a.assetBrowser
	snapshot := a.currentAssetSnapshot()
	if a.files.confirm != nil || !s.assetManaging || !b.matchesSnapshot(snapshot) || b.pagesText != snapshot.editor.Text {
		return
	}
	var files []stageFile
	used := 0
	for _, file := range visible {
		if !file.external && s.assetSelection[file.file.path] == file.file {
			files = append(files, file.file)
			if len(file.lines) > 0 {
				used++
			}
		}
	}
	if len(files) == 0 {
		return
	}
	detail := counted("assetsTrashDetail", len(files))
	if used > 0 {
		detail += "\n" + counted("assetsTrashUsed", used)
	}
	revision := snapshot.editor.TextRevision()
	a.files.confirm = &fileConfirmation{Title: counted("assetsRemoveSelected", len(files)), Detail: detail, Primary: tr("assetsTrash"), run: func() {
		if a.currentAssetSnapshot() == snapshot && snapshot.editor.TextRevision() == revision {
			a.trashAssets(snapshot.base, files)
		}
	}}
	a.ui.Invalidate()
}

// Search folders may point outside the project. Never remove those files or
// follow a folder symlink that was swapped in after the directory scan.
func localAssetPath(base, path string) bool {
	rel, err := filepath.Rel(base, path)
	if err != nil || !filepath.IsLocal(rel) {
		return false
	}
	root, err := filepath.EvalSymlinks(base)
	if err != nil {
		return false
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	return err == nil && filepath.Join(dir, filepath.Base(path)) == filepath.Join(root, rel)
}

type trashedAsset struct {
	from, to string
	info     os.FileInfo
}

func (a *lab) moveAssetToTrash(path string) (string, error) {
	if a.assetBrowser.trashItem != nil {
		return a.assetBrowser.trashItem(path)
	}
	return mygo.Shell.TrashItemResult(path)
}

func (a *lab) trashAssets(base string, files []stageFile) {
	a.assetBrowser.stopAudio()
	var moved []trashedAsset
	for _, file := range files {
		info, err := os.Lstat(file.path)
		if err != nil || !info.Mode().IsRegular() || !localAssetPath(base, file.path) || existingStageFile(file.path) != file {
			continue
		}
		path, err := a.moveAssetToTrash(file.path)
		if err == nil {
			moved = append(moved, trashedAsset{file.path, path, info})
		}
	}
	a.assetsChanged()
	label := counted("assetsTrashResult", len(moved))
	if len(moved) != len(files) {
		label = speakerMessage("assetsTrashPartial", map[string]any{"count": len(moved), "failed": len(files) - len(moved)})
	}
	a.showFileToastFor(label, actionToastHold)
	a.files.toast.aboveSettings = true
	if len(moved) > 0 {
		a.files.toast.Actions = []fileNoticeAction{{messages().CommandEditUndo(), func() { a.restoreAssets(base, moved) }}}
	}
}

func (a *lab) restoreAssets(base string, files []trashedAsset) {
	restored := 0
	for _, f := range files {
		// Link is exclusive. A new import with the same name must survive Undo.
		info, err := os.Lstat(f.to)
		if err != nil || !os.SameFile(info, f.info) || !localAssetPath(base, f.from) || os.Link(f.to, f.from) != nil {
			continue
		}
		restored++
		_ = os.Remove(f.to)
	}
	a.assetsChanged()
	label := counted("assetsRestored", restored)
	if restored != len(files) {
		label = counted("assetsRestoreFailed", len(files)-restored)
	}
	a.showFileToast(label)
	a.files.toast.aboveSettings = true
}

func (a *lab) assetsChanged() {
	a.settingsPage.assetSelection = nil
	a.staging.index = stage.AssetIndex{}
	a.stageConfig.folderRevision++
	a.refreshAssetFolders()
	if a.project.workspace != nil {
		a.startProjectScan(true)
	}
}
