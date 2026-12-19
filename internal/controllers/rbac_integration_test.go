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

// Integrasi RBAC author: author hanya artikel/media sendiri,
// selalu draft, menu admin-only 403. Gate JUGOBLOG_TEST_RBAC=1.
func TestAuthorRBACIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_RBAC") != "1" {
		t.Skip("JUGOBLOG_TEST_RBAC != 1")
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
	exec(`DELETE FROM posts WHERE slug LIKE 'rbac-%'`)
	exec(`DELETE FROM media WHERE file_name LIKE 'rbac-%'`)
	mkUser := func(username, role string) int64 {
		exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role)
			VALUES (?,?, 'x', ?, ?, ?)
			ON DUPLICATE KEY UPDATE role=VALUES(role)`,
			username, username+"@test.local", username, username, role)
		var id int64
		if err := db.QueryRowContext(ctx,
			`SELECT id FROM users WHERE username=?`, username).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	adminID := mkUser("rbac-admin", "admin")
	authorID := mkUser("rbac-author", "author")
	ownID := exec(`INSERT INTO posts (author_id,type,title,slug,content,status)
		VALUES (?,'post','Milik Author','rbac-own','<p>x</p>','draft')`, authorID)
	otherID := exec(`INSERT INTO posts (author_id,type,title,slug,content,status)
		VALUES (?,'post','Milik Admin','rbac-other','<p>x</p>','draft')`, adminID)
	otherMedia := exec(`INSERT INTO media (file_name,file_path,mime_type,file_size,uploaded_by)
		VALUES ('rbac-other.jpg','/uploads/rbac-other.jpg','image/jpeg',10,?)`, adminID)

	store := models.NewStore(db)
	sessionID := strings.Repeat("b", 64)
	exec(`DELETE FROM sessions WHERE id=?`, sessionID)
	if err := store.CreateSession(ctx, sessionID, authorID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	v, err := views.New()
	if err != nil {
		t.Fatal(err)
	}
	handler := routes.New(controllers.NewApp(v, store, cfg))
	do := func(method, path string, form url.Values) *httptest.ResponseRecorder {
		var body *strings.Reader
		if form != nil {
			form.Set("csrf", "token-uji")
			body = strings.NewReader(form.Encode())
		} else {
			body = strings.NewReader("")
		}
		req := httptest.NewRequest(method, path, body)
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		req.AddCookie(&http.Cookie{Name: "jugoblog_session", Value: sessionID})
		req.AddCookie(&http.Cookie{Name: "jugoblog_csrf", Value: "token-uji"})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	// Dashboard + daftar artikel author 200, hanya milik sendiri.
	if rec := do("GET", "/admin/", nil); rec.Code != 200 {
		t.Errorf("dashboard author %d, mau 200", rec.Code)
	}
	rec := do("GET", "/admin/posts", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Milik Author") ||
		strings.Contains(rec.Body.String(), "Milik Admin") {
		t.Errorf("daftar artikel author bocor/salah: %d", rec.Code)
	}
	// Menu admin-only 403.
	for _, path := range []string{"/admin/system", "/admin/monitoring",
		"/admin/audit", "/admin/redirects", "/admin/taxonomy"} {
		if rec := do("GET", path, nil); rec.Code != http.StatusForbidden {
			t.Errorf("GET %s author %d, mau 403", path, rec.Code)
		}
	}
	// Edit/hapus artikel orang lain 403 (IDOR).
	other := strconv.FormatInt(otherID, 10)
	if rec := do("GET", "/admin/posts/"+other+"/edit", nil); rec.Code != 403 {
		t.Errorf("edit artikel orang lain %d, mau 403", rec.Code)
	}
	if rec := do("POST", "/admin/posts/"+other+"/delete", url.Values{}); rec.Code != 403 {
		t.Errorf("hapus artikel orang lain %d, mau 403", rec.Code)
	}
	// Media orang lain tidak bisa diubah/dihapus.
	om := strconv.FormatInt(otherMedia, 10)
	if rec := do("POST", "/admin/media/"+om+"/delete", url.Values{}); rec.Code != 403 {
		t.Errorf("hapus media orang lain %d, mau 403", rec.Code)
	}
	// Author simpan artikel sendiri dengan status published +
	// author_id orang lain: dipaksa draft + milik sendiri.
	own := strconv.FormatInt(ownID, 10)
	rec = do("POST", "/admin/posts/"+own+"/edit", url.Values{
		"title": {"Milik Author"}, "slug": {"rbac-own"},
		"content": {"<p>x</p>"}, "type": {"page"},
		"status": {"published"}, "language": {"id"},
		"author_id": {strconv.FormatInt(adminID, 10)},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("simpan artikel sendiri %d body=%s", rec.Code, rec.Body.String())
	}
	saved, err := store.GetPostAdmin(ctx, ownID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Status != "draft" || saved.AuthorID != authorID || saved.Type != "post" {
		t.Errorf("author lolos batas: status=%s author=%d type=%s",
			saved.Status, saved.AuthorID, saved.Type)
	}
}
