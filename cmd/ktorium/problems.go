package main

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/preview"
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
	level                                               problemLevel
	line, lineID, column                                int
	reason, detail, speaker, stageCategory, stageDetail string
	code                                                preview.DiagnosticCode
	target                                              string
	core, structure, legacyChinese                      bool
}

type problemState struct {
	editor                 *ktory.Editor
	textRevision           uint64
	language               string
	project                projectContext
	symbols                *project.Symbols
	folderRevision         uint64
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
	e, s, diagnostics := a.doc.Editor, &a.problems, &a.diagnostics
	line, _ := e.CursorBlock()
	now := c.Now()
	sourceChanged := s.editor != e || s.textRevision != e.TextRevision()
	switch {
	case s.editor != e:
		*s = problemState{editor: e, textRevision: e.TextRevision(), editedLine: -1, hiddenLine: -1, scanPending: true}
	case sourceChanged:
		s.textRevision, s.editedAt, s.editedLine = e.TextRevision(), now, line.LineIndex
		s.scanPending = true
		// Source line IDs from the previous text no longer describe this revision.
		s.scan, s.visible = nil, nil
		s.totals, s.stageIssues = [3]int{}, s.stageIssues[:0]
		s.core = coreError{}
	}
	workspace, language := a.projectContext(), currentInterfaceLanguage()
	languageChanged := s.language != language
	if sourceChanged || s.project != workspace || s.symbols != a.project.symbols {
		diagnostics.schedule(now)
		s.symbols = a.project.symbols
	}
	diagnostics.sync(c, a)
	showAll := a.settingsPage.open && a.settingsPage.category == "problems"
	if showAll || s.forceScan || line.LineIndex != s.editedLine || !now.Before(s.editedAt.Add(problemLineDelay)) {
		s.editedLine = -1
	}
	if s.editedLine >= 0 {
		c.After(s.editedAt.Add(problemLineDelay).Sub(now))
	}
	if s.project != workspace || s.folderRevision != a.stageConfig.folderRevision || languageChanged {
		s.project, s.folderRevision, s.language = workspace, a.stageConfig.folderRevision, language
		s.scanPending = true
	}
	a.drainAssetScan(now)
	base := workspace.root()
	// The stage already polls for file changes. Refresh local assets on the
	// same cadence while it is showing a saved script without blocking the UI.
	debouncing := !s.editedAt.IsZero() && !s.forceScan && s.editedAt.Add(problemEditDelay).After(now)
	if stage := a.preview.stage; stage != nil && base != "" && !now.Before(stage.check) && !debouncing {
		if !a.assetBrowser.referencesFresh(e, base, a.stageConfig, now) {
			a.startAssetScan(e, base, a.stageConfig, false)
		}
	}
	scanned := false
	if s.scanPending {
		if wait := s.editedAt.Add(problemEditDelay).Sub(now); wait > 0 && !s.editedAt.IsZero() && !s.forceScan {
			c.After(wait)
		} else {
			var assets []scriptAssetReference
			if base != "" {
				if a.assetBrowser.matchesReferences(e, base, a.stageConfig) {
					assets = a.assetBrowser.references.assets
				}
				if !a.assetBrowser.referencesFresh(e, base, a.stageConfig, now) {
					a.startAssetScan(e, base, a.stageConfig, false)
				}
			}
			s.scan = scanScriptProblemsWithAssets(e, workspace, assets)
			s.scanPending, s.forceScan, scanned = false, false, true
		}
	}
	runtimeIssue := coreError{}
	bar := &a.preview.errorBar
	if bar.active && e.TextEquals(a.preview.errorSource) && bar.issue.Code == preview.RuntimeError {
		runtimeIssue = bar.issue
	}
	if !scanned && !languageChanged && !diagnostics.changed && s.core == runtimeIssue && s.hiddenLine == s.editedLine {
		return
	}
	s.core, s.hiddenLine = runtimeIssue, s.editedLine
	diagnostics.changed = false
	s.visible = s.visible[:0]
	// Static diagnostics come from this source's analysis response. Preview
	// errors enter this list only when they were produced during execution.
	for _, diagnostic := range diagnostics.issues {
		s.appendCoreProblem(diagnostic)
	}
	s.appendCoreProblem(runtimeIssue)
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
	s.totals, s.stageIssues = [3]int{}, s.stageIssues[:0]
	for _, p := range s.visible {
		s.totals[p.level]++
		if p.stageCategory != "" {
			s.stageIssues = append(s.stageIssues, stageIssue{Category: p.stageCategory, Detail: p.stageDetail})
		}
	}
}

func (s *problemState) appendCoreProblem(issue coreError) {
	index := issue.Line - 1
	if index < 0 || index >= len(s.editor.Script.Lines) {
		return
	}
	level := problemError
	switch issue.Severity {
	case preview.SeverityWarning:
		level = problemWarning
	case preview.SeverityInformation, preview.SeverityHint:
		level = problemHint
	}
	if level == problemError && index == s.hiddenLine {
		return
	}
	problem := scriptProblem{level: level, line: index, lineID: s.editor.SourceLineID(index), column: issue.Column,
		reason: coreDiagnosticMessage(issue), core: true, code: issue.Code, target: issue.Params.Target}
	switch issue.Code {
	case preview.UndeclaredSpeaker:
		problem.speaker = issue.Params.Target
	case preview.DuplicateSection, preview.UnreachableSection:
		problem.structure = true
	case preview.SyntaxError:
		problem.detail = issue.Message
	}
	s.visible = append(s.visible, problem)
}

func scanScriptProblems(e *ktory.Editor, path string, config *stageConfig) []scriptProblem {
	project := projectContext{documentPath: path}
	return scanScriptProblemsWithAssets(e, project, collectScriptReferences(e, project.root(), config).assets)
}

func scanScriptProblemsWithAssets(e *ktory.Editor, workspace projectContext, assets []scriptAssetReference) []scriptProblem {
	source := e.SourceText()
	var problems []scriptProblem
	lines := e.Script.Lines
	manifest, hasManifest := readProblemTagManifest(workspace.tagManifestPath())
	checkManifest := hasManifest && !tagCheckOff(e)

	// Group legacy references so a long bilingual script still has one
	// actionable reminder, anchored to its first affected source line.
	legacyLine, legacyCount := -1, 0
	for i := range lines {
		if lines[i].UsesLegacyChinese(source) {
			if legacyLine < 0 {
				legacyLine = i
			}
			legacyCount++
		}
		for name, args := range ktory.SourceLineArguments(source, lines, i) {
			decl, exists := manifest[strings.ToLower(name)]
			var reason string
			// D26 syntax applies even to open or undeclared project tags.
			switch {
			case args.Malformed:
				reason = messages().ProblemArgumentMalformed()
			case args.NonFinite:
				reason = messages().ProblemArgumentFinite()
			case args.TooDeep:
				reason = messages().ProblemArgumentDepth()
			case args.NestedDuplicate != "":
				reason = messages().StageDuplicateArgument(args.NestedDuplicate)
			case checkManifest && exists && !decl.standardAnimation:
				reason = decl.validate(args)
			case !hasManifest || checkManifest && decl.standardAnimation:
				params, builtin := stage.Parameters(name)
				if !builtin {
					continue
				}
				event := stageEvent{Name: name, Positional: args.Positional, Named: args.Named}
				if args.Duplicate != "" {
					reason = messages().StageDuplicateArgument(args.Duplicate)
				} else if _, err := stage.NormalizeEvent(params, event); err != nil {
					reason = err.Error()
				}
			}
			if reason != "" {
				problems = append(problems, scriptProblem{level: problemError, line: i,
					reason: messages().ProblemTag(name, reason), stageCategory: "invalid",
					stageDetail: messages().StageInvalidTagLine(name, strconv.Itoa(i+1), reason)})
			}
		}
	}
	if legacyLine >= 0 {
		reason := tr("problemLegacyChinese")
		if legacyCount > 1 {
			reason = messages().ProblemOccurrences(reason, legacyCount)
		}
		problems = append(problems, scriptProblem{level: problemWarning, line: legacyLine, reason: reason, legacyChinese: true})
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
	for i := range problems {
		problems[i].lineID = e.SourceLineID(problems[i].line)
	}
	return problems
}

func problemStageResource(event stageEvent) (stageResource, bool) {
	kind, parameter := "", "id"
	switch strings.ToLower(event.Name) {
	case "bg":
		kind = "background"
	case "cg":
		kind = "cg"
	case "portrait", "portraitenter":
		kind = "portrait"
	case "playbgm":
		kind, parameter = "music", "track"
	case "playse":
		kind = "sound"
	case "playambience":
		kind, parameter = "ambience", "track"
	case "voice":
		kind = "voice"
	default:
		return stageResource{}, false
	}
	value := event.Named[parameter]
	// portraitEnter's first positional argument is a speaker, not a resource.
	if len(event.Positional) != 0 && !strings.EqualFold(event.Name, "portraitEnter") {
		value = event.Positional[0]
	}
	id, ok := value.(string)
	return stageResource{kind, id}, ok && strings.TrimSpace(id) != "" &&
		!(strings.EqualFold(id, "none") && (kind == "background" || kind == "portrait" || kind == "cg"))
}

type problemTagDeclaration struct {
	standardAnimation bool
	OpenArgs          bool
	Params            []problemTagParameter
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
		// A generated manifest declares animation as any. Retain preset
		// validation for the standard signature, respecting project overrides.
		if def, ok := (stage.Catalog{}).Lookup(field.name); ok && !decl.OpenArgs {
			decl.standardAnimation = slices.ContainsFunc(def.Params, func(p stage.TagParam) bool { return p.Name == "animation" }) &&
				slices.EqualFunc(decl.Params, def.Params, func(p problemTagParameter, standard stage.TagParam) bool {
					return strings.EqualFold(p.Name, standard.Name) && p.Type == standard.Type &&
						p.Required == standard.Required && p.Positional == standard.Positional
				})
		}
		tags[strings.ToLower(field.name)] = decl
	}
	return tags, true
}

func tagCheckOff(e *ktory.Editor) bool {
	line, _, _ := tagCheckOffRange(e)
	return line >= 0
}

func tagCheckOffRange(e *ktory.Editor) (int, int, int) {
	source := e.SourceText()
	for index, line := range e.Script.Lines {
		switch line.Kind {
		case ktory.Blank, ktory.LanguageDeclaration:
			continue
		case ktory.Header:
			content := source[line.ContentStart:line.CommentStart(source)]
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
		case "parameterized":
			if _, ok := value.(map[string]any); !ok {
				return messages().ProblemArgumentParameterized(p.Name)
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
