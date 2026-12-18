// Package updatecheck memeriksa release terbaru JuGoBlog di GitHub.
//
// Cek + info release; pengunduhan/penggantian binary untuk upgrade
// satu klik ada di internal/upgrade (asset release ikut dikembalikan
// di sini agar satu panggilan API cukup).
// Repo junandia/jugoblog bersifat public, jadi cek release tidak butuh
// token; token opsional (env GITHUB_TOKEN) hanya untuk rate limit
// dan tidak pernah ditampilkan ke pengguna.
package updatecheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Asset adalah satu file lampiran release GitHub.
type Asset struct {
	Name               string
	BrowserDownloadURL string
	Size               int64
}

// Release adalah hasil cek release terbaru.
type Release struct {
	Version     string // tanpa awalan v, mis. "0.2.0"
	Tag         string // tag asli, mis. "v0.2.0"
	Name        string
	URL         string
	Notes       string
	PublishedAt time.Time
	Assets      []Asset
}

// AssetByName mencari asset berdasarkan nama persis.
func (r Release) AssetByName(name string) (Asset, bool) {
	for _, a := range r.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return Asset{}, false
}

// ErrNoRelease berarti API tidak memberi release: belum ada release
// yang diterbitkan, atau akses ditolak/rate-limit.
var ErrNoRelease = errors.New("release tidak ditemukan (belum ada release, atau akses ditolak)")

// Checker memanggil GitHub Releases API. BaseURL bisa diganti untuk test.
type Checker struct {
	BaseURL string // default https://api.github.com
	Repo    string // "junandia/jugoblog"
	Token   string // opsional, tidak pernah ditampilkan
	Client  *http.Client
}

func (c Checker) base() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return "https://api.github.com"
}

func (c Checker) client() *http.Client {
	if c.Client != nil {
		return c.Client
	}
	return &http.Client{Timeout: 5 * time.Second}
}

// Latest mengambil release terbaru dari GitHub.
func (c Checker) Latest(ctx context.Context) (Release, error) {
	repo := c.Repo
	if repo == "" {
		repo = "junandia/jugoblog"
	}
	url := c.base() + "/repos/" + repo + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "JuGoBlog-UpdateCheck")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return Release{}, fmt.Errorf("tidak bisa menghubungi GitHub: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusUnauthorized, http.StatusForbidden:
		// Belum ada release membalas 404; token salah 401;
		// rate-limit/akses ditolak 403. Semua diterjemahkan jujur.
		return Release{}, ErrNoRelease
	default:
		return Release{}, fmt.Errorf("GitHub membalas status %d", resp.StatusCode)
	}
	var payload struct {
		TagName     string    `json:"tag_name"`
		Name        string    `json:"name"`
		HTMLURL     string    `json:"html_url"`
		Body        string    `json:"body"`
		PublishedAt time.Time `json:"published_at"`
		Assets      []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
			Size               int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return Release{}, fmt.Errorf("respons GitHub tidak terbaca: %w", err)
	}
	if payload.TagName == "" {
		return Release{}, ErrNoRelease
	}
	rel := Release{
		Version:     strings.TrimPrefix(payload.TagName, "v"),
		Tag:         payload.TagName,
		Name:        payload.Name,
		URL:         payload.HTMLURL,
		Notes:       payload.Body,
		PublishedAt: payload.PublishedAt,
	}
	for _, a := range payload.Assets {
		rel.Assets = append(rel.Assets, Asset{
			Name: a.Name, BrowserDownloadURL: a.BrowserDownloadURL, Size: a.Size,
		})
	}
	return rel, nil
}

// CompareSemver membandingkan dua versi semver (awalan v boleh ada):
// -1 bila a<b, 0 bila sama, 1 bila a>b. Prerelease (1.0.0-beta) lebih
// tua dari rilis finalnya (1.0.0). Metadata build (+...) diabaikan.
func CompareSemver(a, b string) int {
	pa, preA := parseSemver(a)
	pb, preB := parseSemver(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case preA == "" && preB == "":
		return 0
	case preA == "":
		return 1 // final lebih baru dari prerelease
	case preB == "":
		return -1
	}
	ia := strings.Split(preA, ".")
	ib := strings.Split(preB, ".")
	for i := 0; i < len(ia) && i < len(ib); i++ {
		na, errA := strconv.Atoi(ia[i])
		nb, errB := strconv.Atoi(ib[i])
		switch {
		case errA == nil && errB == nil:
			if na != nb {
				if na < nb {
					return -1
				}
				return 1
			}
		case errA == nil:
			return -1 // numerik lebih tua dari alfanumerik
		case errB == nil:
			return 1
		case ia[i] != ib[i]:
			if ia[i] < ib[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case len(ia) < len(ib):
		return -1
	case len(ia) > len(ib):
		return 1
	}
	return 0
}

// IsNewer melaporkan apakah latest lebih baru dari current.
func IsNewer(current, latest string) bool {
	return CompareSemver(latest, current) > 0
}

func parseSemver(v string) ([3]int, string) {
	v = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "v"))
	if i := strings.Index(v, "+"); i >= 0 {
		v = v[:i]
	}
	pre := ""
	if i := strings.Index(v, "-"); i >= 0 {
		pre = v[i+1:]
		v = v[:i]
	}
	var out [3]int
	for i, part := range strings.Split(v, ".") {
		if i > 2 {
			break
		}
		n, _ := strconv.Atoi(part)
		out[i] = n
	}
	return out, pre
}
