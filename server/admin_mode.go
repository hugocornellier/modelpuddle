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
	var old, track string
	if e = tx.QueryRow("SELECT mode,track FROM runs WHERE id=?", id).Scan(&old, &track); e != nil {
		return e
	}
	if track == "benchmark" {
		// A bench run has no human messages and is Blind by definition; its board is its preset.
		return errors.New("run is on the benchmark track; mode change refused")
	}
	if !yes {
		_, e = fmt.Fprintf(out, "Dry run: would set mode from %s to %s.\n", old, mode)
		return e
	}
	if info.status == "grading" {
		return errors.New("run is grading; mode change refused")
	}
	result, e := tx.Exec("UPDATE runs SET mode=? WHERE id=? AND status!='grading' AND track='freestyle'", mode, id)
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
