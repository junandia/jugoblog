package controllers_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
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

// Integrasi HTTP audit konten (kartu #57): halaman admin/editor,
// author 403, deteksi artikel bermasalah vs sehat, focus keyword
// kembar per bahasa, artikel basi >6 bulan + penanda updated_at,
// filter bahasa/kategori/author, ekspor CSV/JSON mengikuti
// filter, dan sisip tautan relevan 1 klik (masuk benar, revisi
// ada, klik ulang tidak duplikat, author/CSRF ditolak). Gate
// JUGOBLOG_TEST_CONTENT_AUDIT=1 + DB_NAME
// mengandung "test" (database bersih). Seed slug berawalan ca57-.
func TestContentAuditHTTPIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_CONTENT_AUDIT") != "1" {
		t.Skip("JUGOBLOG_TEST_CONTENT_AUDIT != 1")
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
	exec(`DELETE FROM posts WHERE slug LIKE 'ca57-%'`)
	exec(`DELETE FROM media WHERE file_name LIKE 'ca57-%'`)
	exec(`DELETE FROM categories WHERE slug LIKE 'ca57-%'`)
	mkUser := func(username, role string) int64 {
		exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role)
			VALUES (?,?, 'x', ?, ?, ?)
			ON DUPLICATE KEY UPDATE role=VALUES(role), display_name=VALUES(display_name)`,
			username, username+"@test.local", "CA57 "+username, "ca57-"+username, role)
		var id int64
		if err := db.QueryRowContext(ctx,
			`SELECT id FROM users WHERE username=?`, username).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	adminID := mkUser("ca57admin", "admin")
	editorID := mkUser("ca57editor", "editor")
	authorID := mkUser("ca57author", "author")
	catID := exec(`INSERT INTO categories (name,slug) VALUES ('CA57 Tutorial','ca57-tutorial')`)
	catLainID := exec(`INSERT INTO categories (name,slug) VALUES ('CA57 Kuliner','ca57-kuliner')`)
	mediaID := exec(`INSERT INTO media (file_name,file_path,mime_type,alt_text,uploaded_by)
		VALUES ('ca57-thumb.jpg','/uploads/ca57-thumb.jpg','image/jpeg','Ilustrasi CA57',?)`, adminID)

	healthy := func(seed string, links ...string) string {
		var b strings.Builder
		for i := 0; i < 160; i++ {
			fmt.Fprintf(&b, "<p>%s kalimat nomor %d membahas langkah praktis berbeda.</p>", seed, i)
		}
		b.WriteString("<h2>FAQ</h2><h3>Apakah aman?</h3><p>Aman bila mengikuti langkah.</p>")
		for _, l := range links {
			fmt.Fprintf(&b, `<p>Baca juga <a href="%s">terkait</a>.</p>`, l)
		}
		return b.String()
	}
	postAs := func(author, cat int64, slug, title, lang, content, metaDesc string, featured int64) int64 {
		var feat any
		if featured > 0 {
			feat = featured
		}
		return exec(`INSERT INTO posts
			(author_id,category_id,type,language,title,slug,excerpt,content,status,published_at,featured_image_id,meta_title,meta_description)
			VALUES (?,?, 'post', ?, ?, ?, '', ?, 'published', '2026-12-10 10:00:00', ?, ?, ?)`,
			author, cat, lang, title, slug, content, feat, title+" | CA57", metaDesc)
	}
	post := func(slug, title, lang, content, metaDesc string, featured int64) int64 {
		return postAs(adminID, catID, slug, title, lang, content, metaDesc, featured)
	}
	// Dua artikel ID sehat saling menaut (+ ke artikel bermasalah
	// agar yang bermasalah tidak yatim; yatim diwakili artikel EN).
	sehatSatuID := post("ca57-sehat-satu", "CA57 Sehat Satu Panduan Lengkap", "id",
		healthy("sehatsatu", "/ca57-sehat-dua/", "/ca57-bermasalah/"), "Meta sehat satu", mediaID)
	sehatDuaID := post("ca57-sehat-dua", "CA57 Sehat Dua Topik Berbeda", "id",
		healthy("sehatdua", "/ca57-sehat-satu/", "/ca57-bermasalah/"), "Meta sehat dua", mediaID)
	// Artikel bermasalah: tipis, tanpa featured/meta/FAQ/link, alt kosong.
	bermasalahID := post("ca57-bermasalah", "CA57 Bermasalah", "id",
		`<p>Isi pendek saja.</p><img src="/uploads/x.jpg">`, "", 0)
	// Artikel EN sehat tetapi hanya ditaut dari ID (lintas bahasa
	// tidak dihitung) dan hanya menaut ke ID: yatim + tanpa link.
	englishID := post("ca57-english", "CA57 English Article", "en",
		healthy("english", "/ca57-sehat-satu/", "/ca57-sehat-dua/"), "Meta english", mediaID)
	// EN kedua sekategori: kandidat sumber tautan masuk untuk EN
	// yatim di atas (sama-sama yatim, belum saling menaut).
	englishDuaID := post("ca57-english-two", "CA57 English Second Tutorial", "en",
		healthy("englishdua", "/ca57-sehat-satu/", "/ca57-sehat-dua/"), "Meta english dua", mediaID)
	// Artikel kategori + author lain: bahan filter kategori/author.
	postAs(editorID, catLainID, "ca57-kuliner", "CA57 Resep Kuliner", "id",
		healthy("kuliner", "/ca57-sehat-satu/", "/ca57-sehat-dua/"), "Meta kuliner", mediaID)
	// Focus keyword kembar antarartikel ID; EN memakai keyword yang
	// sama tetapi bahasa lain, jadi tidak boleh ikut terflag.
	exec(`UPDATE posts SET focus_keyword='cara sehat ca57' WHERE slug IN ('ca57-sehat-satu','ca57-sehat-dua','ca57-english')`)
	// Artikel bermasalah basi: updated_at >6 bulan sebelum audit.
	exec(`UPDATE posts SET updated_at='2025-01-15 10:00:00' WHERE slug='ca57-bermasalah'`)
	// Draft tidak boleh ikut diaudit.
	exec(`INSERT INTO posts (author_id,category_id,type,language,title,slug,excerpt,content,status,published_at)
		VALUES (?,?,'post','id','CA57 Draft Rahasia','ca57-draft','','<p>draft</p>','draft','2026-12-10 10:00:00')`,
		adminID, catID)

	store := models.NewStore(db)
	sessions := map[string]string{}
	for name, uid := range map[string]int64{"admin": adminID, "editor": editorID, "author": authorID} {
		sid := strings.Repeat(map[string]string{"admin": "a", "editor": "e", "author": "u"}[name], 64)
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
	handler := routes.New(controllers.NewApp(v, store, cfg))
	get := func(path, role string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if role != "" {
			req.AddCookie(&http.Cookie{Name: "jugoblog_session", Value: sessions[role]})
		}
		req.AddCookie(&http.Cookie{Name: "jugoblog_csrf", Value: "token-uji"})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	postForm := func(path, role string, form url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if role != "" {
			req.AddCookie(&http.Cookie{Name: "jugoblog_session", Value: sessions[role]})
		}
		req.AddCookie(&http.Cookie{Name: "jugoblog_csrf", Value: "token-uji"})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// Tanpa login redirect; author 403; editor+admin 200.
	if rec := get("/admin/content-audit", ""); rec.Code != http.StatusSeeOther {
		t.Errorf("tanpa login status=%d mau 303", rec.Code)
	}
	if rec := get("/admin/content-audit", "author"); rec.Code != http.StatusForbidden {
		t.Errorf("author status=%d mau 403", rec.Code)
	}
	if rec := get("/admin/content-audit/export?format=csv", "author"); rec.Code != http.StatusForbidden {
		t.Errorf("author ekspor status=%d mau 403", rec.Code)
	}
	rec := get("/admin/content-audit?q=CA57", "editor")
	if rec.Code != http.StatusOK {
		t.Fatalf("editor status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{
		"Audit Konten", "CA57 Bermasalah", "Kata terlalu sedikit",
		"Tanpa featured image", "Tanpa meta description", "Tanpa FAQ",
		"Tanpa internal link", "Alt gambar kosong",
		"Artikel yatim", "/admin/posts/", "Ekspor CSV", "Ekspor JSON",
		"Focus keyword kembar", "Artikel basi (&gt;6 bulan)",
		"Terakhir diperbarui: 15 Jan 2025",
		"Saran tautan relevan", "/admin/content-audit/insert-link",
		`name="category"`, `name="author"`, "CA57 Kuliner",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("halaman audit tidak memuat %q", want)
		}
	}
	if strings.Contains(body, "CA57 Draft Rahasia") {
		t.Errorf("draft ikut diaudit")
	}
	// Menu Audit Konten tampil untuk editor.
	if !strings.Contains(body, `href="/admin/content-audit"`) {
		t.Errorf("menu Audit Konten tidak tampil")
	}
	// Filter bahasa EN: hanya artikel Inggris seed yang tampil.
	rec = get("/admin/content-audit?lang=en&q=CA57", "admin")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "CA57 English Article") ||
		strings.Contains(rec.Body.String(), "CA57 Bermasalah") {
		t.Errorf("filter lang=en salah: status=%d", rec.Code)
	}
	// Filter jenis masalah orphan.
	rec = get("/admin/content-audit?issue=orphan&q=CA57", "admin")
	if !strings.Contains(rec.Body.String(), "<strong>CA57 English Article</strong>") ||
		strings.Contains(rec.Body.String(), "<strong>CA57 Sehat Satu Panduan Lengkap</strong>") {
		t.Errorf("filter orphan salah")
	}

	// Filter kategori: hanya artikel kuliner seed yang tampil.
	rec = get("/admin/content-audit?category=ca57-kuliner&q=CA57", "admin")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<strong>CA57 Resep Kuliner</strong>") ||
		strings.Contains(rec.Body.String(), "<strong>CA57 Bermasalah</strong>") {
		t.Errorf("filter kategori salah: status=%d", rec.Code)
	}
	// Filter author (slug user editor seed): sama, hanya kuliner.
	rec = get("/admin/content-audit?author=ca57-ca57editor&q=CA57", "admin")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<strong>CA57 Resep Kuliner</strong>") ||
		strings.Contains(rec.Body.String(), "<strong>CA57 Sehat Satu Panduan Lengkap</strong>") {
		t.Errorf("filter author salah: status=%d", rec.Code)
	}
	// Kombinasi kategori+author yang tidak cocok: daftar kosong jujur.
	rec = get("/admin/content-audit?category=ca57-tutorial&author=ca57-ca57editor&q=CA57", "admin")
	if !strings.Contains(rec.Body.String(), "Tidak ada artikel yang cocok") {
		t.Errorf("filter kombinasi harus kosong")
	}
	// Ekspor mengikuti filter kategori.
	rec = get("/admin/content-audit/export?format=csv&category=ca57-kuliner&q=CA57", "admin")
	if !strings.Contains(rec.Body.String(), "ca57-kuliner") ||
		strings.Contains(rec.Body.String(), "ca57-bermasalah") {
		t.Errorf("ekspor CSV tidak mengikuti filter kategori")
	}

	// Ekspor JSON: skor sehat 100, bermasalah rendah + jenis tepat.
	rec = get("/admin/content-audit/export?format=json&q=CA57", "admin")
	if rec.Code != http.StatusOK ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), ".json") {
		t.Fatalf("ekspor JSON status=%d disp=%q", rec.Code, rec.Header().Get("Content-Disposition"))
	}
	var payload struct {
		Summary struct {
			TotalArticles int `json:"total_articles"`
			ByIssue       []struct {
				Type  string `json:"type"`
				Count int    `json:"count"`
			} `json:"by_issue"`
		} `json:"summary"`
		Articles []struct {
			Article struct {
				Slug string `json:"slug"`
			} `json:"article"`
			Score  int `json:"score"`
			Issues []struct {
				Type string `json:"type"`
			} `json:"issues"`
		} `json:"articles"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("JSON ekspor tidak valid: %v", err)
	}
	bySlug := map[string]int{}
	issueTypes := map[string]map[string]bool{}
	for _, a := range payload.Articles {
		bySlug[a.Article.Slug] = a.Score
		issueTypes[a.Article.Slug] = map[string]bool{}
		for _, is := range a.Issues {
			issueTypes[a.Article.Slug][is.Type] = true
		}
	}
	// Sehat kecuali focus keyword kembar (penalti 8): skor 92.
	if bySlug["ca57-sehat-satu"] != 92 || bySlug["ca57-sehat-dua"] != 92 {
		t.Errorf("skor sehat=%v mau 92/92 (focus keyword kembar)", bySlug)
	}
	for _, slug := range []string{"ca57-sehat-satu", "ca57-sehat-dua"} {
		if !issueTypes[slug]["duplicate_focus_keyword"] {
			t.Errorf("%s harus kena duplicate_focus_keyword: %v", slug, issueTypes[slug])
		}
	}
	if issueTypes["ca57-english"]["duplicate_focus_keyword"] {
		t.Errorf("EN tidak boleh kena focus keyword kembar lintas bahasa")
	}
	if !issueTypes["ca57-bermasalah"]["stale_content"] {
		t.Errorf("bermasalah harus basi: %v", issueTypes["ca57-bermasalah"])
	}
	if bySlug["ca57-bermasalah"] >= 50 {
		t.Errorf("skor bermasalah=%d mau <50", bySlug["ca57-bermasalah"])
	}
	for _, want := range []string{"thin_content", "missing_featured_image",
		"missing_meta_description", "missing_faq", "no_internal_links", "missing_image_alt"} {
		if !issueTypes["ca57-bermasalah"][want] {
			t.Errorf("bermasalah tidak punya %s (%v)", want, issueTypes["ca57-bermasalah"])
		}
	}
	if !issueTypes["ca57-english"]["orphan"] {
		t.Errorf("EN harus yatim: %v", issueTypes["ca57-english"])
	}
	if _, ok := bySlug["ca57-draft"]; ok {
		t.Errorf("draft ikut ekspor")
	}
	// Ekspor CSV: header + baris bermasalah.
	rec = get("/admin/content-audit/export?format=csv&q=CA57", "admin")
	csvBody := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(csvBody, "id,judul,slug,bahasa") ||
		!strings.Contains(csvBody, "ca57-bermasalah") ||
		!strings.Contains(csvBody, "thin_content") ||
		!strings.Contains(csvBody, "focus_keyword,terakhir_diperbarui") ||
		!strings.Contains(csvBody, "cara sehat ca57") ||
		!strings.Contains(csvBody, "2025-01-15") ||
		!strings.Contains(csvBody, "duplicate_focus_keyword") ||
		!strings.Contains(csvBody, "stale_content") {
		t.Errorf("CSV salah: status=%d body=%.300s", rec.Code, csvBody)
	}

	// --- Sisip tautan 1 klik ---
	contentOf := func(id int64) string {
		var c string
		if err := db.QueryRowContext(ctx,
			`SELECT content FROM posts WHERE id=?`, id).Scan(&c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	revisionCount := func(id int64) int {
		var n int
		if err := db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM post_revisions WHERE post_id=?`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	insertForm := func(source, target int64, csrf string) url.Values {
		return url.Values{
			"csrf": {csrf}, "back": {"q=CA57"},
			"source_id": {fmt.Sprint(source)}, "target_id": {fmt.Sprint(target)},
		}
	}
	// Author ditolak 403, CSRF salah ditolak 403, isi tidak berubah.
	if rec := postForm("/admin/content-audit/insert-link", "author",
		insertForm(bermasalahID, sehatSatuID, "token-uji")); rec.Code != http.StatusForbidden {
		t.Errorf("author sisip status=%d mau 403", rec.Code)
	}
	if rec := postForm("/admin/content-audit/insert-link", "editor",
		insertForm(bermasalahID, sehatSatuID, "token-salah")); rec.Code != http.StatusForbidden {
		t.Errorf("CSRF salah status=%d mau 403", rec.Code)
	}
	if strings.Contains(contentOf(bermasalahID), "Baca juga") {
		t.Fatalf("isi berubah padahal sisip ditolak")
	}
	// Editor menyisipkan tautan keluar dari artikel bermasalah.
	rec = postForm("/admin/content-audit/insert-link", "editor",
		insertForm(bermasalahID, sehatSatuID, "token-uji"))
	loc := rec.Header().Get("Location")
	if rec.Code != http.StatusSeeOther || !strings.Contains(loc, "flash=") ||
		!strings.Contains(loc, "disisipkan") || !strings.Contains(loc, "q=CA57") {
		t.Fatalf("sisip status=%d location=%q", rec.Code, loc)
	}
	got := contentOf(bermasalahID)
	if !strings.Contains(got, `<p class="jb-baca-juga"><strong>Baca juga:</strong> <a href="/ca57-sehat-satu/">CA57 Sehat Satu Panduan Lengkap</a></p>`) ||
		!strings.Contains(got, `<p>Isi pendek saja.</p>`) {
		t.Errorf("tautan sisip tidak masuk / isi lama berubah: %s", got)
	}
	// Revisi keadaan sebelum ubah tersimpan (tanpa Baca juga).
	if n := revisionCount(bermasalahID); n != 1 {
		t.Fatalf("revisi bermasalah=%d mau 1", n)
	}
	var revContent string
	if err := db.QueryRowContext(ctx,
		`SELECT content FROM post_revisions WHERE post_id=? ORDER BY id DESC LIMIT 1`,
		bermasalahID).Scan(&revContent); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(revContent, "Baca juga") || !strings.Contains(revContent, "Isi pendek saja") {
		t.Errorf("revisi bukan keadaan sebelum sisip: %s", revContent)
	}
	// Klik ulang: tidak duplikat, tidak ada revisi baru, pesan jelas.
	rec = postForm("/admin/content-audit/insert-link", "admin",
		insertForm(bermasalahID, sehatSatuID, "token-uji"))
	loc = rec.Header().Get("Location")
	if rec.Code != http.StatusSeeOther || !strings.Contains(loc, "sudah+ada") &&
		!strings.Contains(loc, "sudah%20ada") {
		t.Errorf("klik ulang status=%d location=%q", rec.Code, loc)
	}
	if n := strings.Count(contentOf(bermasalahID), `href="/ca57-sehat-satu/"`); n != 1 {
		t.Errorf("tautan tujuan muncul %d kali, mau 1", n)
	}
	if n := revisionCount(bermasalahID); n != 1 {
		t.Errorf("klik ulang membuat revisi baru: %d", n)
	}
	// Sisip kedua ke tujuan lain masuk paragraf Baca juga yang sama.
	rec = postForm("/admin/content-audit/insert-link", "editor",
		insertForm(bermasalahID, sehatDuaID, "token-uji"))
	got = contentOf(bermasalahID)
	if rec.Code != http.StatusSeeOther || strings.Count(got, "jb-baca-juga") != 1 ||
		!strings.Contains(got, `href="/ca57-sehat-dua/"`) {
		t.Errorf("sisip kedua salah: status=%d isi=%s", rec.Code, got)
	}
	// Artikel yatim EN: sisip tautan masuk dari EN kedua.
	rec = postForm("/admin/content-audit/insert-link", "editor",
		insertForm(englishDuaID, englishID, "token-uji"))
	if rec.Code != http.StatusSeeOther ||
		!strings.Contains(contentOf(englishDuaID), `href="/en/ca57-english/"`) ||
		!strings.Contains(contentOf(englishDuaID), "Related reading:") {
		t.Errorf("sisip tautan masuk EN salah: status=%d", rec.Code)
	}
	if n := revisionCount(englishDuaID); n != 1 {
		t.Errorf("revisi sumber EN=%d mau 1", n)
	}
	// Lintas bahasa ditolak tanpa mengubah isi.
	before := contentOf(bermasalahID)
	rec = postForm("/admin/content-audit/insert-link", "editor",
		insertForm(bermasalahID, englishID, "token-uji"))
	if rec.Code != http.StatusSeeOther ||
		!strings.Contains(rec.Header().Get("Location"), "error=") ||
		contentOf(bermasalahID) != before {
		t.Errorf("sisip lintas bahasa harus ditolak: status=%d loc=%q",
			rec.Code, rec.Header().Get("Location"))
	}
}
