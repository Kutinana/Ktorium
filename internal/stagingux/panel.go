package stagingux

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"ktorium/internal/stage"
	"ktorium/internal/tagdef"
)

type Field uint8

const (
	Body Field = iota + 1
	Tags
	Raw
	Draft
)

type Site struct {
	Source         string
	Caret, Content int
	Field          Field
	AtEnd          bool
}

type Argument struct {
	Tag, Key                            string
	Index, Start, End, Delimiter, Close int
	Query                               string
	// A cursor inside a parameterized value edits its own argument range.
	Value, outerKey string
	outerIndex      int
	keys            []string
}

type Phase uint8

const (
	Closed Phase = iota
	ChooseTag
	ChooseArgument
)

type State struct {
	Phase             Phase
	Block, Start, End int
	FromBody          bool
	Selected, Scroll  int
	scrollRemainder   float32
	lastScroll        time.Time
}

func (s *State) Open(phase Phase, block, start int, body bool) {
	*s = State{Phase: phase, Block: block, Start: start, End: start, FromBody: body}
}

func (s *State) Close() { *s = State{} }

const (
	VisibleRows = 8
	RowHeight   = 28
	scrollIdle  = 200 * time.Millisecond
)

func (s *State) ResetSelection() {
	s.Selected, s.Scroll, s.scrollRemainder = 0, 0, 0
}

func (s *State) Navigate(delta, count int) {
	s.scrollRemainder = 0
	if count > 0 {
		s.Selected = (max(0, min(count-1, s.Selected)) + delta + count) % count
	}
	s.Clamp(count)
}

// ScrollBy moves the highlight in whole rows without wrapping. A trackpad
// reports many small deltas, sometimes followed by momentum after lift-off.
func (s *State) ScrollBy(dy float32, precise, momentum bool, at time.Time, count int) bool {
	if momentum || count < 2 {
		s.scrollRemainder = 0
		return false
	}
	if dy == 0 {
		return false
	}
	if at.Sub(s.lastScroll) > scrollIdle || dy*s.scrollRemainder < 0 {
		s.scrollRemainder = 0
	}
	s.lastScroll = at
	// A wheel notch can represent several system lines. Limit it to one
	// choice and bound even a large trackpad sample to two.
	limit := float32(RowHeight)
	if precise {
		limit *= 2
	}
	s.scrollRemainder += max(-limit, min(dy, limit))
	steps := int(s.scrollRemainder / RowHeight)
	if steps == 0 {
		return false
	}
	s.scrollRemainder -= float32(steps * RowHeight)
	before := s.Selected
	s.Selected += steps
	s.Clamp(count)
	return s.Selected != before
}

func (s *State) Clamp(count int) {
	s.Selected = max(0, min(s.Selected, count-1))
	s.Scroll = min(max(0, min(s.Scroll, count-VisibleRows)), s.Selected)
	s.Scroll = max(s.Scroll, s.Selected-VisibleRows+1)
}

func IsQuery(value string) bool {
	for _, r := range value {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

func (s Site) CanInsert(catalog stage.Catalog) bool {
	if s.Field == Draft {
		return true
	}
	if !s.legal() {
		return false
	}
	left := s.Source[s.Content:s.Caret]
	switch s.Field {
	case Body:
		return s.AtEnd && len(left) > 0 && blank(left[len(left)-1])
	case Tags, Raw:
		if s.Field == Raw {
			if prefix := strings.TrimSpace(left); prefix == "" || prefix == "#" {
				return true
			}
		} else if strings.TrimSpace(left) == "" {
			return len(left) > 0
		}
		tag, closed, _ := s.tagAtCaret()
		if closed {
			return true
		}
		def, ok := catalog.LookupCompletion(tag)
		return ok && def.AllowsBare()
	}
	return false
}

func (s Site) legal() bool {
	if s.Caret < s.Content || s.Caret > len(s.Source) {
		return false
	}
	if s.Field == Raw {
		raw := strings.TrimSpace(s.Source[s.Content:])
		if raw != "" && !strings.HasPrefix(raw, ".") && !strings.HasPrefix(raw, "#.") &&
			!strings.HasPrefix(raw, "# ") && !strings.HasPrefix(raw, "#\t") && raw != "#" {
			return false
		}
		body := strings.TrimSpace(strings.TrimPrefix(raw, "#"))
		if body != "" && body[0] != '.' {
			return false
		}
	}
	return outsideLiteral(s.Source[s.Content:s.Caret])
}

func outsideLiteral(prefix string) bool {
	var quote byte
	fence := false
	for i := 0; i < len(prefix); i++ {
		ch := prefix[i]
		switch {
		case quote != 0:
			if ch == '\\' {
				i++
			} else if ch == quote {
				quote = 0
			}
		case strings.HasPrefix(prefix[i:], "'''"):
			fence = !fence
			i += 2
		case fence:
		case strings.HasPrefix(prefix[i:], "//"):
			return false
		case ch == '"' || ch == '`':
			quote = ch
		case ch == '\'' && (i == 0 || !nameByte(prefix[i-1])):
			quote = ch
		}
	}
	return !fence && quote == 0
}

func nameByte(ch byte) bool {
	return ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '_' || ch == '-'
}

func blank(ch byte) bool { return ch == ' ' || ch == '\t' }

// Argument finds the parameter whose value contains the cursor. The caller
// supplies only the projected tag region (or a tag-only RawField).
func (s Site) Argument() (Argument, bool) {
	if s.Field != Tags && s.Field != Raw || !s.legal() {
		return Argument{}, false
	}
	_, _, arg := s.tagAtCaret()
	if arg.Tag == "" {
		return Argument{}, false
	}
	if name := tagdef.ValueName(s.Source[arg.Start:arg.End]); name != "" {
		open := arg.Start + len(name)
		if s.Caret <= open {
			// Replacing only the preset name must retain its arguments.
			arg.End = open
		} else if s.Caret < arg.End || s.Source[arg.End-1] != ')' {
			inner, _, _ := argumentAt(s.Source[:arg.End], arg.Tag, open+1, s.Caret)
			inner.Value, inner.outerKey, inner.outerIndex = name, arg.Key, arg.Index
			return inner, inner.Tag != ""
		}
	}
	return arg, true
}

// tagAtCaret walks the tag chain from its start. A period in a parameter
// cannot become a tag, and a bare tag can be followed directly by another.
func (s Site) tagAtCaret() (name string, closed bool, arg Argument) {
	source := s.Source
	i := s.Content
	if s.Field == Raw && i < s.Caret && source[i] == '#' {
		i++
	}
	for i < s.Caret {
		if blank(source[i]) {
			i++
			continue
		}
		start := i + 1
		if source[i] != '.' || start >= len(source) || !nameStart(source[start]) {
			return "", false, Argument{}
		}
		i = start + 1
		for i < len(source) && nameByte(source[i]) {
			i++
		}
		if i > s.Caret {
			return "", false, Argument{}
		}
		name, closed = source[start:i], false
		if i < len(source) && source[i] == '(' {
			if i == s.Caret {
				return "", false, Argument{}
			}
			arg, i, closed = argumentAt(source, name, i+1, s.Caret)
			if !closed || i > s.Caret {
				return "", false, arg
			}
		}
	}
	return name, closed, Argument{}
}

func nameStart(ch byte) bool {
	return ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch == '_'
}

func argumentAt(src, name string, start, caret int) (Argument, int, bool) {
	param, index, depth := start, 0, 0
	var quote byte
	var found Argument
	var keys []string
	for i := start; i <= len(src); i++ {
		ch := byte(0)
		if i < len(src) {
			ch = src[i]
		}
		switch {
		case quote != 0 && ch != 0:
			if ch == '\\' {
				i++
			} else if ch == quote {
				quote = 0
			}
		case ch == '"' || ch == '\'' || ch == '`':
			quote = ch
		case ch == '(' || ch == '[' || ch == '{':
			depth++
		case ch == 0 || depth == 0 && (ch == ')' || ch == ','):
			key, lo, hi := argumentValue(src, param, i)
			if key != "" {
				keys = append(keys, strings.ToLower(key))
			}
			if param <= caret && caret <= i && (key == "" || caret >= lo) {
				found = Argument{Tag: name, Key: key, Index: index, Start: lo, End: hi, Delimiter: i,
					Query: strings.Trim(src[lo:max(lo, min(caret, hi))], "'`\"")}
			}
			if ch != ',' {
				found.Close, found.keys = i, keys
				return found, i + 1, ch == ')'
			}
			param = i + 1
			if key == "" {
				index++
			}
		case ch == ')' || ch == ']' || ch == '}':
			depth--
		}
	}
	return Argument{}, len(src), false
}

func argumentValue(src string, lo, hi int) (key string, start, end int) {
	for lo < hi && blank(src[lo]) {
		lo++
	}
	for hi > lo && blank(src[hi-1]) {
		hi--
	}
	k := lo
	for k < hi && nameByte(src[k]) {
		k++
	}
	nameEnd := k
	for k < hi && blank(src[k]) {
		k++
	}
	if nameEnd == lo || k == hi || src[k] != '=' && src[k] != ':' {
		return "", lo, hi
	}
	key = src[lo:nameEnd]
	lo = k + 1
	for lo < hi && blank(src[lo]) {
		lo++
	}
	return key, lo, hi
}

func Parameter(tag stage.TagDefinition, argument Argument) (stage.TagParam, bool) {
	key, index := argument.Key, argument.Index
	if argument.Value != "" {
		key, index = argument.outerKey, argument.outerIndex
	}
	param, ok := tagParameter(tag, key, index)
	if !ok || !strings.EqualFold(param.Name, "animation") || param.Type != "any" {
		return param, ok && argument.Value == ""
	}
	entering := strings.EqualFold(tag.Name, "portraitEnter") || strings.EqualFold(tag.Name, "showUi")
	if !entering && !strings.EqualFold(tag.Name, "portraitExit") && !strings.EqualFold(tag.Name, "hideUi") {
		return param, argument.Value == ""
	}
	presets := stage.AnimationPresets(entering)
	if argument.Value == "" {
		if len(param.Enum) == 0 {
			for _, preset := range presets {
				param.Enum = append(param.Enum, preset.Name)
			}
		}
		return param, true
	}
	for _, preset := range presets {
		if !strings.EqualFold(preset.Name, argument.Value) {
			continue
		}
		if argument.Key != "" {
			return tagParameter(preset, argument.Key, argument.Index)
		}
		// Offer only the keys still available for this animation and phase.
		keys := stage.TagParam{Name: preset.Name, Type: "parameterized", Positional: true}
		for _, p := range preset.Params {
			if !slices.Contains(argument.keys, strings.ToLower(p.Name)) {
				keys.Enum = append(keys.Enum, p.Name+"=")
			}
		}
		return keys, len(keys.Enum) != 0
	}
	return stage.TagParam{}, false
}

func tagParameter(tag stage.TagDefinition, key string, index int) (stage.TagParam, bool) {
	at := index
	for _, p := range tag.Params {
		if key != "" {
			if strings.EqualFold(key, p.Name) {
				return p, true
			}
		} else if p.Positional {
			if at == 0 {
				return p, true
			}
			at--
		}
	}
	if key == "" && index < len(tag.Params) {
		return tag.Params[index], true
	}
	return stage.TagParam{}, false
}

func Signature(def stage.TagDefinition) string {
	params := make([]string, 0, len(def.Params))
	for _, param := range def.Params {
		label := param.Name
		if param.Default != nil {
			label += "=" + strings.Trim(string(param.Default), "\"")
		}
		params = append(params, label)
	}
	return fmt.Sprintf("%s(%s)", def.Name, strings.Join(params, ", "))
}

func FilterTags(catalog stage.Catalog, query, language string) []stage.TagDefinition {
	return filter(catalog.Tags(), query, func(tag stage.TagDefinition) string {
		return tag.Name + " " + tag.Summary(language)
	})
}

func FilterValues(values []string, query string) []string {
	return filter(values, query, func(v string) string { return v })
}

func filter[T any](values []T, query string, label func(T) string) []T {
	if query == "" {
		return values
	}
	type match struct {
		value T
		rank  int
	}
	query = strings.ToLower(query)
	var found []match
	for _, value := range values {
		text := strings.ToLower(label(value))
		rank := 0
		if at := strings.Index(text, query); at >= 0 {
			rank = 2
			if at == 0 {
				rank = 3
			}
		} else if subsequence(query, text) {
			rank = 1
		}
		if rank > 0 {
			found = append(found, match{value, rank})
		}
	}
	slices.SortStableFunc(found, func(a, b match) int { return cmp.Compare(b.rank, a.rank) })
	result := make([]T, 0, len(found))
	for _, m := range found {
		result = append(result, m.value)
	}
	return result
}

func subsequence(query, text string) bool {
	for _, r := range query {
		at := strings.IndexRune(text, r)
		if at < 0 {
			return false
		}
		text = text[at+len(string(r)):]
	}
	return true
}
