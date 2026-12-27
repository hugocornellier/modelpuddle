package main

import (
	"reflect"
	"strings"
	"testing"
)

// The site knows five difficulty labels, very easy to very hard, plus "other" for anything
// else: each maps to its class, the filter lists them easiest first, and each has a tag colour.
func TestDifficultyFiveLabels(t *testing.T) {
	want := []string{"very-easy", "easy", "medium", "hard", "very-hard", "other"}
	if !reflect.DeepEqual(difficultyOrder, want) {
		t.Fatalf("difficultyOrder = %v, want %v", difficultyOrder, want)
	}
	for label, class := range map[string]string{
		"very easy": "very-easy", "Very Easy": "very-easy", " very  easy ": "very-easy",
		"easy": "easy", "Medium": "medium", "HARD": "hard", "very hard": "very-hard",
		"very-hard": "very-hard", "extreme": "other", "other": "other", "": "other",
	} {
		if got := difficultyClass(label); got != class {
			t.Errorf("difficultyClass(%q) = %q, want %q", label, got, class)
		}
	}

	// The filter lists the labels in order whatever order the cards come in.
	var cards []challengeCard
	for _, label := range []string{"very hard", "easy", "odd", "very easy", "hard", "medium"} {
		cards = append(cards, challengeCard{Difficulty: label, DifficultyClass: difficultyClass(label)})
	}
	var values, names []string
	for _, o := range challengeFilters[0].options(cards) {
		values, names = append(values, o.Value), append(names, o.Name)
	}
	if !reflect.DeepEqual(values, want) {
		t.Errorf("filter values = %v, want %v", values, want)
	}
	if wantNames := []string{"Very easy", "Easy", "Medium", "Hard", "Very hard", "Other"}; !reflect.DeepEqual(names, wantNames) {
		t.Errorf("filter names = %v, want %v", names, wantNames)
	}

	css, err := assets.ReadFile("static/style.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, class := range want[:5] {
		if !strings.Contains(string(css), ".tag."+class+"{") {
			t.Errorf("style.css has no .tag.%s rule", class)
		}
	}
	for _, token := range []string{"--sage:", "--crimson:"} {
		if n := strings.Count(string(css), token); n != 3 {
			t.Errorf("style.css defines %s %d times, want 3 (dark, light, forced light)", token, n)
		}
	}
}
