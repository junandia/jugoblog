package updatecheck

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.1.0", "0.1.0", 0},
		{"v0.2.0", "0.1.9", 1},
		{"0.1.0", "0.2.0", -1},
		{"1.0.0", "0.9.9", 1},
		{"1.0.0-beta", "1.0.0", -1},
		{"1.0.0", "1.0.0-rc.1", 1},
		{"1.0.0-alpha", "1.0.0-alpha.1", -1},
		{"1.0.0+build5", "1.0.0", 0},
		{"0.1", "0.1.0", 0},
	}
	for _, c := range cases {
		if got := CompareSemver(c.a, c.b); got != c.want {
			t.Errorf("CompareSemver(%q,%q)=%d, mau %d", c.a, c.b, got, c.want)
		}
	}
	if !IsNewer("0.1.0", "v0.2.0") || IsNewer("0.2.0", "0.1.0") {
		t.Error("IsNewer salah")
	}
}

func TestLatestDariMockAPI(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/repos/junandia/jugoblog/releases/latest" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v0.2.0","name":"JuGoBlog 0.2.0","html_url":"https://example.test/r","body":"catatan","published_at":"2026-12-18T00:00:00Z"}`))
	}))
	defer srv.Close()
	rel, err := Checker{BaseURL: srv.URL, Token: "token-rahasia"}.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rel.Version != "0.2.0" || rel.Tag != "v0.2.0" || rel.Notes != "catatan" {
		t.Errorf("release salah: %+v", rel)
	}
	if gotAuth != "Bearer token-rahasia" {
		t.Errorf("header Authorization tidak terkirim: %q", gotAuth)
	}
}

func TestLatestBelumAdaRelease(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r) // belum ada release membalas 404
	}))
	defer srv.Close()
	_, err := Checker{BaseURL: srv.URL}.Latest(context.Background())
	if !errors.Is(err, ErrNoRelease) {
		t.Errorf("mau ErrNoRelease, dapat %v", err)
	}
}
