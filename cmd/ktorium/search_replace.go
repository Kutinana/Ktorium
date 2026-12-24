package main

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

const replaceReviewRowHeight float32 = 58

var replaceReviewNewlines = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ")

type replaceReviewLine struct {
	line       int
	before     string
	after      string
	structural bool
	speaker    bool
	kinds      []ktory.SearchRangeKind
}

type replaceReviewState struct {
	open            bool
	motion          overlayMotion
	scroll          panelScroll
	source          string
	spans           []ktory.TextRange
	replacements    []string
	skipped         int
	replaceSpeakers bool
	deleteAll       bool
	proseCount      int
	speakerCount    int
	structuralCount int
	lines           []replaceReviewLine
}

func (a *lab) openReplace() {
	if a.structure.active || a.search.marked || a.search.replaceMarked || a.client.marked != nil {
		return
	}
	a.openSearch()
	a.search.replaceOpen = true
}

func (a *lab) toggleReplace() {
	s := &a.search
	if a.structure.active || s.replaceMarked {
		return
	}
	s.replaceOpen = !s.replaceOpen
	if !s.replaceOpen {
		s.input.Focus()
	}
	a.ui.Invalidate()
}

func (s *searchState) canReplace(hit searchMatch) bool {
	if hit.span.End <= hit.span.Start {
		return false
	}
	if hit.speaker && !s.replaceSpeakers {
		return false
	}
	return s.key.mode != ktory.TranslationMode || s.replaceOriginal || hit.field == ktory.TranslationField
}

func (s *searchState) hasReplaceMatch() bool {
	return s.replaceable ||
		s.replaceSpeakers && s.replaceableSpeakers ||
		s.replaceOriginal && s.replaceableOriginal
}

func (s *searchState) replaceHint() string {
	if len(s.matches) == 0 || s.key.mode == structureMode {
		return ""
	}
	if s.hasReplaceMatch() {
		return ""
	}
	if s.replaceableOriginal {
		return messages().SearchOriginalOnly()
	}
	return messages().SearchReadOnlyMatches()
}

func (a *lab) replaceSearch(all bool) {
	s, e := &a.search, a.doc.Editor
	if a.structure.active || !s.open || !s.replaceOpen || a.client.marked != nil || s.marked || s.replaceMarked {
		return
	}
	e.FinishWritingInput()
	a.syncSearch()
	if s.patternErr != nil {
		return
	}
	var spans []ktory.TextRange
	var replacements []string
	skipped, selected := 0, -1
	for i := range s.matches {
		index := (i + s.current) % len(s.matches)
		match := s.matches[index]
		if match.speaker && !s.replaceSpeakers {
			skipped++
		}
		if s.canReplace(match) {
			rep := s.replacement
			if s.options.regex && s.matcher != nil && len(match.submatch) >= 2 {
				matched := e.Text[match.span.Start:match.span.End]
				rep = string(s.matcher.ExpandString(nil, s.replacement, matched, match.submatch))
			}
			spans = append(spans, match.span)
			replacements = append(replacements, rep)
			if !all {
				selected = index
				break
			}
		}
	}
	if len(spans) == 0 {
		return
	}
	source := e.Text
	if all && e.Mode == ktory.ScriptMode {
		a.openReplaceReview(source, spans, replacements, skipped, s.replaceSpeakers, s.replacement == "")
		return
	}
	if all {
		a.applyReplaceAll(source, spans, replacements, skipped)
		return
	}
	var oldMatches []searchMatch
	if selected >= 0 {
		oldMatches = slices.Clone(s.matches)
	}
	e.ReplaceSearchText(source, spans, replacements...)
	a.syncSearch()
	if selected >= 0 && len(s.matches) > 0 {
		// Choose the next match from the old ordering after the edit. The
		// current hit may disappear or the replacement itself may match.
		s.nextAfterReplacement(oldMatches, selected, len(e.Text)-len(source))
	}
	a.ui.Invalidate()
}

func (a *lab) applyReplaceAll(source string, spans []ktory.TextRange, replacements []string, skipped int) {
	e := a.doc.Editor
	if e.Text != source {
		return
	}
	changed := e.ReplaceSearchText(source, spans, replacements...)
	a.syncSearch()
	label := messages().SearchReplaced(len(spans))
	if skipped != 0 {
		label = messages().SearchReplacedSkipped(len(spans), skipped)
	}
	a.showFileToastFor(label, actionToastHold)
	if changed {
		text, mode := e.Text, e.Mode
		a.files.toast.Actions = []fileNoticeAction{{messages().CommandEditUndo(), func() {
			if a.doc.Editor == e && e.Text == text && e.Mode == mode {
				a.command("undo", a.now)
				a.syncSearch()
			}
		}}}
		a.files.toast.Valid = func() bool { return a.doc.Editor == e && e.Text == text && e.Mode == mode }
	}
	a.ui.Invalidate()
}

func (a *lab) openReplaceReview(source string, spans []ktory.TextRange, replacements []string, skipped int, replaceSpeakers, deleteAll bool) {
	motion := a.search.review.motion
	review := buildReplaceReview(a.doc.Editor, source, spans, replacements, skipped, replaceSpeakers, deleteAll)
	review.open = true
	review.motion = motion
	a.search.review = review
	a.ui.Invalidate()
}

func (a *lab) cancelReplaceReview() {
	if !a.search.review.open {
		return
	}
	a.search.review.open = false
	if a.search.open && a.search.replaceOpen {
		a.search.replaceInput.Focus()
	}
	a.ui.Invalidate()
}

func (a *lab) confirmReplaceReview() {
	r := &a.search.review
	if !r.open {
		return
	}
	source, spans, replacements, skipped := r.source, r.spans, r.replacements, r.skipped
	r.open = false
	a.applyReplaceAll(source, spans, replacements, skipped)
}

func buildReplaceReview(e *ktory.Editor, source string, spans []ktory.TextRange, replacements []string, skipped int, replaceSpeakers, deleteAll bool) replaceReviewState {
	type plannedEdit struct {
		span        ktory.TextRange
		replacement string
		kind        ktory.SearchRangeKind
		block       ktory.Block
	}
	edits := make([]plannedEdit, len(spans))
	for i, sp := range spans {
		edits[i] = plannedEdit{span: sp, replacement: replacements[i]}
	}
	slices.SortFunc(edits, func(a, b plannedEdit) int { return a.span.Start - b.span.Start })

	sortedSpans := make([]ktory.TextRange, len(edits))
	sortedReps := make([]string, len(edits))
	review := replaceReviewState{
		source:          source,
		skipped:         skipped,
		replaceSpeakers: replaceSpeakers,
		deleteAll:       deleteAll,
	}

	blockIdx := 0
	for i := range edits {
		for blockIdx < len(e.Blocks) && e.Blocks[blockIdx].Line.End < edits[i].span.Start {
			blockIdx++
		}
		var b ktory.Block
		if blockIdx < len(e.Blocks) {
			b = e.Blocks[blockIdx]
		}
		edits[i].block = b
		edits[i].kind = e.ClassifySearchRange(b, edits[i].span)
		sortedSpans[i] = edits[i].span
		sortedReps[i] = edits[i].replacement
		switch {
		case edits[i].kind.Structural():
			review.structuralCount++
		case edits[i].kind == ktory.SearchRangeSpeaker:
			review.speakerCount++
		default:
			review.proseCount++
		}
	}
	review.spans = sortedSpans
	review.replacements = sortedReps

	// Group planned edits by line to build before/after previews and kind badges.
	for i := 0; i < len(edits); {
		lineIndex := edits[i].block.LineIndex
		line := edits[i].block.Line
		j := i + 1
		for j < len(edits) && edits[j].block.LineIndex == lineIndex {
			j++
		}
		before := strings.TrimSuffix(source[line.Start:line.End], "\r")
		var after strings.Builder
		at := line.Start
		var kinds []ktory.SearchRangeKind
		hasStructural, hasSpeaker := false, false
		for _, ed := range edits[i:j] {
			if ed.span.Start >= at && ed.span.End <= line.End {
				after.WriteString(source[at:ed.span.Start])
				after.WriteString(replaceReviewNewlines.Replace(ed.replacement))
				at = ed.span.End
			}
			if ed.kind.Structural() {
				hasStructural = true
			}
			if ed.kind == ktory.SearchRangeSpeaker {
				hasSpeaker = true
			}
			if !slices.Contains(kinds, ed.kind) {
				kinds = append(kinds, ed.kind)
			}
		}
		if at <= line.End {
			after.WriteString(source[at:line.End])
		}
		review.lines = append(review.lines, replaceReviewLine{
			line:       lineIndex + 1,
			before:     before,
			after:      strings.TrimSuffix(after.String(), "\r"),
			structural: hasStructural,
			speaker:    hasSpeaker,
			kinds:      kinds,
		})
		i = j
	}
	return review
}

func searchRangeKindLabel(kind ktory.SearchRangeKind) string {
	switch kind {
	case ktory.SearchRangeSpeaker:
		return messages().SearchReviewKindSpeaker()
	case ktory.SearchRangeComment:
		return messages().SearchReviewKindComment()
	case ktory.SearchRangeTag:
		return messages().SearchReviewKindTag()
	case ktory.SearchRangeSyntax:
		return messages().SearchReviewKindSyntax()
	default:
		return messages().SearchReviewKindProse()
	}
}

func (a *lab) renderReplaceReviewDialog(c *ui.Context, pal palette) {
	r := &a.search.review
	warnColor := errorInk(pal.dark)
	a.scriptSettingsDialogLook(c, pal, &r.open, &r.motion, "script-replace-review-dialog", messages().SearchReviewTitle(), 560, func(width float32) {
		_, windowHeight := c.Size()
		ui.Column(c).Width(width).Gap(4).Shrink(0).Children(func() {
			ui.Text(c, messages().SearchReviewSummary(len(r.spans), len(r.lines))).FontSize(13).TextColor(pal.text).MinWidth(0)
			if r.replaceSpeakers && r.speakerCount > 0 {
				ui.Text(c, messages().SearchReviewSpeakersIncluded(r.speakerCount)).FontSize(12).TextColor(pal.speaker).MinWidth(0)
			} else if r.skipped > 0 {
				ui.Text(c, messages().SearchReviewSpeakersSkipped(r.skipped)).FontSize(12).TextColor(pal.speaker).MinWidth(0)
			}
		})
		if r.structuralCount > 0 {
			ui.Box(c).Width(width).Padding(8, 10).Radius(8).
				Background(warnColor.Alpha(.12)).Border(1, warnColor.Alpha(.35)).Shrink(0).Children(func() {
				ui.Text(c, messages().SearchReviewStructuralWarning(r.structuralCount)).FontSize(12).TextColor(warnColor).MinWidth(0)
			})
		}
		maxList := max(float32(120), min(float32(300), windowHeight-280))
		listHeight := min(maxList, max(replaceReviewRowHeight, float32(len(r.lines))*replaceReviewRowHeight))
		r.scroll.height = listHeight
		r.scroll.limit = float64(max(0, float32(len(r.lines))*replaceReviewRowHeight-listHeight))
		r.scroll.clampEdges = true
		r.scroll.update(c, a.now, a.frameDelta(), a.reduceMotion(c))
		top := float32(r.scroll.viewport.Value)
		start := max(0, int(top/replaceReviewRowHeight))
		end := min(len(r.lines), int(math.Ceil(float64((top+listHeight)/replaceReviewRowHeight))))
		ui.Box(c).Width(width).Height(listHeight).Radius(8).Background(pal.text.Alpha(.04)).
			Border(1, pal.text.Alpha(.08)).Clip().HandleInput(r.scroll.input).Children(func() {
			for i := start; i < end; i++ {
				item := r.lines[i]
				rowTop := float32(i)*replaceReviewRowHeight - top
				ui.Column(c).Key(fmt.Sprintf("review-line-%d", item.line)).
					Absolute().Top(rowTop).Left(0).Width(width).Height(replaceReviewRowHeight).
					Padding(6, 10).Gap(2).BorderWidth(0, 0, 1, 0).BorderColor(pal.text.Alpha(.07)).Children(func() {
					ui.Row(c).FillWidth().Height(16).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, fmt.Sprintf("L%d", item.line)).FontSize(11).FontWeight(600).TextColor(pal.speaker).Shrink(0)
						for _, kind := range item.kinds {
							badgeBg := pal.text.Alpha(.08)
							badgeInk := pal.speaker
							if kind.Structural() {
								badgeBg = warnColor.Alpha(.15)
								badgeInk = warnColor
							}
							ui.Box(c).Padding(1, 5).Radius(4).Background(badgeBg).Shrink(0).Children(func() {
								ui.Text(c, searchRangeKindLabel(kind)).FontSize(10).FontWeight(600).TextColor(badgeInk).SingleLine()
							})
						}
					})
					ui.Text(c, "- "+item.before).FontSize(11).TextColor(pal.speaker).SingleLine().Ellipsis("…").Tooltip(item.before)
					ui.Text(c, "+ "+item.after).FontSize(11).TextColor(pal.text).SingleLine().Ellipsis("…").Tooltip(item.after)
				})
			}
		})
		applyLabel := messages().SearchReviewApply()
		if r.deleteAll {
			applyLabel = messages().SearchReviewApplyDelete()
		}
		ui.Row(c).Width(width).Height(30).Gap(6).Justify(ui.End).Children(func() {
			barButton(c, messages().SettingsCancel(), pal, false, a.cancelReplaceReview)
			barButton(c, applyLabel, pal, true, a.confirmReplaceReview)
		})
	}, scriptDialogStyle{pad: 16, gap: 10, dismiss: a.cancelReplaceReview})
}

func (s *searchState) nextAfterReplacement(old []searchMatch, index, delta int) {
	type key struct {
		block int
		field ktory.Field
		start int
	}
	position := func(hit searchMatch) key {
		field := hit.field
		if hit.source {
			field = ktory.RawField
		}
		return key{hit.position.Block, field, hit.start}
	}
	current := position(old[index])
	remaining := make(map[key]int, len(s.matches))
	for i, hit := range s.matches {
		remaining[position(hit)] = i
	}
	for i := 1; i < len(old); i++ {
		next := position(old[(index+i)%len(old)])
		if next.block == current.block && next.field == current.field && next.start > current.start {
			next.start += delta
		}
		if found, ok := remaining[next]; ok {
			s.current, s.reveal = found, true
			return
		}
	}
	s.current, s.reveal = 0, true
}

func (a *lab) renderReplaceRow(c *ui.Context, width float32, pal palette) {
	s := &a.search
	ui.Row(c).Key("replace-row").Width(width).Height(35).Shrink(0).PaddingX(8).Gap(5).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.text.Alpha(.08)).
		IgnoreInput(!s.replaceOpen).AccessHidden(!s.replaceOpen).Children(func() {
		if a.doc.Editor.Mode == ktory.TranslationMode {
			ui.Row(c).Height(24).Shrink(0).Padding(2).Radius(6).Background(pal.text.Alpha(.06)).Children(func() {
				for i, label := range []string{messages().SearchReplaceTranslation(), messages().SearchReplaceBoth()} {
					active := (i == 1) == s.replaceOriginal
					button := ui.ButtonBase(c).Label(label).Role(ui.RoleRadio).Checked(active).KeepFocus().
						Height(20).PaddingX(4).Radius(4).Shrink(0)
					ink := pal.text
					if active {
						button.Background(pal.text)
						ink = pal.paper
					}
					button.Children(func() { ui.Text(c, label).FontSize(12).TextColor(ink) }).
						OnClick(func() { s.replaceOriginal = i == 1 })
				}
			})
		}
		label := messages().SearchReplacement()
		input := ui.TextInputBase(c, &s.replacement).Label(label).Placeholder(label).PlaceholderColor(pal.speaker).
			FontSize(13).TextColor(pal.text).Height(28).Grow(1).MinWidth(0).PaddingX(4).FocusRing(false).
			Bind(&s.replaceInput).HandleInput(a.searchBarShortcut).
			ObserveInput(func(ev ui.InputEvent) { trackReplacePreedit(&s.replaceMarked, ev) }).
			OnTextKey(func(key ui.TextKey) bool {
				if s.replaceMarked {
					return false
				}
				switch {
				case key.Key == ui.KeyEscape && key.Mods == 0:
					if s.review.open {
						a.cancelReplaceReview()
					} else {
						a.closeSearch()
					}
				case key.Key == ui.KeyTab && (key.Mods == 0 || key.Mods == ui.Shift):
					s.input.Focus()
				case key.Key == ui.KeyEnter && (key.Mods == 0 || key.Mods == ui.Ctrl|ui.Alt):
					s.replacement = key.Text()
					a.replaceSearch(key.Mods != 0)
				default:
					return false
				}
				return true
			})
		if input.FocusLeft() {
			s.replaceMarked = false
		}
		if s.replaceFocus {
			input.Focus()
			s.replaceFocus = false
		}
		if a.doc.Editor.Mode != ktory.TranslationMode {
			speakerToggle := ui.ButtonBase(c).Key("replace-speakers").
				Label(messages().SearchReplaceSpeakers()).
				Tooltip(messages().SearchReplaceSpeakersTooltip()).
				Role(ui.RoleCheckBox).Checked(s.replaceSpeakers).KeepFocus().
				Height(24).PaddingX(6).Radius(6).Shrink(0).
				Border(1, pal.text.Alpha(.15))
			ink := pal.speaker
			if s.replaceSpeakers {
				speakerToggle.Background(pal.text)
				ink = pal.paper
			} else if speakerToggle.Hovered() {
				speakerToggle.Background(pal.text.Alpha(.08))
			}
			speakerToggle.Children(func() {
				ui.Text(c, messages().SearchReplaceSpeakers()).FontSize(12).TextColor(ink).SingleLine()
			}).OnClick(func() { s.replaceSpeakers = !s.replaceSpeakers })
		}
		disabled := !s.hasReplaceMatch()
		replaceRowButton(c, pal, messages().CommandEditReplace(), "Enter", disabled, func() { a.replaceSearch(false) })
		all := messages().SearchReplaceAll()
		if s.replacement == "" {
			all = messages().SearchDeleteAll()
		}
		replaceRowButton(c, pal, all, "Ctrl+Alt+Enter", disabled, func() { a.replaceSearch(true) })
	})
}

func trackReplacePreedit(marked *bool, ev ui.InputEvent) {
	switch ev.Kind {
	case ui.InputCompose:
		*marked = ev.Text != ""
	case ui.InputText:
		*marked = false
	}
}

func replaceRowButton(c *ui.Context, pal palette, label, keys string, disabled bool, action func()) {
	button := ui.ButtonBase(c).Label(label).KeepFocus().Height(24).PaddingX(6).Radius(8).Shrink(0).
		Border(1, pal.text.Alpha(.15)).Disabled(disabled)
	if keys != "" {
		button.Tooltip(label + " · " + keys)
	}
	if disabled {
		button.Opacity(.40)
	} else if button.Hovered() {
		button.Background(pal.text.Alpha(.08))
	}
	button.Children(func() { ui.Text(c, label).FontSize(12).TextColor(pal.text).SingleLine() }).OnClick(action)
}
