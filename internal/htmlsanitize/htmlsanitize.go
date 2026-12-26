// Package htmlsanitize membersihkan HTML isi artikel dengan allowlist.
//
// Latar: temuan pentest terautentikasi 19 Desember 2026 (A1) — HTML
// editor tersimpan dan tampil apa adanya, sehingga <script>, atribut
// onerror, dan tautan javascript: dari akun penulis mana pun berjalan
// di browser pengunjung/admin (stored XSS). Paket ini membuang semua
// tag/atribut di luar allowlist artikel biasa, jadi HTML mentah tidak
// lagi menjadi fitur: penulis (admin maupun author) hanya bisa memakai
// markup artikel yang aman.
package htmlsanitize

import (
	"net/url"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// tagBoleh adalah tag artikel yang dipertahankan. Tag di luar daftar
// ini dibuang; isi teksnya tetap dipertahankan kecuali untuk
// tagBuangIsi (script/style/dsb. yang isinya bukan konten artikel).
var tagBoleh = map[string]bool{
	"a": true, "abbr": true, "article": true, "aside": true, "b": true,
	"blockquote": true, "br": true, "caption": true, "cite": true,
	"code": true, "dd": true, "del": true, "details": true, "div": true,
	"dl": true, "dt": true, "em": true, "figcaption": true,
	"figure": true, "h2": true, "h3": true, "h4": true, "h5": true,
	"h6": true, "hr": true, "i": true, "iframe": true, "img": true,
	"ins": true, "kbd": true, "li": true, "mark": true, "ol": true,
	"p": true, "pre": true, "q": true, "s": true, "section": true,
	"small": true, "span": true, "strong": true, "sub": true,
	"summary": true, "sup": true, "table": true, "tbody": true,
	"td": true, "tfoot": true, "th": true, "thead": true, "time": true, "tr": true,
	"u": true, "ul": true,
}

// tagBuangIsi dibuang beserta seluruh isinya: isinya kode/markup aktif,
// bukan teks artikel.
var tagBuangIsi = map[string]bool{
	"script": true, "style": true, "object": true, "embed": true,
	"form": true, "input": true, "button": true, "select": true,
	"textarea": true, "link": true, "meta": true, "base": true,
	"title": true, "noscript": true, "template": true, "svg": true,
	"math": true, "video": true, "audio": true, "source": true,
	"canvas": true,
}

// atributBoleh per tag; "*" berlaku untuk semua tag yang boleh.
// Atribut event (on*), style, dan srcdoc tidak pernah boleh.
var atributBoleh = map[string]map[string]bool{
	"*":          {"class": true, "id": true, "title": true, "lang": true, "dir": true},
	"a":          {"href": true, "target": true, "rel": true},
	"img":        {"src": true, "alt": true, "width": true, "height": true, "loading": true, "decoding": true, "srcset": true, "sizes": true},
	"iframe":     {"src": true, "width": true, "height": true, "loading": true, "allowfullscreen": true},
	"td":         {"colspan": true, "rowspan": true},
	"th":         {"colspan": true, "rowspan": true, "scope": true},
	"ol":         {"start": true, "type": true},
	"li":         {"value": true},
	"blockquote": {"cite": true},
	"q":          {"cite": true},
	"del":        {"cite": true, "datetime": true},
	"ins":        {"cite": true, "datetime": true},
	"time":       {"datetime": true},
}

// Clean membersihkan fragmen HTML artikel dan mengembalikan HTML aman.
// Input yang gagal di-parse dikembalikan sebagai teks ter-escape penuh
// (tidak pernah HTML mentah).
func Clean(s string) string {
	if strings.TrimSpace(s) == "" {
		return s
	}
	nodes, err := html.ParseFragment(strings.NewReader(s), &html.Node{Type: html.ElementNode, DataAtom: atom.Body, Data: "body"})
	if err != nil {
		return html.EscapeString(s)
	}
	var b strings.Builder
	for _, n := range nodes {
		render(&b, n)
	}
	return b.String()
}

func render(b *strings.Builder, n *html.Node) {
	switch n.Type {
	case html.TextNode:
		b.WriteString(html.EscapeString(n.Data))
		return
	case html.ElementNode:
		// lanjut di bawah
	default:
		// Komentar, doctype, dsb. dibuang.
		return
	}
	tag := strings.ToLower(n.Data)
	if tagBuangIsi[tag] {
		return
	}
	if !tagBoleh[tag] {
		// Tag tak dikenal: buang tag-nya, pertahankan isi teksnya.
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			render(b, c)
		}
		return
	}
	attrs := cleanAttrs(tag, n.Attr)
	if tag == "iframe" && !iframeBoleh(attrs["src"]) {
		return // embed hanya dari penyedia video yang dikenal
	}
	if tag == "img" && attrs["src"] == "" && attrs["srcset"] == "" {
		return // gambar tanpa sumber aman tidak berguna
	}
	b.WriteByte('<')
	b.WriteString(tag)
	for _, a := range orderedAttrs(tag, attrs) {
		b.WriteByte(' ')
		b.WriteString(a)
		b.WriteString(`="`)
		b.WriteString(html.EscapeString(attrs[a]))
		b.WriteByte('"')
	}
	b.WriteByte('>')
	switch tag {
	case "br", "hr", "img":
		return // void element
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		render(b, c)
	}
	b.WriteString("</")
	b.WriteString(tag)
	b.WriteByte('>')
}

func cleanAttrs(tag string, in []html.Attribute) map[string]string {
	out := map[string]string{}
	for _, a := range in {
		key := strings.ToLower(a.Key)
		if strings.HasPrefix(key, "on") || key == "style" || key == "srcdoc" {
			continue
		}
		if !atributBoleh["*"][key] && !atributBoleh[tag][key] {
			continue
		}
		val := strings.TrimSpace(a.Val)
		switch key {
		case "href", "cite":
			if !urlBoleh(val, false) {
				continue
			}
		case "src":
			if !urlBoleh(val, tag == "img") {
				continue
			}
		case "srcset":
			if !srcsetBoleh(val) {
				continue
			}
		case "target":
			if val != "_blank" && val != "_self" {
				continue
			}
		case "loading":
			if val != "lazy" && val != "eager" {
				continue
			}
		case "decoding":
			if val != "async" && val != "sync" && val != "auto" {
				continue
			}
		case "allowfullscreen":
			val = ""
		}
		out[key] = val
	}
	// Tautan tab baru tidak boleh mengendalikan halaman pembuka.
	if tag == "a" && out["target"] == "_blank" {
		rel := map[string]bool{}
		for _, r := range strings.Fields(out["rel"]) {
			rel[r] = true
		}
		rel["noopener"] = true
		rel["noreferrer"] = true
		parts := []string{}
		for _, r := range []string{"noopener", "noreferrer", "nofollow", "sponsored", "ugc"} {
			if rel[r] {
				parts = append(parts, r)
			}
		}
		out["rel"] = strings.Join(parts, " ")
	}
	if tag == "iframe" {
		// Embed video tidak perlu akses ke halaman induk.
		out["sandbox"] = "allow-scripts allow-same-origin allow-presentation"
		out["referrerpolicy"] = "strict-origin-when-cross-origin"
	}
	return out
}

// orderedAttrs memberi urutan atribut stabil (penting untuk test dan
// agar hasil simpan tidak berubah-ubah antar-render).
func orderedAttrs(tag string, attrs map[string]string) []string {
	order := []string{"id", "class", "href", "src", "srcset", "sizes", "alt",
		"title", "width", "height", "loading", "decoding", "target", "rel", "cite",
		"colspan", "rowspan", "scope", "start", "type", "value",
		"datetime", "lang", "dir", "allowfullscreen", "sandbox", "referrerpolicy"}
	out := []string{}
	seen := map[string]bool{}
	for _, k := range order {
		if _, ok := attrs[k]; ok {
			out = append(out, k)
			seen[k] = true
		}
	}
	for k := range attrs {
		if !seen[k] {
			out = append(out, k)
		}
	}
	return out
}

// urlBoleh menerima URL relatif, fragmen, dan skema http/https
// (plus mailto/tel untuk tautan, data:image untuk gambar).
// javascript:, vbscript:, data:text/html, dsb. ditolak — termasuk
// varian dengan spasi/kontrol di depan yang dipakai mengelabui parser.
func urlBoleh(raw string, gambar bool) bool {
	v := strings.TrimSpace(raw)
	if v == "" {
		return false
	}
	// Buang karakter kontrol/tab/newline di mana pun sebelum skema:
	// browser mengabaikannya, jadi "java\tscript:" tetap berbahaya.
	bersih := strings.Map(func(r rune) rune {
		if r <= 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, v)
	lower := strings.ToLower(bersih)
	if strings.HasPrefix(lower, "#") || strings.HasPrefix(lower, "/") ||
		strings.HasPrefix(lower, "./") || strings.HasPrefix(lower, "../") ||
		strings.HasPrefix(lower, "?") {
		return true
	}
	u, err := url.Parse(bersih)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "":
		return true // relatif tanpa skema, mis. "artikel-lain/"
	case "http", "https":
		return u.Host != ""
	case "mailto", "tel":
		return !gambar
	case "data":
		if !gambar {
			return false
		}
		for _, ok := range []string{"data:image/png", "data:image/jpeg",
			"data:image/gif", "data:image/webp"} {
			if strings.HasPrefix(lower, ok+";") || strings.HasPrefix(lower, ok+",") {
				return true
			}
		}
		return false
	}
	return false
}

func srcsetBoleh(raw string) bool {
	for _, part := range strings.Split(raw, ",") {
		fields := strings.Fields(strings.TrimSpace(part))
		if len(fields) == 0 {
			continue
		}
		if !urlBoleh(fields[0], true) {
			return false
		}
	}
	return strings.TrimSpace(raw) != ""
}

// iframeBoleh hanya mengizinkan embed video YouTube/Vimeo lewat HTTPS.
func iframeBoleh(src string) bool {
	u, err := url.Parse(strings.TrimSpace(src))
	if err != nil || !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	switch strings.ToLower(u.Host) {
	case "www.youtube.com", "www.youtube-nocookie.com", "youtube-nocookie.com":
		return strings.HasPrefix(u.Path, "/embed/")
	case "player.vimeo.com":
		return strings.HasPrefix(u.Path, "/video/")
	}
	return false
}
