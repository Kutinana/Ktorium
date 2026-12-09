package locale

import "strings"

// Normalize standardizes separators and casing without substituting language
// aliases. It also preserves the width of tags used to address source text.
func Normalize(tag string) string {
	tag = strings.ReplaceAll(strings.ToLower(tag), "_", "-")
	if !strings.Contains(tag, "-") {
		return tag
	}
	parts := strings.Split(tag, "-")
	extension := parts[0] == "x"
	var script, region bool
	for i, part := range parts[1:] {
		extension = extension || len(part) == 1
		if extension {
			break
		}
		switch {
		case !script && !region && len(part) == 4 && letters(part):
			script = true
			parts[i+1] = strings.ToUpper(part[:1]) + part[1:]
		case !region && len(part) == 2 && letters(part):
			region = true
			parts[i+1] = strings.ToUpper(part)
		case len(part) == 3 && strings.Trim(part, "0123456789") == "":
			region = true
		}
	}
	return strings.Join(parts, "-")
}

func letters(value string) bool {
	return strings.Trim(value, "abcdefghijklmnopqrstuvwxyz") == ""
}

// Primary returns the first subtag in a normalized or legacy locale.
func Primary(tag string) string {
	if i := strings.IndexAny(tag, "-_"); i >= 0 {
		tag = tag[:i]
	}
	return strings.ToLower(tag)
}

// IsTraditionalChinese recognizes script and region tags used for Traditional Chinese.
func IsTraditionalChinese(tag string) bool {
	base, rest, _ := strings.Cut(Normalize(tag), "-")
	first, _, _ := strings.Cut(rest, "-")
	return base == "zh" && (first == "Hant" || first == "TW" || first == "HK" || first == "MO")
}

// Equal compares locale spellings without conflating different subtags.
func Equal(a, b string) bool {
	return strings.EqualFold(strings.ReplaceAll(a, "_", "-"), strings.ReplaceAll(b, "_", "-"))
}

// MatchesPrimary identifies the locales Core can use as translations of the
// request before falling back to the script baseline.
func MatchesPrimary(actual, requested string) bool {
	actual, requested = Normalize(actual), Normalize(requested)
	if actual == requested {
		return true
	}
	primary, rest, hasSubtags := strings.Cut(requested, "-")
	if !hasSubtags {
		return false
	}
	if primary == "zh" {
		if IsTraditionalChinese(requested) {
			return actual == "zh-Hant"
		}
		first, _, _ := strings.Cut(rest, "-")
		if (first == "Hans" || first == "CN" || first == "SG") && actual == "zh-Hans" {
			return true
		}
	}
	return actual == primary
}
