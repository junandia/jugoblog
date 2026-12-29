package controllers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/controllers"
	"github.com/junandia/jugoblog/internal/database"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/routes"
	"github.com/junandia/jugoblog/internal/views"
)

// Integrasi monitor broken link + log 404 (kartu #62): 404 publik
// teragregasi tanpa IP + referrer tanpa query, probe bot tidak
// dicatat, pemindaian internal rusak vs eksternal tidak-dapat-
// dipastikan (anti-SSRF), RBAC admin/editor/author, redirect 301
// 1 klik dari log 404 (admin saja), perbaiki link 1 klik dengan
// revisi, abaikan. Gate JUGOBLOG_TEST_LINK_MONITOR=1 + DB_NAME
// mengandung "test" (database bersih). Seed slug lm62-.
func TestLinkMonitorHTTPIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_LINK_MONITOR") != "1" {
		t.Skip("JUGOBLOG_TEST_LINK_MONITOR != 1")
	}
	cfg := config.Load()
	if !strings.Contains(cfg.DBName, "test") {
		t.Fatalf("DB_NAME %q tidak mengandung 'test', menolak jalan", cfg.DBName)
	}
	cfg.SiteURL = "https://blog.test"
	ctx := context.Background()
	db, err := database.Open(ctx, cfg)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	if _, err := database.Migrate(ctx, db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	exec := func(q string, args ...any) int64 {
		res, err := db.ExecContext(ctx, q, args...)
		if err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	exec(`DELETE FROM not_found_logs WHERE path LIKE '/lm62-%'`)
	exec(`DELETE FROM redirects WHERE old_path LIKE '/lm62-%'`)
	exec(`DELETE FROM posts WHERE slug LIKE 'lm62-%'`)
	exec(`DELETE FROM categories WHERE slug LIKE 'lm62-%'`)

	mkUser := func(username, role string) int64 {
		exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role)
			VALUES (?,?, 'x', ?, ?, ?)
			ON DUPLICATE KEY UPDATE role=VALUES(role), display_name=VALUES(display_name)`,
			username, username+"@test.local", "LM62 "+username, "lm62-"+username, role)
		var id int64
		if err := db.QueryRowContext(ctx,
			`SELECT id FROM users WHERE username=?`, username).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	adminID := mkUser("lm62admin", "admin")
	editorID := mkUser("lm62editor", "editor")
	authorID := mkUser("lm62author", "author")
	catID := exec(`INSERT INTO categories (name,slug) VALUES ('LM62 Tutorial','lm62-tutorial')`)

	post := func(slug, title, content string) int64 {
		return exec(`INSERT INTO posts
			(author_id,category_id,type,language,title,slug,excerpt,content,status,published_at)
			VALUES (?,?,'post','id',?,?,'',?,'published','2026-12-10 10:00:00')`,
			adminID, catID, title, slug, content)
	}
	post("lm62-cara-install-wordpress", "LM62 Cara Install WordPress",
		`<p>Panduan lengkap install WordPress langkah demi langkah.</p>`)
	sumberID := post("lm62-sumber", "LM62 Sumber Tautan", `<p>
		<a href="/lm62-cara-instal-wordpress/">typo internal rusak</a>
		<a href="/lm62-cara-install-wordpress/">internal sehat</a>
		<a href="/kategori/lm62-tutorial/">arsip sehat</a>
		<a href="https://127.0.0.1/hilang">eksternal loopback</a>
		<a href="mailto:halo@test.local">email dilewati</a></p>`)

	store := models.NewStore(db)
	sessions := map[string]string{}
	for name, uid := range map[string]int64{"admin": adminID, "editor": editorID, "author": authorID} {
		sid := strings.Repeat(map[string]string{"admin": "b", "editor": "f", "author": "v"}[name], 64)
		exec(`DELETE FROM sessions WHERE id=?`, sid)
		if err := store.CreateSession(ctx, sid, uid, time.Now().Add(time.Hour)); err != nil {
			t.Fatalf("CreateSession %s: %v", name, err)
		}
		sessions[name] = sid
	}
	v, err := views.New()
	if err != nil {
		t.Fatal(err)
	}
	handler := routes.New(controllers.NewApp(v, store, cfg))
	get := func(path, role, referer string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = "blog.test"
		if role != "" {
			req.AddCookie(&http.Cookie{Name: "jugoblog_session", Value: sessions[role]})
		}
		req.AddCookie(&http.Cookie{Name: "jugoblog_csrf", Value: "token-uji"})
		if referer != "" {
			req.Header.Set("Referer", referer)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	postForm := func(path, role string, form url.Values) *httptest.ResponseRecorder {
		form.Set("csrf", "token-uji")
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		req.Host = "blog.test"
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if role != "" {
			req.AddCookie(&http.Cookie{Name: "jugoblog_session", Value: sessions[role]})
		}
		req.AddCookie(&http.Cookie{Name: "jugoblog_csrf", Value: "token-uji"})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// --- Log 404 teragregasi ---
	for i := 0; i < 2; i++ {
		if rec := get("/lm62-hilang-artikel/", "", "https://google.example/search?q=rahasia"); rec.Code != http.StatusNotFound {
			t.Fatalf("404 publik status=%d mau 404", rec.Code)
		}
	}
	_ = get("/.env", "", "")
	var hits int64
	var referrer, status string
	if err := db.QueryRowContext(ctx,
		`SELECT hits, referrer, status FROM not_found_logs WHERE path='/lm62-hilang-artikel/'`).
		Scan(&hits, &referrer, &status); err != nil {
		t.Fatalf("log 404 tidak tercatat: %v", err)
	}
	if hits != 2 || referrer != "https://google.example/search" || status != "open" {
		t.Errorf("log 404 hits=%d referrer=%q status=%s, mau 2/referrer tanpa query/open", hits, referrer, status)
	}
	var probes int
	_ = db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM not_found_logs WHERE path='/.env'`).Scan(&probes)
	if probes != 0 {
		t.Errorf("probe /.env ikut dicatat (%d baris)", probes)
	}

	// --- RBAC halaman ---
	if rec := get("/admin/link-monitor", "author", ""); rec.Code != http.StatusForbidden {
		t.Errorf("author status=%d mau 403", rec.Code)
	}
	if rec := get("/admin/link-monitor", "editor", ""); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), "Monitor Link") ||
		!strings.Contains(rec.Body.String(), "/lm62-hilang-artikel/") {
		t.Fatalf("editor halaman monitor status=%d", rec.Code)
	}

	// --- Pemindaian ---
	if rec := postForm("/admin/link-monitor/scan", "editor", url.Values{}); rec.Code != http.StatusSeeOther {
		t.Fatalf("mulai pindai status=%d body=%s", rec.Code, rec.Body.String())
	}
	deadline := time.Now().Add(20 * time.Second)
	var body string
	for time.Now().Before(deadline) {
		rec := get("/admin/link-monitor", "admin", "")
		body = rec.Body.String()
		if strings.Contains(body, "/lm62-cara-instal-wordpress/") &&
			strings.Contains(body, "tidak dapat dipastikan") {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	for _, want := range []string{
		"/lm62-cara-instal-wordpress/", "rusak", "tidak dapat dipastikan",
		"https://127.0.0.1/hilang", "LM62 Sumber Tautan",
		"/lm62-cara-install-wordpress/", // saran perbaikan
	} {
		if !strings.Contains(body, want) {
			t.Errorf("halaman monitor sesudah pindai tidak memuat %q", want)
		}
	}
	var brokenID, unknownID int64
	var brokenResult, unknownResult string
	if err := db.QueryRowContext(ctx,
		`SELECT id, result FROM broken_links WHERE post_id=? AND url='/lm62-cara-instal-wordpress/'`,
		sumberID).Scan(&brokenID, &brokenResult); err != nil {
		t.Fatalf("broken internal tidak tercatat: %v", err)
	}
	if err := db.QueryRowContext(ctx,
		`SELECT id, result FROM broken_links WHERE post_id=? AND url='https://127.0.0.1/hilang'`,
		sumberID).Scan(&unknownID, &unknownResult); err != nil {
		t.Fatalf("eksternal unknown tidak tercatat: %v", err)
	}
	if brokenResult != "broken" || unknownResult != "unknown" {
		t.Errorf("result broken=%s unknown=%s", brokenResult, unknownResult)
	}
	var healthyRows int
	_ = db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM broken_links WHERE post_id=? AND url IN ('/lm62-cara-install-wordpress/','/kategori/lm62-tutorial/','mailto:halo@test.local')`,
		sumberID).Scan(&healthyRows)
	if healthyRows != 0 {
		t.Errorf("link sehat/dilewati ikut tercatat (%d baris)", healthyRows)
	}

	// --- Redirect 1 klik dari log 404: editor ditolak, admin bisa ---
	var notFoundID int64
	if err := db.QueryRowContext(ctx,
		`SELECT id FROM not_found_logs WHERE path='/lm62-hilang-artikel/'`).Scan(&notFoundID); err != nil {
		t.Fatal(err)
	}
	redirectPath := "/admin/link-monitor/notfound/" + strconv.FormatInt(notFoundID, 10) + "/redirect"
	if rec := postForm(redirectPath, "editor", url.Values{"target": {"/lm62-cara-install-wordpress/"}}); rec.Code != http.StatusForbidden {
		t.Errorf("editor buat redirect status=%d mau 403", rec.Code)
	}
	if rec := postForm(redirectPath, "admin", url.Values{"target": {"/lm62-cara-install-wordpress/"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("admin buat redirect status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := get("/lm62-hilang-artikel/", "", ""); rec.Code != http.StatusMovedPermanently ||
		!strings.Contains(rec.Header().Get("Location"), "/lm62-cara-install-wordpress/") {
		t.Errorf("path lama sesudah redirect status=%d location=%q mau 301 ke tujuan",
			rec.Code, rec.Header().Get("Location"))
	}
	_ = db.QueryRowContext(ctx,
		`SELECT status FROM not_found_logs WHERE id=?`, notFoundID).Scan(&status)
	if status != "resolved" {
		t.Errorf("log 404 sesudah redirect status=%s mau resolved", status)
	}

	// --- Perbaiki link 1 klik oleh editor + revisi ---
	fixPath := "/admin/link-monitor/broken/" + strconv.FormatInt(brokenID, 10) + "/fix"
	if rec := postForm(fixPath, "editor", url.Values{"target": {"/lm62-cara-install-wordpress/"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("perbaiki link status=%d body=%s", rec.Code, rec.Body.String())
	}
	var content string
	_ = db.QueryRowContext(ctx, `SELECT content FROM posts WHERE id=?`, sumberID).Scan(&content)
	if strings.Contains(content, "/lm62-cara-instal-wordpress/") ||
		strings.Count(content, "/lm62-cara-install-wordpress/") != 2 {
		t.Errorf("konten sesudah perbaikan salah: %s", content)
	}
	var revisions int
	_ = db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM post_revisions WHERE post_id=?`, sumberID).Scan(&revisions)
	if revisions == 0 {
		t.Errorf("revisi sebelum perbaikan link tidak tersimpan")
	}
	_ = db.QueryRowContext(ctx,
		`SELECT status FROM broken_links WHERE id=?`, brokenID).Scan(&status)
	if status != "resolved" {
		t.Errorf("broken link sesudah diperbaiki status=%s mau resolved", status)
	}

	// --- Abaikan yang tidak dapat dipastikan ---
	ignorePath := "/admin/link-monitor/broken/" + strconv.FormatInt(unknownID, 10) + "/action"
	if rec := postForm(ignorePath, "editor", url.Values{"action": {"ignore"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("abaikan status=%d", rec.Code)
	}
	if rec := get("/admin/link-monitor?status=ignored", "admin", ""); !strings.Contains(rec.Body.String(), "https://127.0.0.1/hilang") {
		t.Errorf("daftar diabaikan tidak memuat link unknown")
	}
	if rec := get("/admin/link-monitor?status=open", "admin", ""); strings.Contains(rec.Body.String(), "https://127.0.0.1/hilang") {
		t.Errorf("link diabaikan masih tampil di daftar terbuka")
	}
}
