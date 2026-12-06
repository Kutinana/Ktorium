package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	ktory "ktory-lab"
)

const tagCatalogName = "ktory.tags.json"

type tagField struct {
	name  string
	value json.RawMessage
}

type tagObject []tagField

func (o *tagObject) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return errors.New(tr("tagsExpectedObject"))
	}
	*o = tagObject{}
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return err
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return err
		}
		*o = append(*o, tagField{token.(string), value})
	}
	_, err := dec.Token()
	return err
}

func (o tagObject) MarshalJSON() ([]byte, error) {
	out := new(bytes.Buffer)
	out.WriteByte('{')
	for i, entry := range o {
		if i != 0 {
			out.WriteByte(',')
		}
		name, _ := json.Marshal(entry.name)
		out.Write(name)
		out.WriteByte(':')
		out.Write(entry.value)
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

func (o tagObject) index(name string) int {
	return slices.IndexFunc(o, func(field tagField) bool { return field.name == name })
}

func (o tagObject) value(name string) json.RawMessage {
	if i := o.index(name); i >= 0 {
		return o[i].value
	}
	return nil
}

func (o *tagObject) set(name string, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err) // All values here are ordered JSON, RawMessage, or scalars.
	}
	if i := o.index(name); i >= 0 {
		(*o)[i].value = data
	} else {
		*o = append(*o, tagField{name, data})
	}
}

type tagCatalog struct {
	root, tags       tagObject
	indent, eol, bom string
	finalEOL         bool
}

type tagCatalogFile struct {
	raw     []byte
	catalog *tagCatalog
	line    int
	err     error
}

var tagIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z_0-9]*$`)

func tagCatalogPath(base string) string {
	if base == "" {
		return ""
	}
	return filepath.Join(base, tagCatalogName)
}

func readTagCatalog(base string) tagCatalogFile {
	if base == "" {
		return tagCatalogFile{}
	}
	path := filepath.Join(base, tagCatalogName)
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return tagCatalogFile{}
	}
	if err != nil {
		return tagCatalogFile{line: 1, err: err}
	}
	if !info.Mode().IsRegular() {
		return tagCatalogFile{line: 1, err: errors.New(tr("tagsFileKind"))}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return tagCatalogFile{line: 1, err: err}
	}
	return parseTagCatalog(raw)
}

func parseTagCatalog(raw []byte) tagCatalogFile {
	f := tagCatalogFile{raw: raw, line: 1}
	c := &tagCatalog{indent: "  ", eol: "\n"}
	body := raw
	if bytes.HasPrefix(body, []byte("\ufeff")) {
		c.bom = "\ufeff"
		body = body[len(c.bom):]
	}
	if index := bytes.IndexAny(body, "\r\n"); index >= 0 && body[index] == '\r' {
		c.eol = "\r"
		if index+1 < len(body) && body[index+1] == '\n' {
			c.eol = "\r\n"
		}
	}
	c.finalEOL = bytes.HasSuffix(body, []byte(c.eol))
	for _, line := range bytes.Split(tagJSONNewlines(body), []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 || !bytes.Contains(line, []byte(`"`)) {
			continue
		}
		if spaces := len(line) - len(bytes.TrimLeft(line, " \t")); spaces > 0 {
			switch {
			case line[0] == '\t':
				c.indent = "\t"
			case spaces == 4:
				c.indent = "    "
			}
			break
		}
	}
	f.err = json.Unmarshal(body, &c.root)
	if f.err != nil {
		var syntax *json.SyntaxError
		if errors.As(f.err, &syntax) {
			f.line += bytes.Count(tagJSONNewlines(body[:max(0, min(len(body), int(syntax.Offset)-1))]), []byte("\n"))
		}
		return f
	}
	if rawTags := c.root.value("tags"); rawTags != nil {
		f.err = json.Unmarshal(rawTags, &c.tags)
		if f.err != nil {
			f.line = tagJSONLine(body, "tags", f.err)
			return f
		}
	}
	seen := make(map[string]bool)
	for _, field := range c.tags {
		var object tagObject
		var decl problemTagDeclaration
		var params []tagObject
		name := strings.ToLower(field.name)
		f.err = json.Unmarshal(field.value, &object)
		if f.err == nil {
			f.err = json.Unmarshal(field.value, &decl)
		}
		if value := object.value("params"); f.err == nil && value != nil {
			f.err = json.Unmarshal(value, &params)
		}
		if seen[name] {
			f.err = errors.New(tr("tagsDuplicateName"))
		}
		if f.err != nil {
			f.line = tagJSONLine(body, field.name, f.err)
			return f
		}
		seen[name] = true
	}
	f.catalog = c
	return f
}

func tagJSONNewlines(data []byte) []byte {
	return bytes.ReplaceAll(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")), []byte("\r"), []byte("\n"))
}

func tagJSONLine(data []byte, name string, problem error) int {
	dec := json.NewDecoder(bytes.NewReader(data))
	for {
		token, err := dec.Token()
		if err != nil {
			return 1
		}
		if token == name {
			at := int(dec.InputOffset())
			after := bytes.TrimLeft(data[at:], " \t\r\n")
			if len(after) != 0 && after[0] == ':' {
				var wrongType *json.UnmarshalTypeError
				if errors.As(problem, &wrongType) {
					value := bytes.TrimLeft(after[1:], " \t\r\n")
					at = min(len(data), len(data)-len(value)+max(0, int(wrongType.Offset)-1))
				}
				return bytes.Count(tagJSONNewlines(data[:at]), []byte("\n")) + 1
			}
		}
	}
}

func tagCatalogReason(err error) string {
	var syntax *json.SyntaxError
	var kind *json.UnmarshalTypeError
	switch {
	case errors.Is(err, os.ErrPermission):
		return tr("tagsPermission")
	case errors.Is(err, os.ErrExist):
		return tr("tagsFileExists")
	case errors.Is(err, os.ErrNotExist):
		return tr("tagsFileMissing")
	case errors.As(err, &syntax):
		if strings.HasPrefix(syntax.Error(), "unexpected end") {
			return tr("tagsUnexpectedEnd")
		}
		return tr("tagsUnexpectedSymbol")
	case errors.As(err, &kind):
		if kind.Field != "" {
			return speakerMessage("tagsWrongFieldType", map[string]any{"name": kind.Field})
		}
		return tr("tagsWrongType")
	default:
		return err.Error()
	}
}

func (c *tagCatalog) encode() []byte {
	root := slices.Clone(c.root)
	root.set("tags", c.tags)
	data, _ := json.MarshalIndent(root, "", c.indent)
	if c.finalEOL {
		data = append(data, '\n')
	}
	return append([]byte(c.bom), bytes.ReplaceAll(data, []byte("\n"), []byte(c.eol))...)
}

func (c *tagCatalog) declaration(name string) (tagObject, []tagObject) {
	var object tagObject
	var params []tagObject
	if data := c.tags.value(name); data != nil {
		_ = json.Unmarshal(data, &object)
		_ = json.Unmarshal(object.value("params"), &params)
	}
	return object, params
}

func tagString(object tagObject, key string) string {
	var value string
	_ = json.Unmarshal(object.value(key), &value)
	return value
}

func tagBool(object tagObject, key string) bool {
	var value bool
	_ = json.Unmarshal(object.value(key), &value)
	return value
}

func defaultTagCatalog() *tagCatalog {
	c := &tagCatalog{indent: "  ", eol: "\n", finalEOL: true}
	for _, name := range []string{"bg", "bgClear", "bgPan", "portrait", "playBgm", "setBgmVolume", "pauseBgm", "stopBgm", "playSe", "shake", "flash"} {
		var object tagObject
		var params []tagObject
		for i, param := range stageParams[strings.ToLower(name)] {
			kind := "string"
			switch param {
			case "seconds", "volume", "x", "y", "scale", "strength":
				kind = "number"
			case "loop":
				kind = "boolean"
			}
			required := i == 0 && slices.Contains([]string{"bg", "bgPan", "portrait", "playBgm", "setBgmVolume", "playSe"}, name)
			positional := name != "bg" || i < 2
			var value tagObject
			value.set("name", param)
			value.set("type", kind)
			if required {
				value.set("required", true)
			}
			if positional {
				value.set("positional", true)
			}
			params = append(params, value)
		}
		if len(params) != 0 {
			object.set("params", params)
		}
		c.tags.set(name, object)
	}
	return c
}

type tagEdit func(*tagCatalog) error

type tagHistoryEntry struct {
	before, after         tagObject
	beforeName, afterName string
	created               []byte
}

type pendingTagEdit struct {
	apply   tagEdit
	history *tagHistoryEntry
}

type tagCatalogState struct {
	path         string
	file         tagCatalogFile
	draft        *tagCatalog
	pending      []pendingTagEdit
	past, future []*tagHistoryEntry
}

func (s *tagCatalogState) refresh(base string) (changed bool) {
	path := tagCatalogPath(base)
	if path != s.path {
		*s = tagCatalogState{path: path}
		changed = true
	}
	next := readTagCatalog(base)
	changed = changed || !bytes.Equal(s.file.raw, next.raw) || (s.file.err == nil) != (next.err == nil)
	s.file = next
	if len(s.pending) == 0 {
		s.draft = next.catalog
	}
	return changed
}

func (s *tagCatalogState) apply(edit tagEdit, oldName, newName string) error {
	if s.draft == nil {
		return errors.New(tr("tagsChanged"))
	}
	next := *s.draft
	next.tags = slices.Clone(next.tags)
	if err := edit(&next); err != nil {
		return err
	}
	before := s.draft.tags
	s.draft = &next
	entry := &tagHistoryEntry{before: before, after: next.tags, beforeName: oldName, afterName: newName}
	s.pending = append(s.pending, pendingTagEdit{edit, entry})
	s.past = append(s.past, entry)
	s.future = nil
	return s.save()
}

func (s *tagCatalogState) save() error {
	if s.path == "" {
		return errors.New(tr("tagsNeedsSave"))
	}
	latest := readTagCatalog(filepath.Dir(s.path))
	if latest.err != nil {
		return latest.err
	}
	c := latest.catalog
	if c == nil {
		return errors.New(tr("tagsChanged"))
	}
	for _, edit := range s.pending {
		before := slices.Clone(c.tags)
		if err := edit.apply(c); err != nil {
			return err
		}
		// Record exactly what was on disk before a rebased edit.
		if edit.history != nil {
			edit.history.before, edit.history.after = before, slices.Clone(c.tags)
		}
	}
	data := c.encode()
	if err := ktory.WriteTextFile(s.path, string(data)); err != nil {
		return err
	}
	s.file, s.draft, s.pending = parseTagCatalog(data), c, nil
	return nil
}

func (s *tagCatalogState) create() error {
	data := defaultTagCatalog().encode()
	if err := s.createFile(data); err != nil {
		return err
	}
	s.past = append(s.past, &tagHistoryEntry{created: data})
	s.future = nil
	return nil
}

func (s *tagCatalogState) createFile(data []byte) error {
	f, err := os.OpenFile(s.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, bytes.NewReader(data))
	err = errors.Join(err, f.Close())
	if err != nil {
		_ = os.Remove(s.path)
		return err
	}
	s.file = parseTagCatalog(data)
	s.draft = s.file.catalog
	return nil
}

func (s *tagCatalogState) undoCreate(data []byte) error {
	current, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	if len(s.pending) != 0 || !bytes.Equal(current, data) {
		return errors.New(tr("tagsChanged"))
	}
	if err := os.Remove(s.path); err != nil {
		return err
	}
	s.file, s.draft = tagCatalogFile{}, nil
	return nil
}

// Apply the changed entries to the latest file while retaining unrelated
// external edits and the original position of restored entries.
func restoreTagEntries(from, to tagObject) tagEdit {
	return func(c *tagCatalog) error {
		for _, entry := range from {
			if bytes.Equal(entry.value, to.value(entry.name)) {
				continue
			}
			at := c.tags.index(entry.name)
			if at < 0 || !jsonValueEqual(c.tags[at].value, entry.value) {
				return errors.New(tr("tagsChanged"))
			}
			if value := to.value(entry.name); value != nil {
				c.tags[at].value = value
			} else {
				c.tags = slices.Delete(c.tags, at, at+1)
			}
		}
		for i, entry := range to {
			if from.index(entry.name) >= 0 {
				continue
			}
			if c.tags.index(entry.name) >= 0 {
				return errors.New(tr("tagsChanged"))
			}
			at := len(c.tags)
			for _, next := range to[i+1:] {
				if successor := c.tags.index(next.name); successor >= 0 {
					at = successor
					break
				}
			}
			c.tags = slices.Insert(c.tags, at, entry)
		}
		return nil
	}
}

func jsonValueEqual(a, b []byte) bool {
	var left, right bytes.Buffer
	return json.Compact(&left, a) == nil && json.Compact(&right, b) == nil && bytes.Equal(left.Bytes(), right.Bytes())
}

func (s *tagCatalogState) history(redo bool) (tagHistoryEntry, bool, error) {
	from, to := &s.past, &s.future
	if redo {
		from, to = to, from
	}
	if len(*from) == 0 {
		return tagHistoryEntry{}, false, nil
	}
	entry := (*from)[len(*from)-1]
	if entry.created != nil {
		var err error
		if redo {
			err = s.createFile(entry.created)
		} else {
			err = s.undoCreate(entry.created)
		}
		if err != nil {
			return *entry, false, err
		}
		*from = (*from)[:len(*from)-1]
		*to = append(*to, entry)
		return *entry, true, nil
	}
	if s.draft == nil {
		return *entry, false, errors.New(tr("tagsChanged"))
	}
	before, after := entry.after, entry.before
	if redo {
		before, after = after, before
	}
	edit := restoreTagEntries(before, after)
	next := *s.draft
	next.tags = slices.Clone(next.tags)
	if err := edit(&next); err != nil {
		return *entry, false, err
	}
	s.draft = &next
	*from = (*from)[:len(*from)-1]
	*to = append(*to, entry)
	s.pending = append(s.pending, pendingTagEdit{apply: func(c *tagCatalog) error {
		if redo {
			return restoreTagEntries(entry.before, entry.after)(c)
		}
		return restoreTagEntries(entry.after, entry.before)(c)
	}})
	return *entry, true, s.save()
}
