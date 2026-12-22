package main

import (
	"slices"

	"github.com/egoist/mygo/i18n"
	"ktorium/internal/locale"
)

var commonScriptLanguages = []string{"zh", "en", "ja", "ko", "zh-Hans", "zh-Hant"}

var commonLanguages = append(slices.Clone(commonScriptLanguages), "fr", "de", "es", "zh-TW", "zh-HK", "zh-MO")

var languageNameKeys = map[string]string{
	"zh":  "scriptLanguageChinese",
	"ja":  "scriptLanguageJapanese",
	"en":  "scriptLanguageEnglish",
	"ko":  "scriptLanguageKorean",
	"fr":  "previewLanguageFrench",
	"de":  "previewLanguageGerman",
	"es":  "previewLanguageSpanish",
	"off": "scriptLanguageOff",
}

func scriptLanguageName(code string) string {
	code = locale.Normalize(code)
	if locale.IsTraditionalChinese(code) {
		return tr("scriptLanguageTraditionalChinese")
	}
	switch code {
	case "zh-Hans", "zh-CN", "zh-SG":
		return tr("scriptSpeakerSimplifiedChinese")
	}
	if key := languageNameKeys[locale.Primary(code)]; key != "" {
		return tr(key)
	}
	return code
}

func previewLanguageLabel(code string) string {
	code = locale.Normalize(code)
	if code == "zh-Hans" || code == "zh-Hant" || code == locale.Primary(code) {
		return scriptLanguageName(code)
	}
	return scriptLanguageLabel(code)
}

func speakerLanguageLabel(code string) string {
	code = locale.Normalize(code)
	name := scriptLanguageName(code)
	switch code {
	case "und":
		name = tr("scriptLanguageNone")
	case "zh":
		name = tr("scriptSpeakerSimplifiedChinese")
	}
	if name == code {
		return code
	}
	return code + " · " + name
}

func interfaceLanguageLabel(code string) string {
	if code == "system" {
		return tr("settingsSystem")
	}
	if name := i18n.Autonym(code); name != "" {
		return name
	}
	return code
}
