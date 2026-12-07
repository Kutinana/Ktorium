package main

import (
	"encoding/json"
	"errors"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
)

type stageEvent struct {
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
type coreStage struct {
	Events []stageEvent `json:"events"`
}

type stageEffect struct {
	Kind, ID, Side, Direction string
	Transition, From          string
	Seconds, Volume, Strength float64
	Placement                 stagePlacement
	Loop                      bool
}

type stagePlacement struct{ x, y, scale float64 }

type stagePortrait struct {
	id        string
	placement stagePlacement
}

type stagePan struct {
	direction string
	seconds   float64
}

var stageParams = map[string][]string{
	"bg":           {"id", "seconds", "transition", "from"},
	"bgclear":      {"seconds"},
	"bgpan":        {"direction", "seconds"},
	"portrait":     {"id", "side", "x", "y", "scale"},
	"playbgm":      {"track", "volume", "loop"},
	"setbgmvolume": {"volume", "seconds"},
	"pausebgm":     {},
	"stopbgm":      {"seconds"},
	"playse":       {"id", "volume"},
	"shake":        {"strength", "seconds"},
	"flash":        {"seconds"},
}

func normalizeStageEvent(params []string, e stageEvent) (stageEffect, error) {
	f := stageEffect{Kind: strings.ToLower(e.Name)}
	switch f.Kind {
	case "bg":
		f.Transition, f.From = "fade", "left"
	case "bgclear":
		f.ID, f.Transition, f.From, f.Seconds = "none", "fade", "left", .5
	case "bgpan":
		f.Seconds = 40
	case "portrait":
		f.Side, f.Placement.scale = "left", 100
	case "playbgm":
		f.Volume = .8
	case "playse":
		f.Volume = 1
	case "shake":
		f.Strength, f.Seconds = .5, .4
	case "flash":
		f.Seconds = .3
	}
	positionalCount := len(params)
	if f.Kind == "bg" {
		positionalCount = 2
	}
	if len(e.Positional) > positionalCount {
		return f, errors.New(messages().StageExtraArguments())
	}
	args := make(map[string]any, len(e.Positional)+len(e.Named))
	for i, v := range e.Positional {
		args[params[i]] = v
	}
	for _, k := range slices.Sorted(maps.Keys(e.Named)) {
		v := e.Named[k]
		name := strings.ToLower(k)
		if !slices.Contains(params, name) {
			return f, errors.New(messages().StageUnknownArgument(k))
		}
		if _, ok := args[name]; ok {
			return f, errors.New(messages().StageDuplicateArgument(name))
		}
		args[name] = v
	}
	for _, name := range params {
		v, ok := args[name]
		if !ok {
			if name == "id" || name == "track" || name == "direction" || name == "volume" && f.Kind == "setbgmvolume" {
				return f, errors.New(messages().StageMissingArgument(name))
			}
			continue
		}
		switch name {
		case "transition":
			s, _ := v.(string)
			f.Transition = strings.ToLower(s)
			switch f.Transition {
			case "fade", "black", "white", "wipe":
			default:
				return f, errors.New(messages().StageTransitionValues())
			}
		case "from":
			if f.Transition != "wipe" {
				continue
			}
			s, _ := v.(string)
			f.From = strings.ToLower(s)
			switch f.From {
			case "left", "right", "up", "down":
			default:
				return f, errors.New(messages().StageFromValues())
			}
		case "id", "track", "side", "direction":
			s, ok := v.(string)
			if !ok || strings.TrimSpace(s) == "" {
				return f, errors.New(messages().StageArgumentString(name))
			}
			switch name {
			case "side":
				f.Side = strings.ToLower(s)
				if !slices.Contains(stageSides[:], f.Side) {
					return f, errors.New(messages().StageSideValues())
				}
			case "direction":
				f.Direction = strings.ToLower(s)
				switch f.Direction {
				case "down", "up", "left", "right", "none":
				default:
					return f, errors.New(messages().StageDirectionValues())
				}
			default:
				f.ID = s
			}
		case "loop":
			if f.Loop, ok = v.(bool); !ok {
				return f, errors.New(messages().StageLoopBoolean())
			}
		default:
			n, ok := v.(float64)
			if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
				return f, errors.New(messages().StageArgumentNumber(name))
			}
			if n < 0 && name != "x" && name != "y" {
				return f, errors.New(messages().StageArgumentNonnegative(name))
			}
			switch name {
			case "x":
				f.Placement.x = n
			case "y":
				f.Placement.y = n
			case "scale":
				f.Placement.scale = n
			case "seconds":
				f.Seconds = n
			case "volume":
				f.Volume = n
			case "strength":
				if n > 1 {
					return f, errors.New(messages().StageStrengthRange())
				}
				f.Strength = n
			}
		}
	}
	if _, explicit := args["seconds"]; f.Kind == "bg" && !explicit {
		f.Seconds = 1
		if f.Transition == "fade" {
			f.Seconds = .5
		}
	}
	return f, nil
}

var stageSides = [3]string{"left", "center", "right"}

type stageMusic struct {
	Track           string
	Volume, Seconds float64
	Loop, Paused    bool
}

// Only a change of identity needs a new decoder. Pause/resume, loop and gain
// are independent controls on the existing stream.
type stageMusicChange struct {
	replace, volume, loop, pause bool
	fadeOut                      float64
}

func compareStageMusic(before, after stageMusic, fileChanged bool) stageMusicChange {
	fade := .3
	if after.Track == "" {
		fade = after.Seconds
	}
	return stageMusicChange{replace: fileChanged || before.Track != after.Track, fadeOut: fade,
		volume: before.Volume != after.Volume || before.Seconds != after.Seconds, loop: before.Loop != after.Loop, pause: before.Paused != after.Paused}
}

type stageIssue struct{ Category, Detail string }
type stageScenery struct {
	Pan         stagePan
	PanStopped  bool
	Background  string
	Portraits   [3]stagePortrait
	SpeakerSide string
}

type stageTarget struct {
	stageScenery
	Before            stageScenery
	BackgroundChange  bool
	BackgroundSeconds float64
	Transition, From  string
	PrefetchSounds    []string
	Music             stageMusic
	Shots             []stageEffect
	Issues            []stageIssue
}

func resolveStageEvent(e stageEvent, seen map[string]bool, issues *[]stageIssue) (stageEffect, bool) {
	name := strings.ToLower(e.Name)
	params, found := stageParams[name]
	if !found {
		if !seen[name] {
			*issues = append(*issues, stageIssue{"unknown", messages().StageUnknownTagLine(e.Name, strconv.Itoa(e.LineNumber))})
			seen[name] = true
		}
		return stageEffect{}, false
	}
	f, err := normalizeStageEvent(params, e)
	if err != nil {
		*issues = append(*issues, stageIssue{"invalid", messages().StageInvalidTagLine(e.Name, strconv.Itoa(e.LineNumber), err.Error())})
		return stageEffect{}, false
	}
	return f, true
}

// Merge event beats with item boundaries. A line with zero tags has no event
// of its own. afterItem places it before the next directive, even on lookahead.
func reduceStage(reply *coreReply, current int) stageTarget {
	t := stageTarget{Music: stageMusic{Seconds: .3}}
	if reply == nil {
		return t
	}
	nextItem := 0
	clearThrough := func(last int) {
		for ; nextItem <= min(last, len(reply.Items)-1); nextItem++ {
			if reply.Items[nextItem].Kind == "line" {
				t.Portraits = [3]stagePortrait{}
				t.SpeakerSide = ""
			}
		}
	}
	var events []stageEvent
	if reply.Stage != nil {
		events = reply.Stage.Events
	}
	seen := map[string]bool{}
	for i := 0; i < len(events); {
		start := i
		for i < len(events) && events[i].Beat == events[start].Beat {
			i++
		}
		group := events[start:i]
		var first *stageEvent
		for j, e := range group {
			if e.Reached {
				if first == nil {
					first = &group[j]
				}
			} else if strings.EqualFold(e.Name, "playSe") {
				// Core already looked past the cursor. Warm the clip without applying
				// a future event or reporting it as a problem at the current position.
				if f, err := normalizeStageEvent(stageParams["playse"], e); err == nil && !slices.Contains(t.PrefetchSounds, f.ID) {
					t.PrefetchSounds = append(t.PrefetchSounds, f.ID)
				}
			}
		}
		if first == nil {
			continue
		}
		clearThrough(first.AfterItem)
		before := t.stageScenery
		if first.ItemIndex != nil {
			nextItem = max(nextItem, *first.ItemIndex+1)
		}
		reset := first.Kind == "line"
		var portraits [3]stagePortrait
		for _, e := range group {
			if !e.Reached {
				continue
			}
			f, ok := resolveStageEvent(e, seen, &t.Issues)
			if !ok {
				continue
			}
			switch f.Kind {
			case "bg", "bgclear":
				t.Background, t.BackgroundSeconds = f.ID, f.Seconds
				t.Transition, t.From = f.Transition, f.From
				t.BackgroundChange, t.Before = e.AtCurrent, before
				t.Pan, t.PanStopped = stagePan{}, false
				if strings.EqualFold(f.ID, "none") {
					t.Background = ""
				}
			case "bgpan":
				if t.Background != "" {
					t.PanStopped = f.Direction == "none"
					if !t.PanStopped {
						t.Pan = stagePan{f.Direction, f.Seconds}
					}
				}
			case "portrait":
				if first.Kind == "line" || first.Kind == "directive" {
					reset = true
					side := slices.Index(stageSides[:], f.Side)
					portraits[side] = stagePortrait{f.ID, f.Placement}
					if strings.EqualFold(f.ID, "none") {
						portraits[side] = stagePortrait{}
					}
				}
			case "playbgm":
				t.Music = stageMusic{Track: f.ID, Volume: f.Volume, Loop: f.Loop}
			case "setbgmvolume":
				if t.Music.Track != "" {
					t.Music.Volume, t.Music.Seconds = f.Volume, f.Seconds
				}
			case "pausebgm":
				t.Music.Paused = t.Music.Track != ""
			case "stopbgm":
				t.Music = stageMusic{Seconds: f.Seconds}
			default:
				if e.AtCurrent {
					t.Shots = append(t.Shots, f)
				}
			}
		}
		if reset {
			t.Portraits = portraits
			side := slices.Index(stageSides[:], t.SpeakerSide)
			if first.Kind == "line" || side < 0 || portraits[side].id == "" {
				t.SpeakerSide = ""
			}
			if first.Kind == "line" && first.ItemIndex != nil && *first.ItemIndex >= 0 && *first.ItemIndex < len(reply.Items) && reply.Items[*first.ItemIndex].SpeakerID != nil {
				for i, portrait := range portraits {
					if portrait.id != "" {
						if t.SpeakerSide != "" {
							t.SpeakerSide = ""
							break
						}
						t.SpeakerSide = stageSides[i]
					}
				}
			}
		}
	}
	clearThrough(current)
	return t
}

type stageBeat struct {
	Kind, Speaker, Text          string
	DirectiveLine, DirectiveBeat int
}

func stageBeatAt(reply *coreReply, current int) stageBeat {
	if reply != nil && reply.StopLine != nil {
		b := stageBeat{Kind: "directive", DirectiveLine: *reply.StopLine}
		if reply.Stage != nil {
			for _, e := range reply.Stage.Events {
				if e.AtCurrent && e.Kind == "directive" {
					b.DirectiveBeat = e.Beat
				}
			}
		}
		return b
	}
	if reply == nil || current < 0 || current >= len(reply.Items) {
		return stageBeat{}
	}
	item := reply.Items[current]
	b := stageBeat{Kind: item.Kind, Text: item.Text}
	if item.SpeakerID != nil {
		b.Speaker = *item.SpeakerID
	} else if item.SpeakerName != nil {
		b.Speaker = *item.SpeakerName
	}
	if item.Kind == "choice" {
		texts := make([]string, len(item.Options))
		for i, o := range item.Options {
			texts[i] = o.Text
		}
		data, _ := json.Marshal(texts)
		b.Text = string(data)
	}
	return b
}

// A zero baseline is used after changing file, mode or language. Stale
// results must neither fire nor replace the baseline of the current request.
type stageBaseline struct {
	beat   stageBeat
	counts map[stageEffect]int
}

func (b *stageBaseline) diff(beat stageBeat, shots []stageEffect, latest bool) []stageEffect {
	if !latest {
		return nil
	}
	counts := make(map[stageEffect]int, len(shots))
	var fire []stageEffect
	for _, f := range shots {
		counts[f]++
		if b.counts != nil && (b.beat != beat || counts[f] > b.counts[f]) {
			fire = append(fire, f)
		}
	}
	b.beat, b.counts = beat, counts
	return fire
}
