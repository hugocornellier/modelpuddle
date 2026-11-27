package main

import (
	"database/sql"
	"fmt"
)

// couldNotRunDetail explains a failed run without test counts: grading stopped before
// any test ran (see the /about#could-not-run glossary entry).
const couldNotRunDetail = "The patch broke the build or the test setup."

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
func displayResult(status string, includedPassed, includedTotal, fullPassed, fullTotal sql.NullInt64, suite int64) (string, string) {
	switch status {
	case "passed":
		return "All tests passed", ""
	case "failed":
		if fullPassed.Valid && fullTotal.Valid && fullTotal.Int64 > 0 {
			total := max(fullTotal.Int64, suite)
			if fullPassed.Int64 == 0 && fullTotal.Int64 < total {
				return "Tests could not run", couldNotRunDetail
			}
			detail := ""
			if includedPassed.Valid && includedTotal.Valid && includedTotal.Int64 > 0 && includedPassed.Int64 == includedTotal.Int64 {
				detail = "Passed the included tests, but not the full suite."
			}
			return fmt.Sprintf("%d of %d tests passed", fullPassed.Int64, total), detail
		}
		return "Tests could not run", couldNotRunDetail
	case "queued", "grading":
		return "Tests pending", ""
	default:
		return "Tests could not run", ""
	}
}
