package main

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

type deleteRunInfo struct {
	id, challenge, player, status, model string
	tokens, submitted                    int64
}

func readRunInfo(tx *sql.Tx, id string) (deleteRunInfo, error) {
	var info deleteRunInfo
	e := tx.QueryRow(`SELECT r.id,r.challenge_id,u.name,r.status,r.tokens_total,r.model_name,r.submitted_at FROM runs r JOIN users u ON u.id=r.user_id WHERE r.id=?`, id).Scan(&info.id, &info.challenge, &info.player, &info.status, &info.tokens, &info.model, &info.submitted)
	return info, e
}

func printRunInfo(out io.Writer, info deleteRunInfo) error {
	_, e := fmt.Fprintf(out, "Run ID: %s\nChallenge: %q\nPlayer: %q\nStatus: %q\nTotal tokens: %d\nModel: %q\nSubmitted (UTC): %s\n", info.id, info.challenge, info.player, info.status, info.tokens, info.model, time.Unix(0, info.submitted).UTC().Format(time.RFC3339))
	return e
}

func inspectRunDirectory(dataDir, id string) (*os.Root, bool, error) {
	runs := filepath.Join(dataDir, "runs")
	if e := noLink(runs, true); errors.Is(e, os.ErrNotExist) {
		return nil, false, nil
	} else if e != nil {
		return nil, false, fmt.Errorf("check runs directory: %w", e)
	}
	before, e := os.Lstat(runs)
	if e != nil {
		return nil, false, e
	}
	root, e := os.OpenRoot(runs)
	if e != nil {
		return nil, false, e
	}
	opened, e := root.Stat(".")
	if e != nil || !os.SameFile(before, opened) {
		root.Close()
		return nil, false, errors.New("runs directory changed during path check")
	}
	dir := filepath.Join(runs, id)
	if e = noLink(dir, true); errors.Is(e, os.ErrNotExist) {
		return root, false, nil
	} else if e != nil {
		root.Close()
		return nil, false, fmt.Errorf("check run directory: %w", e)
	}
	entry, e := root.Lstat(id)
	if e != nil || entry.Mode()&os.ModeSymlink != 0 || !entry.IsDir() {
		root.Close()
		return nil, false, errors.New("run directory changed during path check")
	}
	return root, true, nil
}

func deleteRun(c config, db *sql.DB, id string, yes bool, out io.Writer) error {
	if !safeRunID.MatchString(id) {
		return errors.New("invalid run id")
	}
	tx, e := db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	info, e := readRunInfo(tx, id)
	if e != nil && e != sql.ErrNoRows {
		return e
	}
	found := e == nil
	if found {
		if e = printRunInfo(out, info); e != nil {
			return e
		}
	} else if _, e = fmt.Fprintf(out, "Run ID: %s; database row is already gone\n", id); e != nil {
		return e
	}
	runsRoot, dirExists, e := inspectRunDirectory(c.dataDir, id)
	if e != nil {
		return e
	}
	if runsRoot != nil {
		defer runsRoot.Close()
	}
	if !found && !dirExists {
		return errors.New("run has no database row or directory")
	}
	if !yes {
		if found {
			_, e = fmt.Fprintf(out, "Dry run: would delete database row and run directory (directory exists: %t).\n", dirExists)
		} else {
			_, e = fmt.Fprintln(out, "Dry run: would remove the orphaned run directory.")
		}
		return e
	}
	if found {
		if info.status == "grading" {
			return errors.New("run is grading; deletion refused")
		}
		result, execErr := tx.Exec("DELETE FROM runs WHERE id=? AND status!='grading'", id)
		if execErr != nil {
			return execErr
		}
		rows, rowsErr := result.RowsAffected()
		if rowsErr != nil {
			return rowsErr
		}
		if rows != 1 {
			return errors.New("run changed or began grading; deletion refused")
		}
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	if dirExists {
		if e = runsRoot.RemoveAll(id); e != nil {
			return fmt.Errorf("database row deleted; run directory cleanup failed: %w", e)
		}
	}
	if found {
		_, e = fmt.Fprintln(out, "Deleted run database row and cleaned up its directory.")
	} else {
		_, e = fmt.Fprintln(out, "Removed orphaned run directory.")
	}
	return e
}
