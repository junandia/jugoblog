package controllers

// Monitor Broken Link + Log 404 (kartu #62).
//
// Log 404: handler NotFound publik mencatat path + referrer
// (tanpa query, tanpa IP mentah) teragregasi per host+path;
// admin melihat 404 teratas dan membuat redirect 301 satu klik
// ke tujuan yang disarankan dari kemiripan slug (bisa diubah
// sebelum disimpan), atau mengabaikan/menandai selesai.
//
// Broken link: pemindaian berkala (mingguan, ticker fitur) +
// tombol manual memindai tautan <a href> semua artikel terbit.
// Internal diperiksa terhadap path yang benar-benar dikenal
// aplikasi (artikel/halaman terbit, arsip, form, produk, media,
// redirect) tanpa request HTTP ke diri sendiri. Eksternal
// diperiksa HEAD/GET dengan penjaga SSRF (hanya IP publik,
// port 80/443); hanya 404/410 yang disebut rusak — timeout,
// 401/403/429, 5xx, DNS/TLS gagal dicatat "tidak dapat
// dipastikan", bukan rusak. Perbaikan 1 klik mengganti href di
// artikel (revisi tersimpan) atau membuat redirect dari path
// internal yang rusak.
//
// RBAC: halaman/pindai/abaikan/selesai/perbaiki-link untuk
// admin+editor (contentManager, seperti Audit Konten); membuat
// redirect tetap khusus admin seperti Redirect Manager.

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/junandia/jugoblog/internal/linkmonitor"
	"github.com/junandia/jugoblog/internal/models"
)

// recordNotFound mencatat 404 publik (best-effort).
func (a *App) recordNotFound(r *http.Request) {
	if a.Store == nil || a.Store.DB == nil || !a.Installed() {
		return
	}
	if !models.ShouldLogNotFound(r.Method, r.URL.Path) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if err := a.Store.RecordNotFound(ctx, effectiveHost(r), r.URL.Path, r.Referer()); err != nil {
		log.Printf("catat log 404 %s gagal: %v", r.URL.Path, err)
	}
}

// --- Saran target ---

// linkCandidates semua tujuan publik yang dikenal untuk saran
// redirect/perbaikan: artikel+halaman terbit, arsip kategori/
// tag/author dua bahasa, halaman fitur.
func (a *App) linkCandidates(ctx context.Context) ([]linkmonitor.Candidate, error) {
	posts, err := a.Store.ListAllPostsAdmin(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now().In(models.Jakarta)
	var out []linkmonitor.Candidate
	for _, p := range posts {
		if p.VisibleAt(now) {
			out = append(out, linkmonitor.Candidate{Path: p.URLPath(), Label: p.Title})
		}
	}
	if cats, err := a.Store.Categories(ctx); err == nil {
		for _, c := range cats {
			out = append(out,
				linkmonitor.Candidate{Path: "/kategori/" + c.Slug + "/", Label: "Kategori " + c.Name},
				linkmonitor.Candidate{Path: "/en/category/" + c.Slug + "/", Label: "Category " + c.Name})
		}
	}
	if tags, err := a.Store.Tags(ctx); err == nil {
		for _, t := range tags {
			out = append(out,
				linkmonitor.Candidate{Path: "/tag/" + t.Slug + "/", Label: "Tag " + t.Name},
				linkmonitor.Candidate{Path: "/en/tag/" + t.Slug + "/", Label: "Tag " + t.Name})
		}
	}
	if users, err := a.Store.Users(ctx); err == nil {
		for _, u := range users {
			if u.Slug != "" {
				out = append(out,
					linkmonitor.Candidate{Path: "/author/" + u.Slug + "/", Label: "Author " + u.DisplayName},
					linkmonitor.Candidate{Path: "/en/author/" + u.Slug + "/", Label: "Author " + u.DisplayName})
			}
		}
	}
	out = append(out,
		linkmonitor.Candidate{Path: "/", Label: "Homepage"},
		linkmonitor.Candidate{Path: "/en/", Label: "Homepage (EN)"},
		linkmonitor.Candidate{Path: "/kontak/", Label: "Kontak"},
		linkmonitor.Candidate{Path: "/en/contact/", Label: "Contact"},
		linkmonitor.Candidate{Path: "/membership", Label: "Membership"},
		linkmonitor.Candidate{Path: "/produk", Label: "Produk"},
		linkmonitor.Candidate{Path: "/donasi", Label: "Donasi"},
	)
	return out, nil
}

// knownInternalPaths himpunan path kanonis yang benar-benar
// dijawab aplikasi (200/redirect), untuk memeriksa tautan
// internal tanpa HTTP ke diri sendiri.
func (a *App) knownInternalPaths(ctx context.Context) (map[string]bool, error) {
	candidates, err := a.linkCandidates(ctx)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, c := range candidates {
		known[linkmonitor.CanonicalPath(c.Path)] = true
	}
	for _, p := range []string{
		"/cari/", "/en/cari/", "/feed/", "/en/feed/",
		"/sitemap.xml", "/sitemap-images.xml", "/sitemap-news.xml",
		"/robots.txt", "/offline", "/manifest.webmanifest",
	} {
		known[linkmonitor.CanonicalPath(p)] = true
	}
	// Arsip feed mengikuti arsipnya.
	for p := range known {
		if strings.HasPrefix(p, "/kategori/") || strings.HasPrefix(p, "/tag/") ||
			strings.HasPrefix(p, "/author/") || strings.HasPrefix(p, "/en/category/") ||
			strings.HasPrefix(p, "/en/tag/") || strings.HasPrefix(p, "/en/author/") {
			known[p+"/feed"] = true
		}
	}
	if forms, err := a.Store.ListForms(ctx); err == nil {
		for _, f := range forms {
			if f.IsActive && !f.IsSystem {
				known["/form/"+f.Slug] = true
			}
		}
	}
	if products, err := a.Store.ListProducts(ctx, false); err == nil {
		for _, p := range products {
			known["/produk/"+strconv.FormatInt(p.ID, 10)+"/beli"] = true
		}
	}
	if redirects, err := a.Store.ListRedirects(ctx); err == nil {
		for _, rd := range redirects {
			// Path lama yang sudah di-redirect bukan broken link.
			known[linkmonitor.CanonicalPath(rd.OldPath)] = true
		}
	}
	if uploads, err := a.Store.UploadPaths(ctx); err == nil {
		for p := range uploads {
			known[p] = true
		}
	}
	return known, nil
}

// --- Pemindaian ---

// linkScanSummary ringkasan satu pemindaian (disimpan ke settings
// sebagai teks untuk ditampilkan di halaman admin).
type linkScanSummary struct {
	Posts, Links, Internal, External int
	Broken, Unknown, Resolved        int
	SkippedExternal                  int // melewati batas per pindai
	// Tujuan afiliasi (kartu #68) yang ikut diperiksa pindai ini.
	AffiliateChecked, AffiliateBroken, AffiliateUnknown int
}

func (s linkScanSummary) String() string {
	out := fmt.Sprintf("%d artikel, %d tautan (%d internal, %d eksternal): %d rusak, %d tidak dapat dipastikan, %d kembali sehat",
		s.Posts, s.Links, s.Internal, s.External, s.Broken, s.Unknown, s.Resolved)
	if s.AffiliateChecked > 0 {
		out += fmt.Sprintf("; afiliasi: %d tujuan diperiksa, %d rusak, %d tidak dapat dipastikan",
			s.AffiliateChecked, s.AffiliateBroken, s.AffiliateUnknown)
	}
	return out
}

const (
	// Batas tautan eksternal unik per pemindaian supaya pindai
	// mingguan tidak membanjiri situs lain; sisanya dilaporkan
	// jujur sebagai belum diperiksa.
	linkScanMaxExternal = 300
	linkScanConcurrency = 8
)

// externalChecker pemeriksa eksternal aktif (override test bila ada).
func (a *App) externalChecker() linkmonitor.Checker {
	if a.linkCheckerOverride != nil {
		return a.linkCheckerOverride
	}
	a.linkScanMu.Lock()
	if a.linkExternalClient == nil {
		a.linkExternalClient = linkmonitor.NewSafeClient()
	}
	client := a.linkExternalClient
	a.linkScanMu.Unlock()
	return linkmonitor.CheckExternal(client)
}

// runLinkScan memindai semua artikel terbit dan menyimpan temuan.
// Sinkron; pemanggil manual/berkala menjalankannya di goroutine
// lewat startLinkScan.
func (a *App) runLinkScan(ctx context.Context) (linkScanSummary, error) {
	var sum linkScanSummary
	posts, err := a.Store.PublishedPostsForAudit(ctx)
	if err != nil {
		return sum, err
	}
	known, err := a.knownInternalPaths(ctx)
	if err != nil {
		return sum, err
	}
	siteHost := a.siteHost()
	// Afiliasi (kartu #68): anchor /go/{slug}/ hanya sehat bila
	// fitur ON + tautan aktif; selain itu dilaporkan bermasalah
	// (tidak tampil publik / shortlink 404). URL tujuannya
	// diperiksa terpisah di bawah dengan checker yang sama.
	affiliateOn := a.affiliateEnabled(ctx)
	var affiliateActive map[string]bool
	if affiliateOn {
		affiliateActive, _ = a.Store.ActiveAffiliateSlugs(ctx)
	}

	type pendingExternal struct {
		postID int64
		link   linkmonitor.Link
		occ    int
	}
	var findings []models.BrokenLinkFinding
	var externals []pendingExternal
	externalSeen := map[string]bool{}
	scannedIDs := make([]int64, 0, len(posts))

	for _, p := range posts {
		scannedIDs = append(scannedIDs, p.ID)
		content := p.ContentHTML
		for _, link := range linkmonitor.ExtractLinks(content) {
			kind, normalized := linkmonitor.Classify(link.Href, p.URLPath(), siteHost)
			if kind == linkmonitor.KindSkip {
				continue
			}
			sum.Links++
			occ := linkmonitor.CountOccurrences(content, link.Href)
			if kind == linkmonitor.KindInternal {
				sum.Internal++
				if slug := a.affiliateSlugFromHref(link.Href); slug != "" {
					if affiliateOn && affiliateActive[slug] {
						continue // sehat; tujuan dicek di bawah
					}
					detail := "tautan afiliasi /go/" + slug + "/ tidak tampil publik (fitur afiliasi mati)"
					if affiliateOn {
						detail = "tautan afiliasi /go/" + slug + "/ nonaktif/tidak terdaftar (shortlink 404)"
					}
					findings = append(findings, models.BrokenLinkFinding{
						PostID: p.ID, URL: link.Href, Kind: "internal",
						Result: "broken", HTTPStatus: 404,
						Detail:      detail,
						AnchorText:  link.AnchorText,
						Occurrences: occ,
					})
					continue
				}
				path := linkmonitor.CanonicalPath(normalized)
				if known[path] || known[normalized] {
					continue
				}
				findings = append(findings, models.BrokenLinkFinding{
					PostID: p.ID, URL: link.Href, Kind: "internal",
					Result: "broken", HTTPStatus: 404,
					Detail:      "path internal tidak dikenal: " + path,
					AnchorText:  link.AnchorText,
					Occurrences: occ,
				})
				continue
			}
			sum.External++
			if !externalSeen[normalized] && len(externalSeen) >= linkScanMaxExternal {
				sum.SkippedExternal++
				continue
			}
			externalSeen[normalized] = true
			externals = append(externals, pendingExternal{postID: p.ID, link: link, occ: occ})
		}
	}

	// Eksternal: per URL unik sekali, konkurensi terbatas.
	checker := a.externalChecker()
	type extResult struct {
		result linkmonitor.Result
		status int
		detail string
	}
	results := map[string]extResult{}
	var mu sync.Mutex
	sem := make(chan struct{}, linkScanConcurrency)
	var wg sync.WaitGroup
	for rawURL := range externalSeen {
		wg.Add(1)
		go func(rawURL string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			res, status, detail := checker(checkCtx, rawURL)
			mu.Lock()
			results[rawURL] = extResult{res, status, detail}
			mu.Unlock()
		}(rawURL)
	}
	wg.Wait()

	for _, pe := range externals {
		_, normalized := linkmonitor.Classify(pe.link.Href, "/", siteHost)
		r := results[normalized]
		if r.result == linkmonitor.ResultOK || r.result == "" {
			continue
		}
		findings = append(findings, models.BrokenLinkFinding{
			PostID: pe.postID, URL: pe.link.Href, Kind: "external",
			Result: string(r.result), HTTPStatus: r.status,
			Detail: r.detail, AnchorText: pe.link.AnchorText,
			Occurrences: pe.occ,
		})
	}

	// Tujuan afiliasi ikut dipindai (kartu #68) dengan checker
	// anti-SSRF yang sama; status terakhir tersimpan per tautan
	// dan tampil di /admin/affiliate. Gagal cek afiliasi tidak
	// menggagalkan pemindaian artikel.
	if checked, brokenAff, unknownAff, err := a.checkAffiliateTargets(ctx); err != nil {
		log.Printf("cek tujuan afiliasi saat pindai broken link gagal: %v", err)
	} else {
		sum.AffiliateChecked = checked
		sum.AffiliateBroken = brokenAff
		sum.AffiliateUnknown = unknownAff
	}

	resolved, err := a.Store.SaveBrokenLinkFindings(ctx, findings, scannedIDs)
	if err != nil {
		return sum, err
	}
	sum.Posts = len(posts)
	sum.Resolved = int(resolved)
	for _, f := range findings {
		if f.Result == "broken" {
			sum.Broken++
		} else {
			sum.Unknown++
		}
	}
	now := time.Now().In(models.Jakarta)
	_ = a.Store.SetSettings(ctx, map[string]string{
		"link_scan_last_at":      now.Format(time.RFC3339),
		"link_scan_last_summary": sum.String(),
	})
	_ = a.Store.PruneLinkMonitorLogs(ctx, 180)
	return sum, nil
}

// startLinkScan memulai pemindaian di latar bila belum berjalan.
// Mengembalikan false bila pemindaian lain masih berjalan.
func (a *App) startLinkScan() bool {
	a.linkScanMu.Lock()
	if a.linkScanRunning {
		a.linkScanMu.Unlock()
		return false
	}
	a.linkScanRunning = true
	a.linkScanMu.Unlock()
	go func() {
		defer func() {
			a.linkScanMu.Lock()
			a.linkScanRunning = false
			a.linkScanMu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		sum, err := a.runLinkScan(ctx)
		if err != nil {
			log.Printf("pemindaian broken link gagal: %v", err)
			_ = a.Store.SetSettings(context.Background(), map[string]string{
				"link_scan_last_error": err.Error(),
			})
			return
		}
		log.Printf("pemindaian broken link selesai: %s", sum.String())
	}()
	return true
}

func (a *App) linkScanIsRunning() bool {
	a.linkScanMu.Lock()
	defer a.linkScanMu.Unlock()
	return a.linkScanRunning
}

// maybeScheduledLinkScan pemindaian berkala mingguan dari ticker
// fitur (StartFeatureJobs). Percobaan gagal tidak diulang tiap
// menit: jeda minimal 1 jam antar percobaan.
func (a *App) maybeScheduledLinkScan(ctx context.Context) {
	if a.Store == nil || a.Store.DB == nil || a.linkScanIsRunning() {
		return
	}
	last, _ := a.Store.GetSetting(ctx, "link_scan_last_at")
	if t, err := time.Parse(time.RFC3339, last); err == nil &&
		time.Since(t) < 7*24*time.Hour {
		return
	}
	attempt, _ := a.Store.GetSetting(ctx, "link_scan_last_attempt")
	if t, err := time.Parse(time.RFC3339, attempt); err == nil &&
		time.Since(t) < time.Hour {
		return
	}
	_ = a.Store.SetSettings(ctx, map[string]string{
		"link_scan_last_attempt": time.Now().In(models.Jakarta).Format(time.RFC3339),
	})
	a.startLinkScan()
}

// --- Halaman admin ---

type notFoundRow struct {
	models.NotFoundLog
	Suggestion    string
	SuggestionFor string
	Score         int // persen
}

type brokenLinkRow struct {
	models.BrokenLink
	Suggestion    string
	SuggestionFor string
	Score         int
	InternalPath  string // path internal ternormalisasi (kosong untuk eksternal)
}

type linkMonitorData struct {
	Page
	Summary     models.LinkMonitorSummary
	NotFounds   []notFoundRow
	BrokenLinks []brokenLinkRow
	Status      string // filter status aktif
	ScanRunning bool
	LastScanAt  string
	LastSummary string
	LastError   string
	IsAdmin     bool
}

// AdminLinkMonitor GET /admin/link-monitor.
func (a *App) AdminLinkMonitor(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	status := r.URL.Query().Get("status")
	if status != "open" && status != "ignored" && status != "resolved" {
		status = "open"
	}
	summary, err := a.Store.LinkMonitorCounts(ctx)
	if err != nil {
		a.serverError(w, "monitor link", err)
		return
	}
	notFounds, err := a.Store.ListNotFoundLogs(ctx, status, 100)
	if err != nil {
		a.serverError(w, "monitor link", err)
		return
	}
	broken, err := a.Store.ListBrokenLinks(ctx, status, 200)
	if err != nil {
		a.serverError(w, "monitor link", err)
		return
	}
	candidates, _ := a.linkCandidates(ctx)
	nfRows := make([]notFoundRow, 0, len(notFounds))
	for _, n := range notFounds {
		row := notFoundRow{NotFoundLog: n}
		if sug, ok := linkmonitor.SuggestTarget(n.Path, candidates); ok {
			row.Suggestion, row.SuggestionFor = sug.Path, sug.Label
			row.Score = int(sug.Score*100 + 0.5)
		}
		nfRows = append(nfRows, row)
	}
	blRows := make([]brokenLinkRow, 0, len(broken))
	for _, b := range broken {
		row := brokenLinkRow{BrokenLink: b}
		if b.Kind == "internal" {
			if _, normalized := linkmonitor.Classify(b.URL, b.PostURLPath(), a.siteHost()); normalized != "" {
				row.InternalPath = linkmonitor.CanonicalPath(normalized)
				if sug, ok := linkmonitor.SuggestTarget(row.InternalPath, candidates); ok {
					row.Suggestion, row.SuggestionFor = sug.Path, sug.Label
					row.Score = int(sug.Score*100 + 0.5)
				}
			}
		}
		blRows = append(blRows, row)
	}
	lastAt, _ := a.Store.GetSetting(ctx, "link_scan_last_at")
	lastSummary, _ := a.Store.GetSetting(ctx, "link_scan_last_summary")
	lastError, _ := a.Store.GetSetting(ctx, "link_scan_last_error")
	user, _ := a.currentUser(r)
	p := a.page(w, r, "Monitor Link & 404 — JuGoBlog")
	p.Active = "link-monitor"
	a.render(w, "admin_link_monitor", linkMonitorData{
		Page: p, Summary: summary, NotFounds: nfRows, BrokenLinks: blRows,
		Status: status, ScanRunning: a.linkScanIsRunning(),
		LastScanAt: lastAt, LastSummary: lastSummary, LastError: lastError,
		IsAdmin: user.Role == "admin",
	}, http.StatusOK)
}

func linkMonitorBack(w http.ResponseWriter, r *http.Request, flash, errMsg string) {
	vals := url.Values{}
	if status := r.FormValue("status"); status == "ignored" || status == "resolved" {
		vals.Set("status", status)
	}
	if flash != "" {
		vals.Set("flash", flash)
	}
	if errMsg != "" {
		vals.Set("error", errMsg)
	}
	target := "/admin/link-monitor"
	if len(vals) > 0 {
		target += "?" + vals.Encode()
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// AdminLinkScan POST /admin/link-monitor/scan: mulai pindai latar.
func (a *App) AdminLinkScan(w http.ResponseWriter, r *http.Request) {
	if a.startLinkScan() {
		user, _ := a.currentUser(r)
		a.audit(r, user, "", "link_scan.start", "link_monitor", 0, "", "manual")
		linkMonitorBack(w, r, "Pemindaian broken link berjalan di latar. Muat ulang halaman ini sebentar lagi untuk hasilnya.", "")
		return
	}
	linkMonitorBack(w, r, "", "Pemindaian broken link sedang berjalan, tunggu sampai selesai.")
}

// AdminNotFoundAction POST /admin/link-monitor/notfound/{id}/action
// action=ignore|resolve|reopen.
func (a *App) AdminNotFoundAction(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	status := map[string]string{
		"ignore": "ignored", "resolve": "resolved", "reopen": "open",
	}[r.FormValue("action")]
	if id <= 0 || status == "" {
		linkMonitorBack(w, r, "", "Aksi log 404 tidak valid.")
		return
	}
	entry, err := a.Store.GetNotFoundLog(r.Context(), id)
	if err != nil {
		linkMonitorBack(w, r, "", "Log 404 tidak ditemukan.")
		return
	}
	if err := a.Store.SetNotFoundStatus(r.Context(), id, status); err != nil {
		a.serverError(w, "status log 404", err)
		return
	}
	a.auditCurrent(r, "notfound."+status, "not_found_log", id, entry.Path, "")
	linkMonitorBack(w, r, fmt.Sprintf("Log 404 %s ditandai %s.", entry.Path, statusLabel(status)), "")
}

// AdminNotFoundRedirect POST .../notfound/{id}/redirect (admin):
// buat redirect 301 dari path 404 ke tujuan form (saran yang
// bisa diubah), lalu tandai log selesai.
func (a *App) AdminNotFoundRedirect(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	entry, err := a.Store.GetNotFoundLog(r.Context(), id)
	if err != nil {
		linkMonitorBack(w, r, "", "Log 404 tidak ditemukan.")
		return
	}
	target := strings.TrimSpace(r.FormValue("target"))
	savedID, err := a.Store.SaveRedirect(r.Context(), models.Redirect{
		OldPath: entry.Path, NewPath: target, StatusCode: 301,
	})
	if err != nil {
		linkMonitorBack(w, r, "", "Buat redirect gagal: "+err.Error())
		return
	}
	a.InvalidateRedirects()
	_ = a.Store.SetNotFoundStatus(r.Context(), id, "resolved")
	a.auditCurrent(r, "redirect.create", "redirect", savedID, entry.Path,
		entry.Path+" -> "+target+" (301, dari log 404)")
	linkMonitorBack(w, r, fmt.Sprintf("Redirect 301 dibuat: %s → %s. Log 404 ditandai selesai.", entry.Path, target), "")
}

// AdminBrokenLinkAction POST .../broken/{id}/action
// action=ignore|resolve|reopen.
func (a *App) AdminBrokenLinkAction(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	status := map[string]string{
		"ignore": "ignored", "resolve": "resolved", "reopen": "open",
	}[r.FormValue("action")]
	if id <= 0 || status == "" {
		linkMonitorBack(w, r, "", "Aksi broken link tidak valid.")
		return
	}
	entry, err := a.Store.GetBrokenLink(r.Context(), id)
	if err != nil {
		linkMonitorBack(w, r, "", "Broken link tidak ditemukan.")
		return
	}
	if err := a.Store.SetBrokenLinkStatus(r.Context(), id, status); err != nil {
		a.serverError(w, "status broken link", err)
		return
	}
	a.auditCurrent(r, "broken_link."+status, "broken_link", id, entry.URL, entry.PostTitle)
	linkMonitorBack(w, r, fmt.Sprintf("Broken link %s ditandai %s.", entry.URL, statusLabel(status)), "")
}

// AdminBrokenLinkFix POST .../broken/{id}/fix: perbaiki link di
// artikel dengan mengganti href rusak ke tujuan form (saran yang
// bisa diubah). Revisi sebelum perubahan tersimpan.
func (a *App) AdminBrokenLinkFix(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	entry, err := a.Store.GetBrokenLink(r.Context(), id)
	if err != nil {
		linkMonitorBack(w, r, "", "Broken link tidak ditemukan.")
		return
	}
	target := strings.TrimSpace(r.FormValue("target"))
	if target == "" {
		linkMonitorBack(w, r, "", "Perbaiki link gagal: tujuan pengganti wajib diisi.")
		return
	}
	if _, err := models.NormalizeRedirectTarget(target); err != nil {
		linkMonitorBack(w, r, "", "Perbaiki link gagal: "+err.Error())
		return
	}
	post, err := a.Store.GetPostAdmin(r.Context(), entry.PostID)
	if err != nil {
		linkMonitorBack(w, r, "", "Artikel pemilik link tidak ditemukan.")
		return
	}
	newContent, replaced := linkmonitor.ReplaceHref(post.ContentHTML, entry.URL, target)
	if replaced == 0 {
		linkMonitorBack(w, r, "", "Perbaiki link gagal: href itu sudah tidak ada di artikel (mungkin sudah diperbaiki manual). Jalankan pemindaian lagi.")
		return
	}
	user, _ := a.currentUser(r)
	post.ContentHTML = newContent
	post.RevisionAuthorID = user.ID
	if _, err := a.Store.SavePost(r.Context(), post); err != nil {
		a.serverError(w, "perbaiki broken link", err)
		return
	}
	a.InvalidatePageCache()
	_ = a.Store.SetBrokenLinkStatus(r.Context(), id, "resolved")
	a.auditCurrent(r, "broken_link.fix", "post", post.ID, post.Title,
		entry.URL+" -> "+target)
	linkMonitorBack(w, r, fmt.Sprintf("Link di %q diperbaiki: %s → %s (%d kemunculan, revisi tersimpan).",
		post.Title, entry.URL, target, replaced), "")
}

// AdminBrokenLinkRedirect POST .../broken/{id}/redirect (admin):
// buat redirect 301 dari path internal yang rusak ke tujuan form.
func (a *App) AdminBrokenLinkRedirect(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	entry, err := a.Store.GetBrokenLink(r.Context(), id)
	if err != nil {
		linkMonitorBack(w, r, "", "Broken link tidak ditemukan.")
		return
	}
	if entry.Kind != "internal" {
		linkMonitorBack(w, r, "", "Redirect hanya untuk broken link internal.")
		return
	}
	_, normalized := linkmonitor.Classify(entry.URL, entry.PostURLPath(), a.siteHost())
	source := linkmonitor.CanonicalPath(normalized)
	if !strings.HasSuffix(source, "/") && !strings.Contains(source, ".") {
		source += "/"
	}
	target := strings.TrimSpace(r.FormValue("target"))
	savedID, err := a.Store.SaveRedirect(r.Context(), models.Redirect{
		OldPath: source, NewPath: target, StatusCode: 301,
	})
	if err != nil {
		linkMonitorBack(w, r, "", "Buat redirect gagal: "+err.Error())
		return
	}
	a.InvalidateRedirects()
	_ = a.Store.SetBrokenLinkStatus(r.Context(), id, "resolved")
	a.auditCurrent(r, "redirect.create", "redirect", savedID, source,
		source+" -> "+target+" (301, dari broken link)")
	linkMonitorBack(w, r, fmt.Sprintf("Redirect 301 dibuat: %s → %s. Broken link ditandai selesai.", source, target), "")
}

func statusLabel(status string) string {
	switch status {
	case "ignored":
		return "diabaikan"
	case "resolved":
		return "selesai"
	default:
		return "terbuka lagi"
	}
}
