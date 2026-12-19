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

// Test integrasi redirect manager di database bersih: CRUD, konflik
// slug artikel/kategori, loop A->B->A, dan log hit. Jalan hanya
// bila JUGOBLOG_TEST_REDIRECT=1 dan DB_NAME mengandung "test"
// (pengaman: tidak pernah menyentuh staging/live).
func TestRedirectIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_REDIRECT") != "1" {
		t.Skip("JUGOBLOG_TEST_REDIRECT != 1")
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
	store := models.NewStore(db)

	// Bersihkan sisa run sebelumnya (slug/path berawalan r37-).
	for _, q := range []string{
		"DELETE FROM redirects WHERE old_path LIKE '/r37-%'",
		"DELETE FROM posts WHERE slug LIKE 'r37-%'",
		"DELETE FROM categories WHERE slug LIKE 'r37-%'",
		"DELETE FROM users WHERE username='r37-admin'",
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("bersih %q: %v", q, err)
		}
	}
	adminID, err := store.UpsertUser(ctx, models.User{
		Username: "r37-admin", Email: "r37@example.test",
		PasswordHash: "x", DisplayName: "R37 Admin", Slug: "r37-admin", Role: "admin",
	})
	if err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	if err := store.SaveCategory(ctx, models.Category{Name: "R37 Kategori", Slug: "r37-kategori"}); err != nil {
		t.Fatalf("SaveCategory: %v", err)
	}
	if _, err := store.SavePost(ctx, models.Post{
		AuthorID: adminID, Title: "R37 Artikel", Slug: "r37-artikel",
		ContentHTML: "<p>isi</p>", Status: "published", Type: "post",
	}); err != nil {
		t.Fatalf("SavePost: %v", err)
	}

	// Konflik slug artikel dan kategori ditolak.
	if _, err := store.SaveRedirect(ctx, models.Redirect{
		OldPath: "/r37-artikel/", NewPath: "/tujuan/", StatusCode: 301,
	}); err == nil || !strings.Contains(err.Error(), "konflik") {
		t.Errorf("konflik slug artikel tidak ditolak: %v", err)
	}
	if _, err := store.SaveRedirect(ctx, models.Redirect{
		OldPath: "/kategori/r37-kategori/", NewPath: "/tujuan/", StatusCode: 301,
	}); err == nil || !strings.Contains(err.Error(), "konflik") {
		t.Errorf("konflik slug kategori tidak ditolak: %v", err)
	}
	// Status selain 301/302 ditolak.
	if _, err := store.SaveRedirect(ctx, models.Redirect{
		OldPath: "/r37-a/", NewPath: "/r37-b/", StatusCode: 307,
	}); err == nil {
		t.Error("status 307 seharusnya ditolak")
	}

	// CRUD + rantai, lalu loop ditolak.
	idA, err := store.SaveRedirect(ctx, models.Redirect{
		OldPath: "/r37-a/", NewPath: "/r37-b/", StatusCode: 301,
	})
	if err != nil {
		t.Fatalf("SaveRedirect A: %v", err)
	}
	if _, err := store.SaveRedirect(ctx, models.Redirect{
		OldPath: "/r37-a", NewPath: "/lain/", StatusCode: 301,
	}); err == nil || !strings.Contains(err.Error(), "sudah dipakai") {
		t.Errorf("duplikat sumber (varian slash) tidak ditolak: %v", err)
	}
	if _, err := store.SaveRedirect(ctx, models.Redirect{
		OldPath: "/r37-b/", NewPath: "/r37-a/", StatusCode: 301,
	}); err == nil || !strings.Contains(err.Error(), "loop") {
		t.Errorf("loop A->B->A tidak ditolak: %v", err)
	}
	idB, err := store.SaveRedirect(ctx, models.Redirect{
		OldPath: "/r37-b/", NewPath: "/r37-artikel/", StatusCode: 302,
	})
	if err != nil {
		t.Fatalf("SaveRedirect B: %v", err)
	}
	// Edit B menjadi loop juga ditolak; edit sah berhasil.
	if _, err := store.SaveRedirect(ctx, models.Redirect{
		ID: idB, OldPath: "/r37-b/", NewPath: "/r37-a/", StatusCode: 302,
	}); err == nil || !strings.Contains(err.Error(), "loop") {
		t.Errorf("edit menjadi loop tidak ditolak: %v", err)
	}
	if _, err := store.SaveRedirect(ctx, models.Redirect{
		ID: idB, OldPath: "/r37-b/", NewPath: "/r37-artikel/", StatusCode: 301,
	}); err != nil {
		t.Errorf("edit sah ditolak: %v", err)
	}

	// Lookup + log hit (termasuk varian tanpa trailing slash).
	target, code, ok := store.RedirectFor(ctx, "/r37-a/")
	if !ok || target != "/r37-b/" || code != 301 {
		t.Fatalf("RedirectFor /r37-a/ = %q %d %v", target, code, ok)
	}
	if _, _, ok := store.RedirectFor(ctx, "/r37-a"); !ok {
		t.Error("RedirectFor varian tanpa slash gagal")
	}
	got, err := store.GetRedirect(ctx, idA)
	if err != nil {
		t.Fatalf("GetRedirect: %v", err)
	}
	if got.HitCount != 2 || got.LastHitAt.IsZero() {
		t.Errorf("log hit = %d kali, terakhir %v; mau 2 kali + waktu terisi",
			got.HitCount, got.LastHitAt)
	}
	list, err := store.ListRedirects(ctx)
	if err != nil || len(list) < 2 {
		t.Errorf("ListRedirects = %d, %v", len(list), err)
	}

	// Hapus.
	if err := store.DeleteRedirect(ctx, idA); err != nil {
		t.Fatalf("DeleteRedirect: %v", err)
	}
	if _, _, ok := store.RedirectFor(ctx, "/r37-a/"); ok {
		t.Error("redirect terhapus masih ditemukan")
	}
}
