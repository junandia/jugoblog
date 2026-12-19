package controllers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/views"
)

// mockWebhook menangkap alert yang dikirim (pengganti layanan luar).
type mockWebhook struct {
	mu      sync.Mutex
	events  []string
	secrets []string
	bodies  []map[string]any
	status  int
}

func (m *mockWebhook) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		m.mu.Lock()
		m.events = append(m.events, body["event"].(string))
		m.secrets = append(m.secrets, r.Header.Get("X-JuGoBlog-Alert-Secret"))
		m.bodies = append(m.bodies, body)
		m.mu.Unlock()
		if m.status != 0 {
			w.WriteHeader(m.status)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
}

func (m *mockWebhook) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.events)
}

func monitoringTestApp(t *testing.T, webhookURL string) *App {
	t.Helper()
	v, err := views.New()
	if err != nil {
		t.Fatalf("views.New: %v", err)
	}
	cfg := config.Config{Env: "staging", SiteURL: "https://stg.example.test", NoIndex: true}
	app := NewApp(v, models.NewStore(nil), cfg)
	app.alertCfgOverride = &alertConfig{
		Enabled: true, WebhookURL: webhookURL, Secret: "rahasia-uji",
		Threshold5xx: 5, WindowMinutes: 5, CooldownMinutes: 30,
	}
	return app
}

func TestAlertTestAndThresholdWithMockWebhook(t *testing.T) {
	mock := &mockWebhook{}
	srv := httptest.NewServer(mock.handler())
	defer srv.Close()
	app := monitoringTestApp(t, srv.URL)
	ctx := context.Background()

	// Alert tes terkirim + secret header ikut, tanpa cooldown.
	if !app.sendAlert(ctx, "test", "tes", nil, false) {
		t.Fatal("alert tes tidak terkirim ke mock webhook")
	}
	if mock.count() != 1 || mock.events[0] != "test" || mock.secrets[0] != "rahasia-uji" {
		t.Fatalf("mock menerima events=%v secrets=%v", mock.events, mock.secrets)
	}
	if mock.bodies[0]["site"] != "https://stg.example.test" || mock.bodies[0]["env"] != "staging" {
		t.Errorf("payload tidak lengkap: %v", mock.bodies[0])
	}

	// Di bawah ambang: tidak ada alert.
	now := time.Now()
	for i := 0; i < 4; i++ {
		app.mon().Record(now, "GET", "/e/", 500, time.Millisecond)
	}
	if app.maybeAlertErrorThreshold(ctx, now) {
		t.Fatal("alert terkirim padahal di bawah ambang 5")
	}
	// Mencapai ambang: alert terkirim sekali.
	app.mon().Record(now, "GET", "/e/", 502, time.Millisecond)
	if !app.maybeAlertErrorThreshold(ctx, now) {
		t.Fatal("alert ambang tidak terkirim saat 5 error/5 menit")
	}
	// Cooldown: panggilan berikutnya tidak spam.
	if app.maybeAlertErrorThreshold(ctx, now.Add(time.Minute)) {
		t.Fatal("alert terkirim lagi padahal masih cooldown")
	}
	if mock.count() != 2 || mock.events[1] != "error_threshold" {
		t.Fatalf("mock events = %v, mau [test error_threshold]", mock.events)
	}
}

func TestAlertWebhookFailure(t *testing.T) {
	mock := &mockWebhook{status: http.StatusInternalServerError}
	srv := httptest.NewServer(mock.handler())
	defer srv.Close()
	app := monitoringTestApp(t, srv.URL)
	if app.sendAlert(context.Background(), "test", "tes", nil, false) {
		t.Fatal("webhook menjawab 500 tapi sendAlert mengaku sukses")
	}
	// Alert nonaktif tidak mengirim apa pun.
	app.alertCfgOverride.Enabled = false
	if app.sendAlert(context.Background(), "test", "tes", nil, false) {
		t.Fatal("alert nonaktif tetap terkirim")
	}
}

func TestValidateWebhookURL(t *testing.T) {
	for _, bad := range []string{"", "ftp://x.test/hook", "bukan-url", "javascript:alert(1)"} {
		if err := validateWebhookURL(bad); err == nil {
			t.Errorf("validateWebhookURL(%q) lolos, mau ditolak", bad)
		}
	}
	for _, good := range []string{"https://hooks.example.test/abc", "http://127.0.0.1:9999/hook"} {
		if err := validateWebhookURL(good); err != nil {
			t.Errorf("validateWebhookURL(%q) ditolak: %v", good, err)
		}
	}
}

func TestHealthDetailAuth(t *testing.T) {
	v, err := views.New()
	if err != nil {
		t.Fatalf("views.New: %v", err)
	}
	cfg := config.Config{Env: "staging", SiteURL: "https://stg.example.test",
		NoIndex: true, HealthToken: "token-uji"}
	app := NewApp(v, models.NewStore(nil), cfg)

	// Tanpa token/sesi: 401, tidak membocorkan detail.
	rec := httptest.NewRecorder()
	app.HealthDetail(rec, httptest.NewRequest(http.MethodGet, "/healthz/detail", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("tanpa token = %d, mau 401", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "uptime") {
		t.Errorf("401 membocorkan detail: %s", rec.Body.String())
	}
	// Token salah: 401.
	req := httptest.NewRequest(http.MethodGet, "/healthz/detail", nil)
	req.Header.Set("X-Health-Token", "salah")
	rec = httptest.NewRecorder()
	app.HealthDetail(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("token salah = %d, mau 401", rec.Code)
	}
	// Token benar: detail JSON (DB nil -> degraded 503, tetap jujur).
	req = httptest.NewRequest(http.MethodGet, "/healthz/detail", nil)
	req.Header.Set("Authorization", "Bearer token-uji")
	rec = httptest.NewRecorder()
	app.HealthDetail(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("token benar tanpa DB = %d, mau 503 degraded", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body bukan JSON: %v", err)
	}
	if body["status"] != "degraded" || body["noindex"] != true {
		t.Errorf("detail tidak jujur: %v", body)
	}
}

func TestMonitoringMiddlewareRecords(t *testing.T) {
	app := monitoringTestApp(t, "")
	app.alertCfgOverride.Enabled = false
	handler := app.MonitoringMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rusak" {
			http.Error(w, "gagal", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/rusak?token=rahasia", nil))
	snap := app.MonitorSnapshot()
	if snap.Last1h.Requests != 2 || snap.Last1h.Errors5xx != 1 {
		t.Fatalf("snapshot = %d req %d err, mau 2/1", snap.Last1h.Requests, snap.Last1h.Errors5xx)
	}
	// Query string (bisa berisi token) tidak boleh tercatat.
	if len(snap.Recent) != 1 || snap.Recent[0].Path != "/rusak" {
		t.Errorf("recent path = %+v, mau /rusak tanpa query", snap.Recent)
	}
}

func TestEffectiveNoIndexEnvForces(t *testing.T) {
	app := monitoringTestApp(t, "") // Env staging + NoIndex true
	if !app.EffectiveNoIndex(context.Background()) {
		t.Fatal("env staging harus memaksa noindex")
	}
	app.Cfg.NoIndex = false
	if app.EffectiveNoIndex(context.Background()) {
		t.Fatal("tanpa env dan tanpa DB/setting, noindex harus nonaktif")
	}
}

func TestAlertConfigCacheFallbackWhenDBDown(t *testing.T) {
	// Simulasi database mati: Store tanpa DB, cache config terisi.
	// Alert db_unhealthy wajib tetap bisa terkirim dari cache.
	mock := &mockWebhook{}
	srv := httptest.NewServer(mock.handler())
	defer srv.Close()
	app := monitoringTestApp(t, "")
	app.alertCfgOverride = nil
	app.alertCfgCached = &alertConfig{
		Enabled: true, WebhookURL: srv.URL, Secret: "rahasia-uji",
		Threshold5xx: 5, WindowMinutes: 5, CooldownMinutes: 30,
	}
	if !app.sendAlert(context.Background(), "db_unhealthy", "db mati", nil, true) {
		t.Fatal("alert db_unhealthy tidak terkirim dari cache saat DB mati")
	}
	if mock.count() != 1 || mock.events[0] != "db_unhealthy" {
		t.Fatalf("mock events = %v, mau [db_unhealthy]", mock.events)
	}
}
