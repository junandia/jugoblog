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

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/controllers"
	"github.com/junandia/jugoblog/internal/database"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/routes"
	"github.com/junandia/jugoblog/internal/views"
)

// Integrasi wawasan pencarian pembaca (kartu #67): pencatatan
// /cari/ + /en/cari/ teragregasi + jumlah hasil, hasil kosong,
// kata kunci sensitif/bot/login tidak dicatat, dedupe refresh,
// RBAC admin/editor/author, draft dari kata kunci anti duplikat,
// toggle mati = tidak mencatat, retensi purge, hapus baris.
// Gate JUGOBLOG_TEST_SEARCH_INSIGHTS=1 + DB_NAME mengandung
// "test" (database bersih). Seed si67-.
func TestSearchInsightsHTTPIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_SEARCH_INSIGHTS") != "1" {
		t.Skip("JUGOBLOG_TEST_SEARCH_INSIGHTS != 1")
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
	exec(`DELETE FROM search_queries WHERE keyword LIKE '%si67%' OR keyword LIKE '%xyz%'`)
	exec(`DELETE FROM posts WHERE slug LIKE 'si67-%' OR slug LIKE '%si67%' OR slug LIKE '%xyz%'`)
	exec(`DELETE FROM settings WHERE setting_key IN
		('search_insights_enabled','search_insights_retention_days')`)

	mkUser := func(username, role string) int64 {
		exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role)
			VALUES (?,?, 'x', ?, ?, ?)
			ON DUPLICATE KEY UPDATE role=VALUES(role), display_name=VALUES(display_name)`,
			username, username+"@test.local", "SI67 "+username, "si67-"+username, role)
		var id int64
		if err := db.QueryRowContext(ctx,
			`SELECT id FROM users WHERE username=?`, username).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	adminID := mkUser("si67admin", "admin")
	editorID := mkUser("si67editor", "editor")
	authorID := mkUser("si67author", "author")
	_ = adminID
	_ = authorID

	// Artikel terbit ID + EN supaya pencarian menemukan hasil.
	exec(`INSERT INTO posts (author_id,type,language,title,slug,excerpt,content,status,published_at)
		VALUES (?,'post','id','SI67 Panduan WordPress','si67-panduan-wordpress','',
		'<p>Panduan si67wordpress lengkap untuk pemula.</p>','published','2026-12-10 10:00:00')`, adminID)
	exec(`INSERT INTO posts (author_id,type,language,title,slug,excerpt,content,status,published_at)
		VALUES (?,'post','en','SI67 WordPress Guide','si67-wordpress-guide','',
		'<p>Complete si67wordpress guide for beginners.</p>','published','2026-12-10 10:00:00')`, adminID)

	store := models.NewStore(db)
	sessions := map[string]string{}
	for name, uid := range map[string]int64{"admin": adminID, "editor": editorID, "author": authorID} {
		sid := strings.Repeat(map[string]string{"admin": "c", "editor": "g", "author": "w"}[name], 64)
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
	ipSeq := 0
	get := func(path, role, ua string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = "blog.test"
		ipSeq++
		req.RemoteAddr = fmt.Sprintf("198.51.100.%d:1234", ipSeq)
		if ua != "" {
			req.Header.Set("User-Agent", ua)
		}
		if role != "" {
			req.AddCookie(&http.Cookie{Name: "jugoblog_session", Value: sessions[role]})
		}
		req.AddCookie(&http.Cookie{Name: "jugoblog_csrf", Value: "token-uji"})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	// getSameIP: IP tetap untuk uji dedupe refresh.
	getSameIP := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = "blog.test"
		req.RemoteAddr = "203.0.113.99:1234"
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
	row := func(keyword, lang string) (searches, zero int64, last int, found bool) {
		err := db.QueryRowContext(ctx,
			`SELECT searches, zero_searches, last_results FROM search_queries
			 WHERE keyword=? AND language=?`, keyword, lang).Scan(&searches, &zero, &last)
		return searches, zero, last, err == nil
	}

	// --- Pencatatan ID: agregasi 2 pencarian (IP beda) + hasil ---
	for i := 0; i < 2; i++ {
		if rec := get("/cari/?q=si67wordpress", "", "Mozilla/5.0"); rec.Code != http.StatusOK {
			t.Fatalf("cari ID status=%d", rec.Code)
		}
	}
	if s, z, last, ok := row("si67wordpress", "id"); !ok || s != 2 || z != 0 || last < 1 {
		t.Errorf("agregat ID searches=%d zero=%d last=%d ok=%v, mau 2/0/>=1", s, z, last, ok)
	}
	// Normalisasi: huruf besar + spasi berlebih menyatu.
	_ = get("/cari/?q="+url.QueryEscape("  SI67Wordpress  "), "", "Mozilla/5.0")
	if s, _, _, _ := row("si67wordpress", "id"); s != 3 {
		t.Errorf("normalisasi tidak menyatu, searches=%d mau 3", s)
	}
	// Dedupe refresh: IP sama + kata kunci sama dalam semenit = 1.
	_ = getSameIP("/cari/?q=si67dedupe")
	_ = getSameIP("/cari/?q=si67dedupe")
	if s, _, _, ok := row("si67dedupe", "id"); !ok || s != 1 {
		t.Errorf("dedupe refresh searches=%d ok=%v mau 1", s, ok)
	}
	// Paginasi bukan pencarian baru.
	_ = get("/cari/?q=si67wordpress&page=2", "", "Mozilla/5.0")
	if s, _, _, _ := row("si67wordpress", "id"); s != 3 {
		t.Errorf("paginasi ikut tercatat, searches=%d mau 3", s)
	}

	// --- EN + hasil kosong ---
	_ = get("/en/cari/?q=si67wordpress", "", "Mozilla/5.0")
	if s, _, last, ok := row("si67wordpress", "en"); !ok || s != 1 || last < 1 {
		t.Errorf("agregat EN searches=%d last=%d ok=%v", s, last, ok)
	}
	_ = get("/cari/?q="+url.QueryEscape("topikxyz belumxyz"), "", "Mozilla/5.0")
	_ = get("/cari/?q="+url.QueryEscape("topikxyz belumxyz"), "", "Mozilla/5.0")
	if s, z, last, ok := row("topikxyz belumxyz", "id"); !ok || s != 2 || z != 2 || last != 0 {
		t.Errorf("hasil kosong searches=%d zero=%d last=%d ok=%v, mau 2/2/0", s, z, last, ok)
	}

	// --- Yang TIDAK dicatat: sensitif, bot, login ---
	_ = get("/cari/?q="+url.QueryEscape("si67.saya@gmail.com"), "", "Mozilla/5.0")
	_ = get("/cari/?q=081234567890", "", "Mozilla/5.0")
	_ = get("/cari/?q=si67botkeyword", "", "Googlebot/2.1")
	_ = get("/cari/?q=si67loginkeyword", "admin", "Mozilla/5.0")
	var leaked int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM search_queries
		WHERE keyword LIKE '%gmail%' OR keyword LIKE '%0812%'
		   OR keyword IN ('si67botkeyword','si67loginkeyword')`).Scan(&leaked)
	if leaked != 0 {
		t.Errorf("kata kunci sensitif/bot/login ikut tercatat (%d baris)", leaked)
	}

	// --- RBAC halaman ---
	if rec := get("/admin/search-insights", "author", ""); rec.Code != http.StatusForbidden {
		t.Errorf("author status=%d mau 403", rec.Code)
	}
	rec := get("/admin/search-insights", "editor", "")
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("editor halaman status=%d", rec.Code)
	}
	for _, want := range []string{"Wawasan Pencarian", "topikxyz belumxyz",
		"si67wordpress", "Hasil Kosong", "Buat Draft"} {
		if !strings.Contains(body, want) {
			t.Errorf("halaman wawasan tidak memuat %q", want)
		}
	}
	// Filter bahasa EN tidak menampilkan kata kunci kosong ID.
	bodyEN := get("/admin/search-insights?lang=en", "editor", "").Body.String()
	if strings.Contains(bodyEN, "topikxyz belumxyz") {
		t.Error("filter lang=en masih menampilkan kata kunci ID")
	}

	// --- Draft dari kata kunci hasil-kosong (editor) ---
	var zeroID int64
	if err := db.QueryRowContext(ctx,
		`SELECT id FROM search_queries WHERE keyword='topikxyz belumxyz'`).Scan(&zeroID); err != nil {
		t.Fatal(err)
	}
	draftPath := "/admin/search-insights/" + strconv.FormatInt(zeroID, 10) + "/draft"
	if rec := postForm(draftPath, "author", url.Values{}); rec.Code != http.StatusForbidden {
		t.Errorf("author buat draft status=%d mau 403", rec.Code)
	}
	rec = postForm(draftPath, "editor", url.Values{})
	if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "/admin/posts/") {
		t.Fatalf("editor buat draft status=%d Location=%q", rec.Code, rec.Header().Get("Location"))
	}
	var draftID int64
	var draftTitle, draftStatus, draftSlug string
	var draftAuthor int64
	if err := db.QueryRowContext(ctx,
		`SELECT draft_post_id FROM search_queries WHERE id=?`, zeroID).Scan(&draftID); err != nil || draftID == 0 {
		t.Fatalf("draft_post_id tidak tertaut: %d %v", draftID, err)
	}
	if err := db.QueryRowContext(ctx,
		`SELECT title,status,slug,author_id FROM posts WHERE id=?`, draftID).
		Scan(&draftTitle, &draftStatus, &draftSlug, &draftAuthor); err != nil {
		t.Fatal(err)
	}
	if draftStatus != "draft" || draftAuthor != editorID ||
		!strings.Contains(draftTitle, "Topikxyz Belumxyz") || draftSlug == "" {
		t.Errorf("draft title=%q status=%s slug=%q author=%d", draftTitle, draftStatus, draftSlug, draftAuthor)
	}
	// Klik kedua: draft yang sama, bukan duplikat.
	rec = postForm(draftPath, "editor", url.Values{})
	if !strings.Contains(rec.Header().Get("Location"),
		"/admin/posts/"+strconv.FormatInt(draftID, 10)+"/edit") {
		t.Errorf("klik kedua Location=%q mau editor draft sama", rec.Header().Get("Location"))
	}
	var draftCount int
	_ = db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM posts WHERE slug LIKE 'topikxyz-belumxyz%'`).Scan(&draftCount)
	if draftCount != 1 {
		t.Errorf("draft duplikat terbentuk (%d)", draftCount)
	}

	// --- Toggle mati = tidak mencatat; hidup lagi mencatat ---
	if rec := postForm("/admin/search-insights/settings", "editor",
		url.Values{"retention_days": {"90"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("matikan pencatatan status=%d", rec.Code)
	}
	_ = get("/cari/?q=si67saatmati", "", "Mozilla/5.0")
	if _, _, _, ok := row("si67saatmati", "id"); ok {
		t.Error("pencarian tetap dicatat saat dimatikan")
	}
	if rec := postForm("/admin/search-insights/settings", "editor",
		url.Values{"enabled": {"1"}, "retention_days": {"30"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("hidupkan pencatatan status=%d", rec.Code)
	}
	_ = get("/cari/?q=si67saatmati", "", "Mozilla/5.0")
	if s, _, _, ok := row("si67saatmati", "id"); !ok || s != 1 {
		t.Errorf("setelah dihidupkan searches=%d ok=%v mau 1", s, ok)
	}

	// --- Retensi purge: baris tua dihapus, baris segar tetap ---
	exec(`UPDATE search_queries SET last_seen=NOW()-INTERVAL 100 DAY
		WHERE keyword='si67dedupe'`)
	if rec := postForm("/admin/search-insights/purge", "editor",
		url.Values{"action": {"expired"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("purge status=%d", rec.Code)
	}
	if _, _, _, ok := row("si67dedupe", "id"); ok {
		t.Error("baris lewat retensi tidak ter-purge")
	}
	if _, _, _, ok := row("si67wordpress", "id"); !ok {
		t.Error("baris segar ikut ter-purge")
	}

	// --- Hapus satu baris ---
	var delID int64
	if err := db.QueryRowContext(ctx,
		`SELECT id FROM search_queries WHERE keyword='si67saatmati'`).Scan(&delID); err != nil {
		t.Fatal(err)
	}
	if rec := postForm("/admin/search-insights/"+strconv.FormatInt(delID, 10)+"/delete",
		"editor", url.Values{}); rec.Code != http.StatusSeeOther {
		t.Fatalf("hapus baris status=%d", rec.Code)
	}
	if _, _, _, ok := row("si67saatmati", "id"); ok {
		t.Error("baris tidak terhapus")
	}
}
