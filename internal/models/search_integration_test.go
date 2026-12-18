package models_test

import (
	"context"
	"database/sql"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/database"
	"github.com/junandia/jugoblog/internal/models"
)

// Test integrasi pencarian full-text + artikel terkait di database
// bersih. Jalan hanya bila JUGOBLOG_TEST_SEARCH=1 dan DB_NAME
// mengandung "test" (pengaman: tidak pernah menyentuh staging/live).
// Seed memakai slug berawalan f4- dan dibersihkan di awal.
func TestSearchRelatedIntegration(t *testing.T) {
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
	applied, err := database.Migrate(ctx, db)
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	t.Logf("migration diterapkan: %v", applied)
	var idx int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='posts' AND INDEX_NAME='ft_posts_search'
		AND INDEX_TYPE='FULLTEXT'`).Scan(&idx); err != nil || idx != 3 {
		t.Fatalf("indeks ft_posts_search: count=%d err=%v (mau 3 kolom)", idx, err)
	}

	seedSearch(t, ctx, db)
	store := models.NewStore(db)

	// Full-text kata isi: yang paling relevan (paling sering) di depan
	// walau lebih tua; draft dan page tidak ikut.
	res, err := store.SearchPostsPage(ctx, "zebraungu", 1, 10)
	if err != nil {
		t.Fatalf("SearchPostsPage zebraungu: %v", err)
	}
	if res.Total != 2 || len(res.Posts) != 2 {
		t.Fatalf("zebraungu total=%d posts=%d, mau 2/2", res.Total, len(res.Posts))
	}
	if res.Posts[0].Slug != "f4-zebra-relevan" || res.Posts[1].Slug != "f4-zebra-sekali" {
		t.Fatalf("urutan relevansi salah: %s, %s", res.Posts[0].Slug, res.Posts[1].Slug)
	}
	// Snippet: mark ada, markup konten tidak lolos.
	if !strings.Contains(res.Posts[0].Snippet, "<mark>zebraungu</mark>") {
		t.Errorf("snippet tanpa mark: %s", res.Posts[0].Snippet)
	}
	if strings.Contains(res.Posts[0].Snippet, "<script>") {
		t.Errorf("snippet XSS: %s", res.Posts[0].Snippet)
	}

	// Kata pendek 2 huruf: fallback LIKE tetap ketemu.
	res, err = store.SearchPostsPage(ctx, "go", 1, 10)
	if err != nil {
		t.Fatalf("SearchPostsPage go: %v", err)
	}
	found := false
	for _, p := range res.Posts {
		if p.Slug == "f4-bahasa-go" {
			found = true
		}
	}
	if !found {
		t.Errorf("kata pendek 'go' tidak menemukan f4-bahasa-go (total %d)", res.Total)
	}

	// Paginasi >10 hasil.
	p1, err := store.SearchPostsPage(ctx, "artikelpaginasi", 1, 10)
	if err != nil {
		t.Fatalf("paginasi p1: %v", err)
	}
	p2, err := store.SearchPostsPage(ctx, "artikelpaginasi", 2, 10)
	if err != nil {
		t.Fatalf("paginasi p2: %v", err)
	}
	if p1.Total < 12 || len(p1.Posts) != 10 || p1.TotalPages < 2 {
		t.Fatalf("p1 total=%d posts=%d pages=%d", p1.Total, len(p1.Posts), p1.TotalPages)
	}
	if len(p2.Posts) == 0 || p2.Page != 2 {
		t.Fatalf("p2 posts=%d page=%d", len(p2.Posts), p2.Page)
	}
	for _, a := range p1.Posts {
		for _, b := range p2.Posts {
			if a.Slug == b.Slug {
				t.Errorf("slug %s muncul di dua halaman", a.Slug)
			}
		}
	}

	// Artikel terkait: skor kategori+tag+judul, maks 4, tanpa
	// draft/page/diri sendiri.
	main, err := store.PostBySlug(ctx, "f4-utama")
	if err != nil {
		t.Fatalf("PostBySlug f4-utama: %v", err)
	}
	related, err := store.RelatedPosts(ctx, main, 4)
	if err != nil {
		t.Fatalf("RelatedPosts: %v", err)
	}
	if len(related) != 4 {
		t.Fatalf("related=%d, mau 4", len(related))
	}
	slugs := []string{}
	for _, p := range related {
		slugs = append(slugs, p.Slug)
		if p.Slug == "f4-utama" || p.Slug == "f4-draft" || p.Slug == "f4-halaman" {
			t.Errorf("related memuat %s yang terlarang", p.Slug)
		}
	}
	t.Logf("urutan related: %v", slugs)
	if slugs[0] != "f4-terkait-kuat" || slugs[1] != "f4-terkait-sedang" {
		t.Errorf("dua teratas related salah: %v", slugs)
	}
	want := map[string]bool{"f4-terkait-kuat": true, "f4-terkait-sedang": true,
		"f4-terkait-tag": true, "f4-terkait-judul": true}
	for _, s := range slugs {
		if !want[s] {
			t.Errorf("related memuat %s di luar empat berkait: %v", s, slugs)
		}
	}
}

func seedSearch(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	exec := func(q string, args ...any) sql.Result {
		res, err := db.ExecContext(ctx, q, args...)
		if err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
		return res
	}
	exec(`DELETE FROM posts WHERE slug LIKE 'f4-%'`)
	exec(`DELETE FROM categories WHERE slug LIKE 'f4-%'`)
	exec(`DELETE FROM tags WHERE slug LIKE 'f4-%'`)
	exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role)
		VALUES ('f4author','f4@test.local','x','F4 Author','f4-author','author')
		ON DUPLICATE KEY UPDATE display_name=VALUES(display_name)`)
	var authorID int64
	if err := db.QueryRowContext(ctx,
		`SELECT id FROM users WHERE username='f4author'`).Scan(&authorID); err != nil {
		t.Fatal(err)
	}
	cat := func(slug, name string) int64 {
		id, _ := exec(`INSERT INTO categories (name,slug) VALUES (?,?)`, name, slug).LastInsertId()
		return id
	}
	tag := func(slug, name string) int64 {
		id, _ := exec(`INSERT INTO tags (name,slug) VALUES (?,?)`, name, slug).LastInsertId()
		return id
	}
	catTek := cat("f4-teknologi", "F4 Teknologi")
	catMasak := cat("f4-masak", "F4 Masak")
	tagGo := tag("f4-golang", "F4 Golang")
	tagCMS := tag("f4-cms", "F4 CMS")

	post := func(slug, title, content, typ, status, published string, catID int64, tagIDs ...int64) {
		var catArg any
		if catID > 0 {
			catArg = catID
		}
		id, _ := exec(`INSERT INTO posts (author_id,category_id,type,title,slug,excerpt,content,status,published_at)
			VALUES (?,?,?,?,?,?,?,?,?)`,
			authorID, catArg, typ, title, slug, "ringkasan "+slug, content, status, published).LastInsertId()
		for _, tg := range tagIDs {
			exec(`INSERT INTO post_tags (post_id,tag_id) VALUES (?,?)`, id, tg)
		}
	}

	post("f4-utama", "Panduan Golang untuk CMS Blog",
		"<h2>Awal</h2><p>isi</p><h3>Detail</h3><p>isi</p><h2>Penutup</h2><p>isi</p>",
		"post", "published", "2026-12-10 10:00:00", catTek, tagGo, tagCMS)
	// Skor tertinggi: kategori sama + 2 tag sama + judul mirip.
	post("f4-terkait-kuat", "Golang CMS Blog Lanjutan", "<p>materi lanjutan terstruktur</p>",
		"post", "published", "2026-12-09 10:00:00", catTek, tagGo, tagCMS)
	// Sedang: kategori sama + 1 tag, judul/isi tidak mirip.
	post("f4-terkait-sedang", "Tips Menulis Rapi", "<p>menulis rapi setiap hari dengan tenang</p>",
		"post", "published", "2026-12-08 10:00:00", catTek, tagGo)
	// Lemah: hanya 1 tag sama.
	post("f4-terkait-tag", "Resep Dapur Sederhana", "<p>memasak nasi dan sayur segar</p>",
		"post", "published", "2026-12-07 10:00:00", catMasak, tagGo)
	// Lemah: hanya kemiripan judul.
	post("f4-terkait-judul", "Blog CMS Golang Panduan", "<p>catatan acak tentang kebun</p>",
		"post", "published", "2026-12-06 10:00:00", catMasak)
	post("f4-draft", "Panduan Golang CMS Blog Draft", "<p>zebraungu zebraungu</p>",
		"post", "draft", "2026-12-11 10:00:00", catTek, tagGo, tagCMS)
	post("f4-halaman", "Halaman Golang CMS Blog", "<p>zebraungu</p>",
		"page", "published", "2026-12-11 10:00:00", catTek, tagGo, tagCMS)

	post("f4-zebra-relevan", "Catatan Lapangan Satu",
		"<p><script>alert(1)</script> "+strings.Repeat("zebraungu ", 10)+"di padang</p>",
		"post", "published", "2026-12-01 10:00:00", catMasak)
	post("f4-zebra-sekali", "Catatan Lapangan Dua", "<p>sekali zebraungu lewat</p>",
		"post", "published", "2026-12-12 10:00:00", catMasak)
	// Kategori masak supaya tidak ikut skor terkait f4-utama.
	post("f4-bahasa-go", "Bahasa Pemrograman Ringan", "<p>bahasa go itu sederhana dan cepat</p>",
		"post", "published", "2026-12-17 10:00:00", catMasak)
	for i := 1; i <= 12; i++ {
		post("f4-paginasi-"+strconv.Itoa(i), "Seri Paginasi",
			"<p>artikelpaginasi nomor seri</p>",
			"post", "published", "2026-12-02 10:00:00", catMasak)
	}
}
