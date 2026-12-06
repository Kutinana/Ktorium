package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/egoist/mygo"
)

const (
	scriptProgID       = "Ktory.Script"
	associationClasses = `Software\Classes\`
	scriptProgIDKey    = associationClasses + scriptProgID
	scriptIconKey      = scriptProgIDKey + `\DefaultIcon`
	scriptCommandKey   = scriptProgIDKey + `\shell\open\command`
	scriptOpenWithKey  = associationClasses + `.ktr\OpenWithProgids`
)

type fileAssociationStatus uint8

const (
	associationUnregistered fileAssociationStatus = iota
	associationRegistered
	associationElsewhere
)

type fileAssociationRegistry interface {
	readString(key, name string) (string, error)
	hasValue(key, name string) bool
	writeString(key, name, value string) error
	notifyChanged()
}

func associationCommand(executable string) string {
	return fmt.Sprintf(`"%s" "%%1"`, executable)
}

func readFileAssociation(registry fileAssociationRegistry, executable string) fileAssociationStatus {
	if !registry.hasValue(scriptOpenWithKey, scriptProgID) {
		return associationUnregistered
	}
	command, err := registry.readString(scriptCommandKey, "")
	if err != nil || command == "" {
		return associationUnregistered
	}
	if strings.EqualFold(command, associationCommand(executable)) {
		return associationRegistered
	}
	return associationElsewhere
}

func writeFileAssociation(registry fileAssociationRegistry, executable, label string) error {
	values := []struct{ key, name, value string }{
		{scriptProgIDKey, "", label},
		{scriptIconKey, "", fmt.Sprintf(`"%s",0`, executable)},
		{scriptCommandKey, "", associationCommand(executable)},
		{scriptOpenWithKey, scriptProgID, ""},
	}
	for _, entry := range values {
		if err := registry.writeString(entry.key, entry.name, entry.value); err != nil {
			return err
		}
	}
	registry.notifyChanged()
	return nil
}

func (a *lab) associationStatus() fileAssociationStatus {
	registry := platformFileAssociationRegistry()
	if a.window == nil || registry == nil {
		return associationUnregistered
	}
	executable, err := os.Executable()
	if err != nil {
		return associationUnregistered
	}
	return readFileAssociation(registry, executable)
}

func (a *lab) registerFileAssociation() {
	registry := platformFileAssociationRegistry()
	if a.window == nil || registry == nil {
		return
	}
	executable, err := os.Executable()
	if err == nil {
		err = writeFileAssociation(registry, executable, messages().FileAssociationName())
	}
	if err != nil {
		a.showFileToast(messages().FileAssociationRegisterError())
	}
	a.ui.Invalidate()
}

func (a *lab) openDefaultApps() {
	if a.window == nil || platformFileAssociationRegistry() == nil {
		return
	}
	if err := mygo.Shell.OpenExternal("ms-settings:defaultapps"); err != nil {
		a.showFileToast(messages().FileAssociationSettingsError())
	}
}
