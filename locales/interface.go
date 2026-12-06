package locales

import (
	"sync/atomic"

	"github.com/egoist/mygo/i18n"
)

var interfaceChoice atomic.Value

// InterfaceChoice returns the preference kept in Ktory's state file.
func InterfaceChoice() string {
	choice, _ := interfaceChoice.Load().(string)
	return choice
}

func SetInterfaceChoice(choice string) { interfaceChoice.Store(choice) }

func InterfaceLanguage(choice, system string) string {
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

func CurrentInterfaceLanguage() string { return InterfaceLanguage(InterfaceChoice(), i18n.Locale()) }

func Interface() Messages { return In(CurrentInterfaceLanguage()) }
