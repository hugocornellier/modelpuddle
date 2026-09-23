package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type inferenceBackfill struct {
	id       string
	timing   inferenceTiming
	hardware sql.NullString
}

func readRunTrace(dataDir, id string) ([]byte, error) {
	if !safeRunID.MatchString(id) {
		return nil, errors.New("invalid run id")
	}
	runs := filepath.Join(dataDir, "runs")
	dir := filepath.Join(runs, id)
	file := filepath.Join(dir, "trace.jsonl")
	for _, path := range []string{runs, dir} {
		if err := noLink(path, true); err != nil {
			return nil, err
		}
	}
	if err := noLink(file, false); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dataDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.Open(filepath.Join("runs", id, "trace.jsonl"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	trace, err := io.ReadAll(io.LimitReader(f, maxTrace+1))
	if err != nil {
		return nil, err
	}
	if len(trace) > maxTrace {
		return nil, errors.New("trace exceeds limit")
	}
	return trace, nil
}

func backfillInference(c config, db *sql.DB, yes bool, out io.Writer) error {
	rows, err := db.Query("SELECT id,challenge_id FROM runs WHERE inference_ms IS NULL ORDER BY submitted_at,id")
	if err != nil {
		return err
	}
	type target struct{ id, challenge string }
	var targets []target
	for rows.Next() {
		var t target
		if err = rows.Scan(&t.id, &t.challenge); err != nil {
			rows.Close()
			return err
		}
		targets = append(targets, t)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	var updates []inferenceBackfill
	for _, target := range targets {
		trace, readErr := readRunTrace(c.dataDir, target.id)
		if readErr != nil {
			return fmt.Errorf("run %s trace: %w", target.id, readErr)
		}
		patch, readErr := readQueuedPatch(c.dataDir, target.id)
		if readErr != nil {
			return fmt.Errorf("run %s patch: %w", target.id, readErr)
		}
		digest := sha256.Sum256(patch)
		parsed, parseErr := parseTrace(trace, target.challenge, hex.EncodeToString(digest[:]))
		if parseErr != nil {
			return fmt.Errorf("run %s trace: %w", target.id, parseErr)
		}
		updates = append(updates, inferenceBackfill{target.id, parsed.Inference, parsed.Hardware})
	}
	for _, update := range updates {
		value, estimate := formatInference(update.timing.MS, update.timing.Source)
		source := "unknown"
		if update.timing.Source.Valid {
			source = update.timing.Source.String
		}
		if estimate {
			value += " (estimate)"
		}
		if _, err = fmt.Fprintf(out, "Run %s: %s, %s\n", update.id, value, source); err != nil {
			return err
		}
	}
	if !yes {
		_, err = fmt.Fprintf(out, "Dry run: %d runs would be updated.\n", len(updates))
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, update := range updates {
		if _, err = tx.Exec("UPDATE runs SET inference_ms=?,inference_source=?,hardware=? WHERE id=? AND inference_ms IS NULL", update.timing.MS, update.timing.Source, update.hardware, update.id); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Backfilled %d runs.\n", len(updates))
	return err
}
