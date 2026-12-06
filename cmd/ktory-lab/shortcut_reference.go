package main

import (
	"github.com/egoist/mygo/ui"
	"ktory-lab/motion"
)

type shortcutReferenceState struct {
	open, focus    bool
	query, preedit string
	input          ui.Handle
	returnFocus    *ui.Handle
	scroll         ui.ScrollState
	fade           motion.Spring
}

type shortcutReferenceEntry struct {
	name, group string
	bindings    [][]string
}

var shortcutReferenceGroups = [...]string{
	"chromeFile", "chromeEdit", "chromeNavigation", "chromeScript", "chromeDisplay", "shortcutGroupWriting",
	"shortcutGroupScript", "shortcutGroupTranslation", "shortcutGroupPreview", "shortcutGroupApp",
}

func (a *lab) openShortcutReference() {
	s := &a.shortcutReference
	if a.commandPalette.open {
		a.closeCommandPalette()
	}
	if s.open || a.overlayComposing() || a.files.confirm != nil {
		return
	}
	a.menu.open = false
	s.open, s.focus = true, true
	a.rememberPaletteCommand("app.shortcutReference")
	s.query = ""
	s.scroll.Y = 0
	s.returnFocus = a.overlayFocus
}

func (a *lab) toggleShortcutReference() {
	if a.commandPalette.open {
		a.closeCommandPalette()
		if a.shortcutReference.open {
			return
		}
	}
	if a.shortcutReference.open {
		a.closeShortcutReference()
	} else {
		a.openShortcutReference()
	}
}

func (a *lab) closeShortcutReference() {
	s := &a.shortcutReference
	s.open, s.preedit = false, ""
	s.input.CancelFocus()
	if s.returnFocus != nil {
		s.returnFocus.Focus()
	}
}

func shortcutMatches(query, name, group, keywords string, parts [][]string) bool {
	return matchesSettingsText(query, name, group, keywords) || shortcutPartsMatch(query, parts) ||
		len(parts) == 0 && matchesSettingsText(query, messages().ShortcutUnbound())
}

func (a *lab) shortcutReferenceEntries(query string) []shortcutReferenceEntry {
	var entries []shortcutReferenceEntry
	for _, cmd := range shortcutCommands {
		bindings := shortcutBindingParts(a.shortcutBindings(cmd.ID))
		if len(cmd.Defaults) == 0 && len(bindings) == 0 {
			continue
		}
		if shortcutMatches(query, cmd.Name(), cmd.Group(), menuCommandKeywords(cmd.ID), bindings) {
			entries = append(entries, shortcutReferenceEntry{cmd.Name(), cmd.GroupKey, bindings})
		}
	}
	for _, cmd := range fixedShortcuts {
		bindings := cmd.Bindings()
		if shortcutMatches(query, cmd.Name(), cmd.Group(), "", bindings) {
			entries = append(entries, shortcutReferenceEntry{cmd.Name(), cmd.GroupKey, bindings})
		}
	}
	return entries
}

func shortcutKeycaps(c *ui.Context, pal palette, bindings [][]string) {
	if len(bindings) == 0 {
		ui.Text(c, messages().ShortcutUnbound()).FontSize(11).TextColor(pal.speaker.Alpha(.60)).Shrink(0)
		return
	}
	ui.Row(c).Gap(4).Shrink(0).AlignItems(ui.Center).Children(func() {
		for i, chord := range bindings {
			if i > 0 {
				ui.Text(c, messages().ShortcutAlternative()).FontSize(11).TextColor(pal.speaker).Margin(0, 3).Shrink(0)
			}
			for _, part := range chord {
				ui.Row(c).Height(20).PaddingX(6).Radius(4).Border(1, pal.text.Alpha(.15)).AlignItems(ui.Center).Children(func() {
					ui.Text(c, part).FontSize(11).TextColor(pal.text).SingleLine().Shrink(0)
				})
			}
		}
	})
}

func (a *lab) renderShortcutReference(c *ui.Context, width, height float32, pal palette) {
	s := &a.shortcutReference
	alpha := a.overlayOpacity(c, &s.fade, s.open)
	if !s.open && alpha == 0 {
		return
	}
	w, h := min(float32(640), width-48), max(0, height-96)
	veil := float32(.20)
	if pal.dark {
		veil = .30
	}
	ui.Overlay(c, func() {
		applicationBackdrop(c, width, height, ui.RGBA(0, 0, 0, veil*alpha), s.open, a.closeShortcutReference).Children(func() {
			scale := .97 + .03*alpha
			ui.Column(c).Key("shortcut-reference").Absolute().Left((width-w)/2).Top((height-h)/2).Size(w, h).
				Scale(scale, scale).Opacity(alpha).Radius(12).Background(popupFill(pal)).Border(1, pal.text.Alpha(.10)).
				Shadow(0, 2, 24, 0, ui.RGBA(0, 0, 0, .14)).Padding(16).Gap(12).Disabled(!s.open).
				Role(ui.RoleDialog).Label(messages().ShortcutReferenceTitle()).HandleInput(a.handleApplicationOverlayKey).
				Children(func() {
					ui.Row(c).Height(24).Shrink(0).AlignItems(ui.Center).Children(func() {
						ui.Text(c, messages().ShortcutReferenceTitle()).FontSize(17).FontWeight(600).TextColor(pal.text).Grow(1)
						close := ui.ButtonBase(c).Label(messages().CloseOverlay()).Size(24, 24).Shrink(0).Radius(6).
							KeepFocus().Row().Center().HandleInput(a.handleApplicationOverlayKey).OnClick(a.closeShortcutReference)
						if close.Hovered() {
							close.Background(pal.text.Alpha(.08))
						}
						close.Children(func() { ui.Text(c, "×").FontSize(17).TextColor(pal.speaker) })
					})
					pageSearch(c, "shortcut-reference-search", w-32, pal, &s.query, messages().ShortcutSearch(),
						&s.input, &s.preedit, &s.focus, func() { s.scroll.Y = 0 }, a.handleApplicationOverlayKey)
					a.renderShortcutReferenceList(c, pal)
				})
		})
	})
}

func (a *lab) renderShortcutReferenceList(c *ui.Context, pal palette) {
	s := &a.shortcutReference
	entries := a.shortcutReferenceEntries(searchQuery(s.query, s.preedit))
	if len(entries) == 0 {
		ui.Text(c, messages().ShortcutNoResults()).FontSize(13).TextColor(pal.speaker)
		return
	}
	ui.Scroll(c).Grow(1).MinHeight(0).TrackScroll(&s.scroll).Children(func() {
		ui.Column(c).WidthPercent(100).Children(func() {
			for _, group := range shortcutReferenceGroups {
				heading := false
				for _, entry := range entries {
					if entry.group != group {
						continue
					}
					if !heading {
						ui.Row(c).Height(26).AlignItems(ui.Center).Children(func() {
							ui.Text(c, tr(group)).FontSize(12).TextColor(pal.speaker)
						})
						heading = true
					}
					ui.Row(c).Height(32).AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(c, entry.name).FontSize(13).TextColor(pal.text).Grow(1).MinWidth(0).SingleLine()
						shortcutKeycaps(c, pal, entry.bindings)
					})
				}
			}
		})
	})
}
