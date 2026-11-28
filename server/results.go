package main

import (
	"database/sql"
	"fmt"
	"strings"
)

// couldNotRunDetail explains a failed run without test counts: grading stopped before
// any test ran (see the /about#could-not-run glossary entry).
const (
	couldNotRunResult = "Tests could not run"
	couldNotRunDetail = "The patch broke the build or the test setup."
)

// noPatchResult and noPatchDetail name a failed bench run that changed no file (error
// no_patch): there was nothing to grade, so it is its own outcome, never "Tests could not run"
// (see the /about#no-patch glossary entry).
const (
	noPatchResult = "No patch"
	noPatchDetail = "The model never edited a file, so there was nothing to test."
)

// resultHelp is the glossary entry a failed run's result links to: its /about anchor and the
// link's tooltip. The zero value links nowhere.
type resultHelp struct{ Anchor, Title string }

// runOutcome is a run's outcome as every page names it: the result, the sentence under it,
// and the result's glossary link. The run page, the model's run history and the player's
// recent runs all take it from outcomeOf, so no page can word a run differently.
type runOutcome struct {
	Result, Detail string
	Help           resultHelp
}

// outcomeOf is displayResult with the glossary link; the link's tooltip is the detail the run
// page shows, so a profile's tooltip and the run page say the same thing.
func outcomeOf(status, errorCode string, includedPassed, includedTotal, fullPassed, fullTotal sql.NullInt64, suite int64) runOutcome {
	result, detail := displayResult(status, errorCode, includedPassed, includedTotal, fullPassed, fullTotal, suite)
	o := runOutcome{Result: result, Detail: detail}
	switch {
	case status != "failed":
	case result == noPatchResult:
		o.Help = resultHelp{"no-patch", "the model never edited a file"}
	case result == couldNotRunResult:
		if detail == "" {
			detail = couldNotRunDetail
		}
		anchor := "could-not-run"
		if detail == patchGradeErrorText["invalid_test_report"] {
			anchor = "no-usable-report"
		}
		o.Help = resultHelp{anchor, strings.ToLower(detail[:1]) + strings.TrimSuffix(detail[1:], ".")}
	}
	return o
}

// suiteSizes maps each challenge to its full suite size: the most tests any graded run of it
// reported. A patch that breaks the build or a test file reports a collapsed suite ("0 of 1").
func suiteSizes(db *sql.DB) map[string]int64 {
	sizes := map[string]int64{}
	rows, e := db.Query("SELECT challenge_id,max(hidden_total) FROM runs WHERE hidden_total>0 GROUP BY challenge_id")
	if e != nil {
		return sizes
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var size int64
		if rows.Scan(&id, &size) == nil {
			sizes[id] = size
		}
	}
	return sizes
}

// suiteSize is suiteSizes for one challenge.
func suiteSize(db *sql.DB, challenge string) int64 {
	var size sql.NullInt64
	db.QueryRow("SELECT max(hidden_total) FROM runs WHERE challenge_id=?", challenge).Scan(&size)
	return size.Int64
}

// displayResult uses the full server suite for the player-facing verdict; suite is the
// challenge's full suite size (see suiteSizes), so counts always read "N of the whole suite".
// errorCode is the run's error_code: a failed run with no patch, or one whose patch broke
// grading, says so in the same words on every page.
func displayResult(status, errorCode string, includedPassed, includedTotal, fullPassed, fullTotal sql.NullInt64, suite int64) (string, string) {
	if status == "failed" && errorCode == "no_patch" {
		return noPatchResult, noPatchDetail
	}
	if status == "failed" && patchGradeErrors[errorCode] {
		return couldNotRunResult, patchGradeErrorText[errorCode]
	}
	switch status {
	case "passed":
		return "All tests passed", ""
	case "failed":
		if fullPassed.Valid && fullTotal.Valid && fullTotal.Int64 > 0 {
			total := max(fullTotal.Int64, suite)
			if fullPassed.Int64 == 0 && fullTotal.Int64 < total {
				return couldNotRunResult, couldNotRunDetail
			}
			detail := ""
			if includedPassed.Valid && includedTotal.Valid && includedTotal.Int64 > 0 && includedPassed.Int64 == includedTotal.Int64 {
				detail = "Passed the included tests, but not the full suite."
			}
			return fmt.Sprintf("%d of %d tests passed", fullPassed.Int64, total), detail
		}
		return couldNotRunResult, couldNotRunDetail
	case "queued", "grading":
		return "Tests pending", ""
	default:
		return couldNotRunResult, ""
	}
}
