package controllers

// Gambar OG/featured otomatis (kartu #66): fallback og:image +
// twitter:image 1280x720 navy-teal (judul + badge kategori + nama
// situs) bila artikel tidak punya OG image manual dan tidak punya
// featured image. Featured/OG manual selalu menang; generator ini
// bukan pengganti gambar utama (mis. desain Canva).
//
// Endpoint publik:
//   GET /og/{slug}.png        artikel Indonesia terbit
//   GET /en/og/{slug}.png     artikel Inggris terbit
// Draft/pending/approved/terjadwal-belum-waktunya/tidak-ada = 404,
// jadi judul draft tidak pernah bocor lewat gambar. URL di
// og:image membawa ?v=<hash input>: judul/kategori/nama situs
// berubah = URL berubah = cache lama terinvalidasi. ETag kuat dari
// hash yang sama; If-None-Match cocok = 304 tanpa render ulang.
//
// Pratinjau editor (login wajib, semua role):
//   GET /admin/og-preview.png?title=..&category=..&lang=id|en
// Teks berasal dari form editor sendiri (termasuk draft yang belum
// disimpan), jadi tidak ada data artikel orang lain yang bocor;
// respons private + no-store.

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/ogimage"
)

// ogCacheMax batas entri cache gambar OG di memori (FIFO).
const ogCacheMax = 128

// effectiveSiteTitle judul situs yang tampil untuk request ini
// (override multi-site sama seperti pageLang).
func (a *App) effectiveSiteTitle(r *http.Request) string {
	if site := a.currentSite(r); site.ID > 1 && site.Title != "" {
		return site.Title
	}
	return a.Cfg.SiteTitle
}

// ogBadge label badge gambar OG: nama kategori, atau label bawaan
// dwibahasa sesuai tipe artikel bila tanpa kategori.
func ogBadge(post models.Post) string {
	if post.CategoryName != "" {
		return post.CategoryName
	}
	if post.Type == "page" {
		if post.Lang() == "en" {
			return "Page"
		}
		return "Halaman"
	}
	if post.Lang() == "en" {
		return "Article"
	}
	return "Artikel"
}

// ogInputForPost input generator dari artikel + judul situs efektif.
func (a *App) ogInputForPost(r *http.Request, post models.Post) ogimage.Input {
	return ogimage.Input{
		Title:    post.Title,
		Badge:    ogBadge(post),
		SiteName: a.effectiveSiteTitle(r),
		Lang:     post.Lang(),
	}
}

// ogImagePath path publik gambar OG otomatis artikel, lengkap
// dengan parameter versi hash input untuk invalidasi cache.
func (a *App) ogImagePath(r *http.Request, post models.Post) string {
	prefix := "/og/"
	if post.Lang() == "en" {
		prefix = "/en/og/"
	}
	return prefix + post.Slug + ".png?v=" + ogimage.Hash(a.ogInputForPost(r, post))[:16]
}

// ogRenderCached render lewat cache memori per hash input:
// request berulang untuk judul yang sama tidak menggambar ulang.
func (a *App) ogRenderCached(in ogimage.Input) ([]byte, string, error) {
	hash := ogimage.Hash(in)
	a.ogMu.Lock()
	if a.ogCache == nil {
		a.ogCache = map[string][]byte{}
	}
	if data, ok := a.ogCache[hash]; ok {
		a.ogMu.Unlock()
		return data, hash, nil
	}
	a.ogMu.Unlock()

	data, err := ogimage.Render(in)
	if err != nil {
		return nil, hash, err
	}

	a.ogMu.Lock()
	defer a.ogMu.Unlock()
	if _, exists := a.ogCache[hash]; !exists {
		a.ogOrder = append(a.ogOrder, hash)
		for len(a.ogOrder) > ogCacheMax {
			delete(a.ogCache, a.ogOrder[0])
			a.ogOrder = a.ogOrder[1:]
		}
	}
	a.ogCache[hash] = data
	return data, hash, nil
}

// writeOGImage menulis PNG + ETag; If-None-Match cocok = 304.
func writeOGImage(w http.ResponseWriter, r *http.Request, data []byte, hash, cacheControl string) {
	etag := `"` + hash + `"`
	h := w.Header()
	h.Set("Content-Type", "image/png")
	h.Set("ETag", etag)
	h.Set("Cache-Control", cacheControl)
	if ifNoneMatch(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

// OGImagePublic menyajikan gambar OG otomatis artikel TERBIT.
// Artikel draft/belum tampil publik/tidak ada = 404 polos.
func (a *App) OGImagePublic(lang string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		file := r.PathValue("file")
		slug, ok := strings.CutSuffix(file, ".png")
		if !ok || slug == "" || strings.Contains(slug, "/") {
			http.NotFound(w, r)
			return
		}
		post, err := a.Store.PostBySlugLang(r.Context(), slug, lang)
		if errors.Is(err, models.ErrPostNotFound) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			a.serverError(w, "gambar OG", err)
			return
		}
		if !a.postVisibleOnSite(r, post.ID) {
			http.NotFound(w, r)
			return
		}
		in := a.ogInputForPost(r, post)
		hash := ogimage.Hash(in)
		// ETag cocok: 304 tanpa render sama sekali.
		if ifNoneMatch(r, `"`+hash+`"`) {
			writeOGImage(w, r, nil, hash, ogCacheControl(r, hash))
			return
		}
		data, _, err := a.ogRenderCached(in)
		if err != nil {
			a.serverError(w, "gambar OG", err)
			return
		}
		writeOGImage(w, r, data, hash, ogCacheControl(r, hash))
	}
}

// ogCacheControl: URL berversi yang cocok dengan hash saat ini
// boleh di-cache immutable setahun (isi tidak akan berubah di URL
// itu); URL tanpa versi/versi basi hanya cache pendek + revalidasi
// ETag, supaya perubahan judul cepat terlihat.
func ogCacheControl(r *http.Request, hash string) string {
	if r.URL.Query().Get("v") == hash[:16] {
		return "public, max-age=31536000, immutable"
	}
	return "public, max-age=300, stale-while-revalidate=60"
}

// OGPreview pratinjau gambar OG di editor artikel (route di
// belakang RequireAuth). Judul/kategori/bahasa dari query form
// editor sendiri sehingga draft belum tersimpan pun bisa
// dipratinjau sebelum terbit; tidak membaca artikel siapa pun.
func (a *App) OGPreview(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	lang := models.NormalizeLanguage(q.Get("lang"))
	badge := strings.TrimSpace(q.Get("category"))
	if badge == "" {
		if lang == "en" {
			badge = "Article"
		} else {
			badge = "Artikel"
		}
	}
	in := ogimage.Input{
		Title:    clampRunes(strings.TrimSpace(q.Get("title")), 300),
		Badge:    clampRunes(badge, 80),
		SiteName: a.effectiveSiteTitle(r),
		Lang:     lang,
	}
	data, hash, err := a.ogRenderCached(in)
	if err != nil {
		a.serverError(w, "pratinjau gambar OG", err)
		return
	}
	// Pratinjau draft: jangan pernah disimpan cache bersama.
	writeOGImage(w, r, data, hash, "private, no-store")
}

func clampRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
