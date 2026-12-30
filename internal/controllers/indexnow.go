package controllers

// IndexNow (kartu #65): ping otomatis ke mesin pencari peserta
// IndexNow (Bing, Yandex, Seznam, Naver, Yep, dll lewat endpoint
// bersama api.indexnow.org) saat artikel/halaman terbit, berubah,
// diturunkan dari terbit, atau dihapus.
//
// JUJUR: Google TIDAK mendukung IndexNow. Ping ini tidak membuat
// Google mengindeks lebih cepat; untuk Google tetap sitemap +
// Search Console. Ditulis apa adanya di admin dan dokumentasi.
//
// Cara kerja:
//   - Admin membuat kunci acak sendiri (menu IndexNow, khusus
//     admin). Kunci disimpan di settings, disajikan persis di
//     /{kunci}.txt sebagai bukti kepemilikan host.
//   - Hook Store.OnPostChange (semua jalur SavePost/DeletePost:
//     editor, workflow, API, MCP) mengantre URL kanonis dwibahasa
//     ke indexnow_queue dengan deduplikasi per path+action.
//     Draft/pending/approved tidak diantre; terjadwal diantre
//     dengan jadwal kirim = jam terbitnya; URL yang dihapus atau
//     diturunkan dari terbit diping sekali sebagai 'removed'.
//   - Worker ticker fitur (semenit) mengirim batch ke endpoint
//     resmi dengan retry backoff terbatas (maks 5 percobaan),
//     lalu mencatat hasil per URL di indexnow_logs (tanpa kunci).
//   - MATI TOTAL di staging/noindex: tidak mengantre, tidak
//     mengirim, file kunci 404. Juga mati bila admin menonaktifkan,
//     kunci belum dibuat, atau SITE_URL host lokal (localhost).
//   - Endpoint bisa di-override env INDEXNOW_ENDPOINT hanya untuk
//     test/mock lokal; default resmi. Kunci tidak pernah ditulis
//     ke log aplikasi, audit log, atau log hasil.

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/junandia/jugoblog/internal/models"
)

const (
	indexNowSettingEnabled = "indexnow_enabled"
	indexNowSettingKey     = "indexnow_key"
	indexNowMaxAttempts    = 5
	indexNowBatchSize      = 100
	indexNowLogRetention   = 90 // hari
)

// validIndexNowKey format kunci IndexNow: 8-128 karakter
// alfanumerik dan tanda hubung.
func validIndexNowKey(key string) bool {
	if len(key) < 8 || len(key) > 128 {
		return false
	}
	for _, c := range key {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// indexNowState keadaan IndexNow saat ini untuk hook, worker,
// file kunci, dan halaman admin.
type indexNowState struct {
	Active  bool   // boleh mengantre + mengirim + menyajikan file kunci
	Enabled bool   // setting admin (default aktif bila kunci ada)
	Key     string // kunci tersimpan ("" bila belum dibuat)
	Host    string // host SITE_URL
	Reason  string // alasan tidak aktif (kosong bila aktif)
}

// indexNowConfig membaca setting + gerbang keamanan. Aktif hanya
// bila: tidak noindex, setting aktif, kunci valid, dan SITE_URL
// host publik (bukan localhost). Urutan alasan dari yang paling
// mendasar supaya pesan admin jujur.
func (a *App) indexNowConfig(ctx context.Context) indexNowState {
	st := indexNowState{Enabled: true}
	if u, err := url.Parse(a.Cfg.SiteURL); err == nil {
		st.Host = u.Host
		if u.Scheme != "http" && u.Scheme != "https" {
			st.Host = ""
		}
	}
	if a.Store == nil || a.Store.DB == nil {
		st.Reason = "database belum tersambung"
		return st
	}
	if v, err := a.Store.GetSetting(ctx, indexNowSettingEnabled); err == nil && v == "0" {
		st.Enabled = false
	}
	if v, err := a.Store.GetSetting(ctx, indexNowSettingKey); err == nil {
		st.Key = strings.TrimSpace(v)
	}
	switch {
	case a.EffectiveNoIndex(ctx):
		st.Reason = "mode noindex/staging: IndexNow mati total (tidak mengantre, tidak mengirim, file kunci 404)"
	case !st.Enabled:
		st.Reason = "dinonaktifkan admin"
	case !validIndexNowKey(st.Key):
		st.Reason = "kunci belum dibuat"
	case st.Host == "" || isLocalHost(st.Host):
		st.Reason = "SITE_URL bukan host publik (localhost/kosong), ping tidak dikirim"
	default:
		st.Active = true
	}
	return st
}

func isLocalHost(host string) bool {
	h := strings.ToLower(host)
	if i := strings.LastIndex(h, ":"); i > 0 && !strings.HasSuffix(h, "]") {
		h = h[:i]
	}
	return h == "localhost" || h == "127.0.0.1" || h == "::1" || h == "[::1]" ||
		strings.HasPrefix(h, "127.") || strings.HasSuffix(h, ".local")
}

// indexNowChange satu perubahan URL yang perlu diantre/dibatalkan.
type indexNowChange struct {
	Path      string
	Action    string // upsert | removed | cancel-upsert
	PostID    int64
	NotBefore time.Time
}

// willBeVisible artikel akan tampil publik di masa depan
// (terjadwal, atau published ber-tanggal masa depan).
func willBeVisible(p *models.Post, now time.Time) bool {
	if p == nil || p.PublishedAt.IsZero() || !p.PublishedAt.After(now) {
		return false
	}
	return p.Status == "scheduled" || p.Status == "published"
}

// indexNowChanges menerjemahkan perubahan artikel menjadi antrean
// ping. Murni (tanpa DB) supaya bisa diuji unit:
//   - terbit/berubah saat tampil publik -> upsert sekarang
//   - terjadwal -> upsert pada jam terbit
//   - slug/bahasa berubah saat publik -> removed URL lama + upsert baru
//   - diturunkan dari terbit/dihapus saat publik -> removed sekali
//   - draft/pending/approved -> tidak ada ping
//   - terjadwal dibatalkan/dihapus sebelum terbit -> batalkan
//     antrean upsert-nya, tanpa ping (URL belum pernah publik)
func indexNowChanges(before, after *models.Post, now time.Time) []indexNowChange {
	var out []indexNowChange
	beforeVisible := before != nil && before.VisibleAt(now)
	beforeWill := willBeVisible(before, now)
	if after == nil { // dihapus
		switch {
		case beforeVisible:
			out = append(out, indexNowChange{Path: before.URLPath(), Action: "removed"})
		case beforeWill:
			out = append(out, indexNowChange{Path: before.URLPath(), Action: "cancel-upsert"})
		}
		return out
	}
	afterVisible := after.VisibleAt(now)
	afterWill := willBeVisible(after, now)
	switch {
	case afterVisible:
		out = append(out, indexNowChange{Path: after.URLPath(), Action: "upsert", PostID: after.ID, NotBefore: now})
	case afterWill:
		out = append(out, indexNowChange{Path: after.URLPath(), Action: "upsert", PostID: after.ID, NotBefore: after.PublishedAt})
	}
	if beforeVisible && (!afterVisible || before.URLPath() != after.URLPath()) {
		// URL lama tidak lagi tampil (diturunkan, diganti slug/
		// bahasa, atau dijadwal ulang ke masa depan): ping sekali.
		out = append(out, indexNowChange{Path: before.URLPath(), Action: "removed", PostID: after.ID, NotBefore: now})
	}
	if beforeWill && !afterWill && !afterVisible {
		out = append(out, indexNowChange{Path: before.URLPath(), Action: "cancel-upsert"})
	}
	return out
}

// indexNowPostChange hook Store.OnPostChange. Best-effort: error
// antre dicatat log aplikasi (tanpa kunci) dan tidak pernah
// menggagalkan simpan/hapus artikel.
func (a *App) indexNowPostChange(ctx context.Context, before, after *models.Post) {
	if a.Store == nil || a.Store.DB == nil || !a.Installed() {
		return
	}
	now := time.Now().In(models.Jakarta)
	changes := indexNowChanges(before, after, now)
	if len(changes) == 0 {
		return
	}
	if !a.indexNowConfig(ctx).Active {
		return // mati total: noindex/nonaktif/belum ada kunci
	}
	for _, ch := range changes {
		var err error
		if ch.Action == "cancel-upsert" {
			err = a.Store.DeleteIndexNowByPathAction(ctx, ch.Path, "upsert")
		} else {
			notBefore := ch.NotBefore
			if notBefore.IsZero() {
				notBefore = now
			}
			err = a.Store.EnqueueIndexNow(ctx, ch.Path, ch.Action, ch.PostID, notBefore)
		}
		if err != nil {
			log.Printf("indexnow: antre %s %s gagal: %v", ch.Action, ch.Path, err)
		}
	}
}

var indexNowKeyFileRe = regexp.MustCompile(`^/([A-Za-z0-9-]{8,128})\.txt$`)

// IndexNowKeyFile menyajikan /{kunci}.txt berisi kunci persis
// (bukti kepemilikan host untuk IndexNow). Mengembalikan true
// bila path berbentuk file kunci dan sudah dijawab di sini —
// termasuk 404 saat noindex/nonaktif/kunci salah, supaya file
// kunci tidak pernah bocor di staging. /robots.txt dan /ads.txt
// bukan urusan handler ini.
func (a *App) IndexNowKeyFile(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	m := indexNowKeyFileRe.FindStringSubmatch(r.URL.Path)
	if m == nil || m[1] == "robots" || m[1] == "ads" {
		return false
	}
	st := a.indexNowConfig(r.Context())
	if !st.Active || subtle.ConstantTimeCompare([]byte(m[1]), []byte(st.Key)) != 1 {
		http.NotFound(w, r)
		return true
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if r.Method == http.MethodGet {
		_, _ = io.WriteString(w, st.Key)
	}
	return true
}

// indexNowBackoff jeda sebelum percobaan berikutnya (percobaan
// ke-1 gagal -> 1 menit, lalu 5, 15, 60; percobaan ke-5 terakhir).
func indexNowBackoff(attempt int) time.Duration {
	switch attempt {
	case 1:
		return time.Minute
	case 2:
		return 5 * time.Minute
	case 3:
		return 15 * time.Minute
	default:
		return time.Hour
	}
}

// indexNowPayload badan POST batch IndexNow.
type indexNowPayload struct {
	Host        string   `json:"host"`
	Key         string   `json:"key"`
	KeyLocation string   `json:"keyLocation"`
	URLList     []string `json:"urlList"`
}

// processIndexNow mengirim antrean jatuh tempo sebagai satu batch.
// Dipanggil ticker fitur semenit dan tombol admin. Mengembalikan
// ringkasan jujur untuk flash admin; ticker mengabaikannya.
func (a *App) processIndexNow(ctx context.Context) string {
	if a.Store == nil || a.Store.DB == nil || !a.Installed() {
		return "database belum tersambung"
	}
	if !a.indexnowMu.TryLock() {
		return "pengiriman IndexNow sedang berjalan"
	}
	defer a.indexnowMu.Unlock()
	st := a.indexNowConfig(ctx)
	if !st.Active {
		return "IndexNow tidak aktif: " + st.Reason
	}
	_ = a.Store.PruneIndexNowLogs(ctx, indexNowLogRetention)
	now := time.Now().In(models.Jakarta)
	due, err := a.Store.DueIndexNow(ctx, now, indexNowBatchSize)
	if err != nil {
		log.Printf("indexnow: baca antrean gagal: %v", err)
		return "baca antrean gagal"
	}
	// Validasi ulang upsert: artikel bisa dihapus/diturunkan/
	// diganti slug setelah diantre. Baris basi dibuang diam-diam
	// (perubahan terbarunya sudah mengantre baris sendiri).
	var send []models.IndexNowQueueItem
	for _, it := range due {
		if it.Action == "upsert" && it.PostID > 0 {
			post, found, err := a.Store.PostVisibilityState(ctx, it.PostID)
			if err != nil {
				continue // coba lagi tick berikutnya
			}
			if !found || !post.VisibleAt(now) || post.URLPath() != it.URLPath {
				_ = a.Store.DeleteIndexNowQueueItem(ctx, it.ID)
				continue
			}
		}
		send = append(send, it)
	}
	if len(send) == 0 {
		return "tidak ada antrean IndexNow yang jatuh tempo"
	}
	seen := map[string]bool{}
	var urls []string
	for _, it := range send {
		u := a.absURL(it.URLPath)
		if !seen[u] {
			seen[u] = true
			urls = append(urls, u)
		}
	}
	payload := indexNowPayload{
		Host:        st.Host,
		Key:         st.Key,
		KeyLocation: a.absURL("/" + st.Key + ".txt"),
		URLList:     urls,
	}
	status, sendErr := a.postIndexNow(ctx, payload)
	detail := ""
	if sendErr != nil {
		detail = strings.ReplaceAll(sendErr.Error(), st.Key, "***")
	} else {
		detail = fmt.Sprintf("HTTP %d", status)
	}
	sent, failed, retry := 0, 0, 0
	for _, it := range send {
		attempts := it.Attempts + 1
		switch {
		case sendErr == nil && (status == http.StatusOK || status == http.StatusAccepted):
			_ = a.Store.AddIndexNowLog(ctx, models.IndexNowLogEntry{
				URLPath: it.URLPath, Action: it.Action, Status: "sent",
				HTTPStatus: status, Attempts: attempts, Detail: detail,
			})
			_ = a.Store.DeleteIndexNowQueueItem(ctx, it.ID)
			sent++
		case sendErr == nil && (status == http.StatusBadRequest ||
			status == http.StatusForbidden || status == http.StatusUnprocessableEntity):
			// 400/403/422: permintaan/kunci/URL ditolak permanen,
			// retry tidak akan mengubah hasil.
			_ = a.Store.AddIndexNowLog(ctx, models.IndexNowLogEntry{
				URLPath: it.URLPath, Action: it.Action, Status: "failed",
				HTTPStatus: status, Attempts: attempts,
				Detail: detail + " (ditolak permanen, periksa kunci/URL)",
			})
			_ = a.Store.DeleteIndexNowQueueItem(ctx, it.ID)
			failed++
		case attempts >= indexNowMaxAttempts:
			_ = a.Store.AddIndexNowLog(ctx, models.IndexNowLogEntry{
				URLPath: it.URLPath, Action: it.Action, Status: "failed",
				HTTPStatus: status, Attempts: attempts,
				Detail: detail + " (percobaan habis)",
			})
			_ = a.Store.DeleteIndexNowQueueItem(ctx, it.ID)
			failed++
		default:
			_ = a.Store.RescheduleIndexNow(ctx, it.ID, attempts,
				now.Add(indexNowBackoff(attempts)), detail)
			retry++
		}
	}
	return fmt.Sprintf("IndexNow: %d URL terkirim, %d gagal, %d dijadwalkan ulang (batch %d URL).",
		sent, failed, retry, len(urls))
}

// postIndexNow POST JSON ke endpoint IndexNow dengan timeout.
// Endpoint tetap dari konfigurasi (default resmi; env override
// hanya untuk test/mock) — bukan dari input pengguna, jadi tidak
// ada permukaan SSRF dari admin/artikel.
func (a *App) postIndexNow(ctx context.Context, payload indexNowPayload) (int, error) {
	endpoint := strings.TrimSpace(a.Cfg.IndexNowEndpoint)
	if endpoint == "" {
		endpoint = "https://api.indexnow.org/indexnow"
	}
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return 0, fmt.Errorf("endpoint IndexNow tidak valid")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return resp.StatusCode, nil
}

// --- Admin (khusus admin) -------------------------------------------

type indexNowAdminData struct {
	Page
	State      indexNowState
	KeyFileURL string // kosong bila kunci belum dibuat
	Endpoint   string
	Queue      []models.IndexNowQueueItem
	QueueCount int
	Logs       []models.IndexNowLogEntry
}

// AdminIndexNow GET /admin/indexnow: status, kunci (hanya admin
// yang melihat, untuk verifikasi pemilik), antrean, log hasil.
func (a *App) AdminIndexNow(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st := a.indexNowConfig(ctx)
	queue, _ := a.Store.IndexNowQueue(ctx, 100)
	count, _ := a.Store.IndexNowQueueCount(ctx)
	logs, _ := a.Store.IndexNowLogs(ctx, 100)
	keyFile := ""
	if validIndexNowKey(st.Key) {
		keyFile = a.absURL("/" + st.Key + ".txt")
	}
	endpoint := strings.TrimSpace(a.Cfg.IndexNowEndpoint)
	if endpoint == "" {
		endpoint = "https://api.indexnow.org/indexnow"
	}
	p := a.page(w, r, "IndexNow — JuGoBlog")
	p.Active = "indexnow"
	a.render(w, "admin_indexnow", indexNowAdminData{
		Page: p, State: st, KeyFileURL: keyFile, Endpoint: endpoint,
		Queue: queue, QueueCount: count, Logs: logs,
	}, http.StatusOK)
}

func indexNowBack(w http.ResponseWriter, r *http.Request, flash string) {
	target := "/admin/indexnow"
	if flash != "" {
		target += "?flash=" + url.QueryEscape(flash)
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// AdminIndexNowSettings POST /admin/indexnow/settings: aktif/nonaktif.
func (a *App) AdminIndexNowSettings(w http.ResponseWriter, r *http.Request) {
	enabled := r.FormValue("enabled") == "1"
	val := "0"
	if enabled {
		val = "1"
	}
	if err := a.Store.SetSettings(r.Context(), map[string]string{indexNowSettingEnabled: val}); err != nil {
		a.serverError(w, "simpan pengaturan IndexNow", err)
		return
	}
	a.auditCurrent(r, "indexnow.settings", "indexnow", 0, "IndexNow",
		"enabled="+val)
	if enabled {
		indexNowBack(w, r, "IndexNow diaktifkan. Ping hanya berjalan di mode publik (bukan noindex/staging) dan setelah kunci dibuat.")
	} else {
		indexNowBack(w, r, "IndexNow dinonaktifkan. Antrean yang ada tidak dikirim selama nonaktif.")
	}
}

// AdminIndexNowGenerateKey POST /admin/indexnow/generate-key:
// buat/rotasi kunci acak 32 karakter hex dan aktifkan. Nilai
// kunci tidak masuk flash/audit/log; admin melihatnya di halaman
// IndexNow untuk verifikasi.
func (a *App) AdminIndexNowGenerateKey(w http.ResponseWriter, r *http.Request) {
	key := randomHex(16)
	if err := a.Store.SetSettings(r.Context(), map[string]string{
		indexNowSettingKey:     key,
		indexNowSettingEnabled: "1",
	}); err != nil {
		a.serverError(w, "buat kunci IndexNow", err)
		return
	}
	a.auditCurrent(r, "indexnow.key_generate", "indexnow", 0, "IndexNow",
		"kunci dibuat/dirotasi (nilai tidak dicatat)")
	indexNowBack(w, r, "Kunci IndexNow baru dibuat dan IndexNow diaktifkan. File kunci tersedia di root situs selama mode publik (bukan noindex/staging).")
}

// AdminIndexNowProcess POST /admin/indexnow/process: kirim antrean
// jatuh tempo sekarang (worker yang sama dengan ticker semenit).
func (a *App) AdminIndexNowProcess(w http.ResponseWriter, r *http.Request) {
	summary := a.processIndexNow(r.Context())
	a.auditCurrent(r, "indexnow.process", "indexnow", 0, "IndexNow", summary)
	indexNowBack(w, r, summary)
}
