package controllers_test

import (
	"context"
	"io"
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

// Integrasi kartu #60 Blok Tutorial: artikel berisi semua blok dibuat
// lewat jalur simpan editor nyata (POST /admin/posts/new), tampil di
// frontend semua tema dengan CSS/JS self-host, YouTube lite tanpa
// iframe sebelum klik, XSS di dalam blok dibersihkan, dan artikel
// lama tanpa blok tampil sama. Gate JUGOBLOG_TEST_BLOCKS60=1, DB test.
func TestTutorialBlocks60Integration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_BLOCKS60") != "1" {
		t.Skip("JUGOBLOG_TEST_BLOCKS60 != 1")
	}
	cfg := config.Load()
	if !strings.Contains(cfg.DBName, "test") {
		t.Fatalf("DB_NAME %q tidak mengandung 'test'", cfg.DBName)
	}
	cfg.UploadDir = t.TempDir()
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
	exec(`DELETE FROM posts WHERE slug LIKE 'b60-%'`)
	exec(`DELETE FROM media WHERE file_name LIKE 'b60-%'`)
	exec(`DELETE FROM users WHERE username LIKE 'b60%'`)
	hash, _ := bcrypt.GenerateFromPassword([]byte("password-uji-123"), bcrypt.MinCost)
	adminID := exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role,is_active)
		VALUES ('b60admin','b60admin@test.local',?,'Admin B60','b60admin','admin',1)`, string(hash))
	// Featured image untuk gerbang pra-terbit SEO (#61): artikel
	// blok diterbitkan lewat editor nyata, jadi harus lolos
	// checklist SEO seperti artikel sungguhan.
	mediaID := exec(`INSERT INTO media (file_name,file_path,mime_type,file_size,alt_text,uploaded_by)
		VALUES ('b60-featured.jpg','/uploads/b60-featured.jpg','image/jpeg',10,'Thumbnail blok tutorial',?)`, adminID)
	store := models.NewStore(db)
	sid := strings.Repeat("e", 64)
	exec(`DELETE FROM sessions WHERE id=?`, sid)
	if err := store.CreateSession(ctx, sid, adminID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	_ = store.SetSettings(ctx, map[string]string{
		"theme": "berita", "theme_accent": "", "installed_at": "2026-12-19",
	})
	vw, err := views.New()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(routes.New(controllers.NewApp(vw, store, cfg)))
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	do := func(method, path string, form url.Values, auth bool) (int, string) {
		var body io.Reader
		if form != nil {
			body = strings.NewReader(form.Encode())
		}
		req, _ := http.NewRequest(method, srv.URL+path, body)
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if auth {
			req.AddCookie(&http.Cookie{Name: "jugoblog_session", Value: sid})
		}
		req.AddCookie(&http.Cookie{Name: "jugoblog_csrf", Value: "token-uji"})
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	// savePost menerbitkan lewat editor nyata; sejak gerbang
	// pra-terbit #61 konten blok dibungkus isi SEO sehat (±800
	// kata, frasa kunci, meta, featured image, internal link)
	// agar lolos checklist seperti artikel sungguhan.
	savePost := func(slug, title, content string) {
		seo := map[string][3]string{ // slug -> frasa kunci, meta title, meta description
			"b60-blok-tutorial": {"blok tutorial",
				"Blok Tutorial JuGoBlog Lengkap untuk Pemula",
				"Blok tutorial JuGoBlog membantu penulis menyisipkan kode, callout, langkah, tabel, dan checklist dengan rapi tanpa plugin tambahan."},
			"b60-artikel-lama": {"artikel lama",
				"Artikel Lama JuGoBlog Tetap Tampil Seperti Biasa",
				"Artikel lama JuGoBlog tetap tampil seperti biasa tanpa markup blok baru, sehingga konten lama aman dibaca pengunjung setiap hari."},
		}[slug]
		intro := seo[0] + " ini dibahas tuntas untuk pembaca JuGoBlog."
		intro = strings.ToUpper(intro[:1]) + intro[1:]
		form := url.Values{
			"csrf": {"token-uji"}, "title": {title}, "slug": {slug},
			"excerpt": {"Ringkasan " + title},
			"content": {ed61SEOContent(intro) + content},
			"type":    {"post"}, "language": {"id"}, "status": {"published"},
			"author_id":   {strconv.FormatInt(adminID, 10)},
			"category_id": {"0"}, "translation_of": {"-1"},
			"meta_title":        {seo[1]},
			"meta_description":  {seo[2]},
			"focus_keyword":     {seo[0]},
			"featured_media_id": {strconv.FormatInt(mediaID, 10)},
			"featured_alt":      {"Thumbnail blok tutorial"},
		}
		if code, body := do("POST", "/admin/posts/new", form, true); code != http.StatusSeeOther {
			t.Fatalf("simpan %s = %d: %.400s", slug, code, body)
		}
	}

	// Editor memuat tombol sisip tiap blok + pratinjau.
	code, editor := do("GET", "/admin/posts/new", nil, true)
	if code != http.StatusOK {
		t.Fatalf("editor = %d", code)
	}
	for _, want := range []string{
		`data-jb-block="code"`, `data-jb-block="info"`,
		`data-jb-block="peringatan"`, `data-jb-block="bahaya"`,
		`data-jb-block="tips"`, `data-jb-block="steps"`,
		`data-jb-block="table"`, `data-jb-block="checklist"`,
		`data-jb-block="cta"`, `data-jb-block="youtube"`,
		`id="jb-preview"`, `id="jb-preview-theme"`, "/static/css/blocks.css",
	} {
		if !strings.Contains(editor, want) {
			t.Errorf("editor kehilangan %q", want)
		}
	}

	const ytID = "dQw4w9WgXcQ"
	content := `<p>Pembuka tutorial.</p>` +
		`<figure class="jb-code" data-lang="go" onclick="alert('xss-code')">` +
		`<figcaption class="jb-code-head"><span class="jb-code-lang">Go</span>` +
		`<button type="button" class="jb-copy" data-jb-copy>Salin</button></figcaption>` +
		`<pre><code class="language-go">package main // halo` + "\n" +
		`func main() { println("halo") }</code></pre><script>alert('xss-script')</script></figure>` +
		`<aside class="jb-callout jb-callout-info" role="note"><p class="jb-callout-title">Info</p><p>Isi info.</p></aside>` +
		`<aside class="jb-callout jb-callout-peringatan" role="note"><p onmouseover="alert('xss-hover')">Hati-hati.</p></aside>` +
		`<aside class="jb-callout jb-callout-bahaya" role="alert"><p>Jangan hapus data.</p></aside>` +
		`<aside class="jb-callout jb-callout-tips" role="note"><p>Tips cepat.</p></aside>` +
		`<ol class="jb-steps"><li><strong>Langkah satu.</strong></li><li>Langkah dua.</li></ol>` +
		`<div class="jb-table-wrap" tabindex="0" role="region" aria-label="Tabel harga">` +
		`<table class="jb-table"><caption>Harga</caption><thead><tr><th scope="col">Paket</th><th scope="col">Harga</th></tr></thead>` +
		`<tbody><tr><td>Basic</td><td>Rp69.000</td></tr></tbody></table></div>` +
		`<ul class="jb-checklist"><li><input type="checkbox" disabled> <span class="jb-check-text">Siapkan akun</span></li>` +
		`<li><input type="checkbox" disabled checked> <span class="jb-check-text">Sudah beres</span></li></ul>` +
		`<p class="jb-cta-wrap"><a class="jb-cta" href="https://example.com/mulai/">Mulai Sekarang</a> ` +
		`<a class="jb-cta jb-cta-secondary" href="javascript:alert('xss-cta')">CTA Jahat</a></p>` +
		`<figure class="jb-youtube" data-youtube-id="` + ytID + `">` +
		`<button type="button" class="jb-yt-play" data-jb-youtube="` + ytID + `" aria-label="Putar video YouTube">` +
		`<img class="jb-yt-thumb" src="https://i.ytimg.com/vi/` + ytID + `/hqdefault.jpg" alt="" loading="lazy" width="480" height="360">` +
		`<span class="jb-yt-icon" aria-hidden="true"></span></button>` +
		`<figcaption>Video panduan</figcaption></figure>` +
		`<figure class="jb-youtube" data-youtube-id="tidak-valid!!"><p>embed jahat</p></figure>` +
		`<iframe src="https://jahat.example/embed/` + ytID + `"></iframe>`
	savePost("b60-blok-tutorial", "Blok Tutorial B60", content)

	// Tampil benar di semua tema.
	for _, theme := range []string{"berita", "minimal", "gelap", "majalah"} {
		// Ganti tema lewat endpoint admin nyata (sekalian membuktikan
		// cache halaman publik ikut dibersihkan).
		form := url.Values{"csrf": {"token-uji"}, "theme": {theme}, "accent": {""}}
		if code, body := do("POST", "/admin/sites/theme", form, true); code != http.StatusSeeOther {
			t.Fatalf("ganti tema %s = %d: %.300s", theme, code, body)
		}
		code, page := do("GET", "/b60-blok-tutorial/", nil, false)
		if code != http.StatusOK {
			t.Fatalf("tema %s: artikel = %d", theme, code)
		}
		for _, want := range []string{
			`class="theme-` + theme + `"`, "/static/css/blocks.css",
			`class="jb-code" data-lang="go"`, `class="jb-code-lang">Go</span>`,
			`class="jb-copy"`, ">Salin</button>", `class="language-go"`,
			"jb-callout-info", "jb-callout-peringatan", "jb-callout-bahaya",
			"jb-callout-tips", `<ol class="jb-steps">`,
			`class="jb-table-wrap"`, `class="jb-table"`, "<caption>Harga</caption>",
			`class="jb-checklist"`, `type="checkbox"`,
			`<a class="jb-cta" href="https://example.com/mulai/">Mulai Sekarang</a>`,
			`class="jb-youtube" data-youtube-id="` + ytID + `"`,
			"i.ytimg.com/vi/" + ytID + "/hqdefault.jpg",
			"<figcaption>Video panduan</figcaption>",
		} {
			if !strings.Contains(page, want) {
				t.Errorf("tema %s: halaman kehilangan %q", theme, want)
			}
		}
		// YouTube lite: thumbnail ada, iframe TIDAK ada sebelum klik.
		if strings.Contains(page, "<iframe") {
			t.Errorf("tema %s: iframe muncul sebelum klik", theme)
		}
		for _, banned := range []string{
			"xss-code", "xss-script", "xss-hover", "xss-cta", "onclick",
			"onmouseover", "javascript:", "jahat.example", "embed jahat",
			"tidak-valid",
		} {
			if strings.Contains(page, banned) {
				t.Errorf("tema %s: payload %q lolos ke frontend", theme, banned)
			}
		}
	}
	if code, _ := do("POST", "/admin/sites/theme", url.Values{
		"csrf": {"token-uji"}, "theme": {"berita"}, "accent": {""}}, true); code != http.StatusSeeOther {
		t.Fatalf("reset tema = %d", code)
	}

	// Aset self-host: CSS semua tema + mobile, JS salin/YouTube/highlight.
	code, css := do("GET", "/static/css/blocks.css", nil, false)
	if code != http.StatusOK {
		t.Fatalf("blocks.css = %d", code)
	}
	for _, want := range []string{
		".jb-code", ".jb-copy", ".jb-tok-kw", ".jb-callout-info",
		".jb-callout-peringatan", ".jb-callout-bahaya", ".jb-callout-tips",
		".jb-steps", ".jb-table-wrap", ".jb-cta", ".jb-checklist",
		".jb-youtube", ".jb-yt-play",
		".theme-minimal .jb-", ".theme-gelap .jb-", ".theme-majalah .jb-",
		"@media (max-width: 640px)", "overflow-x: auto",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("blocks.css kehilangan %q", want)
		}
	}
	if strings.Contains(css, "http://") || strings.Contains(css, "https://") {
		t.Error("blocks.css tidak boleh memuat sumber eksternal (CDN)")
	}
	code, js := do("GET", "/static/js/app.js", nil, false)
	if code != http.StatusOK {
		t.Fatalf("app.js = %d", code)
	}
	for _, want := range []string{
		".jb-code", "jb-copy", "navigator.clipboard",
		"youtube-nocookie.com/embed/", `^[A-Za-z0-9_-]{11}$`,
		".jb-checklist", "jb-tok-kw", "textContent",
	} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js kehilangan %q", want)
		}
	}
	if strings.Contains(js, "autoplay=") || strings.Contains(js, "autoplay:") {
		t.Error("YouTube lite tidak boleh autoplay")
	}
	code, adminJS := do("GET", "/static/js/admin.js", nil, false)
	if code != http.StatusOK {
		t.Fatalf("admin.js = %d", code)
	}
	for _, want := range []string{
		"data-jb-block", "jb-code", "jb-callout-", "jb-steps",
		"jb-table-wrap", "jb-checklist", "jb-cta", "jb-youtube",
		"jb-preview",
	} {
		if !strings.Contains(adminJS, want) {
			t.Errorf("admin.js kehilangan template %q", want)
		}
	}

	// Artikel lama tanpa blok tampil sama (tanpa markup jb-*).
	savePost("b60-artikel-lama", "Artikel Lama B60",
		`<h2>Judul Bab</h2><p>Paragraf lama dengan <strong>penekanan</strong> `+
			`dan <a href="/b60-blok-tutorial/">tautan</a>.</p>`+
			`<pre><code class="language-go">fmt.Println("lama")</code></pre>`+
			`<ul><li>satu</li><li>dua</li></ul>`)
	code, old := do("GET", "/b60-artikel-lama/", nil, false)
	if code != http.StatusOK {
		t.Fatalf("artikel lama = %d", code)
	}
	for _, want := range []string{
		"Paragraf lama dengan <strong>penekanan</strong>",
		`<a href="/b60-blok-tutorial/">tautan</a>`,
		`class="language-go"`, "<li>satu</li>",
	} {
		if !strings.Contains(old, want) {
			t.Errorf("artikel lama kehilangan %q", want)
		}
	}
	if strings.Contains(old, `class="jb-`) {
		t.Error("artikel lama tidak boleh mendapat markup blok jb-*")
	}
}
