package controllers_test

import (
	"bytes"
	"context"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/controllers"
	"github.com/junandia/jugoblog/internal/database"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/ogimage"
	"github.com/junandia/jugoblog/internal/routes"
	"github.com/junandia/jugoblog/internal/views"
)

// Integrasi gambar OG otomatis (kartu #66): fallback og:image/
// twitter:image 1280x720 hanya bila OG manual + featured kosong
// (manual selalu menang), endpoint publik hanya artikel terbit
// (draft 404), deterministik + ETag 304 + invalidasi saat judul
// berubah, pratinjau editor wajib login, picker OG manual di
// editor, judul sangat panjang. Gate JUGOBLOG_TEST_OGIMAGE=1 +
// DB_NAME mengandung "test".
func TestOGImageHTTPIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_OGIMAGE") != "1" {
		t.Skip("JUGOBLOG_TEST_OGIMAGE != 1")
	}
	cfg := config.Load()
	if !strings.Contains(cfg.DBName, "test") {
		t.Fatalf("DB_NAME %q tidak mengandung 'test', menolak jalan", cfg.DBName)
	}
	cfg.SiteURL = "https://blog.test"
	cfg.SiteTitle = "Blog Uji"
	cfg.NoIndex = false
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
	exec(`DELETE FROM posts WHERE slug LIKE 'og66-%'`)
	exec(`DELETE FROM media WHERE file_path LIKE '/uploads/og66-%'`)

	mkUser := func(username, role string) int64 {
		exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role)
			VALUES (?,?, 'x', ?, ?, ?)
			ON DUPLICATE KEY UPDATE role=VALUES(role), display_name=VALUES(display_name)`,
			username, username+"@test.local", "OG66 "+username, "og66-"+username, role)
		var id int64
		if err := db.QueryRowContext(ctx,
			`SELECT id FROM users WHERE username=?`, username).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	adminID := mkUser("og66admin", "admin")
	authorID := mkUser("og66author", "author")
	catID := exec(`INSERT INTO categories (name,slug) VALUES ('OG66 Aplikasi','og66-aplikasi')
		ON DUPLICATE KEY UPDATE name=VALUES(name)`)
	if catID == 0 {
		_ = db.QueryRowContext(ctx, `SELECT id FROM categories WHERE slug='og66-aplikasi'`).Scan(&catID)
	}
	featuredID := exec(`INSERT INTO media (file_name,file_path,mime_type,file_size,alt_text,uploaded_by)
		VALUES ('og66-featured.jpg','/uploads/og66-featured.jpg','image/jpeg',1234,'featured uji',?)`, adminID)
	manualID := exec(`INSERT INTO media (file_name,file_path,mime_type,file_size,alt_text,uploaded_by)
		VALUES ('og66-manual.jpg','/uploads/og66-manual.jpg','image/jpeg',1234,'og manual uji',?)`, adminID)

	store := models.NewStore(db)
	sessions := map[string]string{}
	for name, uid := range map[string]int64{"admin": adminID, "author": authorID} {
		sid := strings.Repeat(map[string]string{"admin": "o", "author": "g"}[name], 64)
		exec(`DELETE FROM sessions WHERE id=?`, sid)
		if err := store.CreateSession(ctx, sid, uid, time.Now().Add(time.Hour)); err != nil {
			t.Fatalf("CreateSession %s: %v", name, err)
		}
		sessions[name] = sid
	}
	v, err := views.New()
	if err != nil {
		t.Fatal(err)
	}
	app := controllers.NewApp(v, store, cfg)
	handler := routes.New(app)
	get := func(path, role string, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = "blog.test"
		if role != "" {
			req.AddCookie(&http.Cookie{Name: "jugoblog_session", Value: sessions[role]})
		}
		req.AddCookie(&http.Cookie{Name: "jugoblog_csrf", Value: "token-uji"})
		for k, val := range headers {
			req.Header.Set(k, val)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	save := func(p models.Post) int64 {
		if p.AuthorID == 0 {
			p.AuthorID = adminID
		}
		p.CategoryID, p.Type = catID, "post"
		if p.Language == "" {
			p.Language = "id"
		}
		if p.ContentHTML == "" {
			p.ContentHTML = "<p>isi uji gambar OG</p>"
		}
		id, err := store.SavePost(ctx, p)
		if err != nil {
			t.Fatalf("SavePost %s: %v", p.Slug, err)
		}
		app.InvalidatePageCache()
		return id
	}

	tanpaID := save(models.Post{Title: "OG66 Tanpa Gambar Sama Sekali", Slug: "og66-tanpa-gambar", Status: "published"})
	save(models.Post{Title: "OG66 Punya Featured", Slug: "og66-featured", Status: "published", FeaturedImageID: featuredID})
	save(models.Post{Title: "OG66 Punya OG Manual", Slug: "og66-manual", Status: "published",
		FeaturedImageID: featuredID, OGImageID: manualID})
	draftID := save(models.Post{Title: "OG66 Draft Rahasia", Slug: "og66-draft", Status: "draft", AuthorID: authorID})
	save(models.Post{Title: "OG66 No Image English", Slug: "og66-no-image", Status: "published", Language: "en"})
	save(models.Post{Title: strings.Repeat("Judul Sangat Panjang Sekali untuk Uji Potong Rapi ", 4),
		Slug: "og66-judul-panjang", Status: "published"})

	ogImageRe := regexp.MustCompile(`<meta property="og:image" content="([^"]+)"`)
	pageOG := func(path string) string {
		rec := get(path, "", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", path, rec.Code)
		}
		m := ogImageRe.FindStringSubmatch(rec.Body.String())
		if m == nil {
			t.Fatalf("GET %s tanpa og:image", path)
		}
		return m[1]
	}

	// --- Fallback: tanpa featured/OG manual -> gambar otomatis ---
	page := get("/og66-tanpa-gambar/", "", nil)
	body := page.Body.String()
	ogURL := pageOG("/og66-tanpa-gambar/")
	if !strings.HasPrefix(ogURL, "https://blog.test/og/og66-tanpa-gambar.png?v=") {
		t.Fatalf("og:image fallback = %q", ogURL)
	}
	for _, want := range []string{
		`<meta property="og:image:width" content="1280">`,
		`<meta property="og:image:height" content="720">`,
		`<meta property="og:image:type" content="image/png">`,
		`<meta name="twitter:image" content="` + ogURL + `">`,
		`"image":"` + ogURL + `"`, // JSON-LD BlogPosting ikut fallback
	} {
		if !strings.Contains(body, want) {
			t.Errorf("halaman tanpa gambar tidak memuat %s", want)
		}
	}

	// --- Manual menang: featured, lalu OG manual di atas featured ---
	if got := pageOG("/og66-featured/"); got != "https://blog.test/uploads/og66-featured.jpg" {
		t.Errorf("og:image featured = %q, mau featured manual", got)
	}
	if got := pageOG("/og66-manual/"); got != "https://blog.test/uploads/og66-manual.jpg" {
		t.Errorf("og:image manual = %q, mau OG manual", got)
	}

	// --- Endpoint publik: dimensi/format, deterministik, ETag ---
	versioned := strings.TrimPrefix(ogURL, "https://blog.test")
	rec := get(versioned, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s = %d", versioned, rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("Content-Type gambar OG = %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Fatalf("Cache-Control URL berversi = %q, mau immutable", cc)
	}
	imgCfg, err := png.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
	if err != nil || imgCfg.Width != 1280 || imgCfg.Height != 720 {
		t.Fatalf("gambar OG = %dx%d err=%v, mau 1280x720 PNG", imgCfg.Width, imgCfg.Height, err)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("gambar OG tanpa ETag")
	}
	// Byte identik dengan render langsung + GET ulang (deterministik).
	want, err := ogimage.Render(ogimage.Input{
		Title: "OG66 Tanpa Gambar Sama Sekali", Badge: "OG66 Aplikasi",
		SiteName: "Blog Uji", Lang: "id",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rec.Body.Bytes(), want) {
		t.Fatal("byte endpoint != render deterministik ogimage")
	}
	if rec2 := get("/og/og66-tanpa-gambar.png", "", nil); !bytes.Equal(rec2.Body.Bytes(), want) {
		t.Fatal("GET ulang gambar OG tidak deterministik")
	}
	// If-None-Match cocok -> 304 kosong.
	rec304 := get(versioned, "", map[string]string{"If-None-Match": etag})
	if rec304.Code != http.StatusNotModified || rec304.Body.Len() != 0 {
		t.Fatalf("If-None-Match cocok = %d body %d, mau 304 kosong", rec304.Code, rec304.Body.Len())
	}

	// --- Draft/tidak ada/salah bahasa/salah ekstensi: 404 ---
	for _, path := range []string{
		"/og/og66-draft.png",     // draft tidak bocor
		"/og/og66-tidak-ada.png", // slug tak dikenal
		"/og/og66-no-image.png",  // artikel EN tidak ada di path ID
		"/en/og/og66-tanpa-gambar.png",
		"/og/og66-tanpa-gambar.jpg", // ekstensi bukan png
		"/og/.png",
	} {
		if rec := get(path, "", nil); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, mau 404", path, rec.Code)
		}
	}
	if rec := get("/en/og/og66-no-image.png", "", nil); rec.Code != http.StatusOK {
		t.Errorf("GET gambar OG EN = %d, mau 200", rec.Code)
	}
	// Judul sangat panjang tetap 1280x720.
	recLong := get("/og/og66-judul-panjang.png", "", nil)
	longCfg, err := png.DecodeConfig(bytes.NewReader(recLong.Body.Bytes()))
	if recLong.Code != http.StatusOK || err != nil || longCfg.Width != 1280 || longCfg.Height != 720 {
		t.Fatalf("gambar judul panjang = %d %dx%d err=%v", recLong.Code, longCfg.Width, longCfg.Height, err)
	}

	// --- Invalidasi: judul berubah -> URL versi + ETag berubah ---
	post, err := store.GetPostAdmin(ctx, tanpaID)
	if err != nil {
		t.Fatal(err)
	}
	post.Title = "OG66 Judul Sudah Berubah"
	save(post)
	newOG := pageOG("/og66-tanpa-gambar/")
	if newOG == ogURL {
		t.Fatal("judul berubah tetapi URL og:image sama (cache tidak terinvalidasi)")
	}
	recNew := get(strings.TrimPrefix(newOG, "https://blog.test"), "",
		map[string]string{"If-None-Match": etag})
	if recNew.Code != http.StatusOK || bytes.Equal(recNew.Body.Bytes(), want) {
		t.Fatalf("ETag lama sesudah judul berubah = %d, mau 200 gambar baru", recNew.Code)
	}

	// --- Pratinjau editor: anon ditolak, author/admin boleh ---
	previewPath := "/admin/og-preview.png?title=Draft+Rahasia+Belum+Terbit&category=OG66+Aplikasi&lang=id"
	if rec := get(previewPath, "", nil); rec.Code == http.StatusOK ||
		strings.HasPrefix(rec.Header().Get("Content-Type"), "image/png") {
		t.Fatalf("pratinjau anon = %d %q, mau ditolak login", rec.Code, rec.Header().Get("Content-Type"))
	}
	for _, role := range []string{"author", "admin"} {
		rec := get(previewPath, role, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("pratinjau %s = %d", role, rec.Code)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "private, no-store" {
			t.Fatalf("Cache-Control pratinjau %s = %q", role, cc)
		}
		pcfg, err := png.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
		if err != nil || pcfg.Width != 1280 || pcfg.Height != 720 {
			t.Fatalf("PNG pratinjau %s = %dx%d err=%v", role, pcfg.Width, pcfg.Height, err)
		}
	}

	// --- Editor draft memuat kartu pratinjau + picker OG manual ---
	editPath := "/admin/posts/" + strconv.FormatInt(draftID, 10) + "/edit"
	recEdit := get(editPath, "admin", nil)
	if recEdit.Code != http.StatusOK {
		t.Fatalf("GET editor draft = %d", recEdit.Code)
	}
	for _, want := range []string{"Gambar OG Otomatis", `id="og-preview"`, `name="og_media_id"`, "Fallback otomatis aktif"} {
		if !strings.Contains(recEdit.Body.String(), want) {
			t.Errorf("editor draft tidak memuat %q", want)
		}
	}

	// --- Picker OG manual: pasang lalu lepas lewat form editor ---
	postForm := func(form url.Values) *httptest.ResponseRecorder {
		form.Set("csrf", "token-uji")
		req := httptest.NewRequest(http.MethodPost, editPath, strings.NewReader(form.Encode()))
		req.Host = "blog.test"
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: "jugoblog_session", Value: sessions["admin"]})
		req.AddCookie(&http.Cookie{Name: "jugoblog_csrf", Value: "token-uji"})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	baseForm := url.Values{
		"title": {"OG66 Draft Rahasia"}, "slug": {"og66-draft"},
		"status": {"draft"}, "type": {"post"}, "language": {"id"},
		"author_id":      {strconv.FormatInt(authorID, 10)},
		"category_id":    {strconv.FormatInt(catID, 10)},
		"translation_of": {"-1"}, "series_id": {"0"},
	}
	form := url.Values{}
	for k, v := range baseForm {
		form[k] = v
	}
	form.Set("og_media_id", strconv.FormatInt(manualID, 10))
	if rec := postForm(form); rec.Code != http.StatusSeeOther {
		t.Fatalf("simpan OG manual = %d body=%s", rec.Code, rec.Body.String())
	}
	saved, err := store.GetPostAdmin(ctx, draftID)
	if err != nil || saved.OGImageID != manualID {
		t.Fatalf("OGImageID tersimpan = %d err=%v, mau %d", saved.OGImageID, err, manualID)
	}
	form.Set("og_media_id", "0")
	if rec := postForm(form); rec.Code != http.StatusSeeOther {
		t.Fatalf("lepas OG manual = %d", rec.Code)
	}
	saved, err = store.GetPostAdmin(ctx, draftID)
	if err != nil || saved.OGImageID != 0 {
		t.Fatalf("OGImageID sesudah dilepas = %d err=%v, mau 0", saved.OGImageID, err)
	}
}
