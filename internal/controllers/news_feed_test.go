package controllers

import (
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/junandia/jugoblog/internal/models"
)

func TestSitemapNewsFormatGoogleNews(t *testing.T) {
	set := newsURLSet{
		Xmlns:     "http://www.sitemaps.org/schemas/sitemap/0.9",
		XmlnsNews: "http://www.google.com/schemas/sitemap-news/0.9",
		URLs: []newsURL{
			{Loc: "https://contoh.test/berita-baru/", News: newsEntry{
				Publication:     newsPublication{Name: "Blog Contoh", Language: "id"},
				PublicationDate: time.Date(2026, 12, 21, 10, 0, 0, 0, models.Jakarta).Format(time.RFC3339),
				Title:           "Berita Baru",
			}},
			{Loc: "https://contoh.test/en/fresh-news/", News: newsEntry{
				Publication:     newsPublication{Name: "Blog Contoh", Language: "en"},
				PublicationDate: time.Date(2026, 12, 21, 11, 0, 0, 0, models.Jakarta).Format(time.RFC3339),
				Title:           "Fresh News",
			}},
		},
	}
	raw, err := xml.Marshal(set)
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	for _, want := range []string{
		`xmlns:news="http://www.google.com/schemas/sitemap-news/0.9"`,
		"<news:publication><news:name>Blog Contoh</news:name><news:language>id</news:language></news:publication>",
		"<news:language>en</news:language>",
		"<news:publication_date>2026-12-21T10:00:00+07:00</news:publication_date>",
		"<news:title>Fresh News</news:title>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("sitemap news tidak berisi %q:\n%s", want, body)
		}
	}
	var parsed struct {
		XMLName xml.Name `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
		URLs    []struct {
			Loc  string `xml:"loc"`
			News struct {
				Title string `xml:"http://www.google.com/schemas/sitemap-news/0.9 title"`
			} `xml:"http://www.google.com/schemas/sitemap-news/0.9 news"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("parse sitemap news: %v", err)
	}
	if len(parsed.URLs) != 2 || parsed.URLs[1].News.Title != "Fresh News" {
		t.Errorf("hasil parse salah: %+v", parsed)
	}
}

// Handler dengan data dummy lama: urlset kosong yang valid, bukan error.
func TestSitemapNewsHandlerKosongValid(t *testing.T) {
	app := ldTestApp(false)
	app.Store = models.NewStore(nil)
	rec := httptest.NewRecorder()
	app.SitemapNews(rec, httptest.NewRequest(http.MethodGet, "/sitemap-news.xml", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/xml") {
		t.Errorf("content-type %q", ct)
	}
	if !strings.Contains(rec.Body.String(), "sitemap-news/0.9") {
		t.Errorf("namespace news hilang:\n%s", rec.Body.String())
	}
}

func TestArchiveFeedKategoriDan404(t *testing.T) {
	app := ldTestApp(false)
	app.Store = models.NewStore(nil)

	req := httptest.NewRequest(http.MethodGet, "/kategori/umum/feed/", nil)
	req.SetPathValue("slug", "umum")
	rec := httptest.NewRecorder()
	app.ArchiveFeed("kategori", "id")(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("feed kategori status %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"<rss version=\"2.0\">", "Kategori: Umum",
		"https://contoh.test/kategori/umum/", "<language>id</language>"} {
		if !strings.Contains(body, want) {
			t.Errorf("feed kategori tidak berisi %q:\n%s", want, body)
		}
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/rss+xml") {
		t.Errorf("content-type %q", ct)
	}

	req = httptest.NewRequest(http.MethodGet, "/tag/tidak-ada/feed/", nil)
	req.SetPathValue("slug", "tidak-ada")
	rec = httptest.NewRecorder()
	app.ArchiveFeed("tag", "id")(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("feed tag tak dikenal status %d, mau 404", rec.Code)
	}
}

func TestArchiveFeedPathDwibahasa(t *testing.T) {
	cases := map[string]string{
		archiveFeedPath("id", "kategori", "umum"): "/kategori/umum/feed/",
		archiveFeedPath("en", "kategori", "umum"): "/en/category/umum/feed/",
		archiveFeedPath("id", "tag", "go"):        "/tag/go/feed/",
		archiveFeedPath("en", "author", "admin"):  "/en/author/admin/feed/",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("path %q, mau %q", got, want)
		}
	}
	if !redirectExcludedPath("/sitemap-news.xml") || !redirectExcludedPath("/kategori/umum/feed/") {
		t.Error("sitemap news / feed arsip harus dikecualikan dari redirect+cache")
	}
}
