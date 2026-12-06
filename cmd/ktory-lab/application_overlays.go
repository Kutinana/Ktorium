package main

import (
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"ktory-lab/motion"
)

func (a *lab) rememberOverlayFocus(c *ui.Context) {
	if a.commandPalette.open || a.shortcutReference.open || a.menu.open {
		return
	}
	switch {
	case a.settingsPage.open:
		a.overlayFocus = a.settingsPage.focusedControl(c)
	case a.search.input.Focused(c):
		a.overlayFocus = &a.search.input
	case a.previewRef.Focused(c):
		a.overlayFocus = &a.previewRef
	default:
		a.overlayFocus = &a.paperRef
	}
}

func (a *lab) overlayComposing() bool {
	return a.commandPalette.preedit != "" || a.shortcutReference.preedit != "" || a.settingsPageComposing()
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
	if a.settingsPageRecording() {
		return a.settingsPageKey(ev)
	}
	if a.applicationShortcut(ev) {
		return true
	}
	switch {
	case a.commandPalette.open:
		return a.paletteKey(ev.Key, ev.Mods)
	case a.shortcutReference.open:
		if ev.Key == ui.KeyEscape && ev.Mods == 0 {
			a.closeShortcutReference()
			return true
		}
	default:
		return a.settingsPageKey(ev)
	}
	return false
}

func (a *lab) overlayOpacity(c *ui.Context, spring *motion.Spring, open bool) float32 {
	target, period := 0., motion.Press
	if open {
		target, period = 1, motion.Control
	}
	if step(spring, target, a.frameDelta(), period, true, a.reduceMotion(c)) {
		c.AnimationFrame()
	}
	return float32(spring.Value)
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
	}
	return back
}
