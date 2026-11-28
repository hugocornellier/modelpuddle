package main

import (
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

func openDB(dir string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", filepath.Join(dir, "modelpuddle.sqlite"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("PRAGMA foreign_keys=ON; PRAGMA busy_timeout=5000; PRAGMA journal_mode=WAL"); err != nil {
		db.Close()
		return nil, err
	}
	if _, err = db.Exec("CREATE TABLE IF NOT EXISTS schema_migrations (version TEXT PRIMARY KEY)"); err != nil {
		db.Close()
		return nil, err
	}
	files, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		db.Close()
		return nil, err
	}
	for _, name := range files {
		version := strings.TrimSuffix(filepath.Base(name), ".sql")
		var exists int
		if err = db.QueryRow("SELECT count(*) FROM schema_migrations WHERE version=?", version).Scan(&exists); err != nil {
			db.Close()
			return nil, err
		}
		if exists != 0 {
			continue
		}
		body, readErr := migrations.ReadFile(name)
		if readErr != nil {
			db.Close()
			return nil, readErr
		}
		tx, txErr := db.Begin()
		if txErr != nil {
			db.Close()
			return nil, txErr
		}
		// The web and grader services start together and both migrate: the version row is
		// claimed first, inside the transaction, so the one that waits on the other's write
		// lock sees the migration done and skips it instead of running it twice.
		claim, txErr := tx.Exec("INSERT OR IGNORE INTO schema_migrations(version) VALUES(?)", version)
		var claimed int64
		if txErr == nil {
			claimed, txErr = claim.RowsAffected()
		}
		if txErr == nil && claimed == 0 {
			tx.Rollback()
			continue
		}
		if txErr == nil {
			_, txErr = tx.Exec(string(body))
		}
		if txErr != nil {
			tx.Rollback()
			db.Close()
			return nil, fmt.Errorf("migration %s: %w", version, txErr)
		}
		if txErr = tx.Commit(); txErr != nil {
			db.Close()
			return nil, txErr
		}
	}
	if err = ensureDBModes(dir); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func ensureDBModes(dir string) error {
	base := filepath.Join(dir, "modelpuddle.sqlite")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		path := base + suffix
		info, e := os.Stat(path)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return e
		}
		if info.Mode().Perm()&0060 == 0060 {
			continue
		}
		if e = os.Chmod(path, info.Mode().Perm()|0060); e != nil {
			return fmt.Errorf("SQLite file %s needs group write permission: %w", path, e)
		}
	}
	return nil
}

func hash(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func now() int64           { return time.Now().Unix() }
