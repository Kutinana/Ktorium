package tagdef

import (
	_ "embed"
	"encoding/json"
	"strings"
)

// Core contains the parameter definitions for the Ktory built-in modifiers.
//
//go:embed core.json
var Core []byte

var bareCore = func() map[string]bool {
	var tags []struct {
		Name   string
		Params []struct{ Required bool }
	}
	if err := json.Unmarshal(Core, &tags); err != nil {
		panic(err)
	}
	bare := make(map[string]bool, len(tags))
	for _, tag := range tags {
		optional := true
		for _, param := range tag.Params {
			optional = optional && !param.Required
		}
		bare[strings.ToLower(tag.Name)] = optional
	}
	return bare
}()

func AllowsBareCore(name string) bool { return bareCore[strings.ToLower(name)] }
