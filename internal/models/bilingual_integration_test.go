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

// Test integrasi bilingual di database bersih (kartu #44): pasangan
// id/en slug sama, tautan group, arsip/pencarian per bahasa, seed
// dwibahasa. Jalan hanya bila JUGOBLOG_TEST_BILINGUAL=1 dan DB_NAME
// mengandung "test".
func TestBilingualIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_BILINGUAL") != "1" {
		t.Skip("JUGOBLOG_TEST_BILINGUAL != 1")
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
	store := models.NewStore(db)
	for _, q := range []string{
		"DELETE FROM posts WHERE slug LIKE 'b44-%' OR slug IN ('halo-dari-jugoblog','hello-from-jugoblog')",
		"DELETE FROM categories WHERE slug='b44-kategori'",
		"DELETE FROM users WHERE username='b44-admin'",
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("bersih %q: %v", q, err)
		}
	}
	adminID, err := store.UpsertUser(ctx, models.User{
		Username: "b44-admin", Email: "b44@example.test",
		PasswordHash: "x", DisplayName: "B44 Admin", Slug: "b44-admin", Role: "admin",
	})
	if err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	if err := store.SaveCategory(ctx, models.Category{Name: "B44 Kategori", Slug: "b44-kategori"}); err != nil {
		t.Fatalf("SaveCategory: %v", err)
	}
	var catID int64
	if cats, err := store.Categories(ctx); err == nil {
		for _, c := range cats {
			if c.Slug == "b44-kategori" {
				catID = c.ID
			}
		}
	}

	// Pasangan slug SAMA antar bahasa harus bisa (unik per bahasa).
	idID, err := store.SavePost(ctx, models.Post{
		AuthorID: adminID, CategoryID: catID, Title: "B44 Panduan", Slug: "b44-panduan",
		ContentHTML: "<p>isi panduan bahasa indonesia unikb44</p>", Status: "published",
		Type: "post", Language: "id",
	})
	if err != nil {
		t.Fatalf("SavePost id: %v", err)
	}
	enID, err := store.SavePost(ctx, models.Post{
		AuthorID: adminID, CategoryID: catID, Title: "B44 Guide", Slug: "b44-panduan",
		ContentHTML: "<p>english guide content uniqueb44</p>", Status: "published",
		Type: "post", Language: "en", TranslationOfID: idID,
	})
	if err != nil {
		t.Fatalf("SavePost en slug sama: %v", err)
	}
	// Slug sama bahasa sama tetap ditolak.
	if _, err := store.SavePost(ctx, models.Post{
		AuthorID: adminID, Title: "B44 Duplikat", Slug: "b44-panduan",
		ContentHTML: "<p>x</p>", Status: "published", Type: "post", Language: "en",
	}); err == nil {
		t.Error("slug duplikat bahasa sama seharusnya ditolak")
	}
	// Pasangan bahasa sama ditolak.
	if _, err := store.SavePost(ctx, models.Post{
		AuthorID: adminID, Title: "B44 Lain", Slug: "b44-lain",
		ContentHTML: "<p>x</p>", Status: "published", Type: "post",
		Language: "en", TranslationOfID: enID,
	}); err == nil {
		t.Error("pasangan bahasa sama seharusnya ditolak")
	}

	idPost, err := store.PostBySlugLang(ctx, "b44-panduan", "id")
	if err != nil || idPost.ID != idID {
		t.Fatalf("PostBySlugLang id: %v %+v", err, idPost)
	}
	enPost, err := store.PostBySlugLang(ctx, "b44-panduan", "en")
	if err != nil || enPost.ID != enID || enPost.URLPath() != "/en/b44-panduan/" {
		t.Fatalf("PostBySlugLang en: %v %+v", err, enPost)
	}
	pair, err := store.Translations(ctx, enPost)
	if err != nil || len(pair) != 2 {
		t.Fatalf("Translations: %v %d pasangan", err, len(pair))
	}

	// Arsip + pencarian per bahasa.
	_, archEN, err := store.ArchiveLang(ctx, "kategori", "b44-kategori", "en")
	if err != nil || len(archEN) != 1 || archEN[0].Lang() != "en" {
		t.Fatalf("ArchiveLang en: %v %+v", err, archEN)
	}
	res, err := store.SearchPostsPageLang(ctx, "uniqueb44", 1, 10, "en")
	if err != nil || res.Total != 1 {
		t.Fatalf("Search en: %v total %d", err, res.Total)
	}
	res, err = store.SearchPostsPageLang(ctx, "uniqueb44", 1, 10, "id")
	if err != nil || res.Total != 0 {
		t.Fatalf("Search id bocor: %v total %d", err, res.Total)
	}

	// Seed dwibahasa fresh install.
	if err := store.SeedWelcomePosts(ctx, adminID, catID, "Situs B44"); err != nil {
		t.Fatalf("SeedWelcomePosts: %v", err)
	}
	hello, err := store.PostBySlugLang(ctx, "hello-from-jugoblog", "en")
	if err != nil {
		t.Fatalf("seed en tidak ada: %v", err)
	}
	if pair, err := store.Translations(ctx, hello); err != nil || len(pair) != 2 {
		t.Fatalf("seed pasangan: %v %d", err, len(pair))
	}
}
