package main

import (
	"math"
	"path"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"ktorium/internal/project"
)

const (
	projectFilesWidth   float32 = 214
	projectFilesMinimum float32 = 170
	projectFilesMaximum float32 = 420
	projectFileHeight   float32 = 32
)

func (a *lab) visibleProjectSidebar() *projectSession {
	if a.project.workspace != nil {
		return &a.project
	}
	return a.closingProjectSidebar
}

func (a *lab) projectSidebarWidth() float32 {
	if p := a.visibleProjectSidebar(); p != nil {
		return a.clampProjectWidth(a.projectWidth) * float32(p.sidebarSlide.Value)
	}
	return 0
}

func (a *lab) renderProjectSidebar(c *ui.Context, width, height float32, pal palette) {
	p := a.visibleProjectSidebar()
	ui.Box(c).Key("project-sidebar").Size(width, height).Shrink(0).Clip().Children(func() {
		visible := width - chromeWorkspaceInset - dividerWidth
		if visible <= 0 {
			return
		}
		panelWidth := a.clampProjectWidth(a.projectWidth) - chromeWorkspaceInset - dividerWidth
		ignoreInput := p == a.closingProjectSidebar || p.sidebarSlide.Value != p.sidebarSlide.Target
		ui.Box(c).Absolute().Left(chromeWorkspaceInset).Size(visible, height).Clip().
			IgnoreInput(ignoreInput).AccessHidden(ignoreInput).Children(func() {
			ui.Box(c).Absolute().Top(0).Right(0).Size(panelWidth, height).Children(func() {
				if p.searchOpen {
					a.renderProjectSearch(c, p, panelWidth, height, pal)
				} else {
					a.renderProjectFiles(c, p, panelWidth, height, pal)
				}
			})
		})
	})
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

func (p *projectSession) rebuildProjectRows() {
	var scriptFolders map[string]bool
	if !p.showAllFiles {
		scriptFolders = make(map[string]bool)
		for _, entry := range p.entries {
			if entry.Script {
				for folder := path.Dir(entry.Relative); folder != "." && !scriptFolders[folder]; folder = path.Dir(folder) {
					scriptFolders[folder] = true
				}
			}
		}
	}
	var rows []project.Entry
	closedDepth := -1
	for _, entry := range p.entries {
		if closedDepth >= 0 && entry.Depth > closedDepth {
			continue
		}
		closedDepth = -1
		if !p.showAllFiles && !entry.Script && !scriptFolders[entry.Relative] {
			continue
		}
		rows = append(rows, entry)
		if entry.Directory && !p.expanded[entry.Relative] {
			closedDepth = entry.Depth
		}
	}
	p.rows = rows
}

func (a *lab) renderProjectFiles(c *ui.Context, p *projectSession, width, height float32, pal palette) {
	activePath := a.doc.Path
	if p == a.closingProjectSidebar {
		activePath = p.revealedPath
	}
	active := p.relativePath(activePath)
	reveal := p.revealedPath != activePath
	if reveal {
		p.revealedPath, p.selectedFile = activePath, ""
		if filepath.IsLocal(filepath.FromSlash(active)) {
			for folder := path.Dir(active); folder != "."; folder = path.Dir(folder) {
				p.expanded[folder] = true
			}
		}
		p.rebuildProjectRows()
	}
	panel := ui.Column(c).Size(width, height).Shrink(0).PaddingTop(toolbarHeight).
		Background(pal.text.Alpha(.035)).Label(messages().CommandFileProjectFiles())
	panel.Children(func() {
		ui.Row(c).Height(36).Padding(0, 8).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Text(c, filepath.Base(p.workspace.Root())).FontSize(13).FontWeight(600).TextColor(pal.text).
				Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(p.workspace.Root())
			a.renderProjectSearchToggle(c, p, pal)
			a.renderProjectRefresh(c, p, pal)
		})
		ui.Box(c).Height(1).FillWidth().Background(pal.text.Alpha(.09))
		viewport := max(0, height-toolbarHeight-37)
		if len(p.scripts) == 0 {
			emptyHeight := float32(32)
			if activePath == "" {
				emptyHeight = 62
			}
			viewport = max(0, viewport-emptyHeight)
			ui.Column(c).FillWidth().Height(emptyHeight).Shrink(0).Padding(8, 8).Gap(4).AlignItems(ui.Start).Children(func() {
				ui.Text(c, messages().ProjectNoScripts()).FontSize(12).TextColor(pal.speaker).SingleLine().MinWidth(0).Ellipsis("…")
				if activePath == "" {
					barButton(c, messages().ProjectSaveFirstScript(), pal, false, a.saveAs)
				}
			})
		}
		p.scroll.height = viewport
		p.scroll.limit = float64(max(0, projectFileHeight*float32(len(p.rows))-viewport))
		p.scroll.clampEdges = true
		reduced := a.reduceMotion(c)
		if reveal {
			for i, file := range p.rows {
				if file.Script && sameFilePath(file.Relative, active) {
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
		rows := p.rows
		end := min(len(rows), int(math.Ceil(float64((top+viewport)/projectFileHeight))))
		ui.Box(c).FillWidth().Height(viewport).Clip().HandleInput(p.scroll.input).Children(func() {
			for i := start; i < end; i++ {
				a.renderProjectEntry(c, p, rows[i], active, width, float32(i)*projectFileHeight-top+2, pal)
			}
		})
	})
}

func (a *lab) renderProjectRefresh(c *ui.Context, p *projectSession, pal palette) {
	label := messages().ProjectRefresh()
	button := ui.ButtonBase(c).Key("project-refresh").Label(label).Tooltip(label).KeepFocus().
		Size(24, 24).Shrink(0).Radius(6)
	reduced := a.reduceMotion(c)
	pressed := button.Pressed()
	if stepVisibility(&p.refreshPress, pressed, a.frameDelta(), reduced) {
		c.AnimationFrame()
	}
	angle, turning := p.refreshAngle(a.now)
	if reduced {
		angle, turning = 0, false
	}
	if turning {
		c.AnimationFrame()
	}
	mix := float32(p.refreshPress.Value)
	fill := .18 * mix
	if pressed {
		fill = max(fill, .13)
	}
	if button.Hovered() || p.refreshing {
		fill += .08
	}
	button.Draw(func(out *ui.Painter, box ui.Rect) {
		cx, cy := box.X+box.W/2, box.Y+box.H/2
		scale := 1 - .14*mix
		out.Transform(ui.Scaling(scale, scale), cx, cy, func() {
			out.Fill(box, pal.text.Alpha(fill), 6)
			out.Transform(ui.Rotation(angle), cx, cy, func() { drawProjectRefresh(out, box, pal.speaker) })
		})
	}).OnClick(a.requestProjectRefresh)
}

func (a *lab) renderProjectEntry(c *ui.Context, p *projectSession, file project.Entry, active string, width, top float32, pal palette) {
	indent := min(float32(file.Depth)*14, max(0, width-88))
	entry := ui.ButtonBase(c).Key(file.Relative).Label(file.Relative).Tooltip(file.Relative).
		Absolute().Top(top).Left(5).Right(5).Height(projectFileHeight - 4).
		PaddingLeft(5 + indent).PaddingRight(7).Radius(6).Row().Gap(4).Justify(ui.Start).AlignItems(ui.Center)
	selected := file.Relative == p.selectedFile || p.selectedFile == "" && file.Script && sameFilePath(file.Relative, active)
	switch {
	case file.Directory:
		entry.Expanded(p.expanded[file.Relative]).KeepFocus().OnClick(func() {
			p.expanded[file.Relative] = !p.expanded[file.Relative]
			p.rebuildProjectRows()
		})
	case file.Script:
		entry.KeepFocus().OnClick(func() {
			p.selectedFile = ""
			a.requestProjectFile(filepath.Join(p.workspace.Root(), filepath.FromSlash(file.Relative)))
		})
	default:
		open := func() {
			if a.window != nil {
				if err := mygo.Shell.OpenPath(filepath.Join(p.workspace.Root(), filepath.FromSlash(file.Relative))); err != nil {
					a.showFileToast(openErrorMessage(err))
				}
			}
		}
		entry.OnClick(func() { p.selectedFile = file.Relative }).OnShortcut(0, ui.KeyEnter, open)
		if entry.DoubleClicked() {
			open()
		}
	}
	if selected {
		entry.Selected(true).Background(pal.text.Alpha(.11))
	} else if entry.Hovered() {
		entry.Background(pal.text.Alpha(.06))
	}
	entry.Children(func() {
		ui.Box(c).Size(10, 14).Shrink(0).Draw(func(out *ui.Painter, box ui.Rect) {
			if file.Directory {
				direction := ui.KeyRight
				if p.expanded[file.Relative] {
					direction = ui.KeyDown
				}
				drawSettingsChevron(out, box.X+box.W/2, box.Y+box.H/2, direction, pal.speaker)
			}
		})
		ui.Box(c).Size(15, 14).Shrink(0).Draw(func(out *ui.Painter, box ui.Rect) {
			drawProjectIcon(out, box, file, pal.speaker)
		})
		ui.Text(c, file.Name).TextColor(pal.text).FontSize(12).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
	})
}

func drawProjectRefresh(out *ui.Painter, box ui.Rect, ink ui.Color) {
	x, y := box.X+box.W/2, box.Y+box.H/2
	var curve ui.Path
	curve.MoveTo(x+4.5, y+1.5).CubeTo(x+3.5, y+5, x-1, y+5.5, x-3.5, y+3).
		CubeTo(x-6, y+.5, x-4.5, y-4.5, x-.5, y-4.5).CubeTo(x+1.5, y-4.5, x+3, y-3.5, x+4, y-2)
	out.StrokePath(&curve, 1.25, ink)
	out.StrokePolyline([][2]float32{{x + 4.5, y - 5.5}, {x + 4.5, y - 1.5}, {x + .5, y - 1.5}}, 1.25, ink)
}

func drawProjectIcon(out *ui.Painter, box ui.Rect, file project.Entry, ink ui.Color) {
	x, y := box.X, box.Y
	line := func(x0, y0, x1, y1 float32) {
		out.StrokePolyline([][2]float32{{x + x0, y + y0}, {x + x1, y + y1}}, 1.15, ink)
	}
	if file.Directory {
		var shape ui.Path
		shape.MoveTo(x+1, y+3).LineTo(x+6, y+3).LineTo(x+8, y+5).
			LineTo(x+14, y+5).LineTo(x+14, y+12).LineTo(x+1, y+12).Close()
		out.StrokePath(&shape, 1.15, ink)
		return
	}
	switch strings.ToLower(path.Ext(file.Name)) {
	case ".webp", ".png", ".jpg", ".jpeg", ".gif", ".svg", ".bmp":
		out.Stroke(ui.Rect{X: x + 1, Y: y + 2, W: 13, H: 10}, ink, 2, 1.15)
		out.StrokePolyline([][2]float32{{x + 2, y + 10}, {x + 6, y + 6}, {x + 11, y + 11}}, 1.15, ink)
		out.Fill(ui.Rect{X: x + 9.5, Y: y + 4, W: 2, H: 2}, ink, 1)
	case ".ogg", ".mp3", ".wav", ".flac", ".m4a", ".aac":
		line(7, 2, 7, 10)
		line(7, 2, 12, 4)
		out.Fill(ui.Rect{X: x + 3, Y: y + 9, W: 4.5, H: 3}, ink, 1.5)
	default:
		var shape ui.Path
		shape.MoveTo(x+3, y+1).LineTo(x+9, y+1).LineTo(x+12, y+4).
			LineTo(x+12, y+13).LineTo(x+3, y+13).Close()
		out.StrokePath(&shape, 1.15, ink)
		if file.Script {
			line(5, 6, 10, 6)
			line(5, 9, 9, 9)
		}
	}
}
