package stage

import (
	"encoding/json"
	"errors"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"ktorium/internal/preview"
	"ktorium/locales"
)

type Effect struct {
	Kind, ID, Side, Direction string
	Transition, From          string
	Seconds, Volume, Strength float64
	Placement                 Placement
	Loop                      bool
}

type Placement struct{ X, Y, Scale float64 }

type Portrait struct {
	ID        string
	Placement Placement
}

type Pan struct {
	Direction string
	Seconds   float64
}

var parameters = map[string][]string{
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

// Parameters returns the argument order understood by the stage renderer.
// The returned slice belongs to the registry.
func Parameters(name string) ([]string, bool) {
	params, ok := parameters[strings.ToLower(name)]
	return params, ok
}

func NormalizeEvent(params []string, e preview.Event) (Effect, error) {
	f := Effect{Kind: strings.ToLower(e.Name)}
	switch f.Kind {
	case "bg":
		f.Transition, f.From = "fade", "left"
	case "bgclear":
		f.ID, f.Transition, f.From, f.Seconds = "none", "fade", "left", .5
	case "bgpan":
		f.Seconds = 40
	case "portrait":
		f.Side, f.Placement.Scale = "left", 100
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
		return f, errors.New(locales.Interface().StageExtraArguments())
	}
	args := make(map[string]any, len(e.Positional)+len(e.Named))
	for i, v := range e.Positional {
		args[params[i]] = v
	}
	for _, k := range slices.Sorted(maps.Keys(e.Named)) {
		v := e.Named[k]
		name := strings.ToLower(k)
		if !slices.Contains(params, name) {
			return f, errors.New(locales.Interface().StageUnknownArgument(k))
		}
		if _, ok := args[name]; ok {
			return f, errors.New(locales.Interface().StageDuplicateArgument(name))
		}
		args[name] = v
	}
	for _, name := range params {
		v, ok := args[name]
		if !ok {
			if name == "id" || name == "track" || name == "direction" || name == "volume" && f.Kind == "setbgmvolume" {
				return f, errors.New(locales.Interface().StageMissingArgument(name))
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
				return f, errors.New(locales.Interface().StageTransitionValues())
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
				return f, errors.New(locales.Interface().StageFromValues())
			}
		case "id", "track", "side", "direction":
			s, ok := v.(string)
			if !ok || strings.TrimSpace(s) == "" {
				return f, errors.New(locales.Interface().StageArgumentString(name))
			}
			switch name {
			case "side":
				f.Side = strings.ToLower(s)
				if !slices.Contains(sides[:], f.Side) {
					return f, errors.New(locales.Interface().StageSideValues())
				}
			case "direction":
				f.Direction = strings.ToLower(s)
				switch f.Direction {
				case "down", "up", "left", "right", "none":
				default:
					return f, errors.New(locales.Interface().StageDirectionValues())
				}
			default:
				f.ID = s
			}
		case "loop":
			if f.Loop, ok = v.(bool); !ok {
				return f, errors.New(locales.Interface().StageLoopBoolean())
			}
		default:
			n, ok := v.(float64)
			if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
				return f, errors.New(locales.Interface().StageArgumentNumber(name))
			}
			if n < 0 && name != "x" && name != "y" {
				return f, errors.New(locales.Interface().StageArgumentNonnegative(name))
			}
			switch name {
			case "x":
				f.Placement.X = n
			case "y":
				f.Placement.Y = n
			case "scale":
				f.Placement.Scale = n
			case "seconds":
				f.Seconds = n
			case "volume":
				f.Volume = n
			case "strength":
				if n > 1 {
					return f, errors.New(locales.Interface().StageStrengthRange())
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

var sides = [3]string{"left", "center", "right"}

func SideName(i int) string { return sides[i] }

type Music struct {
	Track           string
	Volume, Seconds float64
	Loop, Paused    bool
}

// Only a change of identity needs a new decoder. Pause/resume, loop and gain
// are independent controls on the existing stream.
type MusicChange struct {
	Replace, Volume, Loop, Pause bool
	FadeOut                      float64
}

func CompareMusic(before, after Music, fileChanged bool) MusicChange {
	fade := .3
	if after.Track == "" {
		fade = after.Seconds
	}
	return MusicChange{Replace: fileChanged || before.Track != after.Track, FadeOut: fade,
		Volume: before.Volume != after.Volume || before.Seconds != after.Seconds, Loop: before.Loop != after.Loop, Pause: before.Paused != after.Paused}
}

type Issue struct{ Category, Detail string }
type Scenery struct {
	Pan         Pan
	PanStopped  bool
	Background  string
	Portraits   [3]Portrait
	SpeakerSide string
}

type Target struct {
	Scenery
	Before            Scenery
	BackgroundChange  bool
	BackgroundSeconds float64
	Transition, From  string
	PrefetchSounds    []string
	Music             Music
	Shots             []Effect
	Issues            []Issue
	Cues              []Cue
	CueBeat           CueBeat
}

func resolveEvent(e preview.Event, catalog Catalog, seen map[string]bool, target *Target) (Effect, bool) {
	name := strings.ToLower(e.Name)
	params, rendered := parameters[name]
	if !rendered {
		class := catalog.Class(name)
		if e.AtCurrent {
			target.Cues = append(target.Cues, cueOf(e, class))
			target.CueBeat.Line, target.CueBeat.Event = e.LineNumber, e.Beat
		}
		if class == Undeclared && !seen[name] {
			target.Issues = append(target.Issues, Issue{"unknown", locales.Interface().StageUnknownTagLine(e.Name, strconv.Itoa(e.LineNumber))})
			seen[name] = true
		}
		return Effect{}, false
	}
	f, err := NormalizeEvent(params, e)
	if err != nil {
		target.Issues = append(target.Issues, Issue{"invalid", locales.Interface().StageInvalidTagLine(e.Name, strconv.Itoa(e.LineNumber), err.Error())})
		return Effect{}, false
	}
	return f, true
}

// Merge event beats with item boundaries. A line with zero tags has no event
// of its own. afterItem places it before the next directive, even on lookahead.
func Reduce(reply *preview.Reply, current int) Target {
	return ReduceWithCatalog(reply, current, Catalog{})
}

func ReduceWithCatalog(reply *preview.Reply, current int, catalog Catalog) Target {
	t := Target{Music: Music{Seconds: .3}}
	if reply == nil {
		return t
	}
	t.CueBeat.Index = current
	nextItem := 0
	clearThrough := func(last int) {
		for ; nextItem <= min(last, len(reply.Items)-1); nextItem++ {
			if reply.Items[nextItem].Kind == "line" {
				t.Portraits = [3]Portrait{}
				t.SpeakerSide = ""
			}
		}
	}
	var events []preview.Event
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
		var first *preview.Event
		for j, e := range group {
			if e.Reached {
				if first == nil {
					first = &group[j]
				}
			} else if strings.EqualFold(e.Name, "playSe") {
				// Core already looked past the cursor. Warm the clip without applying
				// a future event or reporting it as a problem at the current position.
				if f, err := NormalizeEvent(parameters["playse"], e); err == nil && !slices.Contains(t.PrefetchSounds, f.ID) {
					t.PrefetchSounds = append(t.PrefetchSounds, f.ID)
				}
			}
		}
		if first == nil {
			continue
		}
		clearThrough(first.AfterItem)
		before := t.Scenery
		if first.ItemIndex != nil {
			nextItem = max(nextItem, *first.ItemIndex+1)
		}
		reset := first.Kind == "line"
		var portraits [3]Portrait
		for _, e := range group {
			if !e.Reached {
				continue
			}
			f, ok := resolveEvent(e, catalog, seen, &t)
			if !ok {
				continue
			}
			switch f.Kind {
			case "bg", "bgclear":
				t.Background, t.BackgroundSeconds = f.ID, f.Seconds
				t.Transition, t.From = f.Transition, f.From
				t.BackgroundChange, t.Before = e.AtCurrent, before
				t.Pan, t.PanStopped = Pan{}, false
				if strings.EqualFold(f.ID, "none") {
					t.Background = ""
				}
			case "bgpan":
				if t.Background != "" {
					t.PanStopped = f.Direction == "none"
					if !t.PanStopped {
						t.Pan = Pan{f.Direction, f.Seconds}
					}
				}
			case "portrait":
				if first.Kind == "line" || first.Kind == "directive" {
					reset = true
					side := slices.Index(sides[:], f.Side)
					portraits[side] = Portrait{f.ID, f.Placement}
					if strings.EqualFold(f.ID, "none") {
						portraits[side] = Portrait{}
					}
				}
			case "playbgm":
				t.Music = Music{Track: f.ID, Volume: f.Volume, Loop: f.Loop}
			case "setbgmvolume":
				if t.Music.Track != "" {
					t.Music.Volume, t.Music.Seconds = f.Volume, f.Seconds
				}
			case "pausebgm":
				t.Music.Paused = t.Music.Track != ""
			case "stopbgm":
				t.Music = Music{Seconds: f.Seconds}
			default:
				if e.AtCurrent {
					t.Shots = append(t.Shots, f)
				}
			}
		}
		if reset {
			t.Portraits = portraits
			side := slices.Index(sides[:], t.SpeakerSide)
			if first.Kind == "line" || side < 0 || portraits[side].ID == "" {
				t.SpeakerSide = ""
			}
			if first.Kind == "line" && first.ItemIndex != nil && *first.ItemIndex >= 0 && *first.ItemIndex < len(reply.Items) && reply.Items[*first.ItemIndex].SpeakerID != nil {
				for i, portrait := range portraits {
					if portrait.ID != "" {
						if t.SpeakerSide != "" {
							t.SpeakerSide = ""
							break
						}
						t.SpeakerSide = sides[i]
					}
				}
			}
		}
	}
	clearThrough(current)
	return t
}

type Beat struct {
	Kind, Speaker, Text          string
	DirectiveLine, DirectiveBeat int
}

func BeatAt(reply *preview.Reply, current int) Beat {
	if reply != nil && reply.StopLine != nil {
		b := Beat{Kind: "directive", DirectiveLine: *reply.StopLine}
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
		return Beat{}
	}
	item := reply.Items[current]
	b := Beat{Kind: item.Kind, Text: item.Text}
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
type Baseline struct {
	beat   Beat
	counts map[Effect]int
}

func (b *Baseline) Active() bool { return b.counts != nil }

func (b *Baseline) Count(effect Effect) int { return b.counts[effect] }

func (b *Baseline) Diff(beat Beat, shots []Effect, latest bool) []Effect {
	if !latest {
		return nil
	}
	counts := make(map[Effect]int, len(shots))
	var fire []Effect
	for _, f := range shots {
		counts[f]++
		if b.counts != nil && (b.beat != beat || counts[f] > b.counts[f]) {
			fire = append(fire, f)
		}
	}
	b.beat, b.counts = beat, counts
	return fire
}
