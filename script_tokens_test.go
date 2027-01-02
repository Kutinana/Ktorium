package ktory

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

type scriptTokenPart struct {
	text     string
	kind     ScriptTokenKind
	category TagCategory
}

func TestScriptTokenKinds(t *testing.T) {
	part := func(text string, kind ScriptTokenKind) scriptTokenPart { return scriptTokenPart{text, kind, 0} }
	plain := func(text string) scriptTokenPart { return part(text, ScriptTokenText) }
	punct := func(text string) scriptTokenPart { return part(text, ScriptTokenPunctuation) }
	keyword := func(text string) scriptTokenPart { return part(text, ScriptTokenKeyword) }
	language := func(text string) scriptTokenPart { return part(text, ScriptTokenLanguage) }
	speaker := func(text string) scriptTokenPart { return part(text, ScriptTokenSpeaker) }
	translation := func(text string) scriptTokenPart { return part(text, ScriptTokenTranslation) }
	flow := func(text string) scriptTokenPart { return part(text, ScriptTokenFlow) }
	section := func(text string) scriptTokenPart { return part(text, ScriptTokenSection) }
	comment := func(text string) scriptTokenPart { return part(text, ScriptTokenComment) }
	for _, test := range []struct {
		name, before string
		parts        []scriptTokenPart
	}{
		{"dialogue with BOM and fullwidth punctuation", "", []scriptTokenPart{
			plain("\ufeff\t "), speaker("？"), punct("："), plain(" 是谁？ "),
			{".voice", ScriptTokenTagName, Audio}, punct("("), {`"声,\"音=1)//.ogg"`, ScriptTokenArgValue, Audio}, punct(")"),
		}},
		{"narration", "", []scriptTokenPart{punct(":"), plain(" 旁白 "), comment("// 注释")}},
		{"shorthand narration", "", []scriptTokenPart{plain("  下雨了。")}},
		{"translation", ": 原文\r\n", []scriptTokenPart{
			plain("  "), language("@ja"), plain(" "), punct("："), plain(" "), translation("本文"), plain("  "), comment("// 注"),
		}},
		{"plain option", "#choice\n", []scriptTokenPart{plain("  "), keyword("*"), plain(" 继续 "), comment("// 注")}},
		{"bracket option", "#choice\n", []scriptTokenPart{
			plain("  "), keyword("+"), plain(" "), punct("["), plain("继续"), punct("]"), plain(" "), flow("=>"), plain(" "), section("Next"),
		}},
		{"inline option translations", "#choice\n", []scriptTokenPart{
			plain("  "), keyword("*"), plain(" "), punct("["), language("@zh"), punct(":"), plain(` "上楼"`), punct("]"),
			plain(" "), punct("["), language("@en"), punct(":"), plain(" '"), translation("Go upstairs"), plain("'"), punct("]"),
			plain(" "), flow("->"), plain(" "), keyword("break"),
		}},
		{"standalone option translation", "#choice\n  * [继续]\n", []scriptTokenPart{
			plain("    "), punct("["), language("@ja"), punct("："), plain(` "`), translation("続く"), plain(`"`), punct("]"),
		}},
		{"standalone plain option label", "#choice\n  +\n", []scriptTokenPart{plain("    "), punct("["), plain("继续"), punct("]")}},
		{"choice", "", []scriptTokenPart{keyword("#choice"), {".loop", ScriptTokenTagName, Other}}},
		{"named anchor", "", []scriptTokenPart{keyword("#opening"), plain(" "), comment("// opening")}},
		{"named anchor with a tag", "", []scriptTokenPart{
			keyword("#opening"), {".bg", ScriptTokenTagName, Visual}, punct("("), {"'a // b'", ScriptTokenArgValue, Visual}, punct(")"),
			plain(" "), comment("// note"),
		}},
		{"section", "", []scriptTokenPart{flow("==="), plain(" "), section("潮間帯"), plain(" "), flow("==="), plain(" "), comment("// 注")}},
		{"jump", "", []scriptTokenPart{flow("->"), plain(" "), section("Next"), plain(" "), comment("// 注")}},
		{"call", "", []scriptTokenPart{flow("=>"), plain(" "), section("Next")}},
		{"return", "", []scriptTokenPart{flow("->"), plain(" "), keyword("return"), plain(" "), comment("// 注")}},
		{"end", "", []scriptTokenPart{flow("->"), plain(" "), keyword("end")}},
		{"break", "", []scriptTokenPart{flow("->"), plain(" "), keyword("break")}},
		{"speaker declaration", "", []scriptTokenPart{
			keyword("@speaker"), plain(" "), speaker("yue"), punct("："), plain(" "), language("zh"), punct("="),
			plain(`"月岛" `), punct("|"), plain(" "), language("ja"), plain(" "), punct(":"), plain(" 月島 "), comment("// 注"),
		}},
		{"speaker modifier", "@speaker yue: zh=月岛\n", []scriptTokenPart{
			plain("  "), {".portrait", ScriptTokenTagName, Visual}, punct("("), {"face", ScriptTokenArgValue, Visual}, punct(")"),
		}},
		{"default language", "", []scriptTokenPart{keyword("@defaultLang"), punct(":"), plain(" "), language("zh")}},
		{"primary language", "", []scriptTokenPart{keyword("primaryLANG"), plain(" "), punct("="), plain(" "), language("ja")}},
		{"secondary language", "", []scriptTokenPart{keyword("@secondaryLang"), punct(":"), plain(" "), language("off")}},
		{"tag check", "", []scriptTokenPart{keyword("@tagCheck"), punct(":"), plain(" off "), comment("// 注")}},
		{"attached tag", ": 原文\n", []scriptTokenPart{
			plain("  "), {".wait", ScriptTokenTagName, Timing}, punct("("), {"seconds", ScriptTokenArgKey, Timing}, punct("="),
			{"1.5", ScriptTokenArgValue, Timing}, punct(")"), plain(" "), comment("// 注"),
		}},
		{"parameterized tag value", "", []scriptTokenPart{
			punct("#"), {".cue", ScriptTokenTagName, Other}, punct("("), {"animation", ScriptTokenArgKey, Other}, punct("="),
			{"fade", ScriptTokenArgValue, Other}, punct("("), {"from", ScriptTokenArgKey, Other}, punct("="),
			{"0.5", ScriptTokenArgValue, Other}, punct(","), plain(" "), {"标签", ScriptTokenArgKey, Other}, punct("="),
			{`"a,b)"`, ScriptTokenArgValue, Other}, punct("))"), {".next", ScriptTokenTagName, Timing},
		}},
		{"instruction", "", []scriptTokenPart{
			punct("#"), {".bg", ScriptTokenTagName, Visual}, punct("("), {"cliff", ScriptTokenArgValue, Visual}, punct(")"),
			{".bgPan", ScriptTokenTagName, Visual}, punct("("), {"down", ScriptTokenArgValue, Visual}, punct(","), plain(" "),
			{"seconds", ScriptTokenArgKey, Visual}, punct("="), {"40", ScriptTokenArgValue, Visual}, punct(")"),
			{".track", ScriptTokenTagName, Flow}, punct("("), {"'flow,=//)'", ScriptTokenArgValue, Flow}, punct(")"),
		}},
		{"comment", "", []scriptTokenPart{plain("  "), comment("// @ja: .bg(foo)")}},
		{"malformed instruction", "", []scriptTokenPart{plain(`#.wait(seconds="1)`)}},
		{"malformed argument", "", []scriptTokenPart{
			punct("#"), {".bg", ScriptTokenTagName, Visual}, punct("("), {"id", ScriptTokenArgKey, Visual}, punct("="),
			plain(`"cliff" junk`), punct(","), plain(" =3"), punct(")"),
		}},
		{"malformed dialogue tag", "", []scriptTokenPart{speaker("yue"), punct(":"), plain(" 台词 .wait(1")}},
		{"unrecognized line", "", []scriptTokenPart{plain("@?: undecided")}},
		{"blank line", "", nil},
		{"blank line with indentation", "", []scriptTokenPart{plain("  \t")}},
		{"raw text opening", "", []scriptTokenPart{speaker("yue"), punct(":"), plain(" '''原文 // 仍是原文 .bg(cliff)")}},
		{"raw text continuation", "yue: '''\n", []scriptTokenPart{plain("  @ja: // .bg(cliff)")}},
		{"raw text closing", "yue: '''\nraw\n", []scriptTokenPart{plain("  '''")}},
		{"raw text with same-line close", "", []scriptTokenPart{punct(":"), plain(" '''raw // text''' "), comment("// comment")}},
		{"raw translation opening", ": 原文\n", []scriptTokenPart{language("@ja"), punct(":"), plain(" "), translation("'''本文 // 翻訳")}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var source strings.Builder
			source.WriteString(test.before)
			for _, part := range test.parts {
				source.WriteString(part.text)
			}
			text := source.String()
			lines := Parse(text).Lines
			line := lines[len(lines)-1]
			tokens := ScriptTokens(text, line)
			checkScriptTokenCoverage(t, text, line, tokens)
			var got []scriptTokenPart
			for _, token := range tokens {
				got = append(got, scriptTokenPart{text[token.Start:token.End], token.Kind, token.Category})
			}
			if !slices.Equal(got, test.parts) {
				t.Fatalf("%q: tokens = %+v\nwant %+v", text[line.Start:line.End], got, test.parts)
			}
		})
	}
}

func TestScriptTokensCoverSamples(t *testing.T) {
	count := 0
	err := filepath.WalkDir("samples", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(path), ".ktr") {
			return nil
		}
		count++
		t.Run(path, func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			text := string(data)
			for _, line := range Parse(text).Lines {
				checkScriptTokenCoverage(t, text, line, ScriptTokens(text, line))
			}
		})
		return nil
	})
	if err != nil || count == 0 {
		t.Fatalf("walk samples: found %d scripts, error %v", count, err)
	}
}

func checkScriptTokenCoverage(t *testing.T, text string, line Line, tokens []ScriptToken) {
	t.Helper()
	at := line.Start
	for _, token := range tokens {
		if token.Start != at || token.End <= token.Start || token.End > line.End ||
			token.End < line.End && !utf8.RuneStart(text[token.End]) {
			t.Fatalf("invalid token %+v at byte %d of line %q", token, at, text[line.Start:line.End])
		}
		at = token.End
	}
	if at != line.End {
		t.Fatalf("tokens ended at %d, want %d for line %q", at, line.End, text[line.Start:line.End])
	}
}
