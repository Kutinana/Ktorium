package main

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
	"ktory-lab/motion"
)

const toolbarHeight, statusHeight float32 = 52, 30

type lab struct {
	doc    *ktory.Document
	window *mygo.Window
	paper  paper
	client textClient
	ui     ui.Services

	now, previousFrame   time.Time
	textEventTime        time.Time
	focus, typewriter    bool
	dragging             bool
	lastTitle, saveError string
	switcher             [2]motion.Spring
}

func newLab(doc *ktory.Document) *lab {
	a := &lab{doc: doc, typewriter: true}
	a.client.lab = a
	a.switcher[0].Snap(1)
	return a
}

func (a *lab) title() string {
	name := filepath.Base(a.doc.Path)
	if a.doc.Dirty() {
		name = "●" + name
	}
	return name + " — Ktory 样机（MyGo）"
}

func (a *lab) setMode(mode ktory.Mode) {
	if a.client.marked != nil || mode == a.doc.Editor.Mode {
		return
	}
	a.doc.Editor.SetMode(mode)
}

func (a *lab) view(c *ui.Context) {
	a.previousFrame, a.now = a.now, c.Now()
	a.ui = c.Services()
	if a.window != nil {
		if title := a.title(); title != a.lastTitle {
			a.lastTitle = title
			a.window.SetTitle(title)
		}
	}
	width, height := c.Size()
	contentWidth := max(0, min(920, width-64))
	viewportHeight := max(0, height-toolbarHeight-statusHeight)
	color := ui.RGB(43, 41, 37)
	background := ui.RGB(247, 244, 238)
	if c.Theme().Dark {
		color = ui.RGB(230, 225, 216)
		background = ui.RGB(28, 27, 25)
	}
	rule := color.Alpha(.12)
	ui.Column(c).Fill().AlignItems(ui.Center).Background(background).Children(func() {
		ui.Row(c).Width(contentWidth).Height(toolbarHeight).Shrink(0).AlignItems(ui.Center).
			Justify(ui.Center).Gap(8).Children(func() {
			a.modeButton(c, "写作", ktory.Writing, 0, color)
			ui.Box(c).Size(1, 13).Background(rule)
			a.modeButton(c, "演出", ktory.Performance, 1, color)
		})

		surface := ui.Box(c).Size(width, viewportHeight).Shrink(0).Clip().
			Role(ui.RoleTextField).Label("剧本").
			HandleTextInput(&a.client).HandleInput(a.input).ObserveInput(a.observeInput).AutoFocus().FocusRing(false)
		active := (surface.Focused() || a.previousFrame.IsZero()) && c.WindowActive() && !c.WindowHidden()
		a.paper.render(c, width, viewportHeight, a.doc.Editor, a.focus, a.typewriter, active, a.client.preedit())
		surface.Draw(a.paper.draw)

		ui.Row(c).Width(contentWidth).Height(statusHeight).Shrink(0).AlignItems(ui.Center).Justify(ui.Center).
			BorderWidth(1, 0, 0, 0).BorderColor(rule).Children(func() {
			editor := a.doc.Editor
			status := fmt.Sprintf("%d 字", editor.WordCount())
			for _, block := range editor.Blocks {
				if block.ID == editor.Cursor.Block && block.Line.Section != "" {
					status = block.Line.Section + " · " + status
					break
				}
			}
			if a.saveError != "" {
				status = a.saveError
			}
			ui.Text(c, status).FontSize(12).TextColor(color.Alpha(.56)).MinWidth(0).MaxLines(1)
		})
	})
}

func (a *lab) modeButton(c *ui.Context, label string, mode ktory.Mode, index int, color ui.Color) {
	b := ui.ButtonBase(c).Label(label).KeepFocus().Size(55, 30).Radius(6).
		Row().AlignItems(ui.Center).Justify(ui.Center)
	if b.Clicked() {
		a.setMode(mode)
	}
	target, period := 0.0, motion.Control
	if a.doc.Editor.Mode == mode {
		target = 1
	} else if b.Pressed() {
		target, period = .85, motion.Press
	} else if b.Hovered() {
		target, period = .55, motion.Press
	}
	m := &a.switcher[index]
	if c.Preferences().ReduceMotion {
		m.Snap(target)
	} else {
		m.Target = target
		if m.Step(min(50*time.Millisecond, max(0, a.now.Sub(a.previousFrame))), period, true) {
			c.AnimationFrame()
		}
	}
	if m.Value > 0 {
		b.Background(color.Alpha(float32(m.Value) * .10))
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(13).TextColor(color.Alpha(.62 + .38*float32(m.Value)))
	})
}

func (a *lab) currentCell() (ktory.Cell, bool) {
	editor := a.doc.Editor
	for _, block := range editor.Blocks {
		if block.ID == editor.Cursor.Block {
			return block.Cell(editor.Cursor.Field)
		}
	}
	return ktory.Cell{}, false
}
