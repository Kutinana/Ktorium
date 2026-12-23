package main

import (
	"strings"
	"unicode"

	ktory "ktorium"
	"ktorium/internal/locale"
)

type scriptLanguageField uint8

const (
	scriptOriginalLanguage scriptLanguageField = iota
	scriptPrimaryLanguage
	scriptSecondaryLanguage
	scriptLanguageFieldCount
)

var scriptLanguageFields = [scriptLanguageFieldCount]struct{ name, label string }{
	{"defaultLang", "scriptLanguageOriginal"},
	{"primaryLang", "scriptLanguagePrimary"},
	{"secondaryLang", "scriptLanguageSecondary"},
}

func validScriptLanguage(code string) bool {
	return !strings.EqualFold(code, "off") && ktory.ValidScriptLanguage(code)
}

func scriptLanguageLabel(code string) string {
	code = locale.Normalize(code)
	name := scriptLanguageName(code)
	if name == code || strings.EqualFold(code, "off") {
		return name
	}
	return name + " " + code
}

func (a *lab) scriptSettingsLanguages() (original string, codes []string) {
	e := a.doc.Editor
	original = e.Script.Language
	seen := make(map[string]bool)
	add := func(code string) {
		code = locale.Normalize(code)
		if code != "" && code != "off" && !seen[code] {
			seen[code] = true
			codes = append(codes, code)
		}
	}
	add(original)
	for _, code := range e.Script.Languages {
		add(code)
	}
	for _, declaration := range a.diagnostics.languages {
		add(declaration.Value)
	}
	return original, codes
}

type scriptLanguageDeclaration struct {
	line, start, end, comment int // line is a one-based physical line number.
	field                     scriptLanguageField
	value, issue              string
}

type scriptLanguageScope struct {
	line, lastHeader, body int // Zero denotes the file scope or an absent line.
	name                   string
	declarations           [scriptLanguageFieldCount][]scriptLanguageDeclaration
}

func (scope *scriptLanguageScope) value(field scriptLanguageField) string {
	declarations := scope.declarations[field]
	for index := len(declarations) - 1; index >= 0; index-- {
		if declarations[index].issue == "" {
			return declarations[index].value
		}
	}
	return ""
}

func (scope *scriptLanguageScope) hasIssue(field scriptLanguageField) bool {
	for _, declaration := range scope.declarations[field] {
		if declaration.issue != "" {
			return true
		}
	}
	return false
}

type scriptLanguageModel struct {
	file     scriptLanguageScope
	sections []scriptLanguageScope
}

func readScriptLanguageModel(e *ktory.Editor, diagnostic func(int) string) scriptLanguageModel {
	return readScriptLanguageModelText(e, e.SourceText(), diagnostic)
}

func readScriptLanguageModelText(e *ktory.Editor, text string, diagnostic func(int) string) scriptLanguageModel {
	var model scriptLanguageModel
	scope := &model.file
	fileHeader, sectionHeader := true, false
	for index, line := range e.Script.Lines {
		lineNumber := index + 1
		content := text[line.ContentStart:line.End]
		if line.Kind == ktory.Blank || line.Kind == ktory.RawContinuation || strings.HasPrefix(content, "//") {
			continue
		}
		if line.Kind == ktory.Section {
			model.sections = append(model.sections, scriptLanguageScope{line: lineNumber, name: line.Section, lastHeader: lineNumber})
			scope = &model.sections[len(model.sections)-1]
			fileHeader, sectionHeader = false, true
			continue
		}
		if scope.line != 0 && line.Indent <= e.Script.Lines[scope.line-1].Indent {
			scope, sectionHeader = &model.file, false
		}
		allowed := scope.line == 0 && fileHeader || scope.line != 0 && sectionHeader
		if declaration, ok := readScriptLanguageDeclaration(text, line, lineNumber); ok {
			if !allowed {
				declaration.issue = tr("scriptLanguageWrongLocation")
			} else {
				scope.lastHeader = lineNumber
			}
			if diagnostic != nil {
				if reason := diagnostic(lineNumber); reason != "" {
					declaration.issue = reason
				}
			}
			field := declaration.field
			scope.declarations[field] = append(scope.declarations[field], declaration)
			continue
		}
		if scope.line == 0 && fileHeader && line.Kind == ktory.Header {
			scope.lastHeader = lineNumber
			continue
		}
		if scope.body == 0 {
			scope.body = lineNumber
		}
		fileHeader, sectionHeader = false, false
	}
	return model
}

func readScriptLanguageDeclaration(text string, line ktory.Line, number int) (scriptLanguageDeclaration, bool) {
	content := text[line.ContentStart:line.End]
	marker := strings.IndexAny(content, ":=")
	if marker < 0 {
		return scriptLanguageDeclaration{}, false
	}
	key := strings.TrimRightFunc(strings.TrimPrefix(content[:marker], "@"), unicode.IsSpace)
	for field, fieldInfo := range scriptLanguageFields {
		if !strings.EqualFold(key, fieldInfo.name) {
			continue
		}
		valueSource, _, _ := strings.Cut(content[marker+1:], "//")
		value := strings.TrimSpace(valueSource)
		start := line.ContentStart + marker + 1 + len(valueSource) - len(strings.TrimLeftFunc(valueSource, unicode.IsSpace))
		declaration := scriptLanguageDeclaration{line: number, field: scriptLanguageField(field), value: value,
			start: start, end: start + len(value), comment: line.ContentStart + marker + 1 + len(valueSource)}
		if !ktory.ValidLanguageDeclarationValue(value) {
			declaration.issue = tr("scriptLanguageInvalidValue")
		} else if declaration.field != scriptSecondaryLanguage && strings.EqualFold(value, "off") {
			declaration.issue = tr("scriptLanguageInvalidOff")
		}
		return declaration, true
	}
	return scriptLanguageDeclaration{}, false
}

func (scope *scriptLanguageScope) write(e *ktory.Editor, field scriptLanguageField, value string) bool {
	return scope.writeText(e, e.SourceText(), field, value)
}

func (scope *scriptLanguageScope) writeText(e *ktory.Editor, text string, field scriptLanguageField, value string) bool {
	value = locale.Normalize(value)
	if scope.hasIssue(field) || value != "" && !(field == scriptSecondaryLanguage && value == "off") && !validScriptLanguage(value) {
		return false
	}
	existing := scope.declarations[field]
	if value == "" {
		var edits []ktory.ScriptSettingsEdit
		for _, declaration := range existing {
			line := e.Script.Lines[declaration.line-1]
			if declaration.comment < line.End {
				edits = append(edits, ktory.ScriptSettingsEdit{Start: line.ContentStart, End: declaration.comment})
			} else {
				start := line.Start
				if start == 0 && strings.HasPrefix(text, "\ufeff") {
					start = len("\ufeff")
				}
				edits = append(edits, ktory.ScriptSettingsEdit{Start: start, End: line.Next, DropLine: declaration.line})
			}
		}
		return e.ApplyScriptSettingsEdits(edits...)
	}
	if len(existing) != 0 {
		last := existing[len(existing)-1]
		if locale.Equal(last.value, value) {
			return false
		}
		return e.ApplyScriptSettingsEdits(ktory.ScriptSettingsEdit{Start: last.start, End: last.end, Text: value})
	}
	return e.ApplyScriptSettingsEdits(scope.insertion(e, text, field, value))
}

func (scope *scriptLanguageScope) insertion(e *ktory.Editor, text string, field scriptLanguageField, value string) ktory.ScriptSettingsEdit {
	after := scope.lastHeader
	var indent string
	if scope.line > 0 {
		line := e.Script.Lines[scope.line-1]
		child := scope.body
		if child == 0 && scope.lastHeader > scope.line {
			child = scope.lastHeader
		}
		if child > 0 {
			line = e.Script.Lines[child-1]
			indent = text[line.Start:line.ContentStart]
		} else {
			indent = strings.TrimPrefix(text[line.Start:line.ContentStart], "\ufeff") + "  "
		}
	} else if field == scriptOriginalLanguage {
		after = 0
	}
	declaration := indent + "@" + scriptLanguageFields[field].name + ": " + value
	if after == 0 {
		start := 0
		if strings.HasPrefix(text, "\ufeff") {
			start = len("\ufeff")
		}
		if start < len(text) {
			declaration += scriptLanguageEOL(e, text, 0)
		}
		return ktory.ScriptSettingsEdit{Start: start, End: start, Text: declaration, BeforeLine: true}
	}
	line := e.Script.Lines[after-1]
	eol := scriptLanguageEOL(e, text, after-1)
	if line.Next == line.End {
		return ktory.ScriptSettingsEdit{Start: line.End, End: line.End, Text: eol + declaration}
	}
	return ktory.ScriptSettingsEdit{Start: line.Next, End: line.Next, Text: declaration + eol, BeforeLine: true}
}

func scriptLanguageEOL(e *ktory.Editor, text string, index int) string {
	lines := e.Script.Lines
	for distance := 0; distance < len(lines); distance++ {
		for _, candidate := range [2]int{index - distance, index + distance} {
			if candidate >= 0 && candidate < len(lines) && lines[candidate].Next > lines[candidate].End {
				return text[lines[candidate].End:lines[candidate].Next]
			}
		}
	}
	return "\n"
}

func (a *lab) writeScriptLanguage(sectionID int, field scriptLanguageField, code string) {
	e := a.doc.Editor
	text := e.SourceText()
	model := readScriptLanguageModelText(e, text, a.scriptSettingsDiagnostic)
	scope := &model.file
	if sectionID != 0 {
		scope = nil
		for index := range model.sections {
			section := &model.sections[index]
			if e.SourceLineID(section.line-1) == sectionID {
				scope = section
				break
			}
		}
	}
	if scope != nil && scope.writeText(e, text, field, code) {
		a.ui.Invalidate()
	}
}
