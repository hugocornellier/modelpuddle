package main

import (
	"net/url"
	"strconv"
	"strings"
)

// The home page's challenge filters: one dropdown of checkboxes per filter. Within a filter the
// checked values are alternatives (Easy or Medium); across filters they all apply (Easy and
// Dart). A filter with every value checked does not filter at all. Each filter is one
// challengeFilter below, and the page, the URL and the script (theme.js) all work from the
// list, so a new filter is one more entry.
//
// URL: ?difficulty=easy&difficulty=medium&category=lang-dart. A filter that is absent keeps
// every value; "none" keeps none. The old ?tag=<id> links still select that one category,
// and the ID's group prefix may be left out (?tag=rust-rewrite).

type challengeFilter struct {
	Key, Label string
	options    func(cards []challengeCard) []filterOption
	values     func(card challengeCard) []string
}

type filterOption struct {
	Value, Name string
	Heading     string // a sub-heading shown above this option, where a new group starts
	Checked     bool
}

// filterGroup is one dropdown as the page shows it.
type filterGroup struct {
	Key, Label, Summary string
	Options             []filterOption
	Active              bool // only some values are checked
}

// difficultyOrder lists the difficulty classes from easiest to hardest, then "other" for any
// label the site does not know. A class is the label in lower case with its spaces as dashes
// ("very easy" is class very-easy), so it works as a CSS class and as a ?difficulty= value.
var difficultyOrder = []string{"very-easy", "easy", "medium", "hard", "very-hard", "other"}

// difficultyClass maps a challenge's difficulty label to its class in difficultyOrder.
func difficultyClass(label string) string {
	class := strings.Join(strings.Fields(strings.ToLower(label)), "-")
	for _, known := range difficultyOrder {
		if class == known && class != "other" {
			return class
		}
	}
	return "other"
}

var challengeFilters = []challengeFilter{
	{
		Key: "difficulty", Label: "Difficulty",
		options: func(cards []challengeCard) []filterOption {
			names := map[string]string{}
			for _, card := range cards {
				names[card.DifficultyClass] = card.Difficulty
			}
			var out []filterOption
			for _, class := range difficultyOrder {
				if name, ok := names[class]; ok {
					if class == "other" {
						name = "Other"
					}
					out = append(out, filterOption{Value: class, Name: strings.ToUpper(name[:1]) + strings.ToLower(name[1:])})
				}
			}
			return out
		},
		values: func(card challengeCard) []string { return []string{card.DifficultyClass} },
	},
	{
		Key: "category", Label: "Category",
		options: func(cards []challengeCard) []filterOption {
			used := map[string]bool{}
			for _, card := range cards {
				for _, tag := range card.Tags {
					used[tag.ID] = true
				}
			}
			var out []filterOption
			group := ""
			for _, tag := range orderedChallengeTags(used) {
				o := filterOption{Value: tag.ID, Name: tag.Name}
				if tag.Group != group {
					o.Heading, group = tag.Group, tag.Group
				}
				out = append(out, o)
			}
			return out
		},
		values: func(card challengeCard) []string { return challengeTagIDs(card.Tags) },
	},
}

// selectedValues reads one filter's checked values from the URL: nil means the filter is
// absent (every value checked).
func selectedValues(q url.Values, f challengeFilter, options []filterOption) map[string]bool {
	raw, present := q[f.Key]
	if !present && f.Key == "category" {
		if tag := linkedChallengeTag(q.Get("tag")); tag != "" {
			raw, present = []string{tag}, true
		}
	}
	if !present {
		return nil
	}
	valid := map[string]bool{}
	for _, o := range options {
		valid[o.Value] = true
	}
	picked, none := map[string]bool{}, false
	for _, v := range raw {
		for _, part := range strings.Split(v, ",") {
			if part == "none" {
				none = true
			} else if valid[part] {
				picked[part] = true
			}
		}
	}
	if len(picked) == 0 && !none {
		return nil // nothing usable asked for: show everything rather than an empty table
	}
	return picked
}

// filterChallengeCards marks each card with its filter values, hides the cards the URL's
// filters leave out, and returns the dropdowns and how many cards are shown.
func filterChallengeCards(cards []challengeCard, q url.Values) ([]challengeCard, []filterGroup, int) {
	groups := make([]filterGroup, 0, len(challengeFilters))
	selected := make([]map[string]bool, 0, len(challengeFilters))
	for _, f := range challengeFilters {
		options := f.options(cards)
		picked := selectedValues(q, f, options)
		g := filterGroup{Key: f.Key, Label: f.Label}
		var names []string
		for _, o := range options {
			o.Checked = picked == nil || picked[o.Value]
			if o.Checked {
				names = append(names, o.Name)
			}
			g.Options = append(g.Options, o)
		}
		g.Active = len(names) < len(options)
		g.Summary = filterSummary(names, len(options))
		if !g.Active {
			picked = nil
		}
		groups = append(groups, g)
		selected = append(selected, picked)
	}
	shown := 0
	for i := range cards {
		var facets []string
		hidden := false
		for k, f := range challengeFilters {
			match := selected[k] == nil
			for _, v := range f.values(cards[i]) {
				facets = append(facets, f.Key+":"+v)
				if selected[k] != nil && selected[k][v] {
					match = true
				}
			}
			hidden = hidden || !match
		}
		cards[i].Facets, cards[i].Hidden = strings.Join(facets, " "), hidden
		if !hidden {
			shown++
		}
	}
	return cards, groups, shown
}

// filterSummary is what a closed dropdown shows after its label. theme.js writes the same.
func filterSummary(names []string, total int) string {
	switch {
	case len(names) == total:
		return "All"
	case len(names) == 0:
		return "None"
	case len(names) <= 2:
		return strings.Join(names, ", ")
	}
	return names[0] + " +" + strconv.Itoa(len(names)-1)
}
