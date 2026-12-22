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
	return e.SetProjectDefaults(e.projectLanguage, speakers)
}

// SetProjectDefaults projects the shared declarations without changing source,
// undo history or the presence of a local @defaultLang declaration.
func (e *Editor) SetProjectDefaults(language string, speakers []Speaker) bool {
	language = locale.Normalize(language)
	languageChanged := e.projectLanguage != language
	if !languageChanged && slices.EqualFunc(e.sharedSpeakers, speakers, func(a, b Speaker) bool {
		return a.ID == b.ID && a.LineIndex == b.LineIndex && maps.Equal(a.Names, b.Names) && slices.Equal(a.Aliases, b.Aliases) &&
			slices.Equal(a.NameLanguages, b.NameLanguages)
	}) {
		return false
	}
	e.projectLanguage = language
	e.sharedSpeakers = slices.Clone(speakers)
	e.sharedSpeakerAliases = make(map[string]int)
	for i, speaker := range speakers {
		e.sharedSpeakers[i].Names = maps.Clone(speaker.Names)
		e.sharedSpeakers[i].Aliases = slices.Clone(speaker.Aliases)
		e.sharedSpeakers[i].NameLanguages = slices.Clone(speaker.NameLanguages)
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
	if languageChanged && !e.Script.HasDefaultLanguage {
		rawStart := -1
		if block, ok := e.block(e.performanceRaw); ok {
			rawStart = block.Line.Start
		}
		e.parseScript(rawStart)
		e.structure = buildStructure(e.Text, e.Script)
		if e.Mode == TranslationMode {
			e.translationDefaultTo = ""
			_, e.translationDefaultTo = e.TranslationLanguages()
		}
	}
	e.project()
	e.Cursor, e.Anchor = e.normalize(e.Cursor), e.normalize(e.Anchor)
	return true
}

// KnownSpeakers returns local and shared speakers for presentation and input.
// Treat the returned declarations as read-only.
func (e *Editor) KnownSpeakers() []Speaker {
	if len(e.sharedSpeakers) == 0 && !slices.ContainsFunc(e.Script.Speakers, func(s Speaker) bool { return s.ID == "" }) {
		return e.Script.Speakers
	}
	speakers := make([]Speaker, 0, len(e.Script.Speakers)+len(e.sharedSpeakers))
	for _, speaker := range e.Script.Speakers {
		if speaker.ID != "" {
			speakers = append(speakers, speaker)
		}
	}
	for _, speaker := range e.sharedSpeakers {
		if speaker.ID != "" && !e.localSpeakerAlias(speaker.ID) {
			speakers = append(speakers, speaker)
		}
	}
	return speakers
}

// SpeakerDisplayName uses the cursor's source section for suggestions and ghosts.
func (e *Editor) SpeakerDisplayName(id string) string {
	language := e.Script.Language
	if block, ok := e.CursorBlock(); ok {
		language = block.Line.OriginalLocale
	}
	name, _ := e.SpeakerDisplayNameFor(id, language)
	return name
}

// SpeakerDisplayNameFor resolves an alias and reports the name's own locale.
func (e *Editor) SpeakerDisplayNameFor(id, language string) (name, actual string) {
	if index, ok := e.sharedSpeakerAliases[id]; ok {
		shared := e.sharedSpeakers[index]
		if !e.localSpeakerAlias(id) && !e.localSpeakerAlias(shared.ID) {
			return shared.DisplayName(language, e.Script.Language)
		}
	}
	return e.Script.displayName(id, language)
}

func (e *Editor) localSpeakerAlias(alias string) bool {
	_, exists := e.Script.speakerAliases[alias]
	return exists
}

func (e *Editor) sharedSpeakerAlias(name string) bool {
	index, ok := e.sharedSpeakerAliases[name]
	return ok && !e.localSpeakerAlias(e.sharedSpeakers[index].ID)
}
