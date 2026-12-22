package ktory

import (
	"slices"
	"strings"
	"testing"
)

func sampleScript(t *testing.T, name string) (string, Script) {
	t.Helper()
	text := loadSample(t, name)
	return text, Parse(text)
}

func TestSampleLineKinds(t *testing.T) {
	tests := []struct {
		name      string
		language  string
		speakers  []string
		names     []string
		positions map[Kind][]int
	}{
		{
			name:     "lab",
			language: "zh",
			speakers: []string{"yue", "shiro", "keeper"},
			names:    []string{"月岛", "白夜", "守灯人"},
			positions: map[Kind][]int{
				Header:              {1},
				LanguageDeclaration: {2},
				SpeakerDeclaration:  {3, 4, 5, 6, 7},
				Blank:               {8, 15, 47},
				Command:             {9, 10, 32, 40, 65},
				Narration:           {12, 34, 56},
				Translation:         {13, 14, 17, 18, 45, 52, 63},
				Dialogue:            {16, 20, 44, 51, 62},
				Attachment:          {30},
				Option:              {41, 48},
				OptionTranslation:   {42, 43, 49, 50},
				Jump:                {46, 53},
				Section:             {55},
			},
		},
		{
			name:     "scarborough",
			language: "ja",
			speakers: []string{"ktr", "wil"},
			names:    []string{"クトリ", "ヴィレム"},
			positions: map[Kind][]int{
				Header:              {1, 8, 9, 88, 94},
				LanguageDeclaration: {2, 92, 93},
				SpeakerDeclaration:  {3, 4, 5, 6},
				Blank:               {7, 17, 85},
				Command:             {10, 11, 12, 86, 89},
				Dialogue:            {14, 18, 22},
				Translation:         {15, 16, 96, 97, 132, 133},
				Section:             {91},
				Narration:           {95, 98, 131},
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			text, script := sampleScript(t, test.name)
			for kind, positions := range test.positions {
				for _, n := range positions {
					line := script.Lines[n-1]
					if line.Kind != kind {
						t.Errorf("line %d %q: kind = %v, want %v", n, text[line.Start:line.End], line.Kind, kind)
					}
				}
			}
			sourceLines := strings.Split(text, "\n")
			if len(script.Lines) != len(sourceLines) {
				t.Fatalf("lines = %d, want %d", len(script.Lines), len(sourceLines))
			}
			for i, line := range script.Lines {
				if line.Kind == Unknown {
					t.Errorf("line %d wasn't recognized: %q", i+1, sourceLines[i])
				}
				if got := text[line.Start:line.End]; got != strings.TrimSuffix(sourceLines[i], "\r") {
					t.Errorf("line %d source = %q, want %q", i+1, got, sourceLines[i])
				}
				if !(line.Start <= line.ContentStart && line.ContentStart <= line.BodyStart && line.BodyStart <= line.BodyEnd && line.BodyEnd <= line.End && line.End <= line.Next) {
					t.Errorf("line %d unordered ranges: %#v", i+1, line)
				}
			}
			if script.Language != test.language {
				t.Errorf("language = %q, want %q", script.Language, test.language)
			}
			var ids, names []string
			for _, speaker := range script.Speakers {
				ids = append(ids, speaker.ID)
				names = append(names, script.DisplayName(speaker.ID))
			}
			if !slices.Equal(ids, test.speakers) || !slices.Equal(names, test.names) {
				t.Errorf("declared speakers = %q (%q), want %q (%q)", ids, names, test.speakers, test.names)
			}
			if got := script.DisplayName("旅人"); got != "旅人" {
				t.Errorf("undeclared speaker = %q, want literal ID", got)
			}
		})
	}
}

func TestSampleBeatRangesAndTags(t *testing.T) {
	lab, writing := sampleScript(t, "lab")
	lyrics, japanese := sampleScript(t, "scarborough")
	tests := []struct {
		source     string
		script     Script
		n          int
		owner      int // One-based row number, zero if there is no owner.
		depth      int
		body       string
		section    string
		tags       []string
		categories []TagCategory
	}{
		{source: lab, script: writing, n: 4, owner: 3, body: ".portrait(tsukishima, left)", tags: []string{".portrait(tsukishima, left)"}, categories: []TagCategory{Visual}},
		{source: lab, script: writing, n: 9, body: `.bg(lighthouse_night).playBgm("night_sea.mp3", volume=0.4)`, tags: []string{".bg(lighthouse_night)", `.playBgm("night_sea.mp3", volume=0.4)`}, categories: []TagCategory{Visual, Audio}},
		{source: lab, script: writing, n: 20, body: "灯不能灭。今晚有船要回来。", tags: []string{".portrait(byakuya_smile, right)"}, categories: []TagCategory{Visual}},
		{source: lab, script: writing, n: 21, owner: 20, body: "灯りは消せないよ。今夜は帰ってくる船があるから。"},
		{source: lab, script: writing, n: 30, owner: 27, body: ".wait(seconds=1)", tags: []string{".wait(seconds=1)"}, categories: []TagCategory{Timing}},
		{source: lab, script: writing, n: 40, body: "choice", tags: []string{"choice"}, categories: []TagCategory{Flow}},
		{source: lab, script: writing, n: 41, depth: 1, body: "请他上来"},
		{source: lab, script: writing, n: 42, owner: 41, depth: 1, body: "上がってきてもらう"},
		{source: lab, script: writing, n: 44, depth: 2, body: "麻烦您了，我们正好需要多一盏灯。"},
		{source: lab, script: writing, n: 46, depth: 2, body: "Watch"},
		{source: lab, script: writing, n: 55, body: "Watch", section: "Watch"},
		{source: lab, script: writing, n: 56, body: "远处，一点微光从雾里浮了出来。", section: "Watch", tags: []string{".bg(lighthouse_fog)"}, categories: []TagCategory{Visual}},
		{source: lab, script: writing, n: 62, body: "嗯。是它。", section: "Watch", tags: []string{".portrait(byakuya_tears, right)", ".wait(seconds=2)"}, categories: []TagCategory{Visual, Timing}},
		{source: lyrics, script: japanese, n: 10, body: `.playBgm("Scarborough Fair.mp3", volume=0.5).clock(name="scarborough", source="music.position")`, tags: []string{`.playBgm("Scarborough Fair.mp3", volume=0.5)`, `.clock(name="scarborough", source="music.position")`}, categories: []TagCategory{Audio, Timing}},
		{source: lyrics, script: japanese, n: 86, body: ".setBgmVolume(1, seconds=1.5).next", tags: []string{".setBgmVolume(1, seconds=1.5)", ".next"}, categories: []TagCategory{Other, Timing}},
		{source: lyrics, script: japanese, n: 89, body: `.awaitTrack(name="scarboroughLyrics")`, tags: []string{`.awaitTrack(name="scarboroughLyrics")`}, categories: []TagCategory{Flow}},
		{source: lyrics, script: japanese, n: 104, body: "He once was a true love of mine.", section: "ScarboroughLyrics", tags: []string{`.at(value=37.31, clock="scarborough")`, ".duration(seconds=7.14)"}, categories: []TagCategory{Timing, Timing}},
		{source: lyrics, script: japanese, n: 106, owner: 104, body: "他曾是我真心爱过的人。", section: "ScarboroughLyrics"},
	}
	for _, test := range tests {
		line := test.script.Lines[test.n-1]
		gotBody := test.source[line.BodyStart:line.BodyEnd]
		if gotBody != test.body || line.Section != test.section || line.Owner+1 != test.owner || line.Depth != test.depth {
			t.Errorf("line %d: body %q, section %q, owner %d, depth %d; want %q, %q, %d, %d", test.n, gotBody, line.Section, line.Owner+1, line.Depth, test.body, test.section, test.owner, test.depth)
		}
		var tags []string
		var categories []TagCategory
		for _, tag := range line.Tags {
			tags = append(tags, test.source[tag.Start:tag.End])
			categories = append(categories, tag.Category)
		}
		if !slices.Equal(tags, test.tags) || !slices.Equal(categories, test.categories) {
			t.Errorf("line %d: tags = %q (%v), want %q (%v)", test.n, tags, categories, test.tags, test.categories)
		}
	}
}

func TestClassifierMixedNewlinesAndUnfinishedText(t *testing.T) {
	text := "\ufeff@tagCheck: on\r\n@speaker id: zh=中文 | ja=日本語\n" +
		"id：一 : 二 .test(\"a.)\", nested(1)).next \t\r\n" +
		"\t@zh-Hans: 译\r：三\n+ 四\n  => Home\n" +
		"bot: 终点 .unclosed(\n用户 名: 普通文字\n"
	script := Parse(text)
	wantKinds := []Kind{Header, SpeakerDeclaration, Dialogue, Translation, Narration, Option, Call, Dialogue, Unknown, Blank}
	if len(script.Lines) != len(wantKinds) {
		t.Fatalf("lines = %d, want %d", len(script.Lines), len(wantKinds))
	}
	for i, want := range wantKinds {
		if got := script.Lines[i].Kind; got != want {
			t.Errorf("line %d kind = %v, want %v", i+1, got, want)
		}
	}
	if got := script.DisplayName("id"); got != "中文" {
		t.Errorf("default Chinese name = %q", got)
	}
	line := script.Lines[2]
	if eol := text[line.End:line.Next]; eol != "\r\n" {
		t.Errorf("line terminator = %q, want CRLF", eol)
	}
	if body := text[line.BodyStart:line.BodyEnd]; body != "一 : 二" {
		t.Errorf("full-width colon body = %q", body)
	}
	if len(line.Tags) != 2 || line.Tags[0].Name != "test" || line.Tags[1].Name != "next" {
		t.Errorf("tags = %v", line.Tags)
	}
	if line := script.Lines[3]; line.Language != "zh-Hans" || line.Owner != 2 {
		t.Errorf("translation metadata = %v", line)
	}
	if line := script.Lines[3]; text[line.End:line.Next] != "\r" {
		t.Errorf("standalone CR was not preserved: %q", text[line.End:line.Next])
	}
	if line := script.Lines[7]; len(line.Tags) != 0 || text[line.BodyStart:line.BodyEnd] != "终点 .unclosed(" {
		t.Errorf("unfinished tag consumed: %v", line)
	}
	if script.WordCount != 17 {
		t.Errorf("word count = %d, want 17", script.WordCount)
	}
}

func TestTrailingTagsRequireWhitespaceAndDoNotConsumeDotWords(t *testing.T) {
	tests := []struct {
		text string
		body string
		tags []string
	}{
		{text: "id: 保存成 .txt", body: "保存成 .txt"},
		{text: "id: 文本.wait(1)", body: "文本.wait(1)"},
		{text: "id: 文本 .wait(1) 之后", body: "文本 .wait(1) 之后"},
		{text: "id: 文件名 .txt .wait(1) .next  ", body: "文件名 .txt", tags: []string{"wait", "next"}},
		{text: "id: .wait(1)", tags: []string{"wait"}},
	}
	for _, test := range tests {
		line := Parse(test.text).Lines[0]
		body := test.text[line.BodyStart:line.BodyEnd]
		var tags []string
		for _, tag := range line.Tags {
			tags = append(tags, tag.Name)
		}
		if body != test.body || !slices.Equal(tags, test.tags) {
			t.Errorf("%q: got body %q, tags %q; want body %q, tags %q", test.text, body, tags, test.body, test.tags)
		}
	}
}

func TestShorthandNarrationClassification(t *testing.T) {
	const first = "随着脚步声渐进，二人知道是守塔人上来了。"
	const second = "一盏明黄色的灯照亮二人的侧脸。"
	for _, indent := range []string{"  ", ""} {
		source := "=== LowerLadder ===\n\n" + indent + first + "\n" + indent + second
		script := Parse(source)
		wantSection, wantStart := "", -1
		if indent != "" {
			wantSection, wantStart = "LowerLadder", 0
		}
		for i, wantBody := range []string{first, second} {
			line := script.Lines[i+2]
			if !line.shorthandNarration() || line.Section != wantSection || line.SectionStart != wantStart ||
				source[line.BodyStart:line.BodyEnd] != wantBody {
				t.Fatalf("indent %q, line %d: %+v", indent, i+3, line)
			}
		}
		if script.WordCount != storyRunes(first+second) {
			t.Fatalf("word count = %d", script.WordCount)
		}
	}

	const source = "// 注释\n#.wait(1)\n=== X ===\n  你好 .wait(seconds=1)\n    @ja: こんにちは\n" +
		"    .voice(sound)\n  他说：你好\n  -> end\n#choice\n  * [继续]\n    [@ja: \"続く\"]\n" +
		"'''\n  围栏内不是独立旁白\n'''\n"
	script := Parse(source)
	want := []Kind{Header, Command, Section, Narration, Translation, Attachment, Dialogue, EndJump,
		Command, Option, OptionTranslation, Narration, RawContinuation, RawContinuation, Blank}
	for i, kind := range want {
		if got := script.Lines[i].Kind; got != kind {
			t.Errorf("line %d kind = %d, want %d", i+1, got, kind)
		}
	}
	beat := script.Lines[3]
	if source[beat.BodyStart:beat.BodyEnd] != "你好" || len(beat.Tags) != 1 || beat.Tags[0].Name != "wait" ||
		script.Lines[4].Owner != 3 || script.Lines[5].Owner != 3 {
		t.Fatalf("shorthand ranges or attachment ownership: %+v", script.Lines[3:6])
	}
	if script := Parse("defaultLang = ja\nおはよう"); !script.HasDefaultLanguage ||
		script.Language != "ja" || script.Lines[0].Kind != LanguageDeclaration || !script.Lines[1].shorthandNarration() {
		t.Fatalf("language declaration confused with shorthand: %+v", script)
	}
}

func TestParagraphLanguageDeclarationScope(t *testing.T) {
	const source = "// title\n@PRIMARYLANG = fr\n@speaker id: zh=中文 | en=English\n  .portrait(face)\n" +
		"defaultLang : ja // comment\n@secondaryLang = OfF\n: root\n" +
		"=== English ===\n  // comment\n  @DeFaUlTlAnG = EN\n\n  secondaryLANG: es\n  id: story\n" +
		"  @defaultLang: ko\n  @primaryLang: de\n  : stays English\n" +
		"=== Inherited ===\n  @primaryLang = zh\n  : inherits Japanese\n" +
		"=== Empty ===\n@defaultLang: ko\n: back to root"
	script := Parse(source)
	if script.Language != "ja" || !script.HasDefaultLanguage ||
		!slices.Equal(script.Languages, []string{"ja", "fr", "zh", "en", "es"}) {
		t.Fatalf("file languages = %q, hasDefault = %t, languages = %v", script.Language, script.HasDefaultLanguage, script.Languages)
	}
	for _, index := range []int{1, 4, 5, 9, 11, 17} {
		if got := script.Lines[index].Kind; got != LanguageDeclaration {
			t.Errorf("line %d kind = %d, want language declaration", index+1, got)
		}
	}
	for _, index := range []int{13, 14, 20} {
		if got := script.Lines[index].Kind; got == LanguageDeclaration {
			t.Errorf("misplaced language declaration on line %d was accepted", index+1)
		}
	}
	for index, locale := range map[int]string{6: "ja", 7: "en", 12: "en", 15: "en", 16: "ja", 18: "ja", 21: "ja"} {
		if got := script.Lines[index].OriginalLocale; got != locale {
			t.Errorf("line %d original language = %q, want %q", index+1, got, locale)
		}
	}
}

func TestParagraphLanguageIsUnsetWithoutADeclaration(t *testing.T) {
	for _, source := range []string{
		": root\n=== Section ===\n  @defaultLang: en\n  : story",
		": root\n=== Section ===\n  @defaultLang: en\n  : story\n    @ja: 訳",
		": root\n#choice\n  * [@fr: \"traduction\"]",
		"@primaryLang: en\n@secondaryLang: ja\n: root\n  @en: translation",
		"@speaker id: fr=Nom\n: root",
		": '''\n@defaultLang: ja\n@en: translation-looking prose\n'''\n: root",
	} {
		script := Parse(source)
		if script.Language != "" || script.HasDefaultLanguage || slices.Contains(script.Languages, "zh") {
			t.Errorf("Parse(%q) invented a file language %q, languages %v", source, script.Language, script.Languages)
		}
		for _, line := range script.Lines {
			if line.SectionStart < 0 && line.OriginalLocale != "" {
				t.Errorf("Parse(%q) invented an original language %q", source, line.OriginalLocale)
			}
		}
	}
}

func TestSpeakerDeclarationReturnsCanonicalLanguageTags(t *testing.T) {
	const source = "@defaultLang: zh-TW\n@speaker a: zh_tw=甲 | en=A"
	script := Parse(source)
	speaker, languages := parseSpeaker(source, script.Lines[1])
	if speaker.Names["zh-TW"] != "甲" || !slices.Equal(languages, []string{"zh-TW", "en"}) ||
		!slices.Equal(script.Languages, languages) {
		t.Fatalf("speaker = %+v, declaration languages = %v, script languages = %v", speaker, languages, script.Languages)
	}
}
