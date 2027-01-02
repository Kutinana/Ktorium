package tagdef

import (
	"strings"
	"unicode"
)

// ValueName recognizes the identifier immediately before a parameter list.
// A partially typed list can be used for completion before its ')' is present.
func ValueName(src string) string {
	if name, _, ok := strings.Cut(src, "("); ok && ValidValueName(name) {
		return name
	}
	return ""
}

// ValidValueName follows Core's BMP letter/digit identifier rules for D26.
func ValidValueName(name string) bool {
	for i, r := range name {
		if r > 0xffff || !(r == '_' || unicode.IsLetter(r) || i > 0 && unicode.IsDigit(r)) {
			return false
		}
	}
	return name != ""
}
