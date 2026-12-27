package main

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
)

func removeAvatar(db *sql.DB, name string, yes bool, out io.Writer) error {
	var id, storedName string
	err := db.QueryRow("SELECT id,name FROM users WHERE name=? COLLATE NOCASE", name).Scan(&id, &storedName)
	if err == sql.ErrNoRows {
		return fmt.Errorf("user not found: %s", name)
	}
	if err != nil {
		return err
	}
	var digest string
	err = db.QueryRow("SELECT sha256 FROM avatars WHERE user_id=?", id).Scan(&digest)
	if err == sql.ErrNoRows {
		return fmt.Errorf("no custom profile picture for: %s", storedName)
	}
	if err != nil {
		return err
	}
	if _, err = fmt.Fprintf(out, "Player: %s\nCustom picture: %s\n", storedName, digest); err != nil {
		return err
	}
	if !yes {
		_, err = fmt.Fprintln(out, "Dry run: custom profile picture would be removed.")
		return err
	}
	result, err := db.Exec("DELETE FROM avatars WHERE user_id=? AND sha256=?", id, digest)
	if err != nil {
		return err
	}
	removed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if removed != 1 {
		return errors.New("profile picture changed before removal")
	}
	_, err = fmt.Fprintln(out, "Custom profile picture removed.")
	return err
}
