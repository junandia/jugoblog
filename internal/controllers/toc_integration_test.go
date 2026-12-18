package controllers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/controllers"
	"github.com/junandia/jugoblog/internal/database"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/views"
)

// Integrasi HTTP TOC + paginasi pencarian di database bersih.
// Gate sama dengan models: JUGOBLOG_TEST_SEARCH=1 dan DB_NAME
// mengandung "test". Seed slug berawalan f4toc-.
func TestTOCSearchHTTPIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_SEARCH") != "1" {
		t.Skip("JUGOBLOG_TEST_SEARCH != 1")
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
	exec := func(q string, args ...any) {
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	exec(`DELETE FROM posts WHERE slug LIKE 'f4toc-%'`)
	exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role)
		VALUES ('f4tocauthor','f4toc@test.local','x','F4 TOC','f4toc-author','author')
		ON DUPLICATE KEY UPDATE display_name=VALUES(display_name)`)
	var authorID int64
	if err := db.QueryRowContext(ctx,
		`SELECT id FROM users WHERE username='f4tocauthor'`).Scan(&authorID); err != nil {
		t.Fatal(err)
	}
	post := func(slug, title, content string) {
		exec(`INSERT INTO posts (author_id,type,title,slug,excerpt,content,status,published_at)
			VALUES (?,'post',?,?,?,?,'published','2026-12-10 10:00:00')`,
			authorID, title, slug, "ringkasan", content)
	}
	post("f4toc-banyak-heading", "Artikel Banyak Heading",
		`<h2>Awal Mula</h2><p>isi</p><h3>Detail Kecil</h3><p>isi</p><h2 id="tetap">Penutup</h2><p>isi</p>`)
	post("f4toc-sedikit-heading", "Artikel Sedikit Heading",
		`<h2>Satu-satunya</h2><p>isi</p><p>paragraf</p>`)
	for i := 1; i <= 12; i++ {
		post("f4toc-cari-"+strconv.Itoa(i), "Seri Cari HTTP", "<p>katacarihttp seri</p>")
	}

	v, err := views.New()
	if err != nil {
		t.Fatal(err)
	}
	app := controllers.NewApp(v, models.NewStore(db), cfg)
	get := func(path, slug string, h http.HandlerFunc) (int, string) {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if slug != "" {
			req.SetPathValue("slug", slug)
		}
		rec := httptest.NewRecorder()
		h(rec, req)
		return rec.Code, rec.Body.String()
	}

	code, body := get("/f4toc-banyak-heading/", "f4toc-banyak-heading", app.ShowPost)
	if code != 200 {
		t.Fatalf("artikel TOC status %d", code)
	}
	for _, want := range []string{"Daftar Isi", `href="#awal-mula"`, `id="awal-mula"`,
		`href="#detail-kecil"`, "toc-h3", `href="#tetap"`, `id="tetap"`} {
		if !strings.Contains(body, want) {
			t.Errorf("halaman TOC tidak memuat %q", want)
		}
	}
	code, body = get("/f4toc-sedikit-heading/", "f4toc-sedikit-heading", app.ShowPost)
	if code != 200 {
		t.Fatalf("artikel tanpa TOC status %d", code)
	}
	if strings.Contains(body, "Daftar Isi") {
		t.Error("artikel <3 heading tidak boleh menampilkan Daftar Isi")
	}

	code, body = get("/cari/?q=katacarihttp&page=1", "", app.Search)
	if code != 200 || !strings.Contains(body, "12 artikel ditemukan") {
		t.Fatalf("cari p1 status %d, total tidak tampil", code)
	}
	if !strings.Contains(body, "page=2") || !strings.Contains(body, "Berikutnya") {
		t.Error("cari p1 tanpa link Berikutnya page=2")
	}
	if !strings.Contains(body, "<mark>katacarihttp</mark>") {
		t.Error("cari p1 tanpa snippet mark")
	}
	code, body = get("/cari/?q=katacarihttp&page=2", "", app.Search)
	if code != 200 || !strings.Contains(body, "Sebelumnya") ||
		!strings.Contains(body, "q=katacarihttp") {
		t.Errorf("cari p2 status %d, link Sebelumnya/q tidak dipertahankan", code)
	}
}
