package controllers

import (
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/junandia/jugoblog/internal/models"
)

// Sitemap news Google + RSS per arsip (kartu #34).

type newsPublication struct {
	Name     string `xml:"news:name"`
	Language string `xml:"news:language"`
}
type newsEntry struct {
	Publication     newsPublication `xml:"news:publication"`
	PublicationDate string          `xml:"news:publication_date"`
	Title           string          `xml:"news:title"`
}
type newsURL struct {
	Loc  string    `xml:"loc"`
	News newsEntry `xml:"news:news"`
}
type newsURLSet struct {
	XMLName   xml.Name  `xml:"urlset"`
	Xmlns     string    `xml:"xmlns,attr"`
	XmlnsNews string    `xml:"xmlns:news,attr"`
	URLs      []newsURL `xml:"url"`
}

// SitemapNews GET /sitemap-news.xml — format Google News: hanya
// artikel yang terbit dalam 2 hari terakhir (kedua bahasa, bahasa
// per artikel di news:language), maks 1000 entri.
func (a *App) SitemapNews(w http.ResponseWriter, r *http.Request) {
	since := time.Now().Add(-48 * time.Hour)
	posts, err := a.Store.NewsSitemapEntries(r.Context(), since)
	if err != nil {
		a.serverError(w, "sitemap news", err)
		return
	}
	set := newsURLSet{
		Xmlns:     "http://www.sitemaps.org/schemas/sitemap/0.9",
		XmlnsNews: "http://www.google.com/schemas/sitemap-news/0.9",
	}
	for _, p := range posts {
		if p.PublishedAt.IsZero() || p.PublishedAt.Before(since) {
			continue
		}
		set.URLs = append(set.URLs, newsURL{
			Loc: a.absURL(p.URLPath()),
			News: newsEntry{
				Publication:     newsPublication{Name: a.Cfg.SiteTitle, Language: p.Lang()},
				PublicationDate: p.PublishedAt.Format(time.RFC3339),
				Title:           p.Title,
			},
		})
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	fmt.Fprint(w, xml.Header)
	_ = xml.NewEncoder(w).Encode(set)
}

// archiveFeedPath path RSS arsip: /kategori/{slug}/feed/,
// /tag/{slug}/feed/, /author/{slug}/feed/ (+ prefix /en/category/).
func archiveFeedPath(lang, kind, slug string) string {
	return archivePath(lang, kind, slug) + "feed/"
}

// ArchiveFeed RSS satu arsip kategori/tag/author satu bahasa.
// Term tak dikenal: 404, sama seperti halaman arsipnya.
func (a *App) ArchiveFeed(kind, lang string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		lang = models.NormalizeLanguage(lang)
		slug := r.PathValue("slug")
		title, posts, err := a.Store.ArchiveLang(r.Context(), kind, slug, lang)
		if errors.Is(err, models.ErrPostNotFound) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			a.serverError(w, "feed arsip", err)
			return
		}
		labels := labelsFor(lang)
		label := map[string]string{"kategori": labels.Category, "tag": "Tag", "author": "Author"}[kind]
		channelTitle := a.Cfg.SiteTitle + " — " + label + ": " + title
		desc := "Artikel terbaru " + label + " " + title + " di " + a.Cfg.SiteTitle + "."
		if lang == "en" {
			desc = "Latest " + label + " articles: " + title + " on " + a.Cfg.SiteTitle + "."
		}
		if len(posts) > 20 {
			posts = posts[:20]
		}
		a.writeRSS(w, channelTitle, a.absURL(archivePath(lang, kind, slug)), desc, lang, posts)
	}
}

// writeRSS menulis feed RSS 2.0 dari daftar artikel.
func (a *App) writeRSS(w http.ResponseWriter, title, link, desc, lang string, posts []models.Post) {
	feed := rssFeed{Version: "2.0", Channel: rssChannel{
		Title: title, Link: link, Description: desc, Language: lang,
	}}
	for _, p := range posts {
		item := rssItem{
			Title: p.Title, Link: a.absURL(p.URLPath()),
			GUID: a.absURL(p.URLPath()), Description: p.Excerpt,
		}
		if !p.PublishedAt.IsZero() {
			item.PubDate = p.PublishedAt.Format(time.RFC1123Z)
		}
		feed.Channel.Items = append(feed.Channel.Items, item)
	}
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	fmt.Fprint(w, xml.Header)
	_ = xml.NewEncoder(w).Encode(feed)
}
