package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// renameChallenge gives a published challenge a new ID, keeping its content, image, bundle
// and every run. The published copy is staged with the id line of challenge.yaml rewritten
// (so the content hash changes), the grading image is tagged under the new name, the bundle
// is rebuilt, and one transaction updates the challenge row, its runs and the alias table;
// the self-test import copy follows. Without apply it only prints the plan.
func renameChallenge(ctx context.Context, c config, db *sql.DB, oldID, newID string, apply bool, out io.Writer, commands commandRunner) error {
	if !safeID.MatchString(oldID) || !safeID.MatchString(newID) || oldID == newID {
		return errors.New("invalid challenge ids")
	}
	var digest, image string
	if e := db.QueryRow("SELECT content_hash,image FROM challenges WHERE id=?", oldID).Scan(&digest, &image); e != nil {
		return fmt.Errorf("challenge %s: %w", oldID, e)
	}
	var taken, grading, runs int
	if e := db.QueryRow("SELECT count(*) FROM challenges WHERE id=?", newID).Scan(&taken); e != nil || taken > 0 {
		return fmt.Errorf("challenge id %s is already published", newID)
	}
	if e := refuseRemovedChallenge(db, newID); e != nil {
		return e
	}
	if e := db.QueryRow("SELECT count(*) FROM runs WHERE challenge_id=? AND status='grading'", oldID).Scan(&grading); e != nil || grading > 0 {
		return errors.New("a run of this challenge is being graded; try again later")
	}
	if e := db.QueryRow("SELECT count(*) FROM runs WHERE challenge_id=?", oldID).Scan(&runs); e != nil {
		return e
	}
	root := filepath.Join(c.dataDir, "challenges")
	oldDir, newDir := filepath.Join(root, oldID), filepath.Join(root, newID)
	if e := noLink(root, true); e != nil {
		return e
	}
	if e := noLink(oldDir, true); e != nil {
		return e
	}
	if _, e := os.Stat(newDir); e == nil {
		return errors.New("challenge directory for the new id already exists")
	}
	files, e := releaseFiles(oldDir)
	if e != nil {
		return e
	}
	if actual, e := challengeHash(oldDir, files); e != nil || actual != digest {
		return errors.New("published challenge content hash mismatch; refusing to rename")
	}
	stage, e := mkdirSharedTemp(root, ".rename-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(stage)
	if e = copyRelease(oldDir, stage, files); e != nil {
		return e
	}
	if e = rewriteChallengeID(filepath.Join(stage, "challenge.yaml"), oldID, newID); e != nil {
		return e
	}
	meta, e := readChallenge(stage)
	if e != nil || meta.ID != newID {
		return fmt.Errorf("staged challenge metadata: %v", e)
	}
	newFiles, e := releaseFiles(stage)
	if e != nil {
		return e
	}
	newDigest, e := challengeHash(stage, newFiles)
	if e != nil {
		return e
	}
	bundle, bundleHash, e := buildChallengeBundle(stage, meta)
	if e != nil {
		return e
	}
	newImage := "modelpuddle-challenge-" + newID + ":" + newDigest[:16]
	fmt.Fprintf(out, "rename %s -> %s: %d runs move, image %s -> %s, bundle %s-%s.tar.gz\n", oldID, newID, runs, image, newImage, newID, bundleHash[:16])
	if !apply {
		fmt.Fprintln(out, "dry run: nothing changed; add --yes to apply")
		return nil
	}
	if e = commands.LookPath("docker"); e != nil {
		return errors.New("Docker unavailable: run this through the grader unit")
	}
	var stdout, stderr strings.Builder
	if e = commands.Run(ctx, "docker", []string{"tag", image, newImage}, nil, &stdout, &stderr); e != nil {
		return fmt.Errorf("docker tag failed: %w: %s", e, stderr.String())
	}
	// Until the transaction commits, a failure undoes every step taken so far: the new
	// image tag, the new challenge directory and the new bundle. The old ones are untouched.
	committed, moved, bundlePath := false, false, ""
	defer func() {
		if committed {
			return
		}
		if bundlePath != "" {
			os.Remove(bundlePath)
		}
		if moved {
			os.RemoveAll(newDir)
		}
		var o, er strings.Builder
		if e := commands.Run(context.Background(), "docker", []string{"rmi", newImage}, nil, &o, &er); e != nil {
			fmt.Fprintf(out, "warning: image tag %s not removed: %v\n", newImage, e)
		}
	}()
	if e = os.Rename(stage, newDir); e != nil {
		return e
	}
	moved = true
	if bundlePath, e = storeChallengeBundle(c.dataDir, newID, bundleHash, bundle); e != nil {
		return e
	}
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	// Runs reference challenges by id, so the new row exists before they move and the old
	// row goes last (foreign keys are enforced).
	if _, e = tx.Exec("INSERT INTO challenges(id,title,difficulty,description,content_hash,image,featured_model,harness_version,created_at,node_version,bundle_sha256,bundle_size,context_window,kind) SELECT ?,title,difficulty,description,?,?,featured_model,harness_version,created_at,node_version,?,?,context_window,kind FROM challenges WHERE id=?", newID, newDigest, newImage, bundleHash, len(bundle), oldID); e != nil {
		return e
	}
	if _, e = tx.Exec("UPDATE runs SET challenge_id=? WHERE challenge_id=?", newID, oldID); e != nil {
		return e
	}
	if _, e = tx.Exec("UPDATE challenge_tags SET challenge_id=? WHERE challenge_id=?", newID, oldID); e != nil {
		return e
	}
	if _, e = tx.Exec("DELETE FROM challenges WHERE id=?", oldID); e != nil {
		return e
	}
	// An alias left by an earlier rename of either id is stale now: oldID becomes the alias
	// and newID is a real challenge. Older aliases that led to oldID follow it to newID.
	if _, e = tx.Exec("DELETE FROM challenge_aliases WHERE old_id IN (?,?)", oldID, newID); e != nil {
		return e
	}
	if _, e = tx.Exec("UPDATE challenge_aliases SET new_id=? WHERE new_id=?", newID, oldID); e != nil {
		return e
	}
	if _, e = tx.Exec("INSERT INTO challenge_aliases(old_id,new_id,renamed_at) VALUES(?,?,?)", oldID, newID, time.Now().UnixNano()); e != nil {
		return e
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	committed = true
	if e = os.RemoveAll(oldDir); e != nil {
		fmt.Fprintf(out, "warning: old challenge directory not removed: %v\n", e)
	}
	if old, e := filepath.Glob(filepath.Join(c.dataDir, "bundles", oldID+"-*.tar.gz")); e == nil {
		for _, p := range old {
			os.Remove(p)
		}
	}
	importOld, importNew := filepath.Join(c.dataDir, "import", oldID), filepath.Join(c.dataDir, "import", newID)
	if info, e := os.Lstat(importOld); e == nil && info.IsDir() {
		if e = os.Rename(importOld, importNew); e == nil {
			e = rewriteChallengeID(filepath.Join(importNew, "challenge.yaml"), oldID, newID)
		}
		if e != nil {
			fmt.Fprintf(out, "warning: import copy not renamed: %v\n", e)
		}
	}
	fmt.Fprintf(out, "renamed %s to %s: %d runs moved, /c/%s redirects\n", oldID, newID, runs, oldID)
	return nil
}

// rewriteChallengeID replaces the one `id: <old>` line of a challenge.yaml.
func rewriteChallengeID(path, oldID, newID string) error {
	b, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	lines := strings.Split(string(b), "\n")
	hits := 0
	for i, line := range lines {
		if strings.TrimSpace(line) == "id: "+oldID {
			lines[i] = "id: " + newID
			hits++
		}
	}
	if hits != 1 {
		return fmt.Errorf("challenge.yaml has %d id lines for %s", hits, oldID)
	}
	info, e := os.Stat(path)
	if e != nil {
		return e
	}
	return os.WriteFile(path, []byte(strings.Join(lines, "\n")), info.Mode().Perm())
}
