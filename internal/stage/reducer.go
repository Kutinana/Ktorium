package stage

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"ktorium/internal/preview"
	"ktorium/locales"
)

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
type Overlay struct {
	Color            uint32
	Opacity, Seconds float64
	CoverUI          bool
}

type Scenery struct {
	Pan         Pan
	PanStopped  bool
	Background  string
	Portraits   [3]Portrait
	SpeakerSide string
	CG          string
	Tint, Mask  Overlay
	Camera      Placement
	UIHidden    bool
}

type SlotFade struct {
	Seconds float64
	Set     bool
}

type SoundRef struct{ Kind, ID string }

func SoundKind(effect string) string {
	switch effect {
	case "playse":
		return "sound"
	case "voice":
		return "voice"
	}
	return ""
}

type Target struct {
	Scenery
	Before                                     Scenery
	BeforeEffects                              *Scenery
	BackgroundChange                           bool
	BackgroundSeconds                          float64
	Transition, From                           string
	CGChange                                   bool
	CGSeconds                                  float64
	CGTransition, CGPrevious                   string
	CameraSeconds, UISeconds, DirectiveSeconds float64
	PortraitExit                               [3]SlotFade
	PrefetchSounds                             []SoundRef
	Music, Ambience                            Music
	Shots                                      []Effect
	Issues                                     []Issue
	Cues                                       []Cue
	CueBeat                                    CueBeat
}

func resolveEvent(e preview.Event, catalog Catalog, seen map[string]bool, target *Target) (Effect, bool) {
	name := strings.ToLower(e.Name)
	params, rendered := Parameters(name)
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
	t := Target{Music: Music{Seconds: .3}, Scenery: Scenery{Camera: Placement{X: 50, Y: 50, Scale: 100}}}
	if reply == nil {
		return t
	}
	t.CueBeat.Index = current
	nextItem := 0
	clearThrough := func(last int) {
		for ; nextItem <= min(last, len(reply.Items)-1); nextItem++ {
			kind := reply.Items[nextItem].Kind
			if kind == "line" {
				t.Portraits, t.SpeakerSide = [3]Portrait{}, ""
			}
			if kind == "choice" {
				t.showDialogue()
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
			} else if kind := SoundKind(strings.ToLower(e.Name)); kind != "" {
				params, _ := Parameters(e.Name)
				if f, err := NormalizeEvent(params, e); err == nil {
					ref := SoundRef{kind, f.ID}
					if !slices.Contains(t.PrefetchSounds, ref) {
						t.PrefetchSounds = append(t.PrefetchSounds, ref)
					}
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
		t.applyBeat(reply, first, group, before, catalog, seen)
	}
	clearThrough(current)
	return t
}

func (t *Target) showDialogue() {
	if t.UIHidden {
		t.UIHidden, t.UISeconds = false, .25
	}
}

type beatEffect struct {
	effect  Effect
	current bool
}

func (t *Target) applyBeat(reply *preview.Reply, first *preview.Event, group []preview.Event, before Scenery, catalog Catalog, seen map[string]bool) {
	var inline [8]beatEffect
	effects := inline[:0]
	resetPortraits := first.Kind == "line"
	for _, e := range group {
		if !e.Reached {
			continue
		}
		f, ok := resolveEvent(e, catalog, seen, t)
		if !ok {
			continue
		}
		effects = append(effects, beatEffect{f, e.AtCurrent})
		if e.AtCurrent && t.BeforeEffects == nil {
			t.BeforeEffects = &before
		}
		if first.Kind == "directive" && f.Kind == "portrait" {
			resetPortraits = true
		}
		if e.AtCurrent && e.Kind == "directive" {
			switch f.Kind {
			case "bg", "bgclear", "cg", "cgclear", "fadeout", "fadein":
				t.DirectiveSeconds = max(t.DirectiveSeconds, f.Seconds)
			}
		}
	}
	if resetPortraits {
		t.Portraits = [3]Portrait{}
	}
	if first.Kind == "choice" {
		t.showDialogue()
	}
	for _, e := range effects {
		f := e.effect
		switch f.Kind {
		case "portrait":
			if first.Kind == "line" || first.Kind == "directive" {
				i := slices.Index(sides[:], f.Side)
				t.Portraits[i] = Portrait{}
				t.PortraitExit[i] = SlotFade{}
				if !strings.EqualFold(f.ID, "none") {
					t.Portraits[i] = Portrait{ID: f.ID, Placement: f.Placement, Flip: f.Flip}
				}
			}
		case "portraitclear":
			for i, side := range sides {
				if f.Side == "all" || f.Side == side {
					t.Portraits[i] = Portrait{}
					t.PortraitExit[i] = SlotFade{f.Seconds, e.current}
				}
			}
		}
	}
	side := slices.Index(sides[:], t.SpeakerSide)
	if first.Kind == "line" || side < 0 || t.Portraits[side].ID == "" {
		t.SpeakerSide = ""
	}
	if first.Kind == "line" && first.ItemIndex != nil && *first.ItemIndex >= 0 && *first.ItemIndex < len(reply.Items) && reply.Items[*first.ItemIndex].SpeakerID != nil {
		for i, portrait := range t.Portraits {
			if portrait.ID != "" {
				if t.SpeakerSide != "" {
					t.SpeakerSide = ""
					break
				}
				t.SpeakerSide = sides[i]
			}
		}
	}
	for _, e := range effects {
		f := e.effect
		switch f.Kind {
		case "portrait", "portraitclear":
		case "expression", "portraitmotion":
			if f.Side == "current" {
				f.Side = t.SpeakerSide
			}
			i := slices.Index(sides[:], f.Side)
			if i >= 0 && t.Portraits[i].ID != "" {
				if f.Kind == "expression" {
					t.Portraits[i].Expression = f.ID
				} else if e.current {
					t.Shots = append(t.Shots, f)
				}
			}
		default:
			t.applyEffect(f, e.current, before)
		}
	}
}

func (t *Target) applyEffect(f Effect, current bool, before Scenery) {
	switch f.Kind {
	case "bg", "bgclear":
		t.Background, t.BackgroundSeconds = f.ID, f.Seconds
		t.Transition, t.From = f.Transition, f.From
		t.BackgroundChange, t.Before = current, before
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
	case "cg", "cgclear":
		t.CG, t.CGSeconds, t.CGTransition, t.CGChange = f.ID, f.Seconds, f.Transition, current
		t.CGPrevious = before.CG
		if strings.EqualFold(f.ID, "none") {
			t.CG = ""
		}
	case "tint":
		if f.ID == "none" {
			t.Tint.Opacity, t.Tint.Seconds = 0, f.Seconds
		} else {
			t.Tint = Overlay{Color: f.Color, Opacity: f.Opacity, Seconds: f.Seconds}
		}
	case "fadeout":
		t.Mask = Overlay{Color: f.Color, Opacity: f.Opacity, Seconds: f.Seconds, CoverUI: f.CoverUI}
	case "fadein":
		t.Mask.Opacity, t.Mask.Seconds = 0, f.Seconds
	case "camerazoom":
		t.Camera, t.CameraSeconds = f.Placement, f.Seconds
	case "hideui", "showui":
		t.UIHidden, t.UISeconds = f.Kind == "hideui", f.Seconds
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
	case "playambience":
		t.Ambience = Music{Track: f.ID, Volume: f.Volume, Seconds: f.Seconds, Loop: true}
	case "stopambience":
		t.Ambience = Music{Seconds: f.Seconds}
	default:
		if current {
			t.Shots = append(t.Shots, f)
		}
	}
}

type Beat struct {
	Kind, Speaker, Text          string
	DirectiveLine, DirectiveBeat int
	ItemIndex                    int
}

func BeatAt(reply *preview.Reply, current int) Beat {
	if reply != nil && reply.StopLine != nil {
		b := Beat{Kind: "directive", DirectiveLine: *reply.StopLine, ItemIndex: current}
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
	b := Beat{Kind: item.Kind, Text: item.Text, ItemIndex: current}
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
