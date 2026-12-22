package answer

import (
	"testing"

	"github.com/twinklingwitch/sumi/internal/api"
)

func str(s string) *string { return &s }

var kanjiPerson = &api.Subject{
	Characters: str("人"),
	Meanings:   []api.Meaning{{Meaning: "Person", Primary: true, AcceptedAnswer: true}},
	AuxiliaryMeanings: []api.AuxiliaryMeaning{
		{Meaning: "People", Type: "whitelist"},
		{Meaning: "Human Being", Type: "blacklist"},
	},
	Readings: []api.Reading{
		{Reading: "じん", Primary: true, AcceptedAnswer: true, Type: "onyomi"},
		{Reading: "にん", AcceptedAnswer: true, Type: "onyomi"},
		{Reading: "ひと", AcceptedAnswer: false, Type: "kunyomi"},
	},
}

func TestCheckMeaning(t *testing.T) {
	cases := []struct {
		in   string
		syn  []string
		want Verdict
	}{
		{"person", nil, Correct},
		{"  Person ", nil, Correct},
		{"people", nil, Correct},
		{"persn", nil, Close},
		{"human being", nil, Incorrect},
		{"dog", nil, Incorrect},
		{"dude", []string{"dude"}, Correct},
		{"", nil, Retry},
		{"ひと", nil, Retry},
	}
	for _, c := range cases {
		if got := CheckMeaning(kanjiPerson, c.syn, c.in); got.Verdict != c.want {
			t.Errorf("CheckMeaning(%q) = %v (%s), want %v", c.in, got.Verdict, got.Message, c.want)
		}
	}
}

func TestCheckReading(t *testing.T) {
	cases := []struct {
		in   string
		want Verdict
	}{
		{"じん", Correct},
		{"jin", Correct},
		{"ニン", Correct},
		{"ひと", Retry},
		{"だい", Incorrect},
		{"person", Retry},
	}
	for _, c := range cases {
		got := CheckReading(kanjiPerson, c.in)
		if got.Verdict != c.want {
			t.Errorf("CheckReading(%q) = %v (%s), want %v", c.in, got.Verdict, got.Message, c.want)
		}
	}
	if m := CheckReading(kanjiPerson, "ひと").Message; m == "" {
		t.Error("expected explanation for wrong reading type")
	}
}

func TestTolerance(t *testing.T) {
	if Tolerance(3) != 0 || Tolerance(5) != 1 || Tolerance(7) != 2 || Tolerance(14) != 4 {
		t.Fatal("unexpected tolerance table")
	}
	if Distance("form", "from") != 1 {
		t.Fatal("transposition should count as one edit")
	}
}

func TestReadingTypedForMeaning(t *testing.T) {
	if r := CheckMeaning(kanjiPerson, nil, "jin"); r.Verdict != Retry {
		t.Errorf("romaji reading: got %v, want Retry", r.Verdict)
	}
	// A meaning that happens to look like a reading still counts.
	if r := CheckMeaning(kanjiPerson, []string{"jin"}, "jin"); r.Verdict != Correct {
		t.Errorf("synonym: got %v, want Correct", r.Verdict)
	}
}

// The nearest meaning may be too short to allow a typo while another, longer
// one does.
func TestToleranceIsPerMeaning(t *testing.T) {
	s := &api.Subject{Characters: str("木"), Meanings: []api.Meaning{
		{Meaning: "cat", Primary: true, AcceptedAnswer: true},
		{Meaning: "carrots", AcceptedAnswer: true},
	}}
	if r := CheckMeaning(s, nil, "carots"); r.Verdict != Close {
		t.Errorf("got %v, want Close", r.Verdict)
	}
	if r := CheckMeaning(s, nil, "car"); r.Verdict != Incorrect {
		t.Errorf("got %v, want Incorrect", r.Verdict)
	}
}
