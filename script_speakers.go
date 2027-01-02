package ktory

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"ktorium/internal/locale"
	"unicode"
)

// ScriptSpeaker is a settings view of one physical declaration. Key is its
// editor line ID. Line, LastLine, ErrorLine and FirstLine are zero-based source indices.
type ScriptSpeaker struct {
	ID, Group, Raw, Modifiers, PortraitID, PortraitSide, Error string
	Reference, NameReference                                   string // Dialogue prefixes with and without the identifier.
	NameLanguages                                              []string
	Names                                                      map[string]string
	Aliases                                                    []string // All literal dialogue prefixes accepted by the declaration.
	Key, Line, LastLine, ErrorLine, Count, IDCount, FirstLine  int
	Problem                                                    error
}

type SpeakerUse struct {
	Name             string
	Count, FirstLine int
}

type SpeakerAddition struct {
	ID, Language, Name string
}

var (
	ErrSpeakerID           = errors.New("use letters A–Z, digits, hyphens or underscores")
	ErrSpeakerDuplicate    = errors.New("this identifier or name already belongs to a speaker")
	ErrSpeakerName         = errors.New("a display name cannot contain a pipe or a line break")
	ErrSpeakerLanguage     = errors.New("invalid language code")
	ErrSpeakerModifiers    = errors.New("expected a sequence of default modifiers")
	ErrSpeakerPortrait     = errors.New("invalid portrait or position")
	ErrSpeakerReadOnly     = errors.New("the declaration is missing or contains an error")
	ErrSpeakerDeclaration  = errors.New("expected a speaker declaration with language=name entries")
	ErrSpeakerNameRequired = errors.New("a declaration without an identifier needs a localized name")
	ErrSpeakerReference    = errors.New("the speaker needs a display name that can be used in dialogue")
	ErrSpeakerLocaleExists = errors.New("this language already has a display name")
)

type speakerSource struct {
	ScriptSpeaker
	idStart, mappingStart int
	parts                 []speakerPart
	modifierLines         []speakerModifierLine
	usage                 []speakerOccurrence
}

type speakerOccurrence struct {
	line, start, end int
	name             string
}

func validSpeakerIdentifier(id string) bool {
	if id == "" {
		return false
	}
	for i := range len(id) {
		if !tagNameByte(id[i]) {
			return false
		}
	}
	return true
}

// IsSpeakerFallbackName reports the undetermined-language name required by
// Core for a speaker with an identifier and no localized names.
func IsSpeakerFallbackName(id, language, value string) bool {
	return id != "" && strings.EqualFold(language, "und") && value == id
}

func speakerFallbackMapping(id string) string { return "und=" + id }

func (e *Editor) ScriptSpeakers() []ScriptSpeaker {
	declarations, _ := e.speakerSources(false)
	return declarationEntries(declarations)
}

// ScriptSpeakerManagement reads declarations and unmatched dialogue prefixes
// in one pass so both lists reflect the same source.
func (e *Editor) ScriptSpeakerManagement() ([]ScriptSpeaker, []SpeakerUse) {
	declarations, undeclared := e.speakerSources(true)
	return declarationEntries(declarations), undeclared
}

// ParseSpeakerDeclarations extracts declarations from already parsed source.
// Editor line IDs and dialogue usage statistics are left unset.
func ParseSpeakerDeclarations(text string, parsed Script) []ScriptSpeaker {
	e := Editor{Text: text, Script: parsed}
	declarations, _ := e.speakerDeclarations()
	return declarationEntries(declarations)
}

func declarationEntries(declarations []speakerSource) []ScriptSpeaker {
	out := make([]ScriptSpeaker, 0, len(declarations))
	for _, declaration := range declarations {
		out = append(out, declaration.ScriptSpeaker)
	}
	return out
}

func (e *Editor) UndeclaredSpeakers() []SpeakerUse {
	_, undeclared := e.speakerSources(true)
	return undeclared
}

func (e *Editor) speakerDeclarations() ([]speakerSource, map[string]int) {
	e.materialize()
	var declarations []speakerSource
	aliases := make(map[string]int)
	for index, line := range e.Script.Lines {
		if line.Kind != SpeakerDeclaration || line.Owner >= 0 {
			continue
		}
		id, head, mapping, parts, err := speakerDeclarationParts(e.Text, line)
		item := speakerSource{ScriptSpeaker: ScriptSpeaker{Key: e.SourceLineID(index), ID: id, Line: index, LastLine: index, FirstLine: -1, ErrorLine: index,
			Names: make(map[string]string), PortraitSide: "left", Reference: id}, idStart: head, mappingStart: mapping, parts: parts}
		if id != "" && validSpeakerIdentifier(id) {
			item.Aliases = append(item.Aliases, id)
		}
		for _, part := range parts {
			name := part.name(e.Text)
			if name != "" {
				if !slices.Contains(item.Aliases, name) {
					item.Aliases = append(item.Aliases, name)
				}
				if len(parts) == 1 && IsSpeakerFallbackName(id, part.language, name) {
					continue
				}
				if item.NameReference == "" {
					probe := name + ":"
					if prefix, ok := findSpeakerOccurrence(probe, 0, classifyLine(probe, 0, len(probe), len(probe))); ok && prefix.name == name {
						item.NameReference = name
					}
				}
				item.Names[locale.Normalize(part.language)] = name
				item.NameLanguages = addLanguage(item.NameLanguages, part.language)
			}
		}
		if item.Reference == "" {
			item.Reference = item.NameReference
		}
		if err == nil {
			for _, alias := range item.Aliases {
				if _, exists := aliases[alias]; exists {
					err = ErrSpeakerDuplicate
					break
				}
			}
		}
		// Treat any deeper non-comment line as part of this block. Core
		// requires it to be a decorator, even if the writing projection
		// recovered it as a different kind of line.
		end := line.End
		for childIndex := index + 1; childIndex < len(e.Script.Lines); childIndex++ {
			child := e.Script.Lines[childIndex]
			content := e.Text[child.ContentStart:child.End]
			if child.Kind == Blank || strings.HasPrefix(content, "//") {
				continue
			}
			if child.Indent <= line.Indent {
				if err == nil && child.Indent == line.Indent && strings.HasPrefix(content, ".") {
					err, item.ErrorLine = ErrSpeakerModifiers, childIndex
				}
				break
			}
			item.LastLine, end = childIndex, child.End
			tags, valid := speakerModifierTags(e.Text, child)
			if !valid {
				if err == nil {
					err, item.ErrorLine = ErrSpeakerModifiers, childIndex
				}
				continue
			}
			item.modifierLines = append(item.modifierLines, speakerModifierLine{childIndex, tags})
		}
		item.Raw = e.Text[line.ContentStart:end]
		if line.Start != line.ContentStart {
			item.Raw = e.lineIndent(index) + item.Raw
		}
		item.Modifiers = e.speakerOtherModifiers(item.modifierLines)
		if tag, ok := item.firstTag("portrait"); ok {
			args := parsePortrait(e.Text, tag)
			item.PortraitID = args.id.value
			if args.side.value != "" {
				item.PortraitSide = strings.ToLower(args.side.value)
			}
		}
		if tag, ok := item.firstTag("group"); ok {
			item.Group = firstTagArgument(e.Text, tag)
		}
		if err != nil {
			item.Problem, item.Error = err, err.Error()
		} else {
			for _, alias := range item.Aliases {
				aliases[alias] = len(declarations)
			}
		}
		declarations = append(declarations, item)
	}
	return declarations, aliases
}

func (e *Editor) speakerSources(includeCompletionCandidates bool) ([]speakerSource, []SpeakerUse) {
	declarations, aliases := e.speakerDeclarations()
	byName := make(map[string]int)
	var undeclared []SpeakerUse
	for i, line := range e.Script.Lines {
		occurrence, ok := findSpeakerOccurrence(e.Text, i, line)
		if !ok {
			continue
		}
		if index, exists := aliases[occurrence.name]; exists {
			item := &declarations[index]
			item.Count++
			if item.FirstLine < 0 {
				item.FirstLine = i
			}
			if item.ID == occurrence.name {
				item.IDCount++
			}
			item.usage = append(item.usage, occurrence)
			continue
		}
		if !includeCompletionCandidates || e.sharedSpeakerAlias(occurrence.name) {
			continue
		}
		index, exists := byName[occurrence.name]
		if !exists {
			index = len(undeclared)
			byName[occurrence.name] = index
			undeclared = append(undeclared, SpeakerUse{Name: occurrence.name, FirstLine: i})
		}
		undeclared[index].Count++
	}
	return declarations, undeclared
}

var speakerGuard = regexp.MustCompile(`^\?\s*\{[^{}]+\}\s*`)

func findSpeakerOccurrence(text string, index int, line Line) (speakerOccurrence, bool) {
	// Core also allows a guard before the prefix and whitespace inside a
	// literal alias. Keep these out of the editor's compact name field and
	// use the physical source range for management operations.
	if line.Kind != Dialogue && line.Kind != Unknown && line.Kind != Narration {
		return speakerOccurrence{}, false
	}
	at := line.ContentStart
	content := text[at:scriptSyntaxEnd(text, at, line.End)]
	if guard := speakerGuard.FindStringIndex(content); guard != nil {
		at += guard[1]
		content = content[guard[1]:]
	}
	colon := strings.IndexAny(content, ":：")
	if colon <= 0 {
		return speakerOccurrence{}, false
	}
	prefix := strings.TrimSpace(content[:colon])
	if prefix == "" || strings.HasPrefix(prefix, "@") || strings.HasPrefix(prefix, "===") ||
		strings.HasPrefix(prefix, ".") || strings.HasPrefix(prefix, "//") {
		return speakerOccurrence{}, false
	}
	start := skipSpace(text, at, at+colon)
	return speakerOccurrence{index, start, start + len(prefix), prefix}, true
}

func (e *Editor) speakerSource(key int) (speakerSource, []speakerSource, error) {
	declarations, _ := e.speakerSources(false)
	for _, item := range declarations {
		if item.Key == key && item.Problem == nil {
			return item, declarations, nil
		}
	}
	return speakerSource{}, declarations, ErrSpeakerReadOnly
}

func validateSpeakerID(declarations []speakerSource, key int, id string) error {
	if !validSpeakerIdentifier(id) {
		return ErrSpeakerID
	}
	for _, item := range declarations {
		if item.Key != key && slices.Contains(item.Aliases, id) {
			return ErrSpeakerDuplicate
		}
	}
	return nil
}

func (item speakerSource) validateID(declarations []speakerSource, id string) error {
	if id != "" {
		return validateSpeakerID(declarations, item.Key, id)
	}
	if len(item.Names) == 0 {
		return ErrSpeakerNameRequired
	}
	if item.IDCount > 0 && item.NameReference == "" {
		return ErrSpeakerReference
	}
	return nil
}

func (e *Editor) ValidateSpeakerID(key int, id string) error {
	item, declarations, err := e.speakerSource(key)
	if err != nil {
		return err
	}
	return item.validateID(declarations, id)
}

func (e *Editor) RenameScriptSpeaker(key int, id string) error {
	item, declarations, err := e.speakerSource(key)
	if err != nil {
		return err
	}
	if err := item.validateID(declarations, id); err != nil || id == item.ID {
		return err
	}
	head := e.Script.Lines[item.Line].ContentStart + len("@speaker")
	start, value, reference := item.idStart, id, id
	switch {
	case id == "":
		start, reference = head, item.NameReference
	case item.ID == "" && item.idStart == head:
		value = " " + id
	}
	edits := []sourceEdit{{start: start, end: item.idStart + len(item.ID), text: value}}
	for _, part := range item.parts {
		if len(item.parts) == 1 && IsSpeakerFallbackName(item.ID, part.language, part.name(e.Text)) {
			edits = append(edits, sourceEdit{start: part.valueStart, end: part.valueEnd, text: id})
		}
	}
	for _, use := range item.usage {
		if use.name == item.ID {
			edits = append(edits, sourceEdit{start: use.start, end: use.end, text: reference})
		}
	}
	// Stage references use the canonical ID. Keep display aliases, asset
	// IDs and identically named fields inside presets untouched.
	if item.ID != "" && id != "" {
		for i := range e.Script.Lines {
			for _, tag := range SourceLineTags(e.Text, e.Script.Lines, i) {
				if !strings.EqualFold(tag.Name, "portraitEnter") && !strings.EqualFold(tag.Name, "portraitExit") {
					continue
				}
				arg := parseAssetArgs(e.Text, tag, "speaker").id
				if arg.present && arg.value == item.ID {
					edits = append(edits, sourceEdit{start: arg.start, end: arg.end, text: portraitLiteral(id, arg.quote)})
				}
			}
		}
	}
	e.applyScriptSettings(edits...)
	return nil
}

// ValidSpeakerLanguage checks the tag after accepting legacy separators.
func ValidSpeakerLanguage(code string) bool {
	return validLanguage(code)
}

// RenameScriptSpeakerLanguage changes the language of a name in place.
func (e *Editor) RenameScriptSpeakerLanguage(key int, from, to string) error {
	item, _, err := e.speakerSource(key)
	if err != nil {
		return err
	}
	from, to = locale.Normalize(from), locale.Normalize(to)
	if from == to {
		return nil
	}
	if !ValidSpeakerLanguage(to) {
		return ErrSpeakerLanguage
	}
	if _, exists := item.Names[to]; exists {
		return ErrSpeakerLocaleExists
	}
	if _, exists := item.Names[from]; !exists {
		return nil
	}
	var edits []sourceEdit
	for _, part := range item.parts {
		if locale.Equal(part.language, from) {
			start := skipSpace(e.Text, part.start, part.literalStart)
			edits = append(edits, sourceEdit{start: start, end: start + len(part.language), text: to})
		}
	}
	e.applyScriptSettings(edits...)
	return nil
}

func (e *Editor) SetScriptSpeakerName(key int, language, value string) error {
	item, declarations, err := e.speakerSource(key)
	if err != nil {
		return err
	}
	if !ValidSpeakerLanguage(language) {
		return ErrSpeakerLanguage
	}
	language = locale.Normalize(language)
	value = strings.TrimSpace(value)
	if strings.ContainsAny(value, "|\r\n") {
		return ErrSpeakerName
	}
	for _, other := range declarations {
		if other.Key != key && slices.Contains(other.Aliases, value) {
			return ErrSpeakerDuplicate
		}
	}
	line := e.Script.Lines[item.Line]
	var matches []int
	fallback := -1
	for i, part := range item.parts {
		if locale.Equal(part.language, language) {
			matches = append(matches, i)
		}
		if len(item.parts) == 1 && IsSpeakerFallbackName(item.ID, part.language, part.name(e.Text)) {
			fallback = i
		}
	}
	if value == "" {
		if len(matches) == 0 || len(matches) == 1 && matches[0] == fallback {
			return nil
		}
		if len(matches) == len(item.parts) {
			if item.ID == "" {
				return ErrSpeakerNameRequired
			}
			start := skipSpace(e.Text, item.mappingStart, line.CommentStart(e.Text))
			end := trimSpaceEnd(e.Text, start, line.CommentStart(e.Text))
			e.applyScriptSettings(sourceEdit{start: start, end: end, text: speakerFallbackMapping(item.ID)})
			return nil
		}
		e.applyScriptSettings(removeSpeakerParts(e.Text, line, item.mappingStart, item.parts, matches)...)
		return nil
	}
	if len(matches) > 0 {
		part := item.parts[matches[len(matches)-1]]
		if part.name(e.Text) == value {
			return nil
		}
		e.applyScriptSettings(speakerNameValueEdit(part, value, e.Text[part.literalEnd:line.End]))
		return nil
	}
	if fallback >= 0 {
		part := item.parts[fallback]
		start := skipSpace(e.Text, part.start, part.end)
		e.applyScriptSettings(sourceEdit{start: start, end: part.literalEnd, text: language + "=" + speakerNameLiteral(value, 0, e.Text[part.literalEnd:line.End])})
		return nil
	}
	at := trimSpaceEnd(e.Text, item.mappingStart, line.CommentStart(e.Text))
	e.applyScriptSettings(sourceEdit{start: at, end: at, text: " | " + language + "=" + speakerNameLiteral(value, 0, e.Text[at:line.End])})
	return nil
}

func speakerNameValueEdit(part speakerPart, value, suffix string) sourceEdit {
	literal := speakerNameLiteral(value, part.quote, suffix)
	if part.quote != 0 && literal[0] == part.quote {
		return sourceEdit{start: part.valueStart, end: part.valueEnd, text: literal[1 : len(literal)-1]}
	}
	return sourceEdit{start: part.literalStart, end: part.literalEnd, text: literal}
}

func speakerNameLiteral(name string, quote byte, suffix string) string {
	safe := func(value string) bool {
		combined := value + suffix
		return scriptSyntaxEnd(combined, 0, len(combined)) == len(value)+scriptSyntaxEnd(suffix, 0, len(suffix))
	}
	if quote == 0 {
		// Keep simple mappings unquoted. A literal protects enclosing
		// quotes and comment markers that belong to the display name.
		start, end := literalBounds(name, 0, len(name))
		if start == 0 && end == len(name) && !strings.ContainsRune(name, '"') && safe(name) {
			return name
		}
	}
	if quote == '\'' || quote == 0 && strings.ContainsRune(name, '"') {
		// Single-quote delimiters allow the Core to read interior double
		// quotes literally when they do not obscure a following comment.
		value := "'" + name + "'"
		if unescapeName(name, '\'') == name && safe(value) {
			return value
		}
		if quote == '\'' {
			value = strings.ReplaceAll(quotedSpeakerValue(name, quote), "\"", "\\\"")
			if safe(value) {
				return value
			}
		}
	}
	return quotedSpeakerValue(name, '"')
}

func quotedSpeakerValue(value string, quote byte) string {
	q := string(quote)
	return q + strings.NewReplacer("\\", "\\\\", q, "\\"+q).Replace(value) + q
}

func (e *Editor) DeleteScriptSpeaker(key int, replacement string) error {
	item, declarations, err := e.speakerSource(key)
	if err != nil {
		return err
	}
	if replacement != "" && !slices.ContainsFunc(declarations, func(other speakerSource) bool {
		return other.Key != key && other.Reference == replacement && other.Problem == nil
	}) {
		return ErrSpeakerReadOnly
	}
	edits := []sourceEdit{e.removeSpeakerSyntaxLine(item.Line)}
	for _, child := range item.modifierLines {
		edits = append(edits, e.removeSpeakerSyntaxLine(child.index))
	}
	if replacement != "" {
		for _, use := range item.usage {
			edits = append(edits, sourceEdit{start: use.start, end: use.end, text: replacement})
		}
	}
	e.applyScriptSettings(edits...)
	return nil
}

func (e *Editor) removeSpeakerSyntaxLine(index int) sourceEdit {
	line := e.Script.Lines[index]
	comment := scriptSyntaxEnd(e.Text, line.ContentStart, line.End)
	if comment < line.End {
		return sourceEdit{start: line.ContentStart, end: comment}
	}
	start := line.Start
	if start == 0 && strings.HasPrefix(e.Text, "\ufeff") {
		start += len("\ufeff")
	}
	return sourceEdit{start: start, end: line.Next, dropID: e.SourceLineID(index)}
}

func (e *Editor) SpeakerIDSuggestion(name string, reserved []string) string {
	declarations, undeclared := e.speakerSources(true)
	base := speakerIDBase(name)
	for id, suffix := base, 2; ; id, suffix = base+strconv.Itoa(suffix), suffix+1 {
		if validateSpeakerID(declarations, 0, id) == nil && !slices.Contains(reserved, id) &&
			!slices.ContainsFunc(undeclared, func(use SpeakerUse) bool { return use.Name != name && use.Name == id }) {
			return id
		}
	}
}

func speakerIDBase(name string) string {
	// Preserve the first (common) transcription supplied by the existing
	// autocomplete dictionaries. Use the reading of a compound when known.
	var result strings.Builder
	runes := []rune(strings.ToLower(name))
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r < 128 && tagNameByte(byte(r)):
			result.WriteRune(r)
		case isKanaNameRune(r):
			start := i
			for i+1 < len(runes) && isKanaNameRune(runes[i+1]) {
				i++
			}
			for _, syllable := range kanaPronunciation(string(runes[start : i+1])) {
				spelling := syllable[0]
				if strings.HasPrefix(spelling, "cch") {
					spelling = "t" + spelling[1:]
				}
				result.WriteString(spelling)
			}
		case r == '\u8584' && i+1 < len(runes) && runes[i+1] == '\u660e':
			// In the compound meaning twilight, the first syllable is bó.
			result.WriteString("boming")
			i++
		default:
			if syllable := mandarinReadings()[r]; len(syllable.spellings) > 0 {
				result.WriteString(syllable.spellings[0])
			}
		}
	}
	if result.Len() == 0 {
		return "speaker"
	}
	return result.String()
}

func isKanaNameRune(r rune) bool {
	return unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || r == '\u30fc' || r == '\u30fb'
}

func (e *Editor) NewSpeaker() int {
	id := e.SpeakerIDSuggestion("", nil)
	index := e.insertScriptSpeakers([]string{"@speaker " + id + ": " + speakerFallbackMapping(id)})
	return e.SourceLineID(index)
}

func (e *Editor) DeclareSpeakers(additions []SpeakerAddition) error {
	declarations, _ := e.speakerSources(false)
	reserved := make(map[string]bool)
	rows := make([]string, 0, len(additions))
	for _, addition := range additions {
		addition.Name = strings.TrimSpace(addition.Name)
		if err := validateSpeakerID(declarations, 0, addition.ID); err != nil {
			return err
		}
		if !validLanguage(addition.Language) {
			return ErrSpeakerLanguage
		}
		if addition.Name == "" || strings.ContainsAny(addition.Name, "|\r\n") {
			return ErrSpeakerName
		}
		if reserved[addition.ID] || reserved[addition.Name] ||
			slices.ContainsFunc(declarations, func(item speakerSource) bool { return slices.Contains(item.Aliases, addition.Name) }) {
			return ErrSpeakerDuplicate
		}
		reserved[addition.ID], reserved[addition.Name] = true, true
		rows = append(rows, "@speaker "+addition.ID+": "+addition.Language+"="+speakerNameLiteral(addition.Name, 0, ""))
	}
	if len(rows) > 0 {
		e.insertScriptSpeakers(rows)
	}
	return nil
}

func (e *Editor) insertScriptSpeakers(rows []string) int {
	declarations, _ := e.speakerSources(false)
	lines := e.Script.Lines
	after := -1
	indent := ""
	if len(declarations) > 0 {
		last := declarations[len(declarations)-1]
		after, indent = last.LastLine, e.lineIndent(last.Line)
	} else {
		for i, line := range lines {
			if line.Kind != Header && line.Kind != LanguageDeclaration && line.Kind != Blank {
				break
			}
			if line.Kind != Blank {
				after = i
			}
		}
	}
	eol := e.eol(max(after, 0))
	insertion := indent + strings.Join(rows, eol+indent)
	if after >= 0 {
		line := lines[after]
		if line.Next == line.End {
			e.applyScriptSettings(sourceEdit{start: line.End, end: line.End, text: eol + eol + insertion})
			return after + 2
		}
		index := after + 1
		if lines[index].Kind != Blank {
			insertion = eol + insertion + eol + eol
			index++
		} else if lines[index].Next == lines[index].End {
			insertion = eol + insertion + eol
			index++
		} else {
			at := lines[index].Next
			insertion += eol
			if index+1 < len(lines) && lines[index+1].Kind != Blank {
				insertion += eol
			}
			e.applyScriptSettings(sourceEdit{start: at, end: at, text: insertion, beforeLine: true})
			return index + 1
		}
		e.applyScriptSettings(sourceEdit{start: line.Next, end: line.Next, text: insertion, beforeLine: true})
		return index
	}
	at := 0
	if strings.HasPrefix(e.Text, "\ufeff") {
		at = len("\ufeff")
	}
	if at < len(e.Text) {
		insertion += eol
		if lines[0].Kind != Blank {
			insertion += eol
		}
	}
	e.applyScriptSettings(sourceEdit{start: at, end: at, text: insertion, beforeLine: true})
	return 0
}
