// Package htmlsanitize membersihkan HTML isi artikel dengan allowlist.
//
// Latar: temuan pentest terautentikasi 19 Desember 2026 (A1) — HTML
// editor tersimpan dan tampil apa adanya, sehingga <script>, atribut
// onerror, dan tautan javascript: dari akun penulis mana pun berjalan
// di browser pengunjung/admin (stored XSS). Paket ini membuang semua
// tag/atribut di luar allowlist artikel biasa, jadi HTML mentah tidak
// lagi menjadi fitur: penulis (admin maupun author) hanya bisa memakai
// markup artikel yang aman.
//
// Blok tutorial (kartu #60) memakai markup semantik ber-class jb-*
// (jb-code, jb-callout-*, jb-steps, jb-table-wrap, jb-cta,
// jb-checklist, jb-youtube). Allowlist di bawah hanya membuka celah
// sempit untuk blok itu: class dibatasi pola jb-*/language-*/legacy
// WordPress, data-* hanya atribut blok tervalidasi, <button> hanya
// tombol Salin/putar YouTube, <input> hanya checkbox checklist yang
// dipaksa disabled, dan embed YouTube selalu dinormalkan menjadi
// bentuk lite (thumbnail + tombol, iframe dibuat JS setelah klik).
package htmlsanitize

import (
	"net/url"
	"regexp"
	"sort"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// tagBoleh adalah tag artikel yang dipertahankan. Tag di luar daftar
// ini dibuang; isi teksnya tetap dipertahankan kecuali untuk
// tagBuangIsi (script/style/dsb. yang isinya bukan konten artikel).
var tagBoleh = map[string]bool{
	"a": true, "abbr": true, "article": true, "aside": true, "b": true, "button": true,
	"blockquote": true, "br": true, "caption": true, "cite": true,
	"code": true, "dd": true, "del": true, "details": true, "div": true,
	"dl": true, "dt": true, "em": true, "figcaption": true,
	"figure": true, "h2": true, "h3": true, "h4": true, "h5": true,
	"h6": true, "hr": true, "i": true, "iframe": true, "img": true, "input": true,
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
	"form": true, "select": true,
	"textarea": true, "link": true, "meta": true, "base": true,
	"title": true, "noscript": true, "template": true, "svg": true,
	"math": true, "video": true, "audio": true, "source": true,
	"canvas": true,
}

// atributBoleh per tag; "*" berlaku untuk semua tag yang boleh.
// Atribut event (on*), style, dan srcdoc tidak pernah boleh.
var atributBoleh = map[string]map[string]bool{
	"*": {"class": true, "id": true, "title": true, "lang": true, "dir": true,
		"role": true, "aria-label": true, "aria-hidden": true, "tabindex": true},
	"a":          {"href": true, "target": true, "rel": true},
	"figure":     {"data-lang": true, "data-youtube-id": true},
	"div":        {"data-lang": true, "data-youtube-id": true},
	"button":     {"type": true, "data-jb-copy": true, "data-jb-youtube": true},
	"input":      {"type": true, "checked": true, "disabled": true},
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
func Clean(s string) string { return clean(s, true) }

// CleanCustom untuk HTML kustom admin (header/footer): aturan XSS
// sama persis, tetapi class bebas pola token aman karena dipasangkan
// dengan CSS kustom admin sendiri. Isi artikel selalu lewat Clean.
func CleanCustom(s string) string { return clean(s, false) }

func clean(s string, strictClass bool) string {
	if strings.TrimSpace(s) == "" {
		return s
	}
	nodes, err := html.ParseFragment(strings.NewReader(s), &html.Node{Type: html.ElementNode, DataAtom: atom.Body, Data: "body"})
	if err != nil {
		return html.EscapeString(s)
	}
	var b strings.Builder
	for _, n := range nodes {
		render(&b, n, strictClass)
	}
	return b.String()
}

func render(b *strings.Builder, n *html.Node, strictClass bool) {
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
			render(b, c, strictClass)
		}
		return
	}
	// Blok YouTube lite: elemen ber-class jb-youtube (atau membawa
	// data-youtube-id) selalu dirender ulang dalam bentuk kanonis
	// thumbnail+tombol; ID tidak valid = blok dibuang seluruhnya.
	if id, ok := youtubeBlockID(n); ok {
		if validYouTubeID(id) {
			renderYouTubeLite(b, id, n, strictClass)
		}
		return
	}
	attrs := cleanAttrs(tag, n.Attr, strictClass)
	if tag == "button" && !hasClass(attrs["class"], "jb-copy") &&
		!hasClass(attrs["class"], "jb-yt-play") {
		return // tombol lain bukan konten artikel
	}
	if tag == "button" && hasClass(attrs["class"], "jb-yt-play") &&
		!validYouTubeID(attrs["data-jb-youtube"]) {
		return // tombol putar tanpa ID video valid ditolak
	}
	if tag == "input" {
		if attrs["type"] != "checkbox" {
			return // hanya checkbox checklist
		}
		attrs["disabled"] = "" // keadaan awal dari penulis; JS boleh mengaktifkan
	}
	if tag == "iframe" {
		// Embed YouTube (termasuk dari artikel lama) menjadi lite:
		// tidak ada iframe sebelum pengunjung mengklik thumbnail.
		if id, isYT := youtubeEmbedID(attrs["src"]); isYT {
			if validYouTubeID(id) {
				renderYouTubeLite(b, id, nil, strictClass)
			}
			return
		}
		if !iframeBoleh(attrs["src"]) {
			return // embed hanya dari penyedia video yang dikenal
		}
	}
	if tag == "img" && hasClass(attrs["class"], "jb-yt-thumb") &&
		youtubeThumbID(attrs["src"]) == "" {
		return // thumbnail YouTube hanya dari i.ytimg.com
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
	case "br", "hr", "img", "input":
		return // void element
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		render(b, c, strictClass)
	}
	b.WriteString("</")
	b.WriteString(tag)
	b.WriteByte('>')
}

var (
	// Class yang boleh: blok tutorial jb-*, bahasa kode language-*,
	// dan sisa legacy WordPress yang tidak punya CSS berbahaya.
	// Class lain (btn/card/share-btn/dsb.) dibuang agar isi artikel
	// tidak bisa menyamar jadi komponen situs.
	classBolehRe = regexp.MustCompile(`^(jb-[a-z0-9]+(-[a-z0-9]+)*|language-[a-z0-9+#.-]+|align(left|right|center|none)|size-[a-z0-9-]+|wp-image-[0-9]+|wp-caption(-text)?)$`)
	idBolehRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,99}$`)
	langBolehRe  = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)
	dataLangRe   = regexp.MustCompile(`^[a-z0-9+#.-]{1,20}$`)
	angkaRe      = regexp.MustCompile(`^[0-9]{1,4}$`)
	spanRe       = regexp.MustCompile(`^[0-9]{1,2}$`)
	bulatRe      = regexp.MustCompile(`^-?[0-9]{1,6}$`)
	// ID video YouTube persis 11 karakter alfabet URL-safe.
	youtubeIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	ytThumbRe   = regexp.MustCompile(`^/vi/([A-Za-z0-9_-]{11})/(default|mqdefault|hqdefault|sddefault|maxresdefault)\.jpg$`)
	sizesRe     = regexp.MustCompile(`^[A-Za-z0-9\s,().:%-]+$`)
)

func hasClass(classAttr, want string) bool {
	for _, c := range strings.Fields(classAttr) {
		if c == want {
			return true
		}
	}
	return false
}

var classTokenRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func cleanClass(val string, strict bool) string {
	seen := map[string]bool{}
	parts := []string{}
	for _, c := range strings.Fields(val) {
		ok := classTokenRe.MatchString(c)
		if strict {
			ok = classBolehRe.MatchString(c)
		}
		if ok && !seen[c] {
			seen[c] = true
			parts = append(parts, c)
		}
	}
	return strings.Join(parts, " ")
}

func validYouTubeID(id string) bool { return youtubeIDRe.MatchString(id) }

// ctaHrefBoleh lebih ketat dari urlBoleh: CTA adalah tombol ajakan,
// jadi hanya http/https ber-host, tautan relatif satu garis miring,
// fragmen, mailto/tel. Protocol-relative (//host), backslash, dan
// skema lain ditolak.
func ctaHrefBoleh(raw string) bool {
	v := strings.TrimSpace(raw)
	if v == "" || strings.ContainsAny(v, "\\\t\r\n") {
		return false
	}
	if strings.HasPrefix(v, "//") {
		return false
	}
	if strings.HasPrefix(v, "#") || strings.HasPrefix(v, "/") ||
		strings.HasPrefix(v, "./") || strings.HasPrefix(v, "../") ||
		strings.HasPrefix(v, "?") {
		return true
	}
	u, err := url.Parse(v)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "":
		return true // relatif polos, mis. "panduan/"
	case "http", "https":
		return u.Host != ""
	case "mailto", "tel":
		return u.Opaque != "" || u.Path != ""
	}
	return false
}

func cleanAttrs(tag string, in []html.Attribute, strictClass bool) map[string]string {
	// Class dibaca dulu: aturan href CTA bergantung padanya.
	rawClass := ""
	for _, a := range in {
		if strings.EqualFold(a.Key, "class") {
			rawClass = a.Val
		}
	}
	isCTA := tag == "a" && hasClass(cleanClass(rawClass, strictClass), "jb-cta")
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
		case "class":
			val = cleanClass(val, strictClass)
			if val == "" {
				continue
			}
		case "id":
			if !idBolehRe.MatchString(val) {
				continue
			}
		case "href":
			if isCTA {
				if !ctaHrefBoleh(val) {
					continue
				}
			} else if !urlBoleh(val, false) {
				continue
			}
		case "cite":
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
		case "sizes":
			if len(val) > 200 || !sizesRe.MatchString(val) {
				continue
			}
		case "target":
			if val != "_blank" && val != "_self" {
				continue
			}
		case "rel":
			parts := []string{}
			for _, r := range strings.Fields(val) {
				switch r {
				case "noopener", "noreferrer", "nofollow", "sponsored", "ugc":
					parts = append(parts, r)
				}
			}
			if len(parts) == 0 {
				continue
			}
			val = strings.Join(parts, " ")
		case "loading":
			if val != "lazy" && val != "eager" {
				continue
			}
		case "decoding":
			if val != "async" && val != "sync" && val != "auto" {
				continue
			}
		case "width", "height":
			if !angkaRe.MatchString(val) {
				continue
			}
		case "colspan", "rowspan":
			if !spanRe.MatchString(val) {
				continue
			}
		case "start", "value":
			if !bulatRe.MatchString(val) {
				continue
			}
		case "scope":
			if val != "col" && val != "row" && val != "colgroup" && val != "rowgroup" {
				continue
			}
		case "type":
			switch tag {
			case "button":
				if val != "button" {
					continue
				}
			case "input":
				if val != "checkbox" {
					continue
				}
			case "ol":
				if val != "1" && val != "a" && val != "A" && val != "i" && val != "I" {
					continue
				}
			default:
				continue
			}
		case "role":
			if val != "note" && val != "alert" && val != "status" && val != "region" {
				continue
			}
		case "aria-hidden":
			if val != "true" && val != "false" {
				continue
			}
		case "aria-label":
			val = strings.Map(func(r rune) rune {
				if r < 0x20 || r == 0x7f {
					return -1
				}
				return r
			}, val)
			if val == "" || len([]rune(val)) > 200 {
				continue
			}
		case "tabindex":
			if val != "0" && val != "-1" {
				continue
			}
		case "lang":
			if !langBolehRe.MatchString(val) {
				continue
			}
		case "dir":
			if val != "ltr" && val != "rtl" && val != "auto" {
				continue
			}
		case "data-lang":
			val = strings.ToLower(val)
			if !dataLangRe.MatchString(val) {
				continue
			}
		case "data-youtube-id", "data-jb-youtube":
			if !validYouTubeID(val) {
				continue
			}
		case "data-jb-copy", "checked", "disabled", "allowfullscreen":
			val = ""
		}
		out[key] = val
	}
	// Tombol blok selalu type=button (tidak pernah submit form).
	if tag == "button" {
		out["type"] = "button"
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
		"colspan", "rowspan", "scope", "start", "type", "value", "checked", "disabled",
		"data-lang", "data-youtube-id", "data-jb-copy", "data-jb-youtube",
		"role", "aria-label", "aria-hidden", "tabindex",
		"datetime", "lang", "dir", "allowfullscreen", "sandbox", "referrerpolicy"}
	out := []string{}
	seen := map[string]bool{}
	for _, k := range order {
		if _, ok := attrs[k]; ok {
			out = append(out, k)
			seen[k] = true
		}
	}
	sisa := []string{}
	for k := range attrs {
		if !seen[k] {
			sisa = append(sisa, k)
		}
	}
	sort.Strings(sisa)
	return append(out, sisa...)
}

// youtubeBlockID mengenali blok YouTube lite dari class jb-youtube
// atau atribut data-youtube-id, lalu mengambil ID dari atribut itu,
// tombol putar, thumbnail, atau iframe di dalamnya. ok=false berarti
// elemen bukan blok YouTube; ok=true dengan ID tidak valid berarti
// blok harus dibuang.
func youtubeBlockID(n *html.Node) (string, bool) {
	classAttr, dataID := "", ""
	for _, a := range n.Attr {
		switch strings.ToLower(a.Key) {
		case "class":
			classAttr = a.Val
		case "data-youtube-id":
			dataID = strings.TrimSpace(a.Val)
		}
	}
	if !hasClass(classAttr, "jb-youtube") && dataID == "" {
		return "", false
	}
	if dataID != "" {
		return dataID, true
	}
	var cari func(*html.Node) string
	cari = func(x *html.Node) string {
		if x.Type == html.ElementNode {
			for _, a := range x.Attr {
				k := strings.ToLower(a.Key)
				if k == "data-jb-youtube" || k == "data-youtube-id" {
					return strings.TrimSpace(a.Val)
				}
				if k == "src" {
					if id, isYT := youtubeEmbedID(a.Val); isYT {
						return id
					}
					if id := youtubeThumbID(a.Val); id != "" {
						return id
					}
				}
			}
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			if id := cari(c); id != "" {
				return id
			}
		}
		return ""
	}
	return cari(n), true
}

// youtubeEmbedID mengambil ID dari URL embed YouTube; isYT menandai
// host/path memang embed YouTube (ID-nya bisa saja tidak valid).
func youtubeEmbedID(src string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(src))
	if err != nil || !strings.EqualFold(u.Scheme, "https") {
		return "", false
	}
	switch strings.ToLower(u.Host) {
	case "www.youtube.com", "www.youtube-nocookie.com", "youtube-nocookie.com", "youtube.com":
	default:
		return "", false
	}
	if !strings.HasPrefix(u.Path, "/embed/") {
		return "", false
	}
	return strings.TrimPrefix(u.Path, "/embed/"), true
}

// youtubeThumbID mengambil ID dari URL thumbnail resmi i.ytimg.com.
func youtubeThumbID(src string) string {
	u, err := url.Parse(strings.TrimSpace(src))
	if err != nil || !strings.EqualFold(u.Scheme, "https") ||
		!strings.EqualFold(u.Host, "i.ytimg.com") {
		return ""
	}
	m := ytThumbRe.FindStringSubmatch(u.Path)
	if m == nil {
		return ""
	}
	return m[1]
}

// renderYouTubeLite menulis bentuk kanonis blok YouTube: thumbnail
// resmi + tombol putar, TANPA iframe. JS frontend (app.js) membuat
// iframe youtube-nocookie hanya setelah tombol diklik. Keterangan
// (figcaption) penulis dipertahankan dan ikut tersanitasi.
func renderYouTubeLite(b *strings.Builder, id string, src *html.Node, strictClass bool) {
	var caption strings.Builder
	label := "Putar video YouTube"
	if src != nil {
		for c := src.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && strings.EqualFold(c.Data, "figcaption") {
				var inner strings.Builder
				for g := c.FirstChild; g != nil; g = g.NextSibling {
					render(&inner, g, strictClass)
				}
				if strings.TrimSpace(inner.String()) != "" {
					caption.WriteString("<figcaption>")
					caption.WriteString(inner.String())
					caption.WriteString("</figcaption>")
					if teks := strings.Join(strings.Fields(textOf(c)), " "); teks != "" {
						if len([]rune(teks)) > 120 {
							teks = string([]rune(teks)[:120])
						}
						label += ": " + teks
					}
				}
				break
			}
		}
	}
	b.WriteString(`<figure class="jb-youtube" data-youtube-id="`)
	b.WriteString(id)
	b.WriteString(`"><button type="button" class="jb-yt-play" data-jb-youtube="`)
	b.WriteString(id)
	b.WriteString(`" aria-label="`)
	b.WriteString(html.EscapeString(label))
	b.WriteString(`"><img class="jb-yt-thumb" src="https://i.ytimg.com/vi/`)
	b.WriteString(id)
	b.WriteString(`/hqdefault.jpg" alt="" loading="lazy" width="480" height="360">`)
	b.WriteString(`<span class="jb-yt-icon" aria-hidden="true"></span></button>`)
	b.WriteString(caption.String())
	b.WriteString(`</figure>`)
}

func textOf(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		b.WriteString(textOf(c))
	}
	return b.String()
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
		if len(fields) > 2 {
			return false
		}
		if len(fields) == 2 && !regexp.MustCompile(`^[0-9]+(\.[0-9]+)?[wx]$`).MatchString(fields[1]) {
			return false
		}
	}
	return strings.TrimSpace(raw) != ""
}

// iframeBoleh hanya mengizinkan embed Vimeo lewat HTTPS dengan ID
// numerik. Embed YouTube tidak pernah menjadi iframe di sini —
// render() mengubahnya menjadi blok lite (renderYouTubeLite).
func iframeBoleh(src string) bool {
	u, err := url.Parse(strings.TrimSpace(src))
	if err != nil || !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	if strings.EqualFold(u.Host, "player.vimeo.com") {
		return regexp.MustCompile(`^/video/[0-9]+$`).MatchString(u.Path)
	}
	return false
}
