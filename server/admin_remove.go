package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// removeChallenges is `admin remove-challenges <id>... [--yes]`: it removes published
// challenges entirely (owner's decision, 2026-12-13: webdev-002, c-001 and decompile-002, whose failures come
// from running out of context or time rather than from wrong fixes). For each id it deletes
// every run with its run directory, the challenge's tags, the aliases that lead to or from it
// and its challenge row, then its published folder (challenges/<id>), its bundles
// (bundles/<id>-<hash>.tar.gz), its self-test copies (import/<id> and import/<id>-runner) and
// its grading images (every tag of modelpuddle-challenge-<id>). A row in removed_challenges
// records the removal: the id cannot be published again, the server drops it from the
// PUDDLE_V2_* lists at start (applyRemovedChallenges), and a rerun still finds the files and
// images to clean up. The scores, ranks and counts are computed from the runs, so they follow.
//
// Run it through the grader unit (it removes Docker images) with both services stopped, after
// a database backup: ops/remove-challenges.sh does all of that. Without --yes it prints what
// it would delete and changes nothing. It is safe to run again: a removed id has nothing left
// to delete and the command says so. Rows of other challenges are never touched.
func removeChallenges(ctx context.Context, c config, db *sql.DB, ids []string, yes bool, out io.Writer, commands commandRunner) error {
	if len(ids) == 0 {
		return errors.New("name at least one challenge id")
	}
	for i, id := range ids {
		if !safeID.MatchString(id) {
			return fmt.Errorf("%q is not a challenge id", id)
		}
		if slices.Contains(ids[:i], id) {
			return fmt.Errorf("%s is listed twice", id)
		}
	}
	docker := commands.LookPath("docker") == nil
	if err := removeOtherCounts(db, ids, "Before", out); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var plans []*removePlan
	for _, id := range ids {
		p, err := planRemoval(ctx, c, tx, id, docker, commands)
		if err != nil {
			return err
		}
		plans = append(plans, p)
		p.print(out)
	}
	total := removeTotals(plans)
	fmt.Fprintf(out, "Total: %d runs, %d run directories, %d challenge rows, %d tags, %d aliases, %d other folders and bundles, %d images\n", total.runs, total.runDirs, total.challenges, total.tags, total.aliases, total.files, total.images)
	if !docker {
		fmt.Fprintln(out, "Docker is not available here: grading images are left in place. Run this through the grader unit to remove them.")
	}
	if !yes {
		_, err = fmt.Fprintln(out, "Dry run: no changes. Add --yes to delete.")
		return err
	}
	// Run directories go first, while the rows still name them: if one cannot be removed,
	// nothing in the database has changed and a rerun picks up where this one stopped.
	removedDirs := 0
	for _, p := range plans {
		for _, run := range p.runDirs {
			root, exists, err := inspectRunDirectory(c.dataDir, run)
			if err == nil && root != nil {
				if exists {
					if err = root.RemoveAll(run); err == nil {
						removedDirs++
					}
				}
				root.Close()
			}
			if err != nil {
				return fmt.Errorf("nothing deleted from the database; run %s directory: %w", run, err)
			}
		}
	}
	at := now()
	for _, p := range plans {
		if !p.published {
			continue
		}
		result, err := tx.Exec("DELETE FROM runs WHERE challenge_id=? AND status!='grading'", p.id)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil {
			return err
		} else if n != int64(len(p.runs)) {
			return fmt.Errorf("runs of %s changed during the delete", p.id)
		}
		if _, err = tx.Exec("DELETE FROM challenge_tags WHERE challenge_id=?", p.id); err != nil {
			return err
		}
		if _, err = tx.Exec("DELETE FROM challenge_aliases WHERE old_id=? OR new_id=?", p.id, p.id); err != nil {
			return err
		}
		if _, err = tx.Exec("DELETE FROM challenges WHERE id=?", p.id); err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT INTO removed_challenges(id,title,image,runs,removed_at) VALUES(?,?,?,?,?)", p.id, p.title, p.image, len(p.runs), at); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	var failed []string
	files, images := 0, 0
	for _, p := range plans {
		for _, f := range p.files {
			if err := removeDataEntry(c.dataDir, f); err != nil {
				failed = append(failed, fmt.Sprintf("%s: %v", f, err))
			} else {
				files++
			}
		}
		for _, image := range p.images {
			var stdout, stderr strings.Builder
			if err := commands.Run(ctx, "docker", []string{"rmi", image}, nil, &stdout, &stderr); err != nil {
				failed = append(failed, fmt.Sprintf("image %s: %v: %s", image, err, strings.TrimSpace(stderr.String())))
			} else {
				images++
			}
		}
	}
	fmt.Fprintf(out, "Deleted %d runs, %d run directories, %d challenge rows, %d tags, %d aliases, %d other folders and bundles, %d images.\n", total.runs, removedDirs, total.challenges, total.tags, total.aliases, files, images)
	if err = removeOtherCounts(db, ids, "After", out); err != nil {
		return err
	}
	if len(failed) > 0 {
		return fmt.Errorf("the database rows are deleted, but these were not removed (run the command again to retry): %s", strings.Join(failed, "; "))
	}
	return nil
}

// removePlan is what removing one challenge deletes.
type removePlan struct {
	id, title, image string
	published        bool     // a challenge row exists; false: removed earlier
	removedAt        int64    // with published false, when it was removed
	runs             []string // run ids
	status           []string // "passed 9", ... in a fixed order
	runDirs          []string // the run ids that have a directory
	tags, aliases    int      // rows
	files            []string // data-dir relative paths of the folders and bundles
	images           []string // grading image tags
	imageNote        string   // why no images are listed, "" when they were looked up
}

var removeStatuses = []string{"passed", "failed", "rejected", "queued"}

func planRemoval(ctx context.Context, c config, tx *sql.Tx, id string, docker bool, commands commandRunner) (*removePlan, error) {
	p := &removePlan{id: id}
	err := tx.QueryRow("SELECT title,image FROM challenges WHERE id=?", id).Scan(&p.title, &p.image)
	switch {
	case err == nil:
		p.published = true
	case errors.Is(err, sql.ErrNoRows):
		if e := tx.QueryRow("SELECT title,image,removed_at FROM removed_challenges WHERE id=?", id).Scan(&p.title, &p.image, &p.removedAt); errors.Is(e, sql.ErrNoRows) {
			return nil, fmt.Errorf("%s is not a published challenge and was never removed", id)
		} else if e != nil {
			return nil, e
		}
	default:
		return nil, err
	}
	rows, err := tx.Query("SELECT id,status FROM runs WHERE challenge_id=? ORDER BY submitted_at,id", id)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for rows.Next() {
		var run, status string
		if err = rows.Scan(&run, &status); err != nil {
			rows.Close()
			return nil, err
		}
		if status == "grading" {
			rows.Close()
			return nil, fmt.Errorf("run %s of %s is grading; stop the grader and try again", run, id)
		}
		p.runs = append(p.runs, run)
		counts[status]++
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if !p.published && len(p.runs) > 0 {
		return nil, fmt.Errorf("%s was removed but has %d runs again; refusing", id, len(p.runs))
	}
	for _, s := range removeStatuses {
		p.status = append(p.status, fmt.Sprintf("%s %d", s, counts[s]))
		delete(counts, s)
	}
	for _, s := range sortedKeys(counts) {
		p.status = append(p.status, fmt.Sprintf("%s %d", s, counts[s]))
	}
	for _, run := range p.runs {
		root, exists, err := inspectRunDirectory(c.dataDir, run)
		if err != nil {
			return nil, fmt.Errorf("run %s: %w", run, err)
		}
		if root != nil {
			root.Close()
		}
		if exists {
			p.runDirs = append(p.runDirs, run)
		}
	}
	if err = tx.QueryRow("SELECT count(*) FROM challenge_tags WHERE challenge_id=?", id).Scan(&p.tags); err != nil {
		return nil, err
	}
	if err = tx.QueryRow("SELECT count(*) FROM challenge_aliases WHERE old_id=? OR new_id=?", id, id).Scan(&p.aliases); err != nil {
		return nil, err
	}
	if p.files, err = challengeFiles(c.dataDir, id); err != nil {
		return nil, err
	}
	if !docker {
		p.imageNote = "not looked up (no Docker here)"
		return p, nil
	}
	var stdout, stderr strings.Builder
	repo := "modelpuddle-challenge-" + id
	if err = commands.Run(ctx, "docker", []string{"image", "ls", "--format", "{{.Repository}}:{{.Tag}}", repo}, nil, &stdout, &stderr); err != nil {
		return nil, fmt.Errorf("list the images of %s: %w: %s", id, err, strings.TrimSpace(stderr.String()))
	}
	tag := regexp.MustCompile(`^` + regexp.QuoteMeta(repo) + `:[A-Za-z0-9_.-]{1,128}$`)
	for _, line := range strings.Split(stdout.String(), "\n") {
		if line = strings.TrimSpace(line); tag.MatchString(line) {
			p.images = append(p.images, line)
		}
	}
	slices.Sort(p.images)
	return p, nil
}

func (p *removePlan) print(out io.Writer) {
	if p.published {
		fmt.Fprintf(out, "Challenge %s %q: published\n", p.id, p.title)
	} else {
		fmt.Fprintf(out, "Challenge %s %q: already removed %s; no rows left\n", p.id, p.title, time.Unix(p.removedAt, 0).UTC().Format(time.RFC3339))
	}
	challenges := 0
	if p.published {
		challenges = 1
	}
	fmt.Fprintf(out, "  runs: %d (%s)\n", len(p.runs), strings.Join(p.status, ", "))
	fmt.Fprintf(out, "  rows: runs %d, challenge_tags %d, challenge_aliases %d, challenges %d\n", len(p.runs), p.tags, p.aliases, challenges)
	fmt.Fprintf(out, "  run directories: %d of %d runs\n", len(p.runDirs), len(p.runs))
	fmt.Fprintf(out, "  folders and bundles: %d\n", len(p.files))
	for _, f := range p.files {
		fmt.Fprintf(out, "    %s\n", f)
	}
	if p.imageNote != "" {
		fmt.Fprintf(out, "  images: %s\n", p.imageNote)
	} else {
		fmt.Fprintf(out, "  images: %d\n", len(p.images))
		for _, image := range p.images {
			fmt.Fprintf(out, "    %s\n", image)
		}
	}
}

type removeTotal struct{ runs, runDirs, challenges, tags, aliases, files, images int }

func removeTotals(plans []*removePlan) removeTotal {
	var t removeTotal
	for _, p := range plans {
		t.runs += len(p.runs)
		t.runDirs += len(p.runDirs)
		if p.published {
			t.challenges++
		}
		t.tags += p.tags
		t.aliases += p.aliases
		t.files += len(p.files)
		t.images += len(p.images)
	}
	return t
}

// challengeFiles lists what the data folder holds for challenge id, relative to it: the
// published folder, its bundles and its self-test copies. A symlink in the way is an error.
func challengeFiles(dataDir, id string) ([]string, error) {
	var found []string
	bundle := regexp.MustCompile(`^` + regexp.QuoteMeta(id) + `-[0-9a-f]{16}\.tar\.gz$`)
	for _, want := range []struct {
		dir   string
		match func(fs.DirEntry) bool
	}{
		{"challenges", func(e fs.DirEntry) bool { return e.Name() == id }},
		{"bundles", func(e fs.DirEntry) bool { return bundle.MatchString(e.Name()) }},
		{"import", func(e fs.DirEntry) bool { return e.Name() == id || e.Name() == id+"-runner" }},
	} {
		parent := filepath.Join(dataDir, want.dir)
		if err := noLink(parent, true); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, fmt.Errorf("%s: %w", want.dir, err)
		}
		entries, err := os.ReadDir(parent)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if !want.match(e) {
				continue
			}
			if e.Type()&fs.ModeSymlink != 0 {
				return nil, fmt.Errorf("%s/%s is a symlink; refusing", want.dir, e.Name())
			}
			found = append(found, want.dir+"/"+e.Name())
		}
	}
	return found, nil
}

// removeDataEntry removes one path challengeFiles listed, inside its parent folder only.
func removeDataEntry(dataDir, rel string) error {
	dir, name := filepath.Split(rel)
	parent := filepath.Join(dataDir, dir)
	if err := noLink(parent, true); err != nil {
		return err
	}
	root, err := os.OpenRoot(parent)
	if err != nil {
		return err
	}
	defer root.Close()
	st, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if st.Mode()&fs.ModeSymlink != 0 {
		return errors.New("became a symlink; refusing")
	}
	return root.RemoveAll(name)
}

// removeOtherCounts prints how many runs the other challenges have, so the output shows they
// are untouched.
func removeOtherCounts(db *sql.DB, ids []string, label string, out io.Writer) error {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	in := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	var other, named, challenges int
	err := db.QueryRow("SELECT (SELECT count(*) FROM runs WHERE challenge_id NOT IN ("+in+")),(SELECT count(*) FROM runs WHERE challenge_id IN ("+in+")),(SELECT count(*) FROM challenges)", append(args, args...)...).Scan(&other, &named, &challenges)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "%s: %d published challenges; runs on the named challenges %d, on every other challenge %d\n", label, challenges, named, other)
	return err
}

// applyRemovedChallenges drops the removed challenges from the v2 lists read from the
// environment (PUDDLE_V2_QUALIFYING, PUDDLE_V2_CHALLENGES, PUDDLE_V2_EXTRA), so a removed id
// left there does not hold the v2 round back as an unpublished challenge would. Each one
// dropped is logged, as a reminder to edit the environment file.
func applyRemovedChallenges(db *sql.DB) error {
	rows, err := db.Query("SELECT id FROM removed_challenges")
	if err != nil {
		return err
	}
	defer rows.Close()
	removed := map[string]bool{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return err
		}
		removed[id] = true
	}
	if err = rows.Err(); err != nil {
		return err
	}
	drop := func(name string, ids []string) []string {
		return slices.DeleteFunc(ids, func(id string) bool {
			if removed[id] {
				log.Printf("%s lists %s, a removed challenge: ignored; take it out of the environment file", name, id)
				return true
			}
			return false
		})
	}
	v2Config.Qualifying = drop("PUDDLE_V2_QUALIFYING", v2Config.Qualifying)
	v2Config.Challenges = drop("PUDDLE_V2_CHALLENGES", v2Config.Challenges)
	v2Config.Extra = drop("PUDDLE_V2_EXTRA", v2Config.Extra)
	return nil
}

// refuseRemovedChallenge is an error when id was removed with admin remove-challenges: a
// removed challenge is not published again under the same id.
func refuseRemovedChallenge(db *sql.DB, id string) error {
	var at int64
	err := db.QueryRow("SELECT removed_at FROM removed_challenges WHERE id=?", id).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	return fmt.Errorf("%s was removed on %s (admin remove-challenges); a removed challenge is not published again, use a new id", id, time.Unix(at, 0).UTC().Format("2006-01-02"))
}
