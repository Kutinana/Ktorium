package main

import (
	"sync/atomic"

	"github.com/egoist/mygo/i18n"
	"ktory-lab/locales"
)

// There is one application window and one interface language. The setting is
// kept in Ktory's state file, so choosing it does not create a second setting
// in MyGo's preferences.
var chosenInterfaceLanguage atomic.Value

func interfaceLanguage(choice, system string) string {
	switch choice {
	case "zh-Hans", "en", "ja":
		return choice
	default:
		if system != "" {
			return system
		}
		return "zh-Hans"
	}
}

func currentInterfaceLanguage() string {
	choice, _ := chosenInterfaceLanguage.Load().(string)
	return interfaceLanguage(choice, i18n.Locale())
}

func (a *lab) refreshLanguage() {
	chosenInterfaceLanguage.Store(a.files.state.Settings.Language)
}

func messages() locales.Messages { return locales.In(currentInterfaceLanguage()) }

// Registries store message keys so their labels are resolved at render time.
func tr(key string) string {
	return locales.Catalog.Format(currentInterfaceLanguage(), key, nil)
}
