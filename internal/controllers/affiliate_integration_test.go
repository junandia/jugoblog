package controllers_test

import (
	"context"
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

// Integrasi manajer tautan afiliasi (kartu #68): DEFAULT OFF
// TOTAL (shortlink 404, disclosure + anchor afiliasi tidak
// tampil publik), aktivasi tanpa konfirmasi AdSense ditolak,
// aktivasi berkonfirmasi -> redirect 302 + klik agregat tanpa
// IP (bot/login/dedupe tidak dihitung) + rel sponsored +
// disclosure dwibahasa, tautan nonaktif/asing 404 + tersembunyi,
// URL jahat ditolak, ekspor CSV, RBAC admin kelola / editor
// lihat+sisip / author 403, matikan lagi -> OFF total.
// Gate JUGOBLOG_TEST_AFFILIATE=1 + DB_NAME mengandung "test".
// Seed af68-.
func TestAffiliateHTTPIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_AFFILIATE") != "1" {
		t.Skip("JUGOBLOG_TEST_AFFILIATE != 1")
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
	exec(`DELETE FROM affiliate_links WHERE slug LIKE 'af68-%'`)
	exec(`DELETE FROM posts WHERE slug LIKE 'af68-%'`)
	exec(`DELETE FROM settings WHERE setting_key LIKE 'affiliate_%'`)

	mkUser := func(username, role string) int64 {
		exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role)
			VALUES (?,?, 'x', ?, ?, ?)
			ON DUPLICATE KEY UPDATE role=VALUES(role), display_name=VALUES(display_name)`,
			username, username+"@test.local", "AF68 "+username, "af68-"+username, role)
		var id int64
		if err := db.QueryRowContext(ctx,
			`SELECT id FROM users WHERE username=?`, username).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	adminID := mkUser("af68admin", "admin")
	editorID := mkUser("af68editor", "editor")
	authorID := mkUser("af68author", "author")

	contentID := `<p>Rekomendasi <a href="/go/af68-produk/" target="_blank" rel="nofollow">Produk AF68</a> ` +
		`dan <a href="/go/af68-nonaktif/">tautan nonaktif</a> untuk pembaca.</p>`
	contentEN := `<p>Recommended <a href="/go/af68-produk/">AF68 product</a> for readers.</p>`
	exec(`INSERT INTO posts (author_id,type,language,title,slug,excerpt,content,status,published_at)
		VALUES (?,'post','id','AF68 Artikel Uji','af68-artikel-uji','',?,'published','2026-12-10 10:00:00')`,
		adminID, contentID)
	exec(`INSERT INTO posts (author_id,type,language,title,slug,excerpt,content,status,published_at)
		VALUES (?,'post','en','AF68 Test Article','af68-test-article','',?,'published','2026-12-10 10:00:00')`,
		adminID, contentEN)

	store := models.NewStore(db)
	sessions := map[string]string{}
	for name, uid := range map[string]int64{"admin": adminID, "editor": editorID, "author": authorID} {
		sid := strings.Repeat(map[string]string{"admin": "d", "editor": "h", "author": "x"}[name], 64)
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
		ipSeq++
		return getIP(path, role, ua, fmt.Sprintf("198.51.100.%d", ipSeq), handler, sessions)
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
	setting := func(key string) string {
		var val string
		_ = db.QueryRowContext(ctx,
			`SELECT setting_value FROM settings WHERE setting_key=?`, key).Scan(&val)
		return val
	}
	clicks := func(slug string) int64 {
		var n int64
		_ = db.QueryRowContext(ctx, `SELECT COALESCE(SUM(c.clicks),0)
			FROM affiliate_links l LEFT JOIN affiliate_clicks c ON c.link_id=l.id
			WHERE l.slug=?`, slug).Scan(&n)
		return n
	}
	linkID := func(slug string) int64 {
		var id int64
		_ = db.QueryRowContext(ctx,
			`SELECT id FROM affiliate_links WHERE slug=?`, slug).Scan(&id)
		return id
	}

	// --- CRUD admin saat fitur OFF (persiapan, tidak tampil) ---
	for _, f := range []url.Values{
		{"slug": {"af68-produk"}, "target_url": {"https://toko.contoh/produk-af68?ref=uji"},
			"label": {"Produk AF68"}, "note": {"program uji"}, "is_active": {"1"}},
		{"slug": {"af68-nonaktif"}, "target_url": {"https://toko.contoh/nonaktif"},
			"label": {"Nonaktif AF68"}},
	} {
		if rec := postForm("/admin/affiliate", "admin", f); rec.Code != http.StatusSeeOther {
			t.Fatalf("buat tautan status=%d body=%s", rec.Code, rec.Body.String())
		}
	}
	if linkID("af68-produk") == 0 || linkID("af68-nonaktif") == 0 {
		t.Fatal("tautan af68 tidak tersimpan")
	}
	// URL jahat ditolak semua.
	for _, evil := range []string{
		"javascript:alert(1)", "data:text/html,halo", "http://toko.contoh/x",
		"https://user:pass@toko.contoh/x", "https://127.0.0.1/x",
	} {
		rec := postForm("/admin/affiliate", "admin", url.Values{
			"slug": {"af68-jahat"}, "target_url": {evil}, "label": {"Jahat"}, "is_active": {"1"}})
		loc, _ := url.QueryUnescape(rec.Header().Get("Location"))
		if !strings.Contains(loc, "error=") {
			t.Errorf("URL jahat %q tidak ditolak: %s", evil, loc)
		}
	}
	if linkID("af68-jahat") != 0 {
		t.Error("tautan URL jahat ikut tersimpan")
	}

	// --- DEFAULT OFF TOTAL ---
	if setting("affiliate_enabled") == "1" {
		t.Fatal("fitur afiliasi aktif padahal belum dinyalakan")
	}
	if rec := get("/go/af68-produk/", "", "Mozilla/5.0"); rec.Code != http.StatusNotFound {
		t.Errorf("OFF shortlink status=%d mau 404 (Location=%q)", rec.Code, rec.Header().Get("Location"))
	}
	if rec := get("/go/uji/", "", "Mozilla/5.0"); rec.Code != http.StatusNotFound {
		t.Errorf("OFF /go/uji/ status=%d mau 404", rec.Code)
	}
	body := get("/af68-artikel-uji/", "", "Mozilla/5.0").Body.String()
	for _, banned := range []string{"/go/af68-produk/", "/go/af68-nonaktif/",
		"Pengungkapan afiliasi", "sponsored"} {
		if strings.Contains(body, banned) {
			t.Errorf("OFF artikel publik masih memuat %q", banned)
		}
	}
	if !strings.Contains(body, "Produk AF68") {
		t.Error("OFF teks jangkar afiliasi hilang dari artikel")
	}
	if clicks("af68-produk") != 0 {
		t.Error("klik tercatat padahal fitur OFF")
	}

	// --- RBAC halaman + kelola ---
	adminBody := get("/admin/affiliate", "admin", "").Body.String()
	for _, want := range []string{"MATI TOTAL", "Pemulihan AdSense", "af68-produk",
		"AKTIFKAN AFILIASI", "Tambah Tautan Afiliasi"} {
		if !strings.Contains(adminBody, want) {
			t.Errorf("halaman admin afiliasi tidak memuat %q", want)
		}
	}
	editorRec := get("/admin/affiliate", "editor", "")
	if editorRec.Code != http.StatusOK || !strings.Contains(editorRec.Body.String(), "af68-produk") {
		t.Errorf("editor lihat daftar status=%d", editorRec.Code)
	}
	if strings.Contains(editorRec.Body.String(), "Tambah Tautan Afiliasi") {
		t.Error("editor melihat form kelola tautan")
	}
	if rec := get("/admin/affiliate", "author", ""); rec.Code != http.StatusForbidden {
		t.Errorf("author halaman status=%d mau 403", rec.Code)
	}
	for _, tc := range []struct{ path, role string }{
		{"/admin/affiliate", "editor"}, {"/admin/affiliate", "author"},
		{"/admin/affiliate/settings", "editor"},
		{fmt.Sprintf("/admin/affiliate/%d/toggle", linkID("af68-produk")), "editor"},
		{fmt.Sprintf("/admin/affiliate/%d/delete", linkID("af68-produk")), "author"},
	} {
		if rec := postForm(tc.path, tc.role, url.Values{"enabled": {"1"}}); rec.Code != http.StatusForbidden {
			t.Errorf("%s POST %s status=%d mau 403", tc.role, tc.path, rec.Code)
		}
	}
	if rec := get("/admin/affiliate/export", "editor", ""); rec.Code != http.StatusForbidden {
		t.Errorf("editor ekspor status=%d mau 403", rec.Code)
	}
	// Picker sisip: editor ada, author tidak.
	if b := get("/admin/posts/new", "editor", "").Body.String(); !strings.Contains(b, "affiliate-select") ||
		!strings.Contains(b, "af68-produk") {
		t.Error("picker afiliasi tidak tampil untuk editor")
	}
	if b := get("/admin/posts/new", "author", "").Body.String(); strings.Contains(b, "affiliate-select") {
		t.Error("picker afiliasi tampil untuk author")
	}

	// --- Aktivasi tanpa konfirmasi lengkap ditolak ---
	for _, f := range []url.Values{
		{"enabled": {"1"}},
		{"enabled": {"1"}, "confirm_adsense": {"1"}},
		{"enabled": {"1"}, "confirm_text": {"AKTIFKAN AFILIASI"}},
		{"enabled": {"1"}, "confirm_adsense": {"1"}, "confirm_text": {"aktifkan"}},
	} {
		rec := postForm("/admin/affiliate/settings", "admin", f)
		loc, _ := url.QueryUnescape(rec.Header().Get("Location"))
		if !strings.Contains(loc, "TIDAK diaktifkan") {
			t.Errorf("aktivasi tanpa konfirmasi lengkap tidak ditolak: %s", loc)
		}
		if setting("affiliate_enabled") == "1" {
			t.Fatal("fitur aktif tanpa konfirmasi lengkap")
		}
	}
	if rec := get("/go/af68-produk/", "", "Mozilla/5.0"); rec.Code != http.StatusNotFound {
		t.Errorf("setelah aktivasi ditolak shortlink status=%d mau 404", rec.Code)
	}

	// --- Aktivasi berkonfirmasi penuh ---
	rec := postForm("/admin/affiliate/settings", "admin", url.Values{
		"enabled": {"1"}, "confirm_adsense": {"1"}, "confirm_text": {"AKTIFKAN AFILIASI"}})
	if rec.Code != http.StatusSeeOther || setting("affiliate_enabled") != "1" {
		t.Fatalf("aktivasi berkonfirmasi gagal status=%d setting=%q", rec.Code, setting("affiliate_enabled"))
	}
	if setting("affiliate_adsense_ack_by") != "af68admin" {
		t.Errorf("ack_by=%q mau af68admin", setting("affiliate_adsense_ack_by"))
	}

	// Redirect 302 + klik agregat: IP sama dedupe, IP beda nambah,
	// bot + login tidak dihitung.
	rec = getIP("/go/af68-produk/", "", "Mozilla/5.0", "203.0.113.10", handler, sessions)
	if rec.Code != http.StatusFound ||
		rec.Header().Get("Location") != "https://toko.contoh/produk-af68?ref=uji" {
		t.Fatalf("ON shortlink status=%d Location=%q mau 302 tujuan", rec.Code, rec.Header().Get("Location"))
	}
	_ = getIP("/go/af68-produk/", "", "Mozilla/5.0", "203.0.113.10", handler, sessions) // refresh sama
	_ = getIP("/go/af68-produk/", "", "Mozilla/5.0", "203.0.113.11", handler, sessions) // IP beda
	_ = getIP("/go/af68-produk/", "", "Googlebot/2.1", "203.0.113.12", handler, sessions)
	_ = getIP("/go/af68-produk/", "admin", "Mozilla/5.0", "203.0.113.13", handler, sessions)
	if n := clicks("af68-produk"); n != 2 {
		t.Errorf("klik agregat=%d mau 2 (dedupe/bot/login tidak dihitung)", n)
	}
	// Nonaktif + slug asing tetap 404 saat ON.
	if rec := get("/go/af68-nonaktif/", "", "Mozilla/5.0"); rec.Code != http.StatusNotFound {
		t.Errorf("ON tautan nonaktif status=%d mau 404", rec.Code)
	}
	if rec := get("/go/af68-asing/", "", "Mozilla/5.0"); rec.Code != http.StatusNotFound {
		t.Errorf("ON slug asing status=%d mau 404", rec.Code)
	}

	// Artikel ON: disclosure ID + rel sponsored; nonaktif tersembunyi.
	body = get("/af68-artikel-uji/", "", "Mozilla/5.0").Body.String()
	// Anchor seed target=_blank: sanitizer render menata rel jadi
	// noopener noreferrer nofollow sponsored (token wajib semua ada).
	for _, want := range []string{"Pengungkapan afiliasi", "/go/af68-produk/",
		`rel="noopener noreferrer nofollow sponsored"`} {
		if !strings.Contains(body, want) {
			t.Errorf("ON artikel ID tidak memuat %q", want)
		}
	}
	if strings.Contains(body, "/go/af68-nonaktif/") {
		t.Error("ON tautan nonaktif masih tampil di artikel")
	}
	bodyEN := get("/en/af68-test-article/", "", "Mozilla/5.0").Body.String()
	if !strings.Contains(bodyEN, "Affiliate disclosure") ||
		!strings.Contains(bodyEN, `rel="sponsored nofollow noopener"`) {
		t.Error("ON artikel EN tanpa disclosure/rel sponsored")
	}

	// --- Ekspor CSV admin ---
	rec = get("/admin/affiliate/export", "admin", "")
	csvBody := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(csvBody, "slug,shortlink,label,target_url") ||
		!strings.Contains(csvBody, "af68-produk,/go/af68-produk/,Produk AF68,https://toko.contoh/produk-af68?ref=uji,1,2,") {
		t.Errorf("ekspor CSV status=%d body=%q", rec.Code, csvBody)
	}

	// --- Edit + toggle per tautan + hapus ---
	nonaktifID := linkID("af68-nonaktif")
	_ = postForm(fmt.Sprintf("/admin/affiliate/%d/toggle", nonaktifID), "admin", url.Values{})
	if rec := get("/go/af68-nonaktif/", "", "Mozilla/5.0"); rec.Code != http.StatusFound {
		t.Errorf("setelah toggle aktif shortlink status=%d mau 302", rec.Code)
	}
	_ = postForm(fmt.Sprintf("/admin/affiliate/%d/toggle", nonaktifID), "admin", url.Values{})
	if rec := get("/go/af68-nonaktif/", "", "Mozilla/5.0"); rec.Code != http.StatusNotFound {
		t.Errorf("setelah toggle nonaktif shortlink status=%d mau 404", rec.Code)
	}
	_ = postForm("/admin/affiliate", "admin", url.Values{
		"slug": {"af68-sementara"}, "target_url": {"https://toko.contoh/sementara"},
		"label": {"Sementara"}, "is_active": {"1"}})
	tmpID := linkID("af68-sementara")
	_ = postForm(fmt.Sprintf("/admin/affiliate/%d/delete", tmpID), "admin", url.Values{})
	if linkID("af68-sementara") != 0 {
		t.Error("tautan sementara tidak terhapus")
	}

	// --- Matikan lagi: OFF total seketika ---
	_ = postForm("/admin/affiliate/settings", "admin", url.Values{"enabled": {"0"}})
	if setting("affiliate_enabled") == "1" {
		t.Fatal("fitur masih aktif setelah dimatikan")
	}
	if rec := get("/go/af68-produk/", "", "Mozilla/5.0"); rec.Code != http.StatusNotFound {
		t.Errorf("OFF lagi shortlink status=%d mau 404", rec.Code)
	}
	body = get("/af68-artikel-uji/", "", "Mozilla/5.0").Body.String()
	if strings.Contains(body, "/go/af68-produk/") || strings.Contains(body, "Pengungkapan afiliasi") {
		t.Error("OFF lagi artikel masih menampilkan tautan/disclosure afiliasi")
	}
}

func getIP(path, role, ua, ip string, handler http.Handler, sessions map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Host = "blog.test"
	req.RemoteAddr = ip + ":1234"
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
