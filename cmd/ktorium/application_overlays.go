package main

import (
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"ktorium/motion"
)

func (a *lab) rememberOverlayFocus(c *ui.Context) {
	if a.commandPalette.open || a.menu.open {
		return
	}
	switch {
	case a.settingsPage.open:
		a.overlayFocus = a.settingsPage.focusedControl(c)
	case a.search.replaceInput.Focused(c):
		a.overlayFocus = &a.search.replaceInput
	case a.search.input.Focused(c):
		a.overlayFocus = &a.search.input
	case a.project.search.input.Focused(c):
		a.overlayFocus = &a.project.search.input
	case a.previewRef.Focused(c):
		a.overlayFocus = &a.previewRef
	default:
		a.overlayFocus = &a.paperRef
	}
}

func (a *lab) overlayComposing() bool {
	return a.commandPalette.preedit != "" || a.files.newProject.preedit != "" || a.settingsPageComposing()
}

func trackSearchPreedit(ev ui.InputEvent, preedit *string) {
	switch ev.Kind {
	case ui.InputCompose:
		*preedit = ev.Text
	case ui.InputText:
		*preedit = ""
	}
}

func searchQuery(committed, preedit string) string {
	if preedit == "" {
		return committed
	}
	return strings.Map(func(r rune) rune {
		if r == '\'' || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, preedit)
}

func (a *lab) handleApplicationOverlayKey(ev ui.InputEvent) bool {
	if ev.Kind != ui.InputKeyDown || !a.applicationOverlayOpen() || a.overlayComposing() || a.files.confirm != nil {
		return false
	}
	if !a.commandPalette.open && (a.settingsPageRecording() || ev.Mods == 0 && ev.Key == ui.KeyEscape) {
		return a.settingsPageKey(ev)
	}
	if a.handleTagHistoryKey(ev.Mods, ev.Key) {
		return true
	}
	if a.applicationShortcut(ev) {
		return true
	}
	if a.commandPalette.open {
		return a.paletteKey(ev.Key, ev.Mods)
	}
	return a.settingsPageKey(ev)
}

type overlayMotion struct {
	fade, offset motion.Spring
}

func (a *lab) animateOverlay(c *ui.Context, m *overlayMotion, open bool, hiddenOffset float64) (alpha, offset float32) {
	dt, reduced := a.frameDelta(), a.reduceMotion(c)
	target, period := hiddenOffset, motion.Control
	if open {
		target, period = 0, motion.Layout
		if m.fade.Target == 0 && m.fade.Value == 0 {
			m.offset.Snap(hiddenOffset)
		}
	}
	fading := stepVisibility(&m.fade, open, dt, reduced)
	if !open && m.fade.Value == 0 {
		m.offset.Snap(hiddenOffset)
		return 0, float32(hiddenOffset)
	}
	if step(&m.offset, target, dt, period, false, reduced) || fading {
		c.AnimationFrame()
	}
	return float32(m.fade.Value), float32(m.offset.Value)
}

func applicationBackdrop(c *ui.Context, width, height float32, fill ui.Color, open bool, close func()) ui.Element {
	back := ui.Box(c).Absolute().Left(0).Top(0).Size(width, height).Background(fill).Role(ui.RoleNone)
	if open {
		back.Modal().HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown && ev.Button == 0 && !ev.Canceled {
				close()
			}
			return true
		})
	} else {
		back.PassThrough().AccessHidden(true)
	}
	return back
}
