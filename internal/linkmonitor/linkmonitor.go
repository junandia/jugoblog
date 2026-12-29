// Package linkmonitor logika murni monitor broken link + log 404
// (kartu #62): ekstraksi tautan dari HTML artikel, klasifikasi
// internal/eksternal, pemeriksaan URL eksternal yang aman dari
// SSRF, dan saran target redirect dari kemiripan slug. Penyimpanan
// ada di internal/models, halaman admin di internal/controllers.
package linkmonitor

import (
	"context"
	"crypto/tls"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Result hasil pemeriksaan satu tautan.
type Result string

const (
	ResultOK     Result = "ok"
	ResultBroken Result = "broken"
	// ResultUnknown: tidak dapat dipastikan (timeout, 401/403/429,
	// 5xx, DNS/TLS gagal, atau ditolak penjaga SSRF). Sengaja
	// dibedakan dari broken supaya false-positive tidak dilaporkan
	// sebagai link rusak.
	ResultUnknown Result = "unknown"
)

// Link satu tautan <a href> dari isi artikel.
type Link struct {
	Href       string // nilai href asli (sudah unescape)
	AnchorText string
}

// anchorRe menangkap href + teks jangkar. Konten sudah melewati
// sanitizer allowlist, jadi pola sederhana cukup; atribut lain
// (target/rel/class) boleh ada sebelum/sesudah href.
var anchorRe = regexp.MustCompile(`(?is)<a\b[^>]*\bhref\s*=\s*(?:"([^"]*)"|'([^']*)')[^>]*>(.*?)</a\s*>`)

var tagRe = regexp.MustCompile(`(?s)<[^>]+>`)

// ExtractLinks semua tautan <a href> dari HTML, urutan tampil,
// duplikat persis digabung dengan hitungan kemunculan.
func ExtractLinks(contentHTML string) []Link {
	var out []Link
	seen := map[string]int{}
	for _, m := range anchorRe.FindAllStringSubmatch(contentHTML, -1) {
		href := m[1]
		if href == "" {
			href = m[2]
		}
		href = strings.TrimSpace(html.UnescapeString(href))
		if href == "" {
			continue
		}
		anchor := strings.TrimSpace(html.UnescapeString(tagRe.ReplaceAllString(m[3], " ")))
		anchor = strings.Join(strings.Fields(anchor), " ")
		if i, ok := seen[href]; ok {
			_ = i
			continue
		}
		seen[href] = len(out)
		out = append(out, Link{Href: href, AnchorText: truncateRunes(anchor, 255)})
	}
	return out
}

// CountOccurrences berapa kali href persis ini muncul di HTML
// (untuk kolom occurrences; ExtractLinks menggabung duplikat).
func CountOccurrences(contentHTML, href string) int {
	n := 0
	for _, m := range anchorRe.FindAllStringSubmatch(contentHTML, -1) {
		v := m[1]
		if v == "" {
			v = m[2]
		}
		if strings.TrimSpace(html.UnescapeString(v)) == href {
			n++
		}
	}
	return n
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

// Kind klasifikasi tautan.
type Kind string

const (
	KindSkip     Kind = "skip" // mailto/tel/#anchor/javascript/dll
	KindInternal Kind = "internal"
	KindExternal Kind = "external"
)

// Classify menentukan tautan internal/eksternal/dilewati dan
// mengembalikan URL ternormalisasi untuk diperiksa:
//   - internal: path absolut ("/slug/"), relatif diurai terhadap
//     basePath artikel, absolut se-host (siteHost atau host
//     request) dipangkas jadi path;
//   - eksternal: URL http/https penuh apa adanya;
//   - skip: skema lain, anchor murni, kosong.
func Classify(href, basePath, siteHost string) (Kind, string) {
	href = strings.TrimSpace(href)
	if href == "" || strings.HasPrefix(href, "#") {
		return KindSkip, ""
	}
	lower := strings.ToLower(href)
	for _, scheme := range []string{"mailto:", "tel:", "sms:", "javascript:", "data:", "blob:", "ftp:", "file:"} {
		if strings.HasPrefix(lower, scheme) {
			return KindSkip, ""
		}
	}
	if strings.HasPrefix(href, "//") {
		href = "https:" + href
	}
	u, err := url.Parse(href)
	if err != nil {
		return KindSkip, ""
	}
	if u.Scheme == "http" || u.Scheme == "https" {
		if u.Host == "" {
			return KindSkip, ""
		}
		if siteHost != "" && strings.EqualFold(u.Hostname(), siteHost) {
			return KindInternal, pathWithQuery(u)
		}
		return KindExternal, u.String()
	}
	if u.Scheme != "" {
		return KindSkip, ""
	}
	// Relatif/absolut path: urai terhadap path artikel.
	base := &url.URL{Path: basePath}
	resolved := base.ResolveReference(u)
	if resolved.Path == "" {
		return KindSkip, ""
	}
	return KindInternal, pathWithQuery(resolved)
}

func pathWithQuery(u *url.URL) string {
	p := u.Path
	if p == "" {
		p = "/"
	}
	if u.RawQuery != "" {
		p += "?" + u.RawQuery
	}
	return p
}

// CanonicalPath menyamakan varian trailing slash untuk pencocokan
// path dikenal: /slug dan /slug/ sama; "/" tetap "/".
func CanonicalPath(p string) string {
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	if len(p) > 1 {
		p = strings.TrimSuffix(p, "/")
	}
	if p == "" {
		p = "/"
	}
	return p
}

// --- Pemeriksaan eksternal anti-SSRF ---

// Checker memeriksa satu URL eksternal. Implementasi bawaan
// CheckExternal; test menyuntikkan palsu lewat field App.
type Checker func(ctx context.Context, rawURL string) (Result, int, string)

// isPrivateIP true untuk IP yang tidak boleh dihubungi pemeriksa:
// loopback, privat, link-local (termasuk metadata cloud
// 169.254.169.254), multicast, dan unspecified.
func isPrivateIP(ip net.IP) bool {
	return ip == nil || ip.IsLoopback() || ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified()
}

// safeDialContext me-resolve host lalu hanya menyambung ke IP
// publik hasil resolve itu sendiri (bukan resolve ulang oleh
// dialer, supaya DNS rebinding tidak bisa menukar IP di antara
// pemeriksaan dan penyambungan). Port hanya 80/443.
func safeDialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if port != "80" && port != "443" {
		return nil, fmt.Errorf("port %s tidak diizinkan pemeriksa link", port)
	}
	var ips []net.IP
	if ip := net.ParseIP(host); ip != nil {
		ips = []net.IP{ip}
	} else {
		resolved, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		ips = resolved
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	var lastErr error
	for _, ip := range ips {
		if isPrivateIP(ip) {
			return nil, fmt.Errorf("host %s mengarah ke alamat non-publik", host)
		}
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("host %s tidak punya alamat", host)
	}
	return nil, lastErr
}

// NewSafeClient klien HTTP pemeriksa: timeout total, redirect
// maks 5 (tiap lompatan tetap lewat safeDialContext), tanpa
// cookie, User-Agent jujur.
func NewSafeClient() *http.Client {
	transport := &http.Transport{
		DialContext:         safeDialContext,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout: 5 * time.Second,
		MaxIdleConns:        16,
		IdleConnTimeout:     30 * time.Second,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   8 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("terlalu banyak redirect")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return fmt.Errorf("redirect ke skema %s ditolak", req.URL.Scheme)
			}
			return nil
		},
	}
}

// ClassifyStatus memetakan status HTTP eksternal ke Result.
// Hanya 404/410 yang pasti rusak; 401/403/429 (bot-block/rate
// limit), 5xx, dan status aneh lain = tidak dapat dipastikan.
func ClassifyStatus(status int) Result {
	switch {
	case status >= 200 && status < 400:
		return ResultOK
	case status == http.StatusNotFound || status == http.StatusGone:
		return ResultBroken
	default:
		return ResultUnknown
	}
}

// CheckExternal memeriksa URL eksternal: HEAD dulu, GET (body
// dibuang, dibatasi) bila server menolak HEAD (405/501).
// Kegagalan jaringan apa pun = unknown, bukan broken.
func CheckExternal(client *http.Client) Checker {
	if client == nil {
		client = NewSafeClient()
	}
	return func(ctx context.Context, rawURL string) (Result, int, string) {
		u, err := url.Parse(rawURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return ResultUnknown, 0, "URL eksternal tidak valid"
		}
		if port := u.Port(); port != "" && port != "80" && port != "443" {
			return ResultUnknown, 0, "port non-standar, tidak diperiksa (anti-SSRF)"
		}
		status, err := doCheck(ctx, client, http.MethodHead, rawURL)
		if err == nil && (status == http.StatusMethodNotAllowed || status == http.StatusNotImplemented) {
			status, err = doCheck(ctx, client, http.MethodGet, rawURL)
		}
		if err != nil {
			return ResultUnknown, 0, "tidak dapat dipastikan: " + shortErr(err)
		}
		res := ClassifyStatus(status)
		switch res {
		case ResultOK:
			return res, status, ""
		case ResultBroken:
			return res, status, fmt.Sprintf("HTTP %d", status)
		default:
			return res, status, fmt.Sprintf("HTTP %d, tidak dapat dipastikan (bisa bot-block/rate-limit)", status)
		}
	}
}

func doCheck(ctx context.Context, client *http.Client, method, rawURL string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "JuGoBlog-LinkChecker/1.0 (+monitor broken link admin)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	// Body tidak dibutuhkan; tutup langsung supaya koneksi tidak
	// mengunduh halaman penuh.
	return resp.StatusCode, nil
}

func shortErr(err error) string {
	s := err.Error()
	// Buang URL panjang dari pesan error net/http bila ada.
	if i := strings.Index(s, ": "); i > 0 && strings.Contains(s[:i], "http") {
		s = s[i+2:]
	}
	return truncateRunes(s, 200)
}

// --- Saran target redirect ---

// Candidate satu tujuan yang mungkin untuk saran redirect.
type Candidate struct {
	Path  string // /slug/
	Label string // judul artikel / nama kategori dll
}

// Suggestion saran terbaik untuk path 404/broken.
type Suggestion struct {
	Path  string
	Label string
	Score float64 // 0..1
}

func slugTokens(p string) map[string]bool {
	p = strings.ToLower(CanonicalPath(p))
	parts := strings.FieldsFunc(p, func(r rune) bool {
		return r == '/' || r == '-' || r == '_' || r == '.'
	})
	out := map[string]bool{}
	for _, part := range parts {
		if len(part) >= 2 {
			out[part] = true
		}
	}
	return out
}

func lastSegment(p string) string {
	p = strings.Trim(CanonicalPath(p), "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

// levenshtein jarak edit dua string (rune).
func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 {
		return len(rb)
	}
	if len(rb) == 0 {
		return len(ra)
	}
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 0
			if ra[i-1] != rb[j-1] {
				cost = 1
			}
			cur[j] = min3(cur[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}

func min3(a, b, c int) int {
	m := a
	if b < m {
		m = b
	}
	if c < m {
		m = c
	}
	return m
}

// similarity skor kemiripan 0..1: gabungan Jaccard token slug dan
// rasio Levenshtein segmen terakhir (typo satu-dua huruf).
func similarity(path, candidate string) float64 {
	ta, tb := slugTokens(path), slugTokens(candidate)
	inter, union := 0, 0
	for t := range ta {
		union++
		if tb[t] {
			inter++
		}
	}
	for t := range tb {
		if !ta[t] {
			union++
		}
	}
	jaccard := 0.0
	if union > 0 {
		jaccard = float64(inter) / float64(union)
	}
	la, lb := lastSegment(path), lastSegment(candidate)
	lev := 0.0
	if maxLen := max(len([]rune(la)), len([]rune(lb))); maxLen > 0 {
		lev = 1 - float64(levenshtein(la, lb))/float64(maxLen)
	}
	return 0.6*jaccard + 0.4*lev
}

// SuggestTarget kandidat paling mirip untuk path yang 404/rusak.
// Skor di bawah 0,35 dianggap tidak cukup yakin: saran kosong,
// admin mengisi tujuan sendiri (tidak mengarang).
func SuggestTarget(path string, candidates []Candidate) (Suggestion, bool) {
	var best Suggestion
	for _, c := range candidates {
		if CanonicalPath(c.Path) == CanonicalPath(path) {
			continue
		}
		score := similarity(path, c.Path)
		if score > best.Score {
			best = Suggestion{Path: c.Path, Label: c.Label, Score: score}
		}
	}
	if best.Score < 0.35 {
		return Suggestion{}, false
	}
	return best, true
}

// SortCandidates urut path untuk determinisme test/tampilan.
func SortCandidates(c []Candidate) {
	sort.Slice(c, func(i, j int) bool { return c[i].Path < c[j].Path })
}

// ReplaceHref mengganti nilai href yang persis oldHref menjadi
// newHref di HTML artikel (perbaikan link 1 klik). Mengembalikan
// HTML baru + jumlah penggantian; atribut lain tidak disentuh.
func ReplaceHref(contentHTML, oldHref, newHref string) (string, int) {
	n := 0
	out := anchorRe.ReplaceAllStringFunc(contentHTML, func(tag string) string {
		m := anchorRe.FindStringSubmatch(tag)
		v := m[1]
		quote := `"`
		if v == "" {
			v = m[2]
			quote = `'`
		}
		if strings.TrimSpace(html.UnescapeString(v)) != oldHref {
			return tag
		}
		n++
		// Ganti hanya nilai href di dalam tag pembuka.
		openEnd := strings.Index(tag, ">")
		if openEnd < 0 {
			return tag
		}
		open, rest := tag[:openEnd+1], tag[openEnd+1:]
		oldAttr := "href=" + quote + v + quote
		if idx := strings.Index(open, oldAttr); idx >= 0 {
			open = open[:idx] + "href=" + quote + html.EscapeString(newHref) + quote + open[idx+len(oldAttr):]
		} else {
			// Spasi di sekitar = : fallback regex terbatas tag ini.
			re := regexp.MustCompile(`(?i)\bhref\s*=\s*(?:"[^"]*"|'[^']*')`)
			open = re.ReplaceAllString(open, "href="+quote+html.EscapeString(newHref)+quote)
		}
		return open + rest
	})
	return out, n
}
