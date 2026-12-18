package models

import (
	"strings"
	"testing"
)

func TestSearchTokensPanjangPendek(t *testing.T) {
	long, short := searchTokens("Go lang di JuGoBlog, go!")
	if strings.Join(long, ",") != "lang,jugoblog" {
		t.Errorf("long=%v", long)
	}
	if strings.Join(short, ",") != "go,di" {
		t.Errorf("short=%v", short)
	}
}

func TestSearchWhereFallbackKataPendek(t *testing.T) {
	// Hanya kata 2 huruf: murni LIKE, tanpa MATCH (token <3 tidak
	// masuk indeks full-text MariaDB).
	where, args, relevance, _ := searchWhere("go")
	if strings.Contains(where, "MATCH") || strings.Contains(relevance, "MATCH") {
		t.Errorf("kata pendek tidak boleh MATCH: %s / %s", where, relevance)
	}
	if !strings.Contains(where, "LIKE") || len(args) != 3 {
		t.Errorf("fallback LIKE salah: %s args=%v", where, args)
	}
	// Kata panjang: MATCH natural language + cadangan frasa LIKE
	// (stopword/substring tetap ketemu).
	where, _, relevance, relArgs := searchWhere("jugoblog")
	if !strings.Contains(where, "MATCH(p.title, p.excerpt, p.content) AGAINST (? IN NATURAL LANGUAGE MODE)") {
		t.Errorf("full-text hilang: %s", where)
	}
	if !strings.Contains(where, "OR (p.title LIKE ?") {
		t.Errorf("cadangan LIKE hilang: %s", where)
	}
	if len(relArgs) != 1 || relArgs[0] != "jugoblog" || !strings.Contains(relevance, "MATCH") {
		t.Errorf("relevansi salah: %s %v", relevance, relArgs)
	}
	// Campuran: token pendek jadi syarat LIKE tambahan di jalur MATCH.
	where, _, _, _ = searchWhere("go jugoblog")
	if !strings.Contains(where, "MATCH") || strings.Count(where, "LIKE ?") != 6 {
		t.Errorf("campuran pendek+panjang salah: %s", where)
	}
	// Operator boolean tidak diistimewakan di natural mode; tokennya
	// bersih dari simbol.
	long, _ := searchTokens(`+jugoblog -cms "golang"`)
	if strings.Join(long, " ") != "jugoblog cms golang" {
		t.Errorf("token operator: %v", long)
	}
}

func TestSearchSnippetHighlightDanEscapeXSS(t *testing.T) {
	p := Post{
		Title:       "Judul",
		ContentHTML: `<p>Belajar <script>alert("jugoblog")</script> JuGoBlog itu &lt;b&gt;seru&lt;/b&gt; sekali.</p>`,
	}
	snip := SearchSnippet(p, "jugoblog")
	if !strings.Contains(snip, "<mark>JuGoBlog</mark>") {
		t.Errorf("highlight hilang: %s", snip)
	}
	if strings.Contains(snip, "<script>") || strings.Contains(snip, "<b>seru</b>") {
		t.Errorf("markup mentah lolos (XSS): %s", snip)
	}
	if !strings.Contains(snip, "&lt;b&gt;") {
		t.Errorf("teks harus ter-escape: %s", snip)
	}
	// Query berisi markup tidak boleh menyisipkan tag selain mark.
	snip = SearchSnippet(Post{ContentHTML: "<p>isi artikel biasa</p>"}, "<img src=x>")
	if strings.Contains(snip, "<img") {
		t.Errorf("query XSS lolos: %s", snip)
	}
}

func TestSearchSnippetJendelaSekitarKecocokan(t *testing.T) {
	long := strings.Repeat("kata pengisi yang panjang sekali ", 30) +
		"targetkata di sini " + strings.Repeat("penutup lainnya ", 30)
	snip := SearchSnippet(Post{ContentHTML: "<p>" + long + "</p>"}, "targetkata")
	if !strings.Contains(snip, "<mark>targetkata</mark>") {
		t.Fatalf("target tidak ter-highlight: %s", snip)
	}
	if !strings.HasPrefix(snip, "… ") || !strings.HasSuffix(snip, " …") {
		t.Errorf("elipsis jendela hilang: %s", snip)
	}
	if len([]rune(snip)) > 260 {
		t.Errorf("snippet kepanjangan: %d rune", len([]rune(snip)))
	}
}
