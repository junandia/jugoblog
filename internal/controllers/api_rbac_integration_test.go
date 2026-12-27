package controllers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/controllers"
	"github.com/junandia/jugoblog/internal/database"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/routes"
	"github.com/junandia/jugoblog/internal/views"
)

// Integrasi RBAC REST API (temuan pentest H1 19 Des 2026): token
// author tidak bisa publish, tidak bisa mengubah/menghapus artikel
// admin, atribusi milik pemilik token; token admin tetap bisa
// publish. canonical_url javascript: ditolak (L4).
// Gate JUGOBLOG_TEST_API_RBAC=1, DB_NAME wajib mengandung "test".
func TestAPIRBACIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_API_RBAC") != "1" {
		t.Skip("JUGOBLOG_TEST_API_RBAC != 1")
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
	exec(`DELETE FROM posts WHERE slug LIKE 'apirbac-%'`)
	exec(`DELETE FROM media WHERE file_name LIKE 'apirbac-%'`)
	mkUser := func(username, role string) int64 {
		exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role,is_active)
			VALUES (?,?, 'x', ?, ?, ?, 1)
			ON DUPLICATE KEY UPDATE role=VALUES(role), is_active=1`,
			username, username+"@test.local", username, username, role)
		var id int64
		if err := db.QueryRowContext(ctx,
			`SELECT id FROM users WHERE username=?`, username).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	adminID := mkUser("apirbac-admin", "admin")
	authorID := mkUser("apirbac-author", "author")
	adminPostID := exec(`INSERT INTO posts (author_id,type,title,slug,content,status)
		VALUES (?,'post','Artikel Admin','apirbac-admin-post','<p>x</p>','published')`, adminID)

	store := models.NewStore(db)
	adminToken := "jgb_apirbac_admin_uji"
	authorToken := "jgb_apirbac_author_uji"
	readonlyToken := "jgb_apirbac_readonly_uji"
	for _, tc := range []struct {
		name, token, scopes string
		owner               int64
	}{
		{"apirbac-admin-uji", adminToken, "posts:read,posts:write,posts:delete", adminID},
		{"apirbac-author-uji", authorToken, "posts:read,posts:write,posts:delete", authorID},
		{"apirbac-readonly-uji", readonlyToken, "posts:read", authorID},
	} {
		if _, err := store.CreateAPITokenForUser(ctx, tc.name,
			controllers.TokenHash(tc.token), tc.scopes, tc.owner); err != nil {
			t.Fatal(err)
		}
	}
	vw, err := views.New()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(routes.New(controllers.NewApp(vw, store, cfg)))
	defer srv.Close()

	call := func(token, method, path string, body any) (int, map[string]any) {
		var reader io.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			reader = bytes.NewReader(raw)
		}
		req, _ := http.NewRequest(method, srv.URL+path, reader)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		out := map[string]any{}
		_ = json.Unmarshal(raw, &out)
		return resp.StatusCode, out
	}

	// Author create published + author_slug admin: dipaksa draft
	// milik author sendiri (kedua jalur POST).
	for _, path := range []string{"/api/v1/posts", "/api/posts"} {
		code, out := call(authorToken, http.MethodPost, path, map[string]any{
			"title": "Draft Author API", "content": "<p>x</p>",
			"status": "published", "author_slug": "apirbac-admin",
			"slug": "apirbac-author-" + strings.ReplaceAll(path, "/", "-"),
		})
		if code != http.StatusCreated || out["status"] != "draft" ||
			out["author"] != "apirbac-author" {
			t.Fatalf("author POST %s = %d %v, mau 201 draft milik author", path, code, out)
		}
		saved, err := store.GetPostAdmin(ctx, int64(out["id"].(float64)))
		if err != nil || saved.AuthorID != authorID || saved.Status != "draft" {
			t.Fatalf("author POST %s tersimpan salah: %+v err=%v", path, saved, err)
		}
	}
	// Author PUT/DELETE artikel admin: 403, artikel utuh.
	adminPath := fmt.Sprintf("/api/v1/posts/%d", adminPostID)
	if code, _ := call(authorToken, http.MethodPut, adminPath, map[string]any{
		"title": "Diubah Author", "status": "draft",
	}); code != http.StatusForbidden {
		t.Fatalf("author PUT artikel admin = %d, mau 403", code)
	}
	if code, _ := call(authorToken, http.MethodDelete, adminPath, nil); code != http.StatusForbidden {
		t.Fatalf("author DELETE artikel admin = %d, mau 403", code)
	}
	if saved, err := store.GetPostAdmin(ctx, adminPostID); err != nil ||
		saved.Title != "Artikel Admin" || saved.Status != "published" {
		t.Fatalf("artikel admin berubah: %+v err=%v", saved, err)
	}
	// Author PUT artikel sendiri dengan status published: tetap draft.
	code, out := call(authorToken, http.MethodPost, "/api/v1/posts", map[string]any{
		"title": "Milik Author", "content": "<p>x</p>", "slug": "apirbac-own",
	})
	if code != http.StatusCreated {
		t.Fatalf("author create own = %d %v", code, out)
	}
	ownID := int64(out["id"].(float64))
	code, out = call(authorToken, http.MethodPut,
		fmt.Sprintf("/api/v1/posts/%d", ownID),
		map[string]any{"title": "Milik Author 2", "status": "published"})
	if code != http.StatusOK || out["data"].(map[string]any)["status"] != "draft" {
		t.Fatalf("author PUT own published = %d %v, mau 200 draft", code, out)
	}
	// Token read-only tidak bisa menulis di kedua jalur.
	for _, path := range []string{"/api/v1/posts", "/api/posts"} {
		if code, _ := call(readonlyToken, http.MethodPost, path, map[string]any{
			"title": "X", "content": "<p>x</p>",
		}); code != http.StatusForbidden {
			t.Fatalf("read-only POST %s = %d, mau 403", path, code)
		}
	}
	// Admin tetap bisa publish + atribusi pemilik token. Sejak
	// gerbang pra-terbit #61 artikelnya harus lolos SEO checker
	// (frasa kunci, meta, ±800 kata, featured image, internal link).
	mediaID := exec(`INSERT INTO media (file_name,file_path,mime_type,file_size,alt_text,uploaded_by)
		VALUES ('apirbac-featured.jpg','/uploads/apirbac-featured.jpg','image/jpeg',10,'Thumbnail terbit admin API',?)`, adminID)
	code, out = call(adminToken, http.MethodPost, "/api/v1/posts", map[string]any{
		"title":   "Terbit Admin API yang Aman untuk Publikasi Otomatis",
		"content": ed61SEOContent("Terbit admin API yang aman bisa dilakukan lewat token."),
		"status":  "published", "slug": "apirbac-terbit-admin-api",
		"meta_description": "Terbit admin API yang aman untuk publikasi otomatis JuGoBlog dengan checklist SEO lengkap dan featured image yang sesuai standar.",
		"focus_keyword":    "terbit admin API", "featured_image_id": mediaID,
	})
	if code != http.StatusCreated || out["status"] != "published" ||
		out["author"] != "apirbac-admin" {
		t.Fatalf("admin POST published = %d %v", code, out)
	}
	// canonical_url javascript: ditolak (L4), https diterima.
	if code, _ := call(adminToken, http.MethodPost, "/api/v1/posts", map[string]any{
		"title": "Canonical Jahat", "content": "<p>x</p>",
		"slug": "apirbac-canonical-bad", "canonical_url": "javascript:alert(1)",
	}); code != http.StatusUnprocessableEntity {
		t.Fatalf("canonical javascript: = %d, mau 422", code)
	}
	if code, _ := call(adminToken, http.MethodPost, "/api/v1/posts", map[string]any{
		"title": "Canonical Baik", "content": "<p>x</p>",
		"slug": "apirbac-canonical-ok", "canonical_url": "https://example.com/artikel/",
	}); code != http.StatusCreated {
		t.Fatalf("canonical https = %d, mau 201", code)
	}
}
