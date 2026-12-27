package main

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func requireDataDir(path string) error {
	info, e := os.Stat(path)
	if e != nil {
		return fmt.Errorf("PUDDLE_DATA_DIR %q must be provisioned as a mode 2770 directory: %w", path, e)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !info.IsDir() || !ok || st.Mode&syscall.S_ISGID == 0 || info.Mode().Perm()&0770 != 0770 {
		return fmt.Errorf("PUDDLE_DATA_DIR %q must be provisioned as a mode 2770 setgid directory", path)
	}
	return nil
}

// The provisioned parent supplies the setgid bit and group to these directories.
func mkdirSharedTemp(parent, prefix string) (string, error) {
	for range 10 {
		path := filepath.Join(parent, prefix+random(12))
		e := os.Mkdir(path, 0770)
		if e == nil {
			return path, nil
		}
		if !errors.Is(e, os.ErrExist) {
			return "", e
		}
	}
	return "", errors.New("could not allocate unique shared directory")
}

// errDuplicateRun is a bench run whose user, challenge, model, thinking, prompt, seed, harness
// and reasoning effort match a run already stored and not rejected (the runs_bench_seed index).
// Since the index has an expression (migration 030), SQLite names the index, not the columns.
var errDuplicateRun = errors.New("duplicate bench run")

// errBenchQueueFull is a queued bench run whose user already has maxQueuedBench benchmark runs
// waiting. The count and the insert are one statement, so parallel uploads cannot pass the cap.
var errBenchQueueFull = errors.New("bench queue full")

func storeRun(c config, db *sql.DB, challengeID, userID, status, mode string, trace, patch []byte, s score) (string, error) {
	runID := random(18)
	root := filepath.Join(c.dataDir, "runs")
	if e := os.MkdirAll(root, 0770); e != nil {
		return "", fmt.Errorf("create runs directory: %w", e)
	}
	tmp, e := mkdirSharedTemp(root, ".run-")
	if e != nil {
		return "", fmt.Errorf("create temporary run directory: %w", e)
	}
	defer os.RemoveAll(tmp)
	if e = writeDurable(filepath.Join(tmp, "trace.jsonl"), trace); e != nil {
		return "", fmt.Errorf("write trace: %w", e)
	}
	if e = writeDurable(filepath.Join(tmp, "final.patch"), patch); e != nil {
		return "", fmt.Errorf("write patch: %w", e)
	}
	if e = syncDir(tmp); e != nil {
		return "", fmt.Errorf("sync temporary run directory: %w", e)
	}
	final := filepath.Join(root, runID)
	if e = os.Rename(tmp, final); e != nil {
		return "", fmt.Errorf("publish run directory: %w", e)
	}
	committed := false
	defer func() {
		if !committed {
			os.RemoveAll(final)
		}
	}()
	if e = syncDir(root); e != nil {
		return "", fmt.Errorf("sync runs directory: %w", e)
	}
	tx, e := db.Begin()
	if e != nil {
		return "", fmt.Errorf("begin run transaction: %w", e)
	}
	defer tx.Rollback()
	fillParams(&s)
	fillModelBytes(&s)
	b := benchColumns(s)
	peakSize, peakVRAM, peakContext, peakNumCtx := peakColumns(s)
	submitted := time.Now().UnixNano()
	var completed, errorCode any
	if status == "failed" && s.Bench {
		// A bench run with an empty patch is failed at upload (submitValidatedTrack).
		completed, errorCode = submitted, "no_patch"
	}
	var endReason any
	if s.EndReason != "" {
		endReason = s.EndReason
	}
	result, e := tx.Exec("INSERT INTO runs(id,challenge_id,user_id,status,mode,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at,inference_ms,inference_source,hardware,think,total_params,active_params,model_bytes,track,bench,preset_id,preset_sha256,seed,end_reason,engine_version,cli_version,think_setting,sampler,sampler_sha256,completed_at,error_code,machine_quiet,machine,thinking_seen,peak_mem_bytes,peak_mem_vram_bytes,peak_mem_context,peak_mem_num_ctx,think_effort,think_default,runner,engine_managed) SELECT ?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,? WHERE NOT ? OR (SELECT COUNT(*) FROM runs WHERE user_id=? AND track='benchmark' AND status='queued')<?", runID, challengeID, userID, status, mode, s.In, s.Out, s.Total, s.Turns, s.Model, s.Quant, s.Digest, s.Harness, submitted, s.Inference.MS, s.Inference.Source, s.Hardware, s.Think, s.TotalParams, s.ActiveParams, s.ModelBytes, b.track, s.Bench, b.presetID, b.presetSHA, b.seed, endReason, b.engine, b.cli, s.ThinkSetting, b.sampler, b.samplerSHA, completed, errorCode, b.machineQuiet, b.machine, s.ThinkingSeen, peakSize, peakVRAM, peakContext, peakNumCtx, s.ThinkEffort, s.ThinkDefault, b.runner, b.engineManaged, s.Bench && status == "queued", userID, maxQueuedBench)
	if e != nil && s.Bench && strings.Contains(e.Error(), "UNIQUE constraint failed") && (strings.Contains(e.Error(), "runs_bench_seed") || strings.Contains(e.Error(), "runs.user_id")) {
		return "", errDuplicateRun
	}
	if e != nil {
		return "", fmt.Errorf("insert run: %w", e)
	}
	if n, e := result.RowsAffected(); e != nil || n != 1 {
		if e == nil {
			e = errBenchQueueFull
		}
		return "", e
	}
	if s.Bench {
		if _, e = tx.Exec("INSERT OR IGNORE INTO bench_presets(sha256,text,created_at) VALUES(?,?,?)", b.presetSHA, b.presetText, now()); e != nil {
			return "", fmt.Errorf("insert bench preset: %w", e)
		}
	}
	if e = tx.Commit(); e != nil {
		return "", fmt.Errorf("commit run: %w", e)
	}
	committed = true
	return runID, nil
}

func storageProbe(c config, db *sql.DB) (err error) {
	suffix := hash(random(12))[:16]
	challengeID := "storage-probe-" + suffix
	userID := "storage-probe-" + suffix
	_, err = db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES(?,?,?,?,?)", userID, userID, "probe@invalid.local", "Storage probe", now())
	if err != nil {
		return fmt.Errorf("create probe user: %w", err)
	}
	defer func() {
		_, cleanupErr := db.Exec("DELETE FROM users WHERE id=?", userID)
		err = errors.Join(err, cleanupErr)
	}()
	_, err = db.Exec("INSERT INTO challenges(id,title,difficulty,description,content_hash,image,featured_model,harness_version,created_at) VALUES(?,?,?,?,?,?,?,?,?)", challengeID, "Storage probe", "probe", "probe", hash("probe"), "probe", "probe", "probe", now())
	if err != nil {
		return fmt.Errorf("create probe challenge: %w", err)
	}
	defer func() {
		_, cleanupErr := db.Exec("DELETE FROM challenges WHERE id=?", challengeID)
		err = errors.Join(err, cleanupErr)
	}()
	trace := []byte("storage probe trace\n")
	patch := []byte("storage probe patch\n")
	runID, err := storeRun(c, db, challengeID, userID, "probe", "informed", trace, patch, score{Model: "probe", Harness: "probe"})
	if err != nil {
		return err
	}
	defer func() {
		_, rowErr := db.Exec("DELETE FROM runs WHERE id=?", runID)
		dirErr := os.RemoveAll(filepath.Join(c.dataDir, "runs", runID))
		err = errors.Join(err, rowErr, dirErr)
	}()
	dir := filepath.Join(c.dataDir, "runs", runID)
	for name, want := range map[string][]byte{"trace.jsonl": trace, "final.patch": patch} {
		got, readErr := os.ReadFile(filepath.Join(dir, name))
		if readErr != nil {
			return fmt.Errorf("read stored %s: %w", name, readErr)
		}
		if !bytes.Equal(got, want) {
			return fmt.Errorf("stored %s differs from probe input", name)
		}
	}
	var storedStatus string
	if err = db.QueryRow("SELECT status FROM runs WHERE id=?", runID).Scan(&storedStatus); err != nil {
		return fmt.Errorf("read probe run row: %w", err)
	}
	if storedStatus != "probe" {
		return errors.New("probe run status changed")
	}
	return nil
}
