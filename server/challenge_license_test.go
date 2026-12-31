package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChallengeBundleCarriesItsLicense(t *testing.T) {
	bundle := func(dir string) (map[string]string, error) {
		meta, err := readChallenge(dir)
		if err != nil {
			t.Fatal(err)
		}
		body, _, err := buildChallengeBundle(dir, meta)
		if err != nil {
			return nil, err
		}
		return bundleContents(t, body), nil
	}
	dir := rustFixture(t, "rust-rewrite-001", true)
	got, err := bundle(dir)
	if err != nil || got["scripts/LICENSE"] != testGPL || got["scripts/NOTICE.md"] != testNotice {
		t.Fatalf("license not in the bundle: %v %v", err, got)
	}
	plain, err := bundle(rustFixture(t, "rust-rewrite-001", false))
	if err != nil || len(plain) != len(got)-2 {
		t.Fatalf("bundle without a license: %v %v", err, plain)
	}
	license := filepath.Join(dir, "LICENSE")
	if err := os.Remove(license); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "NOTICE.md"), license); err != nil {
		t.Fatal(err)
	}
	if _, err := bundle(dir); err == nil {
		t.Fatal("symlinked LICENSE accepted")
	}
}

func TestChallengeLicenseOnPages(t *testing.T) {
	a := rustRewriteApp(t)
	if _, err := a.db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES('u','dev:u','u@secret.test','Ann',1)"); err != nil {
		t.Fatal(err)
	}
	for id, own := range map[string]bool{"rust-001": false, "rust-rewrite-001": true} {
		run, err := submitValidated(a.c, a.db, "u", id, "blind", makeTrace(id, []byte(fixPatch), 50, 1, "qwen3:4b-instruct"), []byte(fixPatch))
		if err != nil {
			t.Fatal(id, err)
		}
		if _, err := a.db.Exec("UPDATE runs SET status='passed' WHERE id=?", run); err != nil {
			t.Fatal(err)
		}
		link := `<a href="/c/` + id + `/license"`
		for _, page := range []struct{ path, frame string }{{"/r/" + run, ""}, {"/c/" + id + "/code", "challenge-code"}, {"/c/" + id + "?view=code", ""}} {
			w := getPage(a, page.path, page.frame)
			body := w.Body.String()
			if w.Code != 200 || strings.Contains(body, link) != own || strings.Contains(body, "the GPL-3.0 license</a>") != own {
				t.Fatalf("%s: %d, license line wanted %v", page.path, w.Code, own)
			}
		}
		w := getPage(a, "/c/"+id+"/license", "")
		if !own {
			if w.Code != 404 {
				t.Fatalf("%s: license page %d", id, w.Code)
			}
			continue
		}
		if body := w.Body.String(); w.Code != 200 || w.Header().Get("Content-Type") != "text/plain; charset=utf-8" || !strings.HasPrefix(body, "# Notice") || !strings.HasSuffix(body, testGPL) {
			t.Fatalf("license page: %d %v %q", w.Code, w.Header(), body)
		}
	}
	if w := getPage(a, "/c/no-such-001/license", ""); w.Code != 404 {
		t.Fatalf("unknown challenge: %d", w.Code)
	}
	if name := (&codeLicense{Text: "Apache License\n"}).Name(); name != "its own license" {
		t.Fatalf("other license named %q", name)
	}
}
