// Package answer grades review answers the way WaniKani does: meanings are
// matched with typo tolerance, readings must match exactly, and answers of
// the wrong kind are bounced back without penalty.
package answer

import (
	"strings"
	"unicode"

	"github.com/twinklingwitch/sumi/internal/api"
	"github.com/twinklingwitch/sumi/internal/kana"
)

// Verdict is the outcome of grading an answer.
type Verdict int

const (
	// Correct means the answer exactly matches an accepted answer.
	Correct Verdict = iota
	// Close means the answer is accepted with a typo.
	Close
	// Incorrect means the answer is wrong and counts against the item.
	Incorrect
	// Retry means the answer was of the wrong kind and should be re-entered
	// without penalty (e.g. a kun'yomi when the on'yomi is expected).
	Retry
)

// Result is a graded answer.
type Result struct {
	Verdict Verdict
	// Expected is the closest accepted answer, for display.
	Expected string
	// Message explains a Close or Retry verdict.
	Message string
}

// Passed reports whether the answer counts as correct.
func (r Result) Passed() bool { return r.Verdict == Correct || r.Verdict == Close }

// NormalizeMeaning lowercases, strips punctuation and collapses whitespace.
func NormalizeMeaning(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	space := false
	for _, r := range s {
		switch {
		case r == '-' || r == '/' || unicode.IsSpace(r):
			if !space && b.Len() > 0 {
				b.WriteByte(' ')
				space = true
			}
		case r == '.' || r == ',' || r == '\'' || r == '’' || r == '"' || r == '(' || r == ')' || r == '!' || r == '?':
			// dropped
		default:
			b.WriteRune(r)
			space = false
		}
	}
	return strings.TrimSpace(b.String())
}

// Tolerance returns the allowed edit distance for a meaning of length n.
func Tolerance(n int) int {
	switch {
	case n <= 3:
		return 0
	case n <= 5:
		return 1
	case n <= 7:
		return 2
	default:
		return 2 + n/7
	}
}

// Distance computes the Damerau–Levenshtein (optimal string alignment)
// distance between a and b, counting runes.
func Distance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	la, lb := len(ra), len(rb)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	d := make([][]int, la+1)
	for i := range d {
		d[i] = make([]int, lb+1)
		d[i][0] = i
	}
	for j := 0; j <= lb; j++ {
		d[0][j] = j
	}
	for i := 1; i <= la; i++ {
		for j := 1; j <= lb; j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[la][lb]
}

// CheckMeaning grades an English meaning answer. synonyms are the user's
// own accepted meanings from study materials.
func CheckMeaning(s *api.Subject, synonyms []string, input string) Result {
	raw := strings.TrimSpace(input)
	if raw == "" {
		return Result{Verdict: Retry, Message: "Type an answer first."}
	}
	expected := s.PrimaryMeaning()
	if kana.HasJapanese(raw) {
		norm := kana.Normalize(raw)
		for _, r := range s.Readings {
			if kana.Normalize(r.Reading) == norm {
				return Result{Verdict: Retry, Expected: expected, Message: "That's the reading — we want the meaning."}
			}
		}
		return Result{Verdict: Retry, Expected: expected, Message: "Answer the meaning in English."}
	}
	ans := NormalizeMeaning(raw)
	if ans == "" {
		return Result{Verdict: Retry, Message: "Type an answer first."}
	}

	var accepted, rejected []string
	for _, m := range s.Meanings {
		if m.AcceptedAnswer {
			accepted = append(accepted, m.Meaning)
		} else {
			rejected = append(rejected, m.Meaning)
		}
	}
	for _, a := range s.AuxiliaryMeanings {
		if a.Type == "whitelist" {
			accepted = append(accepted, a.Meaning)
		} else {
			rejected = append(rejected, a.Meaning)
		}
	}
	accepted = append(accepted, synonyms...)

	for _, a := range accepted {
		if NormalizeMeaning(a) == ans {
			return Result{Verdict: Correct, Expected: a}
		}
	}
	for _, r := range rejected {
		if NormalizeMeaning(r) == ans {
			return Result{Verdict: Incorrect, Expected: expected}
		}
	}
	// Typo tolerance against accepted answers only.
	// Each has its own tolerance: a short meaning may be nearer yet too short
	// to allow a typo, while a longer one is still within reach.
	best, bestDist := "", 1<<30
	for _, a := range accepted {
		na := NormalizeMeaning(a)
		if dd := Distance(ans, na); dd < bestDist && dd <= Tolerance(len([]rune(na))) {
			best, bestDist = a, dd
		}
	}
	if best != "" {
		return Result{Verdict: Close, Expected: best, Message: "Close enough — check the spelling: " + best}
	}
	// The reading typed in romaji is a mix-up, not a wrong meaning.
	for _, k := range kana.FromRomaji(strings.ToLower(raw)) {
		for _, r := range s.Readings {
			if r.AcceptedAnswer && kana.Normalize(r.Reading) == k {
				return Result{Verdict: Retry, Expected: expected, Message: "That's the reading — we want the meaning."}
			}
		}
	}
	return Result{Verdict: Incorrect, Expected: expected}
}

// CheckReading grades a kana reading answer.
func CheckReading(s *api.Subject, input string) Result {
	raw := strings.TrimSpace(input)
	if raw == "" {
		return Result{Verdict: Retry, Message: "Type an answer first."}
	}
	ans := kana.Normalize(raw)
	expected := s.PrimaryReading()
	if !kana.IsKanaString(ans) {
		return Result{Verdict: Retry, Expected: expected, Message: "Answer the reading in kana."}
	}
	acceptedTypes := map[string]bool{}
	for _, r := range s.Readings {
		if r.AcceptedAnswer && kana.Normalize(r.Reading) == ans {
			return Result{Verdict: Correct, Expected: r.Reading}
		}
		if r.AcceptedAnswer && r.Type != "" {
			acceptedTypes[r.Type] = true
		}
	}
	// A valid reading of the wrong type (kanji only) is bounced back.
	for _, r := range s.Readings {
		if !r.AcceptedAnswer && kana.Normalize(r.Reading) == ans {
			want := "a different"
			switch {
			case acceptedTypes["onyomi"]:
				want = "the on'yomi"
			case acceptedTypes["kunyomi"]:
				want = "the kun'yomi"
			case acceptedTypes["nanori"]:
				want = "the nanori"
			}
			return Result{Verdict: Retry, Expected: expected, Message: "Valid reading, but we're looking for " + want + " reading."}
		}
	}
	return Result{Verdict: Incorrect, Expected: expected}
}
