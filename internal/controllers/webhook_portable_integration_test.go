package controllers_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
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

// Integrasi sisa checklist kartu #47 (webhook bertanda tangan terkirim,
// plugin/webhook bisa dimatikan seketika) dan #48 (export-import
// round-trip tanpa duplikat). Penerima webhook adalah server lokal
// test; tidak ada layanan eksternal yang disentuh.
// Gate JUGOBLOG_TEST_WEBHOOK_PORTABLE=1, DB_NAME wajib mengandung "test".
func TestWebhookPortableIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_WEBHOOK_PORTABLE") != "1" {
		t.Skip("JUGOBLOG_TEST_WEBHOOK_PORTABLE != 1")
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
	// Bersihkan sisa run sebelumnya (urutan aman terhadap FK).
	exec(`DELETE FROM webhook_deliveries WHERE webhook_id IN (SELECT id FROM webhooks WHERE name LIKE 'whp-%')`)
	exec(`DELETE FROM webhooks WHERE name LIKE 'whp-%'`)
	exec(`DELETE FROM posts WHERE slug LIKE 'whp-%'`)
	exec(`DELETE FROM categories WHERE slug LIKE 'whp-%'`)
	exec(`DELETE FROM tags WHERE slug LIKE 'whp-%'`)
	exec(`DELETE FROM users WHERE username LIKE 'whp%'`)

	adminID := exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role,is_active)
		VALUES ('whpadmin','whpadmin@test.local','x','Admin WHP','whpadmin','admin',1)`)
	sid := strings.Repeat("e", 64)
	exec(`DELETE FROM sessions WHERE id=?`, sid)
	store := models.NewStore(db)
	if err := store.CreateSession(ctx, sid, adminID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	_ = store.SetSettings(ctx, map[string]string{"installed_at": "2026-12-22"})
	vw, err := views.New()
	if err != nil {
		t.Fatal(err)
	}
	app := controllers.NewApp(vw, store, cfg)
	srv := httptest.NewServer(routes.New(app))
	defer srv.Close()

	// --- #47: webhook bertanda tangan HMAC terkirim ke penerima lokal ---
	var mu sync.Mutex
	var gotBodies [][]byte
	var gotSigs []string
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		gotBodies = append(gotBodies, body)
		gotSigs = append(gotSigs, r.Header.Get("X-JuGoBlog-Signature"))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer receiver.Close()

	const whSecret = "rahasia-uji-webhook"
	whID, err := store.SaveWebhook(ctx, models.Webhook{
		Name: "whp-penerima", URL: receiver.URL, Secret: whSecret,
		Events: "post.published", Active: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	app.EmitWebhook(ctx, "post.published", models.Post{
		Title: "Artikel WHP", Slug: "whp-artikel", Status: "published", Type: "post",
	})
	if summary := app.ProcessDueWebhooks(ctx); summary != "Webhook terkirim: 1" {
		t.Fatalf("ProcessDueWebhooks = %q, mau terkirim 1", summary)
	}
	mu.Lock()
	if len(gotBodies) != 1 {
		mu.Unlock()
		t.Fatalf("penerima menerima %d request, mau 1", len(gotBodies))
	}
	body, sig := gotBodies[0], gotSigs[0]
	mu.Unlock()
	mac := hmac.New(sha256.New, []byte(whSecret))
	mac.Write(body)
	wantSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if sig != wantSig {
		t.Fatalf("tanda tangan webhook %q, mau %q", sig, wantSig)
	}
	if !strings.Contains(string(body), `"post.published"`) || !strings.Contains(string(body), "whp-artikel") {
		t.Fatalf("payload webhook tidak memuat event/slug: %s", body)
	}
	var status string
	var attempts int
	if err := db.QueryRowContext(ctx,
		`SELECT status,attempts FROM webhook_deliveries WHERE webhook_id=? ORDER BY id DESC LIMIT 1`, whID).
		Scan(&status, &attempts); err != nil {
		t.Fatal(err)
	}
	if status != "sent" || attempts != 1 {
		t.Fatalf("delivery terakhir status=%q attempts=%d, mau sent/1", status, attempts)
	}

	// Matikan seketika: antrean pending dibatalkan dan tidak terkirim.
	app.EmitWebhook(ctx, "post.published", models.Post{
		Title: "Artikel WHP 2", Slug: "whp-artikel-2", Status: "published", Type: "post",
	})
	if err := store.SetWebhookActive(ctx, whID, false); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx,
		`SELECT status FROM webhook_deliveries WHERE webhook_id=? ORDER BY id DESC LIMIT 1`, whID).
		Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "failed" {
		t.Fatalf("delivery pending setelah webhook dimatikan status=%q, mau failed", status)
	}
	if summary := app.ProcessDueWebhooks(ctx); summary != "Webhook terkirim: 0" {
		t.Fatalf("setelah dimatikan ProcessDueWebhooks = %q, mau terkirim 0", summary)
	}
	// Event baru saat nonaktif tidak mengantre sama sekali.
	if n := store.QueueWebhookEvent(ctx, "post.published", "{}"); n != 0 {
		t.Fatalf("QueueWebhookEvent saat nonaktif = %d, mau 0", n)
	}
	mu.Lock()
	received := len(gotBodies)
	mu.Unlock()
	if received != 1 {
		t.Fatalf("penerima menerima %d request setelah webhook dimatikan, mau tetap 1", received)
	}

	// --- #48: export -> hapus -> import -> import lagi (round-trip) ---
	if err := store.SaveCategory(ctx, models.Category{
		Name: "Kategori WHP", Slug: "whp-kategori", Description: "kategori uji round-trip",
	}); err != nil {
		t.Fatal(err)
	}
	var catID int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM categories WHERE slug='whp-kategori'`).Scan(&catID); err != nil {
		t.Fatal(err)
	}
	tag, err := store.EnsureTagWithSlug(ctx, "Tag WHP", "whp-tag")
	if err != nil {
		t.Fatal(err)
	}
	postID, err := store.SavePost(ctx, models.Post{
		AuthorID: adminID, CategoryID: catID, Type: "post", Language: "id",
		Title: "Artikel Round-Trip WHP", Slug: "whp-roundtrip",
		Excerpt: "ringkasan whp", ContentHTML: "<p>isi round-trip whp</p>",
		Status: "published", PublishedAt: time.Now().In(models.Jakarta),
		MetaTitle: "Meta WHP", MetaDescription: "Deskripsi meta WHP",
		Tags: []models.Tag{tag},
	})
	if err != nil {
		t.Fatal(err)
	}

	doExport := func() []byte {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/admin/export", nil)
		req.AddCookie(&http.Cookie{Name: "jugoblog_session", Value: sid})
		req.AddCookie(&http.Cookie{Name: "jugoblog_csrf", Value: "token-csrf-whp"})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /admin/export = %d: %s", resp.StatusCode, raw)
		}
		return raw
	}
	exported := doExport()
	for _, want := range []string{`"jugoblog-export"`, "whp-roundtrip", "whp-kategori", "whp-tag", "isi round-trip whp"} {
		if !strings.Contains(string(exported), want) {
			t.Fatalf("ekspor tidak memuat %q", want)
		}
	}
	for _, banned := range []string{"password_hash", "token_hash", whSecret} {
		if strings.Contains(string(exported), banned) {
			t.Fatalf("ekspor membocorkan %q", banned)
		}
	}

	// Hapus artikel aslinya: import harus membuatnya kembali utuh.
	if err := store.DeletePost(ctx, postID); err != nil {
		t.Fatal(err)
	}
	doImport := func() string {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		_ = mw.WriteField("csrf", "token-csrf-whp")
		fw, err := mw.CreateFormFile("file", "jugoblog-export.json")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(exported); err != nil {
			t.Fatal(err)
		}
		_ = mw.Close()
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/admin/import", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.AddCookie(&http.Cookie{Name: "jugoblog_session", Value: sid})
		req.AddCookie(&http.Cookie{Name: "jugoblog_csrf", Value: "token-csrf-whp"})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("POST /admin/import = %d: %s", resp.StatusCode, raw)
		}
		return string(raw)
	}
	if report := doImport(); !strings.Contains(report, "Impor selesai:") || !strings.Contains(report, "dibuat") {
		t.Fatalf("laporan impor pertama tidak wajar: %.300s", report)
	}
	countSlug := func() int {
		var n int
		if err := db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM posts WHERE slug='whp-roundtrip'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := countSlug(); n != 1 {
		t.Fatalf("setelah impor pertama ada %d artikel whp-roundtrip, mau 1", n)
	}
	restored, err := store.PostBySlugLang(ctx, "whp-roundtrip", "id")
	if err != nil {
		t.Fatal(err)
	}
	full, err := store.GetPostAdmin(ctx, restored.ID)
	if err != nil {
		t.Fatal(err)
	}
	if full.Title != "Artikel Round-Trip WHP" || !strings.Contains(full.ContentHTML, "isi round-trip whp") ||
		full.CategorySlug != "whp-kategori" || full.MetaTitle != "Meta WHP" {
		t.Fatalf("artikel hasil impor tidak utuh: %+v", full)
	}
	tagOK := false
	for _, tg := range full.Tags {
		if tg.Slug == "whp-tag" {
			tagOK = true
		}
	}
	if !tagOK {
		t.Fatalf("tag whp-tag tidak tertaut kembali: %+v", full.Tags)
	}
	// Impor kedua file yang sama: upsert, tidak menggandakan.
	_ = doImport()
	if n := countSlug(); n != 1 {
		t.Fatalf("setelah impor kedua ada %d artikel whp-roundtrip, mau tetap 1", n)
	}
}
