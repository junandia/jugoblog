package controllers_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/controllers"
	"github.com/junandia/jugoblog/internal/database"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/routes"
	"github.com/junandia/jugoblog/internal/views"
)

// Integrasi IndexNow (kartu #65) dengan mock endpoint lokal —
// TIDAK PERNAH ping IndexNow sungguhan: file kunci, antre saat
// publish/update/delete/unpublish, draft/pending/approved tidak
// antre, deduplikasi, terjadwal menunggu jam terbit, retry gagal
// lalu sukses, penolakan permanen, log admin tanpa kunci, RBAC
// khusus admin, dan mati total di noindex. Gate
// JUGOBLOG_TEST_INDEXNOW=1 + DB_NAME mengandung "test".
func TestIndexNowHTTPIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_INDEXNOW") != "1" {
		t.Skip("JUGOBLOG_TEST_INDEXNOW != 1")
	}
	cfg := config.Load()
	if !strings.Contains(cfg.DBName, "test") {
		t.Fatalf("DB_NAME %q tidak mengandung 'test', menolak jalan", cfg.DBName)
	}

	// Mock IndexNow: status bisa diganti test, payload dicatat.
	var mu sync.Mutex
	mockStatus := http.StatusAccepted
	var payloads []map[string]any
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var p map[string]any
		_ = json.Unmarshal(body, &p)
		mu.Lock()
		payloads = append(payloads, p)
		status := mockStatus
		mu.Unlock()
		w.WriteHeader(status)
	}))
	defer mock.Close()
	setMock := func(status int) {
		mu.Lock()
		mockStatus = status
		mu.Unlock()
	}
	mockCalls := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(payloads)
	}

	cfg.SiteURL = "https://blog.test"
	cfg.NoIndex = false
	cfg.IndexNowEndpoint = mock.URL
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
	exec(`DELETE FROM indexnow_queue`)
	exec(`DELETE FROM indexnow_logs`)
	exec(`DELETE FROM posts WHERE slug LIKE 'in65-%'`)
	exec(`DELETE FROM settings WHERE setting_key IN ('indexnow_key','indexnow_enabled','site_noindex')`)

	mkUser := func(username, role string) int64 {
		exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role)
			VALUES (?,?, 'x', ?, ?, ?)
			ON DUPLICATE KEY UPDATE role=VALUES(role), display_name=VALUES(display_name)`,
			username, username+"@test.local", "IN65 "+username, "in65-"+username, role)
		var id int64
		if err := db.QueryRowContext(ctx,
			`SELECT id FROM users WHERE username=?`, username).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	adminID := mkUser("in65admin", "admin")
	editorID := mkUser("in65editor", "editor")
	authorID := mkUser("in65author", "author")
	catID := exec(`INSERT INTO categories (name,slug) VALUES ('IN65 Tutorial','in65-tutorial')
		ON DUPLICATE KEY UPDATE name=VALUES(name)`)
	if catID == 0 {
		_ = db.QueryRowContext(ctx, `SELECT id FROM categories WHERE slug='in65-tutorial'`).Scan(&catID)
	}

	store := models.NewStore(db)
	sessions := map[string]string{}
	for name, uid := range map[string]int64{"admin": adminID, "editor": editorID, "author": authorID} {
		sid := strings.Repeat(map[string]string{"admin": "k", "editor": "j", "author": "q"}[name], 64)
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
	get := func(h http.Handler, path, role string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = "blog.test"
		if role != "" {
			req.AddCookie(&http.Cookie{Name: "jugoblog_session", Value: sessions[role]})
		}
		req.AddCookie(&http.Cookie{Name: "jugoblog_csrf", Value: "token-uji"})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	postForm := func(h http.Handler, path, role string, form url.Values) *httptest.ResponseRecorder {
		form.Set("csrf", "token-uji")
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		req.Host = "blog.test"
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if role != "" {
			req.AddCookie(&http.Cookie{Name: "jugoblog_session", Value: sessions[role]})
		}
		req.AddCookie(&http.Cookie{Name: "jugoblog_csrf", Value: "token-uji"})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	queueCount := func(where string, args ...any) int {
		var n int
		q := `SELECT COUNT(*) FROM indexnow_queue`
		if where != "" {
			q += " WHERE " + where
		}
		if err := db.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("queueCount: %v", err)
		}
		return n
	}
	save := func(p models.Post) int64 {
		p.AuthorID, p.CategoryID, p.Type = adminID, catID, "post"
		if p.Language == "" {
			p.Language = "id"
		}
		if p.ContentHTML == "" {
			p.ContentHTML = "<p>isi uji indexnow</p>"
		}
		id, err := store.SavePost(ctx, p)
		if err != nil {
			t.Fatalf("SavePost %s: %v", p.Slug, err)
		}
		return id
	}

	// --- RBAC: khusus admin ---
	for _, role := range []string{"editor", "author"} {
		if rec := get(handler, "/admin/indexnow", role); rec.Code != http.StatusForbidden {
			t.Errorf("%s GET /admin/indexnow status=%d mau 403", role, rec.Code)
		}
		if rec := postForm(handler, "/admin/indexnow/generate-key", role, url.Values{}); rec.Code != http.StatusForbidden {
			t.Errorf("%s generate-key status=%d mau 403", role, rec.Code)
		}
	}
	if rec := get(handler, "/admin/indexnow", "admin"); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), "Google tidak mendukung IndexNow") {
		t.Fatalf("admin halaman IndexNow status=%d / tanpa catatan Google", rec.Code)
	}

	// --- Belum ada kunci: publish tidak antre, file kunci 404 ---
	save(models.Post{Title: "IN65 Tanpa Kunci", Slug: "in65-tanpa-kunci", Status: "published"})
	if n := queueCount(""); n != 0 {
		t.Fatalf("tanpa kunci antrean=%d mau 0", n)
	}
	if rec := get(handler, "/abcdef0123456789abcdef0123456789.txt", ""); rec.Code != http.StatusNotFound {
		t.Errorf("file kunci tanpa kunci status=%d mau 404", rec.Code)
	}

	// --- Buat kunci dari admin + file kunci persis ---
	if rec := postForm(handler, "/admin/indexnow/generate-key", "admin", url.Values{}); rec.Code != http.StatusSeeOther {
		t.Fatalf("generate-key status=%d body=%s", rec.Code, rec.Body.String())
	}
	key, err := store.GetSetting(ctx, "indexnow_key")
	if err != nil || len(key) != 32 {
		t.Fatalf("kunci tersimpan len=%d err=%v mau 32", len(key), err)
	}
	if rec := get(handler, "/"+key+".txt", ""); rec.Code != http.StatusOK || rec.Body.String() != key {
		t.Errorf("file kunci status=%d body persis=%v", rec.Code, rec.Body.String() == key)
	}
	if rec := get(handler, "/kuncisalah0123456789abcdef01.txt", ""); rec.Code != http.StatusNotFound {
		t.Errorf("file kunci salah status=%d mau 404", rec.Code)
	}
	if rec := get(handler, "/robots.txt", ""); rec.Code != http.StatusOK {
		t.Errorf("robots.txt status=%d mau 200 (tidak tertelan handler kunci)", rec.Code)
	}

	// --- Publish ID + EN antre; draft/pending/approved tidak ---
	terbitID := save(models.Post{Title: "IN65 Terbit", Slug: "in65-terbit", Status: "published"})
	save(models.Post{Title: "IN65 Published EN", Slug: "in65-published-en", Status: "published", Language: "en"})
	save(models.Post{Title: "IN65 Draft", Slug: "in65-draft", Status: "draft"})
	save(models.Post{Title: "IN65 Pending", Slug: "in65-pending", Status: "pending"})
	save(models.Post{Title: "IN65 Approved", Slug: "in65-approved", Status: "approved"})
	if n := queueCount("url_path='/in65-terbit/' AND action='upsert'"); n != 1 {
		t.Errorf("antrean terbit ID=%d mau 1", n)
	}
	if n := queueCount("url_path='/en/in65-published-en/' AND action='upsert'"); n != 1 {
		t.Errorf("antrean terbit EN=%d mau 1", n)
	}
	if n := queueCount("url_path IN ('/in65-draft/','/in65-pending/','/in65-approved/')"); n != 0 {
		t.Errorf("draft/pending/approved ikut antre=%d mau 0", n)
	}
	// Update artikel terbit yang sama: deduplikasi, tetap 1 baris.
	save(models.Post{ID: terbitID, Title: "IN65 Terbit Revisi", Slug: "in65-terbit", Status: "published"})
	save(models.Post{ID: terbitID, Title: "IN65 Terbit Revisi 2", Slug: "in65-terbit", Status: "published"})
	if n := queueCount("url_path='/in65-terbit/'"); n != 1 {
		t.Errorf("deduplikasi antrean=%d mau 1", n)
	}

	// --- Retry: mock 500 dulu, antrean bertahan attempts=1 ---
	setMock(http.StatusInternalServerError)
	if rec := postForm(handler, "/admin/indexnow/process", "admin", url.Values{}); rec.Code != http.StatusSeeOther {
		t.Fatalf("process gagal-pertama status=%d", rec.Code)
	}
	var attempts int
	if err := db.QueryRowContext(ctx,
		`SELECT attempts FROM indexnow_queue WHERE url_path='/in65-terbit/'`).Scan(&attempts); err != nil || attempts != 1 {
		t.Errorf("attempts sesudah 500 = %d err=%v mau 1", attempts, err)
	}
	// Majukan jadwal retry, mock sukses: terkirim + log sent.
	exec(`UPDATE indexnow_queue SET next_attempt_at=NOW() - INTERVAL 1 MINUTE`)
	setMock(http.StatusAccepted)
	if rec := postForm(handler, "/admin/indexnow/process", "admin", url.Values{}); rec.Code != http.StatusSeeOther {
		t.Fatalf("process sukses status=%d", rec.Code)
	}
	if n := queueCount(""); n != 0 {
		t.Errorf("antrean sesudah kirim sukses=%d mau 0", n)
	}
	var sentLogs int
	_ = db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM indexnow_logs WHERE status='sent' AND url_path IN ('/in65-terbit/','/en/in65-published-en/')`).Scan(&sentLogs)
	if sentLogs != 2 {
		t.Errorf("log sent=%d mau 2", sentLogs)
	}
	// Payload batch terakhir: host, key, keyLocation, urlList kanonis.
	mu.Lock()
	last := payloads[len(payloads)-1]
	mu.Unlock()
	if last["host"] != "blog.test" || last["key"] != key ||
		last["keyLocation"] != "https://blog.test/"+key+".txt" {
		t.Errorf("payload host/key/keyLocation salah: %v %v %v", last["host"], last["key"] == key, last["keyLocation"])
	}
	urlList, _ := json.Marshal(last["urlList"])
	if !strings.Contains(string(urlList), "https://blog.test/in65-terbit/") ||
		!strings.Contains(string(urlList), "https://blog.test/en/in65-published-en/") {
		t.Errorf("urlList tidak kanonis: %s", urlList)
	}
	// Kunci tidak bocor ke log hasil.
	var leak int
	_ = db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM indexnow_logs WHERE detail LIKE ?`, "%"+key+"%").Scan(&leak)
	if leak != 0 {
		t.Errorf("kunci bocor ke log hasil (%d baris)", leak)
	}

	// --- Terjadwal: antre masa depan, tidak dikirim sebelum waktunya ---
	jadwalID := save(models.Post{Title: "IN65 Terjadwal", Slug: "in65-terjadwal", Status: "scheduled",
		PublishedAt: time.Now().In(models.Jakarta).Add(2 * time.Hour)})
	if n := queueCount("url_path='/in65-terjadwal/' AND action='upsert'"); n != 1 {
		t.Fatalf("antrean terjadwal=%d mau 1", n)
	}
	callsBefore := mockCalls()
	_ = postForm(handler, "/admin/indexnow/process", "admin", url.Values{})
	if mockCalls() != callsBefore {
		t.Errorf("terjadwal terkirim sebelum waktunya")
	}
	// Hapus terjadwal sebelum terbit: antrean batal, tanpa ping removed.
	if err := store.DeletePost(ctx, jadwalID); err != nil {
		t.Fatal(err)
	}
	if n := queueCount("url_path='/in65-terjadwal/'"); n != 0 {
		t.Errorf("antrean terjadwal terhapus=%d mau 0", n)
	}

	// --- Unpublish + delete artikel terbit: ping removed sekali ---
	save(models.Post{ID: terbitID, Title: "IN65 Terbit", Slug: "in65-terbit", Status: "draft"})
	if n := queueCount("url_path='/in65-terbit/' AND action='removed'"); n != 1 {
		t.Errorf("antrean unpublish removed=%d mau 1", n)
	}
	_ = postForm(handler, "/admin/indexnow/process", "admin", url.Values{})
	var removedSent int
	_ = db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM indexnow_logs WHERE status='sent' AND action='removed' AND url_path='/in65-terbit/'`).Scan(&removedSent)
	if removedSent != 1 {
		t.Errorf("log removed terkirim=%d mau 1", removedSent)
	}
	hapusID := save(models.Post{Title: "IN65 Hapus", Slug: "in65-hapus", Status: "published"})
	_ = postForm(handler, "/admin/indexnow/process", "admin", url.Values{}) // bersihkan upsert
	if err := store.DeletePost(ctx, hapusID); err != nil {
		t.Fatal(err)
	}
	if n := queueCount("url_path='/in65-hapus/' AND action='removed'"); n != 1 {
		t.Errorf("antrean delete removed=%d mau 1", n)
	}
	_ = postForm(handler, "/admin/indexnow/process", "admin", url.Values{})
	_ = db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM indexnow_logs WHERE status='sent' AND action='removed' AND url_path='/in65-hapus/'`).Scan(&removedSent)
	if removedSent != 1 {
		t.Errorf("log delete removed terkirim=%d mau 1", removedSent)
	}

	// --- Penolakan permanen 403: log failed, antrean dibuang ---
	save(models.Post{Title: "IN65 Ditolak", Slug: "in65-ditolak", Status: "published"})
	setMock(http.StatusForbidden)
	_ = postForm(handler, "/admin/indexnow/process", "admin", url.Values{})
	if n := queueCount("url_path='/in65-ditolak/'"); n != 0 {
		t.Errorf("antrean ditolak permanen=%d mau 0", n)
	}
	var failedLogs int
	_ = db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM indexnow_logs WHERE status='failed' AND http_status=403 AND url_path='/in65-ditolak/'`).Scan(&failedLogs)
	if failedLogs != 1 {
		t.Errorf("log failed 403=%d mau 1", failedLogs)
	}
	setMock(http.StatusAccepted)

	// --- Nonaktif admin: publish tidak antre ---
	_ = postForm(handler, "/admin/indexnow/settings", "admin", url.Values{"enabled": {"0"}})
	save(models.Post{Title: "IN65 Nonaktif", Slug: "in65-nonaktif", Status: "published"})
	if n := queueCount("url_path='/in65-nonaktif/'"); n != 0 {
		t.Errorf("nonaktif ikut antre=%d mau 0", n)
	}
	if rec := get(handler, "/"+key+".txt", ""); rec.Code != http.StatusNotFound {
		t.Errorf("file kunci saat nonaktif status=%d mau 404", rec.Code)
	}
	_ = postForm(handler, "/admin/indexnow/settings", "admin", url.Values{"enabled": {"1"}})

	// --- Mati total di noindex (staging): tidak antre, tidak
	// kirim antrean lama, file kunci 404 ---
	if err := store.EnqueueIndexNow(ctx, "/in65-antrean-lama/", "upsert", 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	cfgNoIndex := cfg
	cfgNoIndex.NoIndex = true
	appNoIndex := controllers.NewApp(v, store, cfgNoIndex) // hook pindah ke app noindex
	handlerNoIndex := routes.New(appNoIndex)
	save(models.Post{Title: "IN65 Staging", Slug: "in65-staging", Status: "published"})
	if n := queueCount("url_path='/in65-staging/'"); n != 0 {
		t.Errorf("noindex ikut antre=%d mau 0", n)
	}
	callsBefore = mockCalls()
	_ = postForm(handlerNoIndex, "/admin/indexnow/process", "admin", url.Values{})
	if mockCalls() != callsBefore {
		t.Errorf("noindex tetap mengirim ping")
	}
	if n := queueCount("url_path='/in65-antrean-lama/'"); n != 1 {
		t.Errorf("antrean lama di noindex=%d mau tetap 1 (tidak dikirim/dibuang)", n)
	}
	if rec := get(handlerNoIndex, "/"+key+".txt", ""); rec.Code != http.StatusNotFound {
		t.Errorf("file kunci noindex status=%d mau 404", rec.Code)
	}
	// Halaman admin jujur soal noindex.
	if rec := get(handlerNoIndex, "/admin/indexnow", "admin"); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), "noindex") {
		t.Errorf("halaman admin noindex status=%d tanpa alasan noindex", rec.Code)
	}

	// Bersihkan sisa uji supaya database test rapi untuk kartu lain.
	exec(`DELETE FROM indexnow_queue`)
	exec(`DELETE FROM indexnow_logs`)
	exec(`DELETE FROM posts WHERE slug LIKE 'in65-%'`)
	exec(`DELETE FROM settings WHERE setting_key IN ('indexnow_key','indexnow_enabled')`)
}
