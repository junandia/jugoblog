package controllers

// Monitoring internal + alert webhook + status staging/noindex
// (kartu #39).
//
// - Middleware mencatat tiap request (total, 5xx, latensi) ke bucket
//   menit di memori; agregat per jam di-flush ke tabel monitor_hourly
//   supaya angka 24 jam bertahan melewati restart.
// - Halaman admin Monitoring menampilkan status DB, versi, uptime,
//   error rate 1 jam/24 jam, dan request 5xx terakhir.
// - Alert webhook generik (POST JSON) dikonfigurasi admin; secret
//   header disimpan di settings dan tidak pernah ditampilkan ulang,
//   tidak masuk audit log, dan URL webhook tidak dicatat utuh (hanya
//   host) karena URL bisa mengandung token.
// - Keterbatasan jujur: bila proses aplikasi mati total, alert dari
//   dalam aplikasi tidak bisa terkirim. Untuk "blog down" tetap perlu
//   monitor eksternal yang memukul /healthz (dan /healthz/detail
//   dengan HEALTH_TOKEN bila ingin detail).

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
	"strconv"
	"strings"
	"time"

	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/monitoring"
	"github.com/junandia/jugoblog/internal/version"
)

// --- Middleware pencatat metrik -------------------------------------

type statusRecorder struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (r *statusRecorder) WriteHeader(code int) {
	if !r.wrote {
		r.status = code
		r.wrote = true
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if !r.wrote {
		r.WriteHeader(http.StatusOK)
	}
	return r.ResponseWriter.Write(b)
}

// Flush diteruskan supaya upgrade satu klik (streaming status) tetap jalan.
func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		if !r.wrote {
			r.WriteHeader(http.StatusOK)
		}
		f.Flush()
	}
}

// MonitoringMiddleware membungkus seluruh handler: catat metrik lalu,
// bila request ini 5xx, periksa ambang alert di goroutine terpisah
// supaya respons pengunjung tidak menunggu webhook.
func (a *App) MonitoringMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		latency := time.Since(start)
		// Path tanpa query string: query bisa mengandung token.
		a.mon().Record(start, r.Method, r.URL.Path, rec.status, latency)
		if rec.status >= 500 && rec.status <= 599 {
			go a.maybeAlertErrorThreshold(context.Background(), time.Now())
		}
	})
}

// mon mengembalikan monitor, dibuat malas untuk App literal di test lama.
func (a *App) mon() *monitoring.Monitor {
	if a.monitor == nil {
		a.monitor = monitoring.New()
	}
	return a.monitor
}

// MonitorSnapshot ringkasan metrik saat ini (halaman admin/health).
func (a *App) MonitorSnapshot() monitoring.Snapshot {
	return a.mon().Snapshot(time.Now())
}

// InitMonitoring memuat base per jam dari database. Dipanggil main
// saat startup; flush hanya berjalan setelah base termuat supaya
// angka di DB tidak pernah mundur setelah restart.
func (a *App) InitMonitoring(ctx context.Context) {
	if a.Store == nil || a.Store.DB == nil {
		return
	}
	hours, err := a.Store.LoadMonitorHours(ctx, time.Now().Add(-48*time.Hour))
	if err != nil {
		log.Printf("monitoring: gagal memuat base per jam: %v", err)
		return
	}
	a.mon().LoadBase(hours)
}

// flushMonitoring menulis agregat jam berjalan + jam sebelumnya ke DB.
func (a *App) flushMonitoring(ctx context.Context) {
	if a.Store == nil || a.Store.DB == nil || !a.mon().BaseLoaded() {
		return
	}
	now := time.Now().In(models.Jakarta)
	for _, t := range []time.Time{now.Add(-time.Hour), now} {
		h := a.mon().HourTotals(t)
		if h.Requests == 0 {
			continue
		}
		if err := a.Store.SaveMonitorHour(ctx, h); err != nil {
			log.Printf("monitoring: flush jam %s gagal: %v", h.HourStart.Format("2006-01-02 15:00"), err)
		}
	}
}

// StartMonitoring menjalankan pekerjaan latar: flush metrik tiap
// menit, ping database tiap menit (alert saat transisi sehat->gagal
// dan pemulihan), dan prune agregat >90 hari sekali sehari.
// Dipanggil sekali dari main; berhenti saat ctx selesai.
func (a *App) StartMonitoring(ctx context.Context) {
	a.InitMonitoring(ctx)
	go func() {
		flush := time.NewTicker(time.Minute)
		defer flush.Stop()
		prune := time.NewTicker(24 * time.Hour)
		defer prune.Stop()
		a.checkDBHealth(ctx, true)
		for {
			select {
			case <-ctx.Done():
				return
			case <-flush.C:
				a.flushMonitoring(ctx)
				a.checkDBHealth(ctx, false)
			case <-prune.C:
				if a.Store != nil && a.Store.DB != nil {
					_ = a.Store.PruneMonitorHours(ctx, time.Now().Add(-90*24*time.Hour))
				}
			}
		}
	}()
}

// checkDBHealth mem-ping database; alert terkirim hanya pada transisi
// sehat->gagal (dengan cooldown) dan satu alert pemulihan saat
// kembali sehat, supaya tidak spam tiap menit.
func (a *App) checkDBHealth(ctx context.Context, initial bool) bool {
	if a.Store == nil || a.Store.DB == nil {
		return false
	}
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	err := a.Store.PingDB(pingCtx)
	cancel()
	healthy := err == nil

	if healthy {
		// Hangatkan cache konfigurasi alert selagi DB bisa dibaca,
		// supaya alert db_unhealthy tetap terkirim saat DB mati.
		_ = a.loadAlertConfig(ctx)
	}
	a.alertMu.Lock()
	wasKnown, wasHealthy := a.dbHealthKnown, a.dbHealthy
	a.dbHealthKnown, a.dbHealthy = true, healthy
	a.alertMu.Unlock()

	if initial || !wasKnown {
		return healthy
	}
	if wasHealthy && !healthy {
		msg := "Health check internal gagal: database tidak menjawab ping."
		if err != nil {
			msg += " (" + truncate(err.Error(), 200) + ")"
		}
		a.sendAlert(ctx, "db_unhealthy", msg, nil, true)
	} else if !wasHealthy && healthy {
		a.sendAlert(ctx, "db_recovered", "Database kembali menjawab ping (pemulihan).", nil, true)
	}
	return healthy
}

// --- Konfigurasi alert ----------------------------------------------

type alertConfig struct {
	Enabled         bool
	WebhookURL      string
	Secret          string // header X-JuGoBlog-Alert-Secret; tidak ditampilkan ulang
	Threshold5xx    int    // jumlah 5xx dalam jendela yang memicu alert
	WindowMinutes   int
	CooldownMinutes int
}

func (c alertConfig) valid() bool {
	return c.Enabled && c.WebhookURL != ""
}

// loadAlertConfig membaca konfigurasi dari settings (atau override
// test). Hasil baca sukses di-cache di memori; bila database tidak
// bisa dibaca (mis. sedang mati — justru saat alert paling penting),
// cache terakhir dipakai.
func (a *App) loadAlertConfig(ctx context.Context) alertConfig {
	if a.alertCfgOverride != nil {
		return *a.alertCfgOverride
	}
	if a.Store == nil || a.Store.DB == nil {
		a.alertMu.Lock()
		defer a.alertMu.Unlock()
		if a.alertCfgCached != nil {
			return *a.alertCfgCached
		}
		return alertConfig{Threshold5xx: 5, WindowMinutes: 5, CooldownMinutes: 30}
	}
	readCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	readErr := false
	get := func(k string) string {
		v, err := a.Store.GetSetting(readCtx, k)
		if err != nil {
			readErr = true
			return ""
		}
		return v
	}
	cfg := alertConfig{
		Enabled:         get("alert_enabled") == "1",
		WebhookURL:      get("alert_webhook_url"),
		Secret:          get("alert_webhook_secret"),
		Threshold5xx:    atoiDefault(get("alert_threshold_5xx"), 5),
		WindowMinutes:   atoiDefault(get("alert_window_minutes"), 5),
		CooldownMinutes: atoiDefault(get("alert_cooldown_minutes"), 30),
	}
	if cfg.Threshold5xx < 1 {
		cfg.Threshold5xx = 5
	}
	if cfg.WindowMinutes < 1 {
		cfg.WindowMinutes = 5
	}
	if cfg.CooldownMinutes < 0 {
		cfg.CooldownMinutes = 30
	}
	a.alertMu.Lock()
	defer a.alertMu.Unlock()
	if readErr && a.alertCfgCached != nil {
		return *a.alertCfgCached
	}
	if !readErr {
		cached := cfg
		a.alertCfgCached = &cached
	}
	return cfg
}

func atoiDefault(s string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return def
	}
	return n
}

// validateWebhookURL hanya menerima http/https dengan host. URL hanya
// pernah dituju bila dikonfigurasi admin sendiri di halaman Monitoring.
func validateWebhookURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fmt.Errorf("URL webhook kosong")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("URL webhook harus http:// atau https:// dengan host yang valid")
	}
	return nil
}

func webhookHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "(tidak valid)"
	}
	return u.Host
}

// alertPayload isi POST JSON ke webhook.
type alertPayload struct {
	Event   string         `json:"event"`
	Site    string         `json:"site"`
	Env     string         `json:"env"`
	Version string         `json:"version"`
	Time    string         `json:"time"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

// sendAlert mengirim satu alert bila konfigurasi aktif. Mengembalikan
// true bila terkirim (HTTP 2xx). Kegagalan dicatat audit + log tanpa
// URL utuh dan tanpa secret. respectCooldown=false untuk tombol Tes.
func (a *App) sendAlert(ctx context.Context, event, message string, details map[string]any, respectCooldown bool) bool {
	cfg := a.loadAlertConfig(ctx)
	if !cfg.valid() {
		return false
	}
	now := time.Now()
	if respectCooldown {
		a.alertMu.Lock()
		if a.alertLastSent == nil {
			a.alertLastSent = map[string]time.Time{}
		}
		last := a.alertLastSent[event]
		if !last.IsZero() && now.Sub(last) < time.Duration(cfg.CooldownMinutes)*time.Minute {
			a.alertMu.Unlock()
			return false
		}
		// Tandai sebelum kirim supaya ledakan error bersamaan tidak
		// mengirim banyak alert paralel.
		a.alertLastSent[event] = now
		a.alertMu.Unlock()
	}
	payload := alertPayload{
		Event:   event,
		Site:    a.Cfg.SiteURL,
		Env:     a.Cfg.Env,
		Version: version.Current(),
		Time:    now.In(models.Jakarta).Format(time.RFC3339),
		Message: message,
		Details: details,
	}
	body, _ := json.Marshal(payload)
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, cfg.WebhookURL, bytes.NewReader(body))
	if err != nil {
		a.auditAlert(ctx, event, "gagal membuat request webhook ke "+webhookHost(cfg.WebhookURL))
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "JuGoBlog-Alert/"+version.Current())
	if cfg.Secret != "" {
		req.Header.Set("X-JuGoBlog-Alert-Secret", cfg.Secret)
	}
	client := a.alertClient
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		log.Printf("alert %s ke %s gagal: %v", event, webhookHost(cfg.WebhookURL), err)
		a.auditAlert(ctx, event, "gagal terkirim ke "+webhookHost(cfg.WebhookURL)+": "+truncate(err.Error(), 200))
		return false
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		a.auditAlert(ctx, event, fmt.Sprintf("webhook %s menjawab HTTP %d", webhookHost(cfg.WebhookURL), resp.StatusCode))
		return false
	}
	a.auditAlert(ctx, event, "terkirim ke "+webhookHost(cfg.WebhookURL))
	// Simpan jejak terakhir untuk halaman Monitoring (tanpa URL/secret).
	if a.alertCfgOverride == nil && a.Store != nil && a.Store.DB != nil {
		_ = a.Store.SetSettings(ctx, map[string]string{
			"alert_last_sent_at": now.In(models.Jakarta).Format(time.RFC3339),
			"alert_last_event":   event,
		})
	}
	return true
}

// auditAlert mencatat hasil alert ke audit log (user sistem).
func (a *App) auditAlert(ctx context.Context, event, details string) {
	if a.Store == nil || a.Store.DB == nil {
		return
	}
	entry := models.AuditEntry{
		Username: "sistem", Action: "monitoring.alert",
		ObjectType: "monitoring", ObjectLabel: event,
		Details: truncate(details, 1000),
	}
	if err := a.Store.InsertAudit(ctx, entry); err != nil {
		log.Printf("audit alert %s gagal dicatat: %v", event, err)
	}
}

// maybeAlertErrorThreshold memeriksa ambang 5xx; dipanggil setelah
// request 5xx (goroutine) dan langsung oleh test.
func (a *App) maybeAlertErrorThreshold(ctx context.Context, now time.Time) bool {
	cfg := a.loadAlertConfig(ctx)
	if !cfg.valid() {
		return false
	}
	count := a.mon().ErrorsInWindow(now, time.Duration(cfg.WindowMinutes)*time.Minute)
	if count < int64(cfg.Threshold5xx) {
		return false
	}
	msg := fmt.Sprintf("Error 5xx melonjak: %d error dalam %d menit terakhir (ambang %d).",
		count, cfg.WindowMinutes, cfg.Threshold5xx)
	return a.sendAlert(ctx, "error_threshold", msg, map[string]any{
		"errors_5xx": count, "window_minutes": cfg.WindowMinutes, "threshold": cfg.Threshold5xx,
	}, true)
}

// --- Noindex staging (settings site_noindex) -------------------------

// EffectiveNoIndex: env staging/NOINDEX selalu memaksa noindex
// (pengaman staging tidak bisa dimatikan dari admin); di luar itu
// setting site_noindex=1 menyalakan noindex dari admin. Hasil setting
// di-cache 30 detik supaya tidak query DB tiap request.
func (a *App) EffectiveNoIndex(ctx context.Context) bool {
	if a.Cfg.NoIndex {
		return true
	}
	if a.Store == nil || a.Store.DB == nil {
		return false
	}
	a.noindexMu.Lock()
	if time.Now().Before(a.noindexExpiry) {
		v := a.noindexSetting
		a.noindexMu.Unlock()
		return v
	}
	a.noindexMu.Unlock()
	v, err := a.Store.GetSetting(ctx, "site_noindex")
	if err != nil {
		return false
	}
	a.noindexMu.Lock()
	a.noindexSetting = v == "1"
	a.noindexExpiry = time.Now().Add(30 * time.Second)
	a.noindexMu.Unlock()
	return v == "1"
}

func (a *App) setNoIndexCache(v bool) {
	a.noindexMu.Lock()
	a.noindexSetting = v
	a.noindexExpiry = time.Now().Add(30 * time.Second)
	a.noindexMu.Unlock()
}

// --- Health detail ----------------------------------------------------

// HealthDetail GET /healthz/detail — hanya admin login atau token
// HEALTH_TOKEN (header Authorization: Bearer / X-Health-Token).
// /healthz polos tetap ringan untuk load balancer/monitor eksternal.
func (a *App) HealthDetail(w http.ResponseWriter, r *http.Request) {
	authorized := false
	if a.Cfg.HealthToken != "" {
		sent := r.Header.Get("X-Health-Token")
		if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
			sent = strings.TrimPrefix(auth, "Bearer ")
		}
		if subtle.ConstantTimeCompare([]byte(sent), []byte(a.Cfg.HealthToken)) == 1 {
			authorized = true
		}
	}
	if !authorized {
		if u, ok := a.currentUser(r); ok && u.Role == "admin" {
			authorized = true
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if !authorized {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"status":"unauthorized"}`)
		return
	}
	dbOK := false
	dbErr := ""
	if a.Store == nil || a.Store.DB == nil {
		dbErr = "database tidak dikonfigurasi"
	} else {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		err := a.Store.PingDB(ctx)
		cancel()
		dbOK = err == nil
		if err != nil {
			dbErr = truncate(err.Error(), 200)
		}
	}
	snap := a.MonitorSnapshot()
	status := "ok"
	code := http.StatusOK
	if !dbOK {
		status = "degraded"
		code = http.StatusServiceUnavailable
	}
	out := map[string]any{
		"status":         status,
		"version":        version.Current(),
		"env":            a.Cfg.Env,
		"noindex":        a.EffectiveNoIndex(r.Context()),
		"uptime_sec":     snap.UptimeSec,
		"db_ok":          dbOK,
		"requests_1h":    snap.Last1h.Requests,
		"errors_5xx_1h":  snap.Last1h.Errors5xx,
		"error_rate_1h":  snap.Last1h.ErrorRate(),
		"requests_24h":   snap.Last24h.Requests,
		"errors_5xx_24h": snap.Last24h.Errors5xx,
		"avg_ms_1h":      snap.Last1h.AvgMs(),
		"p95_ms_1h":      snap.Last1h.P95Ms(),
	}
	if dbErr != "" {
		out["db_error"] = dbErr
	}
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(out)
}

// --- Halaman admin Monitoring ----------------------------------------

type monitoringData struct {
	Page
	Version   string
	Env       string
	DBOK      bool
	DBError   string
	Uptime    string
	StartedAt string
	Last1h    monitoring.Bucket
	Last24h   monitoring.Bucket
	Rate1h    string
	Rate24h   string
	Avg1h     string
	P95_1h    int64
	Avg24h    string
	P95_24h   int64
	Recent    []monitoring.ErrorEvent
	// Alert (secret tidak pernah dikirim ke template).
	AlertEnabled    bool
	AlertWebhookURL string
	AlertHasSecret  bool
	AlertThreshold  int
	AlertWindow     int
	AlertCooldown   int
	AlertLastSent   string
	AlertLastEvent  string
	// Staging/noindex.
	NoIndexEffective bool
	NoIndexFromEnv   bool
	NoIndexSetting   bool
	HealthTokenSet   bool
}

func formatUptime(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d detik", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%d menit", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%d jam %d menit", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%d hari %d jam", int(d.Hours())/24, int(d.Hours())%24)
}

func (a *App) monitoringPageData(r *http.Request) monitoringData {
	ctx := r.Context()
	snap := a.MonitorSnapshot()
	cfg := a.loadAlertConfig(ctx)
	get := func(k string) string {
		if a.Store == nil {
			return ""
		}
		v, _ := a.Store.GetSetting(ctx, k)
		return v
	}
	dbOK, dbErr := false, ""
	if a.Store == nil || a.Store.DB == nil {
		dbErr = "database tidak dikonfigurasi"
	} else {
		pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		err := a.Store.PingDB(pingCtx)
		cancel()
		dbOK = err == nil
		if err != nil {
			dbErr = truncate(err.Error(), 200)
		}
	}
	return monitoringData{
		Version: version.Current(), Env: a.Cfg.Env,
		DBOK: dbOK, DBError: dbErr,
		Uptime:    formatUptime(time.Duration(snap.UptimeSec) * time.Second),
		StartedAt: snap.StartedAt.In(models.Jakarta).Format("2006-01-02 15:04:05 WIB"),
		Last1h:    snap.Last1h, Last24h: snap.Last24h,
		Rate1h:  fmt.Sprintf("%.2f%%", snap.Last1h.ErrorRate()),
		Rate24h: fmt.Sprintf("%.2f%%", snap.Last24h.ErrorRate()),
		Avg1h:   fmt.Sprintf("%.1f", snap.Last1h.AvgMs()), P95_1h: snap.Last1h.P95Ms(),
		Avg24h: fmt.Sprintf("%.1f", snap.Last24h.AvgMs()), P95_24h: snap.Last24h.P95Ms(),
		Recent:           snap.Recent,
		AlertEnabled:     cfg.Enabled,
		AlertWebhookURL:  cfg.WebhookURL,
		AlertHasSecret:   cfg.Secret != "",
		AlertThreshold:   cfg.Threshold5xx,
		AlertWindow:      cfg.WindowMinutes,
		AlertCooldown:    cfg.CooldownMinutes,
		AlertLastSent:    get("alert_last_sent_at"),
		AlertLastEvent:   get("alert_last_event"),
		NoIndexEffective: a.EffectiveNoIndex(ctx),
		NoIndexFromEnv:   a.Cfg.NoIndex,
		NoIndexSetting:   get("site_noindex") == "1",
		HealthTokenSet:   a.Cfg.HealthToken != "",
	}
}

func (a *App) renderMonitoring(w http.ResponseWriter, r *http.Request, flash, errMsg string, status int) {
	p := a.page(w, r, "Monitoring — JuGoBlog")
	p.Active = "monitoring"
	p.Flash = flash
	p.Error = errMsg
	data := a.monitoringPageData(r)
	data.Page = p
	a.render(w, "admin_monitoring", data, status)
}

// Monitoring halaman admin Monitoring (admin saja).
func (a *App) Monitoring(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	a.renderMonitoring(w, r, r.URL.Query().Get("flash"), "", http.StatusOK)
}

// SaveAlertSettings menyimpan konfigurasi webhook alert. Secret kosong
// berarti "jangan ubah"; centang hapus secret untuk mengosongkan.
func (a *App) SaveAlertSettings(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	enabled := r.FormValue("alert_enabled") == "1"
	webhookURL := strings.TrimSpace(r.FormValue("alert_webhook_url"))
	if enabled || webhookURL != "" {
		if err := validateWebhookURL(webhookURL); err != nil {
			a.renderMonitoring(w, r, "", "Pengaturan alert tidak disimpan: "+err.Error(), http.StatusUnprocessableEntity)
			return
		}
	}
	threshold := atoiDefault(r.FormValue("alert_threshold_5xx"), 5)
	window := atoiDefault(r.FormValue("alert_window_minutes"), 5)
	cooldown := atoiDefault(r.FormValue("alert_cooldown_minutes"), 30)
	if threshold < 1 || threshold > 1000 || window < 1 || window > 1440 || cooldown < 0 || cooldown > 10080 {
		a.renderMonitoring(w, r, "", "Pengaturan alert tidak disimpan: ambang/jendela/cooldown di luar batas wajar.", http.StatusUnprocessableEntity)
		return
	}
	vals := map[string]string{
		"alert_enabled":          map[bool]string{true: "1", false: "0"}[enabled],
		"alert_webhook_url":      webhookURL,
		"alert_threshold_5xx":    strconv.Itoa(threshold),
		"alert_window_minutes":   strconv.Itoa(window),
		"alert_cooldown_minutes": strconv.Itoa(cooldown),
	}
	if r.FormValue("alert_clear_secret") == "1" {
		vals["alert_webhook_secret"] = ""
	} else if secret := r.FormValue("alert_webhook_secret"); secret != "" {
		vals["alert_webhook_secret"] = secret
	}
	if err := a.Store.SetSettings(ctx, vals); err != nil {
		a.renderMonitoring(w, r, "", "Pengaturan alert gagal disimpan. Periksa log server.", http.StatusInternalServerError)
		log.Printf("simpan pengaturan alert oleh %s gagal: %v", user.Username, err)
		return
	}
	// Perbarui cache memori supaya alert DB-mati memakai config terbaru.
	_ = a.loadAlertConfig(ctx)
	// Audit tanpa URL utuh dan tanpa secret.
	a.audit(r, user, "", "monitoring.alert_settings", "monitoring", 0, "pengaturan alert",
		fmt.Sprintf("aktif=%v host=%s ambang=%d/%dmenit cooldown=%dmenit",
			enabled, webhookHost(webhookURL), threshold, window, cooldown))
	a.renderMonitoring(w, r, "Pengaturan alert tersimpan.", "", http.StatusOK)
}

// TestAlert mengirim alert tes ke webhook terkonfigurasi (tanpa cooldown).
func (a *App) TestAlert(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	cfg := a.loadAlertConfig(r.Context())
	if cfg.WebhookURL == "" {
		a.renderMonitoring(w, r, "", "Tes alert gagal: URL webhook belum dikonfigurasi. Simpan pengaturan dulu.", http.StatusUnprocessableEntity)
		return
	}
	// Tes tetap jalan walau alert dinonaktifkan, supaya admin bisa
	// membuktikan webhook sebelum mengaktifkan pemicu otomatis.
	wasOverride := a.alertCfgOverride
	if !cfg.Enabled {
		forced := cfg
		forced.Enabled = true
		a.alertCfgOverride = &forced
		defer func() { a.alertCfgOverride = wasOverride }()
	}
	if a.sendAlert(r.Context(), "test", "Alert tes dari halaman Monitoring JuGoBlog. Bila pesan ini sampai, webhook bekerja.", nil, false) {
		a.audit(r, user, "", "monitoring.alert_test", "monitoring", 0, "tes alert", "terkirim ke "+webhookHost(cfg.WebhookURL))
		a.renderMonitoring(w, r, "Alert tes terkirim ke "+webhookHost(cfg.WebhookURL)+". Periksa layanan penerima.", "", http.StatusOK)
		return
	}
	a.audit(r, user, "", "monitoring.alert_test", "monitoring", 0, "tes alert", "gagal ke "+webhookHost(cfg.WebhookURL))
	a.renderMonitoring(w, r, "", "Alert tes gagal terkirim ke "+webhookHost(cfg.WebhookURL)+". Periksa URL, secret, dan log penerima (detail di Audit Log).", http.StatusBadGateway)
}

// SaveNoIndexSetting toggle site_noindex dari admin. Env staging
// tetap memaksa noindex apa pun setting ini (pengaman).
func (a *App) SaveNoIndexSetting(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	on := r.FormValue("site_noindex") == "1"
	val := "0"
	if on {
		val = "1"
	}
	if err := a.Store.SetSettings(r.Context(), map[string]string{"site_noindex": val}); err != nil {
		a.renderMonitoring(w, r, "", "Pengaturan noindex gagal disimpan. Periksa log server.", http.StatusInternalServerError)
		return
	}
	a.setNoIndexCache(on)
	a.InvalidateRedirects() // cache halaman publik membawa header lama
	a.audit(r, user, "", "monitoring.noindex", "monitoring", 0, "toggle noindex",
		fmt.Sprintf("site_noindex=%s env_memaksa=%v", val, a.Cfg.NoIndex))
	msg := "Noindex dimatikan dari pengaturan admin. Mesin pencari boleh mengindeks situs ini."
	if on {
		msg = "Noindex dinyalakan: robots.txt Disallow: / dan header X-Robots-Tag noindex aktif. Situs tidak akan diindeks."
	}
	if a.Cfg.NoIndex {
		msg += " Catatan: environment staging tetap memaksa noindex apa pun setting ini."
	}
	a.renderMonitoring(w, r, msg, "", http.StatusOK)
}
