package main

import "ktory-lab/locales"

func currentInterfaceLanguage() string { return locales.CurrentInterfaceLanguage() }

func (a *lab) refreshLanguage() {
	previous := currentInterfaceLanguage()
	locales.SetInterfaceChoice(a.files.state.Settings.Language)
	if currentInterfaceLanguage() != previous {
		a.preview.reflow = true
	}
}

func messages() locales.Messages { return locales.Interface() }

// Registries store message keys so their labels are resolved at render time.
func tr(key string) string {
	return locales.Catalog.Format(currentInterfaceLanguage(), key, nil)
}
