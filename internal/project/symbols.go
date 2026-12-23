package project

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	ktory "ktorium"
)

type Location struct {
	Path string
	Line int // Zero-based physical source line.
}

type Resolution uint8

const (
	Missing Resolution = iota
	Resolved
	Ambiguous
)

type namedSection struct {
	name string
	line int
}

type speakerSource struct {
	line   int
	source string
}

type ExternalSection struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Line int    `json:"line"`
}

type SharedSpeakerSource struct {
	Source string `json:"source"`
	Path   string `json:"path"`
	Line   int    `json:"line"`
}

type SpeakerDeclaration struct {
	Location
	Speaker ktory.Speaker
	// reference is a writable speaker prefix for suggestions when the
	// declaration has no explicit ID.
	reference string
}

// FileSymbols carries a manuscript's immutable source snapshot and symbols.
type FileSymbols struct {
	Source                                              string
	DefaultLanguage, PrimaryLanguage, SecondaryLanguage string

	path           string
	sections       []namedSection
	speakers       []SpeakerDeclaration
	speakerSources []speakerSource
}

// Equal reports whether replacing this file's index would change resolution.
func (f FileSymbols) Equal(other FileSymbols) bool {
	return f.path == other.path && f.DefaultLanguage == other.DefaultLanguage &&
		f.PrimaryLanguage == other.PrimaryLanguage && f.SecondaryLanguage == other.SecondaryLanguage &&
		slices.Equal(f.sections, other.sections) && slices.Equal(f.speakerSources, other.speakerSources) &&
		slices.EqualFunc(f.speakers, other.speakers, func(a, b SpeakerDeclaration) bool {
			return a.Location == b.Location && a.Speaker.ID == b.Speaker.ID &&
				slices.Equal(a.Speaker.NameLanguages, b.Speaker.NameLanguages) &&
				slices.Equal(a.Speaker.Aliases, b.Speaker.Aliases) && maps.Equal(a.Speaker.Names, b.Speaker.Names)
		})
}

// CollectSymbols uses the caller's parsed, possibly unsaved editor text.
func CollectSymbols(path string, e *ktory.Editor) FileSymbols {
	text := e.SourceText()
	return collectSymbols(path, text, e.Script, ktory.ParseSpeakerDeclarations(text, e.Script))
}

func collectSymbols(path, text string, parsed ktory.Script, speakers []ktory.ScriptSpeaker) FileSymbols {
	file := FileSymbols{Source: text, path: path}
	if parsed.HasDefaultLanguage {
		file.DefaultLanguage = parsed.Language
	}
	file.PrimaryLanguage, file.SecondaryLanguage = parsed.PrimaryLanguage, parsed.SecondaryLanguage
	for i, line := range parsed.Lines {
		if line.Kind == ktory.Section {
			file.sections = append(file.sections, namedSection{strings.Clone(line.Section), i})
		}
	}
	for _, entry := range speakers {
		// A declaration can appear in an indented section. Treat its head as
		// the root of this fragment and retain indentation within the block.
		start, end := parsed.Lines[entry.Line].ContentStart, parsed.Lines[entry.LastLine].End
		file.speakerSources = append(file.speakerSources, speakerSource{entry.Line, strings.Clone(text[start:end])})
		if entry.Problem != nil {
			continue
		}
		aliases := make([]string, len(entry.Aliases))
		for i, alias := range entry.Aliases {
			aliases[i] = strings.Clone(alias)
		}
		names := make(map[string]string, len(entry.Names))
		for language, value := range entry.Names {
			names[strings.Clone(language)] = strings.Clone(value)
		}
		speaker := ktory.Speaker{ID: strings.Clone(entry.ID), Names: names, Aliases: aliases,
			NameLanguages: slices.Clone(entry.NameLanguages), LineIndex: entry.Line}
		file.speakers = append(file.speakers, SpeakerDeclaration{
			Location: Location{path, entry.Line}, Speaker: speaker, reference: speaker.WritableID(),
		})
	}
	return file
}

// SectionKey uses Core's ordinal case matching where dotless i and long s
// are distinct from I and S.
func SectionKey(name string) string {
	return strings.Map(func(r rune) rune {
		if r == '\u0131' || r == '\u017f' {
			return r
		}
		return unicode.ToUpper(r)
	}, name)
}

// Symbols combines per-file indexes. Callers can retain the sibling file
// indexes and replace only the snapshots of edited documents.
type Symbols struct {
	files    []FileSymbols
	sections map[string][]Location
	speakers []SpeakerDeclaration
	aliases  map[string][]int
}

// NewSymbols uses the last index for a repeated path, allowing an unsaved
// manuscript to overlay an index previously read from disk.
func NewSymbols(files []FileSymbols) *Symbols {
	latest := make(map[string]FileSymbols, len(files))
	for _, file := range files {
		latest[file.path] = file
	}
	s := &Symbols{sections: make(map[string][]Location), aliases: make(map[string][]int)}
	for _, path := range slices.Sorted(maps.Keys(latest)) {
		file := latest[path]
		s.files = append(s.files, file)
		for _, section := range file.sections {
			if name := SectionKey(section.name); name != "ROOT" && ktory.ValidSectionName(section.name) {
				s.sections[name] = append(s.sections[name], Location{path, section.line})
			}
		}
		for _, speaker := range file.speakers {
			for _, alias := range speaker.Speaker.Aliases {
				s.aliases[alias] = append(s.aliases[alias], len(s.speakers))
			}
			s.speakers = append(s.speakers, speaker)
		}
	}
	return s
}

// ResolveSection resolves a local destination first and otherwise requires
// exactly one matching declaration among the project files.
func (s *Symbols) ResolveSection(fromPath, name string) (Location, Resolution) {
	if s == nil {
		return Location{}, Missing
	}
	locations := s.sections[SectionKey(name)]
	var local Location
	localCount := 0
	for _, loc := range locations {
		if loc.Path == fromPath {
			local, localCount = loc, localCount+1
		}
	}
	switch {
	case localCount == 1:
		return local, Resolved
	case localCount > 1 || len(locations) > 1:
		return Location{}, Ambiguous
	case len(locations) == 1:
		return locations[0], Resolved
	default:
		return Location{}, Missing
	}
}

// ResolveSpeaker applies local-first, case-sensitive alias resolution. An
// external declaration is shared only if all its aliases can be imported.
func (s *Symbols) ResolveSpeaker(fromPath, alias string) (SpeakerDeclaration, Resolution) {
	if s == nil {
		return SpeakerDeclaration{}, Missing
	}
	matches := s.aliases[alias]
	for _, i := range matches {
		if item := s.speakers[i]; item.Path == fromPath {
			return cloneDeclaration(item), Resolved
		}
	}
	if len(matches) == 0 {
		return SpeakerDeclaration{}, Missing
	}
	if len(matches) > 1 || !s.canShare(s.speakers[matches[0]]) {
		return SpeakerDeclaration{}, Ambiguous
	}
	return cloneDeclaration(s.speakers[matches[0]]), Resolved
}

func (s *Symbols) canShare(speaker SpeakerDeclaration) bool {
	for _, alias := range speaker.Speaker.Aliases {
		if len(s.aliases[alias]) > 1 {
			return false
		}
	}
	return true
}

func cloneDeclaration(item SpeakerDeclaration) SpeakerDeclaration {
	item.Speaker.Names = maps.Clone(item.Speaker.Names)
	item.Speaker.Aliases = slices.Clone(item.Speaker.Aliases)
	item.Speaker.NameLanguages = slices.Clone(item.Speaker.NameLanguages)
	return item
}

// SharedSpeakerDeclarations returns the original declarations visible from
// the active file in project path and source order.
func (s *Symbols) SharedSpeakerDeclarations(fromPath string) []SpeakerDeclaration {
	if s == nil {
		return nil
	}
	var declarations []SpeakerDeclaration
	for _, item := range s.speakers {
		if item.Path != fromPath && s.canShare(item) {
			declarations = append(declarations, cloneDeclaration(item))
		}
	}
	return declarations
}

// SharedSpeakers returns editor-facing speaker data. Alias-only declarations
// use a writable prefix as the suggestion ID, if one is available.
func (s *Symbols) SharedSpeakers(fromPath string) []ktory.Speaker {
	declarations := s.SharedSpeakerDeclarations(fromPath)
	var speakers []ktory.Speaker
	for _, item := range declarations {
		speaker := item.Speaker
		speaker.ID = item.reference
		speakers = append(speakers, speaker)
	}
	return speakers
}

// CoreContext supplies candidates in project path and source order. Core
// validates names, resolves aliases, and reports collisions. The active
// file is represented by its editor buffer instead of this index.
func (s *Symbols) CoreContext(root, fromPath string) ([]ExternalSection, []SharedSpeakerSource) {
	if s == nil {
		return nil, nil
	}
	var sections []ExternalSection
	var speakers []SharedSpeakerSource
	for _, file := range s.files {
		if file.path == "" || file.path == fromPath {
			continue
		}
		path, err := filepath.Rel(root, file.path)
		if err != nil || !filepath.IsLocal(path) {
			continue
		}
		path = filepath.ToSlash(path)
		for _, item := range file.sections {
			sections = append(sections, ExternalSection{Name: item.name, Path: path, Line: item.line + 1})
		}
		for _, item := range file.speakerSources {
			speakers = append(speakers, SharedSpeakerSource{Source: item.source, Path: path, Line: item.line + 1})
		}
	}
	return sections, speakers
}
