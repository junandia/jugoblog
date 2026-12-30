package controllers

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"log"
	"net/http"
	"net/mail"
	"net/smtp"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/junandia/jugoblog/internal/models"
)

func (a *App) settingOrEnv(ctx context.Context, key, env string) string {
	if v := os.Getenv(env); v != "" {
		return v
	}
	v, _ := a.Store.GetSetting(ctx, key)
	return v
}

// sendMailSMTP mengirim email teks lewat SMTP yang diatur admin/env.
// Tanpa SMTP terkonfigurasi mengembalikan error jujur (tidak pura-pura terkirim).
func (a *App) sendMailSMTP(ctx context.Context, to, subject, body string) error {
	return a.sendMailSMTPReplyTo(ctx, to, "", subject, body)
}

// sendMailSMTPReplyTo sama seperti sendMailSMTP plus header Reply-To
// (notifikasi form kontak: admin membalas langsung ke pengirim).
// Semua nilai header dibersihkan dari CR/LF agar kiriman publik
// tidak bisa menyuntikkan header email tambahan.
func (a *App) sendMailSMTPReplyTo(ctx context.Context, to, replyTo, subject, body string) error {
	cleanHeader := func(s string) string {
		return strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(s))
	}
	to, replyTo, subject = cleanHeader(to), cleanHeader(replyTo), cleanHeader(subject)
	host := a.settingOrEnv(ctx, "smtp_host", "SMTP_HOST")
	port := a.settingOrEnv(ctx, "smtp_port", "SMTP_PORT")
	user := a.settingOrEnv(ctx, "smtp_user", "SMTP_USER")
	pass := a.settingOrEnv(ctx, "smtp_password", "SMTP_PASSWORD")
	from := a.settingOrEnv(ctx, "smtp_from", "SMTP_FROM")
	if host == "" || from == "" {
		return fmt.Errorf("SMTP belum diatur (Pengaturan Newsletter / env SMTP_HOST, SMTP_FROM)")
	}
	if port == "" {
		port = "587"
	}
	msg := "From: " + from + "\r\nTo: " + to + "\r\nSubject: " + subject + "\r\n"
	if replyTo != "" {
		if _, err := mail.ParseAddress(replyTo); err == nil {
			msg += "Reply-To: " + replyTo + "\r\n"
		}
	}
	msg += "MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + body
	var auth smtp.Auth
	if user != "" {
		auth = smtp.PlainAuth("", user, pass, host)
	}
	return smtp.SendMail(host+":"+port, auth, from, []string{to}, []byte(msg))
}

func (a *App) postWebhook(ctx context.Context, rawURL, secret string, payload any) error {
	if rawURL == "" {
		return fmt.Errorf("webhook belum diatur")
	}
	raw, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if secret != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(raw)
		req.Header.Set("X-JuGoBlog-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("webhook membalas HTTP %d", resp.StatusCode)
	}
	return nil
}

func (a *App) SubscribeNewsletter(w http.ResponseWriter, r *http.Request) {
	email := strings.TrimSpace(r.FormValue("email"))
	if a.limiter.blocked(r, "newsletter:"+email) {
		http.Error(w, "terlalu banyak percobaan, coba lagi nanti", http.StatusTooManyRequests)
		return
	}
	a.limiter.recordFail(r, "newsletter:"+email)
	name := strings.TrimSpace(r.FormValue("name"))
	if _, err := mail.ParseAddress(email); err != nil {
		http.Redirect(w, r, "/?error="+url.QueryEscape("Email newsletter tidak valid"), http.StatusSeeOther)
		return
	}
	confirm := randomHex(32)
	unsub := randomHex(32)
	if err := a.Store.UpsertSubscriber(r.Context(), email, name, TokenHash(confirm), TokenHash(unsub)); err != nil {
		a.serverError(w, "newsletter subscribe", err)
		return
	}
	link := a.absURL("/newsletter/konfirmasi?token=" + confirm)
	unsubLink := a.absURL("/newsletter/unsubscribe?token=" + unsub)
	body := "Halo " + name + ",\n\nKlik tautan berikut untuk mengonfirmasi langganan newsletter " + a.Cfg.SiteTitle + ":\n" + link + "\n\nAbaikan email ini bila kamu tidak mendaftar, atau berhenti berlangganan sekali klik:\n" + unsubLink + "\n"
	if err := a.sendMailSMTP(r.Context(), email, "Konfirmasi langganan "+a.Cfg.SiteTitle, body); err != nil {
		// Double opt-in tetap tercatat pending; jujur ke pengunjung bahwa
		// email konfirmasi belum bisa dikirim (SMTP belum diatur).
		log.Printf("newsletter konfirmasi ke %s gagal: %v", email, err)
		http.Redirect(w, r, "/?error="+url.QueryEscape("Pendaftaran tercatat, tetapi email konfirmasi belum bisa dikirim. Hubungi admin."), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/?flash="+url.QueryEscape("Cek email untuk konfirmasi langganan"), http.StatusSeeOther)
}

func (a *App) ConfirmNewsletter(w http.ResponseWriter, r *http.Request) {
	email, err := a.Store.ConfirmSubscriber(r.Context(), TokenHash(r.URL.Query().Get("token")))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, "<p>Tautan konfirmasi tidak valid atau sudah dipakai.</p><p><a href=\"/\">Kembali</a></p>")
		return
	}
	fmt.Fprintf(w, "<p>Langganan %s terkonfirmasi. Terima kasih!</p><p><a href=\"/\">Kembali</a></p>", html.EscapeString(email))
}
func (a *App) UnsubscribeNewsletter(w http.ResponseWriter, r *http.Request) {
	email, err := a.Store.Unsubscribe(r.Context(), TokenHash(r.URL.Query().Get("token")))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, "<p>Tautan berhenti berlangganan tidak valid.</p><p><a href=\"/\">Kembali</a></p>")
		return
	}
	fmt.Fprintf(w, "<p>%s sudah berhenti berlangganan.</p><p><a href=\"/\">Kembali</a></p>", html.EscapeString(email))
}

type adminNewsletterData struct {
	Page
	Subscribers []models.Subscriber
	Campaigns   []models.Campaign
	Shares      []models.SocialShare
	SMTPHost    string
	SMTPFrom    string
	HasSMTP     bool
	HasSocialWH bool
}

func (a *App) AdminNewsletter(w http.ResponseWriter, r *http.Request) {
	subs, _ := a.Store.ListSubscribers(r.Context())
	camps, _ := a.Store.ListCampaigns(r.Context())
	shares, _ := a.Store.ListSocialShares(r.Context())
	p := a.page(w, r, "Newsletter — JuGoBlog")
	p.Active = "newsletter"
	host := a.settingOrEnv(r.Context(), "smtp_host", "SMTP_HOST")
	a.render(w, "admin_newsletter", adminNewsletterData{
		Page: p, Subscribers: subs, Campaigns: camps, Shares: shares,
		SMTPHost: host, SMTPFrom: a.settingOrEnv(r.Context(), "smtp_from", "SMTP_FROM"),
		HasSMTP: host != "", HasSocialWH: a.settingOrEnv(r.Context(), "social_webhook_url", "SOCIAL_WEBHOOK_URL") != "",
	}, http.StatusOK)
}

func (a *App) AdminNewsletterSettings(w http.ResponseWriter, r *http.Request) {
	vals := map[string]string{
		"smtp_host":          strings.TrimSpace(r.FormValue("smtp_host")),
		"smtp_port":          strings.TrimSpace(r.FormValue("smtp_port")),
		"smtp_user":          strings.TrimSpace(r.FormValue("smtp_user")),
		"smtp_from":          strings.TrimSpace(r.FormValue("smtp_from")),
		"social_webhook_url": strings.TrimSpace(r.FormValue("social_webhook_url")),
	}
	if v := r.FormValue("smtp_password"); v != "" {
		vals["smtp_password"] = v
	}
	if v := r.FormValue("social_webhook_secret"); v != "" {
		vals["social_webhook_secret"] = v
	}
	if err := a.Store.SetSettings(r.Context(), vals); err != nil {
		a.serverError(w, "pengaturan newsletter", err)
		return
	}
	a.auditCurrent(r, "newsletter.settings", "settings", 0, "newsletter", "")
	http.Redirect(w, r, "/admin/newsletter?flash=Pengaturan+tersimpan", http.StatusSeeOther)
}

func parseLocalTime(v string) time.Time {
	t, _ := time.ParseInLocation("2006-01-02T15:04", v, models.Jakarta)
	return t
}

func (a *App) AdminCreateCampaign(w http.ResponseWriter, r *http.Request) {
	subject := strings.TrimSpace(r.FormValue("subject"))
	body := strings.TrimSpace(r.FormValue("body"))
	if r.FormValue("digest") == "1" {
		posts, _ := a.Store.PublishedPostsCtx(r.Context(), 10)
		var b strings.Builder
		b.WriteString("Artikel terbaru " + a.Cfg.SiteTitle + ":\n\n")
		for _, p := range posts {
			b.WriteString("- " + p.Title + "\n  " + a.absURL(p.URLPath()) + "\n")
		}
		body = b.String()
		if subject == "" {
			subject = "Artikel terbaru " + a.Cfg.SiteTitle
		}
	}
	if subject == "" || body == "" {
		http.Error(w, "subjek dan isi wajib", http.StatusUnprocessableEntity)
		return
	}
	id, err := a.Store.CreateCampaign(r.Context(), models.Campaign{
		Subject: subject, Body: body, ScheduledAt: parseLocalTime(r.FormValue("scheduled_at")),
	})
	if err != nil {
		a.serverError(w, "buat campaign", err)
		return
	}
	a.auditCurrent(r, "newsletter.campaign_create", "campaign", id, subject, "")
	http.Redirect(w, r, "/admin/newsletter?flash=Campaign+tersimpan", http.StatusSeeOther)
}

func (a *App) AdminCreateShare(w http.ResponseWriter, r *http.Request) {
	when := parseLocalTime(r.FormValue("scheduled_at"))
	if when.IsZero() {
		when = time.Now().In(models.Jakarta)
	}
	id, err := a.Store.CreateSocialShare(r.Context(), models.SocialShare{
		Platform: strings.TrimSpace(r.FormValue("platform")),
		Text:     strings.TrimSpace(r.FormValue("text")),
		URL:      strings.TrimSpace(r.FormValue("url")), ScheduledAt: when,
	})
	if err != nil {
		a.serverError(w, "buat share terjadwal", err)
		return
	}
	a.auditCurrent(r, "social.share_create", "social_share", id, r.FormValue("platform"), "")
	http.Redirect(w, r, "/admin/newsletter?flash=Share+terjadwal+tersimpan", http.StatusSeeOther)
}

func (a *App) AdminProcessJobs(w http.ResponseWriter, r *http.Request) {
	summary := a.ProcessDueJobs(r.Context())
	http.Redirect(w, r, "/admin/newsletter?flash="+url.QueryEscape(summary), http.StatusSeeOther)
}

// ProcessDueJobs mengirim campaign + share yang jatuh tempo. Dipanggil
// ticker background dan tombol admin. Tanpa SMTP/webhook, status failed
// dengan alasan jujur, tidak diklaim terkirim.
func (a *App) ProcessDueJobs(ctx context.Context) string {
	if a.Store.DB == nil {
		return "database belum tersambung"
	}
	now := time.Now().In(models.Jakarta)
	sentC, sentS := 0, 0
	if camps, err := a.Store.DueCampaigns(ctx, now); err == nil {
		for _, c := range camps {
			subs, _ := a.Store.ConfirmedSubscribers(ctx)
			ok := 0
			var lastErr error
			for _, s := range subs {
				// Token unsubscribe mentah tidak pernah disimpan
				// (hanya hash), jadi tiap campaign merotasi token
				// dan mengirim tautan sekali klik yang baru.
				unsub := randomHex(32)
				if err := a.Store.RotateUnsubscribeToken(ctx, s.Email, TokenHash(unsub)); err != nil {
					lastErr = err
					break
				}
				body := c.Body + "\n\n—\nBerhenti berlangganan sekali klik:\n" + a.absURL("/newsletter/unsubscribe?token="+unsub) + "\n"
				if err := a.sendMailSMTP(ctx, s.Email, c.Subject, body); err != nil {
					lastErr = err
					break
				}
				ok++
			}
			if lastErr != nil {
				a.Store.MarkCampaign(ctx, c.ID, "failed", ok, lastErr.Error())
			} else {
				a.Store.MarkCampaign(ctx, c.ID, "sent", ok, "")
				sentC++
			}
		}
	}
	if shares, err := a.Store.DueSocialShares(ctx, now); err == nil {
		wh := a.settingOrEnv(ctx, "social_webhook_url", "SOCIAL_WEBHOOK_URL")
		secret := a.settingOrEnv(ctx, "social_webhook_secret", "SOCIAL_WEBHOOK_SECRET")
		for _, s := range shares {
			err := a.postWebhook(ctx, wh, secret, map[string]any{
				"event": "social.share", "platform": s.Platform, "text": s.Text, "url": s.URL,
				"scheduled_at": s.ScheduledAt.Format(time.RFC3339),
			})
			if err != nil {
				a.Store.MarkSocialShare(ctx, s.ID, "failed", err.Error())
			} else {
				a.Store.MarkSocialShare(ctx, s.ID, "sent", "")
				sentS++
			}
		}
	}
	return "Campaign terkirim: " + strconv.Itoa(sentC) + ", share terkirim: " + strconv.Itoa(sentS)
}

// StartFeatureJobs ticker pemroses campaign/share/webhook terjadwal.
func (a *App) StartFeatureJobs(ctx context.Context) {
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if a.Installed() {
					a.ProcessDueJobs(ctx)
					a.purgeOldFormSubmissions(ctx)
					a.ProcessDueWebhooks(ctx)
					a.maybeScheduledBackup(ctx)
					a.maybeScheduledLinkScan(ctx)
					a.processIndexNow(ctx)
					a.purgeSearchInsights(ctx)
				}
			}
		}
	}()
}
