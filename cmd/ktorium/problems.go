package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/project"
	"ktorium/internal/stage"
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
	core, structure, invalidSection             bool
}

type problemState struct {
	editor                 *ktory.Editor
	text, language         string
	project                projectContext
	symbols                *project.Symbols
	folders                [len(stageFolders)]string
	editedAt               time.Time
	editedLine             int
	scanPending, forceScan bool
	scan                   []scriptProblem
	visible                []scriptProblem
	totals                 [3]int
	stageIssues            []stageIssue
	core                   coreError
	hiddenLine             int
	filter                 problemFilter
	selected               int
	lastJump               scriptProblem
}

func (s *problemState) counts() (errors, warnings, hints int) {
	return s.totals[problemError], s.totals[problemWarning], s.totals[problemHint]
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
		s.totals, s.stageIssues = [3]int{}, s.stageIssues[:0]
		s.core = coreError{}
	}
	if s.forceScan || line.LineIndex != s.editedLine || !now.Before(s.editedAt.Add(problemLineDelay)) {
		s.editedLine = -1
	}
	if s.editedLine >= 0 {
		c.After(s.editedAt.Add(problemLineDelay).Sub(now))
	}
	workspace, language := a.projectContext(), currentInterfaceLanguage()
	if s.project != workspace || s.symbols != a.project.symbols || s.folders != a.stageConfig.folderText || s.language != language {
		s.project, s.symbols, s.folders, s.language = workspace, a.project.symbols, a.stageConfig.folderText, language
		s.scanPending = true
	}
	// The stage already polls for file changes. Refresh diagnostics on that
	// same cadence while it is showing a saved script.
	if stage := a.preview.stage; stage != nil && workspace.root() != "" && !now.Before(stage.check) {
		s.scanPending = true
	}
	scanned := false
	if s.scanPending {
		if wait := s.editedAt.Add(problemEditDelay).Sub(now); wait > 0 && !s.editedAt.IsZero() && !s.forceScan {
			c.After(wait)
			return
		}
		a.assetBrowser.checkReferences(e, workspace.root(), a.stageConfig, now, false)
		graph := a.structure.graph
		if a.structure.editor != e || a.structure.source != e.Text || a.structure.symbols != s.symbols || a.structure.path != a.doc.Path {
			graph = buildStructureGraphInProject(e, a.doc.Path, s.symbols)
		}
		s.scan = appendStructureProblems(e, graph, scanScriptProblemsWithAssets(e, workspace, a.assetBrowser.references.assets, s.symbols))
		s.scanPending, s.forceScan, scanned = false, false, true
	}
	issue := coreError{}
	bar := &a.preview.errorBar
	bar.displayMessage = ""
	if bar.active && a.preview.errorSource == e.Text &&
		bar.issue.Line > 0 && bar.issue.Line <= len(e.Script.Lines) {
		issue = bar.issue
	}
	transfer, missingCoreTarget := missingCoreTransfer(e, issue)
	location, resolution := project.Location{}, project.Missing
	if missingCoreTarget {
		location, resolution = s.symbols.ResolveSection(a.doc.Path, transfer.Target)
		if resolution == project.Resolved && location.Path != a.doc.Path {
			bar.displayMessage = messages().ProjectPreviewExternalSection(a.relativeProjectPath(location.Path))
		}
	}
	if !scanned && s.core == issue && s.hiddenLine == s.editedLine {
		return
	}
	s.core, s.hiddenLine = issue, s.editedLine
	s.visible = s.visible[:0]
	if issue.Line > 0 && issue.Line-1 != s.hiddenLine {
		index := issue.Line - 1
		reason := issue.Message
		// Core and the local scan can diagnose the same missing section.
		showCore := true
		if missingCoreTarget {
			target := structureSectionKey(transfer.Target)
			showCore = bar.displayMessage == "" && resolution != project.Ambiguous && !slices.ContainsFunc(s.scan, func(p scriptProblem) bool {
				return p.invalidSection && structureSectionKey(e.Script.Lines[p.line].Section) == target
			})
			if showCore {
				reason = missingTransferReason(transfer)
			}
		}
		structure := false
		if strings.HasPrefix(reason, "Duplicate section '") {
			for _, p := range s.scan {
				if p.structure && p.level == problemError && p.line == index {
					reason, structure = p.reason, true
					break
				}
			}
		}
		if showCore {
			s.visible = append(s.visible, scriptProblem{level: problemError, line: index,
				lineID: e.SourceLineID(index), reason: reason, core: true, structure: structure})
		}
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
			out[index].structure = out[index].structure || p.structure
			if p.stageCategory != "" {
				out[index].stageCategory, out[index].stageDetail = p.stageCategory, p.stageDetail
			}
			continue
		}
		seen[key] = len(out)
		out = append(out, p)
	}
	s.visible = out
	s.totals, s.stageIssues = [3]int{}, s.stageIssues[:0]
	for _, p := range s.visible {
		s.totals[p.level]++
		if p.stageCategory != "" {
			s.stageIssues = append(s.stageIssues, stageIssue{Category: p.stageCategory, Detail: p.stageDetail})
		}
	}
}

func missingCoreTransfer(e *ktory.Editor, issue coreError) (ktory.OptionTransfer, bool) {
	if issue.Line <= 0 || issue.Line > len(e.Script.Lines) {
		return ktory.OptionTransfer{}, false
	}
	transfer := ktory.TransferTarget(e.Text, e.Script.Lines[issue.Line-1])
	var action string
	switch transfer.Kind {
	case ktory.Jump:
		action = "jump"
	case ktory.Call:
		action = "call"
	default:
		return transfer, false
	}
	message := strings.TrimSuffix(issue.Message, fmt.Sprintf(" (Line: %d, Column: %d)", issue.Line, issue.Column))
	return transfer, message == fmt.Sprintf("Target section '=== %s ===' not found in file (referenced by %s at line %d).", transfer.Target, action, issue.Line)
}

func scanScriptProblems(e *ktory.Editor, path string, config *stageConfig) []scriptProblem {
	project := projectContext{documentPath: path}
	return appendStructureProblems(e, buildStructureGraphForEditor(e),
		scanScriptProblemsWithAssets(e, project, collectScriptReferences(e, project.root(), config).assets, nil))
}

func appendStructureProblems(e *ktory.Editor, graph structureGraph, problems []scriptProblem) []scriptProblem {
	for _, node := range graph.Nodes {
		if node.Missing || node.Opening || node.Continuation || node.External.Path != "" {
			continue
		}
		if node.Unreachable && !graph.project {
			problems = append(problems, scriptProblem{level: problemWarning, line: node.Line, lineID: e.SourceLineID(node.Line),
				reason: messages().StructureUnreachableProblem(node.Name), structure: true})
		}
		if node.Duplicate {
			problems = append(problems, scriptProblem{level: problemError, line: node.Line, lineID: e.SourceLineID(node.Line),
				reason: messages().StructureDuplicateProblem(node.Name), structure: true})
		}
	}
	return problems
}

func scanScriptProblemsWithAssets(e *ktory.Editor, workspace projectContext, assets []scriptAssetReference, symbols *project.Symbols) []scriptProblem {
	var problems []scriptProblem
	lines := e.Script.Lines
	sections := make(map[string]bool)
	for i, line := range lines {
		if line.Kind == ktory.Section {
			sections[structureSectionKey(line.Section)] = true
			if !ktory.ValidSectionName(line.Section) {
				problems = append(problems, scriptProblem{level: problemError, line: i,
					reason: messages().ProblemInvalidSectionName(line.Section), invalidSection: true})
			}
		}
	}
	manifest, hasManifest := readProblemTagManifest(workspace.tagManifestPath())
	checkManifest := hasManifest && !tagCheckOff(e)

	for i, line := range lines {
		transfer := ktory.TransferTarget(e.Text, line)
		name := transfer.Target
		switch strings.ToLower(name) {
		case "", "return", "end", "break", "root":
		default:
			if !sections[structureSectionKey(name)] {
				reason := missingTransferReason(transfer)
				if reason != "" {
					_, resolution := symbols.ResolveSection(workspace.documentPath, name)
					switch resolution {
					case project.Resolved:
						reason = ""
					case project.Ambiguous:
						reason = messages().ProjectAmbiguousSection(name)
					}
				}
				if reason != "" {
					problems = append(problems, scriptProblem{level: problemError, line: i, reason: reason})
				}
			}
		}
		for _, tag := range ktory.SourceLineTags(e.Text, lines, i) {
			args := tag.Arguments(e.Text)
			event := stageEvent{Name: tag.Name, Positional: args.Positional, Named: args.Named}
			params, builtin := stage.Parameters(tag.Name)
			var reason string
			switch {
			case checkManifest:
				if decl, exists := manifest[strings.ToLower(tag.Name)]; exists {
					reason = decl.validate(args)
				}
			case !hasManifest && builtin:
				if args.Duplicate != "" {
					reason = messages().StageDuplicateArgument(args.Duplicate)
				} else if _, err := stage.NormalizeEvent(params, event); err != nil {
					reason = err.Error()
				}
			}
			if reason != "" {
				problems = append(problems, scriptProblem{level: problemError, line: i,
					reason: messages().ProblemTag(tag.Name, reason), stageCategory: "invalid",
					stageDetail: messages().StageInvalidTagLine(tag.Name, strconv.Itoa(i+1), reason)})
			}
		}
	}
	for _, item := range assets {
		if item.file.path != "" {
			continue
		}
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
		if len(item.lines) > 1 {
			reason = messages().ProblemOccurrences(reason, len(item.lines))
		}
		problems = append(problems, scriptProblem{level: problemWarning, line: item.lines[0], reason: reason,
			stageCategory: "missing", stageDetail: item.detail})
	}
	for _, use := range e.UndeclaredSpeakers() {
		item := scriptProblem{level: problemHint, line: use.FirstLine, speaker: use.Name,
			reason: messages().ProblemSpeaker(use.Name, use.Count)}
		_, resolution := symbols.ResolveSpeaker(workspace.documentPath, use.Name)
		switch resolution {
		case project.Resolved:
			continue
		case project.Ambiguous:
			item.level, item.reason = problemError, messages().ProjectAmbiguousSpeaker(use.Name)
		}
		problems = append(problems, item)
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

func readProblemTagManifest(path string) (map[string]problemTagDeclaration, bool) {
	file := readTagCatalog(path)
	if file.catalog == nil {
		return nil, file.err != nil
	}
	tags := make(map[string]problemTagDeclaration, len(file.catalog.tags))
	for _, field := range file.catalog.tags {
		var decl problemTagDeclaration
		_ = json.Unmarshal(field.value, &decl)
		tags[strings.ToLower(field.name)] = decl
	}
	return tags, true
}

func tagCheckOff(e *ktory.Editor) bool {
	line, _, _ := tagCheckOffRange(e)
	return line >= 0
}

func tagCheckOffRange(e *ktory.Editor) (int, int, int) {
	for index, line := range e.Script.Lines {
		switch line.Kind {
		case ktory.Blank, ktory.LanguageDeclaration:
			continue
		case ktory.Header:
			content := e.Text[line.ContentStart:line.CommentStart(e.Text)]
			key, value, found := strings.Cut(content, ":")
			if found && strings.EqualFold(strings.TrimSpace(key), "@tagCheck") && strings.EqualFold(strings.TrimSpace(value), "off") {
				start := line.ContentStart + len(key) + 1 + strings.Index(strings.ToLower(value), "off")
				return index, start, start + len("off")
			}
		default:
			return -1, 0, 0
		}
	}
	return -1, 0, 0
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
