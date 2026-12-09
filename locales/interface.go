package locales

import (
	"slices"
	"sync/atomic"

	"github.com/egoist/mygo/i18n"
	"ktorium/internal/locale"
)

var interfaceChoice atomic.Value
var systemLanguageSource atomic.Pointer[func() []string]

// InterfaceChoice returns the preference kept in Ktory's state file.
func InterfaceChoice() string {
	choice, _ := interfaceChoice.Load().(string)
	return choice
}

func SetInterfaceChoice(choice string) { interfaceChoice.Store(choice) }

// SetSystemLanguageSource supplies the platform's preferred languages before
// the toolkit resolves them against its installed catalogs.
func SetSystemLanguageSource(source func() []string) { systemLanguageSource.Store(&source) }

// SupportedInterfaceLanguages lists the languages in the embedded catalog.
func SupportedInterfaceLanguages() []string { return Catalog.Languages() }

// MatchInterfaceLanguage maps system and legacy tags to interface catalog tags.
func MatchInterfaceLanguage(tag string) string {
	tag = locale.Normalize(tag)
	switch locale.Primary(tag) {
	case "zh":
		if locale.IsTraditionalChinese(tag) {
			return "zh-Hant"
		}
		return "zh-Hans"
	case "ja":
		return "ja"
	case "en":
		return "en"
	default:
		return tag
	}
}

func InterfaceLanguage(choice, system string) string {
	return resolveInterfaceLanguage(choice, []string{system})
}

func resolveInterfaceLanguage(choice string, system []string) string {
	supported := SupportedInterfaceLanguages()
	if tag := MatchInterfaceLanguage(choice); slices.Contains(supported, tag) {
		return tag
	}
	for _, preferred := range system {
		if tag := MatchInterfaceLanguage(preferred); slices.Contains(supported, tag) {
			return tag
		}
	}
	return Catalog.Source()
}

func CurrentInterfaceLanguage() string {
	choice := InterfaceChoice()
	if source := systemLanguageSource.Load(); source != nil {
		return resolveInterfaceLanguage(choice, (*source)())
	}
	return InterfaceLanguage(choice, i18n.Locale())
}

func Interface() Messages { return In(CurrentInterfaceLanguage()) }
