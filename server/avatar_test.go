package main

import (
	"bytes"
	"database/sql"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestAvatarPaletteAndViewTransitions(t *testing.T) {
	css := string(styleBytes)
	colors := []string{"#c93a3a", "#c2570c", "#a16207", "#5f7d12", "#2f8a4c", "#0f8177", "#0e7490", "#2f6fd0", "#5155d6", "#7a4fd6", "#9d3fb8", "#c0357a"}
	if !strings.Contains(css, ".avatar{display:inline-flex") || !strings.Contains(css, "background:var(--raised)") {
		t.Fatal("uncolored avatar lacks neutral fallback")
	}
	for i, color := range colors {
		// Two classes out-specify the later single-class .avatar fallback.
		if !strings.Contains(css, fmt.Sprintf(".avatar.avatar-c%d{background:%s}", i, color)) {
			t.Fatalf("avatar color %d does not out-specify .avatar", i)
		}
	}
	for _, rule := range []string{"@view-transition{navigation:auto}", "::view-transition-old(root),::view-transition-new(root){animation-duration:150ms}", "@media(prefers-reduced-motion:reduce){@view-transition{navigation:none}", "::view-transition-old(root),::view-transition-new(root){animation:none}"} {
		if !strings.Contains(css, rule) {
			t.Fatalf("missing view transition rule %q", rule)
		}
	}
}

func avatarPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 10, G: 160, B: 90, A: 255})
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestAvatarProcessing(t *testing.T) {
	input := avatarPNG(t, 64, 96)
	output, err := processAvatar(input)
	if err != nil {
		t.Fatal(err)
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(output))
	if err != nil || format != "png" || config.Width != 256 || config.Height != 256 {
		t.Fatalf("output dimensions or format: %+v %q %v", config, format, err)
	}
	wide := image.NewNRGBA(image.Rect(0, 0, 512, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < 512; x++ {
			shade := uint8(0)
			if x >= 128 && x < 384 {
				shade = 200
			}
			wide.SetNRGBA(x, y, color.NRGBA{R: shade, G: shade, B: shade, A: 255})
		}
	}
	var wideBytes bytes.Buffer
	if err := png.Encode(&wideBytes, wide); err != nil {
		t.Fatal(err)
	}
	cropped, err := processAvatar(wideBytes.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := png.Decode(bytes.NewReader(cropped))
	if err != nil || color.NRGBAModel.Convert(decoded.At(0, 0)).(color.NRGBA).R != 200 {
		t.Fatal("center crop did not select the middle square", err)
	}
	jpegImg := image.NewRGBA(image.Rect(0, 0, 64, 64))
	var jpegBytes bytes.Buffer
	if err := jpeg.Encode(&jpegBytes, jpegImg, nil); err != nil {
		t.Fatal(err)
	}
	exif := []byte("Exif\x00\x00GPSSECRET")
	withExif := append([]byte{}, jpegBytes.Bytes()[:2]...)
	withExif = append(withExif, 0xff, 0xe1, 0, byte(len(exif)+2))
	withExif = append(withExif, exif...)
	withExif = append(withExif, jpegBytes.Bytes()[2:]...)
	clean, err := processAvatar(withExif)
	if err != nil || bytes.Contains(clean, []byte("GPSSECRET")) || bytes.Contains(clean, []byte("Exif")) {
		t.Fatal("JPEG metadata survived re-encoding", err)
	}
	var gifBytes bytes.Buffer
	if err := gif.Encode(&gifBytes, jpegImg, nil); err != nil {
		t.Fatal(err)
	}
	huge := append([]byte{}, input...)
	binary.BigEndian.PutUint32(huge[16:20], 5000)
	binary.BigEndian.PutUint32(huge[29:33], crc32.ChecksumIEEE(huge[12:29]))
	for _, invalid := range [][]byte{gifBytes.Bytes(), []byte("not an image"), avatarPNG(t, 31, 64), huge} {
		if _, err := processAvatar(invalid); err == nil {
			t.Fatal("invalid picture accepted")
		}
	}
}

func TestAvatarMigrationAndNewAccounts(t *testing.T) {
	dir := t.TempDir()
	old, err := sql.Open("sqlite", filepath.Join(dir, "modelpuddle.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec("CREATE TABLE schema_migrations(version TEXT PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	for _, filename := range []string{"001_auth.sql", "002_runs.sql", "003_grader.sql", "004_run_mode.sql", "005_demo_users.sql", "006_inference.sql", "007_usernames.sql"} {
		body, err := migrations.ReadFile("migrations/" + filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := old.Exec(string(body)); err != nil {
			t.Fatal(filename, err)
		}
		if _, err := old.Exec("INSERT INTO schema_migrations(version) VALUES(?)", strings.TrimSuffix(filename, ".sql")); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"one", "two", "three"} {
		if _, err := old.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES(?,?,?,?,1)", id, id, id+"@invalid", id); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()
	db, err := openDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRow("SELECT count(*) FROM users WHERE avatar_color BETWEEN 0 AND 11").Scan(&count); err != nil || count != 3 {
		t.Fatal("migration did not color every existing user", err, count)
	}
	id, err := registerAccount(db, "google-user", "google-sub", "google@invalid")
	if err != nil || id != "google-user" {
		t.Fatal(err, id)
	}
	var demoOut bytes.Buffer
	if err := demoUserCreate(db, "DemoAvatar", &demoOut); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM users WHERE avatar_color BETWEEN 0 AND 11").Scan(&count); err != nil || count != 5 {
		t.Fatal("new accounts lack colors", err, count)
	}
	if _, err := db.Exec("UPDATE users SET avatar_color=12 WHERE id='google-user'"); err == nil {
		t.Fatal("invalid avatar color accepted")
	}
	var before, after int
	if err := db.QueryRow("SELECT avatar_color FROM users WHERE id='google-user'").Scan(&before); err != nil {
		t.Fatal(err)
	}
	if err := renameUser(db, "google-user", "NewAvatarName"); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT avatar_color FROM users WHERE id='google-user'").Scan(&after); err != nil || before != after {
		t.Fatal("renaming changed avatar color", err)
	}
}

func TestAvatarHeaderAndSettingsNavigation(t *testing.T) {
	c, db, _ := deleteFixture(t)
	if _, err := db.Exec("UPDATE users SET avatar_color=7 WHERE id='user'"); err != nil {
		t.Fatal(err)
	}
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	get := func(path string, cookies []*http.Cookie) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("GET %s: %d", path, w.Code)
		}
		if regexp.MustCompile(`(?i)\sstyle\s*=`).MatchString(w.Body.String()) || strings.Contains(w.Body.String(), "<script") {
			t.Fatalf("GET %s contains inline style or script", path)
		}
		return pageWithoutStyle(w.Body.String())
	}
	guest := get("/", nil)
	if !strings.Contains(guest, `href="/auth/google/start">Sign in</a>`) || strings.Contains(guest, "account-menu") || strings.Contains(guest, "crumb-separator") {
		t.Fatal("guest header still has breadcrumb or avatar")
	}
	session := httptest.NewRecorder()
	if err := a.newSession(session, "user"); err != nil {
		t.Fatal(err)
	}
	cookies := session.Result().Cookies()
	home := get("/", cookies)
	if !strings.Contains(home, `href="/" aria-current="page">Challenges</a>`) || !strings.Contains(home, `aria-label="Account menu"`) || !strings.Contains(home, `class="avatar avatar-small avatar-c7"`) || !strings.Contains(home, `src="/static/avatar-mark.svg" alt=""`) || strings.Contains(home, "crumb-separator") || strings.Contains(home, "Connected CLIs") {
		t.Fatal("signed-in header markup wrong")
	}
	profile := get("/u/Player%20Name", cookies)
	if !strings.Contains(profile, `class="avatar avatar-large avatar-c7"`) {
		t.Fatal("profile avatar lacks stored color")
	}
	menu := home[strings.Index(home, `class="account-dropdown"`):]
	previous := -1
	for _, item := range []string{"<strong>Player Name</strong>", `href="/u/Player%20Name"`, `href="/settings"`, `action="/signout"`} {
		position := strings.Index(menu, item)
		if position <= previous {
			t.Fatalf("account menu order or item missing: %s", item)
		}
		previous = position
	}
	if !regexp.MustCompile(`action="/signout"><input type="hidden" name="csrf" value="[^"]+"`).MatchString(menu) {
		t.Fatal("sign-out form lost CSRF")
	}
	challenge := get("/c/abc-001", cookies)
	if !strings.Contains(challenge, `href="/" aria-current="page">Challenges</a>`) {
		t.Fatal("challenge section is not active")
	}
	settings := get("/settings", cookies)
	if strings.Contains(settings, `href="/" aria-current="page">Challenges</a>`) || !strings.Contains(settings, `href="/settings" aria-current="page">Settings</a>`) || !strings.Contains(settings, `href="/settings/cli"`) || !strings.Contains(settings, `class="avatar avatar-large avatar-c7"`) {
		t.Fatal("settings navigation wrong")
	}
	cli := get("/settings/cli", cookies)
	if !strings.Contains(cli, `href="/settings">← settings</a>`) {
		t.Fatal("Connected CLIs back link does not return to Settings")
	}
}

func TestAvatarUploadRouteAndAdmin(t *testing.T) {
	c, db, _ := deleteFixture(t)
	if _, err := db.Exec("UPDATE users SET avatar_color=7 WHERE id='user'"); err != nil {
		t.Fatal(err)
	}
	c.baseURL = "http://example.test"
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	session := httptest.NewRecorder()
	if err := a.newSession(session, "user"); err != nil {
		t.Fatal(err)
	}
	settingsReq := httptest.NewRequest(http.MethodGet, c.baseURL+"/settings", nil)
	for _, cookie := range session.Result().Cookies() {
		settingsReq.AddCookie(cookie)
	}
	settings := httptest.NewRecorder()
	a.routes().ServeHTTP(settings, settingsReq)
	if settings.Code != 200 || !strings.Contains(settings.Body.String(), `accept="image/png,image/jpeg"`) || !strings.Contains(settings.Body.String(), `href="/settings/cli"`) {
		t.Fatal("profile picture or CLI settings missing")
	}
	csrf := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(settings.Body.String())
	if len(csrf) != 2 {
		t.Fatal("settings CSRF absent")
	}
	cookies := append(session.Result().Cookies(), settings.Result().Cookies()...)
	post := func(picture []byte, token string) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		if err := form.WriteField("csrf", token); err != nil {
			t.Fatal(err)
		}
		part, err := form.CreateFormFile("avatar", "picture.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(picture); err != nil {
			t.Fatal(err)
		}
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, c.baseURL+"/settings/avatar", &body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		req.Header.Set("Origin", c.baseURL)
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, req)
		return w
	}
	valid := avatarPNG(t, 64, 64)
	if got := post(valid, "wrong"); got.Code != 403 {
		t.Fatal("upload CSRF bypassed", got.Code)
	}
	if got := post(valid, csrf[1]); got.Code != 303 || got.Header().Get("Location") != "/settings?saved=avatar" {
		t.Fatal("valid upload failed", got.Code, got.Body.String())
	}
	var stored []byte
	var digest string
	if err := db.QueryRow("SELECT png,sha256 FROM avatars WHERE user_id='user'").Scan(&stored, &digest); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "/u/Player%20Name", "/settings"} {
		req := httptest.NewRequest(http.MethodGet, c.baseURL+path, nil)
		if path != "/u/Player%20Name" {
			for _, cookie := range cookies {
				req.AddCookie(cookie)
			}
		}
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, req)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "/avatars/"+digest+".png") || !strings.Contains(w.Body.String(), "avatar-c7") || strings.Contains(w.Body.String(), " style=") {
			t.Fatalf("%s lacks custom avatar or contains inline style", path)
		}
	}
	if cfg, format, err := image.DecodeConfig(bytes.NewReader(stored)); err != nil || format != "png" || cfg.Width != 256 || cfg.Height != 256 {
		t.Fatal("stored avatar was not a 256px PNG", cfg, format, err)
	}
	for _, path := range []string{"/avatars/" + digest + ".png", "/avatars/" + strings.Repeat("f", 64) + ".png"} {
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if strings.Contains(path, digest) {
			if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" || !bytes.Equal(w.Body.Bytes(), stored) {
				t.Fatal("avatar route failed", w.Code)
			}
		} else if w.Code != 404 {
			t.Fatal("unknown avatar hash accepted", w.Code)
		}
	}
	for _, invalid := range []struct {
		picture []byte
		status  int
		message string
	}{
		{[]byte("no image"), 400, "Profile pictures must be PNG or JPEG."},
		{avatarPNG(t, 16, 64), 400, "Profile pictures must be between 32 and 4096 pixels on each side."},
		{bytes.Repeat([]byte("x"), avatarUploadLimit), 413, "Profile pictures must be at most 2 MB."},
	} {
		got := post(invalid.picture, csrf[1])
		if got.Code != invalid.status || !strings.Contains(got.Body.String(), `<h1>Settings</h1>`) || !strings.Contains(got.Body.String(), `<p class="form-error" role="alert">`+invalid.message+`</p>`) || strings.Index(got.Body.String(), invalid.message) < strings.Index(got.Body.String(), "<h2>Profile picture</h2>") {
			t.Fatalf("upload error not shown in Settings: HTTP %d", got.Code)
		}
	}
	var missingBody bytes.Buffer
	missingForm := multipart.NewWriter(&missingBody)
	missingForm.WriteField("csrf", csrf[1])
	missingForm.Close()
	missingReq := httptest.NewRequest(http.MethodPost, c.baseURL+"/settings/avatar", &missingBody)
	missingReq.Header.Set("Content-Type", missingForm.FormDataContentType())
	missingReq.Header.Set("Origin", c.baseURL)
	for _, cookie := range cookies {
		missingReq.AddCookie(cookie)
	}
	missing := httptest.NewRecorder()
	a.routes().ServeHTTP(missing, missingReq)
	if missing.Code != 400 || !strings.Contains(missing.Body.String(), `<p class="form-error" role="alert">Choose one PNG or JPEG profile picture.</p>`) {
		t.Fatal("missing picture did not return Settings error")
	}
	var adminOut bytes.Buffer
	if err := removeAvatar(db, "player name", false, &adminOut); err != nil || !strings.Contains(adminOut.String(), "Dry run") {
		t.Fatal("admin dry run failed", err)
	}
	if err := db.QueryRow("SELECT sha256 FROM avatars WHERE user_id='user'").Scan(&digest); err != nil {
		t.Fatal("admin dry run changed avatar", err)
	}
	if err := removeAvatar(db, "Player Name", true, &adminOut); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT sha256 FROM avatars WHERE user_id='user'").Scan(&digest); err != sql.ErrNoRows {
		t.Fatal("admin removal failed", err)
	}
	if got := post(valid, csrf[1]); got.Code != 303 {
		t.Fatal("second upload failed", got.Code)
	}
	form := url.Values{"csrf": {csrf[1]}}
	req := httptest.NewRequest(http.MethodPost, c.baseURL+"/settings/avatar/remove", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", c.baseURL)
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, req)
	if w.Code != 303 || w.Header().Get("Location") != "/settings?saved=default" {
		t.Fatal("Use default failed", w.Code)
	}
	if err := db.QueryRow("SELECT sha256 FROM avatars WHERE user_id='user'").Scan(&digest); err != sql.ErrNoRows {
		t.Fatal("Use default kept custom avatar", err)
	}
	fallback := httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, c.baseURL+"/settings", nil)
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	a.routes().ServeHTTP(fallback, req)
	if !strings.Contains(fallback.Body.String(), `src="/static/avatar-mark.svg"`) || strings.Contains(fallback.Body.String(), "Use default") {
		t.Fatal("default avatar did not return")
	}
	rateApp := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	for i := 0; i < 11; i++ {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		form.WriteField("csrf", csrf[1])
		part, _ := form.CreateFormFile("avatar", "picture.png")
		part.Write(valid)
		form.Close()
		req := httptest.NewRequest(http.MethodPost, c.baseURL+"/settings/avatar", &body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		req.Header.Set("Origin", c.baseURL)
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		rateApp.routes().ServeHTTP(w, req)
		if i < 10 && w.Code != 303 || i == 10 && (w.Code != 429 || !strings.Contains(w.Body.String(), `<p class="form-error" role="alert">Too many profile picture uploads. Please try again later.</p>`)) {
			t.Fatalf("upload rate %d: HTTP %d", i+1, w.Code)
		}
	}
}
