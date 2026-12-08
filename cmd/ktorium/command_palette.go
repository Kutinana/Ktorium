package main

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/project"
	"ktorium/motion"
)

const (
	paletteRowHeight    float32 = 34
	paletteRecentHeight float32 = 22
)

type paletteCommand struct {
	id, name, matchName, group, keywords, shortcut string
	disabled                                       bool
	run                                            func()
}

// The action closures are rebuilt by the menus. Their searchable and
// selectable state determines whether the open list needs to be ranked again.
func samePaletteCommand(a, b paletteCommand) bool {
	return a.id == b.id && a.name == b.name && a.matchName == b.matchName && a.group == b.group &&
		a.keywords == b.keywords && a.shortcut == b.shortcut && a.disabled == b.disabled
}

type paletteResult struct {
	command    paletteCommand
	recent     bool
	allHeading bool
	top        float32
}

type commandPaletteState struct {
	open, focus, reveal bool
	query, preedit      string
	input               ui.Handle
	returnFocus         *ui.Handle
	recent              []string
	selected            int
	resultQuery         string
	results             []paletteResult
	menuCommands        []paletteCommand
	editor              *ktory.Editor
	revision            uint64
	firstFile           *project.Script
	path                string
	scroll              panelScroll
	appearance          overlayMotion
	highlight           motion.Spring
	pointer             ui.Point
}

func (a *lab) openCommandPalette() {
	p := &a.commandPalette
	if p.open || a.client.marked != nil || a.search.marked || a.search.replaceMarked || a.overlayComposing() || a.files.confirm != nil {
		return
	}
	a.menu.open = false
	p.open, p.focus, p.reveal = true, true, true
	p.query, p.resultQuery = "", ""
	p.results = nil
	p.selected = -1
	p.returnFocus = a.overlayFocus
	p.scroll.reset()
	p.pointer = ui.Point{X: -1, Y: -1}
	p.highlight.Snap(0)
}

func (a *lab) toggleCommandPalette() {
	if a.commandPalette.open {
		a.closeCommandPalette()
	} else {
		a.openCommandPalette()
	}
}

func (a *lab) closeCommandPalette() {
	p := &a.commandPalette
	p.open, p.preedit = false, ""
	p.menuCommands, p.editor, p.firstFile = nil, nil, nil
	p.input.CancelFocus()
	if p.returnFocus != nil {
		p.returnFocus.Focus()
	}
}

func (a *lab) paletteCommands() []paletteCommand {
	commands := make([]paletteCommand, 0, len(shortcutCommands))
	for _, entry := range a.commandMenuEntries() {
		if strings.HasPrefix(entry.id, "app.menu") {
			continue
		}
		command := paletteCommand{
			id: entry.id, name: entry.label, matchName: entry.label, group: entry.category,
			shortcut: entry.shortcut, keywords: entry.detail, disabled: !entry.available(), run: entry.action,
		}
		command.keywords += " " + menuCommandKeywords(entry.id)
		if entry.outlineSection {
			command.name = messages().PaletteOutlineSection(entry.label)
			command.keywords += " " + messages().PaletteOutlineKeywords()
		}
		commands = append(commands, command)
	}
	if settings, ok := shortcutByID("app.settings"); ok {
		commands = append(commands, paletteCommand{
			id: settings.ID, name: settings.Name(), matchName: settings.Name(), group: messages().ChromeSettings(),
			keywords: settings.Keywords, shortcut: a.shortcutText(settings.ID), run: func() { a.openSettingsPage("", "") },
		})
	}
	if inspector, ok := shortcutByID("app.menuScript"); ok {
		commands = append(commands, paletteCommand{
			id: inspector.ID, name: inspector.Name(), matchName: inspector.Name(), group: messages().ChromeScript(),
			keywords: menuCommandKeywords(inspector.ID), shortcut: a.shortcutText(inspector.ID), run: func() { a.openSettingsRoot(true, true) },
		})
	}
	for _, entry := range a.settingsCommands() {
		commands = append(commands, paletteCommand{
			id: entry.id, name: entry.name, matchName: entry.matchName, group: entry.group,
			keywords: entry.keywords, run: entry.action,
		})
	}
	return commands
}

// Project paths join the results only during a search. Keep the relative path
// visible so identically named chapters remain distinguishable.
func (a *lab) projectPaletteCommands(commands []paletteCommand) []paletteCommand {
	if a.project.workspace == nil {
		return commands
	}
	paths := make(map[string]bool, len(a.project.scripts))
	for _, file := range a.project.scripts {
		paths[file.Path] = true
	}
	commands = slices.DeleteFunc(slices.Clone(commands), func(cmd paletteCommand) bool {
		path, recent := strings.CutPrefix(cmd.id, "recent.")
		return recent && paths[path]
	})
	group := messages().CommandFileProjectFiles()
	for _, file := range a.project.scripts {
		commands = append(commands, paletteCommand{
			id: "recent." + file.Path, name: file.Relative, matchName: filepath.Base(file.Path),
			group: group, disabled: sameFilePath(file.Path, a.doc.Path),
			run: func() { a.requestProjectFile(file.Path) },
		})
	}
	return commands
}

func paletteMatchRank(command paletteCommand, query string) int {
	name := strings.ToLower(command.name)
	matchName := strings.ToLower(command.matchName)
	switch {
	case strings.HasPrefix(name, query) || strings.HasPrefix(matchName, query):
		return 4
	case strings.Contains(name, query) || strings.Contains(matchName, query):
		return 3
	case ktory.PhoneticPrefix(matchName, query) || ktory.PhoneticPrefix(name, query) || ktory.PhoneticPrefix(command.group, query):
		return 2
	case strings.Contains(strings.ToLower(command.group+" "+command.keywords+" "+command.shortcut), query):
		return 1
	default:
		return 0
	}
}

func paletteResults(commands []paletteCommand, query string, recent []string) []paletteResult {
	query = strings.ToLower(strings.TrimSpace(query))
	var results []paletteResult
	top := float32(0)
	appendResult := func(command paletteCommand, fromRecent bool) {
		if fromRecent && len(results) == 0 {
			top += paletteRecentHeight
		}
		results = append(results, paletteResult{command: command, recent: fromRecent, top: top})
		top += paletteRowHeight
	}
	if query == "" {
		for _, id := range recent {
			if i := slices.IndexFunc(commands, func(command paletteCommand) bool { return command.id == id && !command.disabled }); i >= 0 {
				appendResult(commands[i], true)
				if len(results) == 5 {
					break
				}
			}
		}
		first := true
		for _, command := range commands {
			if command.disabled {
				continue
			}
			if first {
				top += paletteRecentHeight
			}
			appendResult(command, false)
			results[len(results)-1].allHeading = first
			first = false
		}
		return results
	}
	type match struct {
		command paletteCommand
		rank    int
		lastUse int
	}
	var matches []match
	terms := strings.Fields(query)
	for _, command := range commands {
		rank := paletteMatchRank(command, query)
		if rank == 0 && len(terms) > 1 {
			rank = 1
			for _, term := range terms {
				if paletteMatchRank(command, term) == 0 {
					rank = 0
					break
				}
			}
		}
		if rank > 0 {
			last := slices.Index(recent, command.id)
			if last < 0 {
				last = len(recent)
			}
			matches = append(matches, match{command, rank, last})
		}
	}
	slices.SortStableFunc(matches, func(a, b match) int {
		if a.rank != b.rank {
			return b.rank - a.rank
		}
		return a.lastUse - b.lastUse
	})
	for _, matched := range matches {
		appendResult(matched.command, false)
	}
	return results
}

func (a *lab) updatePaletteResults() {
	p := &a.commandPalette
	query := searchQuery(p.query, p.preedit)
	commands := a.paletteCommands()
	e := a.doc.Editor
	var first *project.Script
	if len(a.project.scripts) != 0 {
		// Project discovery replaces the slice when the directory is rescanned.
		first = &a.project.scripts[0]
	}
	if query == p.resultQuery && e == p.editor && e.ProjectionRevision() == p.revision &&
		a.doc.Path == p.path && first == p.firstFile && slices.EqualFunc(p.menuCommands, commands, samePaletteCommand) {
		return
	}
	p.menuCommands, p.editor, p.revision = commands, e, e.ProjectionRevision()
	p.firstFile, p.path = first, a.doc.Path
	if strings.TrimSpace(query) != "" {
		commands = a.projectPaletteCommands(commands)
	}
	p.results = paletteResults(commands, query, p.recent)
	if p.resultQuery != query || p.selected >= len(p.results) || (p.selected >= 0 && p.results[p.selected].command.disabled) {
		p.selected = -1
		p.scroll.reset()
		p.resultQuery = query
	}
	if p.selected < 0 {
		p.selectRelative(1)
		if p.selected >= 0 {
			p.highlight.Snap(float64(p.results[p.selected].top))
		}
	}
}

func (p *commandPaletteState) selectRelative(direction int) {
	count := len(p.results)
	if count == 0 {
		return
	}
	index := p.selected
	if index < 0 && direction < 0 {
		index = 0
	}
	for range count {
		index = (index + direction + count) % count
		if !p.results[index].command.disabled {
			p.selected, p.reveal = index, true
			return
		}
	}
}

func (a *lab) runPaletteCommand(result paletteResult) {
	command := result.command
	if command.disabled || command.run == nil {
		return
	}
	a.rememberPaletteCommand(command.id)
	a.closeCommandPalette()
	command.run()
}

func (a *lab) rememberPaletteCommand(id string) {
	if id == "" || id == "app.commandPalette" {
		return
	}
	p := &a.commandPalette
	if len(p.recent) > 0 && p.recent[0] == id {
		return
	}
	p.recent = slices.DeleteFunc(p.recent, func(previous string) bool { return previous == id })
	p.recent = slices.Insert(p.recent, 0, id)
}

func (a *lab) paletteKey(key ui.Key, mods ui.Modifiers) bool {
	p := &a.commandPalette
	if !p.open || p.preedit != "" || mods != 0 {
		return false
	}
	switch key {
	case ui.KeyEscape:
		a.closeCommandPalette()
	case ui.KeyUp:
		p.selectRelative(-1)
	case ui.KeyDown:
		p.selectRelative(1)
	case ui.KeyEnter:
		if p.selected >= 0 && p.selected < len(p.results) {
			a.runPaletteCommand(p.results[p.selected])
		}
	default:
		return false
	}
	return true
}

func (a *lab) renderCommandPalette(c *ui.Context, width, height float32, pal palette) {
	p := &a.commandPalette
	alpha, offset := a.animateOverlay(c, &p.appearance, p.open, -8)
	if !p.open && alpha == 0 {
		return
	}
	if p.open {
		a.updatePaletteResults()
	}
	w := min(float32(600), width-48)
	contentHeight, headerHeight := paletteRowHeight, float32(0)
	if n := len(p.results); n > 0 {
		contentHeight = p.results[n-1].top + paletteRowHeight
		if p.results[0].recent {
			headerHeight = paletteRecentHeight
		}
		if p.resultQuery == "" {
			headerHeight += paletteRecentHeight
		}
	}
	const footerHeight = 30
	listHeight := min(contentHeight, 10*paletteRowHeight+headerHeight, max(0, height-72-45-footerHeight-24))
	placeholder := messages().PalettePlaceholder()
	if a.project.workspace != nil {
		placeholder = messages().PaletteProjectPlaceholder()
	}
	ui.Overlay(c, func() {
		applicationBackdrop(c, width, height, ui.Color{}, p.open, a.closeCommandPalette).Children(func() {
			panel := ui.Column(c).Key("command-palette").Absolute().Left((width-w)/2).Top(72).Translate(0, offset).
				Size(w, 45+listHeight+footerHeight).Radius(12).Background(popupFill(pal)).Border(1, pal.text.Alpha(.10)).
				Shadow(0, 2, 24, 0, ui.RGBA(0, 0, 0, .14)).Opacity(alpha).IgnoreInput(!p.open).AccessHidden(!p.open).
				Role(ui.RoleDialog).Label(messages().PaletteTitle()).HandleInput(a.handleApplicationOverlayKey)
			panel.Children(func() {
				c.Key("palette-input")
				input := ui.TextInputBase(c, &p.query).Label(messages().PaletteTitle()).
					Placeholder(placeholder).PlaceholderColor(pal.speaker.Alpha(.60)).FontSize(15).
					TextColor(pal.text).Height(44).Width(w).Shrink(0).PaddingX(16).FocusRing(false).Bind(&p.input).
					HandleInput(a.applicationShortcut).ObserveInput(func(ev ui.InputEvent) { trackSearchPreedit(ev, &p.preedit) }).
					OnTextKey(func(key ui.TextKey) bool {
						if p.preedit != "" {
							return false
						}
						if p.query != key.Text() {
							p.query = key.Text()
							a.updatePaletteResults()
						}
						return a.paletteKey(key.Key, key.Mods)
					})
				if input.FocusLeft() && p.preedit != "" {
					p.preedit = ""
					c.AnimationFrame()
				}
				if p.open && p.focus {
					input.Focus()
					p.focus = false
				}
				ui.Box(c).Width(w).Height(1).Shrink(0).Background(pal.text.Alpha(.10))
				a.renderPaletteResults(c, input, w, listHeight, contentHeight, pal)
				ui.Row(c).Width(w).Height(footerHeight).Shrink(0).AlignItems(ui.Center).PaddingX(16).
					BorderWidth(1, 0, 0, 0).BorderColor(pal.text.Alpha(.08)).Children(func() {
					hint := messages().PaletteKeys()
					if p.selected < 0 {
						hint = messages().PaletteRefine()
					}
					ui.Text(c, hint).FontSize(11).TextColor(pal.speaker).SingleLine()
				})
			})
		})
	})
}

func (a *lab) renderPaletteResults(c *ui.Context, input ui.Element, width, height, contentHeight float32, pal palette) {
	p := &a.commandPalette
	if len(p.results) == 0 {
		ui.Row(c).Width(width).Height(height).AlignItems(ui.Center).PaddingX(16).Children(func() {
			ui.Text(c, messages().PaletteNoResults()).Role(ui.RoleStatus).FontSize(13).TextColor(pal.speaker).Grow(1)
			barButton(c, messages().PaletteClear(), pal, false, func() {
				if p.preedit == "" {
					p.query, p.focus = "", true
					c.AnimationFrame()
				}
			}).Disabled(p.preedit != "")
		})
		return
	}
	reduced := a.reduceMotion(c)
	scroll := &p.scroll
	scroll.height = height
	scroll.limit = float64(max(0, contentHeight-height))
	scroll.clampEdges = true
	if p.reveal && p.selected >= 0 && p.selected < len(p.results) {
		top := float64(p.results[p.selected].top)
		bottom := top + float64(paletteRowHeight-height)
		want := min(scroll.limit, max(0, min(top, max(bottom, scroll.viewport.Value))))
		scroll.wheel.Reset()
		if reduced {
			scroll.viewport.Snap(want)
		} else {
			scroll.viewport.Retarget(want)
		}
		p.reveal = false
	}
	scroll.update(c, a.now, a.frameDelta(), reduced)
	list := ui.Box(c).Key("palette-results").Role(ui.RoleListBox).Label(messages().PaletteTitle()).Size(width, height).Shrink(0).Clip().HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind == ui.InputScroll {
			p.pointer = ui.Point{X: ev.X, Y: ev.Y + float32(p.appearance.offset.Value)}
		}
		return scroll.input(ev)
	})
	input.Controls(list)
	x, y, over := list.PointerPosition()
	point := ui.Point{X: x, Y: y + float32(p.appearance.offset.Value)}
	moved := over && point != p.pointer
	p.pointer = point
	list.Children(func() {
		ui.Box(c).Absolute().Left(0).Top(-float32(scroll.viewport.Value)).Size(width, contentHeight).Children(func() {
			if p.selected >= 0 && p.selected < len(p.results) {
				top := p.results[p.selected].top
				if step(&p.highlight, float64(top), a.frameDelta(), motion.Caret, false, reduced) {
					c.AnimationFrame()
				}
				ui.Box(c).Absolute().Top(float32(p.highlight.Value)).Left(6).Size(width-12, paletteRowHeight).
					Radius(6).Background(pal.text.Alpha(.10)).Role(ui.RoleNone)
			}
			if p.results[0].recent {
				ui.Row(c).Absolute().Top(0).Left(16).Height(paletteRecentHeight).AlignItems(ui.Center).Children(func() {
					ui.Text(c, messages().PaletteRecent()).FontSize(11).TextColor(pal.speaker)
				})
			}
			for i, result := range p.results {
				if result.top+paletteRowHeight < float32(scroll.viewport.Value) {
					continue
				}
				if result.top-paletteRecentHeight > float32(scroll.viewport.Value)+height {
					break
				}
				command := result.command
				key := command.id
				if result.recent {
					key += "-recent"
				}
				if result.allHeading {
					ui.Row(c).Absolute().Top(result.top - paletteRecentHeight).Left(16).Height(paletteRecentHeight).
						AlignItems(ui.Center).Children(func() {
						ui.Text(c, messages().PaletteAllCommands()).FontSize(11).TextColor(pal.speaker)
					})
				}
				prefix := messages().PaletteGroupPrefix(command.group)
				row := ui.ButtonBase(c).Key(key).Label(prefix+command.name).Role(ui.RoleOption).
					AccessSelected(i == p.selected).PositionInSet(i+1, len(p.results)).
					Absolute().Top(result.top).Left(0).Size(width, paletteRowHeight).PaddingX(16).
					KeepFocus().Disabled(!p.open || command.disabled).Row().AlignItems(ui.Center).
					HandleInput(a.handleApplicationOverlayKey)
				if command.disabled {
					row.Opacity(.40)
				} else if moved && row.Hovered() && p.open && i != p.selected {
					// Use pointer motion, rather than a stationary pointer, to
					// leave the keyboard's selection alone as the list moves.
					p.selected = i
					c.AnimationFrame()
				}
				if i == p.selected {
					input.ActiveDescendant(row)
				}
				row.OnClick(func() { a.runPaletteCommand(result) }).Children(func() {
					ui.RichText(c, ui.Span{Text: prefix, Size: 12, Color: pal.speaker.Alpha(.60)},
						ui.Span{Text: command.name, Color: pal.text}).FontSize(13).SingleLine().MinWidth(0)
					ui.Box(c).Grow(1)
					if command.shortcut != "" {
						ui.Text(c, command.shortcut).FontSize(11).TextColor(pal.speaker.Alpha(.75)).Shrink(0).MarginLeft(8)
					}
				})
			}
		})
	})
}
