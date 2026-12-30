package controllers

// Manajer Tautan Afiliasi + Disclosure Otomatis (kartu #68).
//
// KEBIJAKAN KEAMANAN (wajib, tidak bisa ditawar):
//   - Fitur DEFAULT OFF TOTAL. Setting affiliate_enabled tidak
//     ditanam migration; hanya nilai persis "1" berarti aktif,
//     error baca setting = mati (fail-closed).
//   - Selama OFF: shortlink /go/{slug}/ menjawab 404 (tidak
//     redirect, tidak dicatat klik), blok disclosure tidak
//     tampil publik, dan tautan /go/... di isi artikel TIDAK
//     ditampilkan sebagai tautan (anchor dibuka jadi teks biasa
//     saat render publik; isi tersimpan tidak diubah).
//   - Menyalakan fitur hanya bisa admin, manual, dengan
//     konfirmasi eksplisit peringatan mode pemulihan AdSense:
//     checkbox pernyataan + mengetik teks konfirmasi persis.
//     Tanpa keduanya permintaan ditolak dan fitur tetap mati.
//   - Tautan per-tautan nonaktif / slug tidak dikenal juga tidak
//     tampil sebagai tautan publik dan shortlink-nya 404,
//     walaupun fitur menyala.
//
// Mekanisme saat ON:
//   - Shortlink /go/{slug}/ redirect 302 (bukan 301, tujuan bisa
//     diubah/dimatikan) ke URL tujuan https tervalidasi.
//   - Klik teragregasi per tautan per hari (Asia/Jakarta) tanpa
//     IP mentah/UA; bot dan pengguna login tidak dihitung;
//     refresh berulang dari IP sama di-dedupe semenit lewat hash
//     IP di memori saja.
//   - Artikel yang memuat tautan afiliasi aktif mendapat
//     rel="sponsored nofollow noopener" otomatis pada anchor-nya
//     + blok disclosure dwibahasa di atas isi artikel.
//   - URL tujuan ikut dipindai monitor broken link (#62) dengan
//     pemeriksa anti-SSRF yang sama; status cek terakhir tampil
//     di daftar afiliasi. Tautan /go/... di artikel yang tidak
//     aktif (fitur mati/tautan nonaktif/slug asing) dilaporkan
//     monitor sebagai tautan bermasalah.
//
// RBAC: admin mengelola (CRUD, toggle fitur, ekspor, cek
// manual); editor melihat daftar + menyisipkan dari editor
// artikel; author tidak bisa membuka halaman ini (403) dan
// picker sisip tidak tampil untuk author.

import (
	"context"
	"encoding/csv"
	"fmt"
	"html"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/junandia/jugoblog/internal/models"
)

const (
	affiliateSettingEnabled = "affiliate_enabled"
	affiliateSettingAckAt   = "affiliate_adsense_ack_at"
	affiliateSettingAckBy   = "affiliate_adsense_ack_by"
	// Teks yang wajib diketik admin untuk menyalakan fitur,
	// selain checkbox pernyataan pemulihan AdSense.
	affiliateConfirmText = "AKTIFKAN AFILIASI"
	// Dedupe klik: IP sama + slug sama hanya dihitung sekali
	// per jendela ini; batas total klik tercatat per IP/menit.
	affiliateClickDedupeWindow = time.Minute
	affiliateClickMaxPerMinute = 60
)

// affiliateEnabled true hanya bila setting persis "1".
// Default (setting tidak ada / error) = MATI, fail-closed.
func (a *App) affiliateEnabled(ctx context.Context) bool {
	if a.Store == nil || a.Store.DB == nil {
		return false
	}
	v, err := a.Store.GetSetting(ctx, affiliateSettingEnabled)
	return err == nil && v == "1"
}

// --- Shortlink publik ---

// AffiliateRedirect GET /go/{slug}/ (+ tanpa slash): 302 ke URL
// tujuan hanya bila fitur ON dan tautan aktif; selain itu 404
// polos tanpa redirect manager (aturan redirect tidak boleh
// menghidupkan shortlink saat fitur mati) dan tanpa catat klik.
func (a *App) AffiliateRedirect(w http.ResponseWriter, r *http.Request) {
	slug := strings.ToLower(r.PathValue("slug"))
	notFound := func() {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		a.render(w, "notfound", notFoundData{
			Page:   a.pageLang(w, r, "404 — "+a.Cfg.SiteTitle, "id"),
			Latest: a.latestPostsLang(r, "", 5, "id"),
		}, http.StatusNotFound)
	}
	if models.ValidateAffiliateSlug(slug) != nil || !a.affiliateEnabled(r.Context()) {
		notFound()
		return
	}
	link, err := a.Store.AffiliateLinkBySlug(r.Context(), slug)
	if err != nil || !link.IsActive {
		notFound()
		return
	}
	// Validasi ulang tujuan sebelum redirect (pertahanan berlapis
	// bila data lama/manual lolos dari validasi simpan).
	if models.ValidateAffiliateTargetURL(link.TargetURL) != nil {
		log.Printf("tautan afiliasi %s tujuan tidak valid, redirect ditolak", slug)
		notFound()
		return
	}
	a.recordAffiliateClick(r, link)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	http.Redirect(w, r, link.TargetURL, http.StatusFound) // 302
}

// recordAffiliateClick catat klik agregat (best-effort): bot dan
// pengguna login tidak dihitung; dedupe + rate-limit per hash IP
// di memori saja, IP mentah tidak pernah disimpan.
func (a *App) recordAffiliateClick(r *http.Request, link models.AffiliateLink) {
	if isBotUA(r.UserAgent()) {
		return
	}
	if _, loggedIn := a.currentUser(r); loggedIn {
		return
	}
	if !a.allowAffiliateClick(r, link.Slug) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if err := a.Store.RecordAffiliateClick(ctx, link.ID); err != nil {
		log.Printf("catat klik afiliasi %s gagal: %v", link.Slug, err)
	}
}

func (a *App) allowAffiliateClick(r *http.Request, slug string) bool {
	ipHash := clientIPHash(r)
	now := time.Now()
	a.affiliateMu.Lock()
	defer a.affiliateMu.Unlock()
	if a.affiliateHits == nil {
		a.affiliateHits = map[string][]time.Time{}
		a.affiliateSeen = map[string]time.Time{}
	}
	if len(a.affiliateSeen) > 4096 {
		for k, t := range a.affiliateSeen {
			if now.Sub(t) > affiliateClickDedupeWindow {
				delete(a.affiliateSeen, k)
			}
		}
		for k, hits := range a.affiliateHits {
			if len(hits) == 0 || now.Sub(hits[len(hits)-1]) > time.Minute {
				delete(a.affiliateHits, k)
			}
		}
	}
	seenKey := ipHash + "|" + slug
	if t, ok := a.affiliateSeen[seenKey]; ok && now.Sub(t) < affiliateClickDedupeWindow {
		return false
	}
	hits := a.affiliateHits[ipHash][:0]
	for _, t := range a.affiliateHits[ipHash] {
		if now.Sub(t) < time.Minute {
			hits = append(hits, t)
		}
	}
	if len(hits) >= affiliateClickMaxPerMinute {
		a.affiliateHits[ipHash] = hits
		return false
	}
	a.affiliateHits[ipHash] = append(hits, now)
	a.affiliateSeen[seenKey] = now
	return true
}

// --- Render publik: rel otomatis + disclosure + sembunyi saat OFF ---

// affiliateAnchorRe menangkap anchor utuh; konten sudah melewati
// sanitizer allowlist saat simpan.
var affiliateAnchorRe = regexp.MustCompile(`(?is)<a\b[^>]*\bhref\s*=\s*(?:"([^"]*)"|'([^']*)')[^>]*>(.*?)</a\s*>`)

var affiliateGoPathRe = regexp.MustCompile(`^/go/([a-z0-9][a-z0-9-]{0,79})/?$`)

// affiliateSlugFromHref slug afiliasi dari href /go/{slug}/
// (relatif, atau absolut se-host situs sendiri); "" bila bukan
// tautan afiliasi. Query/fragment pada shortlink diabaikan.
func (a *App) affiliateSlugFromHref(href string) string {
	href = strings.TrimSpace(html.UnescapeString(href))
	if href == "" {
		return ""
	}
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	if u.Scheme != "" || u.Host != "" {
		// Absolut hanya diakui bila se-host situs sendiri.
		if !strings.EqualFold(u.Hostname(), a.siteHost()) {
			return ""
		}
	}
	m := affiliateGoPathRe.FindStringSubmatch(strings.ToLower(u.Path))
	if m == nil {
		return ""
	}
	return m[1]
}

// applyAffiliateRendering menyiapkan isi artikel untuk publik:
//   - Fitur OFF (atau slug tidak aktif/tidak dikenal): anchor
//     /go/... dibuka menjadi teks biasa — tidak ada tautan
//     afiliasi yang tampil, tidak ada disclosure.
//   - Fitur ON + slug aktif: anchor dipertahankan dengan
//     rel="sponsored nofollow noopener" dipaksakan, dan teks
//     disclosure dwibahasa dikembalikan untuk ditampilkan di
//     atas isi artikel (kosong bila artikel tanpa tautan
//     afiliasi aktif).
//
// Isi tersimpan di database tidak diubah; ini murni render.
func (a *App) applyAffiliateRendering(ctx context.Context, lang, contentHTML string) (string, string) {
	if contentHTML == "" || !strings.Contains(strings.ToLower(contentHTML), "/go/") {
		return contentHTML, ""
	}
	enabled := a.affiliateEnabled(ctx)
	var active map[string]bool
	if enabled {
		var err error
		active, err = a.Store.ActiveAffiliateSlugs(ctx)
		if err != nil {
			// Fail-closed: tidak bisa memastikan = anggap mati.
			log.Printf("muat slug afiliasi aktif gagal, tautan disembunyikan: %v", err)
			enabled = false
		}
	}
	hasAffiliate := false
	out := affiliateAnchorRe.ReplaceAllStringFunc(contentHTML, func(tag string) string {
		m := affiliateAnchorRe.FindStringSubmatch(tag)
		href := m[1]
		if href == "" {
			href = m[2]
		}
		slug := a.affiliateSlugFromHref(href)
		if slug == "" {
			return tag
		}
		if !enabled || !active[slug] {
			// Sembunyikan tautan: tampilkan teks jangkar saja.
			return m[3]
		}
		hasAffiliate = true
		return forceAffiliateRel(tag)
	})
	if !hasAffiliate {
		return out, ""
	}
	if lang == "en" {
		return out, "Affiliate disclosure: This article contains affiliate links. " +
			"If you buy through those links, we may earn a commission at no extra cost to you."
	}
	return out, "Pengungkapan afiliasi: Artikel ini memuat tautan afiliasi. " +
		"Bila Anda membeli melalui tautan tersebut, kami dapat menerima komisi " +
		"tanpa biaya tambahan bagi Anda."
}

var affiliateRelAttrRe = regexp.MustCompile(`(?i)\srel\s*=\s*(?:"[^"]*"|'[^']*')`)
var affiliateOpenTagRe = regexp.MustCompile(`(?is)^<a\b[^>]*>`)

// forceAffiliateRel memaksakan rel="sponsored nofollow noopener"
// pada tag pembuka anchor (mengganti rel lama apa pun).
func forceAffiliateRel(tag string) string {
	open := affiliateOpenTagRe.FindString(tag)
	if open == "" {
		return tag
	}
	rest := tag[len(open):]
	open = affiliateRelAttrRe.ReplaceAllString(open, "")
	open = strings.TrimSuffix(open, ">") + ` rel="sponsored nofollow noopener">`
	return open + rest
}

// --- Halaman admin ---

type affiliateData struct {
	Page
	Enabled   bool
	IsAdmin   bool
	Links     []models.AffiliateLink
	Editing   *models.AffiliateLink // nil = form tambah baru
	AckAt     string
	AckBy     string
	ConfirmTx string // teks konfirmasi yang wajib diketik
}

func (a *App) renderAffiliate(w http.ResponseWriter, r *http.Request, editing *models.AffiliateLink, status int) {
	ctx := r.Context()
	links, err := a.Store.ListAffiliateLinks(ctx)
	if err != nil {
		a.serverError(w, "tautan afiliasi", err)
		return
	}
	user, _ := a.currentUser(r)
	ackAt, _ := a.Store.GetSetting(ctx, affiliateSettingAckAt)
	ackBy, _ := a.Store.GetSetting(ctx, affiliateSettingAckBy)
	p := a.page(w, r, "Tautan Afiliasi — JuGoBlog")
	p.Active = "affiliate"
	a.render(w, "admin_affiliate", affiliateData{
		Page: p, Enabled: a.affiliateEnabled(ctx),
		IsAdmin: user.Role == models.RoleAdmin, Links: links,
		Editing: editing, AckAt: ackAt, AckBy: ackBy,
		ConfirmTx: affiliateConfirmText,
	}, status)
}

// AdminAffiliate GET /admin/affiliate (admin/editor; author 403
// dari middleware contentManager).
func (a *App) AdminAffiliate(w http.ResponseWriter, r *http.Request) {
	a.renderAffiliate(w, r, nil, http.StatusOK)
}

// AdminAffiliateEdit GET /admin/affiliate/{id}/edit (admin saja).
func (a *App) AdminAffiliateEdit(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	link, err := a.Store.GetAffiliateLink(r.Context(), id)
	if err != nil {
		affiliateBack(w, r, "", "Tautan afiliasi tidak ditemukan.")
		return
	}
	a.renderAffiliate(w, r, &link, http.StatusOK)
}

func affiliateBack(w http.ResponseWriter, r *http.Request, flash, errMsg string) {
	vals := url.Values{}
	if flash != "" {
		vals.Set("flash", flash)
	}
	if errMsg != "" {
		vals.Set("error", errMsg)
	}
	target := "/admin/affiliate"
	if len(vals) > 0 {
		target += "?" + vals.Encode()
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// AdminAffiliateSettings POST /admin/affiliate/settings (admin
// saja): menyalakan fitur wajib checkbox pernyataan pemulihan
// AdSense + teks konfirmasi persis; tanpa itu ditolak dan fitur
// tetap mati. Mematikan selalu boleh tanpa konfirmasi.
func (a *App) AdminAffiliateSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	wantOn := r.FormValue("enabled") == "1"
	currentlyOn := a.affiliateEnabled(ctx)
	user, _ := a.currentUser(r)
	if wantOn && !currentlyOn {
		if r.FormValue("confirm_adsense") != "1" ||
			strings.TrimSpace(r.FormValue("confirm_text")) != affiliateConfirmText {
			a.auditCurrent(r, "affiliate.enable_rejected", "affiliate", 0, "",
				"konfirmasi pemulihan AdSense tidak lengkap")
			affiliateBack(w, r, "", "Fitur TIDAK diaktifkan: menyalakan tautan afiliasi wajib "+
				"mencentang pernyataan pemulihan AdSense DAN mengetik teks konfirmasi persis \""+
				affiliateConfirmText+"\". Selama mode pemulihan AdSense, tautan afiliasi harus tetap mati.")
			return
		}
		now := time.Now().In(models.Jakarta).Format("2006-01-02 15:04:05")
		if err := a.Store.SetSettings(ctx, map[string]string{
			affiliateSettingEnabled: "1",
			affiliateSettingAckAt:   now,
			affiliateSettingAckBy:   user.Username,
		}); err != nil {
			a.serverError(w, "pengaturan afiliasi", err)
			return
		}
		a.InvalidatePageCache()
		a.auditCurrent(r, "affiliate.enable", "affiliate", 0, "",
			"diaktifkan manual dengan konfirmasi pemulihan AdSense")
		affiliateBack(w, r, "Tautan afiliasi DIAKTIFKAN. Shortlink /go/{slug}/ kini redirect 302, "+
			"disclosure otomatis tampil pada artikel yang memuat tautan afiliasi aktif. "+
			"Pastikan ini memang di luar masa pemulihan AdSense.", "")
		return
	}
	if !wantOn && currentlyOn {
		if err := a.Store.SetSettings(ctx, map[string]string{
			affiliateSettingEnabled: "0",
		}); err != nil {
			a.serverError(w, "pengaturan afiliasi", err)
			return
		}
		a.InvalidatePageCache()
		a.auditCurrent(r, "affiliate.disable", "affiliate", 0, "", "dimatikan manual")
		affiliateBack(w, r, "Tautan afiliasi DIMATIKAN total: /go/{slug}/ menjawab 404, "+
			"disclosure dan tautan afiliasi tidak tampil publik.", "")
		return
	}
	// Tidak ada perubahan keadaan.
	if currentlyOn {
		affiliateBack(w, r, "Tautan afiliasi tetap aktif.", "")
	} else {
		affiliateBack(w, r, "Tautan afiliasi tetap mati (default aman selama pemulihan AdSense).", "")
	}
}

func affiliateFromForm(r *http.Request, id int64) models.AffiliateLink {
	return models.AffiliateLink{
		ID:        id,
		Slug:      r.FormValue("slug"),
		TargetURL: r.FormValue("target_url"),
		Label:     r.FormValue("label"),
		Note:      r.FormValue("note"),
		IsActive:  r.FormValue("is_active") == "1",
	}
}

// AdminAffiliateCreate POST /admin/affiliate (admin saja).
// Membuat tautan TIDAK menyalakan fitur: selama toggle mati,
// tautan tetap tidak tampil/redirect.
func (a *App) AdminAffiliateCreate(w http.ResponseWriter, r *http.Request) {
	link := affiliateFromForm(r, 0)
	id, err := a.Store.CreateAffiliateLink(r.Context(), link)
	if err != nil {
		affiliateBack(w, r, "", "Tautan tidak disimpan: "+err.Error())
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "affiliate.create", "affiliate_link", id, link.Slug, link.TargetURL)
	flash := fmt.Sprintf("Tautan afiliasi /go/%s/ disimpan.", strings.ToLower(strings.TrimSpace(link.Slug)))
	if !a.affiliateEnabled(r.Context()) {
		flash += " Fitur masih MATI: shortlink 404 dan tautan tidak tampil publik sampai admin mengaktifkan manual."
	}
	affiliateBack(w, r, flash, "")
}

// AdminAffiliateSave POST /admin/affiliate/{id} (admin saja).
func (a *App) AdminAffiliateSave(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	link := affiliateFromForm(r, id)
	if err := a.Store.UpdateAffiliateLink(r.Context(), link); err != nil {
		affiliateBack(w, r, "", "Tautan tidak disimpan: "+err.Error())
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "affiliate.update", "affiliate_link", id, link.Slug, link.TargetURL)
	affiliateBack(w, r, "Tautan afiliasi diperbarui.", "")
}

// AdminAffiliateToggle POST /admin/affiliate/{id}/toggle (admin).
func (a *App) AdminAffiliateToggle(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	link, err := a.Store.GetAffiliateLink(r.Context(), id)
	if err != nil {
		affiliateBack(w, r, "", "Tautan afiliasi tidak ditemukan.")
		return
	}
	if err := a.Store.SetAffiliateLinkActive(r.Context(), id, !link.IsActive); err != nil {
		a.serverError(w, "tautan afiliasi", err)
		return
	}
	a.InvalidatePageCache()
	state := "dinonaktifkan (shortlink 404, tidak tampil di artikel)"
	if !link.IsActive {
		state = "diaktifkan per tautan (tetap menunggu toggle fitur menyala)"
	}
	a.auditCurrent(r, "affiliate.toggle", "affiliate_link", id, link.Slug, state)
	affiliateBack(w, r, fmt.Sprintf("Tautan /go/%s/ %s.", link.Slug, state), "")
}

// AdminAffiliateDelete POST /admin/affiliate/{id}/delete (admin).
func (a *App) AdminAffiliateDelete(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	link, err := a.Store.GetAffiliateLink(r.Context(), id)
	if err != nil {
		affiliateBack(w, r, "", "Tautan afiliasi tidak ditemukan.")
		return
	}
	if err := a.Store.DeleteAffiliateLink(r.Context(), id); err != nil {
		a.serverError(w, "tautan afiliasi", err)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "affiliate.delete", "affiliate_link", id, link.Slug, "")
	affiliateBack(w, r, fmt.Sprintf("Tautan afiliasi /go/%s/ dihapus beserta statistik kliknya.", link.Slug), "")
}

// AdminAffiliateExport GET /admin/affiliate/export (admin saja):
// CSV daftar tautan + klik + status cek terakhir.
func (a *App) AdminAffiliateExport(w http.ResponseWriter, r *http.Request) {
	links, err := a.Store.ListAffiliateLinks(r.Context())
	if err != nil {
		a.serverError(w, "ekspor afiliasi", err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition",
		`attachment; filename="tautan-afiliasi-`+time.Now().In(models.Jakarta).Format("2006-01-02")+`.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"slug", "shortlink", "label", "target_url", "is_active",
		"clicks_total", "clicks_today", "check_result", "check_status",
		"last_checked", "note"})
	for _, l := range links {
		active := "0"
		if l.IsActive {
			active = "1"
		}
		lastChecked := ""
		if !l.LastChecked.IsZero() {
			lastChecked = l.LastChecked.In(models.Jakarta).Format("2006-01-02 15:04:05")
		}
		_ = cw.Write([]string{
			csvSafeCell(l.Slug), csvSafeCell(l.ShortPath()), csvSafeCell(l.Label),
			csvSafeCell(l.TargetURL), active,
			strconv.FormatInt(l.ClicksTotal, 10), strconv.FormatInt(l.ClicksToday, 10),
			csvSafeCell(l.CheckResult), strconv.Itoa(l.CheckStatus),
			lastChecked, csvSafeCell(l.Note),
		})
	}
	cw.Flush()
	a.auditCurrent(r, "affiliate.export", "affiliate", 0, "",
		fmt.Sprintf("%d tautan", len(links)))
}

// csvSafeCell mencegah CSV/formula injection saat dibuka di
// spreadsheet: sel diawali = + - @ diberi awalan apostrof.
func csvSafeCell(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}

// AdminAffiliateCheck POST /admin/affiliate/check (admin saja):
// periksa semua URL tujuan sekarang dengan pemeriksa anti-SSRF
// monitor broken link yang sama, simpan status per tautan.
func (a *App) AdminAffiliateCheck(w http.ResponseWriter, r *http.Request) {
	checked, broken, unknown, err := a.checkAffiliateTargets(r.Context())
	if err != nil {
		a.serverError(w, "cek tautan afiliasi", err)
		return
	}
	a.auditCurrent(r, "affiliate.check", "affiliate", 0, "",
		fmt.Sprintf("checked=%d broken=%d unknown=%d", checked, broken, unknown))
	affiliateBack(w, r, fmt.Sprintf(
		"Pemeriksaan URL tujuan selesai: %d tautan diperiksa, %d rusak (404/410), %d tidak dapat dipastikan.",
		checked, broken, unknown), "")
}

// checkAffiliateTargets memeriksa URL tujuan semua tautan
// (aktif maupun nonaktif: daftar harus tetap segar selama fitur
// mati) memakai checker eksternal anti-SSRF #62, lalu menyimpan
// status cek terakhir per tautan. Dipakai tombol manual admin
// dan pemindaian berkala monitor broken link.
func (a *App) checkAffiliateTargets(ctx context.Context) (checked, broken, unknown int, err error) {
	links, err := a.Store.ListAffiliateLinks(ctx)
	if err != nil {
		return 0, 0, 0, err
	}
	checker := a.externalChecker()
	var mu sync.Mutex
	var firstErr error
	sem := make(chan struct{}, linkScanConcurrency)
	var wg sync.WaitGroup
	for _, l := range links {
		wg.Add(1)
		go func(l models.AffiliateLink) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			res, status, detail := checker(checkCtx, l.TargetURL)
			cancel()
			err := a.Store.UpdateAffiliateCheck(ctx, l.ID, string(res), status, detail)
			mu.Lock()
			defer mu.Unlock()
			if err != nil && firstErr == nil {
				firstErr = err
			}
			checked++
			switch res {
			case "broken":
				broken++
			case "unknown":
				unknown++
			}
		}(l)
	}
	wg.Wait()
	return checked, broken, unknown, firstErr
}
