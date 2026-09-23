package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

func validDisplayName(name string) bool {
	if name == "" || len(name) > 100 || strings.TrimSpace(name) != name || !utf8.ValidString(name) {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func demoUserCreate(db *sql.DB, name string, out io.Writer) error {
	if !validDisplayName(name) {
		return errors.New("invalid display name: use 1 to 100 UTF-8 bytes without surrounding whitespace or controls")
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var count int
	if err = tx.QueryRow("SELECT count(*) FROM users WHERE name=? COLLATE NOCASE", name).Scan(&count); err != nil {
		return err
	}
	if count != 0 {
		return fmt.Errorf("display name already used: %s", name)
	}
	sub := "demo:" + random(24)
	id := hash(sub)
	_, err = tx.Exec("INSERT INTO users(id,google_sub,email,name,created_at,demo) VALUES(?,?,?,?,?,1)", id, sub, id+"@demo.invalid", name, now())
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Demo user ID: %s\nDisplay name: %s\n", id, name)
	return err
}

func readImportFile(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("import file must be a regular file")
	}
	if info.Size() > limit {
		return nil, errors.New("import file exceeds submission size limit")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, errors.New("import file exceeds submission size limit")
	}
	return b, nil
}

func importedChallengeID(trace []byte) (string, error) {
	lines := bytes.SplitN(trace, []byte("\n"), 3)
	if len(lines) < 2 {
		return "", errors.New("trace has no run.start")
	}
	var v map[string]json.RawMessage
	if json.Unmarshal(lines[1], &v) != nil || field(v, "event") != "run.start" {
		return "", errors.New("trace has no run.start")
	}
	id := field(v, "challenge_id")
	if !safeID.MatchString(id) {
		return "", errors.New("invalid challenge id in trace")
	}
	return id, nil
}

func demoSubmit(c config, db *sql.DB, name, mode, dir string, out io.Writer) error {
	if mode != "blind" && mode != "informed" {
		return errors.New("mode must be blind or informed")
	}
	var uid string
	err := db.QueryRow("SELECT id FROM users WHERE name=? COLLATE NOCASE AND demo=1", name).Scan(&uid)
	if err == sql.ErrNoRows {
		return fmt.Errorf("demo user not found: %s", name)
	}
	if err != nil {
		return err
	}
	importPath := filepath.Join(c.dataDir, "import")
	if err := noLink(importPath, true); err != nil {
		return fmt.Errorf("import directory: %w", err)
	}
	importRoot, err := filepath.EvalSymlinks(importPath)
	if err != nil {
		return fmt.Errorf("import directory: %w", err)
	}
	source, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return fmt.Errorf("run directory: %w", err)
	}
	rel, err := filepath.Rel(importRoot, source)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("run directory must be below PUDDLE_DATA_DIR/import")
	}
	trace, err := readImportFile(filepath.Join(source, "trace.jsonl"), maxTrace)
	if err != nil {
		return fmt.Errorf("trace.jsonl: %w", err)
	}
	patch, err := readImportFile(filepath.Join(source, "final.patch"), maxPatch)
	if err != nil {
		return fmt.Errorf("final.patch: %w", err)
	}
	challengeID, err := importedChallengeID(trace)
	if err != nil {
		return err
	}
	runID, err := submitValidated(c, db, uid, challengeID, mode, trace, patch)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Queued demo run: %s\nPermalink: %s/r/%s\n", runID, c.baseURL, runID)
	return err
}

type demoUserInfo struct {
	ID, Name              string
	Passed, Failed, Total int
}
type demoRunInfo struct{ ID, Status string }

func demoUsers(tx *sql.Tx) ([]demoUserInfo, error) {
	rows, err := tx.Query(`SELECT u.id,u.name,COUNT(CASE WHEN r.status='passed' THEN 1 END),COUNT(CASE WHEN r.status='failed' THEN 1 END),COUNT(r.id) FROM users u LEFT JOIN runs r ON r.user_id=u.id WHERE u.demo=1 GROUP BY u.id,u.name ORDER BY u.name,u.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var users []demoUserInfo
	for rows.Next() {
		var u demoUserInfo
		if err = rows.Scan(&u.ID, &u.Name, &u.Passed, &u.Failed, &u.Total); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

func demoRuns(tx *sql.Tx) ([]demoRunInfo, error) {
	rows, err := tx.Query(`SELECT r.id,r.status FROM runs r JOIN users u ON u.id=r.user_id WHERE u.demo=1 ORDER BY r.submitted_at,r.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var runs []demoRunInfo
	for rows.Next() {
		var r demoRunInfo
		if err = rows.Scan(&r.ID, &r.Status); err != nil {
			return nil, err
		}
		runs = append(runs, r)
	}
	return runs, rows.Err()
}

func demoList(db *sql.DB, out io.Writer) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	users, err := demoUsers(tx)
	if err != nil {
		return err
	}
	if len(users) == 0 {
		_, err = fmt.Fprintln(out, "No demo users.")
		return err
	}
	for _, u := range users {
		if _, err = fmt.Fprintf(out, "%s (%s): passed %d, failed %d, total %d\n", u.Name, u.ID, u.Passed, u.Failed, u.Total); err != nil {
			return err
		}
	}
	return nil
}

func demoPurge(c config, db *sql.DB, yes bool, out io.Writer) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	users, err := demoUsers(tx)
	if err != nil {
		return err
	}
	runs, err := demoRuns(tx)
	if err != nil {
		return err
	}
	if len(users) == 0 {
		_, err = fmt.Fprintln(out, "No demo users or runs to purge.")
		return err
	}
	for _, u := range users {
		if _, err = fmt.Fprintf(out, "Demo user: %s (%s), %d runs\n", u.Name, u.ID, u.Total); err != nil {
			return err
		}
	}
	for _, r := range runs {
		if _, err = fmt.Fprintf(out, "  Run: %s (%s)\n", r.ID, r.Status); err != nil {
			return err
		}
	}
	for _, r := range runs {
		if r.Status == "grading" {
			return errors.New("demo run is grading; purge refused")
		}
	}
	if !yes {
		_, err = fmt.Fprintln(out, "Dry run: no changes. Add --yes to purge.")
		return err
	}
	for _, r := range runs {
		root, _, checkErr := inspectRunDirectory(c.dataDir, r.ID)
		if root != nil {
			root.Close()
		}
		if checkErr != nil {
			return fmt.Errorf("run %s: %w", r.ID, checkErr)
		}
	}
	result, err := tx.Exec("DELETE FROM runs WHERE user_id IN (SELECT id FROM users WHERE demo=1) AND status!='grading'")
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != int64(len(runs)) {
		return errors.New("demo runs changed during purge")
	}
	for _, table := range []string{"sessions", "cli_auth_codes", "cli_tokens"} {
		if _, err = tx.Exec("DELETE FROM " + table + " WHERE user_id IN (SELECT id FROM users WHERE demo=1)"); err != nil {
			return err
		}
	}
	result, err = tx.Exec("DELETE FROM users WHERE demo=1")
	if err != nil {
		return err
	}
	n, err = result.RowsAffected()
	if err != nil {
		return err
	}
	if n != int64(len(users)) {
		return errors.New("demo users changed during purge")
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	for _, r := range runs {
		root, exists, checkErr := inspectRunDirectory(c.dataDir, r.ID)
		if checkErr != nil {
			return fmt.Errorf("rows deleted; run %s directory cleanup: %w", r.ID, checkErr)
		}
		if root != nil {
			if exists {
				checkErr = root.RemoveAll(r.ID)
			}
			root.Close()
		}
		if checkErr != nil {
			return fmt.Errorf("rows deleted; run %s directory cleanup: %w", r.ID, checkErr)
		}
	}
	_, err = fmt.Fprintf(out, "Purged %d demo users and %d runs.\n", len(users), len(runs))
	return err
}
