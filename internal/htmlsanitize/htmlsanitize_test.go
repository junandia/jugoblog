package htmlsanitize

import (
	"strings"
	"testing"
)

// Payload persis temuan A1 pentest 19 Des 2026 harus netral.
func TestCleanNetralkanPayloadPentestA1(t *testing.T) {
	in := `<p>halo</p><script>alert(1)</script>` +
		`<img src="x" onerror="alert(2)">` +
		`<a href="javascript:alert(3)">klik</a>`
	out := Clean(in)
	for _, banned := range []string{"<script", "onerror", "javascript:", "alert(1)"} {
		if strings.Contains(out, banned) {
			t.Errorf("hasil masih mengandung %q: %s", banned, out)
		}
	}
	if !strings.Contains(out, "<p>halo</p>") || !strings.Contains(out, "klik") {
		t.Errorf("konten sah hilang: %s", out)
	}
}

func TestCleanVarianXSS(t *testing.T) {
	cases := []string{
		`<svg onload=alert(1)>`,
		`<body onload=alert(1)>teks`,
		`<a href="JaVaScRiPt:alert(1)">x</a>`,
		"<a href=\"java\tscript:alert(1)\">x</a>",
		`<a href="vbscript:msgbox(1)">x</a>`,
		`<a href="data:text/html,<script>alert(1)</script>">x</a>`,
		`<iframe src="https://jahat.example/x"></iframe>`,
		`<iframe srcdoc="<script>alert(1)</script>"></iframe>`,
		`<form action="https://jahat.example"><input type=submit></form>`,
		`<p style="xss:expression(alert(1))">teks</p>`,
		`<img src="data:image/svg+xml,<svg onload=alert(1)>">`,
		`<details open ontoggle="alert(1)">teks</details>`,
		`<math><mi//xlink:href="data:x,<script>alert(4)</script>">`,
	}
	for _, in := range cases {
		out := Clean(in)
		lower := strings.ToLower(out)
		for _, banned := range []string{"<script", "<svg", "<form", "<math",
			"onload", "ontoggle", "javascript:", "vbscript:", "srcdoc",
			"data:text/html", "data:image/svg", "jahat.example", "expression("} {
			if strings.Contains(lower, banned) {
				t.Errorf("Clean(%q) masih mengandung %q: %s", in, banned, out)
			}
		}
	}
}

func TestCleanPertahankanArtikelBiasa(t *testing.T) {
	in := `<h2 id="bab-1">Judul</h2><p>Isi <strong>penting</strong> dan ` +
		`<a href="https://example.com/artikel/" target="_blank">tautan</a> ` +
		`<a href="/artikel-lain/">internal</a> <a href="mailto:a@example.com">email</a></p>` +
		`<figure><img src="/uploads/2026/12/foto.jpg" alt="Foto" width="800" height="450" loading="lazy">` +
		`<figcaption>Keterangan</figcaption></figure>` +
		`<ul><li>satu</li><li>dua</li></ul>` +
		`<table><thead><tr><th scope="col">A</th></tr></thead>` +
		`<tbody><tr><td colspan="2">1</td></tr></tbody></table>` +
		`<pre><code class="language-go">fmt.Println("halo")</code></pre>` +
		`<blockquote cite="https://example.com/sumber"><p>Kutipan</p></blockquote>`
	out := Clean(in)
	for _, want := range []string{
		`<h2 id="bab-1">Judul</h2>`, "<strong>penting</strong>",
		`href="https://example.com/artikel/"`, `target="_blank"`,
		`rel="noopener noreferrer"`, `href="/artikel-lain/"`,
		`href="mailto:a@example.com"`,
		`src="/uploads/2026/12/foto.jpg"`, `alt="Foto"`, `loading="lazy"`,
		"<figcaption>Keterangan</figcaption>", "<li>satu</li>",
		`scope="col"`, `colspan="2"`, `class="language-go"`,
		`cite="https://example.com/sumber"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("hasil kehilangan %q:\n%s", want, out)
		}
	}
}

func TestCleanEmbedVideoSah(t *testing.T) {
	// Kartu #60: embed YouTube menjadi blok lite (thumbnail + tombol),
	// iframe youtube-nocookie dibuat JS hanya setelah klik.
	out := Clean(`<iframe src="https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ" width="560" height="315" allowfullscreen></iframe>`)
	if !strings.Contains(out, `class="jb-youtube"`) ||
		!strings.Contains(out, "i.ytimg.com/vi/dQw4w9WgXcQ/hqdefault.jpg") ||
		strings.Contains(out, "<iframe") {
		t.Errorf("embed YouTube sah harus menjadi blok lite tanpa iframe: %s", out)
	}
	// Embed Vimeo tetap iframe tersandbox seperti sebelumnya.
	out = Clean(`<iframe src="https://player.vimeo.com/video/123456" allowfullscreen></iframe>`)
	if !strings.Contains(out, "player.vimeo.com/video/123456") ||
		!strings.Contains(out, "sandbox=") {
		t.Errorf("embed Vimeo sah harus dipertahankan dengan sandbox: %s", out)
	}
}

func TestCleanTeksDanEntitas(t *testing.T) {
	out := Clean(`<p>5 &lt; 6 &amp; 7 &gt; 2 — "kutip"</p><!-- komentar -->`)
	if !strings.Contains(out, "5 &lt; 6 &amp; 7 &gt; 2") {
		t.Errorf("entitas rusak: %s", out)
	}
	if strings.Contains(out, "komentar") {
		t.Errorf("komentar HTML harus dibuang: %s", out)
	}
	if Clean("") != "" || Clean("   ") != "   " {
		t.Error("input kosong harus apa adanya")
	}
}
