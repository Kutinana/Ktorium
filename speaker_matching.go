package ktory

import (
	_ "embed"
	"slices"
	"strings"
	"sync"
	"unicode"
)

//go:embed data/pinyin.txt
var pinyinTable string

var mandarinReadings = sync.OnceValue(func() map[rune][]string {
	readings := make(map[rune][]string)
	for line := range strings.SplitSeq(pinyinTable, "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		syllable, han, ok := strings.Cut(line, "\t")
		if !ok || syllable == "" {
			continue
		}
		variants := []string{syllable}
		if plain := strings.ReplaceAll(syllable, "v", "u"); plain != syllable {
			variants = append(variants, plain)
		}
		for _, r := range strings.TrimSuffix(han, "\r") {
			readings[r] = variants
		}
	}
	return readings
})

type speakerMatch int

const (
	noSpeakerMatch speakerMatch = iota
	speakerInitialsMatch
	speakerReadingMatch
	speakerNameMatch
	speakerIDMatch
)

func matchingSpeakers(speakers []Speaker, input string) []Speaker {
	input = strings.ToLower(input)
	folded := foldKana(input)
	var matches [speakerIDMatch + 1][]Speaker
	for _, speaker := range speakers {
		rank := rankSpeaker(speaker, input, folded)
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

func rankSpeaker(speaker Speaker, input, folded string) speakerMatch {
	if strings.HasPrefix(strings.ToLower(speaker.ID), input) {
		return speakerIDMatch
	}
	rank := noSpeakerMatch
	for _, name := range speaker.Names {
		name = strings.ToLower(name)
		if strings.HasPrefix(foldKana(name), folded) {
			return speakerNameMatch
		}
		rank = max(rank, speakerReadingRank(name, input, false))
	}
	return rank
}

func speakerReadingRank(name, input string, exact bool) speakerMatch {
	pinyin, initials := pinyinPronunciation(name)
	if pinyin.matches(strings.ReplaceAll(input, "ü", "v"), exact) || kanaPronunciation(name).matches(input, exact) {
		return speakerReadingMatch
	}
	if !exact && initials != "" && strings.HasPrefix(initials, input) {
		return speakerInitialsMatch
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
	for _, syllable := range reading {
		for _, offset := range offsets {
			remainder := query[offset:]
			for _, spelling := range syllable {
				if !exact && strings.HasPrefix(spelling, remainder) {
					return true
				}
				if strings.HasPrefix(remainder, spelling) {
					end := offset + len(spelling)
					if !slices.Contains(next, end) {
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

func pinyinPronunciation(name string) (pronunciation, string) {
	if !strings.ContainsFunc(name, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		return nil, ""
	}
	var reading pronunciation
	var initials strings.Builder
	hasReading := false
	readings := mandarinReadings()
	for _, r := range name {
		if syllable, ok := readings[r]; ok {
			reading = append(reading, syllable)
			initials.WriteByte(syllable[0][0])
			hasReading = true
		} else if !unicode.IsSpace(r) {
			reading = append(reading, []string{string(r)})
			initials.WriteRune(r)
		}
	}
	if !hasReading {
		return nil, ""
	}
	return reading, initials.String()
}
