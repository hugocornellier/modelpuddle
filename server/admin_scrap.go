package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// scrapFreestyle is `admin scrap-freestyle [--yes]`, the one-off that made the site
// benchmark-only (owner's decision, 2026-11-26). It deletes every freestyle run with its run
// directory, the demo import directories that hold copies of those runs, and the demo players
// left with no runs. Run it with both services stopped, after a database backup. Without
// --yes it prints the plan and changes nothing.
//
// A demo player is deleted only when all of these hold: users.demo is 1; the account has
// exactly the fingerprint `admin demo-user create` gives it (google_sub "demo:" plus 24 random
// bytes in unpadded base64url, id the SHA-256 of that subject, email "<id>@demo.invalid"); it
// has no benchmark run, nor any other run once the freestyle runs are gone; and it has no
// session, CLI authorization code or CLI token. Any other demo account is kept and listed with the reason.
// Real accounts (demo 0) are never deleted.
func scrapFreestyle(c config, db *sql.DB, yes bool, out io.Writer) error {
	if err := scrapCounts(c, db, "Before", out); err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	runs, err := scrapRuns(tx)
	if err != nil {
		return err
	}
	byChallenge := map[string]int{}
	for _, r := range runs {
		if r.Status == "grading" {
			return fmt.Errorf("freestyle run %s is grading; stop the grader and try again", r.ID)
		}
		byChallenge[r.Challenge]++
	}
	fmt.Fprintf(out, "Freestyle runs to delete: %d\n", len(runs))
	for _, id := range sortedKeys(byChallenge) {
		fmt.Fprintf(out, "  %s: %d\n", id, byChallenge[id])
	}
	// The run files are read before anything is deleted: an import directory is removed only
	// when its trace and patch are byte-identical to a deleted run's.
	stored := map[string]string{}
	dirs := 0
	for _, r := range runs {
		root, exists, err := inspectRunDirectory(c.dataDir, r.ID)
		if err != nil {
			return fmt.Errorf("run %s: %w", r.ID, err)
		}
		if root == nil {
			continue
		}
		if exists {
			dirs++
			if sum, ok := runPairSum(root, r.ID); ok {
				stored[sum] = r.ID
			}
		}
		root.Close()
	}
	fmt.Fprintf(out, "Run directories to remove: %d\n", dirs)
	imports, keptImports, err := scrapImports(c.dataDir, stored)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Import directories to remove (a copy of a deleted run): %d\n", len(imports))
	for _, name := range imports {
		fmt.Fprintf(out, "  import/%s (run %s)\n", name.dir, name.run)
	}
	for _, kept := range keptImports {
		fmt.Fprintf(out, "  kept import/%s: %s\n", kept.dir, kept.reason)
	}
	users, kept, err := scrapUsers(tx)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Demo players to delete: %d\n", len(users))
	for _, u := range users {
		fmt.Fprintf(out, "  %s (%s), %d freestyle runs\n", u.Name, u.ID, u.Freestyle)
	}
	fmt.Fprintf(out, "Demo players kept: %d\n", len(kept))
	for _, u := range kept {
		fmt.Fprintf(out, "  %s (%s): %s\n", u.Name, u.ID, u.Reason)
	}
	if !yes {
		_, err = fmt.Fprintln(out, "Dry run: no changes. Add --yes to delete.")
		return err
	}
	result, err := tx.Exec("DELETE FROM runs WHERE track='freestyle' AND status!='grading'")
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n != int64(len(runs)) {
		return errors.New("freestyle runs changed during the delete")
	}
	for _, u := range users {
		// Avatars cascade; the fingerprint check left no session, code or token behind.
		result, err := tx.Exec("DELETE FROM users WHERE id=? AND demo=1 AND NOT EXISTS (SELECT 1 FROM runs WHERE user_id=users.id)", u.ID)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil {
			return err
		} else if n != 1 {
			return fmt.Errorf("demo player %s changed during the delete", u.Name)
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	removed := 0
	for _, r := range runs {
		root, exists, err := inspectRunDirectory(c.dataDir, r.ID)
		if err == nil && root != nil {
			if exists {
				err = root.RemoveAll(r.ID)
				if err == nil {
					removed++
				}
			}
			root.Close()
		}
		if err != nil {
			return fmt.Errorf("rows deleted; run %s directory cleanup: %w", r.ID, err)
		}
	}
	if err = removeImports(c.dataDir, imports); err != nil {
		return fmt.Errorf("rows and run directories deleted; %w", err)
	}
	fmt.Fprintf(out, "Deleted %d freestyle runs, %d run directories, %d import directories and %d demo players.\n", len(runs), removed, len(imports), len(users))
	return scrapCounts(c, db, "After", out)
}

type scrapRun struct{ ID, Challenge, Status string }

func scrapRuns(tx *sql.Tx) ([]scrapRun, error) {
	rows, err := tx.Query("SELECT id,challenge_id,status FROM runs WHERE track='freestyle' ORDER BY submitted_at,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var runs []scrapRun
	for rows.Next() {
		var r scrapRun
		if err = rows.Scan(&r.ID, &r.Challenge, &r.Status); err != nil {
			return nil, err
		}
		runs = append(runs, r)
	}
	return runs, rows.Err()
}

type scrapUser struct {
	ID, Name, Reason string
	Freestyle        int
}

// scrapUsers splits the demo accounts into the ones to delete and the ones kept, with why.
func scrapUsers(tx *sql.Tx) (remove, kept []scrapUser, err error) {
	rows, err := tx.Query(`SELECT u.id,u.name,u.google_sub,u.email,
		(SELECT count(*) FROM runs WHERE user_id=u.id AND track='freestyle'),
		(SELECT count(*) FROM runs WHERE user_id=u.id AND track='benchmark'),
		(SELECT count(*) FROM runs WHERE user_id=u.id AND track NOT IN ('freestyle','benchmark')),
		(SELECT count(*) FROM sessions WHERE user_id=u.id)+(SELECT count(*) FROM cli_auth_codes WHERE user_id=u.id)+(SELECT count(*) FROM cli_tokens WHERE user_id=u.id)
		FROM users u WHERE u.demo=1 ORDER BY u.name,u.id`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var u scrapUser
		var sub, email string
		var bench, other, logins int
		if err = rows.Scan(&u.ID, &u.Name, &sub, &email, &u.Freestyle, &bench, &other, &logins); err != nil {
			return nil, nil, err
		}
		switch {
		case !demoSubject(sub) || u.ID != hash(sub) || email != u.ID+"@demo.invalid":
			u.Reason = "marked demo but not made by admin demo-user create"
		case bench > 0:
			u.Reason = fmt.Sprintf("has %d benchmark runs", bench)
		case other > 0:
			u.Reason = fmt.Sprintf("has %d runs on another track", other)
		case logins > 0:
			u.Reason = "has a session, CLI authorization code or CLI token"
		}
		if u.Reason != "" {
			kept = append(kept, u)
		} else {
			remove = append(remove, u)
		}
	}
	return remove, kept, rows.Err()
}

// demoSubject reports whether sub is one `admin demo-user create` makes: "demo:" + random(24).
func demoSubject(sub string) bool {
	rest, ok := strings.CutPrefix(sub, "demo:")
	b, err := base64.RawURLEncoding.DecodeString(rest)
	return ok && err == nil && len(b) == 24 && base64.RawURLEncoding.EncodeToString(b) == rest
}

// runPairSum hashes a stored run's trace and patch together, the files demo-submit imported.
func runPairSum(root *os.Root, dir string) (string, bool) {
	h := sha256.New()
	for _, name := range []string{"trace.jsonl", "final.patch"} {
		b, err := root.ReadFile(dir + "/" + name)
		if err != nil {
			return "", false
		}
		fmt.Fprintf(h, "%s %d\n", name, len(b))
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil)), true
}

type scrapImport struct{ dir, run, reason string }

// scrapImports finds the import directories that hold exactly a trace.jsonl and a
// final.patch identical to a deleted run's. Other directories with a trace are kept and
// listed; challenge sources (no trace.jsonl) are left alone and not listed.
func scrapImports(dataDir string, stored map[string]string) (remove, kept []scrapImport, err error) {
	path := filepath.Join(dataDir, "import")
	if err = noLink(path, true); errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	} else if err != nil {
		return nil, nil, fmt.Errorf("import directory: %w", err)
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, nil, err
	}
	for _, entry := range entries {
		if !entry.IsDir() || entry.Type()&fs.ModeSymlink != 0 {
			continue
		}
		files, err := fs.ReadDir(root.FS(), entry.Name())
		if err != nil {
			return nil, nil, err
		}
		names := map[string]bool{}
		regular := true
		for _, f := range files {
			names[f.Name()] = true
			regular = regular && f.Type().IsRegular()
		}
		if !names["trace.jsonl"] {
			continue
		}
		x := scrapImport{dir: entry.Name()}
		sum, ok := runPairSum(root, entry.Name())
		switch {
		case len(files) != 2 || !names["final.patch"] || !regular:
			x.reason = "holds files other than trace.jsonl and final.patch"
		case !ok:
			x.reason = "unreadable"
		case stored[sum] == "":
			x.reason = "matches no deleted run"
		default:
			x.run = stored[sum]
		}
		if x.reason != "" {
			kept = append(kept, x)
		} else {
			remove = append(remove, x)
		}
	}
	return remove, kept, nil
}

func removeImports(dataDir string, imports []scrapImport) error {
	if len(imports) == 0 {
		return nil
	}
	path := filepath.Join(dataDir, "import")
	if err := noLink(path, true); err != nil {
		return fmt.Errorf("import directory: %w", err)
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, x := range imports {
		if st, err := root.Lstat(x.dir); err != nil || !st.IsDir() {
			return fmt.Errorf("import/%s changed during the delete", x.dir)
		}
		if err := root.RemoveAll(x.dir); err != nil {
			return fmt.Errorf("import/%s cleanup: %w", x.dir, err)
		}
	}
	return nil
}

// scrapCounts prints the totals the delete changes, so its output shows before and after.
func scrapCounts(c config, db *sql.DB, label string, out io.Writer) error {
	var freestyle, bench, users, demo, real int
	err := db.QueryRow(`SELECT (SELECT count(*) FROM runs WHERE track='freestyle'),(SELECT count(*) FROM runs WHERE track='benchmark'),(SELECT count(*) FROM users),(SELECT count(*) FROM users WHERE demo=1),(SELECT count(*) FROM users WHERE demo=0)`).Scan(&freestyle, &bench, &users, &demo, &real)
	if err != nil {
		return err
	}
	dirs := 0
	if entries, err := os.ReadDir(filepath.Join(c.dataDir, "runs")); err == nil {
		dirs = len(entries)
	}
	_, err = fmt.Fprintf(out, "%s: runs freestyle %d, benchmark %d; run directories %d; users %d (real %d, demo %d)\n", label, freestyle, bench, dirs, users, real, demo)
	return err
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
