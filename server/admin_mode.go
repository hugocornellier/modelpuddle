package main

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
)

func setRunMode(db *sql.DB, id, mode string, yes bool, out io.Writer) error {
	if !safeRunID.MatchString(id) {
		return errors.New("invalid run id")
	}
	if mode != "blind" && mode != "informed" {
		return errors.New("mode must be blind or informed")
	}
	tx, e := db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	info, e := readRunInfo(tx, id)
	if errors.Is(e, sql.ErrNoRows) {
		return fmt.Errorf("run not found: %s", id)
	}
	if e != nil {
		return e
	}
	if e = printRunInfo(out, info); e != nil {
		return e
	}
	var old string
	if e = tx.QueryRow("SELECT mode FROM runs WHERE id=?", id).Scan(&old); e != nil {
		return e
	}
	if !yes {
		_, e = fmt.Fprintf(out, "Dry run: would set mode from %s to %s.\n", old, mode)
		return e
	}
	if info.status == "grading" {
		return errors.New("run is grading; mode change refused")
	}
	result, e := tx.Exec("UPDATE runs SET mode=? WHERE id=? AND status!='grading'", mode, id)
	if e != nil {
		return e
	}
	changed, e := result.RowsAffected()
	if e != nil {
		return e
	}
	if changed != 1 {
		return errors.New("run changed or began grading; mode change refused")
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	_, e = fmt.Fprintf(out, "Set run mode from %s to %s.\n", old, mode)
	return e
}
