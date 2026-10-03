package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestAssignDemoNamesLeavesRealUsersAlone(t *testing.T) {
	_, db, _ := deleteFixture(t)
	var realName string
	if err := db.QueryRow("SELECT name FROM users WHERE id='user'").Scan(&realName); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ripple", "marsh"} {
		if err := demoUserCreate(db, name, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
	}
	var preview bytes.Buffer
	if err := assignDemoNames(db, false, &preview); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(preview.String(), "Dry run: 2 names would change.") {
		t.Fatalf("unexpected preview: %s", preview.String())
	}
	var stillOld int
	if err := db.QueryRow("SELECT count(*) FROM users WHERE demo=1 AND name IN ('ripple','marsh')").Scan(&stillOld); err != nil || stillOld != 2 {
		t.Fatalf("dry run changed names: %d %v", stillOld, err)
	}
	var applied bytes.Buffer
	if err := assignDemoNames(db, true, &applied); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(applied.String(), "Assigned 2 demo names.") {
		t.Fatalf("unexpected result: %s", applied.String())
	}
	var name string
	if err := db.QueryRow("SELECT name FROM users WHERE id='user'").Scan(&name); err != nil || name != realName {
		t.Fatalf("real name changed: %q %v", name, err)
	}
	rows, err := db.Query("SELECT name FROM users WHERE demo=1")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := map[string]bool{strings.ToLower(realName): true}
	count := 0
	for rows.Next() {
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		key := strings.ToLower(name)
		if !generatedNamePattern.MatchString(name) || seen[key] {
			t.Fatalf("name is not generated and unique: %q", name)
		}
		seen[key] = true
		count++
	}
	if err := rows.Err(); err != nil || count != 2 {
		t.Fatalf("renamed %d demo users: %v", count, err)
	}
}
