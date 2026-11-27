package main

import (
	"database/sql"
	"fmt"
)

// couldNotRunDetail explains a failed run without test counts: grading stopped before
// any test ran (see the /about#could-not-run glossary entry).
const couldNotRunDetail = "The patch broke the build or the test setup."

// displayResult uses the full server suite for the player-facing verdict.
func displayResult(status string, includedPassed, includedTotal, fullPassed, fullTotal sql.NullInt64) (string, string) {
	switch status {
	case "passed":
		return "All tests passed", ""
	case "failed":
		if fullPassed.Valid && fullTotal.Valid && fullTotal.Int64 > 0 {
			detail := ""
			if includedPassed.Valid && includedTotal.Valid && includedTotal.Int64 > 0 && includedPassed.Int64 == includedTotal.Int64 {
				detail = "Passed the included tests, but not the full suite."
			}
			return fmt.Sprintf("%d of %d tests passed", fullPassed.Int64, fullTotal.Int64), detail
		}
		return "Tests could not run", couldNotRunDetail
	case "queued", "grading":
		return "Tests pending", ""
	default:
		return "Tests could not run", ""
	}
}
