package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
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
	Tag, Kind, ID, Side       string
	Seconds, Volume, Strength float64
	Loop                      bool
}

func reservedStageTag(name string) bool {
	switch name {
	case "wait", "next", "skippable", "at", "duration", "clock", "track", "stoptrack", "awaittrack", "await", "choice", "loop", "defaultclock", "resetclock":
		return true
	}
	return false
}

func normalizeStageEvent(b *stageBinding, e stageEvent) (stageEffect, error) {
	f := stageEffect{Tag: strings.ToLower(e.Name), Kind: b.Effect, Side: "left"}
	switch f.Kind {
	case "background":
		f.Seconds = .5
	case "playMusic":
		f.Volume = .8
	case "playSound":
		f.Volume = 1
	case "shake":
		f.Strength, f.Seconds = .5, .4
	case "flash":
		f.Seconds = .3
	}
	if len(e.Positional) > len(b.Params) {
		return f, fmt.Errorf("位置参数过多")
	}
	args := make(map[string]any, len(e.Positional)+len(e.Named))
	for i, v := range e.Positional {
		args[b.Params[i]] = v
	}
	params := stageParameters[b.Effect]
	for _, k := range slices.Sorted(maps.Keys(e.Named)) {
		v := e.Named[k]
		name := strings.ToLower(k)
		if !slices.Contains(params, name) {
			if alias, ok := b.Names[name]; ok {
				name = alias
			} else if name == "fade" && b.Effect == "stopMusic" {
				name = "seconds"
			}
		}
		if !slices.Contains(params, name) {
			return f, fmt.Errorf("未知参数 %s", k)
		}
		if _, ok := args[name]; ok {
			return f, fmt.Errorf("参数 %s 重复", name)
		}
		args[name] = v
	}
	for _, name := range params {
		v, ok := args[name]
		if !ok {
			if name == "id" || name == "track" || name == "volume" && f.Kind == "musicVolume" {
				return f, fmt.Errorf("缺少参数 %s", name)
			}
			continue
		}
		switch name {
		case "id", "track", "side":
			s, ok := v.(string)
			if !ok || strings.TrimSpace(s) == "" {
				return f, fmt.Errorf("%s 需要非空字符串", name)
			}
			if name == "side" {
				f.Side = strings.ToLower(s)
				if !slices.Contains(stageSides[:], f.Side) {
					return f, fmt.Errorf("side 需要 left、center 或 right")
				}
			} else {
				f.ID = s
			}
		case "loop":
			if f.Loop, ok = v.(bool); !ok {
				return f, fmt.Errorf("loop 需要布尔值")
			}
		default:
			n, ok := v.(float64)
			if !ok || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
				return f, fmt.Errorf("%s 需要非负数", name)
			}
			switch name {
			case "seconds":
				f.Seconds = n
			case "volume":
				f.Volume = n
			case "strength":
				if n > 1 {
					return f, fmt.Errorf("strength 需要 0 到 1 之间的数")
				}
				f.Strength = n
			}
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
type stageTarget struct {
	PrefetchSounds    []string
	Background        string
	BackgroundSeconds float64
	Portraits         [3]string
	SpeakerSide       string
	Music             stageMusic
	Shots             []stageEffect
	Issues            []stageIssue
}

func (cfg stageConfig) resolve(e stageEvent, seen map[string]bool, issues *[]stageIssue) (stageEffect, bool) {
	name := strings.ToLower(e.Name)
	if reservedStageTag(name) {
		return stageEffect{}, false
	}
	b, found := cfg.Tags[name]
	if !found {
		if !seen[name] {
			*issues = append(*issues, stageIssue{"unknown", fmt.Sprintf("%s · 第 %d 行", e.Name, e.LineNumber)})
			seen[name] = true
		}
		return stageEffect{}, false
	}
	if b == nil {
		return stageEffect{}, false
	}
	f, err := normalizeStageEvent(b, e)
	if err != nil {
		*issues = append(*issues, stageIssue{"invalid", fmt.Sprintf("%s · 第 %d 行：%v", e.Name, e.LineNumber, err)})
		return stageEffect{}, false
	}
	return f, true
}

// Merge event beats with item boundaries. A line with zero tags has no event
// of its own. afterItem places it before the next directive, even on lookahead.
func reduceStage(cfg stageConfig, reply *coreReply, current int) stageTarget {
	t := stageTarget{Music: stageMusic{Seconds: .3}}
	if reply == nil {
		return t
	}
	nextItem := 0
	clearThrough := func(last int) {
		for ; nextItem <= min(last, len(reply.Items)-1); nextItem++ {
			if reply.Items[nextItem].Kind == "line" {
				t.Portraits = [3]string{}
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
			} else if b := cfg.Tags[strings.ToLower(e.Name)]; b != nil && b.Effect == "playSound" {
				// Core already looked past the cursor. Warm the clip without applying
				// a future event or reporting it as a problem at the current position.
				if f, err := normalizeStageEvent(b, e); err == nil && !slices.Contains(t.PrefetchSounds, f.ID) {
					t.PrefetchSounds = append(t.PrefetchSounds, f.ID)
				}
			}
		}
		if first == nil {
			continue
		}
		clearThrough(first.AfterItem)
		if first.ItemIndex != nil {
			nextItem = max(nextItem, *first.ItemIndex+1)
		}
		reset := first.Kind == "line"
		var portraits [3]string
		for _, e := range group {
			if !e.Reached {
				continue
			}
			f, ok := cfg.resolve(e, seen, &t.Issues)
			if !ok {
				continue
			}
			switch f.Kind {
			case "background":
				t.Background, t.BackgroundSeconds = f.ID, f.Seconds
			case "portrait":
				if first.Kind == "line" || first.Kind == "directive" {
					reset = true
					side := slices.Index(stageSides[:], f.Side)
					portraits[side] = f.ID
					if strings.EqualFold(f.ID, "none") {
						portraits[side] = ""
					}
				}
			case "playMusic":
				t.Music = stageMusic{Track: f.ID, Volume: f.Volume, Loop: f.Loop}
			case "musicVolume":
				if t.Music.Track != "" {
					t.Music.Volume, t.Music.Seconds = f.Volume, f.Seconds
				}
			case "pauseMusic":
				t.Music.Paused = t.Music.Track != ""
			case "stopMusic":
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
			if first.Kind == "line" || side < 0 || portraits[side] == "" {
				t.SpeakerSide = ""
			}
			if first.Kind == "line" && first.ItemIndex != nil && *first.ItemIndex >= 0 && *first.ItemIndex < len(reply.Items) && reply.Items[*first.ItemIndex].SpeakerID != nil {
				for i, id := range portraits {
					if id != "" {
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

type stageBeat struct{ Kind, Speaker, Text string }

func stageBeatAt(reply *coreReply, current int) stageBeat {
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
