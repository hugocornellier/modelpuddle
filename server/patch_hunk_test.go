package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sql002Patch is a real sql-002 final.patch the server rejected as invalid_patch: its removed
// SQL comment "-- :start ..." is written "--- :start ...", which the old validator read as a
// file header.
const sql002Patch = `--- a/src/tillroll/queries/daily_sales.sql
+++ b/src/tillroll/queries/daily_sales.sql
@@ -1,14 +1,19 @@
 -- Daily sales summary: paid sales per shop and day.
--- :start and :end are calendar days ('YYYY-MM-DD'), both included.
+-- :start and :end are calendar days ('YYYY-MM-DD'), both included, in each shop's local time.
 -- Days without sales are filled in by reports.daily_sales.
 SELECT
     s.shop_id AS shop_id,
-    date(s.sold_at) AS day,
-    COUNT(DISTINCT s.id) AS sales,
-    SUM(l.qty) AS items,
+    date(s.sold_at, sh.utc_offset_minutes || ' minutes') AS day,
+    COUNT(s.id) AS sales,
+    SUM(COALESCE(i.items, 0)) AS items,
     SUM(s.total_cents) AS revenue_cents
 FROM sales AS s
-JOIN sale_lines AS l ON l.sale_id = s.id
+JOIN shops AS sh ON sh.id = s.shop_id
+LEFT JOIN (
+    SELECT sale_id, SUM(qty) AS items
+    FROM sale_lines
+    GROUP BY sale_id
+) AS i ON i.sale_id = s.id
 WHERE s.status = 'paid'
-  AND date(s.sold_at) BETWEEN :start AND :end
-GROUP BY s.shop_id, date(s.sold_at)
+  AND date(s.sold_at, sh.utc_offset_minutes || ' minutes') BETWEEN :start AND :end
+GROUP BY s.shop_id, date(s.sold_at, sh.utc_offset_minutes || ' minutes')
`

func hunkTestRepo(t *testing.T) string {
	repo := t.TempDir()
	if e := os.MkdirAll(filepath.Join(repo, "src"), 0700); e != nil {
		t.Fatal(e)
	}
	return repo
}

// Body lines are counted against the hunk header, so removed and added lines that look like
// file headers are content.
func TestPatchHunkBodyLooksLikeHeader(t *testing.T) {
	repo := hunkTestRepo(t)
	good := map[string]string{
		"sql-002":            sql002Patch,
		"removed -- comment": "--- a/src/q.sql\n+++ b/src/q.sql\n@@ -1,2 +1,2 @@\n -- keep\n--- old note\n+-- new note\n",
		"added ++ line":      "--- a/src/a.c\n+++ b/src/a.c\n@@ -1 +1,2 @@\n x;\n+++ i;\n",
		"removed --- a/x":    "--- a/src/a.txt\n+++ b/src/a.txt\n@@ -1,2 +1,1 @@\n--- a/x\n keep\n",
		"added +++ b/x":      "--- a/src/a.txt\n+++ b/src/a.txt\n@@ -1 +1,2 @@\n keep\n++++ b/x\n",
		"added @@ line":      "--- a/src/a.txt\n+++ b/src/a.txt\n@@ -1 +1,2 @@\n keep\n+@@ -1 +1 @@\n",
		"context @@ line":    "--- a/src/a.txt\n+++ b/src/a.txt\n@@ -1,2 +1,2 @@\n @@ x\n-a\n+b\n",
		"removed rename":     "--- a/src/a.txt\n+++ b/src/a.txt\n@@ -1,2 +1,2 @@\n literal x\n-rename y\n+copy z\n",
		"no newline marker":  "--- a/src/a.txt\n+++ b/src/a.txt\n@@ -1 +1 @@\n-a\n\\ No newline at end of file\n+b\n\\ No newline at end of file\n",
		"two files":          "--- a/src/a.sql\n+++ b/src/a.sql\n@@ -1 +1 @@\n--- x\n+-- y\n--- a/src/b.sql\n+++ b/src/b.sql\n@@ -1 +1 @@\n-a\n+b\n",
		"two hunks":          "--- a/src/a.sql\n+++ b/src/a.sql\n@@ -1 +1 @@\n--- x\n+-- y\n@@ -9,2 +9,2 @@\n z\n-a\n+b\n",
		"function context":   "--- a/src/a.c\n+++ b/src/a.c\n@@ -3,1 +3,1 @@ int main()\n-a\n+b\n",
		"git headers":        "diff --git a/src/a.sql b/src/a.sql\nindex 1111111..2222222 100644\n--- a/src/a.sql\n+++ b/src/a.sql\n@@ -1 +1 @@\n--- x\n+-- y\n",
	}
	for name, patch := range good {
		if e := validatePatchForKind([]byte(patch), repo, "python"); e != nil {
			t.Errorf("%s: valid patch rejected: %v", name, e)
		}
	}
}

func TestPatchHunkMalformedRejected(t *testing.T) {
	repo := hunkTestRepo(t)
	bad := map[string]string{
		"short hunk":                "--- a/src/a.txt\n+++ b/src/a.txt\n@@ -1,3 +1,3 @@\n a\n-b\n+c\n",
		"long hunk":                 "--- a/src/a.txt\n+++ b/src/a.txt\n@@ -1 +1 @@\n-a\n+b\n+c\n",
		"header only":               "--- a/src/a.txt\n+++ b/src/a.txt\n",
		"file without hunk":         "--- a/src/a.txt\n+++ b/src/a.txt\n--- a/src/b.txt\n+++ b/src/b.txt\n@@ -1 +1 @@\n-a\n+b\n",
		"bad hunk header":           "--- a/src/a.txt\n+++ b/src/a.txt\n@@ -x +1 @@\n-a\n+b\n",
		"empty hunk":                "--- a/src/a.txt\n+++ b/src/a.txt\n@@ -0,0 +0,0 @@\n",
		"huge count":                "--- a/src/a.txt\n+++ b/src/a.txt\n@@ -1,99999999999999999999 +1 @@\n-a\n+b\n",
		"blank body line":           "--- a/src/a.txt\n+++ b/src/a.txt\n@@ -1,2 +1,2 @@\n\n-a\n+b\n",
		"garbage body line":         "--- a/src/a.txt\n+++ b/src/a.txt\n@@ -1,2 +1,2 @@\nx\n-a\n+b\n",
		"context overruns old":      "--- a/src/a.txt\n+++ b/src/a.txt\n@@ -1 +1,2 @@\n-a\n b\n+c\n",
		"marker before body":        "--- a/src/a.txt\n+++ b/src/a.txt\n@@ -1 +1 @@\n\\ No newline at end of file\n-a\n+b\n",
		"marker twice":              "--- a/src/a.txt\n+++ b/src/a.txt\n@@ -1 +1 @@\n-a\n+b\n\\ x\n\\ x\n",
		"path escape second file":   "--- a/src/a.sql\n+++ b/src/a.sql\n@@ -1 +1 @@\n--- x\n+-- y\n--- a/tests/t.sql\n+++ b/tests/t.sql\n@@ -1 +1 @@\n-a\n+b\n",
		"dotdot second file":        "--- a/src/a.sql\n+++ b/src/a.sql\n@@ -1 +1 @@\n-x\n+y\n--- a/src/../secret/s\n+++ b/src/../secret/s\n@@ -1 +1 @@\n-a\n+b\n",
		"unpaired second header":    "--- a/src/a.sql\n+++ b/src/a.sql\n@@ -1 +1 @@\n-x\n+y\n+++ b/src/b.sql\n@@ -1 +1 @@\n-a\n+b\n",
		"mode after hunk":           "--- a/src/a.sql\n+++ b/src/a.sql\n@@ -1 +1 @@\n-x\n+y\nnew mode 100755\n",
		"binary after hunk":         "--- a/src/a.sql\n+++ b/src/a.sql\n@@ -1 +1 @@\n-x\n+y\nGIT binary patch\n",
		"escape in hunk-like file":  "--- a/tests/a.sql\n+++ b/tests/a.sql\n@@ -1 +1 @@\n--- a/src/a.sql\n++++ b/src/a.sql\n",
		"crlf body":                 "--- a/src/a.txt\n+++ b/src/a.txt\n@@ -1 +1 @@\n-a\r\n+b\n",
		"second git header escapes": "--- a/src/a.sql\n+++ b/src/a.sql\n@@ -1 +1 @@\n-x\n+y\ndiff --git a/tests/t b/tests/t\n",
	}
	for name, patch := range bad {
		if e := validatePatchForKind([]byte(patch), repo, "python"); e == nil {
			t.Errorf("%s: malformed patch accepted: %q", name, patch)
		}
	}
	// The real patch, cut short anywhere inside its hunk, is rejected.
	lines := strings.SplitAfter(sql002Patch, "\n")
	for n := 4; n < len(lines)-1; n++ {
		cut := strings.Join(lines[:n], "")
		if e := validatePatchForKind([]byte(cut), repo, "python"); e == nil {
			t.Errorf("sql-002 cut to %d lines accepted", n)
		}
	}
}
