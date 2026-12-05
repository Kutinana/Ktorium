package main

import "unicode"

type spacingClass uint8

const (
	spacingOther spacingClass = iota
	spacingEastAsian
	spacingWestern
)

func autospaceClass(r rune) spacingClass {
	switch {
	case '0' <= r && r <= '9':
		return spacingWestern
	case r < 0x80:
		if 'A' <= r && r <= 'Z' || 'a' <= r && r <= 'z' {
			return spacingWestern
		}
	case r == 'ー',
		0x3400 <= r && r <= 0x4DBF, // Extension A.
		0x4E00 <= r && r <= 0x9FFF, // Unified ideographs.
		0xF900 <= r && r <= 0xFA6D, // Compatibility ideographs.
		0xFA70 <= r && r <= 0xFAD9,
		0x20000 <= r && r <= 0x2A6DF, // Extension B.
		0x2A700 <= r && r <= 0x2B81E, // Extensions C–D.
		0x2B820 <= r && r <= 0x2CEAD, // Extension E.
		0x2CEB0 <= r && r <= 0x2EBE0, // Extension F.
		0x2EBF0 <= r && r <= 0x2EE5D, // Extension I.
		0x2F800 <= r && r <= 0x2FA1D, // Compatibility supplement.
		0x30000 <= r && r <= 0x3134A, // Extension G.
		0x31350 <= r && r <= 0x33479: // Extensions H and J (Unicode 18).
		return spacingEastAsian
	case unicode.IsLetter(r):
		if unicode.In(r, unicode.Hiragana, unicode.Katakana) {
			return spacingEastAsian
		}
		if !(0xFF21 <= r && r <= 0xFF5A) && unicode.In(r, unicode.Latin, unicode.Greek, unicode.Cyrillic) {
			return spacingWestern
		}
	}
	return spacingOther
}

// autospaceOffsets appends UTF-16 boundaries within one contiguous span of prose.
func autospaceOffsets(dst []int, value string, offset int) []int {
	prev := spacingOther
	for _, r := range value {
		next := autospaceClass(r)
		if prev != spacingOther && next != spacingOther && prev != next {
			dst = append(dst, offset)
		}
		prev = next
		offset++
		if r >= 0x10000 {
			offset++
		}
	}
	return dst
}
