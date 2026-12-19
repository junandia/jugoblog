package models_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/database"
	"github.com/junandia/jugoblog/internal/models"
)

// Test integrasi saran internal link SEO checker (kartu #43) di
// database bersih. Jalan hanya bila JUGOBLOG_TEST_SEO=1 dan
// DB_NAME mengandung "test" (pengaman staging/live). Seed slug
// berawalan seo43- dan dibersihkan di awal.
func TestInternalLinkSuggestionsIntegration(t *testing.T) {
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
	exec(`DELETE FROM posts WHERE slug LIKE 'seo43-%'`)
	exec(`DELETE FROM categories WHERE slug LIKE 'seo43-%'`)
	exec(`DELETE FROM tags WHERE slug LIKE 'seo43-%'`)
	exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role)
		VALUES ('seo43author','seo43@test.local','x','SEO43','seo43-author','author')
		ON DUPLICATE KEY UPDATE display_name=VALUES(display_name)`)
	var authorID int64
	if err := db.QueryRowContext(ctx,
		`SELECT id FROM users WHERE username='seo43author'`).Scan(&authorID); err != nil {
		t.Fatal(err)
	}
	catID := exec(`INSERT INTO categories (name,slug) VALUES ('Tutorial HP','seo43-tutorial-hp')`)
	otherCatID := exec(`INSERT INTO categories (name,slug) VALUES ('Lainnya','seo43-lainnya')`)
	tagID := exec(`INSERT INTO tags (name,slug) VALUES ('android','seo43-android')`)

	post := func(slug, title, content, typ, status string, cat int64) int64 {
		return exec(`INSERT INTO posts (author_id,category_id,type,title,slug,excerpt,content,status,published_at)
			VALUES (?,?,?,?,?,?,?,?,'2026-12-10 10:00:00')`,
			authorID, cat, typ, title, slug, "ringkasan", content, status)
	}
	selfID := post("seo43-artikel-ini", "Cara Reset HP Android",
		"<p>reset hp android</p>", "post", "draft", catID)
	relevantID := post("seo43-backup-data", "Cara Backup Data HP",
		"<p>backup data sebelum reset hp</p>", "post", "published", catID)
	exec(`INSERT INTO post_tags (post_id,tag_id) VALUES (?,?)`, relevantID, tagID)
	post("seo43-draft-sama", "Draft Kategori Sama",
		"<p>reset hp</p>", "post", "draft", catID)
	post("seo43-halaman-sama", "Halaman Kategori Sama",
		"<p>reset hp</p>", "page", "published", catID)
	post("seo43-tidak-relevan", "Resep Masakan Rumahan",
		"<p>bumbu dapur sederhana</p>", "post", "published", otherCatID)
	// Terjadwal belum waktunya tidak boleh disarankan.
	exec(`INSERT INTO posts (author_id,category_id,type,title,slug,excerpt,content,status,published_at)
		VALUES (?,?, 'post','Terjadwal Nanti','seo43-terjadwal','ringkasan','<p>reset hp</p>','scheduled','2999-01-01 10:00:00')`,
		authorID, catID)

	store := models.NewStore(db)
	got, err := store.InternalLinkSuggestions(ctx, selfID, catID,
		[]int64{tagID}, "Cara Reset HP Android", 6)
	if err != nil {
		t.Fatalf("InternalLinkSuggestions: %v", err)
	}
	// Saran teratas yang paling relevan (kategori+tag sama);
	// diri sendiri/draft/page/terjadwal/tidak relevan tidak ikut.
	// (Artikel relevan dari seed test lain di database yang sama
	// boleh muncul di bawahnya.)
	if len(got) == 0 || got[0].Post.Slug != "seo43-backup-data" {
		var slugs []string
		for _, g := range got {
			slugs = append(slugs, g.Post.Slug)
		}
		t.Fatalf("saran=%v, mau teratas seo43-backup-data", slugs)
	}
	for _, g := range got {
		switch g.Post.Slug {
		case "seo43-artikel-ini", "seo43-draft-sama", "seo43-halaman-sama",
			"seo43-tidak-relevan", "seo43-terjadwal":
			t.Errorf("saran tidak valid ikut: %s", g.Post.Slug)
		}
	}
	if !strings.Contains(got[0].Reason, "kategori sama") ||
		!strings.Contains(got[0].Reason, "1 tag sama") {
		t.Errorf("alasan=%q, mau kategori+tag sama", got[0].Reason)
	}

	// Tanpa bahan relevansi: kosong, bukan artikel acak.
	got, err = store.InternalLinkSuggestions(ctx, selfID, 0, nil, "", 6)
	if err != nil || len(got) != 0 {
		t.Errorf("tanpa bahan: got=%d err=%v, mau kosong", len(got), err)
	}
	// Query full-text saja (tanpa kategori/tag) tetap menemukan
	// yang mirip dan tidak menyertakan diri sendiri/draft.
	got, err = store.InternalLinkSuggestions(ctx, selfID, 0, nil, "backup data", 6)
	if err != nil {
		t.Fatalf("saran full-text: %v", err)
	}
	found := false
	for _, g := range got {
		if g.Post.Slug == "seo43-backup-data" {
			found = true
		}
		if g.Post.ID == selfID || g.Post.Status != "published" {
			t.Errorf("saran tidak valid ikut: %s status=%s", g.Post.Slug, g.Post.Status)
		}
	}
	if !found {
		t.Errorf("saran full-text tidak menemukan seo43-backup-data: %+v", got)
	}
}
