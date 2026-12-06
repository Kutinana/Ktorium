package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
)

const (
	problemEditDelay      = 600 * time.Millisecond
	problemLineDelay      = 1500 * time.Millisecond
	problemRevealDuration = 1200 * time.Millisecond
)

type problemLevel uint8

const (
	problemError problemLevel = iota
	problemWarning
	problemHint
)

type scriptProblem struct {
	level                                       problemLevel
	line, lineID                                int
	reason, speaker, stageCategory, stageDetail string
	core                                        bool
}

type problemState struct {
	editor               *ktory.Editor
	text, path, language string
	folders              [len(stageFolders)]string
	editedAt             time.Time
	editedLine           int
	scanPending          bool
	scan                 []scriptProblem
	visible              []scriptProblem
	core                 coreError
	hiddenLine           int
	filter               problemFilter
	selected             int
	lastJump             scriptProblem
}

func (s *problemState) counts() (errors, warnings, hints int) {
	for _, p := range s.visible {
		switch p.level {
		case problemError:
			errors++
		case problemWarning:
			warnings++
		case problemHint:
			hints++
		}
	}
	return
}

func (a *lab) syncProblems(c *ui.Context) {
	e, s := a.doc.Editor, &a.problems
	line, _ := e.CursorBlock()
	now := c.Now()
	switch {
	case s.editor != e:
		*s = problemState{editor: e, text: e.Text, editedLine: -1, hiddenLine: -1, scanPending: true}
	case s.text != e.Text:
		s.text, s.editedAt, s.editedLine = e.Text, now, line.LineIndex
		s.scanPending = true
		// Old entries may point to lines changed or removed by the edit.
		s.scan, s.visible = nil, nil
		s.core = coreError{}
	}
	if line.LineIndex != s.editedLine || !now.Before(s.editedAt.Add(problemLineDelay)) {
		s.editedLine = -1
	}
	if s.editedLine >= 0 {
		c.After(s.editedAt.Add(problemLineDelay).Sub(now))
	}
	if s.path != a.doc.Path || s.folders != a.stageConfig.folderText || s.language != currentInterfaceLanguage() {
		s.path, s.folders, s.language = a.doc.Path, a.stageConfig.folderText, currentInterfaceLanguage()
		s.scanPending = true
	}
	// The stage already polls for file changes. Refresh diagnostics on that
	// same cadence while it is showing a saved script.
	if stage := a.preview.stage; stage != nil && s.path != "" && !now.Before(stage.check) {
		s.scanPending = true
	}
	scanned := false
	if s.scanPending {
		if wait := s.editedAt.Add(problemEditDelay).Sub(now); wait > 0 && !s.editedAt.IsZero() {
			c.After(wait)
			return
		}
		s.scan = scanScriptProblems(e, s.path, a.stageConfig)
		s.scanPending, scanned = false, true
	}
	issue := coreError{}
	if bar := &a.preview.errorBar; bar.active && a.preview.errorSource == e.Text &&
		bar.issue.Line > 0 && bar.issue.Line <= len(e.Script.Lines) {
		issue = bar.issue
	}
	if !scanned && s.core == issue && s.hiddenLine == s.editedLine {
		return
	}
	s.core, s.hiddenLine = issue, s.editedLine
	s.visible = s.visible[:0]
	if issue.Line > 0 && issue.Line-1 != s.hiddenLine {
		index := issue.Line - 1
		reason := issue.Message
		transfer := ktory.TransferTarget(e.Text, e.Script.Lines[index])
		var action string
		switch transfer.Kind {
		case ktory.Jump:
			action = "jump"
		case ktory.Call:
			action = "call"
		}
		// Core and the local scan can diagnose the same missing section.
		if action != "" && reason == fmt.Sprintf("Target section '=== %s ===' not found in file (referenced by %s at line %d).", transfer.Target, action, issue.Line) {
			reason = missingTransferReason(transfer)
		}
		s.visible = append(s.visible, scriptProblem{level: problemError, line: index,
			lineID: e.SourceLineID(index), reason: reason, core: true})
	}
	for _, p := range s.scan {
		if p.level != problemError || p.line != s.hiddenLine {
			s.visible = append(s.visible, p)
		}
	}
	slices.SortStableFunc(s.visible, func(a, b scriptProblem) int {
		if order := cmp.Compare(a.level, b.level); order != 0 {
			return order
		}
		return cmp.Compare(a.line, b.line)
	})
	type identity struct {
		line   int
		reason string
	}
	seen := make(map[identity]int)
	out := s.visible[:0]
	for _, p := range s.visible {
		key := identity{p.line, p.reason}
		if index, exists := seen[key]; exists {
			if p.stageCategory != "" {
				out[index].stageCategory, out[index].stageDetail = p.stageCategory, p.stageDetail
			}
			continue
		}
		seen[key] = len(out)
		out = append(out, p)
	}
	s.visible = out
}

func scanScriptProblems(e *ktory.Editor, path string, config *stageConfig) []scriptProblem {
	var problems []scriptProblem
	lines := e.Script.Lines
	sections := make(map[string]bool)
	for _, line := range lines {
		if line.Kind == ktory.Section {
			sections[strings.ToLower(line.Section)] = true
		}
	}
	base := ""
	if path != "" {
		base = filepath.Dir(path)
	}
	manifest, hasManifest := readProblemTagManifest(base)
	checkManifest := hasManifest && !tagCheckOff(e)
	type missingAsset struct {
		resource    stageResource
		line, count int
		detail      string
	}
	var missing []missingAsset
	assets := make(map[stageResource]int)
	for i, line := range lines {
		transfer := ktory.TransferTarget(e.Text, line)
		name := transfer.Target
		switch strings.ToLower(name) {
		case "", "return", "end", "break":
		default:
			if !sections[strings.ToLower(name)] {
				if reason := missingTransferReason(transfer); reason != "" {
					problems = append(problems, scriptProblem{level: problemError, line: i, reason: reason})
				}
			}
		}
		for _, tag := range ktory.SourceLineTags(e.Text, lines, i) {
			args := tag.Arguments(e.Text)
			event := stageEvent{Name: tag.Name, Positional: args.Positional, Named: args.Named}
			params, builtin := stageParams[strings.ToLower(tag.Name)]
			var reason string
			switch {
			case checkManifest:
				if decl, exists := manifest[strings.ToLower(tag.Name)]; exists {
					reason = decl.validate(args)
				}
			case !hasManifest && builtin:
				if args.Duplicate != "" {
					reason = messages().StageDuplicateArgument(args.Duplicate)
				} else if _, err := normalizeStageEvent(params, event); err != nil {
					reason = err.Error()
				}
			}
			if reason != "" {
				problems = append(problems, scriptProblem{level: problemError, line: i,
					reason: messages().ProblemTag(tag.Name, reason), stageCategory: "invalid",
					stageDetail: messages().StageInvalidTagLine(tag.Name, strconv.Itoa(i+1), reason)})
			}
			if base == "" || !builtin {
				continue
			}
			resource, ok := problemStageResource(event)
			if !ok {
				continue
			}
			if index, known := assets[resource]; known {
				if index >= 0 {
					missing[index].count++
				}
				continue
			}
			if loc := locateStageResource(base, config, resource); loc.file.path != "" {
				assets[resource] = -1
			} else {
				assets[resource] = len(missing)
				missing = append(missing, missingAsset{resource, i, 1, loc.issue})
			}
		}
	}
	for _, item := range missing {
		var reason string
		switch item.resource.kind {
		case "background":
			reason = messages().ProblemMissingBackground(item.resource.id)
		case "portrait":
			reason = messages().ProblemMissingPortrait(item.resource.id)
		case "music":
			reason = messages().ProblemMissingMusic(item.resource.id)
		case "sound":
			reason = messages().ProblemMissingSound(item.resource.id)
		}
		if item.count > 1 {
			reason = messages().ProblemOccurrences(reason, strconv.Itoa(item.count))
		}
		problems = append(problems, scriptProblem{level: problemWarning, line: item.line, reason: reason,
			stageCategory: "missing", stageDetail: item.detail})
	}
	for _, use := range e.UndeclaredSpeakers() {
		problems = append(problems, scriptProblem{level: problemHint, line: use.FirstLine, speaker: use.Name,
			reason: messages().ProblemSpeaker(use.Name, strconv.Itoa(use.Count))})
	}
	for i := range problems {
		problems[i].lineID = e.SourceLineID(problems[i].line)
	}
	return problems
}

func missingTransferReason(transfer ktory.OptionTransfer) string {
	switch transfer.Kind {
	case ktory.Jump:
		return messages().ProblemMissingJump(transfer.Target)
	case ktory.Call:
		return messages().ProblemMissingCall(transfer.Target)
	}
	return ""
}

func problemStageResource(event stageEvent) (stageResource, bool) {
	kind, parameter := "", "id"
	switch strings.ToLower(event.Name) {
	case "bg":
		kind = "background"
	case "portrait":
		kind = "portrait"
	case "playbgm":
		kind, parameter = "music", "track"
	case "playse":
		kind = "sound"
	default:
		return stageResource{}, false
	}
	value := event.Named[parameter]
	if len(event.Positional) != 0 {
		value = event.Positional[0]
	}
	id, ok := value.(string)
	return stageResource{kind, id}, ok && strings.TrimSpace(id) != "" &&
		!(strings.EqualFold(id, "none") && (kind == "background" || kind == "portrait"))
}

type problemTagDeclaration struct {
	OpenArgs bool
	Params   []problemTagParameter
}

type problemTagParameter struct {
	Name, Type           string
	Required, Positional bool
}

func readProblemTagManifest(base string) (map[string]problemTagDeclaration, bool) {
	if base == "" {
		return nil, false
	}
	data, err := os.ReadFile(filepath.Join(base, "ktory.tags.json"))
	if err != nil {
		return nil, !errors.Is(err, os.ErrNotExist)
	}
	var manifest struct {
		Tags map[string]problemTagDeclaration
	}
	if json.Unmarshal(data, &manifest) != nil {
		return nil, true
	}
	tags := make(map[string]problemTagDeclaration, len(manifest.Tags))
	for _, name := range slices.Sorted(maps.Keys(manifest.Tags)) {
		tags[strings.ToLower(name)] = manifest.Tags[name]
	}
	return tags, true
}

func tagCheckOff(e *ktory.Editor) bool {
	for _, line := range e.Script.Lines {
		switch line.Kind {
		case ktory.Blank, ktory.LanguageDeclaration:
			continue
		case ktory.Header:
			content := e.Text[line.ContentStart:line.CommentStart(e.Text)]
			key, value, _ := strings.Cut(content, ":")
			if strings.EqualFold(strings.TrimSpace(key), "@tagCheck") && strings.EqualFold(strings.TrimSpace(value), "off") {
				return true
			}
		default:
			return false
		}
	}
	return false
}

func (decl problemTagDeclaration) validate(args ktory.TagArguments) string {
	if decl.OpenArgs {
		return ""
	}
	if args.Duplicate != "" {
		return messages().StageDuplicateArgument(args.Duplicate)
	}
	values := make(map[string]any, len(decl.Params))
	params := make(map[string]bool, len(decl.Params))
	pos := 0
	for _, p := range decl.Params {
		name := strings.ToLower(p.Name)
		params[name] = true
		if p.Positional && pos < len(args.Positional) {
			values[name] = args.Positional[pos]
			pos++
		}
	}
	if pos < len(args.Positional) {
		return messages().StageExtraArguments()
	}
	for _, name := range slices.Sorted(maps.Keys(args.Named)) {
		if !params[name] {
			return messages().StageUnknownArgument(name)
		}
		if _, exists := values[name]; exists {
			return messages().StageDuplicateArgument(name)
		}
		values[name] = args.Named[name]
	}
	for _, p := range decl.Params {
		value, exists := values[strings.ToLower(p.Name)]
		if !exists {
			if p.Required {
				return messages().StageMissingArgument(p.Name)
			}
			continue
		}
		switch strings.ToLower(p.Type) {
		case "string":
			if _, ok := value.(string); !ok {
				return messages().ProblemArgumentText(p.Name)
			}
		case "number":
			if _, ok := value.(float64); !ok {
				return messages().StageArgumentNumber(p.Name)
			}
		case "boolean":
			if _, ok := value.(bool); !ok {
				return messages().ProblemArgumentBoolean(p.Name)
			}
		}
	}
	return ""
}
