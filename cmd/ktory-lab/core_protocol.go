package main

import (
	"slices"

	ktory "ktory-lab"
)

type coreRequest struct {
	ID              uint64  `json:"id"`
	Text            string  `json:"text"`
	EntryBlock      *string `json:"entryBlock"`
	TargetLine      int     `json:"targetLine"`
	ChoicePath      []int   `json:"choicePath"`
	Locale          *string `json:"locale"`
	SecondaryLocale *string `json:"secondaryLocale"`
	ExtraSteps      int     `json:"extraSteps"`
}

type coreReply struct {
	disconnected    bool
	Stage           *coreStage  `json:"stage"`
	ID              *uint64     `json:"id"`
	OK              bool        `json:"ok"`
	Items           []coreItem  `json:"items"`
	CurrentIndex    int         `json:"currentIndex"`
	StopLine        *int        `json:"stopLine"`
	Timing          *coreTiming `json:"timing"`
	Ended           bool        `json:"ended"`
	StepLimitHit    bool        `json:"stepLimitHit"`
	Languages       []string    `json:"languages"`
	Locale          string      `json:"locale"`
	SecondaryLocale *string     `json:"secondaryLocale"`
	Error           *coreError  `json:"error"`
}

type coreTiming struct {
	Kind        string   `json:"kind"`
	MinimumHold float64  `json:"minimumHold"`
	AutoAdvance *float64 `json:"autoAdvance"`
	Reading     float64  `json:"reading"`
}

type coreItem struct {
	Kind            string       `json:"kind"`
	LineNumber      int          `json:"lineNumber"`
	SpeakerID       *string      `json:"speakerId"`
	SpeakerName     *string      `json:"speakerName"`
	Text            string       `json:"text"`
	ActualLocale    string       `json:"actualLocale"`
	RequestedLocale string       `json:"requestedLocale"`
	SecondaryText   *string      `json:"secondaryText"`
	SecondaryLocale string       `json:"secondaryTextLocale"`
	Pending         bool         `json:"pending"`
	Loop            bool         `json:"loop,omitempty"`
	LoopLimit       *int         `json:"loopLimit,omitempty"`
	Options         []coreOption `json:"options"`
}

type coreOption struct {
	LineNumber      int     `json:"lineNumber"`
	Text            string  `json:"text"`
	ActualLocale    string  `json:"actualLocale"`
	RequestedLocale string  `json:"requestedLocale"`
	SecondaryText   *string `json:"secondaryText"`
	SecondaryLocale string  `json:"secondaryTextLocale"`
	Chosen          bool    `json:"chosen"`
	CanSelect       bool    `json:"canSelect"`
}

type coreError struct {
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Message string `json:"message"`
}

func sameOptionalString(a, b *string) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func sameCoreRequest(a, b coreRequest) bool {
	return a.TargetLine == b.TargetLine && a.ExtraSteps == b.ExtraSteps &&
		sameOptionalString(a.EntryBlock, b.EntryBlock) && sameOptionalString(a.Locale, b.Locale) &&
		sameOptionalString(a.SecondaryLocale, b.SecondaryLocale) &&
		a.Text == b.Text && slices.Equal(a.ChoicePath, b.ChoicePath)
}

func sameCoreItem(a, b coreItem) bool {
	return a.Kind == b.Kind && a.LineNumber == b.LineNumber && a.Text == b.Text && a.Pending == b.Pending &&
		a.Loop == b.Loop && (a.LoopLimit == b.LoopLimit || a.LoopLimit != nil && b.LoopLimit != nil && *a.LoopLimit == *b.LoopLimit) &&
		a.ActualLocale == b.ActualLocale && a.RequestedLocale == b.RequestedLocale &&
		sameOptionalString(a.SpeakerID, b.SpeakerID) && sameOptionalString(a.SpeakerName, b.SpeakerName) &&
		sameOptionalString(a.SecondaryText, b.SecondaryText) && a.SecondaryLocale == b.SecondaryLocale && slices.EqualFunc(a.Options, b.Options, func(a, b coreOption) bool {
		return a.LineNumber == b.LineNumber && a.Text == b.Text && a.Chosen == b.Chosen &&
			a.ActualLocale == b.ActualLocale && a.RequestedLocale == b.RequestedLocale &&
			a.CanSelect == b.CanSelect && sameOptionalString(a.SecondaryText, b.SecondaryText) && a.SecondaryLocale == b.SecondaryLocale
	})
}

func coreRequestAt(editor *ktory.Editor) coreRequest {
	req := coreRequest{Text: editor.Text, TargetLine: 1, ChoicePath: []int{}}
	block, ok := editor.CursorBlock()
	if !ok {
		return req
	}
	if editor.Mode == ktory.TranslationMode && block.Kind == ktory.SpeakerDeclaration {
		// If there is no previous trial target yet, start at the first story item.
		for _, candidate := range editor.Blocks {
			if candidate.Line.IsBeat() || candidate.Kind == ktory.Option {
				block = candidate
				break
			}
		}
		if block.Kind == ktory.SpeakerDeclaration {
			return req
		}
	}
	if block.Line.Section != "" {
		section := block.Line.Section
		req.EntryBlock = &section
	}
	for _, option := range editor.ChoicePath(block) {
		req.ChoicePath = append(req.ChoicePath, option+1)
	}
	index := block.LineIndex
	switch {
	case block.Draft:
		// A draft occupies an insertion position, not a source line.
		for index--; index >= 0 && !editor.Script.Lines[index].IsBeat(); index-- {
		}
	case block.Line.Owner >= 0:
		index = block.Line.Owner
		if editor.Mode == ktory.ScriptMode {
			for editor.Script.Lines[index].Owner >= 0 {
				index = editor.Script.Lines[index].Owner
			}
		}
	}
	if index >= 0 {
		req.TargetLine = index + 1
	}
	return req
}
