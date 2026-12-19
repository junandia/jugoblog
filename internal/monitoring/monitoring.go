// Package monitoring mencatat metrik request JuGoBlog secara ringan:
// bucket per menit di memori (24 jam terakhir) untuk jendela 5 menit /
// 1 jam yang akurat, ditambah base per jam yang dimuat dari database
// (tabel monitor_hourly) supaya angka 24 jam bertahan melewati restart.
// Latensi disimpan sebagai histogram kasar untuk perkiraan p95 tanpa
// menyimpan tiap request.
package monitoring

import (
	"sort"
	"sync"
	"time"
)

// Bins batas atas histogram latensi (ms). Bin terakhir adalah >2500.
var Bins = [8]int64{10, 50, 100, 250, 500, 1000, 2500, 1 << 62}

// Bucket agregat satu periode (menit atau jam).
type Bucket struct {
	Requests     int64
	Errors5xx    int64
	LatencySumMs int64
	Hist         [8]int64
}

func (b *Bucket) add(status int, latencyMs int64) {
	b.Requests++
	if status >= 500 && status <= 599 {
		b.Errors5xx++
	}
	if latencyMs < 0 {
		latencyMs = 0
	}
	b.LatencySumMs += latencyMs
	for i, bound := range Bins {
		if latencyMs <= bound {
			b.Hist[i]++
			return
		}
	}
}

func (b *Bucket) merge(o Bucket) {
	b.Requests += o.Requests
	b.Errors5xx += o.Errors5xx
	b.LatencySumMs += o.LatencySumMs
	for i := range b.Hist {
		b.Hist[i] += o.Hist[i]
	}
}

// AvgMs rata-rata latensi ms (0 bila belum ada request).
func (b Bucket) AvgMs() float64 {
	if b.Requests == 0 {
		return 0
	}
	return float64(b.LatencySumMs) / float64(b.Requests)
}

// P95Ms perkiraan p95 dari histogram: batas atas bin tempat persentil
// ke-95 jatuh (bin terakhir dilaporkan 2500+ sebagai 2500). Ini
// perkiraan kasar yang jujur, bukan p95 eksak per request.
func (b Bucket) P95Ms() int64 {
	if b.Requests == 0 {
		return 0
	}
	target := (b.Requests*95 + 99) / 100 // ceil(95%)
	if target < 1 {
		target = 1
	}
	var cum int64
	for i, n := range b.Hist {
		cum += n
		if cum >= target {
			if i == len(Bins)-1 {
				return 2500
			}
			return Bins[i]
		}
	}
	return 2500
}

// ErrorRate persen error 5xx (0-100).
func (b Bucket) ErrorRate() float64 {
	if b.Requests == 0 {
		return 0
	}
	return float64(b.Errors5xx) * 100 / float64(b.Requests)
}

// ErrorEvent satu request 5xx terakhir (untuk halaman Monitoring).
type ErrorEvent struct {
	At        time.Time
	Method    string
	Path      string
	Status    int
	LatencyMs int64
}

// HourBucket satu baris monitor_hourly untuk persistensi.
type HourBucket struct {
	HourStart time.Time
	Bucket
}

// Monitor pengumpul metrik thread-safe.
type Monitor struct {
	mu         sync.Mutex
	startedAt  time.Time
	minutes    map[int64]*Bucket // kunci: unix menit
	baseHours  map[int64]Bucket  // kunci: unix jam, dari database
	baseLoaded bool
	recent     []ErrorEvent // terbaru di depan, maks 50
}

func New() *Monitor {
	return &Monitor{
		startedAt: time.Now(),
		minutes:   map[int64]*Bucket{},
		baseHours: map[int64]Bucket{},
	}
}

// StartedAt waktu proses (monitor) mulai.
func (m *Monitor) StartedAt() time.Time { return m.startedAt }

// Uptime durasi sejak monitor dibuat.
func (m *Monitor) Uptime(now time.Time) time.Duration {
	if now.Before(m.startedAt) {
		return 0
	}
	return now.Sub(m.startedAt)
}

// Record mencatat satu request selesai.
func (m *Monitor) Record(now time.Time, method, path string, status int, latency time.Duration) {
	ms := latency.Milliseconds()
	m.mu.Lock()
	defer m.mu.Unlock()
	key := now.Unix() / 60
	b := m.minutes[key]
	if b == nil {
		b = &Bucket{}
		m.minutes[key] = b
	}
	b.add(status, ms)
	if status >= 500 && status <= 599 {
		m.recent = append([]ErrorEvent{{At: now, Method: method, Path: path, Status: status, LatencyMs: ms}}, m.recent...)
		if len(m.recent) > 50 {
			m.recent = m.recent[:50]
		}
	}
	// Buang bucket menit lebih tua dari 25 jam supaya memori tetap kecil.
	cutoff := now.Add(-25*time.Hour).Unix() / 60
	for k := range m.minutes {
		if k < cutoff {
			delete(m.minutes, k)
		}
	}
}

// LoadBase memuat agregat per jam dari database (sekali; panggilan
// berikutnya mengganti base). Base jam yang sedang berjalan ikut
// dihitung, dan bucket menit proses ini ditambahkan di atasnya —
// setelah restart, flush menulis kembali gabungannya sehingga angka
// tidak mundur.
func (m *Monitor) LoadBase(hours []HourBucket) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.baseHours = map[int64]Bucket{}
	for _, h := range hours {
		m.baseHours[h.HourStart.Unix()/3600] = h.Bucket
	}
	m.baseLoaded = true
}

// BaseLoaded melaporkan base database sudah dimuat (syarat flush aman).
func (m *Monitor) BaseLoaded() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.baseLoaded
}

// window menjumlahkan bucket menit dalam jendela [now-d, now].
func (m *Monitor) windowLocked(now time.Time, d time.Duration) Bucket {
	var out Bucket
	from := now.Add(-d).Unix() / 60
	to := now.Unix() / 60
	for k, b := range m.minutes {
		if k >= from && k <= to {
			out.merge(*b)
		}
	}
	return out
}

// ErrorsInWindow jumlah 5xx dalam jendela (untuk ambang alert).
func (m *Monitor) ErrorsInWindow(now time.Time, d time.Duration) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.windowLocked(now, d).Errors5xx
}

// Snapshot ringkasan untuk halaman Monitoring / health detail.
type Snapshot struct {
	StartedAt time.Time
	UptimeSec int64
	Last5m    Bucket
	Last1h    Bucket
	Last24h   Bucket // base per jam DB + bucket menit proses ini
	Recent    []ErrorEvent
}

// Snapshot mengambil ringkasan saat now.
func (m *Monitor) Snapshot(now time.Time) Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := Snapshot{
		StartedAt: m.startedAt,
		UptimeSec: int64(m.Uptime(now).Seconds()),
		Last5m:    m.windowLocked(now, 5*time.Minute),
		Last1h:    m.windowLocked(now, time.Hour),
		Recent:    append([]ErrorEvent(nil), m.recent...),
	}
	// 24 jam: base per jam (termasuk jam berjalan dari DB) + semua
	// bucket menit 24 jam terakhir dari proses ini. Jam berjalan di
	// base adalah nilai saat flush terakhir sebelum restart; menit
	// proses ini adalah tambahan setelahnya, jadi tidak dobel selama
	// flush menulis gabungan base+menit (lihat HourTotals).
	fromHour := now.Add(-24*time.Hour).Unix() / 3600
	for k, b := range m.baseHours {
		if k >= fromHour {
			s.Last24h.merge(b)
		}
	}
	s.Last24h.merge(m.windowLocked(now, 24*time.Hour))
	// Last1h juga ditambah base jam berjalan bila proses baru restart
	// di tengah jam (bucket menit belum mencakup awal jam).
	if base, ok := m.baseHours[now.Unix()/3600]; ok && m.startedAt.After(now.Truncate(time.Hour)) {
		s.Last1h.merge(base)
	}
	return s
}

// HourTotals gabungan base+menit untuk satu jam, untuk di-flush ke DB.
func (m *Monitor) HourTotals(hourStart time.Time) HourBucket {
	m.mu.Lock()
	defer m.mu.Unlock()
	hourKey := hourStart.Unix() / 3600
	out := HourBucket{HourStart: time.Unix(hourKey*3600, 0).In(hourStart.Location())}
	if base, ok := m.baseHours[hourKey]; ok {
		out.Bucket.merge(base)
	}
	for k, b := range m.minutes {
		if k/60 == hourKey {
			out.Bucket.merge(*b)
		}
	}
	return out
}

// RecentErrors salinan daftar error terakhir.
func (m *Monitor) RecentErrors() []ErrorEvent {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]ErrorEvent(nil), m.recent...)
}

// SortHours mengurutkan HourBucket menaik (helper test/persistensi).
func SortHours(hours []HourBucket) {
	sort.Slice(hours, func(i, j int) bool { return hours[i].HourStart.Before(hours[j].HourStart) })
}
