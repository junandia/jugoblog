package controllers

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/junandia/jugoblog/internal/models"
)

func isBotUA(ua string) bool {
	ua = strings.ToLower(ua)
	for _, b := range []string{"bot", "crawler", "spider", "curl", "wget", "python-requests", "headless"} {
		if strings.Contains(ua, b) {
			return true
		}
	}
	return false
}

// AnalyticsMiddleware mencatat pageview agregat tanpa cookie tracking:
// pengunjung di-hash dari IP+UA+garam harian, IP mentah tidak disimpan.
func (a *App) AnalyticsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && a.Store.DB != nil && !isBotUA(r.UserAgent()) {
			p := r.URL.Path
			if !strings.HasPrefix(p, "/admin") && !strings.HasPrefix(p, "/static/") &&
				!strings.HasPrefix(p, "/uploads/") && !strings.HasPrefix(p, "/api/") &&
				!strings.HasPrefix(p, "/install") && p != "/healthz" && p != "/robots.txt" &&
				p != "/ads.txt" && !strings.HasPrefix(p, "/sitemap") && !strings.Contains(p, "/feed") &&
				!strings.HasPrefix(p, "/og/") && !strings.HasPrefix(p, "/en/og/") {
				ip := clientIP(r)
				salt := time.Now().In(models.Jakarta).Format("2006-01-02")
				a.Store.RecordPageView(r.Context(), p, models.VisitorHash(ip, r.UserAgent(), salt))
			}
		}
		next.ServeHTTP(w, r)
	})
}

type adminAnalyticsData struct {
	Page
	Views, Uniques int64
	Top            []models.AnalyticsRow
	Daily          []models.AnalyticsRow
	Tests          []models.ABTest
	Posts          []models.Post
}

func (a *App) AdminAnalytics(w http.ResponseWriter, r *http.Request) {
	views, uniques, top, daily := a.Store.AnalyticsSummary(r.Context(), 30)
	tests, _ := a.Store.ListABTests(r.Context())
	posts, _ := a.Store.ListPostsAdmin(r.Context())
	p := a.page(w, r, "Analytics — JuGoBlog")
	p.Active = "analytics"
	a.render(w, "admin_analytics", adminAnalyticsData{Page: p, Views: views, Uniques: uniques, Top: top, Daily: daily, Tests: tests, Posts: posts}, http.StatusOK)
}

func (a *App) AdminCreateABTest(w http.ResponseWriter, r *http.Request) {
	postID, _ := strconv.ParseInt(r.FormValue("post_id"), 10, 64)
	post, err := a.Store.GetPostAdmin(r.Context(), postID)
	if err != nil {
		http.Error(w, "artikel tidak ditemukan", http.StatusUnprocessableEntity)
		return
	}
	titleA := strings.TrimSpace(r.FormValue("title_a"))
	if titleA == "" {
		titleA = post.Title
	}
	titleB := strings.TrimSpace(r.FormValue("title_b"))
	if titleB == "" {
		http.Error(w, "judul varian B wajib", http.StatusUnprocessableEntity)
		return
	}
	id, err := a.Store.CreateABTest(r.Context(), models.ABTest{
		PostID: postID, Name: strings.TrimSpace(r.FormValue("name")),
		TitleA: titleA, TitleB: titleB,
		ImageA: strings.TrimSpace(r.FormValue("image_a")), ImageB: strings.TrimSpace(r.FormValue("image_b")),
	})
	if err != nil {
		a.serverError(w, "buat A/B test", err)
		return
	}
	a.auditCurrent(r, "ab.create", "ab_test", id, post.Title, "")
	http.Redirect(w, r, "/admin/analytics?flash=A/B+test+berjalan", http.StatusSeeOther)
}

func (a *App) AdminFinishABTest(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	winner := r.FormValue("winner")
	if err := a.Store.FinishABTest(r.Context(), id, winner); err != nil {
		a.serverError(w, "selesaikan A/B test", err)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "ab.finish", "ab_test", id, "", "winner: "+winner)
	http.Redirect(w, r, "/admin/analytics?flash=A/B+test+selesai", http.StatusSeeOther)
}

// ABClick mencatat klik varian lalu mengarah ke artikel.
func (a *App) ABClick(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	variant := r.URL.Query().Get("v")
	if variant != "a" && variant != "b" {
		variant = "a"
	}
	salt := time.Now().In(models.Jakarta).Format("2006-01-02")
	a.Store.RecordABEvent(r.Context(), id, variant, "click", models.VisitorHash(clientIP(r), r.UserAgent(), salt))
	target := r.URL.Query().Get("to")
	if !strings.HasPrefix(target, "/") || strings.HasPrefix(target, "//") {
		target = "/"
	}
	http.Redirect(w, r, target, http.StatusFound)
}
