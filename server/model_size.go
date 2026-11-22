package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Cumulative limits in decimal GB, in the order offered on every board.
var modelSizeClasses = []int64{4, 8, 16, 24, 32}

func modelSizeClass(value string) int64 {
	for _, limit := range modelSizeClasses {
		if value == strconv.FormatInt(limit, 10) {
			return limit
		}
	}
	return 0
}

func modelSizeFilter(limit int64) string {
	if limit == 0 {
		return ""
	}
	return fmt.Sprintf(" AND r.model_bytes<=%d", limit*1e9)
}

func formatModelBytes(size sql.NullInt64) string {
	if !size.Valid {
		return "·"
	}
	return fmt.Sprintf("%.1f GB", float64(size.Int64)/1e9)
}

// Size is optional metadata. Anything other than a positive integer is unknown.
func identityModelBytes(identity map[string]json.RawMessage) sql.NullInt64 {
	var n int64
	if json.Unmarshal(identity["size_bytes"], &n) == nil && n > 0 {
		return sql.NullInt64{Int64: n, Valid: true}
	}
	return sql.NullInt64{}
}

func fillModelBytes(s *score) {
	if s.ModelBytes.Valid {
		return
	}
	if m, ok := knownParams(s.Digest, s.Model); ok && m.SizeBytes > 0 {
		s.ModelBytes = sql.NullInt64{Int64: m.SizeBytes, Valid: true}
	}
}

func traceModelBytes(trace []byte) sql.NullInt64 {
	for _, line := range strings.Split(string(trace), "\n") {
		var event map[string]json.RawMessage
		if json.Unmarshal([]byte(line), &event) != nil || field(event, "event") != "run.start" {
			continue
		}
		var identity map[string]json.RawMessage
		if json.Unmarshal(event["model_identity"], &identity) == nil {
			return identityModelBytes(identity)
		}
		break
	}
	return sql.NullInt64{}
}

// backfillModelSize previews every NULL size before optionally filling it in one transaction.
func backfillModelSize(c config, db *sql.DB, yes bool, out io.Writer) error {
	rows, err := db.Query("SELECT id,model_name,COALESCE(model_digest,'') FROM runs WHERE model_bytes IS NULL ORDER BY submitted_at,id")
	if err != nil {
		return err
	}
	type target struct{ id, model, digest string }
	var targets []target
	for rows.Next() {
		var t target
		if err = rows.Scan(&t.id, &t.model, &t.digest); err != nil {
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
	type update struct {
		id   string
		size int64
	}
	var updates []update
	unknown := 0
	for _, t := range targets {
		var size sql.NullInt64
		source := ""
		if trace, readErr := readRunTrace(c.dataDir, t.id); readErr == nil {
			size = traceModelBytes(trace)
			if size.Valid {
				source = "trace"
			}
		}
		if !size.Valid {
			s := score{Model: t.model, Digest: t.digest}
			fillModelBytes(&s)
			size = s.ModelBytes
			if size.Valid {
				source = "name"
				if m, ok := knownParams(t.digest, t.model); ok && t.digest != "" && strings.TrimPrefix(t.digest, "sha256:") == m.Digest {
					source = "digest"
				}
			}
		}
		if !size.Valid {
			unknown++
			if _, err = fmt.Fprintf(out, "Run %s: %s unknown, skipped\n", t.id, t.model); err != nil {
				return err
			}
			continue
		}
		if _, err = fmt.Fprintf(out, "Run %s: %s %d bytes, %s (%s)\n", t.id, t.model, size.Int64, formatModelBytes(size), source); err != nil {
			return err
		}
		updates = append(updates, update{t.id, size.Int64})
	}
	if !yes {
		_, err = fmt.Fprintf(out, "Dry run: %d runs would be updated, %d unknown.\n", len(updates), unknown)
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, u := range updates {
		if _, err = tx.Exec("UPDATE runs SET model_bytes=? WHERE id=? AND model_bytes IS NULL", u.size, u.id); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Backfilled %d runs, %d unknown.\n", len(updates), unknown)
	return err
}
