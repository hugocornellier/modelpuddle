package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// A challenge's baseline is the hidden tests its untouched repo passes: the grade of an empty
// patch, with the same grader, image and script a run gets. Partial credit (partial_credit.go)
// counts only the hidden tests a failed run passes beyond it. A baseline holds for the content
// hash it was measured on, so a new version of the challenge (admin update-runner) needs a new
// one; rename and remove drop it with the challenge row.

// baselineGrader grades a checked challenge's untouched repo.
type baselineGrader func(ctx context.Context, target gradingTarget) (gradingResult, error)

// dockerBaselineGrade grades an empty patch in the challenge's image, as the grader would
// grade a run: the grading scripts apply final.patch only when it is not empty.
func dockerBaselineGrade(ctx context.Context, target gradingTarget) (gradingResult, error) {
	definition, e := lookupChallengeKind(target.kind)
	if e != nil {
		return gradingResult{}, e
	}
	return dockerGrade(ctx, target.dir, target.image, nil, osCommandRunner{}, "", definition.GradingScript)
}

// baselineIDs is the challenges a baseline command covers: the ones named, or every
// published challenge in ID order.
func baselineIDs(db *sql.DB, ids []string) ([]string, error) {
	if len(ids) > 0 {
		for _, id := range ids {
			if !safeID.MatchString(id) {
				return nil, fmt.Errorf("invalid challenge id %q", id)
			}
		}
		return ids, nil
	}
	rows, e := db.Query("SELECT id FROM challenges ORDER BY id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			return nil, e
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// otherTotals says how many graded runs of the challenge were graded against another hidden
// total than total, which partial credit then leaves at 0: "", or "; 4 graded runs have
// another hidden total (7), so they get no partial credit".
func otherTotals(db *sql.DB, id string, total int) (string, error) {
	rows, e := db.Query("SELECT hidden_total,count(*) FROM runs WHERE challenge_id=? AND status IN ('passed','failed') AND hidden_total IS NOT NULL AND hidden_total<>? GROUP BY hidden_total ORDER BY hidden_total", id, total)
	if e != nil {
		return "", e
	}
	defer rows.Close()
	var n int
	var totals []string
	for rows.Next() {
		var t, count int
		if e = rows.Scan(&t, &count); e != nil {
			return "", e
		}
		n += count
		totals = append(totals, strconv.Itoa(t))
	}
	if e = rows.Err(); e != nil || n == 0 {
		return "", e
	}
	return fmt.Sprintf("; %d graded %s another hidden total (%s), so %s no partial credit", n, plural(n, "run has", "runs have"), strings.Join(totals, ", "), plural(n, "it gets", "they get")), nil
}

// storeBaseline writes a challenge's baseline for the content hash digest, and fails when the
// challenge is no longer at that hash (it changed while being measured).
func storeBaseline(db *sql.DB, id, digest string, passed, total int, source string) error {
	result, e := db.Exec(`INSERT INTO challenge_baselines(challenge_id,hidden_passed,hidden_total,content_hash,source,measured_at) SELECT id,?,?,content_hash,?,? FROM challenges WHERE id=? AND content_hash=?
		ON CONFLICT(challenge_id) DO UPDATE SET hidden_passed=excluded.hidden_passed,hidden_total=excluded.hidden_total,content_hash=excluded.content_hash,source=excluded.source,measured_at=excluded.measured_at`, passed, total, source, now(), id, digest)
	if e != nil {
		return e
	}
	if n, e := result.RowsAffected(); e != nil {
		return e
	} else if n != 1 {
		return fmt.Errorf("challenge %s changed while its baseline was measured", id)
	}
	return nil
}

// previousBaseline is the stored baseline's words for a line, when it differs: "", or "; was
// 3 of 6" (or "; was 3 of 6 on an older version").
func previousBaseline(db *sql.DB, id, digest string, passed, total int) string {
	var p, t int
	var hash string
	if db.QueryRow("SELECT hidden_passed,hidden_total,content_hash FROM challenge_baselines WHERE challenge_id=?", id).Scan(&p, &t, &hash) != nil {
		return ""
	}
	switch {
	case hash != digest:
		return fmt.Sprintf("; was %d of %d on an older version", p, t)
	case p != passed || t != total:
		return fmt.Sprintf("; was %d of %d", p, t)
	}
	return ""
}

// measureBaselines grades each challenge's untouched repo with grade and prints one line per
// challenge; with apply it stores each baseline (challenge_baselines, and nothing else). A
// rerun measures again and replaces the stored baselines. A challenge that cannot be measured
// keeps its stored baseline, and the command fails after the others.
func measureBaselines(ctx context.Context, c config, db *sql.DB, ids []string, apply bool, out io.Writer, grade baselineGrader) error {
	ids, e := baselineIDs(db, ids)
	if e != nil {
		return e
	}
	failed := 0
	for _, id := range ids {
		target, e := checkedGradingTarget(c, db, id)
		if e != nil {
			fmt.Fprintf(out, "%s: not measured: %v\n", id, e)
			failed++
			continue
		}
		result, e := grade(ctx, target)
		if e == nil && result.HiddenTotal <= 0 {
			e = errors.New("the hidden tests reported no tests")
		}
		if e != nil {
			fmt.Fprintf(out, "%s: not measured: %v\n", id, e)
			failed++
			continue
		}
		line := fmt.Sprintf("%s: untouched repo passes %d of %d hidden tests (public %d of %d)", id, result.HiddenPassed, result.HiddenTotal, result.PublicPassed, result.PublicTotal)
		if result.NotLoaded > 0 {
			line += fmt.Sprintf("; %d test %s loaded no tests", result.NotLoaded, plural(result.NotLoaded, "file", "files"))
		}
		line += previousBaseline(db, id, target.digest, result.HiddenPassed, result.HiddenTotal)
		others, e := otherTotals(db, id, result.HiddenTotal)
		if e != nil {
			return e
		}
		line += others
		if apply {
			if e = storeBaseline(db, id, target.digest, result.HiddenPassed, result.HiddenTotal, "measured"); e != nil {
				fmt.Fprintf(out, "%s: not stored: %v\n", id, e)
				failed++
				continue
			}
			line += "; stored"
		} else {
			line += "; dry run, --yes stores it"
		}
		fmt.Fprintln(out, line)
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d %s not measured", failed, len(ids), plural(len(ids), "challenge", "challenges"))
	}
	return nil
}

// setBaseline stores a baseline given by hand (source manual) for the challenge's current
// content hash: the hidden tests passed and the total they were counted against.
func setBaseline(db *sql.DB, id, passedText, totalText string, apply bool, out io.Writer) error {
	if !safeID.MatchString(id) {
		return fmt.Errorf("invalid challenge id %q", id)
	}
	passed, e1 := strconv.Atoi(passedText)
	total, e2 := strconv.Atoi(totalText)
	if e1 != nil || e2 != nil || passed < 0 || total <= 0 || passed > total {
		return fmt.Errorf("the baseline must be 0 <= passed <= total and total > 0, not %q of %q", passedText, totalText)
	}
	var digest string
	if e := db.QueryRow("SELECT content_hash FROM challenges WHERE id=?", id).Scan(&digest); e == sql.ErrNoRows {
		return fmt.Errorf("challenge %s is not published", id)
	} else if e != nil {
		return e
	}
	line := fmt.Sprintf("%s: baseline %d of %d hidden tests, set by hand", id, passed, total) + previousBaseline(db, id, digest, passed, total)
	others, e := otherTotals(db, id, total)
	if e != nil {
		return e
	}
	line += others
	if apply {
		if e = storeBaseline(db, id, digest, passed, total, "manual"); e != nil {
			return e
		}
		line += "; stored"
	} else {
		line += "; dry run, --yes stores it"
	}
	fmt.Fprintln(out, line)
	return nil
}

// listBaselines prints each published challenge's stored baseline, and whether it still
// counts (it was measured on the challenge's current content).
func listBaselines(db *sql.DB, out io.Writer) error {
	rows, e := db.Query("SELECT c.id,b.hidden_passed,b.hidden_total,b.source,b.measured_at,COALESCE(b.content_hash=c.content_hash,0) FROM challenges c LEFT JOIN challenge_baselines b ON b.challenge_id=c.id ORDER BY c.id")
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var passed, total, at sql.NullInt64
		var source sql.NullString
		var current bool
		if e = rows.Scan(&id, &passed, &total, &source, &at, &current); e != nil {
			return e
		}
		if !total.Valid {
			fmt.Fprintf(out, "%s: no baseline\n", id)
			continue
		}
		state := "counts"
		if !current {
			state = "does not count: measured on an older version"
		}
		fmt.Fprintf(out, "%s: %d of %d hidden tests (%s %s); %s\n", id, passed.Int64, total.Int64, source.String, time.Unix(at.Int64, 0).UTC().Format("2006-01-02"), state)
	}
	return rows.Err()
}
