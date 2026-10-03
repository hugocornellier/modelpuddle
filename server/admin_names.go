package main

import (
	"database/sql"
	"fmt"
	"io"
	"strings"
)

func assignGeneratedNames(db *sql.DB, yes bool, out io.Writer) error {
	return assignNames(db, false, yes, out)
}

func assignDemoNames(db *sql.DB, yes bool, out io.Writer) error {
	return assignNames(db, true, yes, out)
}

func assignNames(db *sql.DB, demoOnly, yes bool, out io.Writer) error {
	query := "SELECT id,name FROM users ORDER BY created_at,id"
	if demoOnly {
		query = "SELECT id,name FROM users WHERE demo=1 ORDER BY created_at,id"
	}
	rows, err := db.Query(query)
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
	update := "UPDATE users SET name=? WHERE id=?"
	if demoOnly {
		update += " AND demo=1"
	}
	for _, item := range changes {
		result, updateErr := tx.Exec(update, item.next, item.id)
		if updateErr != nil {
			return updateErr
		}
		count, updateErr := result.RowsAffected()
		if updateErr != nil || count != 1 {
			if updateErr != nil {
				return updateErr
			}
			return fmt.Errorf("user changed during rename: %s", item.id)
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	label := "generated names"
	if demoOnly {
		label = "demo names"
	}
	_, err = fmt.Fprintf(out, "Assigned %d %s.\n", len(changes), label)
	return err
}
