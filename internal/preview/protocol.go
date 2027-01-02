package preview

import (
	"encoding/json"
	"maps"
	"slices"
	"sync"

	"ktorium/internal/project"
)

// Request locates the current beat and playback path in an immutable script.
type Request struct {
	ID                   uint64                        `json:"id"`
	DocVersion           uint64                        `json:"docVersion,omitempty"`
	Text                 string                        `json:"text"`
	Mode                 string                        `json:"mode,omitempty"`
	EntryBlock           *string                       `json:"entryBlock"`
	TargetLine           int                           `json:"targetLine"`
	ChoicePath           []int                         `json:"choicePath"`
	Locale               *string                       `json:"locale"`
	SecondaryLocale      *string                       `json:"secondaryLocale"`
	ExtraSteps           int                           `json:"extraSteps"`
	Variables            map[string]bool               `json:"variables,omitempty"`
	UnknownConditionMode *bool                         `json:"unknownConditionMode,omitempty"`
	ProjectFiles         map[string]string             `json:"projectFiles,omitempty"`
	EntryPath            string                        `json:"entryPath,omitempty"`
	ProjectEntry         bool                          `json:"projectEntry,omitempty"`
	Project              bool                          `json:"project,omitempty"`
	ExternalSections     []project.ExternalSection     `json:"externalSections,omitempty"`
	SharedSpeakers       []project.SharedSpeakerSource `json:"sharedSpeakers,omitempty"`
}

const AnalyzeMode = "analyze"
const WebExportMode = "web-export"

type ExportAnalysis struct {
	Files          []string          `json:"files"`
	EntryPath      string            `json:"entryPath"`
	EntryBlock     string            `json:"entryBlock"`
	Titles         map[string]string `json:"titles"`
	Tags           []Event           `json:"tags"`
	Locales        []string          `json:"locales"`
	DefaultLocale  *string           `json:"defaultLocale"`
	UsesMusicClock bool              `json:"usesMusicClock"`
	Sections       []AnalysisSection `json:"sections"`
}

// Reply contains the rendered history, current beat and any script diagnostic.
type Reply struct {
	FilePath             string                  `json:"filePath,omitempty"`
	ProjectDefinitions   []ProjectDefinition     `json:"projectDefinitions,omitempty"`
	ProjectFiles         []ProjectFile           `json:"projectFiles,omitempty"`
	Disconnected         bool                    `json:"-"`
	Stage                *Stage                  `json:"stage"`
	ID                   *uint64                 `json:"id"`
	OK                   bool                    `json:"ok"`
	Items                []Item                  `json:"items"`
	CurrentIndex         int                     `json:"currentIndex"`
	StopLine             *int                    `json:"stopLine"`
	Timing               *Timing                 `json:"timing"`
	Ended                bool                    `json:"ended"`
	StepLimitHit         bool                    `json:"stepLimitHit"`
	Languages            []string                `json:"languages"`
	HasUnlabeledText     bool                    `json:"hasUnlabeledText"`
	Conditions           []string                `json:"conditions"`
	Locale               string                  `json:"locale"`
	SecondaryLocale      *string                 `json:"secondaryLocale"`
	Error                *Error                  `json:"error"`
	Diagnostics          []Error                 `json:"diagnostics,omitempty"`
	Complete             *bool                   `json:"complete,omitempty"`
	Sections             []AnalysisSection       `json:"sections,omitempty"`
	Speakers             []AnalysisSpeaker       `json:"speakers,omitempty"`
	SharedSpeakers       []AnalysisSharedSpeaker `json:"sharedSpeakers,omitempty"`
	LanguageDeclarations []AnalysisLanguage      `json:"languageDeclarations,omitempty"`
	Export               *ExportAnalysis         `json:"export,omitempty"`
}

type ProjectDefinition struct {
	Line       int    `json:"line"`
	Target     string `json:"target"`
	FilePath   string `json:"filePath,omitempty"`
	TargetLine int    `json:"targetLine"`
}

type ProjectFile struct {
	FilePath string            `json:"filePath,omitempty"`
	Sections []AnalysisSection `json:"sections"`
}

type AnalysisSection struct {
	FilePath  string `json:"filePath,omitempty"`
	Name      string `json:"name"`
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
}

type AnalysisSpeaker struct {
	Line  int               `json:"line"`
	ID    string            `json:"id"`
	Names map[string]string `json:"names"`
}

type AnalysisSharedSpeaker struct {
	AnalysisSpeaker
	Path    string   `json:"path"`
	Aliases []string `json:"aliases"`
}

type AnalysisLanguage struct {
	Line  int    `json:"line"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

type Timing struct {
	Kind        string   `json:"kind"`
	MinimumHold float64  `json:"minimumHold"`
	AutoAdvance *float64 `json:"autoAdvance"`
	Reading     float64  `json:"reading"`
}

type Item struct {
	FilePath        string   `json:"filePath,omitempty"`
	PlaybackLine    int      `json:"playbackLine,omitempty"`
	Kind            string   `json:"kind"`
	LineNumber      int      `json:"lineNumber"`
	SpeakerID       *string  `json:"speakerId"`
	SpeakerName     *string  `json:"speakerName"`
	SpeakerLocale   string   `json:"speakerLocale"`
	Text            string   `json:"text"`
	ActualLocale    string   `json:"actualLocale"`
	RequestedLocale string   `json:"requestedLocale"`
	SecondaryText   *string  `json:"secondaryText"`
	SecondaryLocale string   `json:"secondaryTextLocale"`
	Pending         bool     `json:"pending"`
	Loop            bool     `json:"loop,omitempty"`
	LoopLimit       *int     `json:"loopLimit,omitempty"`
	Options         []Option `json:"options"`
}

type Option struct {
	FilePath        string  `json:"filePath,omitempty"`
	PlaybackLine    int     `json:"playbackLine,omitempty"`
	LineNumber      int     `json:"lineNumber"`
	Text            string  `json:"text"`
	ActualLocale    string  `json:"actualLocale"`
	RequestedLocale string  `json:"requestedLocale"`
	SecondaryText   *string `json:"secondaryText"`
	SecondaryLocale string  `json:"secondaryTextLocale"`
	Chosen          bool    `json:"chosen"`
	CanSelect       bool    `json:"canSelect"`
}

type DiagnosticCode string

const (
	MissingSection     DiagnosticCode = "missing_section"
	DuplicateSection   DiagnosticCode = "duplicate_section"
	InvalidSectionName DiagnosticCode = "invalid_section_name"
	SyntaxError        DiagnosticCode = "syntax_error"
	RuntimeError       DiagnosticCode = "runtime_error"
	ExternalSection    DiagnosticCode = "external_section"
	AmbiguousSection   DiagnosticCode = "ambiguous_section"
	AmbiguousSpeaker   DiagnosticCode = "ambiguous_speaker"
	UndeclaredSpeaker  DiagnosticCode = "undeclared_speaker"
	UnreachableSection DiagnosticCode = "unreachable_section"
)

type DiagnosticSeverity uint8

const (
	SeverityError DiagnosticSeverity = iota + 1
	SeverityWarning
	SeverityInformation
	SeverityHint
)

type ErrorParams struct {
	Target      string `json:"target"`
	Action      string `json:"action"`
	Path        string `json:"path,omitempty"`
	Count       int    `json:"count,omitempty"`
	Line        int    `json:"line"`
	RelatedLine int    `json:"relatedLine"`
}

type Error struct {
	Line     int                `json:"line"`
	Column   int                `json:"column"`
	Message  string             `json:"message"`
	Code     DiagnosticCode     `json:"code"`
	Params   ErrorParams        `json:"params"`
	Severity DiagnosticSeverity `json:"severity,omitempty"`
}

func SameOptionalString(a, b *string) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func SameOptionalBool(a, b *bool) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func SameRequest(a, b Request) bool {
	return a.Mode == b.Mode && a.EntryPath == b.EntryPath && a.ProjectEntry == b.ProjectEntry && maps.Equal(a.ProjectFiles, b.ProjectFiles) && a.Project == b.Project && a.TargetLine == b.TargetLine && a.ExtraSteps == b.ExtraSteps &&
		SameOptionalString(a.EntryBlock, b.EntryBlock) && SameOptionalString(a.Locale, b.Locale) &&
		SameOptionalString(a.SecondaryLocale, b.SecondaryLocale) &&
		SameOptionalBool(a.UnknownConditionMode, b.UnknownConditionMode) &&
		maps.Equal(a.Variables, b.Variables) &&
		a.Text == b.Text && slices.Equal(a.ChoicePath, b.ChoicePath) &&
		slices.Equal(a.ExternalSections, b.ExternalSections) && slices.Equal(a.SharedSpeakers, b.SharedSpeakers)
}

func SameItem(a, b Item) bool {
	return a.Kind == b.Kind && a.FilePath == b.FilePath && a.LineNumber == b.LineNumber && a.Text == b.Text && a.Pending == b.Pending &&
		a.Loop == b.Loop && (a.LoopLimit == b.LoopLimit || a.LoopLimit != nil && b.LoopLimit != nil && *a.LoopLimit == *b.LoopLimit) &&
		a.ActualLocale == b.ActualLocale && a.RequestedLocale == b.RequestedLocale &&
		SameOptionalString(a.SpeakerID, b.SpeakerID) && SameOptionalString(a.SpeakerName, b.SpeakerName) && a.SpeakerLocale == b.SpeakerLocale &&
		SameOptionalString(a.SecondaryText, b.SecondaryText) && a.SecondaryLocale == b.SecondaryLocale && slices.EqualFunc(a.Options, b.Options, func(a, b Option) bool {
		return a.FilePath == b.FilePath && a.PlaybackLine == b.PlaybackLine && a.LineNumber == b.LineNumber && a.Text == b.Text && a.Chosen == b.Chosen &&
			a.ActualLocale == b.ActualLocale && a.RequestedLocale == b.RequestedLocale &&
			a.CanSelect == b.CanSelect && SameOptionalString(a.SecondaryText, b.SecondaryText) && a.SecondaryLocale == b.SecondaryLocale
	})
}

// Event records a stage tag and its position in the preview timeline.
type Event struct {
	SpeakerExpression string         `json:"speakerExpression,omitempty"`
	SpeakerPortrait   *Event         `json:"speakerPortrait,omitempty"`
	FilePath          string         `json:"filePath,omitempty"`
	PlaybackLine      int            `json:"playbackLine,omitempty"`
	Beat              int            `json:"beat"`
	Kind              string         `json:"kind"`
	LineNumber        int            `json:"lineNumber"`
	Lane              *string        `json:"lane"`
	Name              string         `json:"name"`
	Positional        []any          `json:"positionalArgs"`
	Named             map[string]any `json:"namedArgs"`
	ItemIndex         *int           `json:"itemIndex"`
	AfterItem         int            `json:"afterItem"`
	Reached           bool           `json:"reached"`
	AtCurrent         bool           `json:"atCurrent"`
}

type Stage struct {
	Events []Event `json:"events"`
}

type wireRequest struct {
	ID                   uint64                        `json:"id"`
	DocVersion           uint64                        `json:"docVersion,omitempty"`
	Text                 *string                       `json:"text,omitempty"`
	Mode                 string                        `json:"mode,omitempty"`
	EntryBlock           *string                       `json:"entryBlock"`
	TargetLine           int                           `json:"targetLine"`
	ChoicePath           []int                         `json:"choicePath"`
	Locale               *string                       `json:"locale"`
	SecondaryLocale      *string                       `json:"secondaryLocale"`
	ExtraSteps           int                           `json:"extraSteps"`
	Variables            map[string]bool               `json:"variables,omitempty"`
	UnknownConditionMode *bool                         `json:"unknownConditionMode,omitempty"`
	ProjectFiles         map[string]string             `json:"projectFiles,omitempty"`
	EntryPath            string                        `json:"entryPath,omitempty"`
	ProjectEntry         bool                          `json:"projectEntry,omitempty"`
	Project              bool                          `json:"project,omitempty"`
	ExternalSections     []project.ExternalSection     `json:"externalSections,omitempty"`
	SharedSpeakers       []project.SharedSpeakerSource `json:"sharedSpeakers,omitempty"`
}

type documentSnapshot struct {
	text             string
	project          bool
	externalSections []project.ExternalSection
	sharedSpeakers   []project.SharedSpeakerSource
	projectFiles     map[string]string
	entryPath        string
	projectEntry     bool
}

// transportDocumentCache tracks the active single-file document snapshot for
// one Core transport instance so unchanged follow-up preview requests omit
// Text and reference the cached document by DocVersion.
type transportDocumentCache struct {
	mu          sync.Mutex
	hasSnapshot bool
	version     uint64
	snapshot    documentSnapshot
}

func (c *transportDocumentCache) marshal(request Request) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if request.DocVersion != 0 {
		return marshalRequest(request)
	}
	if request.Mode != "" || len(request.ProjectFiles) > 0 {
		if len(request.ProjectFiles) > 0 {
			c.hasSnapshot = false
			c.snapshot = documentSnapshot{}
		}
		return marshalRequest(request)
	}

	same := c.hasSnapshot &&
		c.snapshot.text == request.Text &&
		c.snapshot.project == request.Project &&
		c.snapshot.entryPath == request.EntryPath &&
		c.snapshot.projectEntry == request.ProjectEntry &&
		maps.Equal(c.snapshot.projectFiles, request.ProjectFiles) &&
		slices.Equal(c.snapshot.externalSections, request.ExternalSections) &&
		slices.Equal(c.snapshot.sharedSpeakers, request.SharedSpeakers)

	if same {
		wire, err := json.Marshal(wireRequest{
			ID:                   request.ID,
			DocVersion:           c.version,
			EntryBlock:           request.EntryBlock,
			TargetLine:           request.TargetLine,
			ChoicePath:           request.ChoicePath,
			Locale:               request.Locale,
			SecondaryLocale:      request.SecondaryLocale,
			ExtraSteps:           request.ExtraSteps,
			Variables:            request.Variables,
			UnknownConditionMode: request.UnknownConditionMode,
			EntryPath:            request.EntryPath,
			ProjectEntry:         request.ProjectEntry,
		})
		if err != nil {
			return nil, err
		}
		return append(wire, '\n'), nil
	}

	nextVersion := c.version + 1
	text := request.Text
	wire, err := json.Marshal(wireRequest{
		ID:                   request.ID,
		DocVersion:           nextVersion,
		Text:                 &text,
		EntryBlock:           request.EntryBlock,
		TargetLine:           request.TargetLine,
		ChoicePath:           request.ChoicePath,
		Locale:               request.Locale,
		SecondaryLocale:      request.SecondaryLocale,
		ExtraSteps:           request.ExtraSteps,
		Variables:            request.Variables,
		UnknownConditionMode: request.UnknownConditionMode,
		EntryPath:            request.EntryPath,
		ProjectEntry:         request.ProjectEntry,
		Project:              request.Project,
		ExternalSections:     request.ExternalSections,
		SharedSpeakers:       request.SharedSpeakers,
	})
	if err != nil {
		return nil, err
	}
	c.version = nextVersion
	c.hasSnapshot = true
	c.snapshot = documentSnapshot{
		text:             request.Text,
		project:          request.Project,
		externalSections: slices.Clone(request.ExternalSections),
		sharedSpeakers:   slices.Clone(request.SharedSpeakers),
		projectFiles:     maps.Clone(request.ProjectFiles),
		entryPath:        request.EntryPath,
		projectEntry:     request.ProjectEntry,
	}
	return append(wire, '\n'), nil
}

func marshalRequest(request Request) ([]byte, error) {
	wire, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	return append(wire, '\n'), nil
}
