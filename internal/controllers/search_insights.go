package controllers

// Wawasan Pencarian Pembaca (kartu #67).
//
// Pencarian publik /cari/ + /en/cari/ dicatat teragregasi per
// host+bahasa+kata kunci ternormalisasi beserta jumlah hasilnya,
// supaya admin/editor melihat kata kunci teratas dan terutama
// pencarian yang hasilnya kosong (celah konten), lalu membuat
// draft artikel dari kata kunci itu satu klik.
//
// Keputusan pencatatan (didokumentasikan juga di admin + docs):
//   - Hanya halaman pertama pencarian (paginasi bukan pencarian
//     baru) dan hanya kata kunci tidak kosong.
//   - Bot/crawler (user agent) TIDAK dicatat: bukan pembaca.
//   - Pengguna yang sedang login admin/editor/author TIDAK
//     dicatat: pencarian uji sendiri mengotori laporan.
//   - IP mentah dan user agent tidak disimpan; IP hanya di-hash
//     di memori untuk rate-limit pencatatan (anti banjir + anti
//     refresh berulang kata kunci yang sama), tidak ke database.
//   - Kata kunci sensitif (mirip email/URL/token/nomor panjang)
//     dan query terlalu panjang dibuang (models).
//   - Bisa dimatikan total dari admin; retensi terbatas (default
//     90 hari) di-purge otomatis ticker berkala.
//
// RBAC: halaman + semua aksi admin/editor (contentManager,
// seperti Audit Konten/Monitor Link); author 403.

import (
	"context"
	"fmt"
	"html"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/junandia/jugoblog/internal/models"
)

const (
	searchInsightsSettingEnabled   = "search_insights_enabled"
	searchInsightsSettingRetention = "search_insights_retention_days"
	searchInsightsRetentionDefault = 90
	searchInsightsRetentionMin     = 7
	searchInsightsRetentionMax     = 730
	// Rate-limit pencatatan per IP (hash di memori saja): maks
	// sekian pencarian tercatat per menit, dan kata kunci yang
	// sama dari IP yang sama hanya tercatat sekali per menit
	// (refresh/paginasi bolak-balik tidak menggelembungkan).
	searchRecordMaxPerMinute = 30
	searchRecordDedupeWindow = time.Minute
)

// searchInsightsEnabled setting aktif (default aktif; "0" = mati).
func (a *App) searchInsightsEnabled(ctx context.Context) bool {
	v, err := a.Store.GetSetting(ctx, searchInsightsSettingEnabled)
	return err != nil || v != "0"
}

// searchInsightsRetentionDays retensi dari setting (default 90,
// dijepit 7–730 hari).
func (a *App) searchInsightsRetentionDays(ctx context.Context) int {
	v, _ := a.Store.GetSetting(ctx, searchInsightsSettingRetention)
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n <= 0 {
		return searchInsightsRetentionDefault
	}
	if n < searchInsightsRetentionMin {
		return searchInsightsRetentionMin
	}
	if n > searchInsightsRetentionMax {
		return searchInsightsRetentionMax
	}
	return n
}

// allowSearchRecord rate-limit + dedupe pencatatan di memori.
// Kunci hanya hash IP (clientIPHash), tidak pernah disimpan.
func (a *App) allowSearchRecord(r *http.Request, lang, keyword string) bool {
	ipHash := clientIPHash(r)
	now := time.Now()
	a.searchMu.Lock()
	defer a.searchMu.Unlock()
	if a.searchHits == nil {
		a.searchHits = map[string][]time.Time{}
		a.searchSeen = map[string]time.Time{}
	}
	// Bersihkan entri basi sesekali supaya map tidak tumbuh liar.
	if len(a.searchSeen) > 4096 {
		for k, t := range a.searchSeen {
			if now.Sub(t) > searchRecordDedupeWindow {
				delete(a.searchSeen, k)
			}
		}
		for k, hits := range a.searchHits {
			if len(hits) == 0 || now.Sub(hits[len(hits)-1]) > time.Minute {
				delete(a.searchHits, k)
			}
		}
	}
	seenKey := ipHash + "|" + lang + "|" + keyword
	if t, ok := a.searchSeen[seenKey]; ok && now.Sub(t) < searchRecordDedupeWindow {
		return false
	}
	hits := a.searchHits[ipHash][:0]
	for _, t := range a.searchHits[ipHash] {
		if now.Sub(t) < time.Minute {
			hits = append(hits, t)
		}
	}
	if len(hits) >= searchRecordMaxPerMinute {
		a.searchHits[ipHash] = hits
		return false
	}
	a.searchHits[ipHash] = append(hits, now)
	a.searchSeen[seenKey] = now
	return true
}

// recordSearch mencatat satu pencarian publik (best-effort, tidak
// pernah menggagalkan halaman pencarian). pageNum >1 dilewati.
func (a *App) recordSearch(r *http.Request, lang, q string, pageNum, resultCount int) {
	if a.Store == nil || a.Store.DB == nil || !a.Installed() {
		return
	}
	if strings.TrimSpace(q) == "" || pageNum > 1 {
		return
	}
	if isBotUA(r.UserAgent()) {
		return
	}
	keyword, ok := models.NormalizeSearchKeyword(q)
	if !ok {
		return
	}
	// Pengguna login (admin/editor/author) tidak dicatat.
	if _, loggedIn := a.currentUser(r); loggedIn {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if !a.searchInsightsEnabled(ctx) {
		return
	}
	if !a.allowSearchRecord(r, lang, keyword) {
		return
	}
	if _, err := a.Store.RecordSearchQuery(ctx, effectiveHost(r), lang, q, resultCount); err != nil {
		log.Printf("catat wawasan pencarian gagal: %v", err)
	}
}

// purgeSearchInsights menghapus baris lewat retensi; dipanggil
// ticker fitur berkala. Diam saja bila database belum siap.
func (a *App) purgeSearchInsights(ctx context.Context) {
	if a.Store == nil || a.Store.DB == nil {
		return
	}
	if n, err := a.Store.PurgeSearchInsights(ctx, a.searchInsightsRetentionDays(ctx)); err == nil && n > 0 {
		log.Printf("retensi wawasan pencarian: %d kata kunci lama dihapus", n)
	}
}

// --- Halaman admin ---

type searchInsightsData struct {
	Page
	Enabled   bool
	Retention int
	Lang      string // filter: "" | id | en
	Days      int    // filter periode: 0 = semua
	Summary   models.SearchInsightSummary
	Top       []models.SearchInsight
	Zero      []models.SearchInsight
}

// AdminSearchInsights GET /admin/search-insights.
func (a *App) AdminSearchInsights(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	lang := r.URL.Query().Get("lang")
	if lang != "id" && lang != "en" {
		lang = ""
	}
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	switch days {
	case 7, 30, 90:
	default:
		days = 0
	}
	summary, err := a.Store.SearchInsightCounts(ctx, lang, days)
	if err != nil {
		a.serverError(w, "wawasan pencarian", err)
		return
	}
	top, err := a.Store.ListSearchInsights(ctx, lang, days, false, 50)
	if err != nil {
		a.serverError(w, "wawasan pencarian", err)
		return
	}
	zero, err := a.Store.ListSearchInsights(ctx, lang, days, true, 50)
	if err != nil {
		a.serverError(w, "wawasan pencarian", err)
		return
	}
	p := a.page(w, r, "Wawasan Pencarian — JuGoBlog")
	p.Active = "search-insights"
	a.render(w, "admin_search_insights", searchInsightsData{
		Page: p, Enabled: a.searchInsightsEnabled(ctx),
		Retention: a.searchInsightsRetentionDays(ctx),
		Lang:      lang, Days: days, Summary: summary, Top: top, Zero: zero,
	}, http.StatusOK)
}

func searchInsightsBack(w http.ResponseWriter, r *http.Request, flash, errMsg string) {
	vals := url.Values{}
	if lang := r.FormValue("lang"); lang == "id" || lang == "en" {
		vals.Set("lang", lang)
	}
	if days := r.FormValue("days"); days == "7" || days == "30" || days == "90" {
		vals.Set("days", days)
	}
	if flash != "" {
		vals.Set("flash", flash)
	}
	if errMsg != "" {
		vals.Set("error", errMsg)
	}
	target := "/admin/search-insights"
	if len(vals) > 0 {
		target += "?" + vals.Encode()
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// AdminSearchInsightsSettings POST /admin/search-insights/settings:
// toggle aktif/nonaktif + retensi hari. Menyimpan retensi yang
// lebih pendek langsung mem-purge baris yang lewat retensi baru.
func (a *App) AdminSearchInsightsSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	enabled := r.FormValue("enabled") == "1"
	retention, err := strconv.Atoi(strings.TrimSpace(r.FormValue("retention_days")))
	if err != nil || retention < searchInsightsRetentionMin || retention > searchInsightsRetentionMax {
		searchInsightsBack(w, r, "", fmt.Sprintf(
			"Retensi harus %d–%d hari.", searchInsightsRetentionMin, searchInsightsRetentionMax))
		return
	}
	enabledVal := "0"
	if enabled {
		enabledVal = "1"
	}
	if err := a.Store.SetSettings(ctx, map[string]string{
		searchInsightsSettingEnabled:   enabledVal,
		searchInsightsSettingRetention: strconv.Itoa(retention),
	}); err != nil {
		a.serverError(w, "pengaturan wawasan pencarian", err)
		return
	}
	purged, _ := a.Store.PurgeSearchInsights(ctx, retention)
	state := "dimatikan (pencarian pembaca tidak dicatat)"
	if enabled {
		state = "diaktifkan"
	}
	a.auditCurrent(r, "search_insights.settings", "search_insights", 0, "",
		fmt.Sprintf("enabled=%s retention=%d purged=%d", enabledVal, retention, purged))
	flash := fmt.Sprintf("Wawasan pencarian %s. Retensi %d hari.", state, retention)
	if purged > 0 {
		flash += fmt.Sprintf(" %d kata kunci lewat retensi dihapus.", purged)
	}
	searchInsightsBack(w, r, flash, "")
}

// searchDraftTitle judul awal draft dari kata kunci: huruf besar
// di awal tiap kata (kata kunci tersimpan huruf kecil).
func searchDraftTitle(keyword string) string {
	words := strings.Fields(keyword)
	for i, word := range words {
		runes := []rune(word)
		if len(runes) > 0 {
			runes[0] = unicode.ToUpper(runes[0])
		}
		words[i] = string(runes)
	}
	return strings.Join(words, " ")
}

// AdminSearchInsightDraft POST /admin/search-insights/{id}/draft:
// buat draft artikel dari kata kunci (judul awal dari kata kunci,
// bahasa mengikuti kata kunci, author = pengguna login, slug unik
// anti duplikat), lalu redirect ke editor. Klik berikutnya membuka
// draft yang sama, tidak membuat duplikat.
func (a *App) AdminSearchInsightDraft(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	entry, err := a.Store.GetSearchInsight(ctx, id)
	if err != nil {
		searchInsightsBack(w, r, "", "Kata kunci tidak ditemukan.")
		return
	}
	if entry.DraftPostID > 0 {
		if _, err := a.Store.GetPostAdmin(ctx, entry.DraftPostID); err == nil {
			http.Redirect(w, r, fmt.Sprintf(
				"/admin/posts/%d/edit?flash=%s", entry.DraftPostID,
				url.QueryEscape("Draft dari kata kunci ini sudah ada, dibuka kembali (tidak dibuat duplikat).")),
				http.StatusSeeOther)
			return
		}
	}
	user, _ := a.currentUser(r)
	title := searchDraftTitle(entry.Keyword)
	slug, err := a.Store.UniqueSlugLang(ctx, title, entry.Language)
	if err != nil {
		a.serverError(w, "buat draft dari kata kunci", err)
		return
	}
	content := fmt.Sprintf(
		"<p><em>Draft dibuat dari kata kunci pencarian pembaca: “%s” (%d× dicari, hasil terakhir %d). Ganti paragraf ini dengan isi artikel.</em></p>",
		html.EscapeString(entry.Keyword), entry.Searches, entry.LastResults)
	if entry.Language == "en" {
		content = fmt.Sprintf(
			"<p><em>Draft created from a reader search keyword: “%s” (searched %d×, last result count %d). Replace this paragraph with the article body.</em></p>",
			html.EscapeString(entry.Keyword), entry.Searches, entry.LastResults)
	}
	postID, err := a.Store.SavePost(ctx, models.Post{
		AuthorID:     user.ID,
		Type:         "post",
		Language:     entry.Language,
		Title:        title,
		Slug:         slug,
		ContentHTML:  content,
		Status:       "draft",
		FocusKeyword: entry.Keyword,
	})
	if err != nil {
		a.serverError(w, "buat draft dari kata kunci", err)
		return
	}
	_ = a.Store.MarkSearchInsightDraft(ctx, entry.ID, postID)
	a.auditCurrent(r, "search_insights.draft", "post", postID, title,
		"draft dari kata kunci pencarian: "+entry.Keyword)
	http.Redirect(w, r, fmt.Sprintf("/admin/posts/%d/edit?flash=%s", postID,
		url.QueryEscape("Draft dibuat dari kata kunci pencarian pembaca. Lengkapi isinya sebelum terbit.")),
		http.StatusSeeOther)
}

// AdminSearchInsightDelete POST /admin/search-insights/{id}/delete:
// hapus satu baris agregat.
func (a *App) AdminSearchInsightDelete(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	entry, err := a.Store.GetSearchInsight(r.Context(), id)
	if err != nil {
		searchInsightsBack(w, r, "", "Kata kunci tidak ditemukan.")
		return
	}
	if _, err := a.Store.DeleteSearchInsight(r.Context(), id); err != nil {
		a.serverError(w, "hapus kata kunci", err)
		return
	}
	a.auditCurrent(r, "search_insights.delete", "search_insights", id, entry.Keyword, "")
	searchInsightsBack(w, r, fmt.Sprintf("Kata kunci “%s” dihapus dari laporan.", entry.Keyword), "")
}

// AdminSearchInsightsPurge POST /admin/search-insights/purge:
// action=expired (lewat retensi) atau all (hapus semua data).
func (a *App) AdminSearchInsightsPurge(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var n int64
	var err error
	var flash string
	switch r.FormValue("action") {
	case "all":
		n, err = a.Store.ClearSearchInsights(ctx)
		flash = fmt.Sprintf("Semua data wawasan pencarian dihapus (%d kata kunci).", n)
	default: // expired
		retention := a.searchInsightsRetentionDays(ctx)
		n, err = a.Store.PurgeSearchInsights(ctx, retention)
		flash = fmt.Sprintf("Purge retensi %d hari selesai: %d kata kunci lama dihapus.", retention, n)
	}
	if err != nil {
		a.serverError(w, "purge wawasan pencarian", err)
		return
	}
	a.auditCurrent(r, "search_insights.purge", "search_insights", 0, "",
		fmt.Sprintf("action=%s deleted=%d", r.FormValue("action"), n))
	searchInsightsBack(w, r, flash, "")
}
