package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// runnerPath is the one file updateRunner may change.
const runnerPath = "scripts/run-tests.sh"

// updateRunner replaces the test runner (scripts/run-tests.sh) of a published challenge,
// keeping its id, repo, tests and every run. It is for a runner change that leaves every
// grade as it was, such as how a failure is worded, never whether a test passes: the source
// must match the published copy byte for byte apart from that one file. The staged copy gets
// a new content hash, the grading image is rebuilt under the new tag, the bundle is rebuilt
// (the CLI fetches it by its new sha256), the folder is swapped and the challenge row updated
// in one transaction. Stop the grader first: a grade that reads the folder mid-swap fails.
// The old image tag is left in place and printed, for the operator to remove. Without apply
// it only prints the plan.
func updateRunner(ctx context.Context, c config, db *sql.DB, id, source string, apply bool, out io.Writer, build imageBuilder, commands commandRunner) error {
	if !safeID.MatchString(id) {
		return errors.New("invalid challenge id")
	}
	var digest, image string
	if e := db.QueryRow("SELECT content_hash,image FROM challenges WHERE id=?", id).Scan(&digest, &image); e != nil {
		return fmt.Errorf("challenge %s: %w", id, e)
	}
	var grading, runs int
	if e := db.QueryRow("SELECT count(*) FROM runs WHERE challenge_id=? AND status='grading'", id).Scan(&grading); e != nil || grading > 0 {
		return errors.New("a run of this challenge is being graded; stop the grader and try again")
	}
	if e := db.QueryRow("SELECT count(*) FROM runs WHERE challenge_id=?", id).Scan(&runs); e != nil {
		return e
	}
	root := filepath.Join(c.dataDir, "challenges")
	dir := filepath.Join(root, id)
	if e := noLink(root, true); e != nil {
		return e
	}
	if e := noLink(dir, true); e != nil {
		return e
	}
	files, e := releaseFiles(dir)
	if e != nil {
		return e
	}
	if actual, e := challengeHash(dir, files); e != nil || actual != digest {
		return errors.New("published challenge content hash mismatch; refusing to update")
	}
	if e = rejectMacJunk(source); e != nil {
		return e
	}
	sourceFiles, e := releaseFiles(source)
	if e != nil {
		return e
	}
	if e = sameButRunner(dir, files, source, sourceFiles); e != nil {
		return e
	}
	stage, e := mkdirSharedTemp(root, ".runner-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(stage)
	if e = copyRelease(source, stage, sourceFiles); e != nil {
		return e
	}
	meta, e := readChallenge(stage)
	if e != nil || meta.ID != id {
		return fmt.Errorf("staged challenge metadata: %v", e)
	}
	newDigest, e := challengeHash(stage, sourceFiles)
	if e != nil {
		return e
	}
	bundle, bundleHash, e := buildChallengeBundle(stage, meta)
	if e != nil {
		return e
	}
	newImage := "modelpuddle-challenge-" + id + ":" + newDigest[:16]
	fmt.Fprintf(out, "update-runner %s: %s changes, %d runs kept, image %s -> %s, bundle %s-%s.tar.gz\n", id, runnerPath, runs, image, newImage, id, bundleHash[:16])
	if !apply {
		fmt.Fprintln(out, "dry run: nothing changed; add --yes to apply")
		return nil
	}
	if e = build(ctx, stage, newImage, meta.NodeVersion); e != nil {
		return e
	}
	// Until the transaction commits, a failure undoes every step taken so far: the new image
	// tag, the new bundle, and the folder swap. The published challenge is left as it was.
	backup := stage + ".old"
	committed, swapped, bundlePath := false, false, ""
	defer func() {
		if committed {
			return
		}
		if bundlePath != "" {
			os.Remove(bundlePath)
		}
		if swapped {
			if e := os.RemoveAll(dir); e == nil {
				e = os.Rename(backup, dir)
			}
			if e != nil {
				fmt.Fprintf(out, "warning: published folder not restored from %s: %v\n", backup, e)
			}
		}
		var o, er strings.Builder
		if e := commands.Run(context.Background(), "docker", []string{"rmi", newImage}, nil, &o, &er); e != nil {
			fmt.Fprintf(out, "warning: image tag %s not removed: %v\n", newImage, e)
		}
	}()
	if e = os.Rename(dir, backup); e != nil {
		return e
	}
	if e = os.Rename(stage, dir); e != nil {
		if e2 := os.Rename(backup, dir); e2 != nil {
			fmt.Fprintf(out, "warning: published folder not restored from %s: %v\n", backup, e2)
		}
		return e
	}
	swapped = true
	if bundlePath, e = storeChallengeBundle(c.dataDir, id, bundleHash, bundle); e != nil {
		return e
	}
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = tx.QueryRow("SELECT count(*) FROM runs WHERE challenge_id=? AND status='grading'", id).Scan(&grading); e != nil || grading > 0 {
		return errors.New("a run of this challenge started grading; stop the grader and try again")
	}
	result, e := tx.Exec("UPDATE challenges SET content_hash=?,image=?,bundle_sha256=?,bundle_size=? WHERE id=? AND content_hash=?", newDigest, newImage, bundleHash, len(bundle), id, digest)
	if e != nil {
		return e
	}
	if n, e := result.RowsAffected(); e != nil || n != 1 {
		return errors.New("challenge row changed during the update")
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	committed = true
	if e = os.RemoveAll(backup); e != nil {
		fmt.Fprintf(out, "warning: old challenge folder %s not removed: %v\n", backup, e)
	}
	if old, e := filepath.Glob(filepath.Join(c.dataDir, "bundles", id+"-*.tar.gz")); e == nil {
		for _, p := range old {
			if p != bundlePath {
				os.Remove(p)
			}
		}
	}
	fmt.Fprintf(out, "updated the runner of %s: %d runs kept; the old image %s is unused now (docker rmi it)\n", id, runs, image)
	return nil
}

// sameButRunner checks that source holds the published files exactly, with only runnerPath
// changed, so the update cannot alter the repo, the tests or the description.
func sameButRunner(dir string, files []string, source string, sourceFiles []string) error {
	if strings.Join(files, "\n") != strings.Join(sourceFiles, "\n") {
		return errors.New("source has a different set of files from the published challenge")
	}
	var differ []string
	runnerChanged := false
	for _, rel := range files {
		a, e := os.ReadFile(filepath.Join(dir, rel))
		if e != nil {
			return e
		}
		b, e := os.ReadFile(filepath.Join(source, rel))
		if e != nil {
			return e
		}
		if bytes.Equal(a, b) {
			continue
		}
		if filepath.ToSlash(rel) == runnerPath {
			runnerChanged = true
		} else {
			differ = append(differ, rel)
		}
	}
	if len(differ) > 0 {
		return fmt.Errorf("source differs from the published challenge outside %s: %s", runnerPath, strings.Join(differ, ", "))
	}
	if !runnerChanged {
		return fmt.Errorf("%s is unchanged; nothing to update", runnerPath)
	}
	return nil
}
