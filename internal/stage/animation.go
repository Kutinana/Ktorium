package stage

import (
	_ "embed"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"ktorium/locales"
)

//go:embed animations.json
var presetJSON []byte

var presetDefinitions = func() map[string]TagDefinition {
	var defs map[string]TagDefinition
	if err := json.Unmarshal(presetJSON, &defs); err != nil {
		panic(err)
	}
	return defs
}()

// AnimationPresets lists the available named arguments in this direction.
// Completion and the preview consume the same Standard catalog.
func AnimationPresets(entering bool) []TagDefinition {
	names := []string{"instant", "fade", "scale", "slide", "jump"}
	result := make([]TagDefinition, 0, len(names))
	for _, name := range names {
		def := TagDefinition{Name: name}
		for _, param := range presetDefinitions[name].Params {
			if applies(param, entering) {
				def.Params = append(def.Params, param)
			}
		}
		result = append(result, def)
	}
	return result
}

func applies(param TagParam, entering bool) bool {
	return param.Phase == "" || (param.Phase == "enter") == entering
}

type Animation struct {
	Target                    string
	Name, Easing, Direction   string
	Entering                  bool
	From, To, Seconds, Height float64
	Custom                    *Preset
}

type Preset struct {
	Name       string         `json:"name"`
	Positional []any          `json:"positionalArgs"`
	Named      map[string]any `json:"namedArgs"`
}

// ParseAnimation validates only the parameters in the selected preset's scope.
// A project preset keeps its original spelling and payload alongside a fade
// fallback so a host can substitute its own renderer.
func ParseAnimation(value any, entering, ui bool) (Animation, error) {
	m := locales.Interface()
	preset := Preset{}
	switch x := value.(type) {
	case string:
		preset.Name = x
	case map[string]any:
		preset.Name, _ = x["name"].(string)
		preset.Positional, _ = x["positionalArgs"].([]any)
		preset.Named, _ = x["namedArgs"].(map[string]any)
		if preset.Positional == nil || preset.Named == nil {
			return Animation{}, errors.New(m.ProblemArgumentParameterized("animation"))
		}
	}
	if strings.TrimSpace(preset.Name) == "" {
		return Animation{}, errors.New(m.StageArgumentString("animation"))
	}
	a := Animation{Name: strings.ToLower(preset.Name), Entering: entering, Easing: "easeInOut", Seconds: .25}
	if entering && !ui {
		a.Seconds = .3
	}
	if len(preset.Positional) > 0 {
		return Animation{}, errors.New(m.StageExtraArguments())
	}
	metadata, ok := presetDefinitions[a.Name]
	if !ok {
		a.Name = "fade"
		if preset.Named == nil {
			preset.Positional, preset.Named = []any{}, map[string]any{}
		}
		a.Custom = &preset
	}
	switch a.Name {
	case "instant":
		a.Seconds = 0
		a.Easing = ""
	case "fade", "scale":
		if a.Name == "scale" {
			a.From = .9
		}
		a.To = 1
		if !entering {
			a.From, a.To = a.To, a.From
		}
	case "slide", "jump":
		a.Direction = "bottom"
		if a.Name == "jump" {
			a.Height = .04
		}
	}
	seen := map[string]bool{}
	for _, k := range slices.Sorted(maps.Keys(preset.Named)) {
		key := strings.ToLower(k)
		label := preset.Name + "." + k
		if seen[key] {
			return Animation{}, errors.New(m.StageDuplicateArgument(label))
		}
		seen[key] = true
		if a.Custom != nil {
			if k == "" {
				return Animation{}, errors.New(m.ProblemArgumentParameterized("animation"))
			}
			switch v := preset.Named[k].(type) {
			case string, bool:
			case float64:
				if math.IsInf(v, 0) || math.IsNaN(v) {
					return Animation{}, errors.New(m.StageArgumentNumber(label))
				}
			default:
				return Animation{}, errors.New(m.ProblemArgumentDepth())
			}
			continue
		}
		i := slices.IndexFunc(metadata.Params, func(p TagParam) bool { return p.Name == key && applies(p, entering) })
		if i < 0 {
			return Animation{}, errors.New(m.StageUnknownArgument(label))
		}
		p := metadata.Params[i]
		v := preset.Named[k]
		if p.Type == "string" {
			raw, _ := v.(string)
			choice := slices.IndexFunc(p.Enum, func(w string) bool { return strings.EqualFold(raw, w) })
			if choice < 0 {
				return Animation{}, errors.New(m.StageArgumentChoices(label, strings.Join(p.Enum, ", ")))
			}
			if key == "easing" {
				a.Easing = p.Enum[choice]
			} else {
				a.Direction = p.Enum[choice]
			}
			continue
		}
		n, ok := v.(float64)
		if !ok || math.IsInf(n, 0) || math.IsNaN(n) {
			return Animation{}, errors.New(m.StageArgumentNumber(label))
		}
		if p.ExclusiveMin != nil && n <= *p.ExclusiveMin {
			return Animation{}, errors.New(m.StageAnimationPositive(label))
		}
		if p.Min != nil && p.Max != nil && (n < *p.Min || n > *p.Max) {
			return Animation{}, errors.New(m.StageArgumentBetween(label, strconv.FormatFloat(*p.Min, 'f', -1, 64), strconv.FormatFloat(*p.Max, 'f', -1, 64)))
		}
		if p.Min != nil && n < *p.Min {
			return Animation{}, errors.New(m.StageArgumentNonnegative(label))
		}
		switch key {
		case "from":
			a.From = n
		case "to":
			a.To = n
		case "height":
			a.Height = n
		case "seconds":
			a.Seconds = n
		}
	}
	return a, nil
}

// AnimationFrame describes a transform relative to the layer's final placement.
type AnimationFrame struct{ X, Y, Scale, Opacity float64 }

func (a Animation) Sample(progress float64) AnimationFrame {
	t := min(1, max(0, progress))
	switch a.Easing {
	case "easeIn":
		t *= t
	case "easeOut":
		t = t * (2 - t)
	case "easeInOut":
		if t < .5 {
			t = 2 * t * t
		} else {
			t = 1 - 2*(1-t)*(1-t)
		}
	}
	frame := AnimationFrame{Opacity: 1, Scale: 1}
	switch a.Name {
	case "fade":
		frame.Opacity = a.From*(1-t) + a.To*t
	case "scale":
		frame.Scale = a.From*(1-t) + a.To*t
		if a.Entering {
			frame.Scale /= a.To
		}
	case "slide", "jump":
		amount := t
		if a.Entering {
			amount = 1 - t
		}
		switch a.Direction {
		case "left":
			frame.X = -.12 * amount
		case "right":
			frame.X = .12 * amount
		case "top":
			frame.Y = -.12 * amount
		case "bottom":
			frame.Y = .12 * amount
		}
		if a.Name == "jump" {
			frame.Y -= a.Height * 4 * t * (1 - t)
		}
	}
	return frame
}
