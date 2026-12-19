// Package translate menyediakan terjemahan otomatis artikel ID<->EN
// dengan provider yang bisa diganti (pluggable):
//
//   - mymemory (default): API publik MyMemory, gratis tanpa API key,
//     kuota harian terbatas (anonim lebih kecil; mengisi email
//     menaikkan kuota menurut dokumentasi MyMemory).
//   - libretranslate: server LibreTranslate self-host milik admin.
//   - deepl: API resmi DeepL (butuh API key).
//   - google: API resmi Google Cloud Translation (butuh API key).
//
// Endpoint tidak resmi (mis. translate.googleapis.com/translate_a)
// sengaja tidak dipakai. API key tidak pernah masuk pesan error/log.
package translate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Provider menerjemahkan satu potongan teks (sudah di-chunk pemanggil
// sesuai MaxChunkBytes) dari bahasa from ke to ("id"/"en").
type Provider interface {
	Name() string
	MaxChunkBytes() int
	Translate(ctx context.Context, text, from, to string) (string, error)
}

// Config konfigurasi provider; diisi dari settings admin + env override.
type Config struct {
	Provider      string // mymemory (default), libretranslate, deepl, google
	LibreURL      string // endpoint LibreTranslate, mis. http://localhost:5000
	MyMemoryEmail string // opsional, menaikkan kuota harian MyMemory
	DeepLKey      string
	GoogleKey     string

	// Override untuk test; kosong = endpoint resmi.
	HTTPClient   *http.Client
	MyMemoryBase string
	DeepLBase    string
	GoogleBase   string
}

// requestTimeout batas satu request HTTP ke provider.
const requestTimeout = 30 * time.Second

func (c Config) client() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: requestTimeout}
}

// New membuat provider dari konfigurasi, memvalidasi syaratnya.
func New(cfg Config) (Provider, error) {
	switch strings.ToLower(strings.TrimSpace(cfg.Provider)) {
	case "", "mymemory":
		base := cfg.MyMemoryBase
		if base == "" {
			base = "https://api.mymemory.translated.net"
		}
		return &myMemory{base: strings.TrimRight(base, "/"), email: strings.TrimSpace(cfg.MyMemoryEmail), client: cfg.client()}, nil
	case "libretranslate", "libre":
		u := strings.TrimRight(strings.TrimSpace(cfg.LibreURL), "/")
		if u == "" {
			return nil, errors.New("endpoint LibreTranslate belum diatur (Pengaturan Terjemahan di halaman Sistem atau env LIBRETRANSLATE_URL)")
		}
		parsed, err := url.Parse(u)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return nil, errors.New("endpoint LibreTranslate tidak valid, harus URL http/https")
		}
		if !strings.HasSuffix(u, "/translate") {
			u += "/translate"
		}
		return &libreTranslate{endpoint: u, client: cfg.client()}, nil
	case "deepl":
		key := strings.TrimSpace(cfg.DeepLKey)
		if key == "" {
			return nil, errors.New("API key DeepL belum diatur (Pengaturan Terjemahan di halaman Sistem atau env DEEPL_API_KEY)")
		}
		base := cfg.DeepLBase
		if base == "" {
			// Key paket gratis DeepL API berakhiran ":fx".
			if strings.HasSuffix(key, ":fx") {
				base = "https://api-free.deepl.com"
			} else {
				base = "https://api.deepl.com"
			}
		}
		return &deepL{base: strings.TrimRight(base, "/"), key: key, client: cfg.client()}, nil
	case "google":
		key := strings.TrimSpace(cfg.GoogleKey)
		if key == "" {
			return nil, errors.New("API key Google Cloud Translation belum diatur (Pengaturan Terjemahan di halaman Sistem atau env GOOGLE_TRANSLATE_API_KEY)")
		}
		base := cfg.GoogleBase
		if base == "" {
			base = "https://translation.googleapis.com"
		}
		return &google{base: strings.TrimRight(base, "/"), key: key, client: cfg.client()}, nil
	default:
		return nil, fmt.Errorf("provider terjemahan %q tidak dikenal (pilihan: mymemory, libretranslate, deepl, google)", cfg.Provider)
	}
}

// --- Chunking ---------------------------------------------------------

// ChunkText memecah teks menjadi potongan <= maxBytes byte, sebisa
// mungkin di batas paragraf/kalimat/kata. Menggabung semua potongan
// dengan "" mengembalikan teks asal persis.
func ChunkText(text string, maxBytes int) []string {
	if maxBytes <= 0 {
		maxBytes = 450
	}
	if len(text) <= maxBytes {
		return []string{text}
	}
	segments := splitSegments(text)
	var chunks []string
	cur := ""
	flush := func() {
		if cur != "" {
			chunks = append(chunks, cur)
			cur = ""
		}
	}
	for _, seg := range segments {
		for len(seg) > maxBytes {
			// Segmen tunggal kepanjangan (kata sangat panjang):
			// potong keras di batas rune.
			room := maxBytes - len(cur)
			if room <= 0 {
				flush()
				room = maxBytes
			}
			cut := room
			for cut > 0 && !utf8.RuneStart(seg[cut]) {
				cut--
			}
			if cut == 0 {
				flush()
				continue
			}
			cur += seg[:cut]
			seg = seg[cut:]
			flush()
		}
		if len(cur)+len(seg) > maxBytes {
			flush()
		}
		cur += seg
	}
	flush()
	return chunks
}

// splitSegments memecah teks per kalimat/paragraf; pemisah (spasi,
// newline) menempel di akhir segmen sebelumnya supaya rekonstruksi
// persis.
func splitSegments(text string) []string {
	var segs []string
	start := 0
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		boundary := r == '\n' ||
			((r == '.' || r == '!' || r == '?') && i+1 < len(runes) && unicode.IsSpace(runes[i+1]))
		if boundary {
			// Sertakan whitespace sesudahnya ke segmen ini.
			j := i + 1
			for j < len(runes) && unicode.IsSpace(runes[j]) {
				j++
			}
			segs = append(segs, string(runes[start:j]))
			start = j
			i = j - 1
		}
	}
	if start < len(runes) {
		segs = append(segs, string(runes[start:]))
	}
	// Segmen yang masih panjang tanpa tanda kalimat dipecah per kata.
	var out []string
	for _, s := range segs {
		if len(s) <= 200 {
			out = append(out, s)
			continue
		}
		wordStart := 0
		rs := []rune(s)
		for i, r := range rs {
			if unicode.IsSpace(r) {
				j := i
				for j < len(rs) && unicode.IsSpace(rs[j]) {
					j++
				}
				out = append(out, string(rs[wordStart:j]))
				wordStart = j
			}
		}
		if wordStart < len(rs) {
			out = append(out, string(rs[wordStart:]))
		}
	}
	return out
}

// TranslateText menerjemahkan teks polos panjang: di-chunk sesuai
// batas provider, whitespace tepi tiap chunk dipertahankan.
func TranslateText(ctx context.Context, p Provider, text, from, to string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return text, nil
	}
	var b strings.Builder
	for _, chunk := range ChunkText(text, p.MaxChunkBytes()) {
		lead, core, trail := splitEdgeSpace(chunk)
		if core == "" {
			b.WriteString(chunk)
			continue
		}
		out, err := p.Translate(ctx, core, from, to)
		if err != nil {
			return "", err
		}
		b.WriteString(lead)
		b.WriteString(strings.TrimSpace(out))
		b.WriteString(trail)
	}
	return b.String(), nil
}

func splitEdgeSpace(s string) (lead, core, trail string) {
	trimmedLeft := strings.TrimLeftFunc(s, unicode.IsSpace)
	lead = s[:len(s)-len(trimmedLeft)]
	core = strings.TrimRightFunc(trimmedLeft, unicode.IsSpace)
	trail = trimmedLeft[len(core):]
	return lead, core, trail
}

// --- HTML -------------------------------------------------------------

// skipTags subpohon yang tidak pernah diterjemahkan.
var skipTags = map[string]bool{
	"script": true, "style": true, "code": true, "pre": true,
	"noscript": true, "textarea": true,
}

// TranslateHTML menerjemahkan text node saja; tag, struktur, link,
// gambar, dan semua atribut dipertahankan apa adanya.
func TranslateHTML(ctx context.Context, p Provider, content, from, to string) (string, error) {
	if strings.TrimSpace(content) == "" {
		return content, nil
	}
	ctxNode := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Body, Data: "body"}
	nodes, err := xhtml.ParseFragment(strings.NewReader(content), ctxNode)
	if err != nil {
		return "", fmt.Errorf("isi HTML tidak bisa di-parse: %w", err)
	}
	for _, n := range nodes {
		if err := translateNode(ctx, p, n, from, to); err != nil {
			return "", err
		}
	}
	var b strings.Builder
	for _, n := range nodes {
		if err := xhtml.Render(&b, n); err != nil {
			return "", err
		}
	}
	return b.String(), nil
}

func translateNode(ctx context.Context, p Provider, n *xhtml.Node, from, to string) error {
	if n.Type == xhtml.ElementNode && skipTags[strings.ToLower(n.Data)] {
		return nil
	}
	if n.Type == xhtml.TextNode && hasLetter(n.Data) {
		out, err := TranslateText(ctx, p, n.Data, from, to)
		if err != nil {
			return err
		}
		n.Data = out
		return nil
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if err := translateNode(ctx, p, c, from, to); err != nil {
			return err
		}
	}
	return nil
}

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

// --- Provider: MyMemory (default, gratis tanpa key) -------------------

type myMemory struct {
	base, email string
	client      *http.Client
}

func (m *myMemory) Name() string       { return "mymemory" }
func (m *myMemory) MaxChunkBytes() int { return 450 } // q MyMemory maks ~500 byte

func (m *myMemory) Translate(ctx context.Context, text, from, to string) (string, error) {
	q := url.Values{}
	q.Set("q", text)
	q.Set("langpair", from+"|"+to)
	if m.email != "" {
		q.Set("de", m.email)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.base+"/get?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := m.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("MyMemory tidak terjangkau: %s", sanitizeNetErr(err))
	}
	defer resp.Body.Close()
	var body struct {
		ResponseData struct {
			TranslatedText string `json:"translatedText"`
		} `json:"responseData"`
		ResponseStatus  json.RawMessage `json:"responseStatus"`
		ResponseDetails string          `json:"responseDetails"`
		QuotaFinished   bool            `json:"quotaFinished"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return "", fmt.Errorf("respons MyMemory tidak valid (HTTP %d)", resp.StatusCode)
	}
	status := strings.Trim(string(body.ResponseStatus), `"`)
	if resp.StatusCode != http.StatusOK || (status != "" && status != "200") || body.QuotaFinished {
		detail := strings.TrimSpace(body.ResponseDetails)
		if detail == "" {
			detail = strings.TrimSpace(body.ResponseData.TranslatedText)
		}
		if body.QuotaFinished || strings.Contains(strings.ToUpper(detail), "QUOTA") || strings.Contains(strings.ToUpper(detail), "LIMIT") {
			return "", fmt.Errorf("kuota harian MyMemory habis (%s). Tunggu besok, isi email MyMemory untuk kuota lebih besar, atau ganti provider di Pengaturan Terjemahan", truncate(detail, 200))
		}
		return "", fmt.Errorf("MyMemory menolak permintaan (HTTP %d): %s", resp.StatusCode, truncate(detail, 200))
	}
	out := strings.TrimSpace(body.ResponseData.TranslatedText)
	if out == "" {
		return "", errors.New("MyMemory mengembalikan terjemahan kosong")
	}
	return out, nil
}

// --- Provider: LibreTranslate self-host -------------------------------

type libreTranslate struct {
	endpoint string
	client   *http.Client
}

func (l *libreTranslate) Name() string       { return "libretranslate" }
func (l *libreTranslate) MaxChunkBytes() int { return 2000 }

func (l *libreTranslate) Translate(ctx context.Context, text, from, to string) (string, error) {
	payload, _ := json.Marshal(map[string]string{
		"q": text, "source": from, "target": to, "format": "text",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := l.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("LibreTranslate tidak terjangkau: %s", sanitizeNetErr(err))
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("LibreTranslate menolak permintaan (HTTP %d): %s", resp.StatusCode, truncate(strings.TrimSpace(string(raw)), 200))
	}
	var body struct {
		TranslatedText string `json:"translatedText"`
		Error          string `json:"error"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || body.TranslatedText == "" {
		if body.Error != "" {
			return "", fmt.Errorf("LibreTranslate error: %s", truncate(body.Error, 200))
		}
		return "", errors.New("respons LibreTranslate tidak valid")
	}
	return body.TranslatedText, nil
}

// --- Provider: DeepL resmi --------------------------------------------

type deepL struct {
	base, key string
	client    *http.Client
}

func (d *deepL) Name() string       { return "deepl" }
func (d *deepL) MaxChunkBytes() int { return 8000 }

func (d *deepL) Translate(ctx context.Context, text, from, to string) (string, error) {
	form := url.Values{}
	form.Set("text", text)
	form.Set("source_lang", strings.ToUpper(from))
	form.Set("target_lang", strings.ToUpper(to))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.base+"/v2/translate", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "DeepL-Auth-Key "+d.key)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := d.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("DeepL tidak terjangkau: %s", sanitizeNetErr(err))
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		hint := ""
		if resp.StatusCode == http.StatusForbidden {
			hint = " (API key salah?)"
		} else if resp.StatusCode == 456 {
			hint = " (kuota DeepL habis)"
		}
		return "", fmt.Errorf("DeepL menolak permintaan (HTTP %d)%s: %s", resp.StatusCode, hint, truncate(strings.TrimSpace(string(raw)), 200))
	}
	var body struct {
		Translations []struct {
			Text string `json:"text"`
		} `json:"translations"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || len(body.Translations) == 0 {
		return "", errors.New("respons DeepL tidak valid")
	}
	return body.Translations[0].Text, nil
}

// --- Provider: Google Cloud Translation resmi -------------------------

type google struct {
	base, key string
	client    *http.Client
}

func (g *google) Name() string       { return "google" }
func (g *google) MaxChunkBytes() int { return 8000 }

func (g *google) Translate(ctx context.Context, text, from, to string) (string, error) {
	payload, _ := json.Marshal(map[string]string{
		"q": text, "source": from, "target": to, "format": "text",
	})
	// Key di query string sesuai API resmi; karena itu error jaringan
	// tidak boleh diteruskan mentah (URL-nya memuat key).
	endpoint := g.base + "/language/translate/v2?key=" + url.QueryEscape(g.key)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", errors.New("permintaan Google Cloud Translation tidak valid")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := g.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("Google Cloud Translation tidak terjangkau: %s", sanitizeNetErr(err))
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Google Cloud Translation menolak permintaan (HTTP %d): %s", resp.StatusCode, truncate(strings.TrimSpace(string(raw)), 200))
	}
	var body struct {
		Data struct {
			Translations []struct {
				TranslatedText string `json:"translatedText"`
			} `json:"translations"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || len(body.Data.Translations) == 0 {
		return "", errors.New("respons Google Cloud Translation tidak valid")
	}
	return html.UnescapeString(body.Data.Translations[0].TranslatedText), nil
}

// sanitizeNetErr mengambil pesan error jaringan tanpa URL (yang bisa
// memuat API key / teks artikel).
func sanitizeNetErr(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		if ue.Timeout() {
			return "timeout"
		}
		return truncate(ue.Err.Error(), 200)
	}
	return truncate(err.Error(), 200)
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}
