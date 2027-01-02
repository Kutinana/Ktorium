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

// Errors requiring the active speaker table or the playback lane cannot
// be reported by the editor's source-only argument scan.
type contextError struct{ error }

type Effect struct {
	Speaker, DefaultID, DefaultExpression string
	Animation                             Animation
	Kind, ID, Side, Direction             string
	Transition, From, Motion              string
	Seconds, Volume, Strength             float64
	Placement                             Placement
	Color                                 uint32
	Opacity                               float64
	Loop, Flip, CoverUI                   bool
}

type Placement struct{ X, Y, Scale float64 }

type Portrait struct {
	Speaker, DefaultID, DefaultExpression string
	Opacity                               float64
	ID, Expression                        string
	Placement                             Placement
	Flip                                  bool
}

type Pan struct {
	Direction string
	Seconds   float64
}

type renderParam struct {
	TagParam
	value any
}

type renderTag struct {
	names      []string
	params     []renderParam
	positional int
}

var renderedTags = func() map[string]renderTag {
	names := []string{
		"bg", "bgClear", "bgPan", "cg", "cgClear", "tint",
		"portrait", "portraitEnter", "portraitExit", "portraitClear", "expression", "portraitMotion",
		"cameraZoom", "shake", "flash", "fadeOut", "fadeIn",
		"playBgm", "setBgmVolume", "pauseBgm", "stopBgm", "playAmbience", "stopAmbience", "playSe", "voice",
		"hideUi", "showUi",
	}
	tags := make(map[string]renderTag, len(names))
	for _, name := range names {
		d, ok := standardCatalog.Lookup(name)
		if !ok {
			panic("missing stage metadata for " + name)
		}
		var tag renderTag
		for _, p := range d.Params {
			var value any
			if len(p.Default) != 0 {
				if err := json.Unmarshal(p.Default, &value); err != nil {
					panic(err)
				}
			}
			tag.names = append(tag.names, strings.ToLower(p.Name))
			tag.params = append(tag.params, renderParam{p, value})
			if p.Positional {
				tag.positional++
			}
		}
		tags[strings.ToLower(name)] = tag
	}
	return tags
}()

// Parameters returns the argument order understood by the stage renderer.
// The returned slice belongs to the registry.
func Parameters(name string) ([]string, bool) {
	tag, ok := renderedTags[strings.ToLower(name)]
	return tag.names, ok
}

func NormalizeEvent(params []string, e preview.Event) (Effect, error) {
	f := Effect{Kind: strings.ToLower(e.Name)}
	tag := renderedTags[f.Kind]
	m := locales.Interface()
	if len(e.Positional) > tag.positional {
		return f, errors.New(m.StageExtraArguments())
	}
	args := make(map[string]any, len(e.Positional)+len(e.Named))
	for i, v := range e.Positional {
		args[params[i]] = v
	}
	for _, k := range slices.Sorted(maps.Keys(e.Named)) {
		name := strings.ToLower(k)
		if !slices.Contains(params, name) {
			return f, errors.New(m.StageUnknownArgument(k))
		}
		if _, ok := args[name]; ok {
			return f, errors.New(m.StageDuplicateArgument(name))
		}
		args[name] = e.Named[k]
	}
	for i, p := range tag.params {
		name := tag.names[i]
		value, explicit := args[name]
		if !explicit {
			if p.Required {
				return f, errors.New(m.StageMissingArgument(p.Name))
			}
			if p.value == nil {
				continue
			}
			value = p.value
		}
		if name == "from" && f.Transition != "wipe" {
			// The background retains its conventional direction for other transitions.
			f.From = "left"
			continue
		}
		if err := f.argument(p.TagParam, name, value); err != nil {
			return f, err
		}
	}
	switch f.Kind {
	case "portraitenter", "portraitexit", "showui", "hideui":
		ui := f.Kind == "showui" || f.Kind == "hideui"
		entering := f.Kind == "portraitenter" || f.Kind == "showui"
		if !ui && (e.Kind != "" && e.Kind != "directive" || e.Lane != nil) {
			return f, contextError{errors.New(m.StagePortraitDirectiveOnly())}
		}
		raw, explicit := args["animation"]
		if explicit {
			if _, present := args["seconds"]; present {
				return f, errors.New(m.StageAnimationSecondsConflict())
			}
		} else if ui {
			return f, nil
		} else {
			raw = "fade"
		}
		animation, err := ParseAnimation(raw, entering, ui)
		if err != nil {
			return f, err
		}
		f.Animation, f.Seconds = animation, animation.Seconds
		if f.Kind == "portraitenter" {
			f.DefaultExpression = e.SpeakerExpression
			if e.SpeakerPortrait != nil && strings.EqualFold(e.SpeakerPortrait.Name, "portrait") {
				fallback, err := NormalizeEvent(renderedTags["portrait"].names, *e.SpeakerPortrait)
				if err != nil {
					return f, err
				}
				f.Placement, f.Flip = fallback.Placement, fallback.Flip
				if f.ID == "" {
					f.ID = fallback.ID
				} else if f.ID != fallback.ID {
					f.DefaultID = fallback.ID
				}
				if f.Side == "" {
					f.Side = fallback.Side
				}
			} else {
				f.Placement.Scale = 100
				if f.Side == "" {
					f.Side = "left"
				}
			}
			// The editor's source-only check does not have access to speaker defaults.
			if animation.Name == "scale" && math.IsInf(f.Placement.Scale*animation.To, 0) {
				return f, errors.New(m.StageArgumentNumber("scale"))
			}
			if (f.ID == "" && e.Kind != "") || strings.EqualFold(f.ID, "none") {
				return f, contextError{errors.New(m.StagePortraitDefaultMissing(f.Speaker))}
			}
		}
	case "bg":
		if _, explicit := args["seconds"]; !explicit {
			f.Seconds = 1
			if f.Transition == "fade" {
				f.Seconds = .5
			}
		}
	case "bgclear":
		f.ID, f.Transition, f.From = "none", "fade", "left"
	case "cg":
		if strings.EqualFold(f.ID, "none") {
			f.Transition = "fade"
			if _, explicit := args["seconds"]; !explicit {
				f.Seconds = .5
			}
		}
	case "cgclear":
		f.ID, f.Transition = "none", "fade"
	case "fadeout":
		f.Opacity = 1
	}
	return f, nil
}

func (f *Effect) argument(p TagParam, name string, value any) error {
	m := locales.Interface()
	switch p.Type {
	case "string":
		word, ok := value.(string)
		if !ok || strings.TrimSpace(word) == "" {
			return f.stringArgumentError(p)
		}
		if name == "speaker" {
			f.Speaker = word
			return nil
		}
		if name == "id" || name == "track" {
			f.ID = word
			return nil
		}
		word = strings.ToLower(word)
		if name == "color" {
			rgb, ok := effectColor(word, p.Enum)
			if !ok {
				return errors.New(m.StageColorValues(strings.Join(p.Enum, ", ")))
			}
			f.Color = rgb
			if word == "none" {
				f.ID = word
			}
			return nil
		}
		if !slices.Contains(p.Enum, word) {
			return f.stringArgumentError(p)
		}
		switch name {
		case "side":
			f.Side = word
		case "direction":
			f.Direction = word
		case "motion":
			f.Motion = word
		case "transition":
			f.Transition = word
		case "from":
			f.From = word
		}
	case "boolean":
		flag, ok := value.(bool)
		if !ok {
			return errors.New(m.StageArgumentBoolean(p.Name))
		}
		switch name {
		case "loop":
			f.Loop = flag
		case "flip":
			f.Flip = flag
		case "coverui":
			f.CoverUI = flag
		}
	case "number":
		n, ok := value.(float64)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
			return errors.New(m.StageArgumentNumber(p.Name))
		}
		if p.Min != nil && p.Max != nil && (n < *p.Min || n > *p.Max) {
			return errors.New(m.StageArgumentBetween(p.Name, strconv.FormatFloat(*p.Min, 'f', -1, 64), strconv.FormatFloat(*p.Max, 'f', -1, 64)))
		}
		if p.Min != nil && n < *p.Min {
			return errors.New(m.StageArgumentNonnegative(p.Name))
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
			f.Strength = n
		case "opacity":
			f.Opacity = n
		}
	}
	return nil
}

func (f Effect) stringArgumentError(p TagParam) error {
	m := locales.Interface()
	switch {
	case f.Kind == "bg" && p.Name == "transition":
		return errors.New(m.StageTransitionValues())
	case p.Name == "from":
		return errors.New(m.StageFromValues())
	case len(p.Enum) > 0 && p.Resource == "":
		return errors.New(m.StageArgumentChoices(p.Name, strings.Join(p.Enum, ", ")))
	default:
		return errors.New(m.StageArgumentString(p.Name))
	}
}

var colorPresets = map[string]uint32{
	"none": 0, "black": 0, "white": 0xffffff, "red": 0xd93838,
	"night": 0x162347, "sunset": 0xc85a28, "sepia": 0x704214, "dim": 0,
}

func effectColor(value string, presets []string) (uint32, bool) {
	if slices.Contains(presets, value) {
		return colorPresets[value], true
	}
	if len(value) == 7 && value[0] == '#' {
		rgb, err := strconv.ParseUint(value[1:], 16, 24)
		return uint32(rgb), err == nil
	}
	return 0, false
}
