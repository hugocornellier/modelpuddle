package main

import (
	"database/sql"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// The partial-credit setting (PUDDLE_BENCH_PARTIAL_CREDIT, off by default) gives a graded run
// that did not solve its task some credit in the Score: partialCreditMax times the share of
// the hidden tests it passed beyond those the challenge's untouched repo passes (its baseline,
// admin_baseline.go). The run stays failed everywhere else: solved counts, times, compute,
// tokens and repair statistics count it as before; only the Score's base (each challenge's mean
// credit per run) and its bootstrap interval take the credit. A solve counts 1 or repairCredit
// as before, so it always beats a failed run. When off, nothing changes.
var benchPartialCredit bool

// partialCreditMax is what a failed run that passes every hidden test the untouched repo
// fails can count (it then failed on its public tests).
const partialCreditMax = 0.5

// setBenchPartialCredit checks and sets the partial-credit setting: empty is off, 1 is on.
func setBenchPartialCredit(value string) error {
	switch value {
	case "":
		benchPartialCredit = false
	case "1":
		benchPartialCredit = true
	default:
		return fmt.Errorf("PUDDLE_BENCH_PARTIAL_CREDIT must be empty or 1, not %q", value)
	}
	return nil
}

// runBaseline is the SQL value, over the runs r, of the hidden tests the run's challenge's
// untouched repo passes: its stored baseline, when that was measured on the challenge's
// current content and against the run's own hidden total; NULL otherwise.
const runBaseline = `(SELECT pc_b.hidden_passed FROM challenge_baselines pc_b JOIN challenges pc_c ON pc_c.id=pc_b.challenge_id AND pc_c.content_hash=pc_b.content_hash WHERE pc_b.challenge_id=r.challenge_id AND pc_b.hidden_total=r.hidden_total)`

// partialCredit is a failed run's credit from its final hidden tests passed of total and the
// baseline: partialCreditMax*(passed-baseline)/(total-baseline), and 0 without a hidden result
// or a baseline (which holds only for the run's own total), or when the run passed no more
// hidden tests than the untouched repo.
func partialCredit(passed, total, baseline sql.NullInt64) float64 {
	if !passed.Valid || !total.Valid || !baseline.Valid {
		return 0
	}
	h, t, b := min(passed.Int64, total.Int64), total.Int64, baseline.Int64
	if b < 0 || t <= b || h <= b {
		return 0
	}
	return partialCreditMax * float64(h-b) / float64(t-b)
}

// loadPartials reads the partial credit of the failed runs r that where (with its args)
// selects, keyed as loadOverallKeyed keys them: key -> challenge -> each run's credit above
// 0, in increasing order. It reads nothing when the setting is off.
func (a *app) loadPartials(key, where string, args []any) (map[string]map[string][]float64, error) {
	if !benchPartialCredit {
		return nil, nil
	}
	rows, e := a.db.Query(`SELECT r.challenge_id,`+key+`,r.hidden_passed,r.hidden_total,`+runBaseline+` FROM runs r WHERE r.status='failed' AND `+where, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := map[string]map[string][]float64{}
	for rows.Next() {
		var challenge, model string
		var passed, total, baseline sql.NullInt64
		if e = rows.Scan(&challenge, &model, &passed, &total, &baseline); e != nil {
			return nil, e
		}
		if credit := partialCredit(passed, total, baseline); credit > 0 {
			if out[model] == nil {
				out[model] = map[string][]float64{}
			}
			out[model][challenge] = append(out[model][challenge], credit)
		}
	}
	for _, byChallenge := range out {
		for _, credits := range byChallenge {
			slices.Sort(credits)
		}
	}
	return out, rows.Err()
}

// runPartialCredit is a failed run's partial credit, 0 when the setting is off.
func runPartialCredit(db *sql.DB, runID string) (float64, error) {
	if !benchPartialCredit {
		return 0, nil
	}
	var passed, total, baseline sql.NullInt64
	e := db.QueryRow(`SELECT r.hidden_passed,r.hidden_total,`+runBaseline+` FROM runs r WHERE r.id=? AND r.status='failed'`, runID).Scan(&passed, &total, &baseline)
	if e == sql.ErrNoRows {
		return 0, nil
	} else if e != nil {
		return 0, e
	}
	return partialCredit(passed, total, baseline), nil
}

// creditRate is CreditRate with the failed runs' partial credits added.
func creditRate(x overallCount, partials []float64) float64 {
	if x.Graded == 0 {
		return 0
	}
	if len(partials) == 0 {
		return x.CreditRate()
	}
	sum := x.Credit()
	for _, p := range partials {
		sum += p
	}
	return sum / float64(x.Graded)
}

// partialCreditText shows a credit as the run page and texts do: two decimals at most, no
// trailing zeros ("0.17", "0.5"), and "under 0.01" for less.
func partialCreditText(credit float64) string {
	if credit < 0.005 {
		return "under 0.01"
	}
	return strconv.FormatFloat(math.Round(credit*100)/100, 'f', -1, 64)
}

// partialCreditShown is the template value of the setting: partialCreditMax as text when on,
// "" when off.
func partialCreditShown() string {
	if !benchPartialCredit {
		return ""
	}
	return partialCreditText(partialCreditMax)
}

// partialCreditWords is how the texts say what an unsolved run's partial credit follows.
const partialCreditWords = "by the share of hidden tests it passes beyond those the untouched code passes"

// withPartialCredit is a score meaning (scoreMeaning, challengeScoreMeaning) with, when the
// setting is on, what an unsolved run counts beside what a repaired solve counts.
func withPartialCredit(meaning string) string {
	if !benchPartialCredit {
		return meaning
	}
	repaired := "a solve after the repair round counts " + creditText(repairCredit)
	return strings.Replace(meaning, repaired, repaired+"; an unsolved run up to "+partialCreditShown()+", "+partialCreditWords, 1)
}

// addPartialCredit adds the setting to the /api/rounds reply when on: partial_credit, the
// most a failed run counts.
func addPartialCredit(reply map[string]any) {
	if benchPartialCredit {
		reply["partial_credit"] = partialCreditMax
	}
}

// partialFingerprint is the part of the effort cache key that partial credit adds: the
// baselines and the challenges' content hashes they are checked against; "" when off.
func (a *app) partialFingerprint() (string, error) {
	if !benchPartialCredit {
		return "", nil
	}
	var baselines, hashes sql.NullString
	e := a.db.QueryRow(`SELECT (SELECT group_concat(x,',') FROM (SELECT challenge_id||':'||hidden_passed||':'||hidden_total||':'||content_hash AS x FROM challenge_baselines ORDER BY challenge_id)),(SELECT group_concat(x,',') FROM (SELECT id||':'||content_hash AS x FROM challenges ORDER BY id))`).Scan(&baselines, &hashes)
	if e != nil {
		return "", e
	}
	return strings.Join([]string{"partial", strconv.FormatFloat(partialCreditMax, 'g', -1, 64), baselines.String, hashes.String}, "|"), nil
}
