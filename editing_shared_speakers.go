package ktory

import (
	"maps"
	"slices"

	"ktorium/internal/locale"
)

// SetSharedSpeakers supplies declarations from other project files. It reports
// whether the projection changed. Shared declarations have no editable source
// ranges in this editor.
func (e *Editor) SetSharedSpeakers(speakers []Speaker) bool {
	if slices.EqualFunc(e.sharedSpeakers, speakers, func(a, b Speaker) bool {
		return a.ID == b.ID && maps.Equal(a.Names, b.Names) && slices.Equal(a.Aliases, b.Aliases)
	}) {
		return false
	}
	e.sharedSpeakers = slices.Clone(speakers)
	e.sharedSpeakerAliases = make(map[string]int)
	for i, speaker := range speakers {
		e.sharedSpeakers[i].Names = maps.Clone(speaker.Names)
		e.sharedSpeakers[i].Aliases = slices.Clone(speaker.Aliases)
		for _, alias := range speaker.Aliases {
			e.sharedSpeakerAliases[alias] = i
		}
		if speaker.ID != "" {
			e.sharedSpeakerAliases[speaker.ID] = i
		}
		for _, name := range speaker.Names {
			e.sharedSpeakerAliases[name] = i
		}
	}
	e.closeCandidates()
	e.project()
	return true
}

// KnownSpeakers returns local and shared speakers for presentation and input.
// Treat the returned declarations as read-only.
func (e *Editor) KnownSpeakers() []Speaker {
	if len(e.sharedSpeakers) == 0 {
		return e.Script.Speakers
	}
	speakers := make([]Speaker, 0, len(e.Script.Speakers)+len(e.sharedSpeakers))
	speakers = append(speakers, e.Script.Speakers...)
	for _, speaker := range e.sharedSpeakers {
		if speaker.ID != "" && !e.localSpeakerAlias(speaker.ID) {
			speakers = append(speakers, speaker)
		}
	}
	return speakers
}

// SpeakerDisplayName resolves a local or shared speaker using the manuscript's
// language, or Chinese when the manuscript has no default language.
func (e *Editor) SpeakerDisplayName(id string) string {
	language := e.Script.Language
	if language == "" {
		language = "zh"
	}
	return e.speakerDisplayName(id, language)
}

func (e *Editor) speakerDisplayName(id, language string) string {
	if index, ok := e.sharedSpeakerAliases[id]; ok {
		shared := e.sharedSpeakers[index]
		if !e.localSpeakerAlias(id) && !e.localSpeakerAlias(shared.ID) {
			if name := shared.Names[locale.Normalize(language)]; name != "" {
				return name
			}
			if name := shared.Names[locale.Normalize(e.Script.Language)]; name != "" {
				return name
			}
		}
	}
	return e.Script.displayName(id, language)
}

func (e *Editor) localSpeakerAlias(alias string) bool {
	if alias == "" {
		return false
	}
	for _, speaker := range e.Script.Speakers {
		if speaker.ID == alias || slices.Contains(speaker.Aliases, alias) {
			return true
		}
		for _, name := range speaker.Names {
			if name == alias {
				return true
			}
		}
	}
	return false
}

func (e *Editor) sharedSpeakerAlias(name string) bool {
	index, ok := e.sharedSpeakerAliases[name]
	return ok && !e.localSpeakerAlias(e.sharedSpeakers[index].ID)
}
