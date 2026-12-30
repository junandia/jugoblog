// Package routes mendaftarkan semua URL aplikasi ke controller-nya.
// Pola URL mengikuti WordPress: /, /{slug}/, /kategori/{slug}/, dst.
package routes

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/junandia/jugoblog/internal/controllers"
	"github.com/junandia/jugoblog/web"
)

// New membuat handler berisi seluruh route JuGoBlog + middleware
// security header dan noindex staging.
func New(app *controllers.App) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", app.Index)
	mux.HandleFunc("GET /healthz", app.Health)
	mux.HandleFunc("GET /healthz/detail", app.HealthDetail)
	mux.HandleFunc("GET /sitemap.xml", app.Sitemap)
	mux.HandleFunc("GET /sitemap-images.xml", app.SitemapImages)
	mux.HandleFunc("GET /sitemap-news.xml", app.SitemapNews)
	mux.HandleFunc("GET /robots.txt", app.Robots)
	mux.HandleFunc("GET /ads.txt", app.AdsTxt)
	mux.HandleFunc("GET /feed/{$}", app.Feed)
	mux.HandleFunc("GET /feed", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/feed/", http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /cari/{$}", app.Search)
	mux.HandleFunc("GET /cari", app.Search)
	mux.HandleFunc("GET /kategori/{slug}/{$}", app.Archive("kategori"))
	mux.HandleFunc("GET /tag/{slug}/{$}", app.Archive("tag"))
	mux.HandleFunc("GET /author/{slug}/{$}", app.Archive("author"))
	mux.HandleFunc("GET /seri/{slug}/{$}", app.SeriesArchive("id"))
	mux.HandleFunc("GET /kategori/{slug}/feed/{$}", app.ArchiveFeed("kategori", "id"))
	mux.HandleFunc("GET /tag/{slug}/feed/{$}", app.ArchiveFeed("tag", "id"))
	mux.HandleFunc("GET /author/{slug}/feed/{$}", app.ArchiveFeed("author", "id"))
	// Bilingual: versi Inggris di prefix /en/ (subdomain en. butuh
	// DNS/sertifikat terpisah; prefix bisa dipetakan nanti).
	mux.HandleFunc("GET /en/{$}", app.IndexLang("en"))
	mux.HandleFunc("GET /en", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/en/", http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /en/feed/{$}", app.FeedLang("en"))
	mux.HandleFunc("GET /en/cari/{$}", app.SearchLang("en"))
	mux.HandleFunc("GET /en/cari", app.SearchLang("en"))
	mux.HandleFunc("GET /en/category/{slug}/{$}", app.ArchiveLang("kategori", "en"))
	mux.HandleFunc("GET /en/tag/{slug}/{$}", app.ArchiveLang("tag", "en"))
	mux.HandleFunc("GET /en/author/{slug}/{$}", app.ArchiveLang("author", "en"))
	mux.HandleFunc("GET /en/series/{slug}/{$}", app.SeriesArchive("en"))
	mux.HandleFunc("GET /en/category/{slug}/feed/{$}", app.ArchiveFeed("kategori", "en"))
	mux.HandleFunc("GET /en/tag/{slug}/feed/{$}", app.ArchiveFeed("tag", "en"))
	mux.HandleFunc("GET /en/author/{slug}/feed/{$}", app.ArchiveFeed("author", "en"))
	// Gambar OG otomatis (kartu #66): hanya artikel terbit, draft
	// 404; pratinjau editor di /admin/og-preview.png (login wajib).
	mux.HandleFunc("GET /og/{file}", app.OGImagePublic("id"))
	mux.HandleFunc("GET /en/og/{file}", app.OGImagePublic("en"))
	mux.HandleFunc("GET /en/{slug}/{$}", app.ShowPostLang("en"))
	mux.HandleFunc("GET /en/{slug}", app.RedirectToSlash)
	mux.HandleFunc("POST /{slug}/komentar", app.RequireCSRF(app.SubmitCommentLang("id")))
	mux.HandleFunc("POST /en/{slug}/komentar", app.RequireCSRF(app.SubmitCommentLang("en")))
	mux.HandleFunc("GET /ab/{id}/click", app.ABClick)
	mux.HandleFunc("POST /newsletter/subscribe", app.RequireCSRF(app.SubscribeNewsletter))
	mux.HandleFunc("GET /newsletter/konfirmasi", app.ConfirmNewsletter)
	mux.HandleFunc("GET /newsletter/unsubscribe", app.UnsubscribeNewsletter)
	mux.HandleFunc("GET /kontak/{$}", app.ContactPage("id"))
	mux.HandleFunc("GET /kontak", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/kontak/", http.StatusMovedPermanently)
	})
	mux.HandleFunc("POST /kontak/{$}", app.RequireCSRF(app.SubmitContactForm("id")))
	mux.HandleFunc("GET /en/contact/{$}", app.ContactPage("en"))
	mux.HandleFunc("POST /en/contact/{$}", app.RequireCSRF(app.SubmitContactForm("en")))
	// Shortlink afiliasi (kartu #68): DEFAULT OFF TOTAL — handler
	// menjawab 404 selama fitur mati/tautan nonaktif, 302 hanya
	// bila admin mengaktifkan manual dengan konfirmasi AdSense.
	mux.HandleFunc("GET /go/{slug}/{$}", app.AffiliateRedirect)
	mux.HandleFunc("GET /go/{slug}", app.AffiliateRedirect)
	mux.HandleFunc("GET /form/{slug}/{$}", app.PublicFormPage)
	mux.HandleFunc("POST /form/{slug}/{$}", app.RequireCSRF(app.SubmitPublicForm))
	mux.HandleFunc("GET /membership", app.MembershipPage)
	mux.HandleFunc("POST /membership/register", app.RequireCSRF(app.MemberRegister))
	mux.HandleFunc("POST /membership/login", app.RequireCSRF(app.MemberLogin))
	mux.HandleFunc("POST /membership/logout", app.RequireCSRF(app.MemberLogout))
	mux.HandleFunc("POST /membership/checkout", app.RequireCSRF(app.MemberCheckout))
	mux.HandleFunc("POST /membership/webhook", app.PaymentWebhook)
	mux.HandleFunc("GET /api/v1/posts", app.APIv1ListPosts)
	mux.HandleFunc("GET /api/v1/posts/{slug}", app.APIv1GetPost)
	mux.HandleFunc("POST /api/v1/posts", app.APIv1CreatePost)
	mux.HandleFunc("PUT /api/v1/posts/{id}", app.APIv1UpdatePost)
	mux.HandleFunc("DELETE /api/v1/posts/{id}", app.APIv1DeletePost)
	mux.HandleFunc("GET /api/v1/categories", app.APIv1Categories)
	mux.HandleFunc("GET /api/v1/tags", app.APIv1Tags)
	mux.HandleFunc("GET /api/v1/series", app.APIv1Series)
	mux.HandleFunc("GET /manifest.webmanifest", app.Manifest)
	mux.HandleFunc("GET /offline", app.OfflinePage)
	mux.HandleFunc("GET /produk", app.ProductsPage)
	mux.HandleFunc("GET /produk/{id}/beli", app.ProductBuy)
	mux.HandleFunc("GET /donasi", app.DonationPage)
	mux.HandleFunc("POST /api/posts", app.APICreatePost)
	// MCP Streamable HTTP (agent AI): POST JSON-RPC ber-Bearer token;
	// GET/DELETE dijawab handler 405 (stateless, tanpa SSE server).
	mux.HandleFunc("POST /mcp", app.MCPHTTP)
	mux.HandleFunc("GET /mcp", app.MCPHTTP)
	mux.HandleFunc("DELETE /mcp", app.MCPHTTP)
	mux.HandleFunc("GET /install/{$}", app.InstallForm)
	mux.HandleFunc("GET /install", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/install/", http.StatusMovedPermanently)
	})
	mux.HandleFunc("POST /install/{$}", app.InstallPost)
	mux.HandleFunc("POST /install", app.InstallPost)
	// Status installer boleh ditanya kapan pun; subpath/method lain
	// di bawah /install/ ditolak total setelah terinstall (tercatat log).
	mux.HandleFunc("GET /install/status", app.InstallStatus)

	admin := func(h http.HandlerFunc) http.HandlerFunc {
		return app.RequireAuth(app.RequireCSRF(h))
	}
	// adminOnly: khusus role admin (Sistem, Pengguna & Role, Audit,
	// Monitoring, Redirect); editor/author ditolak 403.
	adminOnly := func(h http.HandlerFunc) http.HandlerFunc {
		return app.RequireAuth(app.RequireAdminRole(app.RequireCSRF(h)))
	}
	// contentManager: admin/editor mengelola konten semua user
	// (kategori/tag); author ditolak 403.
	contentManager := func(h http.HandlerFunc) http.HandlerFunc {
		return app.RequireAuth(app.RequireRole("admin", "editor")(app.RequireCSRF(h)))
	}
	mux.HandleFunc("GET /admin/login", app.LoginForm)
	mux.HandleFunc("POST /admin/login", app.RequireCSRF(app.Login))
	mux.HandleFunc("GET /admin/login/2fa", app.Login2FAForm)
	mux.HandleFunc("POST /admin/login/2fa", app.RequireCSRF(app.Login2FA))
	mux.HandleFunc("POST /admin/logout", admin(app.Logout))
	mux.HandleFunc("GET /admin/{$}", admin(app.Dashboard))
	mux.HandleFunc("GET /admin", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/admin/", http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /admin/posts", admin(app.AdminPosts))
	mux.HandleFunc("GET /admin/posts/new", admin(app.NewPostForm))
	mux.HandleFunc("POST /admin/posts/new", admin(app.SavePost))
	mux.HandleFunc("GET /admin/posts/{id}/edit", admin(app.EditPostForm))
	mux.HandleFunc("POST /admin/posts/{id}/edit", admin(app.SavePost))
	mux.HandleFunc("GET /admin/posts/{id}/delete", admin(app.DeletePostForm))
	mux.HandleFunc("POST /admin/posts/{id}/delete", admin(app.DeletePost))
	mux.HandleFunc("POST /admin/posts/{id}/translate", admin(app.AutoTranslatePost))
	mux.HandleFunc("GET /admin/posts/{id}/revisions/{revID}", admin(app.ViewRevision))
	mux.HandleFunc("POST /admin/posts/{id}/revisions/{revID}/restore", admin(app.RestoreRevision))
	mux.HandleFunc("POST /admin/seo-check", admin(app.SEOCheck))
	// Pratinjau gambar OG otomatis di editor (kartu #66): semua
	// role login, teks dari form sendiri, respons no-store.
	mux.HandleFunc("GET /admin/og-preview.png", admin(app.OGPreview))
	// Workflow editorial (kartu #61): kalender semua role (author
	// hanya artikel sendiri di handler), aksi workflow/komentar
	// internal/reviewer per artikel dengan CSRF + cek akses handler.
	mux.HandleFunc("GET /admin/calendar", admin(app.EditorialCalendar))
	mux.HandleFunc("POST /admin/posts/{id}/workflow", admin(app.PostWorkflowAction))
	mux.HandleFunc("POST /admin/posts/{id}/reviewer", admin(app.AssignReviewer))
	mux.HandleFunc("POST /admin/posts/{id}/editorial-comments", admin(app.AddEditorialComment))
	mux.HandleFunc("GET /admin/comments", contentManager(app.AdminComments))
	mux.HandleFunc("POST /admin/comments/settings", contentManager(app.AdminCommentSettings))
	mux.HandleFunc("POST /admin/comments/{id}/action", contentManager(app.AdminCommentAction))
	mux.HandleFunc("GET /admin/analytics", contentManager(app.AdminAnalytics))
	// Audit konten se-situs: admin/editor (data semua penulis),
	// author 403 — pola sama dengan Komentar/Analytics.
	mux.HandleFunc("GET /admin/content-audit", contentManager(app.AdminContentAudit))
	mux.HandleFunc("GET /admin/content-audit/export", contentManager(app.AdminContentAuditExport))
	mux.HandleFunc("POST /admin/content-audit/insert-link", contentManager(app.AdminContentAuditInsertLink))
	// Monitor broken link + log 404 (kartu #62): admin/editor
	// melihat/memindai/menandai/memperbaiki link; membuat
	// redirect tetap khusus admin seperti Redirect Manager.
	mux.HandleFunc("GET /admin/link-monitor", contentManager(app.AdminLinkMonitor))
	mux.HandleFunc("POST /admin/link-monitor/scan", contentManager(app.AdminLinkScan))
	mux.HandleFunc("POST /admin/link-monitor/notfound/{id}/action", contentManager(app.AdminNotFoundAction))
	mux.HandleFunc("POST /admin/link-monitor/notfound/{id}/redirect", adminOnly(app.AdminNotFoundRedirect))
	mux.HandleFunc("POST /admin/link-monitor/broken/{id}/action", contentManager(app.AdminBrokenLinkAction))
	mux.HandleFunc("POST /admin/link-monitor/broken/{id}/fix", contentManager(app.AdminBrokenLinkFix))
	mux.HandleFunc("POST /admin/link-monitor/broken/{id}/redirect", adminOnly(app.AdminBrokenLinkRedirect))
	// Wawasan pencarian pembaca (kartu #67): admin/editor melihat
	// kata kunci teratas + hasil-kosong, membuat draft dari kata
	// kunci, mengatur toggle/retensi, menghapus/purge; author 403.
	mux.HandleFunc("GET /admin/search-insights", contentManager(app.AdminSearchInsights))
	mux.HandleFunc("POST /admin/search-insights/settings", contentManager(app.AdminSearchInsightsSettings))
	mux.HandleFunc("POST /admin/search-insights/purge", contentManager(app.AdminSearchInsightsPurge))
	mux.HandleFunc("POST /admin/search-insights/{id}/draft", contentManager(app.AdminSearchInsightDraft))
	mux.HandleFunc("POST /admin/search-insights/{id}/delete", contentManager(app.AdminSearchInsightDelete))
	// Tautan afiliasi (kartu #68): admin mengelola (CRUD, toggle
	// fitur berkonfirmasi AdSense, ekspor, cek tujuan), editor
	// hanya melihat daftar + menyisipkan dari editor artikel,
	// author 403 total.
	mux.HandleFunc("GET /admin/affiliate", contentManager(app.AdminAffiliate))
	mux.HandleFunc("POST /admin/affiliate/settings", adminOnly(app.AdminAffiliateSettings))
	mux.HandleFunc("POST /admin/affiliate", adminOnly(app.AdminAffiliateCreate))
	mux.HandleFunc("GET /admin/affiliate/export", adminOnly(app.AdminAffiliateExport))
	mux.HandleFunc("POST /admin/affiliate/check", adminOnly(app.AdminAffiliateCheck))
	mux.HandleFunc("GET /admin/affiliate/{id}/edit", adminOnly(app.AdminAffiliateEdit))
	mux.HandleFunc("POST /admin/affiliate/{id}", adminOnly(app.AdminAffiliateSave))
	mux.HandleFunc("POST /admin/affiliate/{id}/toggle", adminOnly(app.AdminAffiliateToggle))
	mux.HandleFunc("POST /admin/affiliate/{id}/delete", adminOnly(app.AdminAffiliateDelete))
	mux.HandleFunc("POST /admin/analytics/ab", contentManager(app.AdminCreateABTest))
	mux.HandleFunc("POST /admin/analytics/ab/{id}/finish", contentManager(app.AdminFinishABTest))
	// Formulir/kontak: kiriman berisi data pribadi pengirim,
	// khusus admin seperti Newsletter.
	mux.HandleFunc("GET /admin/forms", adminOnly(app.AdminForms))
	mux.HandleFunc("POST /admin/forms", adminOnly(app.AdminSaveForm))
	mux.HandleFunc("POST /admin/forms/settings", adminOnly(app.AdminFormSettings))
	mux.HandleFunc("GET /admin/forms/submissions", adminOnly(app.AdminFormSubmissions))
	mux.HandleFunc("POST /admin/forms/submissions/{id}/action", adminOnly(app.AdminFormSubmissionAction))
	mux.HandleFunc("GET /admin/forms/{id}/edit", adminOnly(app.AdminEditForm))
	mux.HandleFunc("POST /admin/forms/{id}", adminOnly(app.AdminSaveForm))
	mux.HandleFunc("POST /admin/forms/{id}/delete", adminOnly(app.AdminDeleteForm))
	mux.HandleFunc("POST /admin/forms/{id}/fields", adminOnly(app.AdminSaveFormField))
	mux.HandleFunc("POST /admin/forms/{id}/fields/{fieldID}/delete", adminOnly(app.AdminDeleteFormField))
	mux.HandleFunc("GET /admin/newsletter", adminOnly(app.AdminNewsletter))
	mux.HandleFunc("POST /admin/newsletter/settings", adminOnly(app.AdminNewsletterSettings))
	mux.HandleFunc("POST /admin/newsletter/campaigns", adminOnly(app.AdminCreateCampaign))
	mux.HandleFunc("POST /admin/newsletter/shares", adminOnly(app.AdminCreateShare))
	mux.HandleFunc("POST /admin/newsletter/process", adminOnly(app.AdminProcessJobs))
	mux.HandleFunc("GET /admin/sites", adminOnly(app.AdminSites))
	mux.HandleFunc("POST /admin/sites/theme", adminOnly(app.AdminSaveTheme))
	mux.HandleFunc("POST /admin/sites", adminOnly(app.AdminSaveSite))
	mux.HandleFunc("POST /admin/sites/assign", adminOnly(app.AdminAssignPostSite))
	mux.HandleFunc("GET /admin/customize", adminOnly(app.AdminCustomize))
	mux.HandleFunc("POST /admin/customize", adminOnly(app.AdminSaveCustomize))
	mux.HandleFunc("POST /admin/customize/preview", adminOnly(app.AdminCustomizePreview))
	mux.HandleFunc("POST /admin/customize/reset", adminOnly(app.AdminResetCustomize))
	mux.HandleFunc("GET /admin/membership", adminOnly(app.AdminMembership))
	mux.HandleFunc("POST /admin/membership/payment", adminOnly(app.AdminPaymentSettings))
	mux.HandleFunc("POST /admin/membership/plans", adminOnly(app.AdminSavePlan))
	mux.HandleFunc("POST /admin/membership/coupons", adminOnly(app.AdminSaveCoupon))
	mux.HandleFunc("POST /admin/membership/paywall", adminOnly(app.AdminSetPaywall))
	mux.HandleFunc("POST /admin/membership/orders/{id}/paid", adminOnly(app.AdminMarkOrderPaid))
	mux.HandleFunc("GET /admin/api", adminOnly(app.AdminAPI))
	mux.HandleFunc("POST /admin/api/tokens", adminOnly(app.AdminCreateAPIToken))
	mux.HandleFunc("POST /admin/api/tokens/{id}/revoke", adminOnly(app.AdminRevokeAPIToken))
	mux.HandleFunc("POST /admin/api/webhooks", adminOnly(app.AdminSaveWebhook))
	mux.HandleFunc("POST /admin/api/webhooks/process", adminOnly(app.AdminProcessWebhooks))
	mux.HandleFunc("POST /admin/api/webhooks/{id}/toggle", adminOnly(app.AdminWebhookToggle))
	mux.HandleFunc("POST /admin/api/webhooks/{id}/delete", adminOnly(app.AdminWebhookDelete))
	mux.HandleFunc("GET /admin/portable", adminOnly(app.AdminPortable))
	mux.HandleFunc("GET /admin/export", adminOnly(app.AdminExport))
	mux.HandleFunc("POST /admin/import", adminOnly(app.AdminImport))
	mux.HandleFunc("GET /admin/products", adminOnly(app.AdminProducts))
	mux.HandleFunc("POST /admin/products", adminOnly(app.AdminSaveProduct))
	mux.HandleFunc("POST /admin/products/donation", adminOnly(app.AdminDonationSettings))
	mux.HandleFunc("POST /admin/products/{id}/delete", adminOnly(app.AdminDeleteProduct))
	mux.HandleFunc("GET /admin/media", admin(app.MediaLibrary))
	mux.HandleFunc("POST /admin/media", admin(app.UploadMedia))
	mux.HandleFunc("POST /admin/media/{id}/alt", admin(app.UpdateMediaAlt))
	mux.HandleFunc("POST /admin/media/{id}/delete", admin(app.DeleteMedia))
	mux.HandleFunc("POST /admin/media/regenerate", admin(app.RegenerateMedia))
	mux.HandleFunc("POST /admin/media/{id}/regenerate", admin(app.RegenerateOneMedia))
	mux.HandleFunc("GET /admin/taxonomy", contentManager(app.Taxonomy))
	mux.HandleFunc("POST /admin/categories", contentManager(app.CreateCategory))
	mux.HandleFunc("POST /admin/categories/{id}/delete", contentManager(app.DeleteCategory))
	mux.HandleFunc("POST /admin/tags", contentManager(app.CreateTag))
	mux.HandleFunc("POST /admin/tags/{id}/delete", contentManager(app.DeleteTag))
	// Seri artikel (kartu #63): CRUD + urutan admin/editor seperti
	// kategori/tag; author menetapkan seri dari editor artikelnya.
	mux.HandleFunc("GET /admin/series", contentManager(app.AdminSeries))
	mux.HandleFunc("POST /admin/series", contentManager(app.AdminCreateSeries))
	mux.HandleFunc("GET /admin/series/{id}/edit", contentManager(app.AdminEditSeries))
	mux.HandleFunc("POST /admin/series/{id}", contentManager(app.AdminSaveSeries))
	mux.HandleFunc("POST /admin/series/{id}/order", contentManager(app.AdminSaveSeriesOrder))
	mux.HandleFunc("POST /admin/series/{id}/delete", contentManager(app.AdminDeleteSeries))
	mux.HandleFunc("GET /admin/users", adminOnly(app.Users))
	mux.HandleFunc("POST /admin/users", adminOnly(app.CreateUser))
	mux.HandleFunc("GET /admin/users/{id}/edit", adminOnly(app.EditUserForm))
	mux.HandleFunc("POST /admin/users/{id}/edit", adminOnly(app.UpdateUser))
	mux.HandleFunc("POST /admin/users/{id}/password", adminOnly(app.ResetUserPassword))
	mux.HandleFunc("POST /admin/users/{id}/delete", adminOnly(app.DeleteUser))
	mux.HandleFunc("GET /admin/profile", admin(app.Profile))
	// Profil author sendiri (kartu #64): semua role, hanya profil
	// sendiri; role/email/status tidak bisa diubah dari sini.
	mux.HandleFunc("POST /admin/profile", admin(app.UpdateOwnProfile))
	mux.HandleFunc("POST /admin/profile/2fa/start", admin(app.StartTOTPSetup))
	mux.HandleFunc("POST /admin/profile/2fa/verify", admin(app.VerifyTOTPSetup))
	mux.HandleFunc("POST /admin/profile/2fa/cancel", admin(app.CancelTOTPSetup))
	mux.HandleFunc("POST /admin/profile/2fa/disable", admin(app.DisableTOTP))
	mux.HandleFunc("POST /admin/profile/2fa/recovery", admin(app.RegenerateRecoveryCodes))
	// IndexNow (kartu #65): khusus admin (kunci situs tampil di
	// halaman ini untuk verifikasi pemilik).
	mux.HandleFunc("GET /admin/indexnow", adminOnly(app.AdminIndexNow))
	mux.HandleFunc("POST /admin/indexnow/settings", adminOnly(app.AdminIndexNowSettings))
	mux.HandleFunc("POST /admin/indexnow/generate-key", adminOnly(app.AdminIndexNowGenerateKey))
	mux.HandleFunc("POST /admin/indexnow/process", adminOnly(app.AdminIndexNowProcess))
	mux.HandleFunc("GET /admin/redirects", adminOnly(app.Redirects))
	mux.HandleFunc("POST /admin/redirects", adminOnly(app.SaveRedirect))
	mux.HandleFunc("GET /admin/redirects/{id}/edit", adminOnly(app.EditRedirectForm))
	mux.HandleFunc("POST /admin/redirects/{id}/edit", adminOnly(app.SaveRedirect))
	mux.HandleFunc("POST /admin/redirects/{id}/delete", adminOnly(app.DeleteRedirect))
	mux.HandleFunc("GET /admin/audit", adminOnly(app.AuditLog))
	mux.HandleFunc("GET /admin/monitoring", adminOnly(app.Monitoring))
	mux.HandleFunc("POST /admin/monitoring/alert", adminOnly(app.SaveAlertSettings))
	mux.HandleFunc("POST /admin/monitoring/alert/test", adminOnly(app.TestAlert))
	mux.HandleFunc("POST /admin/monitoring/noindex", adminOnly(app.SaveNoIndexSetting))
	mux.HandleFunc("GET /admin/system", adminOnly(app.System))
	mux.HandleFunc("POST /admin/system/check-update", adminOnly(app.CheckUpdate))
	mux.HandleFunc("POST /admin/system/upgrade", adminOnly(app.Upgrade))
	mux.HandleFunc("POST /admin/system/refresh", adminOnly(app.RefreshInstall))
	mux.HandleFunc("POST /admin/system/reinstall", adminOnly(app.ReinstallClean))
	mux.HandleFunc("POST /admin/system/translate", adminOnly(app.SaveTranslateSettings))
	mux.HandleFunc("POST /admin/system/translate/delete-key", adminOnly(app.DeleteTranslateKey))
	mux.HandleFunc("POST /admin/system/backup", adminOnly(app.BackupNow))
	mux.HandleFunc("POST /admin/system/restore", adminOnly(app.RestoreBackup))

	mux.HandleFunc("GET /{slug}/{$}", app.ShowPost)
	mux.HandleFunc("GET /{slug}", app.RedirectToSlash)
	mux.HandleFunc("GET /", app.NotFound)

	static := http.StripPrefix("/static/", web.StaticHandler())
	uploads := http.StripPrefix("/uploads/", uploadsHandler(app.Cfg.UploadDir))
	return app.MonitoringMiddleware(app.AnalyticsMiddleware(securityHeaders(app, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		isInstall := r.URL.Path == "/install" || strings.HasPrefix(r.URL.Path, "/install/")
		// Belum terinstall: semua route (kecuali installer, aset statis,
		// healthz) diarahkan ke wizard seperti wp-install WordPress.
		if !app.Installed() && !isInstall &&
			!strings.HasPrefix(r.URL.Path, "/static/") && r.URL.Path != "/healthz" && r.URL.Path != "/healthz/detail" {
			http.Redirect(w, r, "/install/", http.StatusFound)
			return
		}
		// Request biasa memegang RLock supaya pergantian Store/Cfg saat
		// installer selesai tidak balapan dengan handler lain. POST
		// installer sendiri mengambil Lock di dalam handler.
		isReinstall := r.URL.Path == "/admin/system/reinstall" && r.Method == http.MethodPost
		if !(isInstall && r.Method == http.MethodPost) && !isReinstall {
			app.RLock()
			defer app.RUnlock()
		}
		// Subpath/method installer selain wizard + status ditolak di
		// middleware (pola wildcard mux konflik dengan /{slug}/).
		isInstallExact := (r.URL.Path == "/install/" || r.URL.Path == "/install") &&
			(r.Method == http.MethodGet || r.Method == http.MethodPost)
		isInstallStatus := r.URL.Path == "/install/status" && r.Method == http.MethodGet
		switch {
		case isInstall && !isInstallExact && !isInstallStatus:
			app.InstallLocked(w, r)
		case r.URL.Path == "/sw.js":
			w.Header().Set("Service-Worker-Allowed", "/")
			w.Header().Set("Cache-Control", "no-cache")
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/static/sw.js"
			static.ServeHTTP(w, r2)
		case strings.HasPrefix(r.URL.Path, "/static/"):
			static.ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.Path, "/uploads/"):
			uploads.ServeHTTP(w, r)
		default:
			// Halaman fitur tanpa slash kanonis: versi slash
			// diarahkan, bukan 404 (pola mux /{slug}/ konflik
			// bila didaftarkan sebagai route tersendiri).
			if r.Method == http.MethodGet {
				switch r.URL.Path {
				case "/membership/", "/produk/", "/donasi/":
					http.Redirect(w, r, strings.TrimSuffix(r.URL.Path, "/"), http.StatusMovedPermanently)
					return
				}
			}
			// File kunci IndexNow /{kunci}.txt (kartu #65) sebelum
			// mux/cache: pola wildcard mux tidak bisa menangkap
			// segmen bersufiks .txt. Handler menjawab 404 sendiri
			// saat noindex/nonaktif/kunci salah.
			if app.IndexNowKeyFile(w, r) {
				return
			}
			// Redirect manager + cache halaman publik membungkus mux;
			// middleware sendiri mengecualikan admin/install/API/login.
			app.PublicMiddleware(mux).ServeHTTP(w, r)
		}
	}))))
}

func securityHeaders(app *controllers.App, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		// script-src tanpa 'unsafe-inline' (temuan pentest L2 19 Des
		// 2026): semua JS JuGoBlog ada di /static/js, handler inline
		// sudah diganti data-confirm. style-src masih 'unsafe-inline'
		// karena template admin/installer memakai atribut style;
		// itu tidak bisa menjalankan script di browser modern.
		// frame-src hanya embed video yang juga diizinkan sanitizer.
		h.Set("Content-Security-Policy",
			"default-src 'self'; img-src 'self' https: data:; style-src 'self' 'unsafe-inline'; script-src 'self'; frame-src https://www.youtube.com https://www.youtube-nocookie.com https://player.vimeo.com; object-src 'none'; frame-ancestors 'self'; base-uri 'self'; form-action 'self'")
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		if app.EffectiveNoIndex(r.Context()) {
			h.Set("X-Robots-Tag", "noindex, nofollow")
		}
		next.ServeHTTP(w, r)
	})
}

// uploadsHandler menyajikan file media upload tanpa directory listing
// (temuan pentest L1 19 Des 2026: /uploads/ dan subfolder tahun/bulan
// sebelumnya menampilkan daftar file). Hanya file biasa di dalam
// UploadDir yang disajikan; direktori, traversal, dan method selain
// GET/HEAD dijawab 404/405. CSP sandbox memastikan file upload yang
// dibuka langsung tidak bisa menjalankan script di origin situs.
func uploadsHandler(dir string) http.Handler {
	root := filepath.Clean(dir)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method tidak diizinkan", http.StatusMethodNotAllowed)
			return
		}
		rel := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if rel == "" || rel == "." {
			http.NotFound(w, r)
			return
		}
		full := filepath.Join(root, filepath.FromSlash(rel))
		if full != root && !strings.HasPrefix(full, root+string(filepath.Separator)) {
			http.NotFound(w, r)
			return
		}
		info, err := os.Stat(full)
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		http.ServeFile(w, r, full)
	})
}
