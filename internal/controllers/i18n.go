package controllers

import "github.com/junandia/jugoblog/internal/models"

// Label antarmuka frontend dwibahasa (kartu #44). Bahasa utama id
// di path biasa, en di prefix /en/ — subdomain en. butuh DNS +
// sertifikat keputusan terpisah, prefix bisa dipetakan ke subdomain
// nanti tanpa mengubah struktur konten. Admin tetap Indonesia.
type uiLabels struct {
	Home, Latest, Highlights, Categories, Category, Pages string
	Search, SearchPlaceholder, SearchAria                 string
	Archive, Articles, Article, Related, Contents         string
	Share, CopyLink, By, Tags, ViewAll, EmptyHome         string
	EmptyArchive, SearchTitle, SearchResults, Found       string
	PageOf, Prev, Next, NoResults, TypeKeyword            string
	NotFoundTitle, NotFoundBody, BackHome                 string
	AdSlot, MenuAria, TopLinksAria, CatNavAria, Contact   string
	Series, Part, Of, PrevPart, NextPart, AllParts        string
	SeriesInCategory                                      string
	WrittenBy, AboutAuthor, Expertise, ProfileLinks       string
	MoreFromAuthor, AllArticlesBy, ArticlesBy             string
}

func labelsFor(lang string) uiLabels {
	if models.NormalizeLanguage(lang) == "en" {
		return uiLabels{
			Home: "Home", Latest: "Latest", Highlights: "Highlights",
			Categories: "Categories", Category: "Category", Pages: "Pages",
			Search: "Search", SearchPlaceholder: "Search articles…", SearchAria: "Search articles",
			Archive: "Archive", Articles: "articles", Article: "Article",
			Related: "Related Articles", Contents: "Contents",
			Share: "Share:", CopyLink: "Copy Link", By: "By", Tags: "Tags:",
			ViewAll: "View all →", EmptyHome: "No published articles yet.",
			EmptyArchive: "No articles in this archive yet.",
			SearchTitle:  "Search", SearchResults: "Search results",
			Found: "articles found", PageOf: "page", Prev: "‹ Previous", Next: "Next ›",
			NoResults:     "No articles match your search. Try another keyword, or browse the latest articles.",
			TypeKeyword:   "Type a keyword to search articles on",
			NotFoundTitle: "Page not found",
			NotFoundBody:  "The article or page you are looking for does not exist, or has moved. Try searching below, or head back home.",
			BackHome:      "← Back to the homepage", AdSlot: "Ad Space",
			MenuAria: "Open category menu", TopLinksAria: "Top links", CatNavAria: "Category menu", Contact: "Contact",
			Series: "Series", Part: "Part", Of: "of",
			PrevPart: "‹ Previous part", NextPart: "Next part ›",
			AllParts: "View all parts", SeriesInCategory: "Series in this category",
			WrittenBy: "Written by", AboutAuthor: "About the author",
			Expertise: "Expertise", ProfileLinks: "Profile links",
			MoreFromAuthor: "More from this author",
			AllArticlesBy:  "View all articles by", ArticlesBy: "Articles by",
		}
	}
	return uiLabels{
		Home: "Beranda", Latest: "Terbaru", Highlights: "Sorotan",
		Categories: "Kategori", Category: "Kategori", Pages: "Halaman",
		Search: "Cari", SearchPlaceholder: "Cari artikel…", SearchAria: "Cari artikel",
		Archive: "Arsip", Articles: "artikel", Article: "Artikel",
		Related: "Artikel Terkait", Contents: "Daftar Isi",
		Share: "Bagikan:", CopyLink: "Salin Link", By: "Oleh", Tags: "Tag:",
		ViewAll: "Lihat semua →", EmptyHome: "Belum ada artikel terbit.",
		EmptyArchive: "Belum ada artikel di arsip ini.",
		SearchTitle:  "Pencarian", SearchResults: "Hasil pencarian",
		Found: "artikel ditemukan", PageOf: "halaman", Prev: "‹ Sebelumnya", Next: "Berikutnya ›",
		NoResults:     "Tidak ada artikel yang cocok. Coba kata kunci lain, atau lihat artikel terbaru di samping.",
		TypeKeyword:   "Ketik kata kunci untuk mencari artikel di",
		NotFoundTitle: "Halaman tidak ditemukan",
		NotFoundBody:  "Artikel atau halaman yang kamu cari tidak ada, atau sudah dipindah. Coba cari di bawah ini, atau kembali ke halaman depan.",
		BackHome:      "← Kembali ke halaman depan", AdSlot: "Ruang Iklan",
		MenuAria: "Buka menu kategori", TopLinksAria: "Tautan atas", CatNavAria: "Menu kategori", Contact: "Kontak",
		Series: "Seri", Part: "Bagian", Of: "dari",
		PrevPart: "‹ Bagian sebelumnya", NextPart: "Bagian berikutnya ›",
		AllParts: "Lihat semua bagian", SeriesInCategory: "Seri di kategori ini",
		WrittenBy: "Ditulis oleh", AboutAuthor: "Tentang penulis",
		Expertise: "Keahlian", ProfileLinks: "Tautan profil",
		MoreFromAuthor: "Artikel lain dari penulis ini",
		AllArticlesBy:  "Lihat semua artikel oleh", ArticlesBy: "Artikel oleh",
	}
}

// langPrefix prefix URL bahasa: "" untuk id, "/en" untuk en.
func langPrefix(lang string) string {
	if models.NormalizeLanguage(lang) == "en" {
		return "/en"
	}
	return ""
}

// archivePath path arsip sesuai bahasa (segmen kategori/category).
func archivePath(lang, kind, slug string) string {
	seg := kind
	if models.NormalizeLanguage(lang) == "en" && kind == "kategori" {
		seg = "category"
	}
	return langPrefix(lang) + "/" + seg + "/" + slug + "/"
}
