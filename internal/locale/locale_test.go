package locale

import (
	"slices"
	"testing"
)

func TestCandidatesMatchCoreLanguageOrder(t *testing.T) {
	for _, tc := range []struct {
		tag  string
		want []string
	}{
		{"", nil},
		{"ja_JP", []string{"ja-JP", "ja"}},
		{"en", []string{"en"}},
		{"zh_tw", []string{"zh-TW", "zh-Hant"}},
		{"zh-Hant", []string{"zh-Hant"}},
		{"zh_Hant_HK", []string{"zh-Hant-HK", "zh-Hant"}},
		{"zh-CN", []string{"zh-CN", "zh-Hans", "zh"}},
		{"zh-Hans", []string{"zh-Hans", "zh"}},
		{"zh-Hans-SG", []string{"zh-Hans-SG", "zh-Hans", "zh"}},
	} {
		if got := Candidates(tc.tag); !slices.Equal(got, tc.want) {
			t.Errorf("Candidates(%q) = %q, want %q", tc.tag, got, tc.want)
		}
		for _, actual := range tc.want {
			if !MatchesPrimary(actual, tc.tag) {
				t.Errorf("expected %q to match %q", actual, tc.tag)
			}
		}
	}
	if MatchesPrimary("zh", "zh-TW") || MatchesPrimary("zh-Hans", "zh-Hant") {
		t.Fatal("Traditional Chinese may not silently match a Simplified Chinese variant")
	}
}
