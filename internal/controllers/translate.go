package controllers

// Auto-translate artikel ID<->EN (kartu #44): tombol "Terjemahkan
// otomatis" membuat DRAFT pasangan bahasa lain — tidak pernah
// auto-publish, admin wajib review dulu di editor. Provider
// pluggable (internal/translate): default MyMemory gratis tanpa key
// (kuota harian terbatas), LibreTranslate self-host, DeepL, atau
// Google Cloud Translation resmi bila API key diisi. Pengaturan di
// halaman Sistem; env TRANSLATE_PROVIDER/LIBRETRANSLATE_URL/
// DEEPL_API_KEY/GOOGLE_TRANSLATE_API_KEY/MYMEMORY_EMAIL meng-override.
// API key tidak pernah ditampilkan ulang dan tidak masuk audit log.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/translate"
)

// Kunci settings Pengaturan Terjemahan.
const (
	settingTranslateProvider  = "translate_provider"
	settingTranslateLibreURL  = "translate_libre_url"
	settingTranslateEmail     = "translate_mymemory_email"
	settingTranslateDeepLKey  = "translate_deepl_key"
	settingTranslateGoogleKey = "translate_google_key"
)

// Batas auto-translate per user (in-memory): mencegah kuota provider
// habis karena klik beruntun.
const (
	translateRateMax    = 10
	translateRateWindow = time.Hour
	// Batas total satu aksi translate (artikel panjang = banyak chunk).
	translateTimeout = 5 * time.Minute
)

// translateSettingsView data kartu Pengaturan Terjemahan di Sistem.
// Key hanya dilaporkan ada/tidak, tidak pernah nilainya.
type translateSettingsView struct {
	Provider        string // efektif (env menang atas settings)
	ProviderFromEnv bool
	LibreURL        string
	LibreFromEnv    bool
	MyMemoryEmail   string
	EmailFromEnv    bool
	HasDeepLKey     bool
	DeepLFromEnv    bool
	HasGoogleKey    bool
	GoogleFromEnv   bool
}

// effectiveTranslateConfig menggabungkan settings admin + env override
// (env menang per field) menjadi konfigurasi provider + tampilan UI.
func (a *App) effectiveTranslateConfig(ctx context.Context) (translate.Config, translateSettingsView) {
	get := func(k string) string { v, _ := a.Store.GetSetting(ctx, k); return strings.TrimSpace(v) }
	cfg := translate.Config{
		Provider:      get(settingTranslateProvider),
		LibreURL:      get(settingTranslateLibreURL),
		MyMemoryEmail: get(settingTranslateEmail),
		DeepLKey:      get(settingTranslateDeepLKey),
		GoogleKey:     get(settingTranslateGoogleKey),
	}
	view := translateSettingsView{
		LibreURL:      cfg.LibreURL,
		MyMemoryEmail: cfg.MyMemoryEmail,
		HasDeepLKey:   cfg.DeepLKey != "",
		HasGoogleKey:  cfg.GoogleKey != "",
	}
	if a.Cfg.TranslateProvider != "" {
		cfg.Provider = a.Cfg.TranslateProvider
		view.ProviderFromEnv = true
	}
	if a.Cfg.LibreTranslateURL != "" {
		cfg.LibreURL = a.Cfg.LibreTranslateURL
		view.LibreURL = cfg.LibreURL
		view.LibreFromEnv = true
	}
	if a.Cfg.MyMemoryEmail != "" {
		cfg.MyMemoryEmail = a.Cfg.MyMemoryEmail
		view.MyMemoryEmail = cfg.MyMemoryEmail
		view.EmailFromEnv = true
	}
	if a.Cfg.DeepLAPIKey != "" {
		cfg.DeepLKey = a.Cfg.DeepLAPIKey
		view.HasDeepLKey = true
		view.DeepLFromEnv = true
	}
	if a.Cfg.GoogleTranslateKey != "" {
		cfg.GoogleKey = a.Cfg.GoogleTranslateKey
		view.HasGoogleKey = true
		view.GoogleFromEnv = true
	}
	view.Provider = strings.ToLower(strings.TrimSpace(cfg.Provider))
	if view.Provider == "" {
		view.Provider = "mymemory"
	}
	cfg.Provider = view.Provider
	return cfg, view
}

// allowTranslate rate-limit sederhana per user; true bila boleh jalan
// (sekaligus mencatat percobaan ini).
func (a *App) allowTranslate(userID int64) bool {
	now := time.Now()
	a.translateMu.Lock()
	defer a.translateMu.Unlock()
	if a.translateHits == nil {
		a.translateHits = map[int64][]time.Time{}
	}
	cutoff := now.Add(-translateRateWindow)
	hits := a.translateHits[userID][:0]
	for _, t := range a.translateHits[userID] {
		if t.After(cutoff) {
			hits = append(hits, t)
		}
	}
	if len(hits) >= translateRateMax {
		a.translateHits[userID] = hits
		return false
	}
	a.translateHits[userID] = append(hits, now)
	return true
}

func redirectPostError(w http.ResponseWriter, r *http.Request, id int64, msg string) {
	http.Redirect(w, r, fmt.Sprintf("/admin/posts/%d/edit?error=%s", id, url.QueryEscape(msg)), http.StatusSeeOther)
}

// AutoTranslatePost membuat draft pasangan bahasa lain dari artikel
// sumber. Hasil selalu draft; pasangan yang sudah ada ditolak.
func (a *App) AutoTranslatePost(w http.ResponseWriter, r *http.Request) {
	user, ok := a.currentUser(r)
	if !ok {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	ctx := r.Context()
	src, err := a.Store.GetPostAdmin(ctx, id)
	if errors.Is(err, models.ErrPostNotFound) {
		a.NotFound(w, r)
		return
	}
	if err != nil {
		a.serverError(w, "auto-translate", err)
		return
	}
	if !canAccessPost(user, src) {
		forbid(w)
		return
	}
	from := src.Lang()
	to := "en"
	if from == "en" {
		to = "id"
	}
	if counterpart, exists := a.Store.TranslationCounterpartAdmin(ctx, src); exists {
		redirectPostError(w, r, id, fmt.Sprintf(
			"Pasangan bahasa %s sudah ada: %q (status %s). Auto-translate ditolak supaya tidak menimpa — edit pasangan itu langsung, atau hapus/lepas tautannya dulu.",
			strings.ToUpper(counterpart.Lang()), counterpart.Title, counterpart.Status))
		return
	}
	if !a.allowTranslate(user.ID) {
		redirectPostError(w, r, id, fmt.Sprintf(
			"Batas auto-translate tercapai (maks %d kali per jam per user). Coba lagi nanti.", translateRateMax))
		return
	}
	cfg, _ := a.effectiveTranslateConfig(ctx)
	provider, err := translate.New(cfg)
	if err != nil {
		redirectPostError(w, r, id, "Auto-translate gagal: "+err.Error())
		return
	}

	tctx, cancel := context.WithTimeout(ctx, translateTimeout)
	defer cancel()
	tr := func(text string) (string, error) {
		return translate.TranslateText(tctx, provider, text, from, to)
	}
	// Semua field diterjemahkan dulu; satu saja gagal = tidak ada
	// draft setengah jadi.
	title, err := tr(src.Title)
	if err == nil {
		var excerpt, metaTitle, metaDesc, focus, content string
		if excerpt, err = tr(src.Excerpt); err == nil {
			if metaTitle, err = tr(src.MetaTitle); err == nil {
				if metaDesc, err = tr(src.MetaDescription); err == nil {
					if focus, err = tr(src.FocusKeyword); err == nil {
						content, err = translate.TranslateHTML(tctx, provider, src.ContentHTML, from, to)
					}
				}
			}
		}
		if err == nil {
			slug, serr := a.Store.UniqueSlugLang(ctx, title, to)
			if serr != nil {
				err = serr
			} else {
				draft := models.Post{
					AuthorID:        src.AuthorID,
					CategoryID:      src.CategoryID,
					Type:            src.Type,
					Language:        to,
					TranslationOfID: src.ID,
					Title:           title,
					Slug:            slug,
					Excerpt:         excerpt,
					ContentHTML:     content,
					Status:          "draft", // selalu draft, tidak pernah auto-publish
					FeaturedImageID: src.FeaturedImageID,
					OGImageID:       src.OGImageID,
					MetaTitle:       metaTitle,
					MetaDescription: metaDesc,
					FocusKeyword:    focus,
					// CanonicalURL sengaja tidak disalin (milik bahasa sumber).
					Tags: src.Tags,
				}
				var newID int64
				newID, err = a.Store.SavePost(ctx, draft)
				if err == nil {
					a.auditCurrent(r, "post.translate", "post", newID, title,
						fmt.Sprintf("sumber #%d (%s) -> draft #%d (%s), provider %s",
							src.ID, from, newID, to, provider.Name()))
					flash := fmt.Sprintf("Draft terjemahan %s dibuat dari %q via %s. Review dan perbaiki dulu sebelum publish — hasil mesin tidak selalu akurat.",
						strings.ToUpper(to), src.Title, provider.Name())
					http.Redirect(w, r, fmt.Sprintf("/admin/posts/%d/edit?flash=%s", newID, url.QueryEscape(flash)), http.StatusSeeOther)
					return
				}
			}
		}
	}
	redirectPostError(w, r, id, "Auto-translate gagal, tidak ada draft dibuat: "+err.Error())
}

// SaveTranslateSettings menyimpan Pengaturan Terjemahan (admin saja).
// Field API key kosong = tidak diubah.
func (a *App) SaveTranslateSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.FormValue("translate_provider")))
	switch provider {
	case "mymemory", "libretranslate", "deepl", "google":
	default:
		a.renderSystem(w, r, "", "Provider terjemahan tidak dikenal.", http.StatusBadRequest)
		return
	}
	libreURL := strings.TrimSpace(r.FormValue("translate_libre_url"))
	if libreURL != "" {
		u, err := url.Parse(libreURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			a.renderSystem(w, r, "", "Endpoint LibreTranslate harus URL http/https yang valid.", http.StatusBadRequest)
			return
		}
	}
	email := strings.TrimSpace(r.FormValue("translate_mymemory_email"))
	if email != "" && !strings.Contains(email, "@") {
		a.renderSystem(w, r, "", "Email MyMemory tidak valid.", http.StatusBadRequest)
		return
	}
	vals := map[string]string{
		settingTranslateProvider: provider,
		settingTranslateLibreURL: libreURL,
		settingTranslateEmail:    email,
	}
	if key := strings.TrimSpace(r.FormValue("translate_deepl_key")); key != "" {
		vals[settingTranslateDeepLKey] = key
	}
	if key := strings.TrimSpace(r.FormValue("translate_google_key")); key != "" {
		vals[settingTranslateGoogleKey] = key
	}
	if err := a.Store.SetSettings(r.Context(), vals); err != nil {
		a.renderSystem(w, r, "", "Gagal menyimpan Pengaturan Terjemahan: "+err.Error(), http.StatusInternalServerError)
		return
	}
	// Audit hanya provider-nya; key tidak pernah dicatat.
	a.auditCurrent(r, "settings.translate", "settings", 0, "Pengaturan Terjemahan", "provider: "+provider)
	http.Redirect(w, r, "/admin/system?flash="+url.QueryEscape("Pengaturan Terjemahan tersimpan."), http.StatusSeeOther)
}

// DeleteTranslateKey menghapus API key tersimpan (admin saja). Key dari
// env tidak terpengaruh dan tetap aktif sampai env diubah operator.
func (a *App) DeleteTranslateKey(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	which := r.FormValue("which")
	key := ""
	label := ""
	switch which {
	case "deepl":
		key, label = settingTranslateDeepLKey, "DeepL"
	case "google":
		key, label = settingTranslateGoogleKey, "Google Cloud Translation"
	default:
		a.renderSystem(w, r, "", "Key yang mau dihapus tidak dikenal.", http.StatusBadRequest)
		return
	}
	if err := a.Store.SetSettings(r.Context(), map[string]string{key: ""}); err != nil {
		a.renderSystem(w, r, "", "Gagal menghapus API key: "+err.Error(), http.StatusInternalServerError)
		return
	}
	a.auditCurrent(r, "settings.translate_key_delete", "settings", 0, "Pengaturan Terjemahan", "hapus key "+which)
	http.Redirect(w, r, "/admin/system?flash="+url.QueryEscape("API key "+label+" tersimpan dihapus."), http.StatusSeeOther)
}
