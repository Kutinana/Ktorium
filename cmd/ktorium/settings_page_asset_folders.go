package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *lab) assetFolderSettings(c *ui.Context, pal palette, width float32, content *settingsContent, base, category string) {
	s, cfg := a.settingsPage, a.stageConfig
	const rowHeight = 36
	removePal := pal
	removePal.speaker = errorInk(pal.dark)
	for _, folder := range assetFolders(cfg, category) {
		key := "asset-folder-" + category + "-" + folder
		path := filepath.Join(base, folder)
		content.add(key, rowHeight, func() {
			_, err := os.Stat(path)
			missing := errors.Is(err, os.ErrNotExist)
			row := ui.Row(c).Size(width, rowHeight).PaddingX(8).Gap(8).Radius(6).AlignItems(ui.Center)
			if row.Hovered() {
				row.Background(pal.text.Alpha(.06))
			}
			row.Children(func() {
				name := filepath.ToSlash(folder)
				ui.Text(c, name).Grow(1).MinWidth(0).SingleLine().FontSize(13).TextColor(pal.text)
				label := tr("assetsOpenFolder")
				if missing {
					label = tr("assetsCreateFolder")
				}
				a.settingTextButton(c, pal, key+"-open", label, func() { a.openManagedAssetFolder(path, missing) }).
					Label(messages().AssetsFolderAction(label, name)).AlignSelf(ui.Center).Shrink(0)
				remove := tr("assetsRemoveFolder")
				a.settingTextButton(c, removePal, key+"-remove", remove, func() {
					for _, kind := range assetKinds(category) {
						cfg.Folders[kind] = slices.DeleteFunc(cfg.Folders[kind], func(entry string) bool {
							return sameFilePath(filepath.Clean(entry), folder)
						})
					}
					cfg.folderRevision++
					a.refreshAssetFolders()
				}).Label(messages().AssetsFolderAction(remove, name)).AlignSelf(ui.Center).Shrink(0)
			})
		})
	}
	content.add("asset-folder-add", rowHeight, func() {
		label := tr("assetsAddFolder")
		button := ui.ButtonBase(c).Label(label).Tooltip(label).Size(width, rowHeight).Radius(6).
			Bind(s.focusControl("asset-folder-add")).HandleInput(a.handleApplicationOverlayKey)
		if button.Hovered() {
			button.Background(pal.text.Alpha(.06))
		}
		button.Draw(func(p *ui.Painter, box ui.Rect) {
			x, y := box.X+box.W/2, box.Y+box.H/2
			p.StrokePolyline([][2]float32{{x - 5, y}, {x + 5, y}}, 1.5, pal.speaker)
			p.StrokePolyline([][2]float32{{x, y - 5}, {x, y + 5}}, 1.5, pal.speaker)
		}).OnClick(func() { a.addAssetFolder(base, category) })
	})
}

func (a *lab) addAssetFolder(base, category string) {
	if a.files.selecting {
		return
	}
	a.pickPath(mygo.OpenDialogOptions{Title: tr("assetsAddFolder"), Directory: true, CreateDirectories: true}, "", func(path string, err error) {
		if err != nil {
			a.showAssetFileError("assetsAddFolderError", err)
			return
		}
		if path == "" || a.projectContext().root() != base {
			return
		}
		relative, err := filepath.Rel(base, path)
		if err != nil {
			a.showAssetFileError("assetsAddFolderError", err)
			return
		}
		cfg := a.stageConfig
		if slices.ContainsFunc(assetFolders(cfg, category), func(folder string) bool { return sameFilePath(folder, relative) }) {
			return
		}
		for _, kind := range assetKinds(category) {
			cfg.Folders[kind] = append(cfg.Folders[kind], relative)
		}
		cfg.folderRevision++
		a.refreshAssetFolders()
	})
}

func (a *lab) openManagedAssetFolder(path string, create bool) {
	if create {
		if err := os.MkdirAll(path, 0755); err != nil {
			a.showAssetFileError("assetsCreateFolderError", err)
			return
		}
		a.refreshAssetFolders()
	}
	info, err := os.Stat(path)
	if err != nil {
		a.showAssetFileError("assetsFolderError", err)
		return
	}
	if !info.IsDir() {
		a.showFileToast(tr("assetsNotFolder"))
		a.files.toast.aboveSettings = true
		return
	}
	a.openOverviewPath(path, false)
}

func (a *lab) refreshAssetFolders() {
	a.invalidateStaleAssetState(a.doc.Editor, a.projectContext().root(), a.stageConfig)
	a.assetBrowser.poll = time.Time{}
	if a.assetBrowser.scan != nil {
		a.assetBrowser.scanPending = true
		a.assetBrowser.scanPages = true
	}
	a.problems.scanPending = true
	if stage := a.preview.stage; stage != nil {
		stage.settingsChanged = true
	}
	a.ui.Invalidate()
}
