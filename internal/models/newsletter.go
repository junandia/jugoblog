package models

import (
	"context"
	"time"
)

type Subscriber struct {
	ID        int64
	Email     string
	Name      string
	Status    string
	CreatedAt time.Time
}
type Campaign struct {
	ID          int64
	Subject     string
	Body        string
	Status      string
	ScheduledAt time.Time
	SentAt      time.Time
	Recipients  int
	LastError   string
	CreatedAt   time.Time
}
type SocialShare struct {
	ID          int64
	Platform    string
	Text        string
	URL         string
	Status      string
	ScheduledAt time.Time
	SentAt      time.Time
	LastError   string
	CreatedAt   time.Time
}

func (s *Store) UpsertSubscriber(ctx context.Context, email, name, confirmHash, unsubHash string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO newsletter_subscribers(email,name,status,confirm_token_hash,unsubscribe_token_hash)
		VALUES(?,?,'pending',?,?) ON DUPLICATE KEY UPDATE name=VALUES(name),
		status=IF(status='confirmed','confirmed','pending'),
		confirm_token_hash=VALUES(confirm_token_hash),unsubscribe_token_hash=VALUES(unsubscribe_token_hash)`,
		email, name, confirmHash, unsubHash)
	return err
}
func (s *Store) ConfirmSubscriber(ctx context.Context, tokenHash string) (string, error) {
	var email string
	err := s.DB.QueryRowContext(ctx, `SELECT email FROM newsletter_subscribers WHERE confirm_token_hash=? AND status='pending'`, tokenHash).Scan(&email)
	if err != nil {
		return "", err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE newsletter_subscribers SET status='confirmed',confirmed_at=NOW(),confirm_token_hash='' WHERE email=?`, email)
	return email, err
}
func (s *Store) Unsubscribe(ctx context.Context, tokenHash string) (string, error) {
	var email string
	err := s.DB.QueryRowContext(ctx, `SELECT email FROM newsletter_subscribers WHERE unsubscribe_token_hash=?`, tokenHash).Scan(&email)
	if err != nil {
		return "", err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE newsletter_subscribers SET status='unsubscribed' WHERE email=?`, email)
	return email, err
}

// RotateUnsubscribeToken mengganti hash token unsubscribe pelanggan
// (token mentah baru dikirim di email campaign berikutnya; tautan
// lama berhenti berlaku). Hanya hash yang disimpan.
func (s *Store) RotateUnsubscribeToken(ctx context.Context, email, tokenHash string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE newsletter_subscribers SET unsubscribe_token_hash=? WHERE email=?`, tokenHash, email)
	return err
}
func (s *Store) ListSubscribers(ctx context.Context) ([]Subscriber, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,email,name,status,created_at FROM newsletter_subscribers ORDER BY created_at DESC LIMIT 500`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Subscriber
	for rows.Next() {
		var x Subscriber
		if err := rows.Scan(&x.ID, &x.Email, &x.Name, &x.Status, &x.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
func (s *Store) ConfirmedSubscribers(ctx context.Context) ([]Subscriber, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,email,name,status,created_at FROM newsletter_subscribers WHERE status='confirmed' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Subscriber
	for rows.Next() {
		var x Subscriber
		if err := rows.Scan(&x.ID, &x.Email, &x.Name, &x.Status, &x.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
func (s *Store) CreateCampaign(ctx context.Context, c Campaign) (int64, error) {
	var sched any
	status := "draft"
	if !c.ScheduledAt.IsZero() {
		sched = c.ScheduledAt
		status = "scheduled"
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO newsletter_campaigns(subject,body,status,scheduled_at) VALUES(?,?,?,?)`, c.Subject, c.Body, status, sched)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}
func scanCampaigns(rows interface {
	Next() bool
	Scan(...any) error
	Err() error
}) ([]Campaign, error) {
	var out []Campaign
	for rows.Next() {
		var c Campaign
		var sched, sent *time.Time
		if err := rows.Scan(&c.ID, &c.Subject, &c.Body, &c.Status, &sched, &sent, &c.Recipients, &c.LastError, &c.CreatedAt); err != nil {
			return nil, err
		}
		if sched != nil {
			c.ScheduledAt = *sched
		}
		if sent != nil {
			c.SentAt = *sent
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

const campaignCols = `id,subject,body,status,scheduled_at,sent_at,recipients,last_error,created_at`

func (s *Store) ListCampaigns(ctx context.Context) ([]Campaign, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+campaignCols+` FROM newsletter_campaigns ORDER BY created_at DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanCampaigns(rows)
}
func (s *Store) DueCampaigns(ctx context.Context, now time.Time) ([]Campaign, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+campaignCols+` FROM newsletter_campaigns WHERE status='scheduled' AND scheduled_at<=? ORDER BY scheduled_at LIMIT 10`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanCampaigns(rows)
}
func (s *Store) MarkCampaign(ctx context.Context, id int64, status string, recipients int, lastErr string) {
	if status == "sent" {
		_, _ = s.DB.ExecContext(ctx, `UPDATE newsletter_campaigns SET status='sent',sent_at=NOW(),recipients=?,last_error='' WHERE id=?`, recipients, id)
		return
	}
	_, _ = s.DB.ExecContext(ctx, `UPDATE newsletter_campaigns SET status=?,recipients=?,last_error=? WHERE id=?`, status, recipients, lastErr, id)
}
func (s *Store) CreateSocialShare(ctx context.Context, x SocialShare) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO social_shares(platform,text,url,scheduled_at) VALUES(?,?,?,?)`, x.Platform, x.Text, x.URL, x.ScheduledAt)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}
func scanShares(rows interface {
	Next() bool
	Scan(...any) error
	Err() error
}) ([]SocialShare, error) {
	var out []SocialShare
	for rows.Next() {
		var x SocialShare
		var sent *time.Time
		if err := rows.Scan(&x.ID, &x.Platform, &x.Text, &x.URL, &x.Status, &x.ScheduledAt, &sent, &x.LastError, &x.CreatedAt); err != nil {
			return nil, err
		}
		if sent != nil {
			x.SentAt = *sent
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

const shareCols = `id,platform,text,url,status,scheduled_at,sent_at,last_error,created_at`

func (s *Store) ListSocialShares(ctx context.Context) ([]SocialShare, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+shareCols+` FROM social_shares ORDER BY scheduled_at DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanShares(rows)
}
func (s *Store) DueSocialShares(ctx context.Context, now time.Time) ([]SocialShare, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+shareCols+` FROM social_shares WHERE status='scheduled' AND scheduled_at<=? ORDER BY scheduled_at LIMIT 20`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanShares(rows)
}
func (s *Store) MarkSocialShare(ctx context.Context, id int64, status, lastErr string) {
	if status == "sent" {
		_, _ = s.DB.ExecContext(ctx, `UPDATE social_shares SET status='sent',sent_at=NOW(),last_error='' WHERE id=?`, id)
		return
	}
	_, _ = s.DB.ExecContext(ctx, `UPDATE social_shares SET status=?,last_error=? WHERE id=?`, status, lastErr, id)
}
