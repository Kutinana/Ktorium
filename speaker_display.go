package ktory

import (
	"slices"

	"ktorium/internal/locale"
)

// WritableID returns the prefix the manuscript can insert. A declaration
// without an identifier may still have a name usable before a colon.
func (s Speaker) WritableID() string {
	if s.ID != "" {
		return s.ID
	}
	for _, alias := range s.Aliases {
		probe := alias + ":"
		if line := classifyLine(probe, 0, len(probe), len(probe)); line.Kind == Dialogue && line.Speaker == alias {
			return alias
		}
	}
	return ""
}

func (script *Script) addSpeaker(s Speaker) {
	if script.speakerAliases == nil {
		script.speakerAliases = make(map[string]int)
	}
	// Keep the parser's raw mapping available for source analysis, but do
	// not present an ID-only placeholder as a translated name.
	if len(s.NameLanguages) == 0 {
		delete(s.Names, "und")
	}
	index, existing := script.speakerAliases[s.ID]
	if existing && script.Speakers[index].ID == s.ID {
		// Preserve first appearance order while an author edits duplicate
		// declarations. Core reports any invalid collisions separately.
		previous := &script.Speakers[index]
		for _, tag := range s.NameLanguages {
			previous.Names[tag] = s.Names[tag]
			previous.NameLanguages = addLanguage(previous.NameLanguages, tag)
		}
		for _, alias := range s.Aliases {
			if !slices.Contains(previous.Aliases, alias) {
				previous.Aliases = append(previous.Aliases, alias)
			}
		}
	} else {
		index = len(script.Speakers)
		s.ID = s.WritableID()
		script.Speakers = append(script.Speakers, s)
	}
	for _, alias := range s.Aliases {
		script.speakerAliases[alias] = index
	}
}

// DisplayName returns the chosen name and its actual language. An identifier
// has no language. Choosing a name never assigns a language to the dialogue.
func (s Speaker) DisplayName(language, baseline string) (name, actual string) {
	// A supplied shared speaker can have a single name and no order metadata.
	if len(s.NameLanguages) == 0 && len(s.Names) == 1 {
		for tag, value := range s.Names {
			if value == "" || IsSpeakerFallbackName(s.ID, tag, value) {
				return s.ID, ""
			}
			return value, tag
		}
	}
	if language == "" {
		language = baseline
	}
	if name := s.Names[language]; name != "" {
		return name, language
	}
	for _, tag := range locale.Candidates(language) {
		if name := s.Names[tag]; name != "" {
			return name, tag
		}
	}
	if baseline != "" && baseline != language {
		tag := locale.Normalize(baseline)
		if name := s.Names[tag]; name != "" {
			return name, tag
		}
	}
	for _, tag := range s.NameLanguages {
		if name := s.Names[tag]; name != "" {
			return name, tag
		}
	}
	return s.ID, ""
}

// DisplayName uses the same resolution for declarations in the settings view.
func (s ScriptSpeaker) DisplayName(language, baseline string) (name, actual string) {
	speaker := Speaker{ID: s.ID, Names: s.Names, NameLanguages: s.NameLanguages}
	return speaker.DisplayName(language, baseline)
}
