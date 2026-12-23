package controllers

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/junandia/jugoblog/internal/models"
	"golang.org/x/crypto/bcrypt"
)

const memberCookie = "jugoblog_member"

func (a *App) currentMember(r *http.Request) (models.Member, bool) {
	c, err := r.Cookie(memberCookie)
	if err != nil {
		return models.Member{}, false
	}
	return a.Store.MemberBySession(r.Context(), TokenHash(c.Value))
}
func (a *App) setMemberSession(w http.ResponseWriter, r *http.Request, memberID int64) error {
	token := randomHex(32)
	expires := time.Now().Add(30 * 24 * time.Hour)
	if err := a.Store.CreateMemberSession(r.Context(), TokenHash(token), memberID, expires); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: memberCookie, Value: token, Path: "/", Expires: expires,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r)})
	return nil
}

type membershipData struct {
	Page
	Plans   []models.Plan
	Member  *models.Member
	OrderID int64
	Amount  int64
	PayURL  string
}

func (a *App) MembershipPage(w http.ResponseWriter, r *http.Request) {
	plans, _ := a.Store.ListPlans(r.Context(), true)
	p := a.page(w, r, "Membership — "+a.Cfg.SiteTitle)
	data := membershipData{Page: p, Plans: plans}
	if m, ok := a.currentMember(r); ok {
		data.Member = &m
	}
	a.render(w, "membership", data, http.StatusOK)
}

func (a *App) MemberRegister(w http.ResponseWriter, r *http.Request) {
	email := strings.TrimSpace(r.FormValue("email"))
	if a.limiter.blocked(r, "member-register:"+email) {
		http.Error(w, "terlalu banyak percobaan, coba lagi nanti", http.StatusTooManyRequests)
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	pass := r.FormValue("password")
	if _, err := mail.ParseAddress(email); err != nil || len(pass) < 8 {
		http.Redirect(w, r, "/membership?error="+url.QueryEscape("Email valid dan password minimal 8 karakter wajib"), http.StatusSeeOther)
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.DefaultCost)
	if err != nil {
		a.serverError(w, "daftar member", err)
		return
	}
	id, err := a.Store.CreateMember(r.Context(), email, name, string(hash))
	if err != nil {
		a.limiter.recordFail(r, "member-register:"+email)
		// Pesan generik: tidak membocorkan email sudah terdaftar.
		http.Redirect(w, r, "/membership?error="+url.QueryEscape("Pendaftaran gagal, periksa data atau coba masuk"), http.StatusSeeOther)
		return
	}
	if err := a.setMemberSession(w, r, id); err != nil {
		a.serverError(w, "sesi member", err)
		return
	}
	http.Redirect(w, r, "/membership?flash="+url.QueryEscape("Akun member dibuat, pilih paket untuk berlangganan"), http.StatusSeeOther)
}

// dummyBcryptHash menyamakan waktu respons login member untuk email
// tidak terdaftar (anti enumerasi lewat timing).
var dummyBcryptHash, _ = bcrypt.GenerateFromPassword([]byte("jugoblog-dummy"), bcrypt.DefaultCost)

func (a *App) MemberLogin(w http.ResponseWriter, r *http.Request) {
	email := strings.TrimSpace(r.FormValue("email"))
	if a.limiter.blocked(r, "member:"+email) {
		http.Error(w, "terlalu banyak percobaan login, coba lagi nanti", http.StatusTooManyRequests)
		return
	}
	m, err := a.Store.MemberByEmail(r.Context(), email)
	hash := m.PasswordHash
	if err != nil || hash == "" {
		hash = string(dummyBcryptHash)
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(r.FormValue("password"))) != nil || err != nil {
		a.limiter.recordFail(r, "member:"+email)
		http.Redirect(w, r, "/membership?error="+url.QueryEscape("Email atau password salah"), http.StatusSeeOther)
		return
	}
	a.limiter.reset(r, "member:"+email)
	if err := a.setMemberSession(w, r, m.ID); err != nil {
		a.serverError(w, "sesi member", err)
		return
	}
	http.Redirect(w, r, "/membership?flash="+url.QueryEscape("Berhasil masuk"), http.StatusSeeOther)
}
func (a *App) MemberLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(memberCookie); err == nil {
		a.Store.DeleteMemberSession(r.Context(), TokenHash(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: memberCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	http.Redirect(w, r, "/membership", http.StatusSeeOther)
}

func (a *App) MemberCheckout(w http.ResponseWriter, r *http.Request) {
	m, ok := a.currentMember(r)
	if !ok {
		http.Redirect(w, r, "/membership?error="+url.QueryEscape("Masuk dulu sebelum berlangganan"), http.StatusSeeOther)
		return
	}
	plan, err := a.Store.PlanBySlug(r.Context(), r.FormValue("plan"))
	if err != nil {
		http.Error(w, "paket tidak dikenal", http.StatusUnprocessableEntity)
		return
	}
	amount := plan.Price
	couponCode := strings.ToUpper(strings.TrimSpace(r.FormValue("coupon")))
	if couponCode != "" {
		if c, ok := a.Store.ValidCoupon(r.Context(), couponCode); ok {
			amount = models.DiscountedPrice(amount, c.Percent)
		} else {
			http.Redirect(w, r, "/membership?error="+url.QueryEscape("Kupon tidak valid/kedaluwarsa/habis"), http.StatusSeeOther)
			return
		}
	}
	orderID, err := a.Store.CreateOrder(r.Context(), models.MemberOrder{
		MemberID: m.ID, PlanSlug: plan.Slug, CouponCode: couponCode, Amount: amount,
	})
	if err != nil {
		a.serverError(w, "checkout membership", err)
		return
	}
	if amount == 0 {
		if err := a.Store.MarkOrderPaid(r.Context(), orderID); err != nil {
			a.serverError(w, "aktifkan membership gratis", err)
			return
		}
		http.Redirect(w, r, "/membership?flash="+url.QueryEscape("Membership aktif"), http.StatusSeeOther)
		return
	}
	// Tautan pembayaran dari pengaturan admin/env, placeholder {order} {amount}.
	tpl := a.settingOrEnv(r.Context(), "payment_url_template", "PAYMENT_URL_TEMPLATE")
	payURL := strings.ReplaceAll(strings.ReplaceAll(tpl, "{order}", strconv.FormatInt(orderID, 10)), "{amount}", strconv.FormatInt(amount, 10))
	plans, _ := a.Store.ListPlans(r.Context(), true)
	p := a.page(w, r, "Checkout Membership — "+a.Cfg.SiteTitle)
	a.render(w, "membership", membershipData{Page: p, Plans: plans, Member: &m, OrderID: orderID, Amount: amount, PayURL: payURL}, http.StatusOK)
}

// PaymentWebhook menerima callback gateway: JSON {order_id,status:"paid"}
// dengan header X-JuGoBlog-Signature HMAC-SHA256 secret pembayaran.
func (a *App) PaymentWebhook(w http.ResponseWriter, r *http.Request) {
	secret := a.settingOrEnv(r.Context(), "payment_webhook_secret", "PAYMENT_WEBHOOK_SECRET")
	if secret == "" {
		http.Error(w, "webhook pembayaran belum diatur", http.StatusServiceUnavailable)
		return
	}
	raw, _ := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(raw)
	want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(want), []byte(r.Header.Get("X-JuGoBlog-Signature"))) {
		http.Error(w, "tanda tangan tidak valid", http.StatusUnauthorized)
		return
	}
	var payload struct {
		OrderID int64  `json:"order_id"`
		Status  string `json:"status"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || payload.OrderID == 0 {
		http.Error(w, "payload tidak valid", http.StatusBadRequest)
		return
	}
	if payload.Status == "paid" {
		if err := a.Store.MarkOrderPaid(r.Context(), payload.OrderID); err != nil {
			a.serverError(w, "webhook pembayaran", err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type adminMembershipData struct {
	Page
	Plans   []models.Plan
	Coupons []models.Coupon
	Members []models.Member
	Orders  []models.MemberOrder
	Posts   []models.Post
	HasPay  bool
}

func (a *App) AdminMembership(w http.ResponseWriter, r *http.Request) {
	plans, _ := a.Store.ListPlans(r.Context(), false)
	coupons, _ := a.Store.ListCoupons(r.Context())
	members, _ := a.Store.ListMembers(r.Context())
	orders, _ := a.Store.ListOrders(r.Context())
	posts, _ := a.Store.ListPostsAdmin(r.Context())
	p := a.page(w, r, "Membership — JuGoBlog")
	p.Active = "membership"
	a.render(w, "admin_membership", adminMembershipData{
		Page: p, Plans: plans, Coupons: coupons, Members: members, Orders: orders, Posts: posts,
		HasPay: a.settingOrEnv(r.Context(), "payment_url_template", "PAYMENT_URL_TEMPLATE") != "" || os.Getenv("PAYMENT_WEBHOOK_SECRET") != "",
	}, http.StatusOK)
}
func (a *App) AdminSavePlan(w http.ResponseWriter, r *http.Request) {
	price, _ := strconv.ParseInt(r.FormValue("price"), 10, 64)
	days, _ := strconv.Atoi(r.FormValue("days"))
	err := a.Store.SavePlan(r.Context(), models.Plan{
		Slug: models.Slugify(r.FormValue("slug")), Name: strings.TrimSpace(r.FormValue("name")),
		Price: price, Days: days, Description: strings.TrimSpace(r.FormValue("description")),
		Active: r.FormValue("active") == "1",
	})
	if err != nil {
		a.serverError(w, "simpan paket", err)
		return
	}
	http.Redirect(w, r, "/admin/membership?flash=Paket+tersimpan", http.StatusSeeOther)
}
func (a *App) AdminSaveCoupon(w http.ResponseWriter, r *http.Request) {
	percent, _ := strconv.Atoi(r.FormValue("percent"))
	maxUses, _ := strconv.Atoi(r.FormValue("max_uses"))
	err := a.Store.SaveCoupon(r.Context(), models.Coupon{
		Code: strings.ToUpper(strings.TrimSpace(r.FormValue("code"))), Percent: percent,
		MaxUses: maxUses, ExpiresAt: parseLocalTime(r.FormValue("expires_at")), Active: r.FormValue("active") == "1",
	})
	if err != nil {
		a.serverError(w, "simpan kupon", err)
		return
	}
	http.Redirect(w, r, "/admin/membership?flash=Kupon+tersimpan", http.StatusSeeOther)
}
func (a *App) AdminSetPaywall(w http.ResponseWriter, r *http.Request) {
	postID, _ := strconv.ParseInt(r.FormValue("post_id"), 10, 64)
	free, _ := strconv.Atoi(r.FormValue("free_paragraphs"))
	if err := a.Store.SetPaywall(r.Context(), postID, free, r.FormValue("enabled") == "1"); err != nil {
		a.serverError(w, "atur paywall", err)
		return
	}
	a.InvalidatePageCache()
	http.Redirect(w, r, "/admin/membership?flash=Paywall+tersimpan", http.StatusSeeOther)
}
func (a *App) AdminMarkOrderPaid(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := a.Store.MarkOrderPaid(r.Context(), id); err != nil {
		a.serverError(w, "tandai lunas", err)
		return
	}
	a.auditCurrent(r, "membership.order_paid", "order", id, "", "manual admin")
	http.Redirect(w, r, "/admin/membership?flash=Order+ditandai+lunas", http.StatusSeeOther)
}
func (a *App) AdminPaymentSettings(w http.ResponseWriter, r *http.Request) {
	vals := map[string]string{"payment_url_template": strings.TrimSpace(r.FormValue("payment_url_template"))}
	if v := r.FormValue("payment_webhook_secret"); v != "" {
		vals["payment_webhook_secret"] = v
	}
	if err := a.Store.SetSettings(r.Context(), vals); err != nil {
		a.serverError(w, "pengaturan pembayaran", err)
		return
	}
	http.Redirect(w, r, "/admin/membership?flash=Pengaturan+pembayaran+tersimpan", http.StatusSeeOther)
}

// applyPaywall memotong isi artikel premium untuk non-member.
func (a *App) applyPaywall(r *http.Request, post *models.Post) bool {
	free, ok := a.Store.PaywallFor(r.Context(), post.ID)
	if !ok {
		return false
	}
	if _, isAdmin := a.currentUser(r); isAdmin {
		return false
	}
	if m, ok := a.currentMember(r); ok && m.Active(time.Now()) {
		return false
	}
	if post.ContentHTML != "" {
		parts := strings.SplitAfter(post.ContentHTML, "</p>")
		if len(parts) > free {
			post.ContentHTML = strings.Join(parts[:free], "") +
				fmt.Sprintf(`<div class="paywall"><p><strong>Konten premium.</strong> Berlangganan untuk membaca selengkapnya.</p><p><a class="btn-primary" href="/membership">Lihat paket membership</a></p></div>`)
		}
	} else if len(post.Content) > free {
		post.Content = post.Content[:free]
	}
	return true
}
