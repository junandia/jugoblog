package monitoring

import (
	"testing"
	"time"
)

func TestRecordSnapshotWindows(t *testing.T) {
	m := New()
	now := time.Date(2026, 12, 19, 10, 30, 0, 0, time.UTC)
	// 10 request dalam 5 menit: 2 error 5xx.
	for i := 0; i < 8; i++ {
		m.Record(now.Add(-time.Minute), "GET", "/", 200, 40*time.Millisecond)
	}
	m.Record(now, "GET", "/rusak/", 500, 900*time.Millisecond)
	m.Record(now, "POST", "/api/posts", 503, 1200*time.Millisecond)
	// Request lama 2 jam lalu: masuk 24 jam, tidak masuk 1 jam.
	m.Record(now.Add(-2*time.Hour), "GET", "/lama/", 200, 20*time.Millisecond)

	s := m.Snapshot(now)
	if s.Last5m.Requests != 10 || s.Last5m.Errors5xx != 2 {
		t.Errorf("5m = %d req %d err, mau 10/2", s.Last5m.Requests, s.Last5m.Errors5xx)
	}
	if s.Last1h.Requests != 10 || s.Last1h.ErrorRate() != 20 {
		t.Errorf("1h = %d req rate %.1f, mau 10/20", s.Last1h.Requests, s.Last1h.ErrorRate())
	}
	if s.Last24h.Requests != 11 {
		t.Errorf("24h = %d req, mau 11", s.Last24h.Requests)
	}
	if got := m.ErrorsInWindow(now, 5*time.Minute); got != 2 {
		t.Errorf("ErrorsInWindow = %d, mau 2", got)
	}
	if len(s.Recent) != 2 || s.Recent[0].Path != "/api/posts" {
		t.Errorf("recent = %+v, mau terbaru /api/posts di depan", s.Recent)
	}
	// p95: 8x40ms (bin 50), 900ms (bin 1000), 1200ms (bin 2500);
	// target ceil(9.5)=10 -> bin 2500.
	if s.Last1h.P95Ms() != 2500 {
		t.Errorf("p95 1h = %d, mau 2500", s.Last1h.P95Ms())
	}
	if s.Last1h.AvgMs() <= 0 {
		t.Errorf("avg 1h = %v, mau > 0", s.Last1h.AvgMs())
	}
}

func TestBaseMergeAndHourTotals(t *testing.T) {
	m := New()
	hour := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	base := HourBucket{HourStart: hour}
	base.Requests = 100
	base.Errors5xx = 3
	base.LatencySumMs = 5000
	base.Hist[1] = 100
	m.LoadBase([]HourBucket{base})
	if !m.BaseLoaded() {
		t.Fatal("BaseLoaded false setelah LoadBase")
	}
	now := hour.Add(30 * time.Minute)
	m.Record(now, "GET", "/", 200, 30*time.Millisecond)
	m.Record(now, "GET", "/x/", 500, 30*time.Millisecond)

	s := m.Snapshot(now)
	if s.Last24h.Requests != 102 || s.Last24h.Errors5xx != 4 {
		t.Errorf("24h gabungan = %d/%d, mau 102/4", s.Last24h.Requests, s.Last24h.Errors5xx)
	}
	total := m.HourTotals(hour)
	if total.Requests != 102 || total.Errors5xx != 4 {
		t.Errorf("HourTotals = %d/%d, mau 102/4 (flush tidak mundur)", total.Requests, total.Errors5xx)
	}
}

func TestRecentCap(t *testing.T) {
	m := New()
	now := time.Now()
	for i := 0; i < 60; i++ {
		m.Record(now, "GET", "/e/", 500, time.Millisecond)
	}
	if got := len(m.RecentErrors()); got != 50 {
		t.Errorf("recent cap = %d, mau 50", got)
	}
}
