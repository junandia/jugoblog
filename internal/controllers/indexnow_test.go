package controllers

import (
	"testing"
	"time"

	"github.com/junandia/jugoblog/internal/models"
)

func TestValidIndexNowKey(t *testing.T) {
	for key, want := range map[string]bool{
		"abcdef0123456789abcdef0123456789": true,
		"abc-def-123":                      true,
		"pendek":                           false,
		"ada spasi di sini ya":             false,
		"ada_titik.txt":                    false,
		"":                                 false,
	} {
		if got := validIndexNowKey(key); got != want {
			t.Errorf("validIndexNowKey(%q)=%v mau %v", key, got, want)
		}
	}
}

func TestIndexNowBackoff(t *testing.T) {
	want := []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}
	for i, w := range want {
		if got := indexNowBackoff(i + 1); got != w {
			t.Errorf("backoff percobaan %d = %v mau %v", i+1, got, w)
		}
	}
}

func TestIsLocalHost(t *testing.T) {
	for host, want := range map[string]bool{
		"blog.example.com": false,
		"localhost":        true,
		"localhost:8080":   true,
		"127.0.0.1:8080":   true,
		"[::1]:8080":       true,
		"staging.local":    true,
	} {
		if got := isLocalHost(host); got != want {
			t.Errorf("isLocalHost(%q)=%v mau %v", host, got, want)
		}
	}
}

// TestIndexNowChanges keputusan antre murni: terbit/berubah,
// terjadwal, slug berubah, diturunkan, dihapus, draft/pending/
// approved tidak diping, terjadwal dibatalkan tanpa ping.
func TestIndexNowChanges(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, models.Jakarta)
	pub := func(slug, lang, status string, at time.Time) *models.Post {
		return &models.Post{ID: 7, Slug: slug, Language: lang, Status: status, PublishedAt: at}
	}
	past := now.Add(-time.Hour)
	future := now.Add(2 * time.Hour)
	cases := []struct {
		name          string
		before, after *models.Post
		want          []string // "action path"
	}{
		{"baru terbit", nil, pub("halo", "id", "published", past), []string{"upsert /halo/"}},
		{"baru terbit EN", nil, pub("hello", "en", "published", past), []string{"upsert /en/hello/"}},
		{"draft baru", nil, pub("halo", "id", "draft", time.Time{}), nil},
		{"pending baru", nil, pub("halo", "id", "pending", time.Time{}), nil},
		{"approved belum terbit", nil, pub("halo", "id", "approved", time.Time{}), nil},
		{"terjadwal", nil, pub("halo", "id", "scheduled", future), []string{"upsert /halo/"}},
		{"berubah saat terbit", pub("halo", "id", "published", past), pub("halo", "id", "published", past), []string{"upsert /halo/"}},
		{"slug berubah", pub("lama", "id", "published", past), pub("baru", "id", "published", past),
			[]string{"upsert /baru/", "removed /lama/"}},
		{"diturunkan ke draft", pub("halo", "id", "published", past), pub("halo", "id", "draft", past),
			[]string{"removed /halo/"}},
		{"dihapus saat terbit", pub("halo", "id", "published", past), nil, []string{"removed /halo/"}},
		{"dihapus saat draft", pub("halo", "id", "draft", time.Time{}), nil, nil},
		{"terjadwal dibatalkan", pub("halo", "id", "scheduled", future), pub("halo", "id", "draft", future),
			[]string{"cancel-upsert /halo/"}},
		{"terjadwal dihapus", pub("halo", "id", "scheduled", future), nil, []string{"cancel-upsert /halo/"}},
		{"dijadwal ulang dari terbit", pub("halo", "id", "published", past), pub("halo", "id", "scheduled", future),
			[]string{"upsert /halo/", "removed /halo/"}},
	}
	for _, c := range cases {
		got := indexNowChanges(c.before, c.after, now)
		var gotStr []string
		for _, ch := range got {
			gotStr = append(gotStr, ch.Action+" "+ch.Path)
		}
		if len(gotStr) != len(c.want) {
			t.Errorf("%s: dapat %v mau %v", c.name, gotStr, c.want)
			continue
		}
		for i := range gotStr {
			if gotStr[i] != c.want[i] {
				t.Errorf("%s: dapat %v mau %v", c.name, gotStr, c.want)
				break
			}
		}
	}
	// Terjadwal: NotBefore = jam terbit, bukan sekarang.
	changes := indexNowChanges(nil, pub("halo", "id", "scheduled", future), now)
	if len(changes) != 1 || !changes[0].NotBefore.Equal(future) {
		t.Errorf("terjadwal NotBefore=%v mau %v", changes, future)
	}
}
