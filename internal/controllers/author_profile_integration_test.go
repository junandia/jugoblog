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

// Integrasi kotak author + profil author kaya / E-E-A-T (kartu
// #64): admin mengisi profil di Pengguna & Role, kotak author di
// bawah artikel ID/EN (avatar, bio, keahlian, sosial, artikel
// lain), halaman author kaya + ProfilePage/Person sameAs hanya
// tautan https terisi, fallback inisial tanpa bio, email tidak
// bocor publik, author edit profil sendiri tanpa bisa naik role,
// avatar media orang lain ditolak, cache halaman terinvalidasi
// saat profil berubah, sitemap author per bahasa.
// Gate JUGOBLOG_TEST_AUTHOR=1 + DB_NAME mengandung "test".
// Seed slug ap64-.
func TestAuthorProfileHTTPIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_AUTHOR") != "1" {
		t.Skip("JUGOBLOG_TEST_AUTHOR != 1")
	}
	cfg := config.Load()
	if !strings.Contains(cfg.DBName, "test") {
		t.Fatalf("DB_NAME %q tidak mengandung 'test', menolak jalan", cfg.DBName)
	}
	cfg.SiteURL = "https://blog.test"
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
	exec(`DELETE FROM posts WHERE slug LIKE 'ap64-%'`)
	exec(`DELETE FROM users WHERE username LIKE 'ap64%'`)
	exec(`DELETE FROM media WHERE file_name LIKE 'ap64-%'`)

	mkUser := func(username, role, display string) int64 {
		exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role,is_active)
			VALUES (?,?, 'x', ?, ?, ?, 1)`,
			username, username+"@test.local", display, "ap64-"+username, role)
		var id int64
		if err := db.QueryRowContext(ctx,
			`SELECT id FROM users WHERE username=?`, username).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	adminID := mkUser("ap64admin", "admin", "AP64 Admin")
	authorID := mkUser("ap64author", "author", "AP64 Penulis")
	emptyID := mkUser("ap64empty", "author", "AP64 Kosong")

	avatarID := exec(`INSERT INTO media (file_name,file_path,thumb_path,mime_type,file_size,alt_text,uploaded_by)
		VALUES ('ap64-avatar.jpg','/uploads/ap64-avatar.jpg','/uploads/ap64-avatar.jpg','image/jpeg',10,'Foto AP64 Penulis',?)`, authorID)
	otherMediaID := exec(`INSERT INTO media (file_name,file_path,thumb_path,mime_type,file_size,alt_text,uploaded_by)
		VALUES ('ap64-milik-admin.jpg','/uploads/ap64-milik-admin.jpg','/uploads/ap64-milik-admin.jpg','image/jpeg',10,'Milik admin',?)`, adminID)

	mkPost := func(author int64, slug, title, lang, status string) {
		exec(`INSERT INTO posts (author_id,type,language,title,slug,excerpt,content,status,published_at)
			VALUES (?,'post',?,?,?,?,?,?, '2026-12-10 10:00:00')`,
			author, lang, title, slug, "Ringkasan "+title, "<p>Isi "+title+".</p>", status)
	}
	mkPost(authorID, "ap64-artikel-utama", "AP64 Artikel Utama", "id", "published")
	mkPost(authorID, "ap64-artikel-lain", "AP64 Artikel Lain", "id", "published")
	mkPost(authorID, "ap64-main-article", "AP64 Main Article", "en", "published")
	mkPost(authorID, "ap64-draft-rahasia", "AP64 Draft Rahasia", "id", "draft")
	mkPost(emptyID, "ap64-artikel-kosong", "AP64 Artikel Kosong", "id", "published")

	store := models.NewStore(db)
	sessions := map[string]string{}
	for name, uid := range map[string]int64{"admin": adminID, "author": authorID} {
		sid := strings.Repeat(map[string]string{"admin": "4", "author": "5"}[name], 64)
		exec(`DELETE FROM sessions WHERE user_id=?`, uid)
		if err := store.CreateSession(ctx, sid, uid, time.Now().Add(time.Hour)); err != nil {
			t.Fatalf("CreateSession %s: %v", name, err)
		}
		sessions[name] = sid
	}
	v, err := views.New()
	if err != nil {
		t.Fatal(err)
	}
	handler := routes.New(controllers.NewApp(v, store, cfg))
	get := func(path, role string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = "blog.test"
		if role != "" {
			req.AddCookie(&http.Cookie{Name: "jugoblog_session", Value: sessions[role]})
		}
		req.AddCookie(&http.Cookie{Name: "jugoblog_csrf", Value: "token-uji"})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	postForm := func(path, role string, form url.Values) *httptest.ResponseRecorder {
		form.Set("csrf", "token-uji")
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		req.Host = "blog.test"
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if role != "" {
			req.AddCookie(&http.Cookie{Name: "jugoblog_session", Value: sessions[role]})
		}
		req.AddCookie(&http.Cookie{Name: "jugoblog_csrf", Value: "token-uji"})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	mustContain := func(body string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(body, want) {
				t.Errorf("body tidak memuat %q", want)
			}
		}
	}
	mustNotContain := func(body string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if strings.Contains(body, want) {
				t.Errorf("body memuat %q, seharusnya tidak", want)
			}
		}
	}

	profileForm := func() url.Values {
		return url.Values{
			"display_name": {"AP64 Penulis"}, "email": {"ap64author@test.local"},
			"role": {"author"}, "is_active": {"1"},
			"bio":             {"Penulis tutorial AP64 sejak lama."},
			"bio_en":          {"AP64 tutorial writer."},
			"expertise":       {"Tutorial Android, Keamanan Akun"},
			"expertise_en":    {"Android Tutorials, Account Security"},
			"website_url":     {"https://ap64.example.com"},
			"github_url":      {"https://github.com/ap64penulis"},
			"avatar_media_id": {strconv.FormatInt(avatarID, 10)},
		}
	}
	editPath := "/admin/users/" + strconv.FormatInt(authorID, 10) + "/edit"

	// Tautan http ditolak admin, profil belum berubah.
	bad := profileForm()
	bad.Set("linkedin_url", "http://linkedin.com/in/ap64")
	if rec := postForm(editPath, "admin", bad); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("admin simpan tautan http = %d, mau 422", rec.Code)
	}
	if u, _ := store.UserByID(ctx, authorID); u.Bio != "" {
		t.Fatalf("profil ikut tersimpan walau validasi gagal: bio=%q", u.Bio)
	}
	// Profil valid tersimpan admin.
	if rec := postForm(editPath, "admin", profileForm()); rec.Code != http.StatusSeeOther {
		t.Fatalf("admin simpan profil = %d: %.300s", rec.Code, rec.Body.String())
	}
	// Form edit admin menampilkan kembali profil kaya.
	rec := get(editPath, "admin")
	mustContain(rec.Body.String(), "Profil Author Publik", "Penulis tutorial AP64",
		"AP64 tutorial writer", "https://github.com/ap64penulis", "ap64-avatar.jpg")

	// --- Kotak author artikel Indonesia ---
	rec = get("/ap64-artikel-utama/", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("artikel utama = %d", rec.Code)
	}
	body := rec.Body.String()
	mustContain(body, "author-box", "Ditulis oleh", "AP64 Penulis",
		"/uploads/ap64-avatar.jpg", "Penulis tutorial AP64 sejak lama.",
		"Keahlian", "Tutorial Android", "Tautan profil",
		`href="https://ap64.example.com"`, `rel="noopener me"`,
		"Artikel lain dari penulis ini", "AP64 Artikel Lain",
		"Lihat semua artikel oleh", "/author/ap64-ap64author/",
		`"sameAs"`, "https://github.com/ap64penulis", `"knowsAbout"`)
	mustNotContain(body, "ap64author@test.local", "AP64 Draft Rahasia",
		"linkedin.com/in/ap64")

	// --- Kotak author artikel Inggris ---
	body = get("/en/ap64-main-article/", "").Body.String()
	mustContain(body, "Written by", "AP64 tutorial writer.",
		"Android Tutorials", "Profile links", "/en/author/ap64-ap64author/")
	mustNotContain(body, "ap64author@test.local")

	// --- Halaman author kaya ID + EN ---
	rec = get("/author/ap64-ap64author/", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("halaman author = %d", rec.Code)
	}
	body = rec.Body.String()
	mustContain(body, "author-profile-head", "AP64 Penulis",
		"Penulis tutorial AP64 sejak lama.", "Tutorial Android",
		"https://ap64.example.com", "AP64 Artikel Utama", "AP64 Artikel Lain",
		`"@type":"ProfilePage"`, `"@type":"Person"`, `"sameAs"`)
	mustNotContain(body, "ap64author@test.local", "AP64 Draft Rahasia")
	body = get("/en/author/ap64-ap64author/", "").Body.String()
	mustContain(body, "AP64 tutorial writer.", "Account Security",
		"AP64 Main Article", `"inLanguage":"en"`)
	mustNotContain(body, "ap64author@test.local")

	// --- Fallback author tanpa profil ---
	body = get("/ap64-artikel-kosong/", "").Body.String()
	mustContain(body, "author-box", "author-box-initial", "AP64 Kosong",
		"/author/ap64-ap64empty/")
	mustNotContain(body, "ap64empty@test.local", `"sameAs"`, "Tautan profil")
	rec = get("/author/ap64-ap64empty/", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("halaman author kosong = %d", rec.Code)
	}
	mustContain(rec.Body.String(), "AP64 Kosong", "AP64 Artikel Kosong")
	mustNotContain(rec.Body.String(), `"sameAs"`, "ap64empty@test.local")

	// --- Profil sendiri author: picker hanya media sendiri ---
	body = get("/admin/profile", "author").Body.String()
	mustContain(body, "Profil Author Publik", "ap64-avatar.jpg",
		"Penulis tutorial AP64")
	mustNotContain(body, "ap64-milik-admin.jpg")
	// Author tidak bisa membuka Pengguna & Role.
	if rec := get("/admin/users", "author"); rec.Code != http.StatusForbidden {
		t.Fatalf("author GET /admin/users = %d, mau 403", rec.Code)
	}
	// Avatar media milik admin ditolak untuk author.
	own := url.Values{
		"display_name": {"AP64 Penulis"}, "bio": {"Bio baru AP64."},
		"avatar_media_id": {strconv.FormatInt(otherMediaID, 10)},
	}
	if rec := postForm("/admin/profile", "author", own); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("author avatar media orang lain = %d, mau 422", rec.Code)
	}
	// Naik role / ganti email / nonaktif lewat form profil: diabaikan.
	own.Set("avatar_media_id", strconv.FormatInt(avatarID, 10))
	own.Set("role", "admin")
	own.Set("email", "jahat@test.local")
	// is_active sengaja tidak dikirim.
	if rec := postForm("/admin/profile", "author", own); rec.Code != http.StatusSeeOther {
		t.Fatalf("author simpan profil sendiri = %d: %.300s", rec.Code, rec.Body.String())
	}
	u, err := store.UserByID(ctx, authorID)
	if err != nil {
		t.Fatal(err)
	}
	if u.Role != "author" || u.Email != "ap64author@test.local" || !u.IsActive {
		t.Fatalf("profil sendiri mengubah role/email/aktif: %+v", u)
	}
	if u.Bio != "Bio baru AP64." {
		t.Fatalf("bio profil sendiri = %q", u.Bio)
	}
	// Profil berubah -> cache halaman publik terinvalidasi: artikel
	// yang tadi ter-cache kini memuat bio baru, bukan bio lama.
	body = get("/ap64-artikel-utama/", "").Body.String()
	mustContain(body, "Bio baru AP64.")
	mustNotContain(body, "Penulis tutorial AP64 sejak lama.")

	// --- Admin tambah user langsung dengan profil kaya ---
	create := url.Values{
		"username": {"ap64baru"}, "display_name": {"AP64 Baru"},
		"email": {"ap64baru@test.local"}, "role": {"author"}, "is_active": {"1"},
		"password": {"password-uji-64"}, "password_confirm": {"password-uji-64"},
		"bio": {"Bio AP64 Baru."}, "website_url": {"https://baru.example.com"},
		"expertise": {"PHP"}, "avatar_media_id": {"0"},
	}
	if rec := postForm("/admin/users", "admin", create); rec.Code != http.StatusSeeOther {
		t.Fatalf("admin tambah user berprofil = %d: %.300s", rec.Code, rec.Body.String())
	}
	baru, err := store.UserByUsername(ctx, "ap64baru")
	if err != nil || baru.Bio != "Bio AP64 Baru." || baru.WebsiteURL != "https://baru.example.com" {
		t.Fatalf("user baru profil = %+v err=%v", baru, err)
	}

	// --- Sitemap author per bahasa (hanya yang punya artikel) ---
	body = get("/sitemap.xml", "").Body.String()
	mustContain(body, "https://blog.test/author/ap64-ap64author/",
		"https://blog.test/en/author/ap64-ap64author/",
		"https://blog.test/author/ap64-ap64empty/")
	mustNotContain(body, "https://blog.test/en/author/ap64-ap64empty/",
		"https://blog.test/author/ap64-ap64baru/")
}
