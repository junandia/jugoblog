package controllers_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/controllers"
	"github.com/junandia/jugoblog/internal/database"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/routes"
	"github.com/junandia/jugoblog/internal/views"
)

// Integrasi tema + editor CSS/HTML kustom. Gate JUGOBLOG_TEST_CUSTOMIZE=1.
func TestCustomizeHTTPIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_CUSTOMIZE") != "1" {
		t.Skip("JUGOBLOG_TEST_CUSTOMIZE != 1")
	}
	cfg := config.Load()
	if !strings.Contains(cfg.DBName, "test") {
		t.Fatalf("DB_NAME %q tidak mengandung 'test'", cfg.DBName)
	}
	ctx := context.Background()
	db, err := database.Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) int64 {
		res, err := db.ExecContext(ctx, q, args...)
		if err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	exec(`DELETE FROM users WHERE username LIKE 'cst%'`)
	hash, _ := bcrypt.GenerateFromPassword([]byte("password-uji-123"), bcrypt.MinCost)
	adminID := exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role,is_active) VALUES ('cstadmin','cstadmin@test.local',?,'Admin','cstadmin','admin',1)`, string(hash))
	authorID := exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role,is_active) VALUES ('cstauthor','cstauthor@test.local',?,'Author','cstauthor','author',1)`, string(hash))
	adminSID, authorSID := strings.Repeat("c", 64), strings.Repeat("d", 64)
	exec(`DELETE FROM sessions WHERE id IN (?,?)`, adminSID, authorSID)
	store := models.NewStore(db)
	if err := store.CreateSession(ctx, adminSID, adminID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateSession(ctx, authorSID, authorID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	_ = store.SetSettings(ctx, map[string]string{"theme": "berita", "theme_accent": "", "custom_css": "", "custom_header_html": "", "custom_footer_html": "", "custom_body_end_html": "", "installed_at": "2026-12-19"})
	vw, err := views.New()
	if err != nil {
		t.Fatal(err)
	}
	app := controllers.NewApp(vw, store, cfg)
	srv := httptest.NewServer(routes.New(app))
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	do := func(method, path, sid string, form url.Values) (int, string) {
		var body io.Reader
		if form != nil {
			body = strings.NewReader(form.Encode())
		}
		req, _ := http.NewRequest(method, srv.URL+path, body)
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if sid != "" {
			req.AddCookie(&http.Cookie{Name: "jugoblog_session", Value: sid})
		}
		req.AddCookie(&http.Cookie{Name: "jugoblog_csrf", Value: "token-csrf-uji"})
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	// Author ditolak.
	if code, _ := do("GET", "/admin/customize", authorSID, nil); code == http.StatusOK {
		t.Fatalf("author GET customize = 200, harus ditolak")
	}
	// Ganti tema gelap + aksen: frontend harus berubah.
	form := url.Values{"csrf": {"token-csrf-uji"}, "theme": {"gelap"}, "accent": {"#dc2626"}}
	if code, _ := do("POST", "/admin/sites/theme", adminSID, form); code != http.StatusSeeOther {
		t.Fatalf("simpan tema = %d", code)
	}
	_, home := do("GET", "/", "", nil)
	if !strings.Contains(home, `class="theme-gelap"`) || !strings.Contains(home, "--teal:#dc2626") {
		t.Fatalf("frontend tidak memakai tema gelap/aksen: %.300s", home)
	}
	// CSS + HTML kustom tersanitasi.
	form = url.Values{"csrf": {"token-csrf-uji"},
		"custom_css":           {".card-title{color:#b91c1c}"},
		"custom_header_html":   {`<div class="promo" onclick="alert(1)">Promo {{site_title}}</div><script>alert(2)</script>`},
		"custom_footer_html":   {`<p>Footer kustom {{year}}</p>`},
		"custom_body_end_html": {`<p>Akhir body</p>`}}
	if code, body := do("POST", "/admin/customize", adminSID, form); code != http.StatusSeeOther {
		t.Fatalf("simpan kustomisasi = %d %s", code, body)
	}
	_, home = do("GET", "/", "", nil)
	for _, want := range []string{"jugoblog-custom-css", ".card-title{color:#b91c1c}", "Promo ", "Footer kustom", "Akhir body"} {
		if !strings.Contains(home, want) {
			t.Errorf("home tidak mengandung %q", want)
		}
	}
	if strings.Contains(home, "onclick") || strings.Contains(home, "alert(2)") {
		t.Errorf("HTML kustom tidak tersanitasi")
	}
	// CSS berbahaya ditolak.
	form.Set("custom_css", "@import url(https://evil.example/x.css);")
	if code, _ := do("POST", "/admin/customize", adminSID, form); code != http.StatusUnprocessableEntity {
		t.Fatalf("CSS @import = %d, mau 422", code)
	}
	// Reset.
	if code, _ := do("POST", "/admin/customize/reset", adminSID, url.Values{"csrf": {"token-csrf-uji"}}); code != http.StatusSeeOther {
		t.Fatalf("reset = %d", code)
	}
	_, home = do("GET", "/", "", nil)
	if strings.Contains(home, "jugoblog-custom-css") || strings.Contains(home, "Promo ") {
		t.Errorf("reset tidak membersihkan kustomisasi")
	}
	_ = store.SetSettings(ctx, map[string]string{"theme": "berita", "theme_accent": ""})
}
