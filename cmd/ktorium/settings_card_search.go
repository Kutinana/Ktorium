package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/motion"
)

type settingsResult struct {
	target   settingsTarget
	name     string
	row      settingRow
	navigate bool
}

func (target settingsTarget) key() string {
	if target.item == "" && target.child == 0 {
		return "category." + target.category
	}
	return fmt.Sprintf("result.%s.%d.%s", target.category, target.child, target.item)
}

func (a *lab) resetSettingsResults() {
	s := a.settingsPage
	if searchQuery(s.query, s.queryPreedit) != "" {
		s.pinned = true
		if s.category != "" {
			a.navigateSettings(settingsTarget{}, -1, "")
		}
	}
	s.selected = ""
	s.scroll.reset()
	s.revealSelection = true
}

func (a *lab) moveSettingsSelection(backward bool) {
	s := a.settingsPage
	count := len(s.targets)
	if count == 0 {
		return
	}
	index := slices.IndexFunc(s.targets, func(target settingsTarget) bool { return target.key() == s.selected })
	if backward {
		if index < 0 {
			index = 0
		}
		index--
	} else {
		index++
	}
	s.selected = s.targets[(index+count)%count].key()
	s.revealSelection = true
	if !s.pendingActivateSearch() {
		s.pendingFocus = s.control(s.selected)
	}
}

func (a *lab) activateSettingsSelection() {
	s := a.settingsPage
	if len(s.targets) == 0 {
		return
	}
	index := slices.IndexFunc(s.targets, func(target settingsTarget) bool { return target.key() == s.selected })
	target := s.targets[max(0, index)]
	a.navigateSettings(target, 1, target.key())
}

func (a *lab) settingsRoot(c *ui.Context, pal palette, width float32, content *settingsContent, catalog []settingsCategory) {
	s := a.settingsPage
	s.targets = s.targets[:0]
	query := searchQuery(s.query, s.queryPreedit)
	for i, category := range catalog {
		if query == "" {
			if i == 0 {
				settingsGroupHeading(c, pal, content, tr("settingsScript"))
			} else if i == scriptSettingsCategoryCount {
				settingsGroupHeading(c, pal, content, messages().SettingsProgram())
			}
			target := settingsTarget{category: category.id}
			a.addSettingsNavigation(c, pal, content, width, target, tr(category.label), a.settingsCategorySummary(category.id))
			continue
		}
		results := a.settingsSearchResults(category, query)
		if len(results) == 0 {
			continue
		}
		settingsGroupHeading(c, pal, content, tr(category.label))
		for _, result := range results {
			if result.navigate {
				a.addSettingsNavigation(c, pal, content, width, result.target, result.name, "")
				continue
			}
			s.targets = append(s.targets, result.target)
			var form settingsContent
			a.settingRow(c, pal, width-16, &form, result.row, false)
			content.add(result.target.key(), form.height, func() {
				row := ui.Column(c).Key("search-result").PaddingX(8).Width(width).Height(form.height).
					Focusable().TabStop(false).Bind(s.focusControl(result.target.key())).Label(result.name).
					HandleInput(func(ev ui.InputEvent) bool {
						if ev.Kind == ui.InputKeyDown && ev.Mods == 0 && ev.Key == ui.KeyEnter {
							a.navigateSettings(result.target, 1, result.target.key())
							return true
						}
						return a.handleApplicationOverlayKey(ev)
					})
				row.Children(form.items[0].draw)
			})
		}
	}
	if len(s.targets) == 0 {
		s.selected = ""
		return
	}
	if !slices.ContainsFunc(s.targets, func(target settingsTarget) bool { return target.key() == s.selected }) {
		s.selected = ""
		if query != "" {
			s.selected = s.targets[0].key()
		}
	}
}

func settingsGroupHeading(c *ui.Context, pal palette, content *settingsContent, label string) {
	content.space(12)
	content.add("", 24, func() {
		ui.Text(c, label).PaddingX(8).FontSize(11).TextColor(pal.speaker).FixedLineHeight(24).Role(ui.RoleHeading).Level(3)
	})
}

func (a *lab) addSettingsNavigation(c *ui.Context, pal palette, content *settingsContent, width float32, target settingsTarget, name, summary string) {
	s := a.settingsPage
	key := target.key()
	s.targets = append(s.targets, target)
	content.add(key, 36, func() {
		hovered := a.settingsNavigationRow(c, pal, width, key, name, summary, s.selected == key, func() {
			s.pinned = true
			s.selected = key
			a.navigateSettings(target, 1, key)
		})
		if hovered && !s.paintingOutgoing && target.item == "" && target.child == 0 && searchQuery(s.query, s.queryPreedit) == "" {
			s.categoryUnderPointer = target.category
		}
	})
}

func (a *lab) settingsNavigationRow(c *ui.Context, pal palette, width float32, key, name, summary string, selected bool, run func()) bool {
	b := ui.ButtonBase(c).Key(key).Label(name).Size(width, 36).PaddingX(8).Radius(6).
		Row().Gap(8).AlignItems(ui.Center).AccessSelected(selected).
		Bind(a.settingsPage.focusControl(key)).HandleInput(func(ev ui.InputEvent) bool {
		s := a.settingsPage
		if s.category == "" && searchQuery(s.query, s.queryPreedit) == "" &&
			!a.settingsPageComposing() && ev.Kind == ui.InputKeyDown && ev.Mods == 0 && ev.Key == ui.KeyRight {
			run()
			return true
		}
		return a.handleApplicationOverlayKey(ev)
	}).OnClick(run)
	hovered := b.Hovered()
	if !selected && hovered {
		b.Background(pal.text.Alpha(.06))
	}
	b.Children(func() {
		title := ui.Text(c, name).FontSize(13).TextColor(pal.text).SingleLine().MinWidth(0).Grow(1)
		if strings.HasPrefix(key, "tag-row-") {
			title.Font(sourceFont().Family).FontSize(12.5)
		}
		if summary != "" {
			spans := []ui.Span{{Text: summary}}
			if key == "category.tags" && a.tagCatalog.file.err != nil {
				spans[0].Color = errorInk(pal.dark)
			}
			if key == "category.problems" {
				errors, warnings, _ := a.problems.counts()
				number := fmt.Sprint(errors + warnings)
				if before, after, found := strings.Cut(summary, number); errors != 0 && found {
					spans = []ui.Span{{Text: before}, {Text: number, Color: errorInk(pal.dark)}, {Text: after}}
				}
			}
			ui.RichText(c, spans...).FontSize(12).TextColor(pal.speaker).SingleLine().
				TextAlign(ui.End).MaxWidth(width * .62).Shrink(0).Tooltip(summary)
		}
		ui.Box(c).Size(10, 12).Shrink(0).Role(ui.RoleNone).Draw(func(p *ui.Painter, box ui.Rect) {
			drawSettingsChevron(p, box.X+box.W/2, box.Y+box.H/2, ui.KeyRight, pal.speaker)
		})
	})
	return hovered
}

func (a *lab) settingsCategorySummary(category string) string {
	switch category {
	case "assets":
		return a.assetSummary()
	case "statistics":
		return counted("statusWordCount", a.statistics.value.Words)
	case "tags":
		return a.tagsSummary()
	case "history":
		return a.historySummary()
	case "problems":
		errors, warnings, _ := a.problems.counts()
		if n := errors + warnings; n != 0 {
			return messages().ProblemSummary(fmt.Sprint(n))
		}
		return messages().ProblemNone()
	case "speakers":
		entries, uses := a.speakerSettingsState().model()
		if len(entries)+len(uses) == 0 {
			return tr("settingsSummaryEmpty")
		}
		count := speakerMessage("settingsSummarySpeakers", map[string]any{"count": len(entries)})
		if len(uses) != 0 {
			count += " · " + speakerMessage("settingsSummaryUndeclared", map[string]any{"count": len(uses)})
		}
		return count
	case "languages":
		a.refreshScriptLanguagePage()
		s := &a.settingsPage.languages
		original := s.model.file.value(scriptOriginalLanguage)
		if original == "" {
			return tr("settingsSummaryNoOriginal")
		}
		switch len(s.translations) {
		case 0:
			return original
		case 1:
			return original + " → " + s.translations[0].code
		case 2:
			return original + " → " + s.translations[0].code + " · " + s.translations[1].code
		default:
			return original + " → " + scriptLanguageMessage("settingsSummaryTranslations", map[string]any{"count": len(s.translations)})
		}
	}
	return ""
}

func (a *lab) settingsSearchResults(category settingsCategory, query string) []settingsResult {
	name := tr(category.label)
	var results []settingsResult
	add := func(label, item string, child int, terms ...string) {
		if matchesSettingsText(query, append([]string{label}, terms...)...) {
			results = append(results, settingsResult{target: settingsTarget{category.id, item, child}, name: label, navigate: true})
		}
	}
	switch category.id {
	case "history":
		add(name, "", 0, tr(category.keywords))
	case "speakers":
		add(name, "", 0, tr(category.keywords))
		entries, uses := a.speakerSettingsState().model()
		original, _ := a.scriptSettingsLanguages()
		for _, entry := range entries {
			if speakerEntryMatches(entry, strings.ToLower(strings.TrimSpace(query))) {
				add(speakerDisplayName(entry, original), "", entry.Key, query)
			}
		}
		for _, use := range uses {
			add(use.Name, speakerUseKey(use.Name), 0)
		}
		add(tr("scriptSpeakerNew"), "script-speaker-top", 0)
		if len(uses) != 0 {
			add(tr("scriptSpeakerFillDeclarations"), "script-speaker-undeclared-notice", 0)
		}
		if len(entries) != 0 {
			key := a.settingsPage.speakers.selected
			if !slices.ContainsFunc(entries, func(entry ktory.ScriptSpeaker) bool { return entry.Key == key }) {
				key = entries[0].Key
			}
			for _, field := range []struct{ label, item string }{
				{"scriptSpeakerID", "script-speaker-identifier"},
				{"scriptSpeakerDisplayName", "script-speaker-display-names"},
				{"scriptSpeakerDefaultPortrait", "script-speaker-portrait"},
				{"scriptSpeakerModifiers", "script-speaker-modifiers"},
				{"scriptSpeakerAppearances", "script-speaker-appearances"},
				{"scriptSpeakerSource", "script-speaker-source"},
				{"scriptSpeakerDelete", "script-speaker-delete"},
			} {
				add(tr(field.label), field.item, key)
			}
		}
	case "languages":
		add(name, "", 0, tr(category.keywords))
		a.refreshScriptLanguagePage()
		s := &a.settingsPage.languages
		for field := scriptOriginalLanguage; field < scriptLanguageFieldCount; field++ {
			choice := scriptLanguageFields[field]
			add(tr(choice.label), "script-language-file-"+choice.name, 0)
		}
		for _, section := range s.model.sections {
			add(section.name, "", a.doc.Editor.SourceLineID(section.line-1))
		}
		for _, summary := range s.translations {
			add(scriptLanguageName(summary.code), "script-translation-"+strings.ToLower(summary.code), 0,
				tr("scriptLanguageTranslate"), tr("scriptLanguageDeleteTranslations"))
		}
		add(tr("scriptLanguageAddTranslation"), "script-add-translation", 0)
	case "shortcuts":
		add(name, "", 0, tr(category.keywords))
		for _, command := range shortcutCommands {
			if shortcutMatches(query, command.Name(), command.Group(), menuCommandKeywords(command.ID), shortcutBindingParts(a.shortcutBindings(command.ID))) {
				add(command.Name(), "binding-"+command.ID, 0, query)
			}
		}
		for i, item := range fixedShortcuts {
			if shortcutMatches(query, item.Name(), item.Group(), "", item.Bindings()) {
				add(item.Name(), fmt.Sprintf("fixed-%d", i), 0, query)
			}
		}
	}
	for _, section := range searchSettings([]settingsCategory{category}, query) {
		for _, row := range section.rows {
			target := settingsTarget{category: category.id, item: row.id}
			result := settingsResult{target: target, name: row.name, row: row, navigate: category.id == "shortcuts" || row.id == "Update"}
			for _, action := range row.buttons {
				result.navigate = result.navigate || action.risk
			}
			results = append(results, result)
		}
	}
	if category.id != "speakers" && category.id != "languages" && category.id != "shortcuts" && category.id != "about" && category.id != "history" {
		add(messages().SettingsRestoreCategory(), "restore-category", 0)
	}
	return results
}

func (a *lab) settingsSelection(c *ui.Context, pal palette, width, offset float32, content settingsContent) {
	s := a.settingsPage
	if s.category != "" || s.selected == "" {
		return
	}
	for _, item := range content.items {
		if item.id != s.selected {
			continue
		}
		if s.selectedHeight == 0 {
			s.selection.Snap(float64(item.y))
		}
		s.selectedHeight = item.height
		if step(&s.selection, float64(item.y), a.frameDelta(), motion.Selection, false, a.reduceMotion(c)) {
			c.AnimationFrame()
		}
		ui.Box(c).Absolute().Top(float32(s.selection.Value)-offset).Left(0).Size(width, s.selectedHeight).
			Radius(6).Background(pal.text.Alpha(.10)).Role(ui.RoleNone).IgnoreInput(true)
		return
	}
}
