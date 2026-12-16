package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var safeProbe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)

func adminCommand(ctx context.Context, c config, db *sql.DB, args []string) error {
	if len(args) < 2 || args[0] != "admin" {
		return errors.New("usage: modelpuddle-server admin publish <challenge-dir> | admin set-tags <challenge-id> <tag-id>... [--yes] | admin set-tags <challenge-id> --clear [--yes] | admin tags [<challenge-id>] | admin build-bundles [--yes] | admin selftest <id> | admin storage-probe | admin delete-run <run-id> [--yes] | admin set-run-mode <run-id> blind|informed [--yes] | admin demo-user create [<display-name>] | admin demo-submit <display-name> blind|informed <run-dir> | admin demo-list | admin demo-purge [--yes] | admin scrap-freestyle [--yes] | admin backfill-inference [--yes] | admin backfill-compute [--yes] | admin backfill-model-size [--yes] | admin import-peak-memory <peak.tsv> [--yes] | admin peak-memory-uploader list | admin peak-memory-uploader add|remove <name> [--yes] | admin assign-generated-names [--yes] | admin assign-demo-names [--yes] | admin remove-avatar <name> [--yes] | admin rename-challenge <old-id> <new-id> [--yes] | admin update-runner <challenge-id> <challenge-dir> [--yes] | admin import-unranked <file.tsv> [--yes] | admin remove-challenges <challenge-id>... [--yes] | admin measure-baselines [<challenge-id>...] [--yes] | admin set-baseline <challenge-id> <passed> <total> [--yes] | admin baselines")
	}
	switch args[1] {
	case "measure-baselines":
		ids, apply := args[2:], false
		if len(ids) > 0 && ids[len(ids)-1] == "--yes" {
			ids, apply = ids[:len(ids)-1], true
		}
		return measureBaselines(ctx, c, db, ids, apply, os.Stdout, dockerBaselineGrade)
	case "set-baseline":
		if len(args) != 5 && (len(args) != 6 || args[5] != "--yes") {
			return errors.New("usage: admin set-baseline <challenge-id> <passed> <total> [--yes]")
		}
		return setBaseline(db, args[2], args[3], args[4], len(args) == 6, os.Stdout)
	case "baselines":
		if len(args) != 2 {
			return errors.New("usage: admin baselines")
		}
		return listBaselines(db, os.Stdout)
	case "set-tags":
		const usage = "usage: admin set-tags <challenge-id> <tag-id>... [--yes] | admin set-tags <challenge-id> --clear [--yes]"
		if len(args) < 4 {
			return errors.New(usage)
		}
		tags := args[3:]
		apply := tags[len(tags)-1] == "--yes"
		if apply {
			tags = tags[:len(tags)-1]
		}
		if len(tags) == 0 {
			return errors.New(usage)
		}
		if len(tags) == 1 && tags[0] == "--clear" {
			tags = nil
		}
		return setChallengeTags(ctx, db, args[2], tags, apply, os.Stdout)
	case "tags":
		if len(args) > 3 {
			return errors.New("usage: admin tags [<challenge-id>]")
		}
		id := ""
		if len(args) == 3 {
			id = args[2]
		}
		return listChallengeTags(ctx, db, id, os.Stdout)
	case "build-bundles":
		if len(args) != 2 && (len(args) != 3 || args[2] != "--yes") {
			return errors.New("usage: admin build-bundles [--yes]")
		}
		return buildPublishedBundles(ctx, c, db, len(args) == 3, os.Stdout)
	case "import-unranked":
		if len(args) != 3 && (len(args) != 4 || args[3] != "--yes") {
			return errors.New("usage: admin import-unranked <file.tsv> [--yes]")
		}
		return importUnranked(db, args[2], len(args) == 4, os.Stdout)
	case "rename-challenge":
		if len(args) != 4 && (len(args) != 5 || args[4] != "--yes") {
			return errors.New("usage: admin rename-challenge <old-id> <new-id> [--yes]")
		}
		return renameChallenge(ctx, c, db, args[2], args[3], len(args) == 5, os.Stdout, osCommandRunner{})
	case "update-runner":
		if len(args) != 4 && (len(args) != 5 || args[4] != "--yes") {
			return errors.New("usage: admin update-runner <challenge-id> <challenge-dir> [--yes]")
		}
		build := func(ctx context.Context, dir, image, version string) error {
			return dockerBuild(ctx, dir, image, version, osCommandRunner{})
		}
		return updateRunner(ctx, c, db, args[2], args[3], len(args) == 5, os.Stdout, build, osCommandRunner{})
	case "remove-avatar":
		if len(args) != 3 && (len(args) != 4 || args[3] != "--yes") {
			return errors.New("usage: admin remove-avatar <name> [--yes] | admin rename-challenge <old-id> <new-id> [--yes]")
		}
		return removeAvatar(db, args[2], len(args) == 4, os.Stdout)
	case "assign-generated-names":
		if len(args) != 2 && (len(args) != 3 || args[2] != "--yes") {
			return errors.New("usage: admin assign-generated-names [--yes]")
		}
		return assignGeneratedNames(db, len(args) == 3, os.Stdout)
	case "assign-demo-names":
		if len(args) != 2 && (len(args) != 3 || args[2] != "--yes") {
			return errors.New("usage: admin assign-demo-names [--yes]")
		}
		return assignDemoNames(db, len(args) == 3, os.Stdout)
	case "backfill-model-size":
		if len(args) != 2 && (len(args) != 3 || args[2] != "--yes") {
			return errors.New("usage: admin backfill-model-size [--yes]")
		}
		return backfillModelSize(c, db, len(args) == 3, os.Stdout)
	case "import-peak-memory":
		if len(args) != 3 && (len(args) != 4 || args[3] != "--yes") {
			return errors.New("usage: admin import-peak-memory <peak.tsv> [--yes]")
		}
		return importPeakMemory(db, args[2], len(args) == 4, os.Stdout)
	case "peak-memory-uploader":
		switch {
		case len(args) == 3 && args[2] == "list":
			return peakMemoryUploader(db, "list", "", false, os.Stdout)
		case (len(args) == 4 || (len(args) == 5 && args[4] == "--yes")) && (args[2] == "add" || args[2] == "remove"):
			return peakMemoryUploader(db, args[2], args[3], len(args) == 5, os.Stdout)
		}
		return errors.New("usage: admin peak-memory-uploader list | admin peak-memory-uploader add|remove <name> [--yes]")
	case "backfill-compute":
		if len(args) > 3 || (len(args) == 3 && args[2] != "--yes") {
			return errors.New("usage: admin backfill-compute [--yes]")
		}
		return backfillCompute(c, db, len(args) == 3, os.Stdout)
	case "backfill-inference":
		if len(args) != 2 && (len(args) != 3 || args[2] != "--yes") {
			return errors.New("usage: admin backfill-inference [--yes]")
		}
		return backfillInference(c, db, len(args) == 3, os.Stdout)
	case "demo-user":
		if (len(args) != 3 && len(args) != 4) || args[2] != "create" {
			return errors.New("usage: admin demo-user create [<display-name>]")
		}
		name := ""
		if len(args) == 4 {
			name = args[3]
		}
		return demoUserCreate(db, name, os.Stdout)
	case "demo-submit":
		if len(args) != 5 {
			return errors.New("usage: admin demo-submit <display-name> blind|informed <run-dir>")
		}
		return demoSubmit(c, db, args[2], args[3], args[4], os.Stdout)
	case "demo-list":
		if len(args) != 2 {
			return errors.New("usage: admin demo-list")
		}
		return demoList(db, os.Stdout)
	case "demo-purge":
		if len(args) != 2 && (len(args) != 3 || args[2] != "--yes") {
			return errors.New("usage: admin demo-purge [--yes]")
		}
		return demoPurge(c, db, len(args) == 3, os.Stdout)
	case "remove-challenges":
		ids := args[2:]
		apply := len(ids) > 0 && ids[len(ids)-1] == "--yes"
		if apply {
			ids = ids[:len(ids)-1]
		}
		if len(ids) == 0 || slices.Contains(ids, "--yes") {
			return errors.New("usage: admin remove-challenges <challenge-id>... [--yes]")
		}
		return removeChallenges(ctx, c, db, ids, apply, os.Stdout, osCommandRunner{})
	case "scrap-freestyle":
		if len(args) != 2 && (len(args) != 3 || args[2] != "--yes") {
			return errors.New("usage: admin scrap-freestyle [--yes]")
		}
		return scrapFreestyle(c, db, len(args) == 3, os.Stdout)
	case "set-run-mode":
		if len(args) != 4 && (len(args) != 5 || args[4] != "--yes") {
			return errors.New("usage: admin set-run-mode <run-id> blind|informed [--yes]")
		}
		return setRunMode(db, args[2], args[3], len(args) == 5, os.Stdout)
	case "delete-run":
		if len(args) != 3 && (len(args) != 4 || args[3] != "--yes") {
			return errors.New("usage: admin delete-run <run-id> [--yes]")
		}
		return deleteRun(c, db, args[2], len(args) == 4, os.Stdout)
	case "storage-probe":
		if len(args) != 2 {
			return errors.New("usage: admin storage-probe")
		}
		if e := storageProbe(c, db); e != nil {
			return e
		}
		fmt.Println("run storage probe passed; probe files and rows removed")
		return nil
	case "publish":
		if len(args) != 3 {
			return errors.New("usage: admin publish <challenge-dir>")
		}
		m, e := publishChallenge(ctx, c, db, args[2], func(ctx context.Context, dir, image, version string) error {
			return dockerBuild(ctx, dir, image, version, osCommandRunner{})
		})
		if e != nil {
			return e
		}
		fmt.Printf("challenge %s ready\n", m.ID)
		return nil
	case "selftest":
		if len(args) != 3 || !safeID.MatchString(args[2]) {
			return errors.New("usage: admin selftest <id>")
		}
		var digest, kind string
		e := db.QueryRow("SELECT content_hash,kind FROM challenges WHERE id=?", args[2]).Scan(&digest, &kind)
		if e != nil {
			return e
		}
		if len(digest) != 64 {
			return errors.New("invalid published challenge hash")
		}
		image := "modelpuddle-challenge-" + args[2] + ":" + digest[:16]
		dir := filepath.Join(c.dataDir, "challenges", args[2])
		good, e := os.ReadFile(filepath.Join(dir, "secret/solution.patch"))
		if e != nil {
			return e
		}
		badPath := filepath.Join(dir, "secret/invalid-fixes/empty-dependencies.patch")
		if _, statErr := os.Stat(badPath); statErr != nil {
			if matches, _ := filepath.Glob(filepath.Join(dir, "secret/invalid-fixes/*.patch")); len(matches) > 0 {
				badPath = matches[0]
			}
		}
		bad, e := os.ReadFile(badPath)
		if e != nil {
			return e
		}
		if e = validatePatchForKind(good, filepath.Join(dir, "repo"), kind); e != nil {
			return e
		}
		if e = validatePatchForKind(bad, filepath.Join(dir, "repo"), kind); e != nil {
			return e
		}
		definition, e := lookupChallengeKind(kind)
		if e != nil {
			return e
		}
		script := definition.GradingScript
		passing, e := dockerGrade(ctx, dir, image, good, osCommandRunner{}, "", script)
		if e != nil {
			return fmt.Errorf("solution grading: %w", e)
		}
		fmt.Printf("solution: public %d/%d hidden %d/%d\n", passing.PublicPassed, passing.PublicTotal, passing.HiddenPassed, passing.HiddenTotal)
		if e = requireAllLoaded("solution", passing); e != nil {
			return e
		}
		if !passing.passed() {
			return fmt.Errorf("solution failed: public %d/%d hidden %d/%d", passing.PublicPassed, passing.PublicTotal, passing.HiddenPassed, passing.HiddenTotal)
		}
		invalid, e := dockerGrade(ctx, dir, image, bad, osCommandRunner{}, "", script)
		if e != nil {
			return fmt.Errorf("invalid fix grading: %w", e)
		}
		fmt.Printf("invalid fix (%s): public %d/%d hidden %d/%d\n", strings.TrimSuffix(filepath.Base(badPath), ".patch"), invalid.PublicPassed, invalid.PublicTotal, invalid.HiddenPassed, invalid.HiddenTotal)
		if e = requireAllLoaded("invalid fix", invalid); e != nil {
			return e
		}
		if e = definition.CheckInvalidFix(invalid); e != nil {
			return e
		}
		fmt.Println("grader self-test passed")
		return nil
	case "wal-probe":
		if len(args) != 4 || !safeProbe.MatchString(args[3]) {
			return errors.New("usage: admin wal-probe write|verify <nonce>")
		}
		var mode string
		if e := db.QueryRow("PRAGMA journal_mode").Scan(&mode); e != nil || mode != "wal" {
			return errors.New("SQLite WAL mode unavailable")
		}
		if args[2] == "write" {
			_, e := db.Exec("INSERT INTO wal_probes(nonce,created_at) VALUES(?,?)", args[3], now())
			return e
		}
		if args[2] == "verify" {
			tx, e := db.Begin()
			if e != nil {
				return e
			}
			defer tx.Rollback()
			var nonce string
			if e = tx.QueryRow("SELECT nonce FROM wal_probes WHERE nonce=?", args[3]).Scan(&nonce); e != nil {
				return e
			}
			if _, e = tx.Exec("DELETE FROM wal_probes WHERE nonce=?", nonce); e != nil {
				return e
			}
			return tx.Commit()
		}
		return errors.New("usage: admin wal-probe write|verify <nonce>")
	default:
		return errors.New("unknown admin command")
	}
}

// requireAllLoaded keeps the self-test strict: players' grades count a test file that loaded no
// tests as failed, which is sound only while the reference and the invalid fix load every file.
func requireAllLoaded(what string, g gradingResult) error {
	if g.NotLoaded > 0 {
		return fmt.Errorf("%s grading: invalid_test_report: %d test file(s) loaded no tests", what, g.NotLoaded)
	}
	return nil
}
