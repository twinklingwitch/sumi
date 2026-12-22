// Package kana converts romaji input to hiragana, IME-style, and provides
// helpers for comparing Japanese text.
package kana

import (
	"regexp"
	"strings"
	"unicode"
)

var table = map[string]string{
	"a": "あ", "i": "い", "u": "う", "e": "え", "o": "お",
	"ka": "か", "ki": "き", "ku": "く", "ke": "け", "ko": "こ",
	"ga": "が", "gi": "ぎ", "gu": "ぐ", "ge": "げ", "go": "ご",
	"sa": "さ", "si": "し", "shi": "し", "su": "す", "se": "せ", "so": "そ",
	"za": "ざ", "zi": "じ", "ji": "じ", "zu": "ず", "ze": "ぜ", "zo": "ぞ",
	"ta": "た", "ti": "ち", "chi": "ち", "tu": "つ", "tsu": "つ", "te": "て", "to": "と",
	"da": "だ", "di": "ぢ", "du": "づ", "de": "で", "do": "ど",
	"na": "な", "ni": "に", "nu": "ぬ", "ne": "ね", "no": "の",
	"ha": "は", "hi": "ひ", "hu": "ふ", "fu": "ふ", "he": "へ", "ho": "ほ",
	"ba": "ば", "bi": "び", "bu": "ぶ", "be": "べ", "bo": "ぼ",
	"pa": "ぱ", "pi": "ぴ", "pu": "ぷ", "pe": "ぺ", "po": "ぽ",
	"ma": "ま", "mi": "み", "mu": "む", "me": "め", "mo": "も",
	"ya": "や", "yu": "ゆ", "yo": "よ", "ye": "いぇ",
	"ra": "ら", "ri": "り", "ru": "る", "re": "れ", "ro": "ろ",
	"la": "ぁ", "li": "ぃ", "lu": "ぅ", "le": "ぇ", "lo": "ぉ",
	"wa": "わ", "wi": "うぃ", "we": "うぇ", "wo": "を",
	"nn": "ん", "n'": "ん", "xn": "ん",
	"kya": "きゃ", "kyu": "きゅ", "kyo": "きょ", "kyi": "きぃ", "kye": "きぇ",
	"gya": "ぎゃ", "gyu": "ぎゅ", "gyo": "ぎょ", "gyi": "ぎぃ", "gye": "ぎぇ",
	"sha": "しゃ", "shu": "しゅ", "sho": "しょ", "she": "しぇ",
	"sya": "しゃ", "syu": "しゅ", "syo": "しょ", "sye": "しぇ",
	"ja": "じゃ", "ju": "じゅ", "jo": "じょ", "je": "じぇ",
	"jya": "じゃ", "jyu": "じゅ", "jyo": "じょ", "jye": "じぇ",
	"zya": "じゃ", "zyu": "じゅ", "zyo": "じょ", "zye": "じぇ",
	"cha": "ちゃ", "chu": "ちゅ", "cho": "ちょ", "che": "ちぇ",
	"tya": "ちゃ", "tyu": "ちゅ", "tyo": "ちょ", "tye": "ちぇ",
	"cya": "ちゃ", "cyu": "ちゅ", "cyo": "ちょ", "cye": "ちぇ",
	"dya": "ぢゃ", "dyu": "ぢゅ", "dyo": "ぢょ",
	"nya": "にゃ", "nyu": "にゅ", "nyo": "にょ", "nyi": "にぃ", "nye": "にぇ",
	"hya": "ひゃ", "hyu": "ひゅ", "hyo": "ひょ", "hyi": "ひぃ", "hye": "ひぇ",
	"bya": "びゃ", "byu": "びゅ", "byo": "びょ", "byi": "びぃ", "bye": "びぇ",
	"pya": "ぴゃ", "pyu": "ぴゅ", "pyo": "ぴょ", "pyi": "ぴぃ", "pye": "ぴぇ",
	"mya": "みゃ", "myu": "みゅ", "myo": "みょ", "myi": "みぃ", "mye": "みぇ",
	"rya": "りゃ", "ryu": "りゅ", "ryo": "りょ", "ryi": "りぃ", "rye": "りぇ",
	"fa": "ふぁ", "fi": "ふぃ", "fe": "ふぇ", "fo": "ふぉ", "fyu": "ふゅ",
	"va": "ゔぁ", "vi": "ゔぃ", "vu": "ゔ", "ve": "ゔぇ", "vo": "ゔぉ",
	"thi": "てぃ", "dhi": "でぃ", "twu": "とぅ", "dwu": "どぅ", "tsa": "つぁ",
	"xa": "ぁ", "xi": "ぃ", "xu": "ぅ", "xe": "ぇ", "xo": "ぉ",
	"xya": "ゃ", "xyu": "ゅ", "xyo": "ょ", "lya": "ゃ", "lyu": "ゅ", "lyo": "ょ",
	"xtu": "っ", "ltu": "っ", "xtsu": "っ", "ltsu": "っ",
	"xwa": "ゎ", "lwa": "ゎ", "xka": "ゕ", "xke": "ゖ",
	"-": "ー",
}

// maxKey is the longest romaji sequence in the table.
const maxKey = 4

// prefixes holds every proper prefix of a table key, so incremental
// conversion can tell "still typing" apart from "invalid".
var prefixes = func() map[string]bool {
	p := map[string]bool{}
	for k := range table {
		for i := 1; i < len(k); i++ {
			p[k[:i]] = true
		}
	}
	return p
}()

func isVowel(b byte) bool { return strings.IndexByte("aiueo", b) >= 0 }

func isConsonant(b byte) bool { return b >= 'a' && b <= 'z' && !isVowel(b) }

// ToHiragana converts romaji in s to hiragana. Existing kana pass through
// unchanged and katakana is folded to hiragana. When final is false, a
// trailing incomplete sequence (such as "n" or "ky") is left as typed so
// that conversion can be applied after every keystroke.
func ToHiragana(s string, final bool) string {
	s = KatakanaToHiragana(s)
	var out strings.Builder
	// Work on bytes for ASCII runs; non-ASCII runes pass through intact.
	for i := 0; i < len(s); {
		c := s[i]
		if c >= 0x80 {
			// Copy a whole UTF-8 rune.
			j := i + 1
			for j < len(s) && s[j]&0xC0 == 0x80 {
				j++
			}
			out.WriteString(s[i:j])
			i = j
			continue
		}
		c = byte(unicode.ToLower(rune(c)))
		// Longest match first.
		matched := false
		for l := maxKey; l >= 1; l-- {
			if i+l > len(s) {
				continue
			}
			key := strings.ToLower(s[i : i+l])
			if k, ok := table[key]; ok {
				// "n" followed by a vowel/y would match "na" etc. above; a
				// bare trailing "n" is handled below, not here.
				out.WriteString(k)
				i += l
				matched = true
				break
			}
		}
		if matched {
			continue
		}
		rest := strings.ToLower(s[i:])
		switch {
		case c == 'n' && len(rest) > 1 && isConsonant(rest[1]) && rest[1] != 'y':
			out.WriteString("ん")
			i++
		case c == 'n' && len(rest) == 1 && final:
			out.WriteString("ん")
			i++
		case isConsonant(c) && len(rest) > 1 && rest[1] == c && c != 'n':
			out.WriteString("っ")
			i++
		case c == 't' && len(rest) > 2 && rest[1] == 'c' && rest[2] == 'h':
			out.WriteString("っ") // "tchi" → っち
			i++
		case !final && prefixes[rest]:
			out.WriteString(s[i:])
			i = len(s)
		default:
			out.WriteByte(s[i])
			i++
		}
	}
	return out.String()
}

// FromRomaji lists the kana a complete romaji (or kana) string can spell, or
// nil if it isn't Japanese. Typing "nn" makes ん in an IME, but in ordinary
// romaji "onna" is おんな and not おんあ, so both readings are returned.
func FromRomaji(s string) []string {
	var out []string
	for _, v := range []string{s, geminateN.ReplaceAllString(s, "んn$1")} {
		k := ToHiragana(v, true)
		if IsKanaString(k) && (len(out) == 0 || out[0] != k) {
			out = append(out, k)
		}
	}
	return out
}

var geminateN = regexp.MustCompile(`(?i)nn([aiueoy])`)

// KatakanaToHiragana folds katakana into hiragana. The prolonged sound
// mark and other characters are preserved.
func KatakanaToHiragana(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'ァ' && r <= 'ヶ' {
			return r - 0x60
		}
		return r
	}, s)
}

// IsKana reports whether r is hiragana, katakana or the prolonged sound mark.
func IsKana(r rune) bool {
	return (r >= 0x3041 && r <= 0x3096) || (r >= 0x30A1 && r <= 0x30FA) || r == 'ー' || r == 'ゝ' || r == 'ゞ'
}

// IsKanaString reports whether s is non-empty and contains only kana.
func IsKanaString(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !IsKana(r) {
			return false
		}
	}
	return true
}

// HasJapanese reports whether s contains any kana or CJK characters.
func HasJapanese(s string) bool {
	for _, r := range s {
		if IsKana(r) || unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// Normalize prepares a kana answer for comparison: trims whitespace,
// folds katakana and converts any leftover romaji.
func Normalize(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "　", "")
	return ToHiragana(s, true)
}
