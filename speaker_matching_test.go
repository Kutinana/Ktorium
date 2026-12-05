package ktory

import (
	"slices"
	"strings"
	"testing"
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
		{"しろ", "ja", []string{"shiro", "siro", "シロ"}},
		{"シロ", "ja", []string{"しろ", "siro"}},
		{"ちづる", "ja", []string{"chi", "ti", "chizuru", "tizuru", "chitsuru", "tituru"}},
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
		"@speaker lv: zh=绿\n"
	for _, test := range []struct{ input, want string }{
		{"yuedao:", "yue"}, {"YUEDAO：", "yue"}, {"yd:", "yd"}, {"yued:", "yued"},
		{"shiro:", "iro"}, {"siro：", "iro"}, {"shi:", "shi"}, {"しろ:", "しろ"},
		{"lu:", "other"}, {"lv:", "lv"}, {"吕：", "other"},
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
