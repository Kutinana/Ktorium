package main

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

const (
	projectSearchRowHeight  float32 = 28
	projectSearchMaxMatches         = 2000
)

type projectSearchMatch struct {
	path     string
	relative string
	line     int
	column   int
	snippet  string
}

type projectSearchRow struct {
	header   bool
	path     string
	relative string
	count    int
	match    projectSearchMatch
}

type projectSearchKey struct {
	query      string
	options    searchOptions
	activePath string
	activeRev  uint64
	diskRev    uint64
}

type projectSearchState struct {
	query      string
	options    searchOptions
	input      ui.Handle
	focus      bool
	marked     bool
	patternErr error
	key        projectSearchKey
	rows       []projectSearchRow
	totalHits  int
	fileCount  int
	scroll     panelScroll
}

func (ps *projectSearchState) update(p *projectSession, activePath string, editor *ktory.Editor) {
	if p.workspace == nil || editor == nil {
		return
	}
	key := projectSearchKey{
		query:      ps.query,
		options:    ps.options,
		activePath: activePath,
		activeRev:  editor.TextRevision(),
		diskRev:    p.diskRevision,
	}
	if key == ps.key {
		return
	}
	ps.key = key
	ps.rows = ps.rows[:0]
	ps.totalHits = 0
	ps.fileCount = 0
	ps.patternErr = nil
	if ps.query == "" {
		return
	}
	matcher, err := compileSearchPattern(ps.query, ps.options)
	if err != nil {
		ps.patternErr = err
		return
	}
	for _, script := range p.scripts {
		var source string
		if sameFilePath(script.Path, activePath) {
			source = editor.Text
		} else if sym, ok := p.diskSymbols[script.Path]; ok {
			source = sym.Source
		} else {
			continue
		}
		var fileMatches []projectSearchMatch
		lines := strings.Split(source, "\n")
		for i, raw := range lines {
			lineText := strings.TrimSuffix(raw, "\r")
			for _, loc := range matcher.FindAllStringIndex(lineText, -1) {
				if loc[1] <= loc[0] {
					continue
				}
				fileMatches = append(fileMatches, projectSearchMatch{
					path:     script.Path,
					relative: script.Relative,
					line:     i + 1,
					column:   loc[0],
					snippet:  projectSearchSnippet(lineText, loc[0], loc[1]),
				})
				if ps.totalHits+len(fileMatches) >= projectSearchMaxMatches {
					break
				}
			}
			if ps.totalHits+len(fileMatches) >= projectSearchMaxMatches {
				break
			}
		}
		if len(fileMatches) > 0 {
			ps.fileCount++
			ps.totalHits += len(fileMatches)
			ps.rows = append(ps.rows, projectSearchRow{
				header:   true,
				path:     script.Path,
				relative: script.Relative,
				count:    len(fileMatches),
			})
			for _, m := range fileMatches {
				ps.rows = append(ps.rows, projectSearchRow{
					path:     script.Path,
					relative: script.Relative,
					match:    m,
				})
			}
		}
		if ps.totalHits >= projectSearchMaxMatches {
			break
		}
	}
}

func projectSearchSnippet(line string, start, end int) string {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) <= 120 {
		return trimmed
	}
	// Center a window around the match for long lines.
	winStart := max(0, start-36)
	for winStart > 0 && !utf8.RuneStart(line[winStart]) {
		winStart--
	}
	winEnd := min(len(line), max(end+64, winStart+120))
	for winEnd < len(line) && !utf8.RuneStart(line[winEnd]) {
		winEnd++
	}
	snippet := strings.TrimSpace(line[winStart:winEnd])
	if winStart > 0 {
		snippet = "…" + snippet
	}
	if winEnd < len(line) {
		snippet = snippet + "…"
	}
	return snippet
}

func (a *lab) openProjectSearch() {
	if a.project.workspace == nil || a.client.marked != nil || a.search.marked || a.search.replaceMarked || a.project.search.marked {
		return
	}
	e := a.doc.Editor
	if !a.project.searchOpen && !a.structure.active && e.Anchor.Block == e.Cursor.Block && e.Anchor.Field == e.Cursor.Field {
		if selection := e.Copy(); selection != "" && !strings.ContainsAny(selection, "\r\n") {
			a.project.search.query = selection
		}
	}
	a.project.sidebar = true
	a.project.searchOpen = true
	a.project.search.focus = true
	a.ui.Invalidate()
}

func (a *lab) toggleProjectSearch() {
	if a.project.workspace == nil {
		return
	}
	if a.project.searchOpen {
		a.closeProjectSearch()
		return
	}
	a.openProjectSearch()
}

func (a *lab) closeProjectSearch() {
	if !a.project.searchOpen {
		return
	}
	a.project.searchOpen = false
	a.project.search.focus, a.project.search.marked = false, false
	a.paperRef.Focus()
	a.ui.Invalidate()
}

func (a *lab) projectSearchShortcut(ev ui.InputEvent) bool {
	if ev.Kind == ui.InputKeyDown && ev.Mods == ui.Alt && !a.project.search.marked {
		switch ev.Key {
		case ui.KeyC:
			a.project.search.options.caseSensitive = !a.project.search.options.caseSensitive
			a.ui.Invalidate()
			return true
		case ui.KeyW:
			a.project.search.options.wholeWord = !a.project.search.options.wholeWord
			a.ui.Invalidate()
			return true
		case ui.KeyR:
			a.project.search.options.regex = !a.project.search.options.regex
			a.ui.Invalidate()
			return true
		}
	}
	return a.searchApplicationShortcut(ev)
}

func (a *lab) openProjectSearchMatch(match projectSearchMatch) {
	a.search.query = a.project.search.query
	a.search.options = a.project.search.options
	a.search.open = true
	a.search.focus = false
	a.search.key = searchKey{}
	a.requestProjectLocation(match.path, match.line)
	a.syncSearch()
	a.ui.Invalidate()
}

func (a *lab) renderProjectSearch(c *ui.Context, p *projectSession, width, height float32, pal palette) {
	ps := &p.search
	if p != a.closingProjectSidebar {
		ps.update(p, a.doc.Path, a.doc.Editor)
	}
	errorColor := ui.Hex("#B4473A")
	if pal.dark {
		errorColor = ui.Hex("#E07A6B")
	}
	panel := ui.Column(c).Size(width, height).Shrink(0).PaddingTop(toolbarHeight).
		Background(pal.text.Alpha(.035)).Label(messages().CommandEditFindInFiles())
	panel.Children(func() {
		ui.Row(c).Height(36).Padding(0, 8).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Text(c, messages().CommandEditFindInFiles()).FontSize(13).FontWeight(600).TextColor(pal.text).
				Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
			a.renderProjectSearchToggle(c, p, pal)
			a.renderProjectRefresh(c, p, pal)
		})
		ui.Box(c).Height(1).FillWidth().Background(pal.text.Alpha(.09))
		ui.Column(c).FillWidth().Padding(6, 8).Gap(6).Shrink(0).Children(func() {
			ui.Row(c).FillWidth().Height(28).PaddingX(6).Radius(6).Background(pal.paper).
				Border(1, pal.text.Alpha(.12)).AlignItems(ui.Center).Children(func() {
				input := ui.TextInputBase(c, &ps.query).
					Label(messages().CommandEditFindInFiles()).
					Placeholder(messages().ProjectSearchPlaceholder()).
					PlaceholderColor(pal.speaker).
					FontSize(12).TextColor(pal.text).Height(26).Grow(1).MinWidth(0).PaddingX(2).FocusRing(false).
					Bind(&ps.input).HandleInput(a.projectSearchShortcut).
					ObserveInput(func(ev ui.InputEvent) { trackReplacePreedit(&ps.marked, ev) }).
					OnTextKey(func(key ui.TextKey) bool {
						if ps.marked {
							return false
						}
						if key.Key == ui.KeyEscape && key.Mods == 0 {
							ps.query = key.Text()
							a.closeProjectSearch()
							return true
						}
						return false
					})
				if input.FocusLeft() {
					ps.marked = false
				}
				if ps.focus {
					ps.input.SelectAll(c)
					ps.focus = false
				}
			})
			ui.Row(c).FillWidth().Height(24).Gap(3).AlignItems(ui.Center).Children(func() {
				searchOptionToggle(c, "Aa", messages().SearchCaseSensitive(), "Alt+C", pal, ps.options.caseSensitive, func() {
					ps.options.caseSensitive = !ps.options.caseSensitive
				})
				searchOptionToggle(c, "W", messages().SearchWholeWord(), "Alt+W", pal, ps.options.wholeWord, func() {
					ps.options.wholeWord = !ps.options.wholeWord
				})
				searchOptionToggle(c, ".*", messages().SearchRegex(), "Alt+R", pal, ps.options.regex, func() {
					ps.options.regex = !ps.options.regex
				})
				ui.Box(c).Grow(1).MinWidth(0)
				switch {
				case ps.patternErr != nil:
					ui.Text(c, messages().SearchInvalidRegex()).FontSize(11).TextColor(errorColor).Shrink(0).Tooltip(ps.patternErr.Error())
				case ps.totalHits > 0:
					ui.Text(c, messages().ProjectSearchSummary(ps.fileCount, ps.totalHits)).FontSize(11).TextColor(pal.speaker).Shrink(0).SingleLine().Ellipsis("…")
				case ps.query != "":
					ui.Text(c, messages().SearchNoResults()).FontSize(11).TextColor(errorColor).Shrink(0).SingleLine()
				}
			})
		})
		ui.Box(c).Height(1).FillWidth().Background(pal.text.Alpha(.09))
		viewport := max(0, height-toolbarHeight-37-71)
		if ps.query == "" {
			ui.Column(c).FillWidth().Height(viewport).Padding(12, 10).Children(func() {
				ui.Text(c, messages().ProjectSearchEmpty()).FontSize(12).TextColor(pal.speaker)
			})
			return
		}
		ps.scroll.height = viewport
		ps.scroll.limit = float64(max(0, projectSearchRowHeight*float32(len(ps.rows))-viewport))
		ps.scroll.clampEdges = true
		ps.scroll.update(c, a.now, a.frameDelta(), a.reduceMotion(c))
		top := float32(ps.scroll.viewport.Value)
		start := max(0, int(top/projectSearchRowHeight))
		end := min(len(ps.rows), int(math.Ceil(float64((top+viewport)/projectSearchRowHeight))))
		ui.Box(c).FillWidth().Height(viewport).Clip().HandleInput(ps.scroll.input).Children(func() {
			for i := start; i < end; i++ {
				a.renderProjectSearchRow(c, ps.rows[i], float32(i)*projectSearchRowHeight-top+2, pal)
			}
		})
	})
}

func (a *lab) renderProjectSearchRow(c *ui.Context, row projectSearchRow, top float32, pal palette) {
	if row.header {
		ui.Row(c).Key("hdr:"+row.relative).Absolute().Top(top).Left(8).Right(8).Height(projectSearchRowHeight - 2).
			Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, row.relative).FontSize(11).FontWeight(600).TextColor(pal.text).
				Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(row.relative)
			ui.Text(c, fmt.Sprintf("%d", row.count)).FontSize(11).TextColor(pal.speaker).Shrink(0)
		})
		return
	}
	m := row.match
	key := fmt.Sprintf("hit:%s:%d:%d", m.relative, m.line, m.column)
	label := fmt.Sprintf("%s:%d %s", m.relative, m.line, m.snippet)
	btn := ui.ButtonBase(c).Key(key).Label(label).Tooltip(label).KeepFocus().
		Absolute().Top(top).Left(5).Right(5).Height(projectSearchRowHeight - 4).
		PaddingX(8).Radius(6).Row().Gap(6).AlignItems(ui.Center)
	if btn.Hovered() {
		btn.Background(pal.text.Alpha(.07))
	}
	btn.Children(func() {
		ui.Text(c, fmt.Sprintf("%d", m.line)).FontSize(11).TextColor(pal.speaker).Shrink(0)
		ui.Text(c, m.snippet).FontSize(12).TextColor(pal.text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
	}).OnClick(func() {
		a.openProjectSearchMatch(m)
	})
}

func (a *lab) renderProjectSearchToggle(c *ui.Context, p *projectSession, pal palette) {
	label := messages().CommandEditFindInFiles()
	if p.searchOpen {
		label = messages().ProjectBackToFiles()
	}
	tooltip := label
	if shortcut := a.shortcutText("edit.findInFiles"); shortcut != "" && !p.searchOpen {
		tooltip = label + " · " + shortcut
	}
	button := ui.ButtonBase(c).Key("project-search-toggle").Label(label).Tooltip(tooltip).
		Role(ui.RoleCheckBox).Checked(p.searchOpen).KeepFocus().
		Size(24, 24).Shrink(0).Radius(6)
	ink := pal.speaker
	if p.searchOpen {
		button.Background(pal.text)
		ink = pal.paper
	} else if button.Hovered() {
		button.Background(pal.text.Alpha(.08))
	}
	button.Draw(func(out *ui.Painter, box ui.Rect) {
		drawProjectSearchIcon(out, box, ink)
	}).OnClick(a.toggleProjectSearch)
}

func drawProjectSearchIcon(out *ui.Painter, box ui.Rect, ink ui.Color) {
	cx, cy := box.X+box.W/2-1, box.Y+box.H/2-1
	out.Stroke(ui.Rect{X: cx - 4, Y: cy - 4, W: 8, H: 8}, ink, 4, 1.25)
	out.StrokePolyline([][2]float32{{cx + 2.8, cy + 2.8}, {cx + 6, cy + 6}}, 1.25, ink)
}
