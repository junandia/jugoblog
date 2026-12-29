package linkmonitor

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestExtractLinksDanOccurrences(t *testing.T) {
	content := `<p><a href="/artikel-lain/">Baca <strong>ini</strong></a>
	<a class="x" href='https://contoh.com/halaman?a=1&amp;b=2' target="_blank">Eksternal</a>
	<a href="/artikel-lain/">lagi</a> <a href="#bagian">anchor</a></p>`
	links := ExtractLinks(content)
	if len(links) != 3 {
		t.Fatalf("links = %d, mau 3: %+v", len(links), links)
	}
	if links[0].Href != "/artikel-lain/" || links[0].AnchorText != "Baca ini" {
		t.Errorf("link pertama = %+v", links[0])
	}
	if links[1].Href != "https://contoh.com/halaman?a=1&b=2" {
		t.Errorf("href eksternal tidak unescape: %q", links[1].Href)
	}
	if n := CountOccurrences(content, "/artikel-lain/"); n != 2 {
		t.Errorf("occurrences = %d, mau 2", n)
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		href, base, host string
		kind             Kind
		normalized       string
	}{
		{"/slug/", "/artikel/", "blog.example", KindInternal, "/slug/"},
		{"relatif/", "/kategori/artikel/", "blog.example", KindInternal, "/kategori/artikel/relatif/"},
		{"../lain/", "/kategori/artikel/", "blog.example", KindInternal, "/kategori/lain/"},
		{"https://blog.example/slug/?x=1", "/artikel/", "blog.example", KindInternal, "/slug/?x=1"},
		{"https://lain.example/slug/", "/artikel/", "blog.example", KindExternal, "https://lain.example/slug/"},
		{"//lain.example/slug/", "/artikel/", "blog.example", KindExternal, "https://lain.example/slug/"},
		{"mailto:a@b.example", "/artikel/", "blog.example", KindSkip, ""},
		{"tel:+62812", "/artikel/", "blog.example", KindSkip, ""},
		{"#faq", "/artikel/", "blog.example", KindSkip, ""},
		{"javascript:alert(1)", "/artikel/", "blog.example", KindSkip, ""},
		{"", "/artikel/", "blog.example", KindSkip, ""},
	}
	for _, c := range cases {
		kind, normalized := Classify(c.href, c.base, c.host)
		if kind != c.kind || normalized != c.normalized {
			t.Errorf("Classify(%q) = %s %q, mau %s %q", c.href, kind, normalized, c.kind, c.normalized)
		}
	}
}

func TestClassifyStatusFalsePositiveBukanRusak(t *testing.T) {
	cases := map[int]Result{
		200: ResultOK, 301: ResultOK, 404: ResultBroken, 410: ResultBroken,
		401: ResultUnknown, 403: ResultUnknown, 429: ResultUnknown,
		500: ResultUnknown, 503: ResultUnknown,
	}
	for status, want := range cases {
		if got := ClassifyStatus(status); got != want {
			t.Errorf("ClassifyStatus(%d) = %s, mau %s", status, got, want)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCheckExternalHeadLaluGetDanKlasifikasi(t *testing.T) {
	var methods []string
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		methods = append(methods, r.Method)
		status := http.StatusMethodNotAllowed
		if r.Method == http.MethodGet {
			status = http.StatusNotFound
		}
		return &http.Response{
			StatusCode: status, Body: io.NopCloser(strings.NewReader("")),
			Header: make(http.Header), Request: r,
		}, nil
	})}
	res, status, _ := CheckExternal(client)(context.Background(), "https://contoh.example/hilang")
	if res != ResultBroken || status != 404 {
		t.Fatalf("hasil = %s %d, mau broken 404", res, status)
	}
	if strings.Join(methods, ",") != "HEAD,GET" {
		t.Errorf("methods = %v, mau HEAD lalu GET", methods)
	}
}

func TestCheckExternalPortNonStandarUnknown(t *testing.T) {
	res, _, detail := CheckExternal(nil)(context.Background(), "https://contoh.example:8443/x")
	if res != ResultUnknown || !strings.Contains(detail, "anti-SSRF") {
		t.Fatalf("hasil = %s %q, mau unknown anti-SSRF", res, detail)
	}
}

func TestSafeDialMenolakLoopback(t *testing.T) {
	_, err := safeDialContext(context.Background(), "tcp", "127.0.0.1:80")
	if err == nil || !strings.Contains(err.Error(), "non-publik") {
		t.Fatalf("safeDialContext loopback err = %v, mau ditolak non-publik", err)
	}
	_, err = safeDialContext(context.Background(), "tcp", "169.254.169.254:80")
	if err == nil || !strings.Contains(err.Error(), "non-publik") {
		t.Fatalf("safeDialContext metadata err = %v, mau ditolak non-publik", err)
	}
}

func TestSuggestTargetTypoDanTidakYakin(t *testing.T) {
	candidates := []Candidate{
		{Path: "/cara-install-wordpress/", Label: "Cara Install WordPress"},
		{Path: "/tips-seo-blog/", Label: "Tips SEO Blog"},
		{Path: "/kategori/tutorial/", Label: "Kategori Tutorial"},
	}
	sug, ok := SuggestTarget("/cara-instal-wordpress/", candidates)
	if !ok || sug.Path != "/cara-install-wordpress/" {
		t.Fatalf("saran typo = %+v ok=%v", sug, ok)
	}
	if _, ok := SuggestTarget("/xyzzy-plugh-qqq/", candidates); ok {
		t.Error("path acak tidak boleh dapat saran (tidak mengarang)")
	}
	if _, ok := SuggestTarget("/tips-seo-blog/", candidates); ok {
		// Path persis sama dikecualikan; kandidat lain tidak mirip.
		t.Error("path yang sudah ada tidak boleh menyarankan dirinya")
	}
}

func TestReplaceHref(t *testing.T) {
	content := `<p><a href="/lama/" class="x">satu</a> <a href='/lama/'>dua</a> <a href="/lain/">tiga</a></p>`
	out, n := ReplaceHref(content, "/lama/", "/baru/")
	if n != 2 {
		t.Fatalf("replaced = %d, mau 2: %s", n, out)
	}
	if strings.Contains(out, "/lama/") || !strings.Contains(out, `href="/baru/" class="x"`) ||
		!strings.Contains(out, "href='/baru/'") || !strings.Contains(out, `href="/lain/"`) {
		t.Errorf("hasil replace salah: %s", out)
	}
	if _, n := ReplaceHref(content, "/tidak-ada/", "/baru/"); n != 0 {
		t.Errorf("replaced tidak-ada = %d, mau 0", n)
	}
}
