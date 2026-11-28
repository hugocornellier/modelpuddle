package main

import (
	"database/sql"
	"path/filepath"
	"sync"
	"testing"
)

// The web and grader services migrate the same database at startup: several openDB calls at
// once must all succeed, and each migration must be recorded once. The database exists in
// WAL mode first, as on the droplet (a brand-new file's journal switch is not covered by
// the busy timeout).
func TestOpenDBConcurrentMigrations(t *testing.T) {
	dir := t.TempDir()
	fresh, e := sql.Open("sqlite", filepath.Join(dir, "modelpuddle.sqlite"))
	if e == nil {
		_, e = fresh.Exec("PRAGMA journal_mode=WAL")
		fresh.Close()
	}
	if e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			db, e := openDB(dir)
			if e == nil {
				e = db.Close()
			}
			errs[i] = e
		}()
	}
	wg.Wait()
	for i, e := range errs {
		if e != nil {
			t.Errorf("openDB %d: %v", i, e)
		}
	}
	db, e := openDB(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	var versions, distinct int
	if e = db.QueryRow("SELECT count(*),count(DISTINCT version) FROM schema_migrations").Scan(&versions, &distinct); e != nil || versions != distinct || versions == 0 {
		t.Fatalf("schema_migrations: %d rows, %d versions, %v", versions, distinct, e)
	}
	var peak int
	if e = db.QueryRow("SELECT count(*) FROM pragma_table_info('runs') WHERE name='peak_mem_num_ctx'").Scan(&peak); e != nil || peak != 1 {
		t.Fatalf("migration 022 not applied: %d %v", peak, e)
	}
	for _, table := range []string{"unranked_models", "peak_memory_uploaders"} {
		var n int
		if e = db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&n); e != nil || n != 1 {
			t.Fatalf("table %s missing: %d %v", table, n, e)
		}
	}
}
