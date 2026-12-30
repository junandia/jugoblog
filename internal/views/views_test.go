package views_test

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/seocheck"
	"github.com/junandia/jugoblog/internal/views"
)

type base struct {
	Title, MetaDescription, FocusKeyword, Canonical, OGImage, OGType string
	NoIndex                                                          bool
	Flash, Error, Active, CSRF, Today                                string
	Year                                                             int
	User                                                             *models.User
	Categories                                                       []models.Category
	Pages                                                            []models.Post
	SiteTitle, SiteDescription, Version                              string
}

func TestRenderSemuaTemplateAdmin(t *testing.T) {
	v, err := views.New()
	if err != nil {
		t.Fatalf("views.New(): %v", err)
	}
	user := &models.User{ID: 1, DisplayName: "Admin Junandia", Slug: "admin", Role: "admin", Username: "admin"}
	b := base{Title: "Tes", SiteTitle: "Situs Tes", SiteDescription: "Deskripsi tes", Version: "0.1.0", CSRF: "token", User: user, Active: "dashboard",
		Today: "Kamis, 17 Desember 2026", Year: 2026,
		Categories: []models.Category{{ID: 1, Slug: "pemrograman", Name: "Pemrograman"}}}
	post := models.Post{ID: 7, Title: "Artikel Tes", Slug: "artikel-tes",
		Type: "post", Status: "published", AuthorID: 1, AuthorName: "Admin Junandia",
		AuthorSlug: "admin", CategoryID: 1, CategorySlug: "pemrograman",
		CategoryName: "Pemrograman", Excerpt: "Ringkasan",
		ContentHTML: "<p>Isi</p>", PublishedAt: time.Date(2026, 12, 17, 20, 0, 0, 0, time.UTC),
		Tags: []models.Tag{{ID: 2, Slug: "go", Name: "Go"}}}
	cases := map[string]any{
		"login": struct{ base }{b},
		"admin_dashboard": struct {
			base
			TotalPosts, PublishedCount, DraftCount, ScheduledCount int
			PendingCount, ApprovedCount                            int
			CategoryCount, TagCount, UserCount                     int
			RecentPosts                                            []models.Post
		}{b, 3, 2, 1, 0, 1, 1, 1, 1, 1, []models.Post{post}},
		"admin_posts": struct {
			base
			Posts []models.Post
			Lang  string
		}{b, []models.Post{post}, ""},
		"admin_post_form": struct {
			base
			Post               models.Post
			Users              []models.User
			Categories         []models.Category
			Tags               []models.Tag
			SelectedTags       map[int64]bool
			PublishedAtInput   string
			Media              []models.Media
			Revisions          []models.PostRevision
			SEO                seocheck.Result
			SiteHost           string
			TranslationOptions []models.Post
			TranslationOfID    int64
			EditorialComments  []models.EditorialComment
			Reviewers          []models.User
			CanManage          bool
			SeriesOptions      []models.Series
			AffiliateLinks     []models.AffiliateLink
			AffiliateEnabled   bool
		}{b, post, []models.User{*user}, b.Categories,
			[]models.Tag{{ID: 2, Slug: "go", Name: "Go"}},
			map[int64]bool{2: true}, "2026-12-17T20:00",
			[]models.Media{{ID: 3, FileName: "uji.png", FilePath: "/uploads/uji.png",
				WebPPath: "/uploads/uji.webp", ThumbPath: "/uploads/uji-thumb.webp",
				AltText: "Gambar uji"}},
			[]models.PostRevision{{ID: 5, PostID: 7, Title: "Judul Lama",
				Status: "published", AuthorName: "Admin Junandia",
				CreatedAt: time.Date(2026, 12, 17, 19, 0, 0, 0, time.UTC)}},
			seocheck.Analyze(seocheck.Input{Title: post.Title}), "junandia.my.id", nil, -1,
			[]models.EditorialComment{{ID: 1, PostID: 7, UserName: "Editor Tes",
				UserRole: "editor", Body: "Catatan internal tes",
				CreatedAt: time.Date(2026, 12, 17, 19, 0, 0, 0, time.UTC)}},
			[]models.User{*user}, true,
			[]models.Series{{ID: 9, Slug: "belajar-go", Language: "id", Title: "Belajar Go"}},
			[]models.AffiliateLink{{ID: 4, Slug: "uji", TargetURL: "https://toko.contoh/uji",
				Label: "Uji", IsActive: true}}, false},
		"admin_affiliate": struct {
			base
			Enabled   bool
			IsAdmin   bool
			Links     []models.AffiliateLink
			Editing   *models.AffiliateLink
			AckAt     string
			AckBy     string
			ConfirmTx string
		}{b, false, true,
			[]models.AffiliateLink{{ID: 4, Slug: "uji", TargetURL: "https://toko.contoh/uji",
				Label: "Uji", IsActive: true, CheckResult: "broken", CheckStatus: 404}},
			nil, "", "", "AKTIFKAN AFILIASI"},
		"admin_media": struct {
			base
			Media  []models.Media
			Report *models.MediaRegenReport
		}{b, []models.Media{{ID: 3, FileName: "uji.png", FilePath: "/uploads/uji.png",
			WebPPath: "/uploads/uji.webp", ThumbPath: "/uploads/uji-thumb.webp",
			FileSize: 2048, Width: 800, Height: 600, AltText: "Gambar uji",
			Variants: []models.MediaVariant{
				{Width: 320, Height: 240, Path: "/uploads/uji-320w.webp", Size: 900, Format: "webp-lossy"},
				{Width: 640, Height: 480, Path: "/uploads/uji-640w.webp", Size: 1500, Format: "webp-lossy"},
			},
			CreatedAt: time.Date(2026, 12, 17, 19, 0, 0, 0, time.UTC)}},
			&models.MediaRegenReport{Processed: 1, Skipped: 1,
				OriginalBytes: 204800, MainBytes: 51200, CardBytes: 30720, CardOriginal: 204800,
				Items: []models.MediaRegenItem{
					{MediaID: 3, FileName: "uji.png", OriginalSize: 204800, MainSize: 51200, CardSize: 30720, VariantCount: 2},
					{MediaID: 4, FileName: "impor.jpg", OriginalSize: 102400, Skipped: "media eksternal (impor), file tidak ada di server ini"},
				}}},
		"admin_revision": struct {
			base
			Post     models.Post
			Revision models.PostRevision
		}{b, post, models.PostRevision{ID: 5, PostID: 7, Title: "Judul Lama",
			Excerpt: "Ringkasan lama", ContentHTML: "<p>Isi lama</p>",
			Status: "published", AuthorName: "Admin Junandia",
			CreatedAt: time.Date(2026, 12, 17, 19, 0, 0, 0, time.UTC)}},
		"admin_post_delete": struct {
			base
			Post models.Post
		}{b, post},
		"admin_system": struct {
			base
			Version, Repo, UpdateStatus, LatestVersion string
			ReleaseName, ReleaseURL, ReleaseNotes      string
			CheckedAt, LastRefresh, LastReinstall      string
			HasGitHubToken                             bool
			UpgradeSupported                           bool
			UpgradeAsset, Platform, LastUpgrade        string
			Translate                                  struct {
				Provider, LibreURL, MyMemoryEmail           string
				ProviderFromEnv, LibreFromEnv, EmailFromEnv bool
				HasDeepLKey, DeepLFromEnv                   bool
				HasGoogleKey, GoogleFromEnv                 bool
			}
			Backup struct {
				Configured, HasKey                                     bool
				Bucket, Prefix                                         string
				Retention                                              int
				ScheduleHour                                           int
				LastBackup, LastKey, LastRestore, LastError, ListError string
				Objects                                                []struct {
					Key, LastModified string
					SizeKB            int64
				}
			}
		}{b, "0.1.0", "junandia/jugoblog", "ada-baru", "0.2.0", "Rilis", "https://example.test", "catatan", "", "", "", false, true, "jugoblog-linux-amd64", "linux/amd64", "",
			struct {
				Provider, LibreURL, MyMemoryEmail           string
				ProviderFromEnv, LibreFromEnv, EmailFromEnv bool
				HasDeepLKey, DeepLFromEnv                   bool
				HasGoogleKey, GoogleFromEnv                 bool
			}{Provider: "mymemory"},
			struct {
				Configured, HasKey                                     bool
				Bucket, Prefix                                         string
				Retention                                              int
				ScheduleHour                                           int
				LastBackup, LastKey, LastRestore, LastError, ListError string
				Objects                                                []struct {
					Key, LastModified string
					SizeKB            int64
				}
			}{Configured: true, HasKey: true, Bucket: "b", Prefix: "jugoblog/", Retention: 14, ScheduleHour: 2}},
		"admin_series": struct {
			base
			Series []models.Series
		}{b, []models.Series{{ID: 9, Slug: "belajar-go", Language: "id",
			Title: "Belajar Go", Description: "Jalur belajar Go", PostCount: 3}}},
		"admin_series_edit": struct {
			base
			Series  models.Series
			Members []models.Post
		}{b, models.Series{ID: 9, Slug: "belajar-go", Language: "id",
			Title: "Belajar Go", Description: "Jalur belajar Go"},
			[]models.Post{post}},
		"admin_taxonomy": struct {
			base
			Categories []models.Category
			Tags       []models.Tag
			Users      []models.User
		}{b, b.Categories, []models.Tag{{ID: 2, Slug: "go", Name: "Go"}},
			[]models.User{*user}},
		"admin_redirects": struct {
			base
			Redirects []models.Redirect
			Form      models.Redirect
			Editing   bool
		}{b, []models.Redirect{{ID: 1, OldPath: "/lama/", NewPath: "/baru/",
			StatusCode: 301, HitCount: 3}},
			models.Redirect{StatusCode: 301}, false},
		"admin_calendar": struct {
			base
			MonthLabel, MonthValue, PrevURL, NextURL string
			Days                                     []struct {
				DateLabel string
				Day       int
				IsToday   bool
				Posts     []models.Post
			}
			Total      int
			Categories []models.Category
			Authors    []models.User
			CategoryID int64
			AuthorID   int64
			CanManage  bool
		}{b, "Desember 2026", "2026-12", "/admin/calendar?month=2026-11",
			"/admin/calendar?month=2027-01",
			[]struct {
				DateLabel string
				Day       int
				IsToday   bool
				Posts     []models.Post
			}{{DateLabel: "Kamis, 17 Desember 2026", Day: 17, IsToday: true,
				Posts: []models.Post{post}}},
			1, b.Categories, []models.User{*user}, 0, 0, true},
	}
	for page, data := range cases {
		rec := httptest.NewRecorder()
		if err := v.Render(rec, page, data, 200); err != nil {
			t.Errorf("render %s: %v", page, err)
			continue
		}
		body := rec.Body.String()
		if !strings.Contains(body, "adminlte.min.css") {
			t.Errorf("render %s tidak memakai AdminLTE", page)
		}
		if page != "login" && !strings.Contains(body, "main-sidebar") {
			t.Errorf("render %s tidak ada sidebar AdminLTE", page)
		}
		if page == "admin_post_form" && !strings.Contains(body, `id="seo-panel"`) {
			t.Errorf("editor tidak memuat panel SEO checker")
		}
		if page == "admin_post_form" && (!strings.Contains(body, "Workflow Editorial") ||
			!strings.Contains(body, "Catatan internal tes") ||
			!strings.Contains(body, "Menunggu Review")) {
			t.Errorf("editor tidak memuat panel workflow editorial")
		}
		if page == "admin_calendar" && !strings.Contains(body, "Kalender Editorial") {
			t.Errorf("kalender editorial tidak ter-render")
		}
	}
}
