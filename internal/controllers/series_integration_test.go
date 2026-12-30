package controllers_test

import (
	"bytes"
	"context"
	"encoding/json"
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

// Integrasi seri artikel (kartu #63): entitas seri dwibahasa, kotak
// seri prev/next + posisi, arsip seri urut nomor bagian, tautan seri
// dari arsip kategori, RBAC admin/editor/author, penetapan seri dari
// editor admin + REST API + MCP, urutan bisa diatur, draft tidak
// bocor ke kotak/arsip, bahasa seri wajib sama dengan artikel.
// Gate JUGOBLOG_TEST_SERIES=1 + DB_NAME mengandung "test" (DB bersih).
// Seed slug sr63-.
func TestSeriesHTTPIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_SERIES") != "1" {
		t.Skip("JUGOBLOG_TEST_SERIES != 1")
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
	exec(`DELETE FROM posts WHERE slug LIKE 'sr63-%'`)
	exec(`DELETE FROM series WHERE slug LIKE 'sr63-%'`)
	exec(`DELETE FROM categories WHERE slug LIKE 'sr63-%'`)

	mkUser := func(username, role string) int64 {
		exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role)
			VALUES (?,?, 'x', ?, ?, ?)
			ON DUPLICATE KEY UPDATE role=VALUES(role), display_name=VALUES(display_name)`,
			username, username+"@test.local", "SR63 "+username, "sr63-"+username, role)
		var id int64
		if err := db.QueryRowContext(ctx,
			`SELECT id FROM users WHERE username=?`, username).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	adminID := mkUser("sr63admin", "admin")
	editorID := mkUser("sr63editor", "editor")
	authorID := mkUser("sr63author", "author")
	catID := exec(`INSERT INTO categories (name,slug) VALUES ('SR63 Tutorial','sr63-tutorial')`)

	store := models.NewStore(db)
	seriesID, err := store.SaveSeries(ctx, models.Series{
		Slug: "sr63-belajar-go", Language: "id", Title: "SR63 Belajar Go",
		Description: "Jalur belajar Go dari nol sampai deploy.",
	})
	if err != nil {
		t.Fatalf("SaveSeries id: %v", err)
	}
	seriesENID, err := store.SaveSeries(ctx, models.Series{
		Slug: "sr63-learn-go", Language: "en", Title: "SR63 Learn Go",
		Description: "Learn Go step by step.",
	})
	if err != nil {
		t.Fatalf("SaveSeries en: %v", err)
	}
	mkPost := func(slug, title, lang, status string, series int64, order int) int64 {
		id, err := store.SavePost(ctx, models.Post{
			AuthorID: adminID, CategoryID: catID, Type: "post", Language: lang,
			Title: title, Slug: slug, Excerpt: "Ringkasan " + title,
			ContentHTML: "<p>Isi " + title + ".</p>", Status: status,
			PublishedAt: time.Date(2026, 12, 10, 10, 0, 0, 0, models.Jakarta),
			SeriesSet:   series > 0, SeriesID: series, SeriesOrder: order,
		})
		if err != nil {
			t.Fatalf("SavePost %s: %v", slug, err)
		}
		return id
	}
	// Urutan sengaja tidak sama dengan urutan buat/tanggal.
	part2 := mkPost("sr63-go-bagian-dua", "SR63 Go Bagian Dua", "id", "published", seriesID, 2)
	part1 := mkPost("sr63-go-bagian-satu", "SR63 Go Bagian Satu", "id", "published", seriesID, 1)
	part3 := mkPost("sr63-go-bagian-tiga", "SR63 Go Bagian Tiga", "id", "published", seriesID, 3)
	mkPost("sr63-go-bagian-empat-draft", "SR63 Go Bagian Empat Draft", "id", "draft", seriesID, 4)
	mkPost("sr63-go-part-one", "SR63 Go Part One", "en", "published", seriesENID, 1)
	mkPost("sr63-tanpa-seri", "SR63 Tanpa Seri", "id", "published", 0, 0)
	_ = part2

	// Bahasa seri beda dengan artikel ditolak SavePost.
	if _, err := store.SavePost(ctx, models.Post{
		AuthorID: adminID, Type: "post", Language: "en", Title: "SR63 Salah Bahasa",
		Slug: "sr63-salah-bahasa", ContentHTML: "<p>x</p>", Status: "draft",
		SeriesSet: true, SeriesID: seriesID, SeriesOrder: 9,
	}); err == nil {
		t.Error("artikel en masuk seri id tidak ditolak")
	}
	// Simpan ulang tanpa SeriesSet (jalur workflow) tidak melepas seri.
	loaded, err := store.GetPostAdmin(ctx, part1)
	if err != nil || loaded.SeriesID != seriesID || loaded.SeriesOrder != 1 {
		t.Fatalf("GetPostAdmin seri=%d order=%d err=%v", loaded.SeriesID, loaded.SeriesOrder, err)
	}
	loaded.Title = "SR63 Go Bagian Satu"
	if _, err := store.SavePost(ctx, loaded); err != nil {
		t.Fatal(err)
	}
	if again, _ := store.GetPostAdmin(ctx, part1); again.SeriesID != seriesID {
		t.Error("SavePost tanpa SeriesSet melepas seri")
	}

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

	// --- Kotak seri di artikel tengah: posisi, daftar, prev/next ---
	rec := get("/sr63-go-bagian-dua/", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("artikel bagian dua status=%d", rec.Code)
	}
	body := rec.Body.String()
	mustContain(body, "Seri:", "SR63 Belajar Go", "Bagian 2 dari 3",
		"/seri/sr63-belajar-go/", "Bagian sebelumnya", "SR63 Go Bagian Satu",
		"Bagian berikutnya", "SR63 Go Bagian Tiga", "Lihat semua bagian")
	mustNotContain(body, "Bagian Empat Draft")
	// Urutan daftar bagian 1,2,3 (bukan urutan buat).
	i1 := strings.Index(body, "SR63 Go Bagian Satu")
	i2 := strings.Index(body, "SR63 Go Bagian Dua")
	i3 := strings.Index(body, "SR63 Go Bagian Tiga")
	// Judul artikel sendiri muncul di h1 sebelum kotak; pakai kemunculan
	// di dalam kotak seri untuk bagian dua.
	box := body[strings.Index(body, "series-box"):]
	i1, i2, i3 = strings.Index(box, "Bagian Satu"), strings.Index(box, "Bagian Dua"), strings.Index(box, "Bagian Tiga")
	if !(i1 >= 0 && i1 < i2 && i2 < i3) {
		t.Errorf("urutan kotak seri salah: %d %d %d", i1, i2, i3)
	}
	// Artikel tanpa seri: tidak ada kotak.
	mustNotContain(get("/sr63-tanpa-seri/", "").Body.String(), "series-box")
	// Artikel pertama: tanpa prev, ada next.
	first := get("/sr63-go-bagian-satu/", "").Body.String()
	mustContain(first, "Bagian 1 dari 3", "Bagian berikutnya")
	mustNotContain(first, "Bagian sebelumnya")

	// --- Arsip seri dwibahasa ---
	rec = get("/seri/sr63-belajar-go/", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("arsip seri id status=%d", rec.Code)
	}
	body = rec.Body.String()
	mustContain(body, "Seri: SR63 Belajar Go", "Jalur belajar Go dari nol", "3 artikel")
	mustNotContain(body, "Bagian Empat Draft")
	rec = get("/en/series/sr63-learn-go/", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("arsip seri en status=%d", rec.Code)
	}
	mustContain(rec.Body.String(), "Series: SR63 Learn Go", "SR63 Go Part One", "Part 1 of 1")
	if rec := get("/seri/sr63-tidak-ada/", ""); rec.Code != http.StatusNotFound {
		t.Errorf("arsip seri tak dikenal status=%d mau 404", rec.Code)
	}
	// Kotak seri EN berlabel Inggris.
	en := get("/en/sr63-go-part-one/", "").Body.String()
	mustContain(en, "Series:", "Part 1 of 1", "/en/series/sr63-learn-go/")
	// Sitemap memuat arsip seri yang punya bagian terbit.
	mustContain(get("/sitemap.xml", "").Body.String(),
		"/seri/sr63-belajar-go/", "/en/series/sr63-learn-go/")
	// Tautan seri dari arsip kategori terkait.
	mustContain(get("/kategori/sr63-tutorial/", "").Body.String(),
		"Seri di kategori ini", "/seri/sr63-belajar-go/")

	// --- RBAC admin seri ---
	if rec := get("/admin/series", "author"); rec.Code != http.StatusForbidden {
		t.Errorf("author /admin/series status=%d mau 403", rec.Code)
	}
	if rec := get("/admin/series", "editor"); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), "SR63 Belajar Go") {
		t.Fatalf("editor /admin/series status=%d", rec.Code)
	}
	if rec := postForm("/admin/series", "author", url.Values{
		"title": {"SR63 Seri Author"}, "language": {"id"},
	}); rec.Code != http.StatusForbidden {
		t.Errorf("author buat seri status=%d mau 403", rec.Code)
	}
	if rec := postForm("/admin/series", "editor", url.Values{
		"title": {"SR63 Seri Editor"}, "slug": {"sr63-seri-editor"},
		"language": {"id"}, "description": {"Dibuat editor."},
	}); rec.Code != http.StatusSeeOther {
		t.Fatalf("editor buat seri status=%d", rec.Code)
	}
	// Form artikel memuat pilihan seri + nomor bagian.
	form := get("/admin/posts/"+strconv.FormatInt(part1, 10)+"/edit", "editor").Body.String()
	mustContain(form, `name="series_id"`, `name="series_order"`, "SR63 Belajar Go")

	// --- Urutan bisa diatur dari admin seri ---
	if rec := postForm("/admin/series/"+strconv.FormatInt(seriesID, 10)+"/order", "editor", url.Values{
		"order_" + strconv.FormatInt(part1, 10): {"3"},
		"order_" + strconv.FormatInt(part3, 10): {"1"},
	}); rec.Code != http.StatusSeeOther {
		t.Fatalf("simpan urutan status=%d", rec.Code)
	}
	archive := get("/seri/sr63-belajar-go/", "").Body.String()
	if strings.Index(archive, "Bagian Tiga") > strings.Index(archive, "Bagian Satu") {
		t.Error("arsip seri tidak mengikuti urutan baru")
	}
	// Kembalikan urutan semula.
	_ = store.SetSeriesOrder(ctx, seriesID, map[int64]int{part1: 1, part3: 3})

	// --- Author menetapkan seri dari editor artikel sendiri ---
	if rec := postForm("/admin/posts/new", "author", url.Values{
		"title": {"SR63 Artikel Author"}, "slug": {"sr63-artikel-author"},
		"content": {"<p>Isi author.</p>"}, "type": {"post"}, "language": {"id"},
		"status": {"draft"}, "author_id": {strconv.FormatInt(authorID, 10)},
		"category_id": {strconv.FormatInt(catID, 10)},
		"series_id":   {strconv.FormatInt(seriesID, 10)}, "series_order": {"5"},
		"translation_of": {"-1"},
	}); rec.Code != http.StatusSeeOther {
		t.Fatalf("author simpan artikel berseri status=%d body=%s", rec.Code, rec.Body.String())
	}
	var authorSeries, authorOrder int64
	if err := db.QueryRowContext(ctx,
		`SELECT ps.series_id, ps.sort_order FROM post_series ps
		 JOIN posts p ON p.id=ps.post_id WHERE p.slug='sr63-artikel-author'`).
		Scan(&authorSeries, &authorOrder); err != nil || authorSeries != seriesID || authorOrder != 5 {
		t.Errorf("seri artikel author=%d order=%d err=%v", authorSeries, authorOrder, err)
	}

	// --- REST API: buat + edit dengan series_slug ---
	adminToken := "jgb_sr63_admin_uji"
	if _, err := store.CreateAPITokenForUser(ctx, "sr63-admin",
		controllers.TokenHash(adminToken), "posts:read,posts:write", adminID); err != nil {
		t.Fatal(err)
	}
	api := func(method, path string, payload map[string]any) (int, map[string]any) {
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Host = "blog.test"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+adminToken)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	code, created := api(http.MethodPost, "/api/v1/posts", map[string]any{
		"title": "SR63 Artikel API", "slug": "sr63-artikel-api",
		"content": "<p>Isi API.</p>", "status": "draft", "language": "id",
		"series_slug": "sr63-belajar-go", "series_order": 6,
	})
	if code != http.StatusCreated {
		t.Fatalf("API buat artikel berseri status=%d resp=%v", code, created)
	}
	apiID := int64(created["id"].(float64))
	if p, _ := store.GetPostAdmin(ctx, apiID); p.SeriesID != seriesID || p.SeriesOrder != 6 {
		t.Errorf("seri artikel API=%d order=%d", p.SeriesID, p.SeriesOrder)
	}
	// series_slug tak dikenal ditolak.
	if code, _ := api(http.MethodPost, "/api/v1/posts", map[string]any{
		"title": "SR63 API Seri Aneh", "content": "<p>x</p>", "status": "draft",
		"series_slug": "sr63-tidak-ada",
	}); code != http.StatusUnprocessableEntity {
		t.Errorf("API series_slug aneh status=%d mau 422", code)
	}
	// Update tanpa field seri: relasi dipertahankan.
	if code, _ := api(http.MethodPut, "/api/v1/posts/"+strconv.FormatInt(apiID, 10),
		map[string]any{"excerpt": "Ringkasan baru"}); code != http.StatusOK {
		t.Fatalf("API update status=%d", code)
	}
	if p, _ := store.GetPostAdmin(ctx, apiID); p.SeriesID != seriesID {
		t.Error("API update tanpa series_slug melepas seri")
	}
	// Update series_slug "" melepas seri; respons memuat series null.
	code, updated := api(http.MethodPut, "/api/v1/posts/"+strconv.FormatInt(apiID, 10),
		map[string]any{"series_slug": ""})
	if code != http.StatusOK {
		t.Fatalf("API lepas seri status=%d", code)
	}
	if p, _ := store.GetPostAdmin(ctx, apiID); p.SeriesID != 0 {
		t.Error("API series_slug kosong tidak melepas seri")
	}
	if data, ok := updated["data"].(map[string]any); !ok || data["series"] != nil {
		t.Errorf("respons API series=%v mau null", updated["data"])
	}
	// Daftar seri API.
	code, list := api(http.MethodGet, "/api/v1/series?lang=id", nil)
	if code != http.StatusOK || !strings.Contains(mustJSON(t, list), "sr63-belajar-go") {
		t.Errorf("API daftar seri status=%d resp=%v", code, list)
	}

	// --- MCP: series_create + posts_create series_slug ---
	mcpToken := "jgb_sr63_mcp_uji"
	if _, err := store.CreateAPITokenForUser(ctx, "sr63-mcp",
		controllers.TokenHash(mcpToken), controllers.NormalizeScopes(controllers.MCPScopeOptions), adminID); err != nil {
		t.Fatal(err)
	}
	tool := func(name string, args map[string]any) map[string]any {
		raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1,
			"method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(raw))
		req.Host = "blog.test"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+mcpToken)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		result, _ := out["result"].(map[string]any)
		if result == nil || result["isError"] == true {
			t.Fatalf("MCP %s gagal: %v", name, out)
		}
		return result["structuredContent"].(map[string]any)
	}
	tool("series_create", map[string]any{
		"title": "SR63 Seri MCP", "slug": "sr63-seri-mcp", "language": "id",
		"description": "Dibuat lewat MCP.",
	})
	mcpCreated := tool("posts_create", map[string]any{
		"title": "SR63 Artikel MCP", "slug": "sr63-artikel-mcp",
		"content": "<p>Isi MCP.</p>", "status": "draft",
		"series_slug": "sr63-seri-mcp", "series_order": 1,
	})["data"].(map[string]any)
	if sr, ok := mcpCreated["series"].(map[string]any); !ok || sr["slug"] != "sr63-seri-mcp" {
		t.Errorf("MCP posts_create series=%v", mcpCreated["series"])
	}
	if !strings.Contains(mustJSON(t, tool("series_list", map[string]any{})), "sr63-seri-mcp") {
		t.Error("MCP series_list tidak memuat seri MCP")
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
