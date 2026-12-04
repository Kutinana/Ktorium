package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
	"ktory-lab/motion"
)

const toolbarHeight, statusHeight float32 = 52, 30

const (
	previewThreshold float32 = 980
	editorMinimum    float32 = 520
	previewMinimum   float32 = 380
	dividerWidth     float32 = 1
	dividerGrip      float32 = 8
	dividerInset             = (dividerGrip - dividerWidth) / 2
)

type lab struct {
	doc                  *ktory.Document
	window               *mygo.Window
	paper                paper
	client               textClient
	ui                   ui.Services
	preview              previewPane
	previewSession       previewSession
	paperRef, previewRef ui.Handle

	split                                      motion.Spring
	previewFraction                            float32
	windowWidth, editorWidth                   float32
	dividerGrab                                float32
	previewClosed, splitShown, dividerDragging bool
	previewFocused                             bool

	now, previousFrame   time.Time
	textEventTime        time.Time
	focus, typewriter    bool
	dragging             bool
	lastTitle, saveError string
	switcher             [2]motion.Spring
}

func newLab(doc *ktory.Document) *lab {
	a := &lab{doc: doc, typewriter: true, previewFraction: .44}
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
	a.layoutSplit(c, width)
	a.previewFocused = a.splitShown && a.previewRef.Focused(c)
	a.windowShortcuts(c, ui.Ctrl)
	if runtime.GOOS == "darwin" {
		a.windowShortcuts(c, ui.Super)
	}
	a.syncPreview(c, a.splitShown)
	pal := colors(c.Theme().Dark)
	ui.Row(c).Fill().Background(pal.paper).Clip().Children(func() {
		ui.Column(c).Size(a.editorWidth, height).Shrink(0).AlignItems(ui.Center).Clip().Children(func() {
			a.editorView(c, a.editorWidth, height, pal)
		})
		if paneWidth := width - a.editorWidth; paneWidth > dividerWidth {
			ui.Box(c).Size(dividerWidth, height).Shrink(0).Background(pal.text.Alpha(.10))
			paneWidth -= dividerWidth
			surface := ui.Box(c).Size(paneWidth, height).Shrink(0).Clip().Label("试读").
				Focusable().FocusRing(false).Bind(&a.previewRef).Disabled(!a.splitShown).HandleInput(a.previewInput)
			a.preview.render(c, surface, paneWidth, height, a.splitShown)
		}
		if a.splitShown && a.editorWidth <= width-dividerGrip {
			ui.Box(c).Absolute().Left(a.editorWidth-dividerInset).Top(0).Size(dividerGrip, height).
				Role(ui.RoleNone).KeepFocus().Cursor(ui.CursorResizeEW).HandleInput(a.dividerInput)
		}
	})
}

func (a *lab) layoutSplit(c *ui.Context, width float32) {
	shown := width >= previewThreshold && !a.previewClosed
	target := width
	if shown {
		target = min(width-previewMinimum-dividerWidth, max(editorMinimum, width*(1-a.previewFraction)-dividerWidth))
	}
	changed := a.splitShown != shown
	if changed && !shown && a.previewRef.Focused(c) {
		a.paperRef.Focus(c)
	}
	dt := min(50*time.Millisecond, max(0, a.now.Sub(a.previousFrame)))
	if changed {
		dt = min(dt, time.Second/60)
	}
	resized := a.windowWidth != width && !changed && a.split.Value == a.split.Target
	if step(&a.split, float64(target), dt, motion.Control, false,
		c.Preferences().ReduceMotion || a.previousFrame.IsZero() || a.dividerDragging || resized) {
		c.AnimationFrame()
	}
	a.windowWidth, a.editorWidth, a.splitShown = width, min(width, float32(a.split.Value)), shown
}

func (a *lab) editorView(c *ui.Context, width, height float32, pal palette) {
	contentWidth := manuscriptWidth(width)
	viewportHeight := max(0, height-toolbarHeight-statusHeight)
	ui.Row(c).Width(contentWidth).Height(toolbarHeight).Shrink(0).AlignItems(ui.Center).
		Justify(ui.Center).Gap(8).Children(func() {
		a.modeButton(c, "写作", ktory.Writing, 0, pal.text)
		ui.Box(c).Size(1, 13).Background(pal.rule)
		a.modeButton(c, "演出", ktory.Performance, 1, pal.text)
	})

	surface := ui.Box(c).Size(width, viewportHeight).Shrink(0).Clip().
		Role(ui.RoleTextField).Label("剧本").
		HandleTextInput(&a.client).HandleInput(a.input).ObserveInput(a.observeInput).AutoFocus().FocusRing(false).Bind(&a.paperRef)
	active := (surface.Focused() || a.previousFrame.IsZero()) && c.WindowActive() && !c.WindowHidden()
	a.paper.render(c, width, viewportHeight, a.doc.Editor, a.focus, a.typewriter, active, a.client.preedit(), a.previewPosition())
	surface.Draw(a.paper.draw)

	ui.Row(c).Width(contentWidth).Height(statusHeight).Shrink(0).AlignItems(ui.Center).Justify(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.rule).Children(func() {
		editor := a.doc.Editor
		status := fmt.Sprintf("%d 字", editor.WordCount())
		if block, ok := editor.CursorBlock(); ok && block.Line.Section != "" {
			status = block.Line.Section + " · " + status
		}
		if a.saveError != "" {
			status = a.saveError
		}
		ui.Text(c, status).FontSize(12).TextColor(pal.text.Alpha(.56)).MinWidth(0).MaxLines(1)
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
	if block, ok := editor.CursorBlock(); ok {
		return block.Cell(editor.Cursor.Field)
	}
	return ktory.Cell{}, false
}
