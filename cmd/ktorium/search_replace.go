package main

import (
	"slices"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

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
	var oldMatches []searchMatch
	if selected >= 0 {
		oldMatches = slices.Clone(s.matches)
	}
	changed := e.ReplaceSearchText(source, spans, replacements...)
	a.syncSearch()
	if selected >= 0 && len(s.matches) > 0 {
		// Choose the next match from the old ordering after the edit. The
		// current hit may disappear or the replacement itself may match.
		s.nextAfterReplacement(oldMatches, selected, len(e.Text)-len(source))
	}
	if all {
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
	}
	a.ui.Invalidate()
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
					a.closeSearch()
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
