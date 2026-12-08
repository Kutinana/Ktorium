package preview

import (
	"encoding/json"
	"slices"
)

// Request locates the current beat and playback path in an immutable script.
type Request struct {
	ID              uint64  `json:"id"`
	Text            string  `json:"text"`
	EntryBlock      *string `json:"entryBlock"`
	TargetLine      int     `json:"targetLine"`
	ChoicePath      []int   `json:"choicePath"`
	Locale          *string `json:"locale"`
	SecondaryLocale *string `json:"secondaryLocale"`
	ExtraSteps      int     `json:"extraSteps"`
}

// Reply contains the rendered history, current beat and any script diagnostic.
type Reply struct {
	Disconnected    bool     `json:"-"`
	Stage           *Stage   `json:"stage"`
	ID              *uint64  `json:"id"`
	OK              bool     `json:"ok"`
	Items           []Item   `json:"items"`
	CurrentIndex    int      `json:"currentIndex"`
	StopLine        *int     `json:"stopLine"`
	Timing          *Timing  `json:"timing"`
	Ended           bool     `json:"ended"`
	StepLimitHit    bool     `json:"stepLimitHit"`
	Languages       []string `json:"languages"`
	Locale          string   `json:"locale"`
	SecondaryLocale *string  `json:"secondaryLocale"`
	Error           *Error   `json:"error"`
}

type Timing struct {
	Kind        string   `json:"kind"`
	MinimumHold float64  `json:"minimumHold"`
	AutoAdvance *float64 `json:"autoAdvance"`
	Reading     float64  `json:"reading"`
}

type Item struct {
	Kind            string   `json:"kind"`
	LineNumber      int      `json:"lineNumber"`
	SpeakerID       *string  `json:"speakerId"`
	SpeakerName     *string  `json:"speakerName"`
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
	LineNumber      int     `json:"lineNumber"`
	Text            string  `json:"text"`
	ActualLocale    string  `json:"actualLocale"`
	RequestedLocale string  `json:"requestedLocale"`
	SecondaryText   *string `json:"secondaryText"`
	SecondaryLocale string  `json:"secondaryTextLocale"`
	Chosen          bool    `json:"chosen"`
	CanSelect       bool    `json:"canSelect"`
}

type Error struct {
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Message string `json:"message"`
}

func SameOptionalString(a, b *string) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func SameRequest(a, b Request) bool {
	return a.TargetLine == b.TargetLine && a.ExtraSteps == b.ExtraSteps &&
		SameOptionalString(a.EntryBlock, b.EntryBlock) && SameOptionalString(a.Locale, b.Locale) &&
		SameOptionalString(a.SecondaryLocale, b.SecondaryLocale) &&
		a.Text == b.Text && slices.Equal(a.ChoicePath, b.ChoicePath)
}

func SameItem(a, b Item) bool {
	return a.Kind == b.Kind && a.LineNumber == b.LineNumber && a.Text == b.Text && a.Pending == b.Pending &&
		a.Loop == b.Loop && (a.LoopLimit == b.LoopLimit || a.LoopLimit != nil && b.LoopLimit != nil && *a.LoopLimit == *b.LoopLimit) &&
		a.ActualLocale == b.ActualLocale && a.RequestedLocale == b.RequestedLocale &&
		SameOptionalString(a.SpeakerID, b.SpeakerID) && SameOptionalString(a.SpeakerName, b.SpeakerName) &&
		SameOptionalString(a.SecondaryText, b.SecondaryText) && a.SecondaryLocale == b.SecondaryLocale && slices.EqualFunc(a.Options, b.Options, func(a, b Option) bool {
		return a.LineNumber == b.LineNumber && a.Text == b.Text && a.Chosen == b.Chosen &&
			a.ActualLocale == b.ActualLocale && a.RequestedLocale == b.RequestedLocale &&
			a.CanSelect == b.CanSelect && SameOptionalString(a.SecondaryText, b.SecondaryText) && a.SecondaryLocale == b.SecondaryLocale
	})
}

// Event records a stage tag and its position in the preview timeline.
type Event struct {
	Beat       int            `json:"beat"`
	Kind       string         `json:"kind"`
	LineNumber int            `json:"lineNumber"`
	Lane       *string        `json:"lane"`
	Name       string         `json:"name"`
	Positional []any          `json:"positionalArgs"`
	Named      map[string]any `json:"namedArgs"`
	ItemIndex  *int           `json:"itemIndex"`
	AfterItem  int            `json:"afterItem"`
	Reached    bool           `json:"reached"`
	AtCurrent  bool           `json:"atCurrent"`
}

type Stage struct {
	Events []Event `json:"events"`
}

func marshalRequest(request Request) ([]byte, error) {
	wire, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	return append(wire, '\n'), nil
}
