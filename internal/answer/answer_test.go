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
