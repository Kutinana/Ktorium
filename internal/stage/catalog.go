package stage

import (
	_ "embed"
	"encoding/json"
	"slices"
	"strings"

	"ktorium/internal/locale"
	"ktorium/internal/tagdef"
)

//go:embed standard_tags.json
var standardTagsJSON []byte

type TagParam struct {
	Phase        string          `json:"phase,omitempty"`
	ExclusiveMin *float64        `json:"exclusiveMin,omitempty"`
	Name         string          `json:"name"`
	Type         string          `json:"type"`
	Required     bool            `json:"required,omitempty"`
	Positional   bool            `json:"positional,omitempty"`
	Default      json.RawMessage `json:"default,omitempty"`
	Enum         []string        `json:"enum,omitempty"`
	Resource     string          `json:"resource,omitempty"`
	Min          *float64        `json:"min,omitempty"`
	Max          *float64        `json:"max,omitempty"`
}

type TagDefinition struct {
	Name        string            `json:"name,omitempty"`
	Group       string            `json:"group,omitempty"`
	SummaryText string            `json:"summary,omitempty"`
	Description map[string]string `json:"description,omitempty"`
	OneShot     bool              `json:"oneShot,omitempty"`
	Params      []TagParam        `json:"params,omitempty"`
}

func (d TagDefinition) Summary(language string) string {
	if d.SummaryText != "" {
		return d.SummaryText
	}
	if label := d.Description[locale.Normalize(language)]; label != "" {
		return label
	}
	base := locale.Primary(language)
	if base == "zh" {
		base = "zh-Hans"
	}
	if label := d.Description[base]; label != "" {
		return label
	}
	return d.Description["en"]
}

var standardTags = func() []TagDefinition {
	var tags []TagDefinition
	if err := json.Unmarshal(standardTagsJSON, &tags); err != nil {
		panic(err)
	}
	return tags
}()

var coreTags = func() map[string]TagDefinition {
	var tags []TagDefinition
	if err := json.Unmarshal(tagdef.Core, &tags); err != nil {
		panic(err)
	}
	byName := make(map[string]TagDefinition, len(tags))
	for _, tag := range tags {
		byName[strings.ToLower(tag.Name)] = tag
	}
	return byName
}()

type TagClass uint8

const (
	Standard TagClass = iota
	CustomDeclared
	Undeclared
)

type Catalog struct {
	tags   []TagDefinition
	byName map[string]int
}

var standardCatalog = MergeCatalog(nil)

func MergeCatalog(project []TagDefinition) Catalog {
	c := Catalog{tags: make([]TagDefinition, 0, len(standardTags)+len(project)), byName: make(map[string]int, len(standardTags)+len(project))}
	for _, def := range standardTags {
		c.byName[strings.ToLower(def.Name)] = len(c.tags)
		c.tags = append(c.tags, def)
	}
	for _, def := range project {
		key := strings.ToLower(def.Name)
		if i, ok := c.byName[key]; ok {
			def = withStandardPresentation(def, c.tags[i])
			c.tags[i] = def
		} else {
			c.byName[key] = len(c.tags)
			c.tags = append(c.tags, def)
		}
	}
	return c
}

// A generated project manifest uses Core's declaration schema. Keep the
// built-in presentation hints for equivalent arguments without adding any
// properties to that schema or preserving omitted declaration arguments.
func withStandardPresentation(project, standard TagDefinition) TagDefinition {
	if project.Group == "" {
		project.Group = standard.Group
	}
	if project.Description == nil {
		project.Description = standard.Description
	}
	project.OneShot = project.OneShot || standard.OneShot
	project.Params = slices.Clone(project.Params)
	for i, param := range project.Params {
		for _, builtin := range standard.Params {
			if param.Name != builtin.Name || !strings.EqualFold(param.Type, builtin.Type) {
				continue
			}
			if param.Default == nil {
				param.Default = builtin.Default
			}
			if param.Enum == nil {
				param.Enum = builtin.Enum
			}
			if param.Resource == "" {
				param.Resource = builtin.Resource
			}
			if param.Min == nil {
				param.Min = builtin.Min
			}
			if param.Max == nil {
				param.Max = builtin.Max
			}
			project.Params[i] = param
			break
		}
	}
	return project
}

// Tags returns the stable palette order. Treat the returned metadata as read-only.
func (c Catalog) Tags() []TagDefinition {
	if c.byName == nil {
		return standardTags
	}
	return c.tags
}

func (c Catalog) Lookup(name string) (TagDefinition, bool) {
	if c.byName == nil {
		c = standardCatalog
	}
	i, ok := c.byName[strings.ToLower(name)]
	if !ok {
		return TagDefinition{}, false
	}
	return c.tags[i], true
}

func (c Catalog) LookupCompletion(name string) (TagDefinition, bool) {
	if tag, ok := c.Lookup(name); ok {
		return tag, true
	}
	tag, ok := coreTags[strings.ToLower(name)]
	return tag, ok
}

func (d TagDefinition) AllowsBare() bool {
	return !slices.ContainsFunc(d.Params, func(param TagParam) bool { return param.Required })
}

func (c Catalog) Class(name string) TagClass {
	if _, ok := standardCatalog.Lookup(name); ok {
		return Standard
	}
	if _, ok := c.Lookup(name); ok {
		return CustomDeclared
	}
	return Undeclared
}

// StandardTagsJSON returns the presentation schema used by the native stage.
func StandardTagsJSON() []byte { return slices.Clone(standardTagsJSON) }
