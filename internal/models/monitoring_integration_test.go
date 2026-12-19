package models_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/database"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/monitoring"
)

// Test integrasi monitoring di database bersih: migration 0008,
// upsert agregat per jam, baca kembali, prune. Jalan hanya bila
// JUGOBLOG_TEST_MONITORING=1 dan DB_NAME mengandung "test"
// (pengaman: tidak pernah menyentuh staging/live).
func TestMonitoringIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_MONITORING") != "1" {
		t.Skip("JUGOBLOG_TEST_MONITORING != 1")
	}
	cfg := config.Load()
	if !strings.Contains(cfg.DBName, "test") {
		t.Fatalf("DB_NAME %q tidak mengandung 'test', menolak jalan", cfg.DBName)
	}
	ctx := context.Background()
	db, err := database.Open(ctx, cfg)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	applied, err := database.Migrate(ctx, db)
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	t.Logf("migration diterapkan: %v", applied)
	store := models.NewStore(db)
	if err := store.PingDB(ctx); err != nil {
		t.Fatalf("PingDB: %v", err)
	}

	hour := time.Date(2026, 12, 19, 9, 0, 0, 0, models.Jakarta)
	h := monitoring.HourBucket{HourStart: hour}
	h.Requests, h.Errors5xx, h.LatencySumMs = 120, 4, 6000
	h.Hist[1], h.Hist[4] = 116, 4
	if err := store.SaveMonitorHour(ctx, h); err != nil {
		t.Fatalf("SaveMonitorHour: %v", err)
	}
	// Upsert jam sama dengan angka lebih besar menimpa, bukan dobel.
	h.Requests, h.Errors5xx = 130, 5
	if err := store.SaveMonitorHour(ctx, h); err != nil {
		t.Fatalf("SaveMonitorHour upsert: %v", err)
	}
	loaded, err := store.LoadMonitorHours(ctx, hour.Add(-time.Hour))
	if err != nil {
		t.Fatalf("LoadMonitorHours: %v", err)
	}
	found := false
	for _, l := range loaded {
		if l.HourStart.Equal(hour) {
			found = true
			if l.Requests != 130 || l.Errors5xx != 5 || l.Hist[1] != 116 {
				t.Errorf("terbaca %+v, mau requests=130 errors=5 hist[1]=116", l.Bucket)
			}
		}
	}
	if !found {
		t.Fatalf("jam %v tidak terbaca dari %v", hour, loaded)
	}
	// Prune menghapus jam lama.
	if err := store.PruneMonitorHours(ctx, hour.Add(time.Hour)); err != nil {
		t.Fatalf("PruneMonitorHours: %v", err)
	}
	loaded, err = store.LoadMonitorHours(ctx, hour.Add(-time.Hour))
	if err != nil {
		t.Fatalf("LoadMonitorHours setelah prune: %v", err)
	}
	for _, l := range loaded {
		if l.HourStart.Equal(hour) {
			t.Errorf("jam lama masih ada setelah prune")
		}
	}
	// Setting alert/noindex memakai tabel settings yang sama.
	if err := store.SetSettings(ctx, map[string]string{
		"site_noindex": "1", "alert_enabled": "0",
	}); err != nil {
		t.Fatalf("SetSettings: %v", err)
	}
	if v, _ := store.GetSetting(ctx, "site_noindex"); v != "1" {
		t.Errorf("site_noindex = %q, mau 1", v)
	}
}
