package ktory

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSpeakerPhoneticCandidates(t *testing.T) {
	for _, test := range []struct {
		name    string
		locale  string
		queries []string
	}{
		{"月岛", "zh", []string{"yue", "yued", "yuedao", "yd", "YUED"}},
		{"月島", "ja", []string{"yuedao"}},
		{"吕", "zh", []string{"lu", "lv"}},
		{"吕吕", "zh", []string{"lulv", "lvlu"}},
		{"单于", "zh", []string{"chan", "chanyu", "dan", "danyu", "cy", "dy"}},
		{"曾小贤", "zh", []string{"ceng", "zeng", "cxx", "zxx"}},
		{"㐤", "zh", []string{"dan", "qiu"}},
		{"しろ", "ja", []string{"shiro", "siro", "シロ"}},
		{"シロ", "ja", []string{"しろ", "siro"}},
		{"ちづる", "ja", []string{"chi", "ti", "chizuru", "tizuru", "chiduru", "tiduru"}},
		{"つる", "ja", []string{"tsu", "tu"}},
		{"けんじ", "ja", []string{"kenji", "kennji", "kennzi"}},
		{"らっきー", "ja", []string{"rakki"}},
		{"まっちゃ", "ja", []string{"matcha", "maccha", "mattya"}},
		{"ふうしゃ", "ja", []string{"fuusha", "huusya"}},
	} {
		for _, query := range test.queries {
			t.Run(test.name+"/"+query, func(t *testing.T) {
				e := NewEditor("@speaker person: " + test.locale + "=" + test.name + "\n: 正文")
				gotoField(t, e, 1, SpeakerField, 0)
				typed(e, query)
				if len(e.Candidates) != 1 || e.Candidates[0].ID != "person" {
					t.Fatalf("candidates = %+v, want person", e.Candidates)
				}
			})
		}
	}
}

func TestSpeakerPolyphonicRanking(t *testing.T) {
	const declarations = "@speaker other: zh=单于\n" +
		"@speaker backup: zh=单月\n" +
		"@speaker insect: zh=蝉于\n" +
		"@speaker hungry: zh=馋于\n"
	for _, query := range []string{"chan", "cy"} {
		t.Run(query, func(t *testing.T) {
			e := NewEditor(declarations + ": 正文")
			gotoField(t, e, strings.Count(declarations, "\n"), SpeakerField, 0)
			typed(e, query)
			var ids []string
			for _, candidate := range e.Candidates {
				ids = append(ids, candidate.ID)
			}
			if want := []string{"insect", "hungry", "other", "backup"}; !slices.Equal(ids, want) {
				t.Fatalf("candidates = %v, want %v", ids, want)
			}
		})
	}
	e := NewEditor(declarations + ": 正文")
	gotoField(t, e, strings.Count(declarations, "\n"), SpeakerField, 0)
	typed(e, "chanyu:")
	wantText(t, e, declarations+"insect: 正文")
}

func TestSpeakerEightPolyphonicCharacters(t *testing.T) {
	const name = "单曾乐查仇解朴区"
	const query = "chanzengyuezhaqiuxiepiaoou"
	const declarations = "@speaker person: zh=" + name + "\n"
	e := NewEditor(declarations + ": 正文")
	gotoField(t, e, 1, SpeakerField, 0)
	for _, letter := range query {
		e.Type(string(letter), time.Time{})
		if len(e.Candidates) != 1 || e.Candidates[0].ID != "person" {
			t.Fatalf("typing %q gave candidates %+v", e.Text, e.Candidates)
		}
	}
	typed(e, ":")
	wantText(t, e, declarations+"person: 正文")

	start := time.Now()
	const rounds = 100
	for range rounds {
		for i := 1; i <= len(query); i++ {
			if matches := matchingSpeakers(e.Script.Speakers, query[:i]); len(matches) != 1 {
				t.Fatalf("prefix %q gave candidates %+v", query[:i], matches)
			}
		}
		if matches := matchingSpeakers(e.Script.Speakers, "czyzqxpx"); len(matches) != 0 {
			t.Fatalf("invalid initials gave candidates %+v", matches)
		}
	}
	average := time.Since(start) / time.Duration(rounds*(len(query)+1))
	t.Logf("average match time for an eight-character name: %v", average)
	if average > time.Millisecond {
		t.Fatalf("average matching time = %v, want at most 1 ms", average)
	}
}

func TestSpeakerCandidateRankAndComposition(t *testing.T) {
	const declarations = "@speaker initials: zh=四海\n" +
		"@speaker roman: ja=しろ\n" +
		"@speaker full: zh=山\n" +
		"@speaker display: en=Shore | zh=上海\n" +
		"@speaker shadow: en=Shade\n"
	const text = declarations + ": 正文"
	e := NewEditor(text)
	gotoField(t, e, strings.Count(declarations, "\n"), SpeakerField, 0)
	assertCandidates := func(want ...string) {
		t.Helper()
		var ids []string
		for _, speaker := range e.Candidates {
			ids = append(ids, speaker.ID)
		}
		if !slices.Equal(ids, want) {
			t.Fatalf("candidates = %v, want %v", ids, want)
		}
	}
	e.SetComposing("SH")
	assertCandidates("shadow", "display", "roman", "full", "initials")
	wantText(t, e, text)
	e.SetComposing("")
	assertCandidates()
	typed(e, "sh")
	assertCandidates("shadow", "display", "roman", "full", "initials")
	e.Handle(KeyInput{Key: Down, Alt: true})
	assertCandidates("initials", "roman", "full", "display", "shadow")
}

func TestSpeakerColonAcceptsOnlyCompleteReadings(t *testing.T) {
	const declarations = "@speaker yue: zh=月岛 | ja=月島\n" +
		"@speaker iro: ja=シロ\n" +
		"@speaker other: zh=吕\n" +
		"@speaker lv: zh=绿\n" +
		"@speaker actor: zh=曾小贤\n"
	for _, test := range []struct{ input, want string }{
		{"yuedao:", "yue"}, {"YUEDAO：", "yue"}, {"yd:", "yd"}, {"yued:", "yued"},
		{"shiro:", "iro"}, {"siro：", "iro"}, {"shi:", "shi"}, {"しろ:", "しろ"},
		{"lu:", "other"}, {"lv:", "lv"}, {"吕：", "other"},
		{"cengxiaoxian:", "actor"}, {"zengxiaoxian：", "actor"}, {"cxx:", "cxx"}, {"zengxiao:", "zengxiao"},
	} {
		t.Run(test.input, func(t *testing.T) {
			e := NewEditor(declarations + ": 正文")
			gotoField(t, e, strings.Count(declarations, "\n"), SpeakerField, 0)
			typed(e, test.input)
			wantText(t, e, declarations+test.want+": 正文")
			if e.Cursor.Field != BodyField || e.Candidate != -1 {
				t.Fatalf("colon left cursor at %+v with candidate %d", e.Cursor, e.Candidate)
			}
		})
	}
}
