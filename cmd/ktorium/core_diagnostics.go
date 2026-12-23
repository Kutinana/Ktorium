package main

import (
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"ktorium/internal/preview"
	"ktorium/internal/project"
)

const coreDiagnosticDelay = 250 * time.Millisecond

type coreDiagnosticSession struct {
	open                   coreTransportFactory
	client                 *coreClient
	due                    time.Time
	issues                 []coreError
	sections               []preview.AnalysisSection
	projectLinks           map[int]project.Location
	languages              []preview.AnalysisLanguage
	errorsByLine           map[int]coreError
	invalidSections        map[int]struct{}
	undeclaredSpeakerLines map[int]struct{}
	revision               uint64
	available, complete    bool
	changed                bool
}

func (s *coreDiagnosticSession) schedule(now time.Time) {
	if s.open == nil && s.client == nil {
		return
	}
	if s.due.IsZero() && s.client != nil {
		// A source may be edited back to the previous snapshot before the next
		// request. Drop the delivered request as well as any pending result.
		s.client.resetDocument()
	}
	s.due = now.Add(coreDiagnosticDelay)
	s.issues, s.sections, s.languages = nil, nil, nil
	s.projectLinks = nil
	s.errorsByLine = nil
	s.invalidSections, s.undeclaredSpeakerLines = nil, nil
	s.complete = true
	s.changed = true
	s.revision++
}

func (s *coreDiagnosticSession) sync(c *ui.Context, a *lab) {
	if !s.due.IsZero() {
		if wait := s.due.Sub(c.Now()); wait > 0 {
			c.After(wait)
			return
		}
		if s.client == nil {
			s.client = startCoreClient(s.open, c.Services().Invalidate, a.recovery)
		}
		s.client.submit(a.withCoreProject(coreRequest{Mode: preview.AnalyzeMode, Text: a.doc.Editor.SourceText()}))
		s.due = time.Time{}
	}
	if s.client != nil {
		if reply, ok := s.client.poll(); ok {
			s.available = reply.OK && reply.Complete != nil && reply.Diagnostics != nil
			s.changed = true
			s.revision++
			if !s.available {
				return
			}
			s.complete = *reply.Complete
			s.issues, s.sections, s.languages = reply.Diagnostics, reply.Sections, reply.LanguageDeclarations
			if a.project.workspace != nil {
				root := a.project.workspace.Root()
				if file, err := a.project.workspace.Script(a.doc.Path); err == nil {
					s.projectLinks = make(map[int]project.Location)
					for _, link := range reply.ProjectDefinitions {
						if target, err := a.project.workspace.Script(link.FilePath); err == nil {
							s.projectLinks[link.Line-1] = project.Location{Path: target.Path, Line: max(0, link.TargetLine-1)}
						}
					}
					var targets = make([]string, 0)
					for _, source := range reply.ProjectFiles {
						if source.FilePath == file.Relative {
							continue
						}
						relative, err := filepath.Rel(filepath.Dir(a.doc.Path), filepath.Join(root, source.FilePath))
						if err != nil {
							continue
						}
						relative = filepath.ToSlash(relative)
						for _, name := range []string{relative, "/" + source.FilePath} {
							targets = append(targets, name)
							for _, section := range source.Sections {
								if !strings.EqualFold(section.Name, "root") {
									targets = append(targets, name+"#"+section.Name)
								}
							}
						}
					}
					a.doc.Editor.SetProjectFlowTargets(targets)
					s.issues = nil
					for _, issue := range reply.Diagnostics {
						if issue.Params.Path == "" || issue.Params.Path == file.Relative {
							s.issues = append(s.issues, issue)
						}
					}
				}
			}

			for _, issue := range s.issues {
				if issue.Line > 0 && (issue.Severity == preview.SeverityError || issue.Severity == 0) {
					if s.errorsByLine == nil {
						s.errorsByLine = make(map[int]coreError)
					}
					if _, found := s.errorsByLine[issue.Line]; !found {
						s.errorsByLine[issue.Line] = issue
					}
				}
				switch issue.Code {
				case preview.InvalidSectionName:
					if s.invalidSections == nil {
						s.invalidSections = make(map[int]struct{})
					}
					s.invalidSections[issue.Line-1] = struct{}{}
				case preview.UndeclaredSpeaker:
					if s.undeclaredSpeakerLines == nil {
						s.undeclaredSpeakerLines = make(map[int]struct{})
					}
					s.undeclaredSpeakerLines[issue.Line-1] = struct{}{}
				}
			}
		}
	}
}

func (s *coreDiagnosticSession) sectionAt(line int) (string, bool) {
	line++
	index := sort.Search(len(s.sections), func(i int) bool { return s.sections[i].StartLine > line }) - 1
	if index >= 0 && line <= s.sections[index].EndLine {
		return s.sections[index].Name, true
	}
	return "", s.sections != nil && s.available && s.complete
}
