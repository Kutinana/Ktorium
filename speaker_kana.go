package ktory

import (
	"strings"
	"unicode"
)

func foldKana(text string) string {
	return strings.Map(func(r rune) rune {
		// The corresponding hiragana forms are 0x60 code points earlier.
		if r >= 'ァ' && r <= 'ヶ' || r == 'ヽ' || r == 'ヾ' {
			return r - 0x60
		}
		return r
	}, text)
}

// Alternative spellings are listed alongside the Hepburn spelling so each
// syllable can match either style, including within a single name.
var kanaSyllables = map[rune]string{
	'あ': "a", 'い': "i", 'う': "u", 'え': "e", 'お': "o",
	'か': "ka", 'き': "ki", 'く': "ku", 'け': "ke", 'こ': "ko",
	'が': "ga", 'ぎ': "gi", 'ぐ': "gu", 'げ': "ge", 'ご': "go",
	'さ': "sa", 'し': "shi|si", 'す': "su", 'せ': "se", 'そ': "so",
	'ざ': "za", 'じ': "ji|zi", 'ず': "zu", 'ぜ': "ze", 'ぞ': "zo",
	'た': "ta", 'ち': "chi|ti", 'つ': "tsu|tu", 'て': "te", 'と': "to",
	'だ': "da", 'ぢ': "ji|zi|di", 'づ': "zu|du|tsu|tu", 'で': "de", 'ど': "do",
	'な': "na", 'に': "ni", 'ぬ': "nu", 'ね': "ne", 'の': "no",
	'は': "ha", 'ひ': "hi", 'ふ': "fu|hu", 'へ': "he", 'ほ': "ho",
	'ば': "ba", 'び': "bi", 'ぶ': "bu", 'べ': "be", 'ぼ': "bo",
	'ぱ': "pa", 'ぴ': "pi", 'ぷ': "pu", 'ぺ': "pe", 'ぽ': "po",
	'ま': "ma", 'み': "mi", 'む': "mu", 'め': "me", 'も': "mo",
	'や': "ya", 'ゆ': "yu", 'よ': "yo",
	'ら': "ra", 'り': "ri", 'る': "ru", 'れ': "re", 'ろ': "ro",
	'わ': "wa", 'ゐ': "wi", 'ゑ': "we", 'を': "wo|o", 'ん': "n|nn",
	'ぁ': "a", 'ぃ': "i", 'ぅ': "u", 'ぇ': "e", 'ぉ': "o",
	'ゃ': "ya", 'ゅ': "yu", 'ょ': "yo", 'ゎ': "wa", 'ゕ': "ka", 'ゖ': "ke",
	'ゔ': "vu", 'ヷ': "va", 'ヸ': "vi", 'ヹ': "ve", 'ヺ': "vo",
}

var kanaDigraphs = map[string]string{
	"きゃ": "kya", "きゅ": "kyu", "きょ": "kyo",
	"ぎゃ": "gya", "ぎゅ": "gyu", "ぎょ": "gyo",
	"しゃ": "sha|sya", "しゅ": "shu|syu", "しょ": "sho|syo",
	"じゃ": "ja|zya", "じゅ": "ju|zyu", "じょ": "jo|zyo",
	"ちゃ": "cha|tya", "ちゅ": "chu|tyu", "ちょ": "cho|tyo",
	"ぢゃ": "ja|zya|dya", "ぢゅ": "ju|zyu|dyu", "ぢょ": "jo|zyo|dyo",
	"にゃ": "nya", "にゅ": "nyu", "にょ": "nyo",
	"ひゃ": "hya", "ひゅ": "hyu", "ひょ": "hyo",
	"びゃ": "bya", "びゅ": "byu", "びょ": "byo",
	"ぴゃ": "pya", "ぴゅ": "pyu", "ぴょ": "pyo",
	"みゃ": "mya", "みゅ": "myu", "みょ": "myo",
	"りゃ": "rya", "りゅ": "ryu", "りょ": "ryo",
	"いぇ": "ye", "うぃ": "wi", "うぇ": "we", "うぉ": "wo",
	"しぇ": "she|sye", "じぇ": "je|zye", "ちぇ": "che|tye",
	"すぃ": "si", "ずぃ": "zi", "てぃ": "ti", "でぃ": "di", "てゅ": "tyu", "でゅ": "dyu",
	"とぅ": "tu", "どぅ": "du", "つぁ": "tsa", "つぃ": "tsi", "つぇ": "tse", "つぉ": "tso",
	"ふぁ": "fa", "ふぃ": "fi", "ふぇ": "fe", "ふぉ": "fo", "ふゅ": "fyu",
	"ゔぁ": "va", "ゔぃ": "vi", "ゔぇ": "ve", "ゔぉ": "vo", "ゔゅ": "vyu",
}

func kanaPronunciation(name string) pronunciation {
	var reading pronunciation
	var geminate bool
	kana := []rune(foldKana(name))
	for i := 0; i < len(kana); i++ {
		r := kana[i]
		if r == 'ー' || r == '・' || unicode.IsSpace(r) {
			continue
		}
		if r == 'っ' {
			geminate = true
			continue
		}
		spelling := kanaSyllables[r]
		if i+1 < len(kana) {
			if pair := kanaDigraphs[string(kana[i:i+2])]; pair != "" {
				spelling = pair
				i++
			}
		}
		if spelling == "" {
			return nil
		}
		variants := strings.Split(spelling, "|")
		if geminate {
			for j, variant := range variants {
				if !strings.ContainsRune("aeiou", rune(variant[0])) {
					variants[j] = variant[:1] + variant
				}
				if strings.HasPrefix(variant, "ch") {
					variants = append(variants, "t"+variant)
				}
			}
			geminate = false
		}
		reading = append(reading, variants)
	}
	if geminate {
		return nil
	}
	return reading
}
