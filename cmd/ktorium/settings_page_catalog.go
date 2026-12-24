package main

import (
	"strings"

	"github.com/egoist/mygo"
	ktory "ktorium"
	"ktorium/locales"
)

type settingsCommand struct {
	id, group, name, matchName, keywords string
	action                               func()
}

type settingsCategory struct {
	id, label, keywords string
	sections            []settingsSection
}

type settingsSection struct {
	heading string
	rows    []settingRow
}

type settingRow struct {
	id, name, keywords string
	detail             string
	disabled           bool
	dropdown, stepped  bool
	options            []settingChoice
	choiceLabel        func(string) string
	toggle             func()
	on                 bool
	slider             *settingRange
	buttons            []settingAction
	footer             settingAction
}

func (row settingRow) optionLabel(name string) string {
	if row.choiceLabel != nil {
		return row.choiceLabel(name)
	}
	return tr(name)
}

type settingChoice struct {
	name   string
	active bool
	choose func()
}

type settingRange struct {
	minimum, maximum, increment, keyStep, value int
	change                                      func(int)
}

type settingAction struct {
	name string
	run  func()
	risk bool
}

type settingOption struct{ value, name string }

const scriptSettingsCategoryCount = 8

func (a *lab) settingsCatalog() []settingsCategory {
	s := &a.files.state.Settings
	choice := func(id string, value *string, options ...settingOption) settingRow {
		row := settingRow{id: id}
		for _, option := range options {
			row.options = append(row.options, settingChoice{option.name, *value == option.value, func() {
				if *value != option.value {
					*value = option.value
					a.programSettingsChanged()
				}
			}})
		}
		return row
	}
	dropdownChoice := func(id string, value *string, options ...settingOption) settingRow {
		row := choice(id, value, options...)
		row.dropdown = true
		return row
	}
	steppedChoice := func(id string, value *string, options ...settingOption) settingRow {
		row := choice(id, value, options...)
		row.stepped = true
		return row
	}
	toggle := func(id string, value *bool) settingRow {
		return settingRow{id: id, on: *value, toggle: func() {
			*value = !*value
			a.programSettingsChanged()
		}}
	}
	volume := func(id string, value *int) settingRow {
		return settingRow{id: id, slider: &settingRange{0, 100, 1, 5, *value, func(percent int) {
			if *value != percent {
				*value = percent
				a.programSettingsChanged()
			}
		}}}
	}
	startup := []settingRow{
		dropdownChoice("Startup", &s.Startup, settingOption{"last", "settingsLastScript"}, settingOption{"blank", "settingsBlankScript"}),
		toggle("AutoCheckUpdates", &s.AutoCheckUpdates),
	}
	theme := settingRow{id: "Theme"}
	for _, option := range []struct {
		value mygo.ThemeSource
		name  string
	}{{mygo.ThemeSystem, "settingsSystem"}, {mygo.ThemeLight, "settingsLight"}, {mygo.ThemeDark, "settingsDark"}} {
		theme.options = append(theme.options, settingChoice{option.name, a.appearance == option.value, func() {
			if a.appearance != option.value || a.files.themeOverride {
				a.setAppearance(option.value)
			}
		}})
	}
	languageOptions := []settingOption{{"system", "system"}}
	for _, tag := range locales.SupportedInterfaceLanguages() {
		languageOptions = append(languageOptions, settingOption{tag, tag})
	}
	language := dropdownChoice("Language", &s.Language, languageOptions...)
	language.choiceLabel = interfaceLanguageLabel
	standard := settingOption{"standard", "settingsStandard"}
	phonetic := toggle("PhoneticSpeakers", &s.PhoneticSpeakers)
	phonetic.disabled = !s.SpeakerSuggestions
	backup := toggle("Backup", &s.Backup)
	backup.footer = settingAction{name: messages().SettingsOpenBackups(), run: a.openBackups}
	aspectRatio := settingRow{id: "StageAspectRatio"}
	for i, aspect := range stageAspects {
		aspectRatio.options = append(aspectRatio.options, settingChoice{aspect.label, a.stageConfig.aspect == i, func() {
			a.setStageAspect(i)
		}})
	}
	categories := []settingsCategory{
		{id: "speakers", label: "settingsScriptSpeakers", keywords: "commandScriptSpeakersKeywords"},
		{id: "languages", label: "settingsScriptLanguages", keywords: "commandScriptLanguagesKeywords"},
		{id: "problems", label: "problemTitle", keywords: "commandScriptProblemsKeywords"},
		{id: "assets", label: "commandScriptAssets", keywords: "commandScriptAssetsKeywords"},
		{id: "projectFonts", label: "settingsProjectFonts", keywords: "settingsProjectFontsKeywords", sections: []settingsSection{{rows: a.projectFontRows()}}},
		{id: "statistics", label: "commandScriptStatistics", keywords: "commandScriptStatisticsKeywords"},
		{id: "tags", label: "commandScriptTags", keywords: "commandScriptTagsKeywords"},
		{id: "history", label: "commandFileHistory", keywords: "commandFileHistoryKeywords"},
		{id: "general", label: "settingsGeneral", keywords: "settingsGeneralKeywords", sections: []settingsSection{
			{heading: "settingsLanguageSection", rows: []settingRow{
				language,
			}},
			{heading: "settingsStartupSection", rows: startup},
			{heading: "settingsAdvancedSection", rows: []settingRow{
				{id: "Folder", buttons: []settingAction{{name: messages().SettingsOpenFolder(), run: a.openSettingsFolder}}},
				{id: "Reset", buttons: []settingAction{{name: messages().SettingsResetAll(), run: a.confirmResetProgramSettings, risk: true}}},
			}},
		}},
		{id: "appearance", label: "settingsAppearance", keywords: "settingsAppearanceKeywords", sections: []settingsSection{
			{heading: "settingsThemeSection", rows: []settingRow{theme}},
			{heading: "settingsPaperSection", rows: []settingRow{
				choice("PaperFont", &s.PaperFont, settingOption{"serif", "settingsSerif"}, settingOption{"sans", "settingsSans"}),
				a.paperFontRow(),
				{id: "Zoom", slider: &settingRange{80, 150, 10, 10, a.zoomPercent, a.setZoom}},
				choice("LineSpacing", &s.LineSpacing, settingOption{"compact", "settingsCompact"}, standard, settingOption{"loose", "settingsLoose"}),
				choice("PaperWidth", &s.PaperWidth, settingOption{"narrow", "settingsNarrow"}, standard, settingOption{"wide", "settingsWide"}),
				{id: "Typewriter", on: a.typewriter, toggle: a.toggleTypewriter},
				{id: "Focus", on: a.focus, toggle: a.toggleFocus},
			}},
			{heading: "settingsWindowSection", rows: []settingRow{
				toggle("HideChrome", &a.hideChrome),
				toggle("ShowAllProjectFiles", &s.ShowAllProjectFiles),
				choice("ReduceMotion", &s.ReduceMotion, settingOption{"system", "settingsSystem"}, settingOption{"on", "settingsOn"}, settingOption{"off", "settingsOff"}),
			}},
		}},
		{id: "editing", label: "settingsEditing", keywords: "settingsEditingKeywords", sections: []settingsSection{
			{heading: "settingsTypingSection", rows: []settingRow{
				toggle("AutoPair", &s.AutoPair),
				toggle("SpeakerSuggestions", &s.SpeakerSuggestions),
				phonetic,
				toggle("SpeakerEnglishInput", &s.SpeakerEnglishInput),
			}},
		}},
		{id: "stage", label: "settingsStage", keywords: "settingsStageKeywords", sections: []settingsSection{
			{heading: "settingsPlaySection", rows: []settingRow{
				steppedChoice("StageSpeed", &s.StageSpeed,
					settingOption{"15", "settingsStageSpeed15"},
					settingOption{"slow", "settingsStageSpeed30"},
					settingOption{"standard", "settingsStageSpeed45"},
					settingOption{"60", "settingsStageSpeed60"},
					settingOption{"fast", "settingsStageSpeed75"},
					settingOption{"100", "settingsStageSpeed100"},
					settingOption{"instant", "settingsInstant"},
				),
				steppedChoice("AutoPlayHold", &s.AutoPlayHold,
					settingOption{"500", "settingsAutoPlayHold500"},
					settingOption{"1000", "settingsAutoPlayHold1000"},
					settingOption{"short", "settingsAutoPlayHold1500"},
					settingOption{"standard", "settingsAutoPlayHold2000"},
					settingOption{"long", "settingsAutoPlayHold3000"},
					settingOption{"4000", "settingsAutoPlayHold4000"},
				),
			}},
			{heading: "settingsVolumeSection", rows: []settingRow{
				volume("MusicVolume", &s.MusicVolume),
				volume("EffectsVolume", &s.EffectsVolume),
			}},
			{heading: "settingsPreviewSection", rows: []settingRow{
				aspectRatio,
				toggle("FollowPreview", &s.FollowPreview),
				toggle("ShowStageCues", &s.ShowStageCues),
				toggle("MarkUntranslated", &s.MarkUntranslated),
			}},
		}},
		{id: "files", label: "settingsFiles", keywords: "settingsFilesKeywords", sections: []settingsSection{
			{heading: "settingsSaveSection", rows: []settingRow{
				dropdownChoice("AutoSave", &s.AutoSave, settingOption{"off", "settingsOff"}, settingOption{"idle", "settingsAutosaveIdle"}, settingOption{"blur", "settingsAutosaveBlur"}),
				backup,
			}},
		}},
		{id: "shortcuts", label: "settingsShortcuts", keywords: "settingsShortcutsKeywords", sections: []settingsSection{
			{rows: []settingRow{
				{id: "RestoreShortcuts", buttons: []settingAction{{name: messages().SettingsRestoreShortcuts(), run: a.confirmRestoreShortcuts}}},
			}},
		}},
		{id: "about", label: "settingsAbout", keywords: "settingsAboutKeywords", sections: []settingsSection{
			{rows: []settingRow{
				{id: "Update"},
				{id: "Docs", buttons: []settingAction{{name: messages().SettingsDocs(), run: func() { a.ui.OpenURL(helpDocsURL(currentInterfaceLanguage())) }}}},
				{id: "SyntaxReference", buttons: []settingAction{{name: messages().SettingsSyntaxReference(), run: func() { a.ui.OpenURL(helpSyntaxReferenceURL(currentInterfaceLanguage())) }}}},
				{id: "ReportIssue", buttons: []settingAction{{name: messages().SettingsReportIssue(), run: func() { a.ui.OpenURL(reportIssueURL) }}}},
			}},
		}},
	}
	for i := range categories {
		for j := range categories[i].sections {
			for k := range categories[i].sections[j].rows {
				row := &categories[i].sections[j].rows[k]
				row.name = tr("settings" + row.id)
				row.keywords = tr("settings" + row.id + "Keywords")
			}
		}
	}
	return categories
}

func (a *lab) settingsCommands() []settingsCommand {
	var commands []settingsCommand
	for _, category := range a.settingsCatalog()[scriptSettingsCategoryCount:] {
		group := tr(category.label)
		commands = append(commands, settingsCommand{
			id: "settings.category." + category.id, group: messages().SettingsTitle(),
			name: messages().SettingsCommand(group), matchName: group, keywords: tr(category.keywords),
			action: func() { a.openSettingsPage(category.id, "") },
		})
		for _, section := range category.sections {
			for _, row := range section.rows {
				commands = append(commands, settingsCommand{
					id: "settings.item." + row.id, group: group,
					name: row.name, matchName: row.name,
					keywords: row.keywords,
					action:   func() { a.openSettingsPage(category.id, row.id) },
				})
			}
		}
	}
	return commands
}

func matchesSettingsText(query string, values ...string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return true
	}
	for _, value := range values {
		if strings.Contains(strings.ToLower(value), query) || ktory.PhoneticPrefix(value, query) {
			return true
		}
	}
	return false
}

func searchSettings(catalog []settingsCategory, query string) []settingsSection {
	var sections []settingsSection
	for _, category := range catalog {
		group := settingsSection{heading: category.label}
		for _, section := range category.sections {
			for _, row := range section.rows {
				terms := []string{row.name, tr(category.label), row.keywords, row.footer.name}
				for _, button := range row.buttons {
					terms = append(terms, button.name)
				}
				if matchesSettingsText(query, terms...) {
					group.rows = append(group.rows, row)
				}
			}
		}
		if len(group.rows) != 0 {
			sections = append(sections, group)
		}
	}
	return sections
}

func (a *lab) resetSettingsCategory(id string) {
	s, d := &a.files.state.Settings, defaultFileState()
	switch id {
	case "general":
		s.Startup, s.AutoCheckUpdates = d.Settings.Startup, d.Settings.AutoCheckUpdates
		s.Language = d.Settings.Language
	case "appearance":
		s.PaperFont, s.LineSpacing, s.PaperWidth = d.Settings.PaperFont, d.Settings.LineSpacing, d.Settings.PaperWidth
		s.PaperFontFile = d.Settings.PaperFontFile
		s.ReduceMotion = d.Settings.ReduceMotion
		s.ShowAllProjectFiles = d.Settings.ShowAllProjectFiles
		a.hideChrome, a.zoomPercent = d.HideChrome, d.Zoom
		a.applyAppearance(d.Appearance)
		if a.typewriter != d.Typewriter {
			a.toggleTypewriter()
		}
		a.focus = d.Focus
	case "editing":
		s.AutoPair, s.SpeakerSuggestions = d.Settings.AutoPair, d.Settings.SpeakerSuggestions
		s.PhoneticSpeakers, s.SpeakerEnglishInput = d.Settings.PhoneticSpeakers, d.Settings.SpeakerEnglishInput
	case "stage":
		s.StageSpeed, s.AutoPlayHold, s.MarkUntranslated = d.Settings.StageSpeed, d.Settings.AutoPlayHold, d.Settings.MarkUntranslated
		s.MusicVolume, s.EffectsVolume = d.Settings.MusicVolume, d.Settings.EffectsVolume
		a.setStageAspect(0)
	case "files":
		s.AutoSave, s.Backup = d.Settings.AutoSave, d.Settings.Backup
	}
	a.programSettingsChanged()
}

func (a *lab) confirmResetProgramSettings() {
	a.files.confirm = &fileConfirmation{
		Title: messages().SettingsConfirmResetAll(), Detail: messages().SettingsConfirmResetAllDetail(),
		Primary: messages().SettingsRestoreDefault(), run: a.resetProgramSettings,
	}
	a.ui.Invalidate()
}

func (a *lab) confirmRestoreShortcuts() {
	a.files.confirm = &fileConfirmation{
		Title: messages().SettingsConfirmRestoreShortcuts(), Primary: messages().SettingsRestoreDefault(),
		run: a.restoreAllShortcuts,
	}
	a.ui.Invalidate()
}
