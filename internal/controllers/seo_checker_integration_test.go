package controllers_test

import (
	"context"
	"encoding/json"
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

// Integrasi HTTP SEO checker (kartu #43): endpoint wajib login +
// CSRF, JSON berisi skor server-side + saran internal link, dan
// panel tampil di editor. Gate JUGOBLOG_TEST_SEO=1 + DB_NAME
// mengandung "test". Seed slug berawalan seo43http-.
func TestSEOCheckHTTPIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_SEO") != "1" {
		t.Skip("JUGOBLOG_TEST_SEO != 1")
	}
	cfg := config.Load()
	if !strings.Contains(cfg.DBName, "test") {
		t.Fatalf("DB_NAME %q tidak mengandung 'test', menolak jalan", cfg.DBName)
	}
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
	exec(`DELETE FROM posts WHERE slug LIKE 'seo43http-%'`)
	exec(`DELETE FROM categories WHERE slug LIKE 'seo43http-%'`)
	exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role)
		VALUES ('seo43admin','seo43http@test.local','x','SEO43 Admin','seo43http-admin','admin')
		ON DUPLICATE KEY UPDATE display_name=VALUES(display_name)`)
	var authorID int64
	if err := db.QueryRowContext(ctx,
		`SELECT id FROM users WHERE username='seo43admin'`).Scan(&authorID); err != nil {
		t.Fatal(err)
	}
	catID := exec(`INSERT INTO categories (name,slug) VALUES ('Tutorial HP','seo43http-tutorial')`)
	post := func(slug, title, status string) int64 {
		return exec(`INSERT INTO posts (author_id,category_id,type,title,slug,excerpt,content,status,published_at)
			VALUES (?,?,'post',?,?, 'ringkasan','<p>isi artikel</p>',?,'2026-12-10 10:00:00')`,
			authorID, catID, title, slug, status)
	}
	selfID := post("seo43http-artikel-ini", "Cara Reset HP", "draft")
	post("seo43http-backup", "Cara Backup Data HP", "published")
	post("seo43http-draft", "Draft Relevan", "draft")

	store := models.NewStore(db)
	sessionID := strings.Repeat("a", 64)
	exec(`DELETE FROM sessions WHERE id=?`, sessionID)
	if err := store.CreateSession(ctx, sessionID, authorID,
		time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	v, err := views.New()
	if err != nil {
		t.Fatal(err)
	}
	app := controllers.NewApp(v, store, cfg)
	handler := routes.New(app)

	form := url.Values{
		"title": {"Cara Reset HP yang Aman"}, "slug": {"cara-reset-hp"},
		"focus_keyword": {"cara reset hp"}, "content": {"<p>Cara reset hp yang aman.</p>"},
		"exclude_id":  {strconv.FormatInt(selfID, 10)},
		"category_id": {strconv.FormatInt(catID, 10)},
	}
	postForm := func(withAuth, withCSRF bool) *httptest.ResponseRecorder {
		body := url.Values{}
		for k, vs := range form {
			body[k] = vs
		}
		if withCSRF {
			body.Set("csrf", "token-uji")
		}
		req := httptest.NewRequest(http.MethodPost, "/admin/seo-check",
			strings.NewReader(body.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if withAuth {
			req.AddCookie(&http.Cookie{Name: "jugoblog_session", Value: sessionID})
		}
		req.AddCookie(&http.Cookie{Name: "jugoblog_csrf", Value: "token-uji"})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// Tanpa login: redirect ke login, bukan JSON.
	if rec := postForm(false, true); rec.Code != http.StatusSeeOther ||
		!strings.Contains(rec.Header().Get("Location"), "/admin/login") {
		t.Fatalf("tanpa login: status=%d location=%q, mau 303 ke login",
			rec.Code, rec.Header().Get("Location"))
	}
	// Login tanpa CSRF: 403.
	if rec := postForm(true, false); rec.Code != http.StatusForbidden {
		t.Fatalf("tanpa CSRF: status=%d, mau 403", rec.Code)
	}
	// Login + CSRF: JSON skor + saran (bukan diri sendiri/draft).
	rec := postForm(true, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("seo-check status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Score  int `json:"score"`
		Max    int `json:"max"`
		Checks []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"checks"`
		Suggestions []struct {
			Title  string `json:"title"`
			URL    string `json:"url"`
			Reason string `json:"reason"`
		} `json:"suggestions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("JSON tidak valid: %v (%s)", err, rec.Body.String())
	}
	if resp.Max != 100 || resp.Score <= 0 || resp.Score > 100 || len(resp.Checks) != 16 {
		t.Errorf("skor/cek: score=%d max=%d checks=%d, mau max=100 checks=16",
			resp.Score, resp.Max, len(resp.Checks))
	}
	// Saran teratas artikel kategori sama; diri sendiri/draft tidak
	// boleh ikut (artikel relevan lain dari seed test lain di
	// database yang sama boleh muncul di bawahnya).
	if len(resp.Suggestions) == 0 || resp.Suggestions[0].URL != "/seo43http-backup/" {
		t.Errorf("saran teratas=%+v, mau /seo43http-backup/", resp.Suggestions)
	}
	for _, s := range resp.Suggestions {
		if s.URL == "/seo43http-artikel-ini/" || s.URL == "/seo43http-draft/" {
			t.Errorf("saran tidak valid ikut: %+v", s)
		}
	}

	// Panel tampil di editor artikel (render awal server-side).
	req := httptest.NewRequest(http.MethodGet,
		"/admin/posts/"+strconv.FormatInt(selfID, 10)+"/edit", nil)
	req.AddCookie(&http.Cookie{Name: "jugoblog_session", Value: sessionID})
	req.AddCookie(&http.Cookie{Name: "jugoblog_csrf", Value: "token-uji"})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("editor status=%d", rec.Code)
	}
	for _, want := range []string{`id="seo-panel"`, "SEO Checker",
		"Saran Internal Link", `id="seo-score"`, "Jumlah kata 800-1000"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("editor tidak memuat %q", want)
		}
	}
	// Editor tanpa login tetap redirect.
	req = httptest.NewRequest(http.MethodGet, "/admin/posts/new", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Errorf("editor tanpa login status=%d, mau 303", rec.Code)
	}
}
