package ktory

import (
	_ "embed"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

//go:embed data/pinyin.txt
var pinyinTable string

type mandarinSyllable struct {
	spellings []string
	common    int
}

var mandarinReadings = sync.OnceValue(func() map[rune]mandarinSyllable {
	readings := make(map[rune]mandarinSyllable)
	for line := range strings.SplitSeq(pinyinTable, "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		syllable, han, ok := strings.Cut(strings.TrimSuffix(line, "\r"), "\t")
		if !ok || syllable == "" {
			continue
		}
		variants := []string{syllable}
		if plain := strings.ReplaceAll(syllable, "v", "u"); plain != syllable {
			variants = append(variants, plain)
		}
		primary, alternate, _ := strings.Cut(han, "\t")
		for _, r := range primary {
			reading := readings[r]
			reading.spellings = slices.Insert(reading.spellings, 0, variants...)
			reading.common = len(variants)
			readings[r] = reading
		}
		for _, r := range alternate {
			reading := readings[r]
			reading.spellings = append(reading.spellings, variants...)
			readings[r] = reading
		}
	}
	return readings
})

type speakerMatch int

const (
	noSpeakerMatch speakerMatch = iota
	speakerAlternateInitialsMatch
	speakerInitialsMatch
	speakerAlternateReadingMatch
	speakerReadingMatch
	speakerNameMatch
	speakerIDMatch
)

func matchingSpeakers(speakers []Speaker, input string) []Speaker {
	return matchingSpeakersWithReadings(speakers, input, true)
}

func matchingSpeakersWithReadings(speakers []Speaker, input string, phonetic bool) []Speaker {
	input = strings.ToLower(input)
	folded := input
	if phonetic {
		folded = foldKana(input)
	}
	var matches [speakerIDMatch + 1][]Speaker
	for _, speaker := range speakers {
		rank := rankSpeaker(speaker, input, folded, phonetic)
		if rank != noSpeakerMatch {
			matches[rank] = append(matches[rank], speaker)
		}
	}
	var candidates []Speaker
	for rank := speakerIDMatch; rank > noSpeakerMatch; rank-- {
		candidates = append(candidates, matches[rank]...)
	}
	return candidates
}

func rankSpeaker(speaker Speaker, input, folded string, phonetic bool) speakerMatch {
	if strings.HasPrefix(strings.ToLower(speaker.ID), input) {
		return speakerIDMatch
	}
	rank := noSpeakerMatch
	for _, name := range speaker.Names {
		name = strings.ToLower(name)
		literal := name
		if phonetic {
			literal = foldKana(literal)
		}
		if strings.HasPrefix(literal, folded) {
			return speakerNameMatch
		}
		if phonetic {
			rank = max(rank, speakerReadingRank(name, input, false))
		}
	}
	return rank
}

// PhoneticPrefix reports a match against pinyin, initials or romanized kana.
func PhoneticPrefix(name, query string) bool {
	query = strings.ToLower(strings.Join(strings.Fields(query), ""))
	return query != "" && speakerReadingRank(strings.ToLower(name), query, false) != noSpeakerMatch
}

func speakerReadingRank(name, input string, exact bool) speakerMatch {
	pinyin, common := pinyinPronunciation(name)
	query := strings.ReplaceAll(input, "ü", "v")
	if common.matches(query, exact) || kanaPronunciation(name).matches(input, exact) {
		return speakerReadingMatch
	}
	if pinyin.matches(query, exact) {
		return speakerAlternateReadingMatch
	}
	if !exact {
		if common.matchesInitials(input) {
			return speakerInitialsMatch
		}
		if pinyin.matchesInitials(input) {
			return speakerAlternateInitialsMatch
		}
	}
	return noSpeakerMatch
}

// Each syllable can have several spellings. Track the reachable byte offsets
// in the query without generating every combination of complete spellings.
type pronunciation [][]string

func (reading pronunciation) matches(query string, exact bool) bool {
	if len(reading) == 0 {
		return false
	}
	offsets := []int{0}
	var next []int
	seen := make([]int, len(query)+1)
	for i, syllable := range reading {
		for _, offset := range offsets {
			remainder := query[offset:]
			for _, spelling := range syllable {
				if !exact && strings.HasPrefix(spelling, remainder) {
					return true
				}
				if strings.HasPrefix(remainder, spelling) {
					end := offset + len(spelling)
					if seen[end] != i+1 {
						seen[end] = i + 1
						next = append(next, end)
					}
				}
			}
		}
		if len(next) == 0 {
			return false
		}
		offsets, next = next, offsets[:0]
	}
	return slices.Contains(offsets, len(query))
}

func (reading pronunciation) matchesInitials(query string) bool {
	if len(reading) == 0 {
		return false
	}
	for _, syllable := range reading {
		if query == "" {
			return true
		}
		_, size := utf8.DecodeRuneInString(query)
		initial := query[:size]
		if !slices.ContainsFunc(syllable, func(spelling string) bool { return strings.HasPrefix(spelling, initial) }) {
			return false
		}
		query = query[size:]
	}
	return query == ""
}

func pinyinPronunciation(name string) (pronunciation, pronunciation) {
	if !strings.ContainsFunc(name, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		return nil, nil
	}
	var reading, common pronunciation
	hasReading, allCommon := false, true
	readings := mandarinReadings()
	for _, r := range name {
		if syllable, ok := readings[r]; ok {
			reading = append(reading, syllable.spellings)
			common = append(common, syllable.spellings[:syllable.common])
			hasReading = true
			allCommon = allCommon && syllable.common != 0
		} else if !unicode.IsSpace(r) {
			literal := []string{string(r)}
			reading = append(reading, literal)
			common = append(common, literal)
		}
	}
	if !hasReading {
		return nil, nil
	}
	if !allCommon {
		common = nil
	}
	return reading, common
}
