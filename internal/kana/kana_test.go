package kana

import (
	"slices"
	"testing"
)

func TestToHiragana(t *testing.T) {
	cases := []struct {
		in    string
		final bool
		want  string
	}{
		{"kanji", true, "かんじ"},
		{"nihon", true, "にほん"},
		{"nihon", false, "にほn"},
		{"kitte", true, "きって"},
		{"gakkou", true, "がっこう"},
		{"shinnyuu", true, "しんゆう"},
		{"shin'yuu", true, "しんゆう"},
		{"kyouto", true, "きょうと"},
		{"ky", false, "ky"},
		{"matcha", true, "まっちゃ"},
		{"tsukue", true, "つくえ"},
		{"onnna", true, "おんな"},
		{"ra-men", true, "らーめん"},
		{"カタカナ", true, "かたかな"},
		{"にほn", true, "にほん"},
		{"KANA", true, "かな"},
		{"jinkou", true, "じんこう"},
		{"xtu", true, "っ"},
	}
	for _, c := range cases {
		if got := ToHiragana(c.in, c.final); got != c.want {
			t.Errorf("ToHiragana(%q, %v) = %q, want %q", c.in, c.final, got, c.want)
		}
	}
}

func TestIncrementalIsIdempotent(t *testing.T) {
	input := "ookiinihongonohon"
	buf := ""
	for _, r := range input {
		buf = ToHiragana(buf+string(r), false)
	}
	if got := ToHiragana(buf, true); got != "おおきいにほんごのほん" {
		t.Fatalf("incremental conversion = %q", got)
	}
}

func TestIsKanaString(t *testing.T) {
	if !IsKanaString("らーめん") || IsKanaString("ramen") || IsKanaString("") || IsKanaString("日本") {
		t.Fatal("IsKanaString misclassified input")
	}
}

func TestFromRomaji(t *testing.T) {
	for in, want := range map[string]string{"onna": "おんな", "konnichiwa": "こんにちわ", "midori": "みどり", "kyou": "きょう"} {
		if got := FromRomaji(in); !slices.Contains(got, want) {
			t.Errorf("FromRomaji(%q) = %q, want it to include %q", in, got, want)
		}
	}
}
