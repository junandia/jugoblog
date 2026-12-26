package htmlsanitize

import (
	"strings"
	"testing"
)

// Blok tutorial kartu #60: semua blok sah harus lolos utuh.
func TestCleanBlokTutorialSah(t *testing.T) {
	in := `<figure class="jb-code" data-lang="go">` +
		`<figcaption class="jb-code-head"><span class="jb-code-lang">Go</span>` +
		`<button type="button" class="jb-copy" data-jb-copy>Salin</button></figcaption>` +
		`<pre><code class="language-go">fmt.Println("halo")</code></pre></figure>` +
		`<aside class="jb-callout jb-callout-info" role="note"><p class="jb-callout-title">Info</p><p>Isi info.</p></aside>` +
		`<aside class="jb-callout jb-callout-peringatan" role="note"><p>Hati-hati.</p></aside>` +
		`<aside class="jb-callout jb-callout-bahaya" role="alert"><p>Bahaya!</p></aside>` +
		`<aside class="jb-callout jb-callout-tips" role="note"><p>Tips hemat.</p></aside>` +
		`<ol class="jb-steps"><li><strong>Langkah satu.</strong></li><li>Langkah dua.</li></ol>` +
		`<div class="jb-table-wrap" tabindex="0" role="region" aria-label="Tabel harga">` +
		`<table class="jb-table"><caption>Harga</caption><thead><tr><th scope="col">Paket</th></tr></thead>` +
		`<tbody><tr><td>Basic</td></tr></tbody></table></div>` +
		`<p class="jb-cta-wrap"><a class="jb-cta" href="https://example.com/mulai/">Mulai Sekarang</a></p>` +
		`<ul class="jb-checklist"><li><input type="checkbox" disabled> <span class="jb-check-text">Siapkan akun</span></li>` +
		`<li><input type="checkbox" disabled checked> <span class="jb-check-text">Sudah beres</span></li></ul>`
	out := Clean(in)
	for _, want := range []string{
		`class="jb-code" data-lang="go"`, `class="jb-code-lang">Go</span>`,
		`<button class="jb-copy" type="button" data-jb-copy="">Salin</button>`,
		`class="language-go"`,
		`jb-callout-info`, `jb-callout-peringatan`, `jb-callout-bahaya`,
		`jb-callout-tips`, `role="alert"`,
		`<ol class="jb-steps">`, `class="jb-table-wrap"`,
		`tabindex="0"`, `aria-label="Tabel harga"`, `<caption>Harga</caption>`,
		`<a class="jb-cta" href="https://example.com/mulai/">Mulai Sekarang</a>`,
		`<input type="checkbox" disabled="">`,
		`<input type="checkbox" checked="" disabled="">`,
		`class="jb-check-text"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("blok sah kehilangan %q:\n%s", want, out)
		}
	}
	// Idempoten: simpan ulang hasil sanitasi tidak berubah.
	if again := Clean(out); again != out {
		t.Errorf("Clean tidak idempoten:\n%s\nvs\n%s", out, again)
	}
}

func TestCleanYouTubeLite(t *testing.T) {
	const id = "dQw4w9WgXcQ"
	cases := map[string]string{
		"figure toolbar": `<figure class="jb-youtube" data-youtube-id="` + id + `">` +
			`<button type="button" class="jb-yt-play" data-jb-youtube="` + id + `" aria-label="Putar">` +
			`<img class="jb-yt-thumb" src="https://i.ytimg.com/vi/` + id + `/hqdefault.jpg" alt="" loading="lazy" width="480" height="360">` +
			`<span class="jb-yt-icon" aria-hidden="true"></span></button>` +
			`<figcaption>Video panduan</figcaption></figure>`,
		"iframe lama":    `<iframe src="https://www.youtube-nocookie.com/embed/` + id + `" width="560" height="315" allowfullscreen></iframe>`,
		"iframe youtube": `<iframe src="https://www.youtube.com/embed/` + id + `?rel=0"></iframe>`,
		"data-id saja":   `<figure class="jb-youtube" data-youtube-id="` + id + `"></figure>`,
	}
	for name, in := range cases {
		out := Clean(in)
		for _, want := range []string{
			`<figure class="jb-youtube" data-youtube-id="` + id + `">`,
			`data-jb-youtube="` + id + `"`,
			`src="https://i.ytimg.com/vi/` + id + `/hqdefault.jpg"`,
			`class="jb-yt-icon"`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: kehilangan %q:\n%s", name, want, out)
			}
		}
		if strings.Contains(out, "<iframe") {
			t.Errorf("%s: iframe tidak boleh ada sebelum klik:\n%s", name, out)
		}
		if again := Clean(out); again != out {
			t.Errorf("%s: tidak idempoten:\n%s\nvs\n%s", name, out, again)
		}
	}
	out := Clean(cases["figure toolbar"])
	if !strings.Contains(out, "<figcaption>Video panduan</figcaption>") ||
		!strings.Contains(out, `aria-label="Putar video YouTube: Video panduan"`) {
		t.Errorf("figcaption/label hilang: %s", out)
	}
}

func TestCleanYouTubeTidakValidDitolak(t *testing.T) {
	cases := []string{
		`<figure class="jb-youtube" data-youtube-id="pendek"></figure>`,
		`<figure class="jb-youtube" data-youtube-id="dQw4w9WgXcQ!"></figure>`,     // 12 char + simbol
		`<figure class="jb-youtube" data-youtube-id="../../etc/passwd"></figure>`, // traversal
		`<figure class="jb-youtube" data-youtube-id="dQw4w9WgXc"></figure>`,       // 10 char
		`<iframe src="https://www.youtube.com/embed/abc123"></iframe>`,            // ID pendek
		`<iframe src="https://www.youtube.com/embed/dQw4w9WgXcQ/ekstra"></iframe>`,
		`<iframe src="https://jahat.example/embed/dQw4w9WgXcQ"></iframe>`,
		`<iframe src="http://www.youtube.com/embed/dQw4w9WgXcQ"></iframe>`, // bukan HTTPS
		`<button type="button" class="jb-yt-play" data-jb-youtube="xss">Putar</button>`,
		`<img class="jb-yt-thumb" src="https://jahat.example/vi/dQw4w9WgXcQ/hqdefault.jpg">`,
	}
	for _, in := range cases {
		out := Clean(in)
		for _, banned := range []string{"<iframe", "jb-youtube", "jb-yt-play",
			"jahat.example", "etc/passwd", "dQw4w9WgXcQ/ekstra"} {
			if strings.Contains(out, banned) {
				t.Errorf("Clean(%q) masih mengandung %q: %s", in, banned, out)
			}
		}
	}
	// Vimeo numerik tetap boleh (perilaku lama), non-numerik ditolak.
	if out := Clean(`<iframe src="https://player.vimeo.com/video/123456"></iframe>`); !strings.Contains(out, "player.vimeo.com/video/123456") {
		t.Errorf("embed Vimeo sah hilang: %s", out)
	}
	if out := Clean(`<iframe src="https://player.vimeo.com/video/abc"></iframe>`); strings.Contains(out, "vimeo") {
		t.Errorf("embed Vimeo non-numerik harus ditolak: %s", out)
	}
}

func TestCleanCTAHref(t *testing.T) {
	sah := []string{
		"https://example.com/mulai/", "http://example.com/",
		"/panduan/", "#daftar", "panduan/", "mailto:halo@example.com",
		"tel:+6281234567890",
	}
	for _, href := range sah {
		out := Clean(`<a class="jb-cta" href="` + href + `">Klik</a>`)
		if !strings.Contains(out, `href="`+href+`"`) {
			t.Errorf("CTA sah %q ditolak: %s", href, out)
		}
	}
	jahat := []string{
		"javascript:alert(1)", "JaVaScRiPt:alert(1)", "data:text/html,<script>",
		"//jahat.example/phishing", `\/\jahat.example`, "vbscript:msgbox(1)",
		"file:///etc/passwd", "ftp://example.com/file",
	}
	for _, href := range jahat {
		out := Clean(`<a class="jb-cta" href="` + href + `">Klik</a>`)
		if strings.Contains(out, "href=") {
			t.Errorf("CTA jahat %q masih punya href: %s", href, out)
		}
		if !strings.Contains(out, "Klik") {
			t.Errorf("teks CTA hilang untuk %q: %s", href, out)
		}
	}
	// CTA tab baru tetap dapat rel pengaman.
	out := Clean(`<a class="jb-cta" href="https://example.com/" target="_blank">Klik</a>`)
	if !strings.Contains(out, `rel="noopener noreferrer"`) {
		t.Errorf("CTA _blank tanpa rel pengaman: %s", out)
	}
}

func TestCleanXSSDiDalamBlok(t *testing.T) {
	in := `<figure class="jb-code" data-lang="go" onclick="alert(1)">` +
		`<figcaption class="jb-code-head"><span class="jb-code-lang">Go</span>` +
		`<button type="submit" class="jb-copy" data-jb-copy onclick="alert(2)">Salin</button></figcaption>` +
		`<pre><code class="language-go">&lt;script&gt;alert(3)&lt;/script&gt;</code></pre>` +
		`<script>alert(4)</script></figure>` +
		`<aside class="jb-callout jb-callout-info" style="background:url(javascript:alert(5))">` +
		`<p onmouseover="alert(6)">Info</p><img src="x" onerror="alert(7)"></aside>` +
		`<ul class="jb-checklist"><li><input type="checkbox" checked onclick="alert(8)">Item</li>` +
		`<li><input type="text" value="jahat">Bukan checkbox</li></ul>` +
		`<button class="btn btn-primary" formaction="https://jahat.example">Kirim</button>` +
		`<div class="jb-table-wrap" data-evil="1" tabindex="5"><table class="jb-table">` +
		`<tbody><tr><td colspan="999">x</td></tr></tbody></table></div>`
	out := Clean(in)
	for _, banned := range []string{"<script", "onclick", "onerror", "onmouseover",
		"alert(4)", "alert(5)", "javascript:", "formaction", "jahat.example",
		`type="text"`, `type="submit"`, "data-evil", `tabindex="5"`,
		`colspan="999"`, "btn-primary"} {
		if strings.Contains(out, banned) {
			t.Errorf("hasil masih mengandung %q:\n%s", banned, out)
		}
	}
	// Isi sah blok tetap ada; kode berisi teks <script> tetap teks.
	for _, want := range []string{"jb-code", "jb-copy", "&lt;script&gt;alert(3)",
		"jb-callout-info", `type="checkbox"`, "Item", "jb-table"} {
		if !strings.Contains(out, want) {
			t.Errorf("isi sah kehilangan %q:\n%s", want, out)
		}
	}
	// Checkbox penulis dipaksa disabled walau tidak ditulis.
	if !strings.Contains(out, `disabled=""`) {
		t.Errorf("checkbox checklist harus dipaksa disabled: %s", out)
	}
}

func TestCleanClassDanDataTerbatas(t *testing.T) {
	out := Clean(`<p class="jb-callout share-btn card theme-gelap" id="ok-1" data-acak="x">teks</p>` +
		`<p class="aligncenter size-large wp-image-42 language-php">lama</p>` +
		`<h2 id="judul jelek!">Judul</h2>`)
	if !strings.Contains(out, `class="jb-callout"`) {
		t.Errorf("class non-jb harus dibuang: %s", out)
	}
	if !strings.Contains(out, `class="aligncenter size-large wp-image-42 language-php"`) {
		t.Errorf("class legacy/language harus dipertahankan: %s", out)
	}
	if strings.Contains(out, "data-acak") || strings.Contains(out, "judul jelek") {
		t.Errorf("data-*/id bebas harus dibuang: %s", out)
	}
	// HTML kustom admin: class token bebas tetap boleh, XSS tetap dibuang.
	custom := CleanCustom(`<div class="promo-banner besar" onclick="alert(1)"><script>alert(2)</script>Promo</div>`)
	if !strings.Contains(custom, `class="promo-banner besar"`) ||
		strings.Contains(custom, "onclick") || strings.Contains(custom, "<script") {
		t.Errorf("CleanCustom salah: %s", custom)
	}
}

// Artikel lama tanpa blok: hasil sanitasi sama seperti sebelum #60
// untuk markup artikel biasa (regression).
func TestCleanArtikelLamaSama(t *testing.T) {
	in := `<h2 id="bab-1">Judul Bab</h2><p>Paragraf <strong>penting</strong> ` +
		`dan <a href="/artikel-lain/">tautan internal</a>.</p>` +
		`<pre><code class="language-go">fmt.Println("lama")</code></pre>` +
		`<table><thead><tr><th scope="col">A</th></tr></thead>` +
		`<tbody><tr><td>1</td></tr></tbody></table>` +
		`<blockquote><p>Kutipan lama.</p></blockquote>` +
		`<ul><li>satu</li><li>dua</li></ul>`
	want := `<h2 id="bab-1">Judul Bab</h2><p>Paragraf <strong>penting</strong> ` +
		`dan <a href="/artikel-lain/">tautan internal</a>.</p>` +
		`<pre><code class="language-go">fmt.Println(&#34;lama&#34;)</code></pre>` +
		`<table><thead><tr><th scope="col">A</th></tr></thead>` +
		`<tbody><tr><td>1</td></tr></tbody></table>` +
		`<blockquote><p>Kutipan lama.</p></blockquote>` +
		`<ul><li>satu</li><li>dua</li></ul>`
	if out := Clean(in); out != want {
		t.Errorf("artikel lama berubah:\ndapat: %s\nmau:   %s", out, want)
	}
}
