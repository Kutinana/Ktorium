package main

import (
	"strings"
	"sync"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
	"ktorium/internal/locale"
)

type languageChoice struct {
	code, name, keywords string
}

// Build the name index only when an author opens "Other". Include localized
// names, English names and autonyms so a user can search in a familiar script.
var languageChoicesByUI sync.Map

func languageChoices() []languageChoice {
	uiLanguage := currentInterfaceLanguage()
	if cached, ok := languageChoicesByUI.Load(uiLanguage); ok {
		return cached.([]languageChoice)
	}
	dictionary := languageDictionary()
	seen := make(map[string]bool)
	var choices []languageChoice
	add := func(code string) {
		if code == "und" || locale.LegacyChinese(code) || seen[code] {
			return
		}
		seen[code] = true
		tag, err := language.Parse(code)
		if err != nil || tag == language.Chinese {
			return
		}
		name := scriptLanguageName(code)
		if name == tr("scriptLanguageCustom") {
			return
		}
		keywords := []string{name, dictionary.Tags().Name(tag), display.English.Tags().Name(tag), i18n.Autonym(code)}
		choices = append(choices, languageChoice{code, name, strings.ToLower(strings.Join(keywords, "\n"))})
	}
	for _, code := range commonLanguages {
		add(code)
	}
	for _, code := range []string{"zh-TW", "zh-HK", "zh-MO", "zh-CN", "zh-SG"} {
		add(code)
	}
	for _, tag := range display.Values.Tags() {
		add(tag.String())
	}
	for _, code := range i18n.FormatLocales() {
		add(code)
	}
	languageChoicesByUI.Store(uiLanguage, choices)
	return choices
}

// Existing authors can still paste an explicit tag, including legacy separators.
// A generic Chinese tag cannot be written through any of the pickers.
func resolveLanguageSearch(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || locale.LegacyChinese(value) {
		return ""
	}
	for _, choice := range languageChoices() {
		if strings.EqualFold(choice.name, value) {
			return choice.code
		}
	}
	code := locale.Normalize(value)
	if validScriptLanguage(code) {
		if tag, err := language.Parse(code); err == nil && tag != language.Chinese {
			return code
		}
	}
	return ""
}

func languageSearch(c *ui.Context, pal palette, query, preedit *string, width float32, focus, disabled bool, changed func()) (chosen string, submitted bool) {
	box := ui.ComboboxBase(c, query)
	input := box.Input.Label(tr("newProjectSourceLangHint")).Placeholder(tr("newProjectSourceLangHint")).
		AutoComplete(ui.AutoCompleteList).Size(width, 34).PaddingX(10).Radius(6).FontSize(13).
		TextColor(pal.text).CaretColor(pal.text).PlaceholderColor(pal.speaker).Background(pal.paper).
		Border(1, pal.text.Alpha(.30)).Disabled(disabled).OnChange(changed).
		ObserveInput(func(ev ui.InputEvent) { trackSearchPreedit(ev, preedit) })
	if focus {
		input.Focus()
	}
	if input.Focused() {
		input.Border(1.5, pal.text.Alpha(.85))
	}
	box.Popup(func(panel ui.Element) {
		panel.Width(width).Padding(5).Radius(9).MarginTop(4).Background(popupFill(pal)).
			Border(1, pal.text.Alpha(.12)).Shadow(0, 3, 14, 0, ui.Hex("#000000").Alpha(.17))
		filter := strings.ToLower(strings.TrimSpace(*query))
		if locale.LegacyChinese(filter) {
			return
		}
		ui.Scroll(c).MaxHeight(180).Children(func() {
			for _, choice := range languageChoices() {
				if !strings.Contains(choice.keywords, filter) {
					continue
				}
				item := box.Item(choice.code).Label(choice.name).Height(30).Shrink(0).PaddingX(9).AlignItems(ui.Center).Radius(5)
				if item.Highlighted() {
					item.Background(pal.text.Alpha(.10))
				}
				item.Children(func() {
					ui.Text(c, choice.name).FontSize(13).TextColor(pal.text).SingleLine().MinWidth(0)
				})
			}
		})
	})
	if code, ok := box.Chosen(); ok && *preedit == "" {
		*query = scriptLanguageName(code)
		changed()
		return code, false
	}
	return "", input.Submitted() && *preedit == ""
}
