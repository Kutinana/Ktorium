package ktory

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

type analysisLine struct {
	Line int
	Kind string
}

type analysisSection struct {
	Name               string
	StartLine, EndLine int
}

type analysisTransfer struct {
	Line         int
	Kind, Target string
}

type analysisSpeaker struct {
	Line  int
	ID    string
	Names map[string]string
}

type analysisLanguage struct {
	Line        int
	Name, Value string
}

type analysisTag struct {
	Line, Column, EndLine, EndColumn int
	Name                             string
}

type analysisDiagnostic struct {
	Code                   string
	Severity, Line, Column int
	Params                 struct {
		Target, Action    string
		Line, RelatedLine int
	}
}

type scriptAnalysis struct {
	Complete    bool
	Lines       []analysisLine
	Sections    []analysisSection
	Transfers   []analysisTransfer
	Speakers    []analysisSpeaker
	Languages   []analysisLanguage
	Tags        []analysisTag
	Diagnostics []analysisDiagnostic
}

type analysisFixture struct {
	diagnostics []expectedAnalysisDiagnostic
	stopAt      int // Core stops only after an unrecoverable error.
	// Disagreements on malformed lines must specify both classifications.
	lineDifferences []analysisLineDifference
	tags            []analysisTag
}

type expectedAnalysisDiagnostic struct {
	line, column, relatedLine int
	code, target, action      string
}

type analysisLineDifference struct {
	line             int
	goKind, coreKind string
	reason           string
}

func TestGoProjectionMatchesRustCore(t *testing.T) {
	host := analysisHostPath(t)
	fixtures := map[string]analysisFixture{
		"testdata/analysis/invalid-section.ktr":   {diagnostics: []expectedAnalysisDiagnostic{{line: 7, code: "invalid_section_name", target: "two words"}}},
		"testdata/analysis/duplicate-section.ktr": {diagnostics: []expectedAnalysisDiagnostic{{line: 4, relatedLine: 1, code: "duplicate_section", target: "étage"}}},
		"testdata/analysis/missing-section.ktr":   {diagnostics: []expectedAnalysisDiagnostic{{line: 4, code: "missing_section", target: "Missing", action: "call"}}},
		"testdata/analysis/orphan-decorator.ktr": {
			diagnostics: []expectedAnalysisDiagnostic{{line: 2, code: "syntax_error"}},
		},
		"testdata/analysis/multiple-errors.ktr": {diagnostics: []expectedAnalysisDiagnostic{
			{line: 2, code: "syntax_error"},
			{line: 3, code: "syntax_error"},
			{line: 4, code: "missing_section", target: "Missing", action: "jump"},
			{line: 5, code: "missing_section", target: "Elsewhere", action: "call"},
		}},
		"testdata/analysis/nested-recovery.ktr": {
			diagnostics: []expectedAnalysisDiagnostic{
				{line: 4, column: 5, code: "syntax_error"},
				{line: 5, code: "missing_section", target: "MissingInside", action: "call"},
				{line: 10, code: "missing_section", target: "MissingOutside", action: "jump"},
			},
			lineDifferences: []analysisLineDifference{
				{4, "command", "unknown", "Go lays out the orphan branch header as an editable command. Core discards it and parses the next line in the same option."},
			},
		},
		"testdata/analysis/unterminated-fence.ktr": {
			diagnostics: []expectedAnalysisDiagnostic{
				{line: 1, code: "missing_section", target: "Missing", action: "jump"},
				{line: 2, column: 6, code: "syntax_error"},
			},
			stopAt: 2,
			lineDifferences: []analysisLineDifference{
				{2, "narration", "unknown", "An unterminated literal leaves no reliable resume point. Go keeps the unfinished narration editable."},
			},
		},
		"testdata/analysis/nested-and-localized.ktr": {tags: []analysisTag{
			{7, 3, 7, 41, "portrait"},
			{13, 3, 13, 14, "wait"},
			{24, 20, 24, 28, "loop"},
			{41, 6, 41, 16, "wait"},
		}},
	}
	seen := make(map[string]bool)
	for _, directory := range []string{"samples", "testdata/benchmarks", "testdata/analysis"} {
		count := 0
		err := filepath.WalkDir(directory, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || filepath.Ext(path) != ".ktr" {
				return nil
			}
			count++
			source, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			name := filepath.ToSlash(path)
			seen[name] = true
			t.Run(name, func(t *testing.T) {
				compareScriptAnalysis(t, host, string(source), fixtures[name])
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if count == 0 {
			t.Errorf("%s contains no .ktr fixtures", directory)
		}
	}
	for name := range fixtures {
		if !seen[name] {
			t.Errorf("analysis fixture %s missing", name)
		}
	}
}

func analysisHostPath(t *testing.T) string {
	t.Helper()
	host := os.Getenv("KTORY_CORE_HOST")
	if host == "" {
		name := "ktory-core-host"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		host = filepath.Join("core", "target", "release", name)
		if _, err := os.Stat(host); os.IsNotExist(err) && os.Getenv("REQUIRE_KTORY_CORE") != "1" {
			t.Skipf("native Core host missing at %s. Run cargo build --release in core", host)
		}
	}
	if _, err := os.Stat(host); err != nil {
		t.Fatal(err)
	}
	return host
}

func compareScriptAnalysis(t *testing.T, host, source string, fixture analysisFixture) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, host, "analyze")
	cmd.Stdin = strings.NewReader(source)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("analyze: %v\n%s", err, stderr.Bytes())
	}
	var core scriptAnalysis
	if err := json.Unmarshal(output, &core); err != nil {
		t.Fatalf("decode analysis: %v", err)
	}
	if core.Complete != (fixture.stopAt == 0) {
		t.Errorf("Core complete = %t, diagnostics = %+v", core.Complete, core.Diagnostics)
	}
	checkAnalysisDiagnostics(t, core.Diagnostics, fixture)

	if fixture.stopAt != 0 && len(core.Lines) != fixture.stopAt {
		t.Fatalf("Core returned %d lines after stopping, want %d", len(core.Lines), fixture.stopAt)
	}
	goProjection := analyzeGoProjection(source, fixture.stopAt)
	for _, difference := range fixture.lineDifferences {
		i := difference.line - 1
		if i >= len(goProjection.Lines) || i >= len(core.Lines) {
			t.Fatalf("line %d missing from a source projection (%s)", difference.line, difference.reason)
		}
		goLine, coreLine := goProjection.Lines[i], core.Lines[i]
		if goLine != (analysisLine{difference.line, difference.goKind}) ||
			coreLine != (analysisLine{difference.line, difference.coreKind}) {
			t.Fatalf("unexpected classification on line %d (%s): Go %+v, Core %+v", difference.line, difference.reason, goLine, coreLine)
		}
		core.Lines[i].Kind = difference.goKind
	}
	compareAnalysisRows(t, "lines", goProjection.Lines, core.Lines)
	compareAnalysisRows(t, "sections", goProjection.Sections, core.Sections)
	compareAnalysisRows(t, "transfers", goProjection.Transfers, core.Transfers)
	compareAnalysisRows(t, "speakers", goProjection.Speakers, core.Speakers)
	compareAnalysisRows(t, "languages", goProjection.Languages, core.Languages)
	if fixture.tags != nil {
		compareAnalysisRows(t, "tag calls", fixture.tags, core.Tags)
	}
}

func checkAnalysisDiagnostics(t *testing.T, diagnostics []analysisDiagnostic, fixture analysisFixture) {
	t.Helper()
	var errors []analysisDiagnostic
	for _, diagnostic := range diagnostics {
		if diagnostic.Line <= 0 || diagnostic.Params.Line != diagnostic.Line || diagnostic.Code == "" ||
			diagnostic.Severity < 1 || diagnostic.Severity > 4 {
			t.Errorf("unstructured diagnostic: %+v", diagnostic)
		}
		if diagnostic.Severity == 1 { // ktory_core::Severity::Error
			errors = append(errors, diagnostic)
		}
	}
	want := fixture.diagnostics
	if len(errors) != len(want) {
		t.Errorf("diagnostics: got %+v, want %+v", errors, want)
		return
	}
	for i, diagnostic := range errors {
		expected := want[i]
		if diagnostic.Line != expected.line || expected.column > 0 && diagnostic.Column != expected.column ||
			diagnostic.Code != expected.code || diagnostic.Params.Target != expected.target ||
			diagnostic.Params.Action != expected.action || diagnostic.Params.RelatedLine != expected.relatedLine {
			t.Errorf("diagnostic %d: got %+v, want %+v", i, diagnostic, expected)
		}
	}
}

func compareAnalysisRows[T any](t *testing.T, label string, goRows, coreRows []T) {
	t.Helper()
	if len(goRows) != len(coreRows) {
		t.Errorf("%s count: Go %d, Core %d", label, len(goRows), len(coreRows))
	}
	differences := 0
	for i := range min(len(goRows), len(coreRows)) {
		if !reflect.DeepEqual(goRows[i], coreRows[i]) {
			t.Errorf("%s[%d]: Go %+v, Core %+v", label, i, goRows[i], coreRows[i])
			differences++
			if differences >= 8 {
				break
			}
		}
	}
}

var analysisKindNames = [...]string{
	Unknown: "unknown", Blank: "blank", Header: "header", SpeakerDeclaration: "speaker_declaration",
	Dialogue: "dialogue", Narration: "narration", Translation: "translation", Command: "command",
	Option: "option", OptionTranslation: "option_translation", Jump: "jump", Section: "section",
	Attachment: "attachment", Call: "call", Return: "return", EndJump: "end", Break: "break",
	RawContinuation: "raw_continuation", LanguageDeclaration: "language_declaration",
}

func analyzeGoProjection(source string, through int) scriptAnalysis {
	var result scriptAnalysis
	script := Parse(source)
	sectionByLine := make(map[int]int)
	for index, line := range script.Lines {
		// Parse includes the editor's empty caret row after the last terminator.
		number := index + 1
		if line.Start == len(source) || through > 0 && number > through {
			break
		}
		kind := line.Kind
		if kind == SpeakerDeclaration && line.Owner >= 0 {
			// In the speaker settings UI these lines belong to the parent row.
			kind = Attachment
		}
		result.Lines = append(result.Lines, analysisLine{number, analysisKindNames[kind]})
		switch kind {
		case Section:
			sectionByLine[index] = len(result.Sections)
			result.Sections = append(result.Sections, analysisSection{line.Section, number, number})
		case Jump, Call, Option, Return, EndJump, Break:
			transfer := TransferTarget(source, line)
			if kind == Return || kind == EndJump || kind == Break {
				transfer.Kind = kind
			}
			if transfer.Kind != Unknown {
				if transfer.Kind == Return || transfer.Kind == EndJump || transfer.Kind == Break {
					transfer.Target = ""
				}
				result.Transfers = append(result.Transfers, analysisTransfer{number, analysisKindNames[transfer.Kind], transfer.Target})
			}
		case LanguageDeclaration:
			name, _ := headerDirective(source[line.ContentStart:line.End])
			result.Languages = append(result.Languages, analysisLanguage{number, name, line.Language})
		case SpeakerDeclaration:
			speaker, _ := parseSpeaker(source, line)
			result.Speakers = append(result.Speakers, analysisSpeaker{number, speaker.ID, speaker.Names})
		}
		section := line.SectionStart
		if kind == RawContinuation && line.Owner >= 0 {
			section = script.Lines[line.Owner].SectionStart
		}
		if sectionIndex, ok := sectionByLine[section]; ok {
			result.Sections[sectionIndex].EndLine = number
		}
	}
	return result
}
