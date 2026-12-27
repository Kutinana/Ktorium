package main

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/i18n"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
	"ktorium/internal/locale"
)

var commonScriptLanguages = []string{"zh-Hans", "zh-Hant", "en", "ja", "ko"}

var commonLanguages = append(slices.Clone(commonScriptLanguages), "fr", "de", "es")

var languageNameKeys = map[string]string{
	"zh":      "scriptLanguageChinese",
	"zh-Hans": "scriptSpeakerSimplifiedChinese",
	"zh-Hant": "scriptLanguageTraditionalChinese",
	"zh-HK":   "scriptLanguageHongKong",
	"zh-MO":   "scriptLanguageMacao",
	"zh-TW":   "scriptLanguageTaiwan",
	"ja":      "scriptLanguageJapanese",
	"en":      "scriptLanguageEnglish",
	"ko":      "scriptLanguageKorean",
	"fr":      "previewLanguageFrench",
	"de":      "previewLanguageGerman",
	"es":      "previewLanguageSpanish",
	"off":     "scriptLanguageOff",
	"und":     "scriptLanguageNone",
}

func languageDictionary() *display.Dictionary {
	switch currentInterfaceLanguage() {
	case "zh-Hans":
		return display.SimplifiedChinese
	case "zh-Hant":
		return display.TraditionalChinese
	case "ja":
		return display.Japanese
	default:
		return display.English
	}
}

// The display name is never the key used to read or write a script.
func scriptLanguageName(code string) string {
	if code == "" {
		return ""
	}
	code = locale.Normalize(code)
	if key := languageNameKeys[code]; key != "" {
		return tr(key)
	}
	if tag, err := language.Parse(code); err == nil && !strings.HasPrefix(code, "x-") {
		if name := languageDictionary().Tags().Name(tag); name != "" {
			return name
		}
	}
	return tr("scriptLanguageCustom")
}

func interfaceLanguageLabel(code string) string {
	if code == "system" {
		return tr("settingsSystem")
	}
	if name := i18n.Autonym(code); name != "" {
		return name
	}
	return scriptLanguageName(code)
}
