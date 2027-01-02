package preview

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	ktory "ktorium"
	"ktorium/internal/project"
)

func TestWASMMatchesNativeCore(t *testing.T) {
	host := nativePreviewPath(t)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	native := openNativePreview(t, ctx, host)
	defer native.close(t)
	transport, err := OpenWASM(ctx, loadTestWASM(t), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer transport.Close()
	wasm := transport.(*wasmCoreTransport)

	compared := 0
	compare := func(label string, request []byte) []byte {
		t.Helper()
		nativeReply, err := native.exchange(request)
		if err != nil {
			t.Fatalf("%s: native reply: %v", label, err)
		}
		wasmReply, err := wasm.invoke(request)
		if err != nil {
			t.Fatalf("%s: WASM reply: %v", label, err)
		}
		if !bytes.Equal(wasmReply, nativeReply) {
			offset := 0
			for offset < min(len(wasmReply), len(nativeReply)) && wasmReply[offset] == nativeReply[offset] {
				offset++
			}
			t.Fatalf("%s: reply differs at byte %d\nWASM:   %.120q\nNative: %.120q",
				label, offset, wasmReply[offset:], nativeReply[offset:])
		}
		compared++
		return nativeReply
	}

	wireCases := []string{
		"", " \t", "null", "{}", "{", "[]", "true", `"text"`, "123", "{}{}",
		`{"id"}`, `{"id":1,}`, `{"id":1e1000}`, `{"id":1.0}`, `{"id":"1"}`,
		`{"text":""}`, `{"text":null,"id":7}`, `{"text":true}`, `{"Text":": wrong case"}`,
		`{"text":": old","text":": new","id":1,"id":2}`,
		`{"text":"@speaker saki: zh=祥子\nsaki: Original\n  @en: Translation","targetLine":2,"locale":null,"secondaryLocale":"en"}`,
		`{"text":"#choice\n  * [Original]\n    : Next","locale":null}`,
		`{"text":"@defaultLang: zh\n=== Hall ===\n  @defaultLang: ja\n  : 原文\n    @zh: 翻译","entryBlock":"Hall","targetLine":4,"secondaryLocale":"zh"}`,
		`{"mode":"web-export","text":": Original\n  @en: Translation"}`,
		`{"text":"@speaker a: en=Actor\n  .portrait(actor, left)\n#.portraitEnter(a, animation=fade(from=0.5))\na: Hi","targetLine":4}`,
		`{"mode":"web-export","text":"#.cue(point(1,2), animation=slide(from=left), label=\"fade()\")"}`,
		`{"mode":"analyze","text":"#.cue(a=1 b=2, p=fade())"}`,
		`{"mode":"analyze","text":"#.cue(p=fade(), a=1 b=2)"}`,
		`{"text":"\uD800"}`, `{"text":"\uDC00"}`, `{"text":": \uD83D\uDE00"}`, `{"text":": \\uD800"}`, `{"text":": \uFFFD"}`, "{\"text\":\": \xff\"}",
		`{"text":": hi .wait(2.9802322387695312e-8)","targetLine":1}`,
		`{"text":": hi .wait(4.1045368012983762e-289)","targetLine":1}`,
		`{"text":"#.bg(2.9802322387695312e-8)","targetLine":1}`,
		`{"text":"#.bg(-2.9802322387695312e-8)","targetLine":1}`,
		`{"text":"#.bg(4.1045368012983762e-289)","targetLine":1}`,
		`{"text":"#.bg(-4.1045368012983762e-289)","targetLine":1}`,
		`{"choicePath":[null]}`, `{"choicePath":[2147483648]}`, `{"choicePath":[1,}`,
		`{"targetLine":2147483648}`, `{"targetLine":null}`, `{"extraSteps":{}}`,
		`{"entryBlock":[]}`, `{"secondaryLocale":3}`,
		`{"text":"","id":-9223372036854775809}`, `{"text":"","id":-9223372036854775808}`,
		`{"text":"","id":9223372036854775807}`, `{"text":"","id":9223372036854775808}`,
		`{"text":"","id":18446744073709551615}`, `{"text":"","id":18446744073709551616}`,
		`{"text":": x","targetLine":-1,"extraSteps":-3,"choicePath":null}`,
		"{\"text\":\": CRLF\"}\r",
		// Session document cache: miss, invalid docVersion, cached cursor moves, edits, stale miss, legacy null text.
		`{"id":100,"docVersion":1,"targetLine":1}`,
		`{"id":101,"docVersion":"1","targetLine":1}`,
		`{"id":102,"docVersion":-1,"targetLine":1}`,
		`{"id":103,"docVersion":1,"text":"@defaultLang: zh\n@speaker alice: zh=爱丽丝 | en=Alice\n=== Intro ===\n  alice: 第一句\n    @en: First\n  alice: 第二句\n    @en: Second","entryBlock":"Intro","targetLine":4,"secondaryLocale":"en"}`,
		`{"id":104,"docVersion":1,"entryBlock":"Intro","targetLine":6,"secondaryLocale":"en"}`,
		`{"id":105,"docVersion":1,"entryBlock":"Intro","targetLine":4,"locale":"en"}`,
		`{"id":106,"docVersion":2,"text":"@defaultLang: en\n: Edited line","targetLine":2}`,
		`{"id":107,"docVersion":2,"targetLine":2}`,
		`{"id":108,"docVersion":1,"targetLine":2}`,
		`{"id":109,"docVersion":3,"text":"=== bad name ===\n  : Hi","targetLine":1}`,
		`{"id":110,"docVersion":3,"targetLine":2}`,
		`{"id":111,"text":null}`,
	}
	for _, wire := range wireCases {
		compare(fmt.Sprintf("wire %q", wire), []byte(wire+"\n"))
	}

	diagnosticCases := []struct {
		source string
		code   DiagnosticCode
		params ErrorParams
	}{
		{"-> Absent", MissingSection, ErrorParams{Target: "Absent", Action: "jump", Line: 1}},
		{": Opening\n=> Absent", MissingSection, ErrorParams{Target: "Absent", Action: "call", Line: 2}},
		{"=== Name ===\n  : first\n=== name ===\n  : second", DuplicateSection, ErrorParams{Target: "name", Line: 3, RelatedLine: 1}},
		{"=== Name with spaces ===\n  : First", InvalidSectionName, ErrorParams{Target: "Name with spaces", Line: 1}},
		{": '''\nunterminated", SyntaxError, ErrorParams{Line: 1}},
	}
	for _, test := range diagnosticCases {
		for _, mode := range []string{"", AnalyzeMode} {
			wire, err := marshalRequest(Request{ID: uint64(compared + 1), Text: test.source, Mode: mode, TargetLine: 1})
			if err != nil {
				t.Fatal(err)
			}
			data := compare(fmt.Sprintf("%q mode %q", test.source, mode), wire)
			var reply Reply
			if err := json.Unmarshal(data, &reply); err != nil {
				t.Fatal(err)
			}
			issue := reply.Error
			if mode == AnalyzeMode {
				if !reply.OK || reply.Complete == nil || reply.Error != nil || reply.Stage != nil {
					t.Fatalf("%q: expected an analysis reply, got %s", test.source, data)
				}
				for i := range reply.Diagnostics {
					if reply.Diagnostics[i].Severity == SeverityError {
						if issue != nil {
							t.Fatalf("%q: expected one analysis error, got %s", test.source, data)
						}
						issue = &reply.Diagnostics[i]
					}
				}
			}
			if issue == nil || issue.Code != test.code || issue.Params != test.params || issue.Line != test.params.Line || issue.Message == "" {
				t.Fatalf("%q mode %q: want %s %+v, got %s", test.source, mode, test.code, test.params, data)
			}
		}
	}
	projectStart := compared
	projectCases := []struct {
		name    string
		request Request
		code    DiagnosticCode
		target  string
		action  string
		line    int
		path    string
		related int
		speaker string
	}{
		{
			name: "shared speaker and defaults",
			request: Request{
				Text: "\ufeff@defaultLang: zh\r\nyue: Hello", TargetLine: 2, Locale: new("en"),
				SharedSpeakers: []project.SharedSpeakerSource{{
					Source: "@speaker yue: zh=月岛 | en=Moon\r\n  .portrait(yue)", Path: "cast.ktr", Line: 4,
				}},
			},
			line: 2, speaker: "Moon",
		},
		{
			name: "project jump",
			request: Request{
				Text: "\ufeff-> Finale\r\n: after", TargetLine: 2,
				ExternalSections: []project.ExternalSection{{Name: "finale", Path: "scenes/终.ktr", Line: 7}},
			},
			code: ExternalSection, target: "Finale", action: "jump", line: 1, path: "scenes/终.ktr", related: 7,
		},
		{
			name: "project call",
			request: Request{
				Text: "=> Finale\r\n: after", TargetLine: 2,
				ExternalSections: []project.ExternalSection{{Name: "finale", Path: "scenes/终.ktr", Line: 7}},
			},
			code: ExternalSection, target: "Finale", action: "call", line: 1, path: "scenes/终.ktr", related: 7,
		},
		{
			name: "ambiguous project section",
			request: Request{Text: "=> Finale\n: after", TargetLine: 2, ExternalSections: []project.ExternalSection{
				{Name: "Finale", Path: "scenes/a.ktr", Line: 2}, {Name: "FINALE", Path: "scenes/b.ktr", Line: 4},
			}},
			code: AmbiguousSection, target: "Finale", action: "call", line: 1,
		},
		{
			name: "local section wins",
			request: Request{Text: "=> Finale\n=== Finale ===\n  : Local", EntryBlock: new("Finale"), TargetLine: 3,
				ExternalSections: []project.ExternalSection{
					{Name: "Finale", Path: "scenes/a.ktr", Line: 2}, {Name: "FINALE", Path: "scenes/b.ktr", Line: 4},
				},
			},
			line: 3,
		},
		{
			name: "ambiguous shared speaker",
			request: Request{Text: "Moon: Hello", TargetLine: 1, SharedSpeakers: []project.SharedSpeakerSource{
				{Source: "@speaker a: en=Moon", Path: "a.ktr", Line: 2},
				{Source: "@speaker b: en=Moon", Path: "b.ktr", Line: 4},
			}},
			code: AmbiguousSpeaker, target: "Moon", line: 1,
		},
	}
	for _, test := range projectCases {
		for _, mode := range []string{"", AnalyzeMode} {
			req := test.request
			req.Mode, req.ID, req.Project = mode, uint64(compared+1), true
			wire, err := marshalRequest(req)
			if err != nil {
				t.Fatal(err)
			}
			label := fmt.Sprintf("%s mode %q", test.name, mode)
			data := compare(label, wire)
			var reply Reply
			if err := json.Unmarshal(data, &reply); err != nil {
				t.Fatal(err)
			}
			issue := reply.Error
			if mode == AnalyzeMode {
				if !reply.OK || reply.Complete == nil || !*reply.Complete || reply.Diagnostics == nil {
					t.Fatalf("%s: incomplete analysis: %s", label, data)
				}
				for _, diagnostic := range reply.Diagnostics {
					if diagnostic.Code == test.code || diagnostic.Severity == SeverityError ||
						diagnostic.Code == UndeclaredSpeaker || diagnostic.Code == ExternalSection {
						issue = &diagnostic
						break
					}
				}
			}
			if test.code == "" {
				if !reply.OK || issue != nil {
					t.Fatalf("%s: project context did not resolve: %s", label, data)
				}
				if mode == "" {
					if len(reply.Items) == 0 || reply.Items[0].LineNumber != test.line ||
						test.speaker != "" && (reply.Items[0].SpeakerName == nil || *reply.Items[0].SpeakerName != test.speaker ||
							reply.Stage == nil || len(reply.Stage.Events) != 1 || reply.Stage.Events[0].Name != "portrait") {
						t.Fatalf("%s: active line or shared speaker default changed: %s", label, data)
					}
				} else if test.speaker != "" {
					if len(reply.SharedSpeakers) != 1 || reply.SharedSpeakers[0].Path != "cast.ktr" ||
						reply.SharedSpeakers[0].Line != 4 || reply.SharedSpeakers[0].ID != "yue" ||
						reply.SharedSpeakers[0].Names["en"] != test.speaker {
						t.Fatalf("%s: shared speaker symbol omitted its origin: %s", label, data)
					}
				}
				continue
			}
			if issue == nil || issue.Code != test.code || issue.Line != test.line || issue.Params.Target != test.target ||
				issue.Params.Action != test.action || issue.Params.Path != test.path || issue.Params.RelatedLine != test.related {
				t.Fatalf("%s: wrong project diagnostic: %s", label, data)
			}
		}
	}
	previewStart := compared

	lineCount := 0
	compareScript := func(name, source string) {
		t.Helper()
		script := ktory.Parse(source)
		options := []int{}
		for i, line := range script.Lines {
			if line.Kind == ktory.Option {
				options = append(options, i+1)
			}
		}
		reversed := slices.Clone(options)
		slices.Reverse(reversed)
		if len(reversed) > 0 {
			reversed = append(reversed, reversed[0])
		}
		variants := []struct {
			path              []int
			locale, secondary *string
			extraSteps        int
		}{
			{[]int{}, nil, nil, 0},
			{options, new("zh"), new("ja"), 1},
			{reversed, new("en"), new("zh"), 3},
			{[]int{}, new("missing"), new("missing"), 5},
		}
		// Cover every source line, including text, choices, options, and directives.
		for i := range script.Lines {
			req := previewAtSourceLine(source, script, i)
			lineCount++
			for j, variant := range variants {
				req.ID = uint64(compared + 1)
				req.ChoicePath = variant.path
				req.Locale = variant.locale
				req.SecondaryLocale = variant.secondary
				req.ExtraSteps = variant.extraSteps
				wire, err := marshalRequest(req)
				if err != nil {
					t.Fatal(err)
				}
				compare(fmt.Sprintf("%s:%d variant %d", name, i+1, j), wire)
			}
		}
	}

	files := 0
	for _, dir := range []string{"samples", "testdata"} {
		err := filepath.WalkDir(filepath.Join("..", "..", dir), func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			// The large synthetic fixtures measure editor performance. Checking every
			// line against both cores would turn those fixtures into quadratic tests.
			if entry.IsDir() && dir == "testdata" && path == filepath.Join("..", "..", dir, "benchmarks") {
				return filepath.SkipDir
			}
			if !entry.IsDir() && filepath.Ext(path) == ".ktr" {
				source, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				compareScript(path, string(source))
				files++
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if files == 0 {
		t.Fatal("no .ktr fixtures found")
	}
	compareScript("loop choice", loopPreviewScene)
	t.Logf("%d .ktr files and one loop-choice fixture, %d source lines, %d preview requests, %d project requests, %d structured diagnostic requests and %d wire cases, %d replies, 0 byte differences",
		files, lineCount, compared-previewStart, previewStart-projectStart, projectStart-len(wireCases), len(wireCases), compared)
}

func previewAtSourceLine(source string, script ktory.Script, index int) Request {
	req := Request{Text: source, TargetLine: index + 1, ChoicePath: []int{}}
	if section := script.Lines[index].Section; section != "" {
		req.EntryBlock = &section
	}
	return req
}

func nativePreviewPath(t testing.TB) string {
	t.Helper()
	name := "ktory-core-host"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join("..", "..", "core", "target", "release", name)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		if os.Getenv("REQUIRE_KTORY_CORE") == "1" {
			t.Fatalf("native Core host missing at %s. Run cargo build --release in core", path)
		}
		t.Skipf("native Core host missing at %s. Run cargo build --release in core", path)
	} else if err != nil {
		t.Fatal(err)
	}
	return path
}

// This test client also sends malformed wire requests to compare the two
// builds before either reply is decoded by Go.
type nativePreview struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
}

func openNativePreview(t testing.TB, ctx context.Context, host string) *nativePreview {
	t.Helper()
	cmd := exec.CommandContext(ctx, host)
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return &nativePreview{cmd, stdin, bufio.NewReader(stdout)}
}

func (p *nativePreview) exchange(request []byte) ([]byte, error) {
	if _, err := p.stdin.Write(request); err != nil {
		return nil, err
	}
	return p.stdout.ReadBytes('\n')
}

func (p *nativePreview) close(t testing.TB) {
	t.Helper()
	p.stdin.Close()
	if err := p.cmd.Wait(); err != nil {
		t.Errorf("native Core host: %v", err)
	}
}

const loopPreviewScene = "#choice.loop\n  * [第一个选项]\n    : 第一个选项的内容\n  + [第二个选项]\n    : 第二个选项的内容\n说罢，二人很快出现在了【塔底】"
