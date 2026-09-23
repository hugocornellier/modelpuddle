package main

import (
	"database/sql"
	"fmt"
	"io"
	"strings"
)

func assignGeneratedNames(db *sql.DB, yes bool, out io.Writer) error {
	rows, err := db.Query("SELECT id,name FROM users ORDER BY created_at,id")
	if err != nil {
		return err
	}
	type change struct{ id, old, next string }
	var changes []change
	for rows.Next() {
		var item change
		if err = rows.Scan(&item.id, &item.old); err != nil {
			rows.Close()
			return err
		}
		changes = append(changes, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	reserved := map[string]bool{}
	for i := range changes {
		changes[i].next, err = generateUniqueName(db, cryptoPick, reserved)
		if err != nil {
			return err
		}
		reserved[strings.ToLower(changes[i].next)] = true
	}
	for _, item := range changes {
		if _, err = fmt.Fprintf(out, "%s -> %s\n", item.old, item.next); err != nil {
			return err
		}
	}
	if !yes {
		_, err = fmt.Fprintf(out, "Dry run: %d names would change.\n", len(changes))
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, item := range changes {
		if _, err = tx.Exec("UPDATE users SET name=? WHERE id=?", item.next, item.id); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Assigned %d generated names.\n", len(changes))
	return err
}
