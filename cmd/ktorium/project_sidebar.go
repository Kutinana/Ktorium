package main

import (
	"math"

	"github.com/egoist/mygo/ui"
)

const (
	projectFilesWidth   float32 = 214
	projectFilesMinimum float32 = 170
	projectFilesMaximum float32 = 420
	projectFileHeight   float32 = 32
)

func (a *lab) projectSidebarWidth() float32 {
	if a.project.workspace != nil && a.project.sidebar {
		return a.clampProjectWidth(a.projectWidth)
	}
	return 0
}

func (a *lab) clampProjectWidth(width float32) float32 {
	remaining := float32(320)
	if splitMinimum := editorMinimum + previewMinimum + dividerWidth; !a.previewClosed &&
		a.windowWidth >= projectFilesMinimum+splitMinimum {
		remaining = splitMinimum
	}
	limit := min(projectFilesMaximum, max(projectFilesMinimum, a.windowWidth-remaining))
	return min(limit, max(projectFilesMinimum, width))
}

func (a *lab) previewOrigin() float32 {
	return a.projectSidebarWidth() + a.editorWidth + dividerWidth
}

func (a *lab) renderProjectFiles(c *ui.Context, width, height float32, pal palette) {
	p := &a.project
	panel := ui.Column(c).Size(width, height).Shrink(0).PaddingTop(toolbarHeight).
		Background(pal.text.Alpha(.035)).Label(messages().CommandFileProjectFiles())
	panel.Children(func() {
		ui.Row(c).Height(36).Padding(0, 8).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.projectName()).FontSize(13).FontWeight(600).TextColor(pal.text).
				Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(p.workspace.Root())
			barButton(c, messages().ProjectRefresh(), pal, false, func() { a.refreshProjectFiles(true) })
		})
		ui.Box(c).Height(1).FillWidth().Background(pal.text.Alpha(.09))
		if len(p.scripts) == 0 {
			ui.Column(c).FillWidth().Padding(10, 8).Gap(6).AlignItems(ui.Start).Children(func() {
				ui.Text(c, messages().ProjectNoScripts()).FontSize(12).TextColor(pal.speaker)
				if a.doc.Path == "" {
					barButton(c, messages().ProjectSaveFirstScript(), pal, false, a.saveAs)
				}
			})
			return
		}
		viewport := max(0, height-toolbarHeight-37)
		p.scroll.height = viewport
		p.scroll.limit = float64(max(0, projectFileHeight*float32(len(p.scripts))-viewport))
		p.scroll.clampEdges = true
		reduced := a.reduceMotion(c)
		if p.revealedPath != a.doc.Path {
			p.revealedPath = a.doc.Path
			for i, file := range p.scripts {
				if sameFilePath(file.Path, a.doc.Path) {
					top := float64(i) * float64(projectFileHeight)
					want := min(p.scroll.limit, top, max(p.scroll.viewport.Value, top+float64(projectFileHeight-viewport)))
					p.scroll.wheel.Reset()
					if reduced {
						p.scroll.viewport.Snap(want)
					} else {
						p.scroll.viewport.Retarget(want)
					}
					break
				}
			}
		}
		p.scroll.update(c, a.now, a.frameDelta(), reduced)
		top := float32(p.scroll.viewport.Value)
		start := max(0, int(top/projectFileHeight))
		end := min(len(p.scripts), int(math.Ceil(float64((top+viewport)/projectFileHeight))))
		ui.Box(c).FillWidth().Height(viewport).Clip().HandleInput(p.scroll.input).Children(func() {
			for i := start; i < end; i++ {
				file := p.scripts[i]
				entry := ui.ButtonBase(c).Key(file.Relative).Label(file.Relative).KeepFocus().
					Absolute().Top(float32(i)*projectFileHeight-top+2).Left(5).Right(5).
					Height(projectFileHeight-4).Padding(0, 7).Radius(6).Row().AlignItems(ui.Center).
					Tooltip(file.Relative).OnClick(func() { a.requestProjectFile(file.Path) })
				if sameFilePath(a.doc.Path, file.Path) {
					entry.Background(pal.text.Alpha(.11))
				} else if entry.Hovered() {
					entry.Background(pal.text.Alpha(.06))
				}
				entry.Children(func() {
					ui.Text(c, file.Relative).TextColor(pal.text).FontSize(12).MinWidth(0).SingleLine().Ellipsis("…")
				})
			}
		})
	})
}
