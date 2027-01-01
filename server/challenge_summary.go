package main

import "strings"

// challengeSummaries holds, by challenge id, the short description that the challenge page and
// its meta tags show. They are for people only: a model's run gets the whole ticket (the
// package's description.md, in the page's dialog under "Ticket details"), and a summary is in
// no package, hash, bundle or API answer, so it can be reworded at any time. A new challenge
// needs one here (TestChallengeSummaries): plain text, 25 words at most.
var challengeSummaries = map[string]string{
	"abc-001":          "Make a settings page request the user's profile once per user, instead of over and over.",
	"abc-002":          "Fix a search box that sends extra requests while you type and lets older results replace newer ones.",
	"dart-001":         "Fix a clip length formatter that shows 1 hour 5 minutes 9 seconds as 1:65:9 instead of 1:05:09.",
	"dart-002":         "Fix a calendar file (.ics) importer that glues words together, mangles backslashes and splits categories at the wrong commas.",
	"decompile-001":    "Translate five small functions from PowerPC machine code into portable C++ that gives the same results as the original code.",
	"decompile-002":    "Translate three functions from PowerPC machine code into portable C++ that matches the original, even on extreme and malformed input.",
	"decompile-003":    "Translate five functions of a weather station's firmware from PowerPC machine code into portable C++. Two come with decompiler drafts, each with a mistake.",
	"decompile-006":    "Translate seven functions of a battery monitor's firmware from PowerPC machine code into portable C++, with no decompiler drafts to start from.",
	"flutter-001":      "Fix a list app in which tapping Add clears the text field but never shows the new item or updates the count.",
	"flutter-002":      "Fix a grocery list app so that the buttons, checkboxes and notes on each row always belong to the item shown there.",
	"go-001":           "Fix the paging of a to-do API so that every item appears on exactly one page, in order.",
	"go-002":           "Fix a job queue so that timed-out attempts count as failures, stalled workers lose their jobs, and a restart changes nothing.",
	"go-003":           "Fix a rate limiter so that clients earn their next request on time however often they retry, and Retry-After tells the exact wait.",
	"python-001":       "Fix a download service that lets requests such as ../secret.txt read files outside the folder it shares.",
	"python-002":       "Fix a shipping calculator that charges the next price band at exact weight limits and splits an exact 20 kg order in two.",
	"ruby-001":         "Fix the chunked upload parser of a tide gauge station so that the same bytes get the same answer however the network splits them.",
	"rust-001":         "Fix a config parser that refuses valid files depending on the order of their sections, while it still reports every real duplicate.",
	"rust-005":         "Fix an irrigation scheduling library: two reported bugs, plus every other place where the code breaks its documented rules.",
	"rust-rewrite-001": "Rewrite the C++ time type of SimulationCraft, a World of Warcraft combat simulator, in Rust, with results that match bit for bit.",
	"rust-rewrite-002": "Rewrite the C++ random number code of SimulationCraft, a World of Warcraft combat simulator, in Rust, so that the same seed gives the same numbers.",
	"rust-rewrite-003": "Rewrite in Rust the C++ engine that reads and evaluates the conditions users write in SimulationCraft, a World of Warcraft combat simulator, quirks included.",
	"sql-001":          "Fix a monthly report that counts one order for customers who never ordered, and keep every customer in it.",
	"sql-002":          "Fix a sales report that ignores each shop's local time and counts a sale's revenue once per line on the receipt.",
	"webdev-001":       "Make a settings page request the user's profile once per user, instead of over and over.", // abc-001's name on the live site
	"webdev-002":       "Fix a spreadsheet so that every formula shows the right result as soon as a cell it depends on changes, even through other formulas.",
	"webdev-003":       "Fix a quoting tool for cut metal plates so that its mesh, area and price are right for any outline and number of cut-outs.",
	"webdev-004":       "Fix a 2D physics library so that overlapping shapes are always pushed apart by the shortest way out.",
	"webdev-005":       "Fix a notes editor so that Undo and Redo return every cursor and selection to the right place, even after you click elsewhere.",
}

// challengeSummary is the short description of challenge id. One without an entry above gets the
// start of its ticket: the first paragraph that is not a heading, list or code block, as plain
// text, its whole sentences up to about 200 characters. It is "" for a ticket with no such paragraph.
func challengeSummary(id, ticket string) string {
	if s := challengeSummaries[id]; s != "" {
		return s
	}
	for _, p := range strings.Split(strings.ReplaceAll(ticket, "\r\n", "\n"), "\n\n") {
		p = strings.TrimSpace(p)
		first, _, _ := strings.Cut(p, "\n")
		if p == "" || strings.HasPrefix(p, "```") || mdHeading.MatchString(first) || mdBullet.MatchString(first) || mdNumbered.MatchString(first) {
			continue
		}
		words := strings.Fields(strings.NewReplacer("`", "", "**", "").Replace(p))
		end, length := 0, 0
		for i, w := range words {
			length += len(w) + 1
			if end > 0 && length > 200 {
				break
			}
			if strings.HasSuffix(w, ".") || strings.HasSuffix(w, "?") || strings.HasSuffix(w, "!") {
				end = i + 1
			}
		}
		if end == 0 {
			end = len(words)
		}
		return strings.Join(words[:end], " ")
	}
	return ""
}
