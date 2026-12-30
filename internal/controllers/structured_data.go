package controllers

// Structured data JSON-LD (schema.org) + sitemap gambar.
//
// Semua JSON-LD dibangun dari struct Go lalu di-marshal encoding/json
// dengan SetEscapeHTML(true) (default encoder): karakter <, >, &
// menjadi \u003c dst, sehingga judul berisi "</script>" tidak bisa
// menutup tag script. Hasil marshal server itulah satu-satunya yang
// dibungkus template.JS — tidak pernah string mentah dari user.
//
// FAQPage hanya terbit bila konten benar-benar punya pola tanya-jawab
// jelas (lihat detectFAQ); bila tidak yakin, tidak ditampilkan.

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/junandia/jugoblog/internal/models"
)

// --- Tipe JSON-LD ---

type ldOrganization struct {
	Type string `json:"@type"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

type ldPerson struct {
	Type        string   `json:"@type"`
	ID          string   `json:"@id,omitempty"`
	Name        string   `json:"name"`
	URL         string   `json:"url,omitempty"`
	Image       string   `json:"image,omitempty"`
	Description string   `json:"description,omitempty"`
	SameAs      []string `json:"sameAs,omitempty"`
	KnowsAbout  []string `json:"knowsAbout,omitempty"`
}

// ldProfilePage halaman profil author (kartu #64): ProfilePage
// dengan mainEntity Person dari data profil nyata.
type ldProfilePage struct {
	Context     string         `json:"@context"`
	Type        string         `json:"@type"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	URL         string         `json:"url"`
	InLanguage  string         `json:"inLanguage"`
	Publisher   ldOrganization `json:"publisher"`
	MainEntity  *ldPerson      `json:"mainEntity"`
}

type ldEntryPoint struct {
	Type        string `json:"@type"`
	URLTemplate string `json:"urlTemplate"`
}

type ldSearchAction struct {
	Type       string       `json:"@type"`
	Target     ldEntryPoint `json:"target"`
	QueryInput string       `json:"query-input"`
}

type ldWebSite struct {
	Context         string         `json:"@context"`
	Type            string         `json:"@type"`
	Name            string         `json:"name"`
	URL             string         `json:"url"`
	Description     string         `json:"description,omitempty"`
	InLanguage      string         `json:"inLanguage"`
	Publisher       ldOrganization `json:"publisher"`
	PotentialAction ldSearchAction `json:"potentialAction"`
}

type ldMainEntity struct {
	Type string `json:"@type"`
	ID   string `json:"@id"`
}

type ldBlogPosting struct {
	Context          string         `json:"@context"`
	Type             string         `json:"@type"`
	Headline         string         `json:"headline"`
	Description      string         `json:"description,omitempty"`
	Image            string         `json:"image,omitempty"`
	DatePublished    string         `json:"datePublished,omitempty"`
	DateModified     string         `json:"dateModified,omitempty"`
	Author           *ldPerson      `json:"author,omitempty"`
	Publisher        ldOrganization `json:"publisher"`
	MainEntityOfPage ldMainEntity   `json:"mainEntityOfPage"`
	ArticleSection   string         `json:"articleSection,omitempty"`
	Keywords         string         `json:"keywords,omitempty"`
	InLanguage       string         `json:"inLanguage"`
}

type ldWebPage struct {
	Context     string         `json:"@context"`
	Type        string         `json:"@type"` // WebPage atau CollectionPage
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	URL         string         `json:"url"`
	InLanguage  string         `json:"inLanguage"`
	Publisher   ldOrganization `json:"publisher"`
}

type ldListItem struct {
	Type     string `json:"@type"`
	Position int    `json:"position"`
	Name     string `json:"name"`
	Item     string `json:"item"`
}

type ldBreadcrumb struct {
	Context         string       `json:"@context"`
	Type            string       `json:"@type"`
	ItemListElement []ldListItem `json:"itemListElement"`
}

type ldAnswer struct {
	Type string `json:"@type"`
	Text string `json:"text"`
}

type ldQuestion struct {
	Type           string   `json:"@type"`
	Name           string   `json:"name"`
	AcceptedAnswer ldAnswer `json:"acceptedAnswer"`
}

type ldFAQPage struct {
	Context    string       `json:"@context"`
	Type       string       `json:"@type"`
	MainEntity []ldQuestion `json:"mainEntity"`
}

const ldContext = "https://schema.org"

// marshalJSONLD marshal satu objek structured data dengan HTML escaping
// aktif (</script> di dalam string menjadi <\/script> ter-escape
// \u003c/script\u003e). Gagal marshal -> "" (tidak dirender).
func marshalJSONLD(v any) template.JS {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(true)
	if err := enc.Encode(v); err != nil {
		return ""
	}
	return template.JS(strings.TrimSpace(buf.String()))
}

func (a *App) ldLanguage() string {
	if a.Cfg.Language != "" {
		return a.Cfg.Language
	}
	return "id"
}

// ldOrganization publisher: nama dari site_title settings/config
// (main.go memuat settings site_title ke Cfg.SiteTitle saat startup).
func (a *App) ldOrganization() ldOrganization {
	return ldOrganization{Type: "Organization", Name: a.Cfg.SiteTitle, URL: a.Cfg.SiteURL + "/"}
}

// ldBreadcrumbList items: pasangan (nama, URL absolut) berurutan.
func ldBreadcrumbList(items [][2]string) ldBreadcrumb {
	bc := ldBreadcrumb{Context: ldContext, Type: "BreadcrumbList"}
	for i, it := range items {
		bc.ItemListElement = append(bc.ItemListElement, ldListItem{
			Type: "ListItem", Position: i + 1, Name: it[0], Item: it[1],
		})
	}
	return bc
}

func ldScripts(objs ...any) []template.JS {
	var out []template.JS
	for _, o := range objs {
		if s := marshalJSONLD(o); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// homeJSONLD WebSite + SearchAction (publisher Organization nested).
func (a *App) homeJSONLD() []template.JS { return a.homeJSONLDFor(a.ldLanguage()) }

func (a *App) homeJSONLDFor(lang string) []template.JS {
	lang = models.NormalizeLanguage(lang)
	site := ldWebSite{
		Context: ldContext, Type: "WebSite",
		Name: a.Cfg.SiteTitle, URL: a.Cfg.SiteURL + langPrefix(lang) + "/",
		Description: a.Cfg.SiteDescription,
		InLanguage:  lang,
		Publisher:   a.ldOrganization(),
		PotentialAction: ldSearchAction{
			Type: "SearchAction",
			Target: ldEntryPoint{
				Type:        "EntryPoint",
				URLTemplate: a.Cfg.SiteURL + langPrefix(lang) + "/cari/?q={search_term_string}",
			},
			QueryInput: "required name=search_term_string",
		},
	}
	return ldScripts(site)
}

// postJSONLD artikel: BlogPosting + BreadcrumbList (+ FAQPage bila
// pola tanya-jawab jelas). Halaman (type page): WebPage + breadcrumb
// (+ FAQPage bila pola jelas).
func (a *App) postJSONLD(post models.Post, canonical, description string, author ...*models.User) []template.JS {
	home := [2]string{labelsFor(post.Lang()).Home, a.Cfg.SiteURL + langPrefix(post.Lang()) + "/"}
	last := [2]string{post.Title, canonical}
	var objs []any
	if post.Type == "page" {
		objs = append(objs, ldWebPage{
			Context: ldContext, Type: "WebPage",
			Name: post.Title, Description: description, URL: canonical,
			InLanguage: post.Lang(), Publisher: a.ldOrganization(),
		}, ldBreadcrumbList([][2]string{home, last}))
	} else {
		bp := ldBlogPosting{
			Context: ldContext, Type: "BlogPosting",
			Headline: post.Title, Description: description,
			Publisher:        a.ldOrganization(),
			MainEntityOfPage: ldMainEntity{Type: "WebPage", ID: canonical},
			InLanguage:       post.Lang(),
		}
		img := post.FeaturedImageURL
		if img == "" {
			img = post.OGImageURL
		}
		if img != "" {
			bp.Image = a.absURL(img)
		}
		published := post.PublishedAt
		if published.IsZero() {
			published = post.CreatedAt
		}
		if !published.IsZero() {
			bp.DatePublished = published.Format(time.RFC3339)
		}
		modified := post.UpdatedAt
		if modified.IsZero() {
			modified = published
		}
		if !modified.IsZero() {
			bp.DateModified = modified.Format(time.RFC3339)
		}
		if post.AuthorName != "" {
			var profile *models.User
			if len(author) > 0 {
				profile = author[0]
			}
			bp.Author = a.ldPersonFor(post.AuthorName, post.AuthorSlug, post.Lang(), profile)
		}
		bp.ArticleSection = post.CategoryName
		var keywords []string
		seen := map[string]bool{}
		for _, kw := range append([]string{post.FocusKeyword}, tagNames(post.Tags)...) {
			kw = strings.TrimSpace(kw)
			if kw != "" && !seen[strings.ToLower(kw)] {
				seen[strings.ToLower(kw)] = true
				keywords = append(keywords, kw)
			}
		}
		bp.Keywords = strings.Join(keywords, ", ")
		crumbs := [][2]string{home}
		if post.CategorySlug != "" && post.CategoryName != "" {
			crumbs = append(crumbs, [2]string{post.CategoryName, a.absURL(post.CategoryURLPath())})
		}
		crumbs = append(crumbs, last)
		objs = append(objs, bp, ldBreadcrumbList(crumbs))
	}
	if faq, ok := detectFAQ(post.ContentHTML); ok {
		objs = append(objs, faq)
	}
	return ldScripts(objs...)
}

func tagNames(tags []models.Tag) []string {
	names := make([]string, 0, len(tags))
	for _, t := range tags {
		names = append(names, t.Name)
	}
	return names
}

// archiveJSONLD arsip kategori/tag/author: CollectionPage + breadcrumb.
func (a *App) archiveJSONLD(title, canonical, description string) []template.JS {
	return a.archiveJSONLDFor(title, canonical, description, a.ldLanguage())
}

func (a *App) archiveJSONLDFor(title, canonical, description, lang string) []template.JS {
	lang = models.NormalizeLanguage(lang)
	page := ldWebPage{
		Context: ldContext, Type: "CollectionPage",
		Name: title, Description: description, URL: canonical,
		InLanguage: lang, Publisher: a.ldOrganization(),
	}
	bc := ldBreadcrumbList([][2]string{
		{labelsFor(lang).Home, a.Cfg.SiteURL + langPrefix(lang) + "/"},
		{title, canonical},
	})
	return ldScripts(page, bc)
}

// ldPersonFor schema Person author (kartu #64). URL halaman author
// sesuai bahasa artikel; @id stabil di URL Indonesia. Image,
// description (bio), sameAs, dan knowsAbout hanya terisi dari data
// profil nyata yang diisi admin/author — sameAs persis tautan
// https valid dari profil, tidak pernah dikarang. Email tidak
// pernah masuk schema.
func (a *App) ldPersonFor(name, slug, lang string, profile *models.User) *ldPerson {
	person := &ldPerson{Type: "Person", Name: name}
	if slug != "" {
		person.ID = a.absURL("/author/"+slug+"/") + "#person"
		person.URL = a.absURL(langPrefix(lang) + "/author/" + slug + "/")
	}
	if profile != nil {
		if profile.AvatarURL != "" {
			person.Image = a.absURL(profile.AvatarURL)
		}
		person.Description = profile.BioFor(lang)
		person.SameAs = profile.SameAsURLs()
		person.KnowsAbout = profile.ExpertiseFor(lang)
	}
	return person
}

// authorJSONLD halaman author: ProfilePage (mainEntity Person kaya)
// + breadcrumb. Dipakai /author/{slug}/ dan /en/author/{slug}/.
func (a *App) authorJSONLD(author models.User, canonical, description, lang string) []template.JS {
	lang = models.NormalizeLanguage(lang)
	page := ldProfilePage{
		Context: ldContext, Type: "ProfilePage",
		Name: author.DisplayName, Description: description, URL: canonical,
		InLanguage: lang, Publisher: a.ldOrganization(),
		MainEntity: a.ldPersonFor(author.DisplayName, author.Slug, lang, &author),
	}
	bc := ldBreadcrumbList([][2]string{
		{labelsFor(lang).Home, a.Cfg.SiteURL + langPrefix(lang) + "/"},
		{author.DisplayName, canonical},
	})
	return ldScripts(page, bc)
}

// --- Deteksi FAQ konservatif ---

var (
	// Heading h2/h3 (kandidat pertanyaan / penanda section FAQ).
	reHeading23 = regexp.MustCompile(`(?is)<h([23])\b[^>]*>(.*?)</h[23]\s*>`)
	// Heading apa pun sebagai batas akhir jawaban.
	reHeadingAny = regexp.MustCompile(`(?is)<h[1-6]\b`)
	reParagraph  = regexp.MustCompile(`(?is)<p\b[^>]*>(.*?)</p\s*>`)
	reScript     = regexp.MustCompile(`(?is)<(script|style)\b.*?</(script|style)\s*>`)
	reTag        = regexp.MustCompile(`(?s)<[^>]*>`)
)

// stripHTMLText teks polos dari potongan HTML: tag dibuang, entity
// di-unescape, whitespace dirapikan.
func stripHTMLText(s string) string {
	s = reScript.ReplaceAllString(s, " ")
	s = reTag.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return strings.Join(strings.Fields(s), " ")
}

func truncateRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)[:max]
	// Potong di batas kata terakhir bila memungkinkan.
	if i := strings.LastIndex(string(r), " "); i > max/2 {
		return strings.TrimSpace(string(r)[:i])
	}
	return strings.TrimSpace(string(r))
}

// detectFAQ mengenali pola tanya-jawab yang jelas di konten:
//
//   - heading h2/h3 berakhiran "?" diikuti minimal satu paragraf
//     jawaban sebelum heading berikutnya, atau
//   - di dalam section h2 yang mengandung "FAQ"/"Tanya Jawab"/
//     "Pertanyaan yang Sering", heading h3 (dengan/tanpa "?") diikuti
//     paragraf jawaban.
//
// Minimal 2 pasangan; kurang dari itu (atau ragu) -> tidak ada FAQPage.
// Jawaban hanya teks paragraf (HTML di-strip), maks 1000 karakter;
// pertanyaan maks 300 karakter; maks 20 pasangan.
func detectFAQ(contentHTML string) (ldFAQPage, bool) {
	if strings.TrimSpace(contentHTML) == "" {
		return ldFAQPage{}, false
	}
	locs := reHeading23.FindAllStringSubmatchIndex(contentHTML, -1)
	var questions []ldQuestion
	inFAQSection := false
	for _, loc := range locs {
		level := contentHTML[loc[2]:loc[3]]
		headingText := stripHTMLText(contentHTML[loc[4]:loc[5]])
		if level == "2" {
			lower := strings.ToLower(headingText)
			inFAQSection = strings.Contains(lower, "faq") ||
				strings.Contains(lower, "tanya jawab") ||
				strings.Contains(lower, "pertanyaan yang sering")
		}
		isQuestion := strings.HasSuffix(headingText, "?") ||
			(level == "3" && inFAQSection)
		if !isQuestion || headingText == "" || utf8.RuneCountInString(headingText) > 300 {
			continue
		}
		// Jawaban: paragraf-paragraf antara akhir heading ini dan
		// heading berikutnya (level apa pun).
		rest := contentHTML[loc[1]:]
		if next := reHeadingAny.FindStringIndex(rest); next != nil {
			rest = rest[:next[0]]
		}
		var answers []string
		for _, p := range reParagraph.FindAllStringSubmatch(rest, -1) {
			if text := stripHTMLText(p[1]); text != "" {
				answers = append(answers, text)
			}
		}
		if len(answers) == 0 {
			continue
		}
		answer := truncateRunes(strings.Join(answers, " "), 1000)
		if answer == "" {
			continue
		}
		questions = append(questions, ldQuestion{
			Type: "Question", Name: headingText,
			AcceptedAnswer: ldAnswer{Type: "Answer", Text: answer},
		})
		if len(questions) >= 20 {
			break
		}
	}
	if len(questions) < 2 {
		return ldFAQPage{}, false
	}
	return ldFAQPage{Context: ldContext, Type: "FAQPage", MainEntity: questions}, true
}

// --- Sitemap gambar ---

type imageSitemapImage struct {
	Loc     string `xml:"image:loc"`
	Title   string `xml:"image:title,omitempty"`
	Caption string `xml:"image:caption,omitempty"`
}

type imageSitemapURL struct {
	Loc    string              `xml:"loc"`
	Images []imageSitemapImage `xml:"image:image"`
}

type imageSitemapURLSet struct {
	XMLName    xml.Name          `xml:"urlset"`
	Xmlns      string            `xml:"xmlns,attr"`
	XmlnsImage string            `xml:"xmlns:image,attr"`
	URLs       []imageSitemapURL `xml:"url"`
}

var (
	reImgTag  = regexp.MustCompile(`(?is)<img\b[^>]*>`)
	reImgSrc  = regexp.MustCompile(`(?is)\bsrc\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	reImgAlt  = regexp.MustCompile(`(?is)\balt\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	maxImages = 100 // maks gambar per artikel di sitemap gambar
)

func imgAttr(tag string, re *regexp.Regexp) string {
	m := re.FindStringSubmatch(tag)
	if m == nil {
		return ""
	}
	for _, g := range m[1:] {
		if g != "" {
			return html.UnescapeString(strings.TrimSpace(g))
		}
	}
	return ""
}

// resolveImageURL mengubah src gambar (absolut/relatif/protocol-
// relative) menjadi URL absolut http(s); "" bila tidak layak
// (data URI, kosong, skema lain).
func (a *App) resolveImageURL(src, pageURL string) string {
	src = strings.TrimSpace(src)
	if src == "" || strings.HasPrefix(strings.ToLower(src), "data:") {
		return ""
	}
	base, err := url.Parse(pageURL)
	if err != nil {
		return ""
	}
	ref, err := url.Parse(src)
	if err != nil {
		return ""
	}
	resolved := base.ResolveReference(ref)
	if resolved.Scheme != "http" && resolved.Scheme != "https" {
		return ""
	}
	return resolved.String()
}

// postImages gambar satu artikel/halaman untuk sitemap gambar:
// featured image dulu, lalu <img> di konten; dedupe per URL.
func (a *App) postImages(post models.Post) []imageSitemapImage {
	pageURL := a.absURL("/" + post.Slug + "/")
	var images []imageSitemapImage
	seen := map[string]bool{}
	add := func(src, alt string) {
		loc := a.resolveImageURL(src, pageURL)
		if loc == "" || seen[loc] || len(images) >= maxImages {
			return
		}
		seen[loc] = true
		img := imageSitemapImage{Loc: loc}
		if alt = strings.TrimSpace(alt); alt != "" {
			img.Title = alt
			img.Caption = alt
		}
		images = append(images, img)
	}
	if post.FeaturedImageURL != "" {
		add(post.FeaturedImageURL, post.FeaturedImageAlt)
	}
	for _, tag := range reImgTag.FindAllString(post.ContentHTML, -1) {
		add(imgAttr(tag, reImgSrc), imgAttr(tag, reImgAlt))
	}
	return images
}

// SitemapImages GET /sitemap-images.xml — artikel/halaman tampil
// publik yang punya gambar (featured dan/atau gambar di konten).
func (a *App) SitemapImages(w http.ResponseWriter, r *http.Request) {
	posts, err := a.Store.SitemapEntries(r.Context())
	if err != nil {
		a.serverError(w, "sitemap gambar", err)
		return
	}
	set := imageSitemapURLSet{
		Xmlns:      "http://www.sitemaps.org/schemas/sitemap/0.9",
		XmlnsImage: "http://www.google.com/schemas/sitemap-image/1.1",
	}
	for _, p := range posts {
		images := a.postImages(p)
		if len(images) == 0 {
			continue
		}
		set.URLs = append(set.URLs, imageSitemapURL{
			Loc: a.absURL(p.URLPath()), Images: images,
		})
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	fmt.Fprint(w, xml.Header)
	_ = xml.NewEncoder(w).Encode(set)
}
