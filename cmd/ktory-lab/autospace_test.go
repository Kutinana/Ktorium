package main

import (
	"slices"
	"testing"
)

func TestAutospaceClass(t *testing.T) {
	tests := []struct {
		class spacingClass
		runes []rune
	}{
		{spacingEastAsian, []rune{
			'用', 'あ', 'ア', 'ー', 'ㇰ', 'ｶ', 0x1B000, 0x1B132,
			0x3400, 0x4DBF, 0x4E00, 0x9FFF, 0xF900, 0xFA6D, 0xFA70, 0xFAD9,
			0x20000, 0x2A6DF, 0x2A700, 0x2B81E, 0x2B820, 0x2CEAD, 0x2CEB0, 0x2EBE0,
			0x2EBF0, 0x2EE5D, 0x2F800, 0x2FA1D, 0x30000, 0x3134A, 0x31350, 0x323B0, 0x33479,
		}},
		{spacingWestern, []rune("AZaz09éøĀſƀɏΩάЖё")},
		{spacingOther, []rune("，。！？「」（）\"'`、%#@-.・·×÷ Ａｚ１한ᄀㄱ😀\t\n\u00A0\u0301\u3099\u037E\u0482\u0661\u3005\u3007")},
		{spacingOther, []rune{
			0x33FF, 0x4DC0, 0x9FFF + 1, 0xFA6E, 0xFADA, 0x1FFFF, 0x2A6E0, 0x2B81F,
			0x2CEAE, 0x2EBE1, 0x2EE5E, 0x2FA1E, 0x3134B, 0x3347A, 0x3D000,
		}},
	}
	for _, tt := range tests {
		for _, r := range tt.runes {
			if got := autospaceClass(r); got != tt.class {
				t.Errorf("%U %q has class %v, want %v", r, r, got, tt.class)
			}
		}
	}
}

func TestAutospaceUTF16Offsets(t *testing.T) {
	got := autospaceOffsets(nil, "𠀀Kー α한Z！漢Ａ é漢", 3)
	if want := []int{5, 6, 16}; !slices.Equal(got, want) {
		t.Fatalf("boundaries = %v, want %v", got, want)
	}
}
