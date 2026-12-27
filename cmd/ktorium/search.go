package main

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/motion"
)

const (
	searchHeight     float32 = 34
	searchPadding    float32 = 8
	searchBarSpace           = searchHeight + 2*searchPadding
	searchFadeHeight float32 = 24
)

type searchOptions struct {
	caseSensitive bool
	wholeWord     bool
	regex         bool
}

func compileSearchPattern(query string, opts searchOptions) (*regexp.Regexp, error) {
	if query == "" {
		return nil, nil
	}
	pattern := query
	if !opts.regex {
		pattern = regexp.QuoteMeta(pattern)
	}
	if !opts.caseSensitive {
		pattern = `(?i)` + pattern
	}
	return regexp.Compile(pattern)
}

func isSearchWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || r == '_'
}

func isWholeWordMatch(text string, start, end int) bool {
	if start < 0 || end <= start || end > len(text) {
		return false
	}
	first, _ := utf8.DecodeRuneInString(text[start:end])
	if isSearchWordRune(first) && start > 0 {
		prev, _ := utf8.DecodeLastRuneInString(text[:start])
		if isSearchWordRune(prev) {
			return false
		}
	}
	last, _ := utf8.DecodeLastRuneInString(text[start:end])
	if isSearchWordRune(last) && end < len(text) {
		next, _ := utf8.DecodeRuneInString(text[end:])
		if isSearchWordRune(next) {
			return false
		}
	}
	return true
}

func findSearchMatches(matcher *regexp.Regexp, text string, opts searchOptions) [][]int {
	var raw [][]int
	if opts.regex {
		raw = matcher.FindAllStringSubmatchIndex(text, -1)
	} else {
		raw = matcher.FindAllStringIndex(text, -1)
	}
	if len(raw) == 0 {
		return nil
	}
	out := raw[:0]
	for _, loc := range raw {
		if len(loc) < 2 || loc[1] <= loc[0] {
			continue
		}
		if opts.wholeWord && !isWholeWordMatch(text, loc[0], loc[1]) {
			continue
		}
		out = append(out, loc)
	}
	return out
}

func relativeSubmatch(index []int) []int {
	if len(index) < 2 {
		return nil
	}
	origin := index[0]
	rel := make([]int, len(index))
	for i, pos := range index {
		if pos >= 0 {
			rel[i] = pos - origin
		} else {
			rel[i] = -1
		}
	}
	return rel
}

func matchesNonEmpty(matcher *regexp.Regexp, text string, opts searchOptions) bool {
	return len(findSearchMatches(matcher, text, searchOptions{wholeWord: opts.wholeWord})) > 0
}

type searchMatch struct {
	position   ktory.Position
	node       int
	field      ktory.Field
	start, end int
	source     bool
	span       ktory.TextRange
	speaker    bool
	submatch   []int
}

type searchKey struct {
	editor        *ktory.Editor
	text, query   string
	options       searchOptions
	from, to      string
	mode          ktory.Mode
	typingSpeaker int
}

type searchState struct {
	open, focus, reveal, marked                                               bool
	query                                                                     string
	options                                                                   searchOptions
	matcher                                                                   *regexp.Regexp
	patternErr                                                                error
	input                                                                     ui.Handle
	appearance, expansion, replaceHeight                                      motion.Spring
	replaceOpen, replaceFocus, replaceMarked, replaceOriginal, replaceSpeakers bool
	replacement                                                               string
	replaceInput                                                              ui.Handle
	key                                                                       searchKey
	matches                                                                   []searchMatch
	replaceable, replaceableOriginal, replaceableSpeakers                     bool
	lines                                                                     map[int]ktory.Block
	current, revision                                                         int
	review                                                                    replaceReviewState
}

func (s *searchState) updateStructure(e *ktory.Editor, graph structureGraph, source string) {
	if !s.open {
		return
	}
	key := searchKey{editor: e, text: source, query: s.query, options: s.options, mode: structureMode}
	if key == s.key {
		return
	}
	if s.key.mode == ktory.Performance {
		s.revision++
	}
	s.key, s.current, s.reveal = key, 0, false
	s.matches = s.matches[:0]
	s.replaceable, s.replaceableOriginal, s.replaceableSpeakers = false, false, false
	s.matcher, s.patternErr = nil, nil
	clear(s.lines)
	if s.query == "" {
		return
	}
	matcher, err := compileSearchPattern(s.query, s.options)
	if err != nil {
		s.patternErr = err
		return
	}
	s.matcher = matcher
	for index, node := range graph.Nodes {
		if node.Missing {
			continue
		}
		found := matchesNonEmpty(matcher, structureNodeTitle(node), s.options)
		for _, option := range node.Options {
			if found {
				break
			}
			found = matchesNonEmpty(matcher, option.Text, s.options)
		}
		if found {
			s.matches = append(s.matches, searchMatch{node: index})
		}
	}
	s.reveal = len(s.matches) > 0
}

func (s *searchState) update(e *ktory.Editor) {
	if !s.open {
		return
	}
	source := e.SourceText()
	key := searchKey{editor: e, text: source, query: s.query, options: s.options, mode: e.Mode}
	if e.Mode == ktory.TranslationMode {
		key.from, key.to = e.TranslationLanguages()
	}
	if e.Mode == ktory.Writing && e.SpeakerTyping {
		key.typingSpeaker = e.Cursor.Block
	}
	if key == s.key {
		return
	}
	old, hadMatch := s.match()
	keep := hadMatch && s.key.query == key.query && s.key.options == key.options && s.key.mode == key.mode && s.key.editor == key.editor
	if s.key.mode == ktory.Performance || key.mode == ktory.Performance {
		s.revision++
	}
	s.key, s.current = key, 0
	s.matches = s.matches[:0]
	s.replaceable, s.replaceableOriginal, s.replaceableSpeakers = false, false, false
	s.matcher, s.patternErr = nil, nil
	clear(s.lines)
	if key.query == "" {
		return
	}
	matcher, err := compileSearchPattern(key.query, key.options)
	if err != nil {
		s.patternErr = err
		return
	}
	s.matcher = matcher
	if s.lines == nil {
		s.lines = make(map[int]ktory.Block)
	}
	origin := e.Cursor
	if e.Anchor.Block == origin.Block && e.Anchor.Field == origin.Field {
		origin.Offset = min(origin.Offset, e.Anchor.Offset)
	}
	originBlock, hasOrigin := e.CursorBlock()
	seek := !keep && hasOrigin
	for _, block := range e.Blocks {
		if block.Rule || block.Draft {
			continue
		}
		start := len(s.matches)
		switch e.Mode {
		case ktory.Performance, ktory.ScriptMode:
			line := block.Line
			value := e.Text[line.Start:line.End]
			prose, speakers := e.SearchTextRanges(block, ktory.RawField)
			for _, index := range findSearchMatches(matcher, value, key.options) {
				pos := sourceSearchPosition(block, line.Start+index[0])
				hit := searchMatch{position: pos, field: pos.Field, start: index[0], end: index[1], source: true}
				if key.options.regex {
					hit.submatch = relativeSubmatch(index)
				}
				hit.assignRange(line.Start, prose, speakers, e.Mode == ktory.ScriptMode)
				s.matches = append(s.matches, hit)
			}
			if len(s.matches) > start {
				s.lines[block.ID] = block
			}
		case ktory.TranslationMode:
			if !block.Line.IsBeat() && block.Kind != ktory.Option && block.Kind != ktory.SpeakerDeclaration {
				continue
			}
			s.addDisplayMatches(e, matcher, block, originalField, block.Original, false)
			if cell, ok := block.Cell(ktory.TranslationField); ok && !block.Multiline {
				s.addDisplayMatches(e, matcher, block, cell.Field, cell.Text, cell.Editable)
			}
		case ktory.Writing:
			for _, cell := range block.Fields {
				switch cell.Field {
				case ktory.SpeakerField:
					s.addDisplayMatches(e, matcher, block, cell.Field, cell.Text, false)
				case ktory.BodyField, ktory.OptionField:
					s.addDisplayMatches(e, matcher, block, cell.Field, cell.Text, true)
				}
			}
		}
		if seek && block.LineIndex >= originBlock.LineIndex {
			for i := start; i < len(s.matches); i++ {
				if block.ID != origin.Block || s.matches[i].atOrAfter(block, origin) {
					s.current, seek = i, false
					break
				}
			}
		}
	}
	if keep {
		s.current = min(s.closestMatch(old), max(len(s.matches)-1, 0))
	}
	for _, hit := range s.matches {
		if hit.span.End <= hit.span.Start {
			continue
		}
		if key.mode == ktory.TranslationMode && hit.field == originalField {
			s.replaceableOriginal = true
		} else if hit.speaker {
			s.replaceableSpeakers = true
		} else {
			s.replaceable = true
		}
	}
	current, hasMatch := s.match()
	if hasMatch && (!keep || old.position != current.position || old.start != current.start) {
		s.reveal = true
	}
}

func (hit searchMatch) atOrAfter(block ktory.Block, origin ktory.Position) bool {
	if hit.source {
		cell, ok := block.Cell(origin.Field)
		return !ok || block.Line.Start+hit.end > cell.Start+origin.Offset
	}
	if hit.field == origin.Field {
		return hit.end > origin.Offset
	}
	// Writing puts the speaker before the body. Translation puts the
	// read-only original before the editable translation.
	return origin.Field == ktory.SpeakerField || origin.Field == ktory.StopField
}

func (s *searchState) closestMatch(old searchMatch) int {
	for i, m := range s.matches {
		if m.position.Block == old.position.Block && m.field == old.field && m.start >= old.start {
			return i
		}
	}
	return s.current
}

func (s *searchState) addDisplayMatches(e *ktory.Editor, matcher *regexp.Regexp, block ktory.Block, field ktory.Field, value string, editable bool) {
	sourceField := field
	if field == originalField {
		sourceField = 0
	}
	prose, speakers := e.SearchTextRanges(block, sourceField)
	for _, index := range findSearchMatches(matcher, value, s.key.options) {
		pos := ktory.Position{Block: block.ID, Field: field}
		if field == originalField {
			pos.Field = ktory.StopField
			if _, ok := block.Cell(ktory.TranslationField); ok {
				pos.Field = ktory.TranslationField
			}
		}
		if editable {
			pos.Offset = index[0]
		}
		hit := searchMatch{position: pos, field: field, start: index[0], end: index[1],
			speaker: field == ktory.SpeakerField || block.Kind == ktory.SpeakerDeclaration}
		if s.key.options.regex {
			hit.submatch = relativeSubmatch(index)
		}
		if len(prose) > 0 {
			hit.assignRange(prose[0].Start, prose, speakers, false)
		} else if len(speakers) > 0 {
			raw := e.Text[speakers[0].Start:speakers[0].End]
			if len(raw) == len(value) && strings.EqualFold(raw, value) {
				hit.assignRange(speakers[0].Start, prose, speakers, false)
			}
		}
		s.matches = append(s.matches, hit)
	}
}

func (m *searchMatch) assignRange(base int, prose, speakers []ktory.TextRange, scriptMode bool) {
	start, end := base+m.start, base+m.end
	for _, span := range prose {
		if span.Start <= start && end <= span.End {
			m.span = ktory.TextRange{Start: start, End: end}
			return
		}
	}
	for _, span := range speakers {
		if span.Start <= start && end <= span.End {
			m.span = ktory.TextRange{Start: start, End: end}
			m.speaker = true
			return
		}
	}
	if scriptMode && end > start {
		for _, span := range speakers {
			if start < span.End && end > span.Start {
				m.span = ktory.TextRange{Start: start, End: end}
				m.speaker = true
				return
			}
		}
	}
}

func sourceSearchPosition(block ktory.Block, absolute int) ktory.Position {
	pos := ktory.Position{Block: block.ID}
	for _, cell := range block.Fields {
		pos.Field, pos.Offset = cell.Field, min(cell.End, max(cell.Start, absolute))-cell.Start
		if absolute < cell.End || cell.Field == ktory.RawField {
			break
		}
	}
	return pos
}

func (s *searchState) match() (searchMatch, bool) {
	if s.current < 0 || s.current >= len(s.matches) {
		return searchMatch{}, false
	}
	return s.matches[s.current], true
}

func (s *searchState) move(direction int) {
	if n := len(s.matches); n > 0 {
		s.current = (s.current + direction + n) % n
		s.reveal = true
	}
}

func (s *searchState) version() int {
	if s == nil {
		return 0
	}
	return s.revision
}

func (s *searchState) rawPerformance(id int) bool {
	if s == nil || !s.open {
		return false
	}
	_, ok := s.lines[id]
	return ok
}

func (s *searchState) height(c *ui.Context, dt time.Duration, reduced bool) float32 {
	target, period := 0., motion.Control
	if s.open {
		target, period = float64(searchBarSpace), motion.Layout
	}
	extra := 0.
	if s.open && s.replaceOpen {
		extra = 35
		if s.replaceHint() != "" {
			extra += 24
		}
	}
	if advanceSettingsSpring(&s.replaceHeight, extra, dt, motion.Layout, false, reduced) {
		c.AnimationFrame()
	}
	fading := stepVisibility(&s.appearance, s.open, dt, reduced)
	if step(&s.expansion, target, dt, period, false, reduced) || fading {
		c.AnimationFrame()
	}
	return float32(s.expansion.Value + s.replaceHeight.Value)
}

// Fade the clipped content into the paper, leaving the first line clear at
// the top of the document. Popups and other controls are painted afterwards.
func (s *searchState) drawBottomFade(out *ui.Painter, viewport ui.Rect, paper ui.Color, available float32) {
	alpha := float32(s.appearance.Value)
	viewport.H = min(searchFadeHeight, available, viewport.H/4)
	if alpha <= 0 || viewport.H <= 0 || viewport.W <= 0 {
		return
	}
	out.FillGradient(viewport, ui.LinearGradient{Angle: 180, From: paper.Alpha(alpha), To: paper.Alpha(0)}, 0)
}

func (a *lab) openSearch() {
	if a.client.marked != nil || a.search.marked || a.search.replaceMarked {
		return
	}
	e := a.doc.Editor
	if !a.search.open && !a.structure.active && e.Anchor.Block == e.Cursor.Block && e.Anchor.Field == e.Cursor.Field {
		if selection := e.Copy(); selection != "" && !strings.ContainsAny(selection, "\r\n") {
			a.search.query = selection
		}
	}
	e.FinishWritingInput()
	if !a.search.open {
		a.search.replaceOpen, a.search.replaceOriginal, a.search.replaceSpeakers = false, false, false
		a.search.reveal = len(a.search.matches) > 0
		if a.search.key.mode == ktory.Performance {
			a.search.revision++
		}
		a.search.key = searchKey{}
	}
	a.search.open, a.search.focus = true, true
}

func (a *lab) syncSearch() {
	if a.structure.active {
		a.search.updateStructure(a.doc.Editor, a.structure.graph, a.structure.source)
		return
	}
	a.search.update(a.doc.Editor)
}

func (a *lab) closeSearch() {
	if !a.search.open {
		return
	}
	a.syncSearch()
	if match, ok := a.search.match(); ok && !a.structure.active {
		a.doc.Editor.SetCursor(match.position, false)
		a.paper.manual = time.Time{}
		a.paper.verticalSet = false
		a.paper.userAction(a.now, false)
	}
	a.search.open, a.search.focus, a.search.reveal, a.search.marked = false, false, false, false
	a.search.replaceFocus, a.search.replaceMarked = false, false
	a.search.review.open = false
	if a.search.key.mode == ktory.Performance {
		a.search.revision++
	}
	a.paperRef.Focus()
}

func (a *lab) handleSearchToggleKey(ev ui.InputEvent) bool {
	if ev.Kind != ui.InputKeyDown || ev.Mods != ui.Alt || !a.search.open || a.search.review.open || a.client.marked != nil || a.search.marked || a.search.replaceMarked {
		return false
	}
	switch ev.Key {
	case ui.KeyC:
		a.search.options.caseSensitive = !a.search.options.caseSensitive
	case ui.KeyW:
		a.search.options.wholeWord = !a.search.options.wholeWord
	case ui.KeyR:
		a.search.options.regex = !a.search.options.regex
	default:
		return false
	}
	a.syncSearch()
	a.ui.Invalidate()
	return true
}

func (a *lab) searchKey(ev ui.InputEvent) bool {
	if a.handleSearchToggleKey(ev) {
		return true
	}
	if ev.Kind != ui.InputKeyDown || ev.Mods != 0 || ev.Key != ui.KeyEscape || !a.search.open || a.client.marked != nil {
		return false
	}
	if a.search.review.open {
		a.cancelReplaceReview()
		return true
	}
	a.closeSearch()
	return true
}

func (a *lab) searchBarShortcut(ev ui.InputEvent) bool {
	if a.handleSearchToggleKey(ev) {
		return true
	}
	return a.searchApplicationShortcut(ev)
}

func (a *lab) searchBar(c *ui.Context, width float32, pal palette) {
	s := &a.search
	alpha := float32(s.appearance.Value)
	if alpha <= 0 && !s.open {
		return
	}
	errorColor := ui.Hex("#B4473A")
	if pal.dark {
		errorColor = ui.Hex("#E07A6B")
	}
	barWidth := min(float32(480), max(0, width-32))
	ui.Column(c).Key("search-bar").Absolute().Top(searchPadding).Left((width-barWidth)/2).
		Size(barWidth, searchHeight+float32(s.replaceHeight.Value)).Clip().
		Radius(12).Background(popupFill(pal)).Border(1, pal.text.Alpha(.10)).
		Opacity(alpha).Translate(0, -4*(1-float32(s.expansion.Value)/searchBarSpace)).Disabled(!s.open).Children(func() {
		ui.Row(c).Width(barWidth).Height(searchHeight).Shrink(0).PaddingX(8).AlignItems(ui.Center).Gap(3).Children(func() {
			direction := ui.KeyRight
			if s.replaceOpen {
				direction = ui.KeyDown
			}
			toggle := messages().SearchExpandReplace()
			if s.replaceOpen {
				toggle = messages().SearchCollapseReplace()
			}
			if !a.structure.active {
				ui.ButtonBase(c).Key("search-toggle-replace").Size(16, 16).Shrink(0).KeepFocus().Label(toggle).Tooltip(toggle).
					Draw(func(p *ui.Painter, box ui.Rect) {
						drawSettingsChevron(p, box.X+box.W/2, box.Y+box.H/2, direction, pal.speaker)
					}).OnClick(a.toggleReplace)
			}
			input := ui.TextInputBase(c, &s.query).Label(messages().CommandEditFind()).Placeholder(messages().CommandEditFind()).PlaceholderColor(pal.speaker).
				FontSize(13).TextColor(pal.text).Height(28).Grow(1).MinWidth(0).PaddingX(4).FocusRing(false).Bind(&s.input).
				HandleInput(a.searchBarShortcut).
				ObserveInput(func(ev ui.InputEvent) {
					switch ev.Kind {
					case ui.InputCompose:
						s.marked = ev.Text != ""
					case ui.InputText:
						s.marked = false
					}
				}).OnChange(a.syncSearch).
				OnTextKey(func(key ui.TextKey) bool {
					if s.marked {
						return false
					}
					switch {
					case key.Key == ui.KeyTab && (key.Mods == 0 || key.Mods == ui.Shift) && s.replaceOpen:
						s.query = key.Text()
						s.replaceInput.Focus()
						return true
					case key.Key == ui.KeyEscape && key.Mods == 0:
						if s.review.open {
							a.cancelReplaceReview()
							return true
						}
						s.query = key.Text()
						a.closeSearch()
						return true
					case key.Key == ui.KeyEnter && (key.Mods == 0 || key.Mods == ui.Shift):
						s.query = key.Text()
						a.syncSearch()
						direction := 1
						if key.Mods == ui.Shift {
							direction = -1
						}
						s.move(direction)
						return true
					}
					return false
				})
			if input.FocusLeft() {
				s.marked = false
			}
			if s.focus {
				s.input.SelectAll(c)
				s.focus = false
			}
			searchOptionToggle(c, "Aa", messages().SearchCaseSensitive(), "Alt+C", pal, s.options.caseSensitive, func() {
				s.options.caseSensitive = !s.options.caseSensitive
				a.syncSearch()
			})
			searchOptionToggle(c, "W", messages().SearchWholeWord(), "Alt+W", pal, s.options.wholeWord, func() {
				s.options.wholeWord = !s.options.wholeWord
				a.syncSearch()
			})
			searchOptionToggle(c, ".*", messages().SearchRegex(), "Alt+R", pal, s.options.regex, func() {
				s.options.regex = !s.options.regex
				a.syncSearch()
			})
			if s.patternErr != nil {
				ui.Text(c, messages().SearchInvalidRegex()).FontSize(12).TextColor(errorColor).Shrink(0).Tooltip(s.patternErr.Error())
			} else if len(s.matches) > 0 {
				ui.Text(c, fmt.Sprintf("%d / %d", s.current+1, len(s.matches))).FontSize(13).TextColor(pal.speaker).Shrink(0)
			} else if s.query != "" {
				ui.Text(c, messages().SearchNoResults()).FontSize(13).TextColor(errorColor).Shrink(0)
			}
			searchButton(c, "↑", messages().SearchPrevious(), "Shift+Enter", pal, len(s.matches) == 0, func() { s.move(-1) })
			searchButton(c, "↓", messages().SearchNext(), "Enter", pal, len(s.matches) == 0, func() { s.move(1) })
			searchButton(c, "×", messages().SearchClose(), "Esc", pal, false, a.closeSearch)
		})
		if !a.structure.active && (s.replaceOpen || s.replaceHeight.Value > 0) {
			a.renderReplaceRow(c, barWidth, pal)
			if hint := s.replaceHint(); hint != "" && s.replaceOpen {
				ui.Text(c, hint).Height(24).Shrink(0).PaddingX(12).FontSize(11).TextColor(pal.speaker).SingleLine().Tooltip(hint)
			}
		}
	})
}

func searchOptionToggle(c *ui.Context, text, label, shortcut string, pal palette, active bool, action func()) {
	button := ui.ButtonBase(c).Label(label).Tooltip(label+" · "+shortcut).Role(ui.RoleCheckBox).Checked(active).
		Size(24, 24).Shrink(0).Radius(6).KeepFocus().
		Row().AlignItems(ui.Center).Justify(ui.Center)
	color := pal.speaker
	if active {
		button.Background(pal.text)
		color = pal.paper
	} else if button.Hovered() {
		button.Background(pal.text.Alpha(.08))
	}
	button.Children(func() { ui.Text(c, text).FontSize(11).FontWeight(600).TextColor(color).SingleLine() }).OnClick(action)
}

func searchButton(c *ui.Context, text, label, shortcut string, pal palette, disabled bool, action func()) {
	button := ui.ButtonBase(c).Label(label).Tooltip(label+" · "+shortcut).Size(24, 24).Shrink(0).Radius(6).KeepFocus().Disabled(disabled).
		Row().AlignItems(ui.Center).Justify(ui.Center)
	if button.Hovered() && !disabled {
		button.Background(pal.text.Alpha(.08))
	}
	color := pal.speaker
	if disabled {
		color = color.Alpha(.40)
	}
	button.Children(func() { ui.Text(c, text).FontSize(15).TextColor(color) }).OnClick(action)
}

func (p *paper) revealSearch(c *ui.Context) {
	s := p.search
	if s == nil || !s.open || !s.reveal {
		return
	}
	s.reveal = false
	m, ok := s.match()
	row := p.byID[m.position.Block]
	if !ok || row == nil {
		return
	}
	rects := p.searchRects(m, row)
	y := row.y + row.height/2
	if len(rects) > 0 {
		y = rects[0].Y + rects[0].H/2
	}
	p.wheel.Reset()
	p.edge.Snap(0)
	p.pin = false
	target := min(p.limit, max(0, float64(y-p.viewportHeight/2)))
	if p.reduced {
		p.viewport.Snap(target)
	} else {
		p.viewport.Retarget(target)
		c.AnimationFrame()
	}
}

func (p *paper) drawSearch(out *ui.Painter, viewport ui.Rect) {
	s := p.search
	if s == nil || !s.open {
		return
	}
	y := viewport.Y - p.scrollY()
	for i, hit := range s.matches {
		row := p.byID[hit.position.Block]
		if row == nil || row.y+row.height+y < viewport.Y || row.y+y >= viewport.Y+viewport.H {
			continue
		}
		opacity := float32(.5)
		if i == s.current {
			opacity = 1
		}
		for _, rect := range p.searchRects(hit, row) {
			out.Fill(offsetRect(rect, viewport.X, y), p.palette.selection.Alpha(opacity), 2)
		}
	}
}

func (p *paper) searchRects(match searchMatch, row *paperRow) []ui.Rect {
	if match.source && match.field != ktory.RawField {
		return sourceBeatSearchRects(match, p.search.lines[row.id], row)
	}
	for _, run := range row.texts {
		if run.field == match.field {
			return runSearchRects(run, row, match.start, match.end)
		}
	}
	return nil
}

func sourceBeatSearchRects(match searchMatch, block ktory.Block, row *paperRow) []ui.Rect {
	start, end := block.Line.Start+match.start, block.Line.Start+match.end
	var rects []ui.Rect
	for _, run := range row.texts {
		cell, ok := block.Cell(run.field)
		if !ok || run.field == ktory.SpeakerField && cell.Start == cell.End {
			continue
		}
		last := cell.End
		if run.hasSuffix {
			if tag, found := block.Cell(ktory.TagField); found {
				last = tag.End
			}
		}
		if start >= last || end <= cell.Start {
			continue
		}
		firstIndex, lastIndex := max(start, cell.Start)-cell.Start, min(end, last)-cell.Start
		if run.atomic {
			firstIndex, lastIndex = 0, len(run.value)
		}
		rects = append(rects, runSearchRects(run, row, firstIndex, lastIndex)...)
	}
	if len(rects) == 0 {
		for _, run := range row.texts {
			if off, ok := run.index(match.position); ok {
				r, _ := run.bound(off, ui.TextDownstream)
				r.W = 4
				return []ui.Rect{offsetRect(r, row.shiftX(), row.y)}
			}
		}
	}
	return rects
}

func runSearchRects(run paperText, row *paperRow, start, end int) []ui.Rect {
	start, end = max(0, start), min(len(run.value), end)
	if start >= end {
		return nil
	}
	rects := run.selectionRects(start, end)
	for i, rect := range rects {
		rects[i] = offsetRect(rect, run.x+row.shiftX(), run.y+row.y)
	}
	return rects
}
