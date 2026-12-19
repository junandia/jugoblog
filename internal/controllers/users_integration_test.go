package controllers_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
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

// Integrasi HTTP Pengguna & Role + matriks izin admin/editor/author.
// Gate JUGOBLOG_TEST_USERS=1 + DB_NAME mengandung "test".
// Seed username/slug berawalan usr54-; dibersihkan di awal.
func TestUsersRolesHTTPIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_USERS") != "1" {
		t.Skip("JUGOBLOG_TEST_USERS != 1")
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
	exec(`DELETE FROM posts WHERE slug LIKE 'usr54-%'`)
	exec(`DELETE FROM users WHERE username LIKE 'usr54%'`)
	exec(`DELETE FROM categories WHERE slug LIKE 'usr54-%'`)
	hash, _ := bcrypt.GenerateFromPassword([]byte("password-uji-123"), bcrypt.MinCost)
	mkUser := func(username, role string) int64 {
		return exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role,is_active)
			VALUES (?,?,?,?,?,?,1)`,
			username, username+"@test.local", string(hash),
			"Uji "+username, username, role)
	}
	adminID := mkUser("usr54admin", "admin")
	editorID := mkUser("usr54editor", "editor")
	authorID := mkUser("usr54author", "author")
	catID := exec(`INSERT INTO categories (name,slug) VALUES ('Uji Role','usr54-kategori')`)
	adminPost := exec(`INSERT INTO posts (author_id,category_id,type,title,slug,content,status)
		VALUES (?,?,'post','Artikel Admin','usr54-artikel-admin','<p>isi</p>','published')`, adminID, catID)
	authorPost := exec(`INSERT INTO posts (author_id,category_id,type,title,slug,content,status)
		VALUES (?,?,'post','Artikel Author','usr54-artikel-author','<p>isi</p>','draft')`, authorID, catID)

	store := models.NewStore(db)
	sessions := map[string]string{}
	for name, id := range map[string]int64{
		"admin": adminID, "editor": editorID, "author": authorID,
	} {
		sid := strings.Repeat(map[string]string{
			"admin": "a", "editor": "e", "author": "b",
		}[name], 64)
		exec(`DELETE FROM sessions WHERE id=?`, sid)
		if err := store.CreateSession(ctx, sid, id, time.Now().Add(time.Hour)); err != nil {
			t.Fatalf("CreateSession %s: %v", name, err)
		}
		sessions[name] = sid
	}
	v, err := views.New()
	if err != nil {
		t.Fatal(err)
	}
	handler := routes.New(controllers.NewApp(v, store, cfg))
	do := func(role, method, path string, form url.Values) *httptest.ResponseRecorder {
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
		if sid, ok := sessions[role]; ok {
			req.AddCookie(&http.Cookie{Name: "jugoblog_session", Value: sid})
		}
		req.AddCookie(&http.Cookie{Name: "jugoblog_csrf", Value: "token-uji"})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	want := func(role, method, path string, form url.Values, code int) *httptest.ResponseRecorder {
		rec := do(role, method, path, form)
		if rec.Code != code {
			t.Errorf("%s %s %s: status=%d mau %d body=%.200s",
				role, method, path, rec.Code, code, rec.Body.String())
		}
		return rec
	}

	// Menu Pengguna & Role: hanya admin.
	rec := want("admin", "GET", "/admin/users", nil, http.StatusOK)
	for _, s := range []string{"Pengguna &amp; Role", "usr54editor", "Editor", "Tambah Pengguna"} {
		if !strings.Contains(rec.Body.String(), s) {
			t.Errorf("daftar pengguna tidak memuat %q", s)
		}
	}
	if strings.Contains(rec.Body.String(), string(hash)) {
		t.Error("hash password bocor ke halaman daftar pengguna")
	}
	want("editor", "GET", "/admin/users", nil, http.StatusForbidden)
	want("author", "GET", "/admin/users", nil, http.StatusForbidden)
	want("author", "POST", "/admin/users", url.Values{
		"username": {"usr54jahat"}, "display_name": {"Jahat"},
		"email": {"jahat@test.local"}, "role": {"admin"},
		"password": {"password-jahat-1"}, "password_confirm": {"password-jahat-1"},
		"is_active": {"1"},
	}, http.StatusForbidden)

	// Matriks menu: editor boleh taxonomy/media, tidak Sistem/user/audit/
	// monitoring/redirect. Author tidak taxonomy.
	want("editor", "GET", "/admin/taxonomy", nil, http.StatusOK)
	want("editor", "GET", "/admin/media", nil, http.StatusOK)
	want("editor", "GET", "/admin/system", nil, http.StatusForbidden)
	want("editor", "GET", "/admin/audit", nil, http.StatusForbidden)
	want("editor", "GET", "/admin/monitoring", nil, http.StatusForbidden)
	want("editor", "GET", "/admin/redirects", nil, http.StatusForbidden)
	want("author", "GET", "/admin/taxonomy", nil, http.StatusForbidden)
	want("author", "GET", "/admin/system", nil, http.StatusForbidden)

	// Artikel: editor semua, author hanya sendiri.
	want("editor", "GET", fmt.Sprintf("/admin/posts/%d/edit", adminPost), nil, http.StatusOK)
	want("author", "GET", fmt.Sprintf("/admin/posts/%d/edit", authorPost), nil, http.StatusOK)
	want("author", "GET", fmt.Sprintf("/admin/posts/%d/edit", adminPost), nil, http.StatusForbidden)
	rec = want("author", "GET", "/admin/posts", nil, http.StatusOK)
	if strings.Contains(rec.Body.String(), "Artikel Admin") {
		t.Error("daftar artikel author memuat artikel admin")
	}
	// Author memaksa publish + author_id admin: tetap draft milik sendiri.
	want("author", "POST", "/admin/posts/new", url.Values{
		"title": {"Paksa Terbit"}, "slug": {"usr54-paksa-terbit"},
		"content": {"<p>isi</p>"}, "type": {"page"}, "status": {"published"},
		"author_id":   {strconv.FormatInt(adminID, 10)},
		"category_id": {strconv.FormatInt(catID, 10)}, "language": {"id"},
	}, http.StatusSeeOther)
	var st string
	var owner int64
	if err := db.QueryRowContext(ctx,
		"SELECT status, author_id FROM posts WHERE slug='usr54-paksa-terbit'").
		Scan(&st, &owner); err != nil {
		t.Fatalf("artikel paksa terbit tidak ada: %v", err)
	}
	if st != "draft" || owner != authorID {
		t.Errorf("author paksa publish: status=%s owner=%d, mau draft/%d", st, owner, authorID)
	}

	// Tambah user oleh admin, lalu nonaktifkan: login ditolak.
	want("admin", "POST", "/admin/users", url.Values{
		"username": {"usr54baru"}, "display_name": {"Baru Uji"},
		"email": {"usr54baru@test.local"}, "role": {"editor"},
		"password": {"password-baru-123"}, "password_confirm": {"password-baru-123"},
		"is_active": {"1"},
	}, http.StatusSeeOther)
	var newID int64
	if err := db.QueryRowContext(ctx,
		"SELECT id FROM users WHERE username='usr54baru'").Scan(&newID); err != nil {
		t.Fatalf("user baru tidak tercipta: %v", err)
	}
	// Reset password + nonaktifkan.
	want("admin", "POST", fmt.Sprintf("/admin/users/%d/password", newID), url.Values{
		"password": {"password-reset-123"}, "password_confirm": {"password-reset-123"},
	}, http.StatusSeeOther)
	want("admin", "POST", fmt.Sprintf("/admin/users/%d/edit", newID), url.Values{
		"display_name": {"Baru Uji"}, "email": {"usr54baru@test.local"},
		"role": {"author"}, // tanpa is_active = nonaktif
	}, http.StatusSeeOther)
	want("", "POST", "/admin/login", url.Values{
		"username": {"usr54baru"}, "password": {"password-reset-123"},
	}, http.StatusUnauthorized)

	// Pengaman: hapus diri sendiri dan admin terakhir ditolak.
	// (Di DB test ini mungkin ada admin seed lain; pengaman diri
	// sendiri selalu berlaku.)
	want("admin", "POST", fmt.Sprintf("/admin/users/%d/delete", adminID),
		url.Values{"reassign_to": {strconv.FormatInt(editorID, 10)}},
		http.StatusUnprocessableEntity)

	// Hapus author: artikel dialihkan ke editor.
	want("admin", "POST", fmt.Sprintf("/admin/users/%d/delete", authorID),
		url.Values{"reassign_to": {strconv.FormatInt(editorID, 10)}},
		http.StatusSeeOther)
	if err := db.QueryRowContext(ctx,
		"SELECT author_id FROM posts WHERE id=?", authorPost).Scan(&owner); err != nil {
		t.Fatalf("artikel author hilang setelah hapus user: %v", err)
	}
	if owner != editorID {
		t.Errorf("pengalihan artikel: owner=%d mau editor %d", owner, editorID)
	}
	var gone int
	_ = db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM users WHERE id=?", authorID).Scan(&gone)
	if gone != 0 {
		t.Error("user author masih ada setelah dihapus")
	}
	// Audit mencatat aksi user.
	var audits int
	_ = db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM audit_logs WHERE action IN
		 ('user.create','user.update','user.password_reset','user.delete')`).Scan(&audits)
	if audits < 4 {
		t.Errorf("audit aksi user=%d, mau >=4", audits)
	}
}
