package models

import (
	"context"
	"strings"
	"time"
)

type APIToken struct {
	ID         int64
	Name       string
	Scopes     string
	LastUsedAt time.Time
	CreatedAt  time.Time
	Revoked    bool
}
type Webhook struct {
	ID        int64
	Name      string
	URL       string
	Secret    string
	Events    string
	Active    bool
	CreatedAt time.Time
}
type WebhookDelivery struct {
	ID         int64
	WebhookID  int64
	Event      string
	Payload    string
	Status     string
	Attempts   int
	LastError  string
	CreatedAt  time.Time
	WebhookURL string
	Secret     string
	Active     bool
}

func HasScope(scopes, want string) bool {
	for _, s := range strings.Split(scopes, ",") {
		s = strings.TrimSpace(s)
		if s == want || s == "*" || s == "admin" {
			return true
		}
		// posts:* mencakup posts:read/write/delete
		if strings.HasSuffix(s, ":*") && strings.HasPrefix(want, strings.TrimSuffix(s, "*")) {
			return true
		}
	}
	return false
}

func (s *Store) APITokenScopes(ctx context.Context, tokenHash string) (string, bool) {
	if s.DB == nil {
		return "", false
	}
	var id int64
	var scopes string
	err := s.DB.QueryRowContext(ctx, `SELECT id,COALESCE(scopes,'posts:read,posts:write') FROM api_tokens WHERE token_hash=? AND revoked_at IS NULL`, tokenHash).Scan(&id, &scopes)
	if err != nil {
		return "", false
	}
	_, _ = s.DB.ExecContext(ctx, `UPDATE api_tokens SET last_used_at=NOW() WHERE id=?`, id)
	return scopes, true
}
func (s *Store) CreateAPIToken(ctx context.Context, name, tokenHash, scopes string) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO api_tokens(name,token_hash,scopes) VALUES(?,?,?)`, name, tokenHash, scopes)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}
func (s *Store) ListAPITokens(ctx context.Context) ([]APIToken, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,name,COALESCE(scopes,''),last_used_at,created_at,revoked_at FROM api_tokens ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIToken
	for rows.Next() {
		var t APIToken
		var last, revoked *time.Time
		if err := rows.Scan(&t.ID, &t.Name, &t.Scopes, &last, &t.CreatedAt, &revoked); err != nil {
			return nil, err
		}
		if last != nil {
			t.LastUsedAt = *last
		}
		t.Revoked = revoked != nil
		out = append(out, t)
	}
	return out, rows.Err()
}
func (s *Store) RevokeAPIToken(ctx context.Context, id int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE api_tokens SET revoked_at=NOW() WHERE id=?`, id)
	return err
}
func (s *Store) SaveWebhook(ctx context.Context, wh Webhook) (int64, error) {
	act := 0
	if wh.Active {
		act = 1
	}
	if wh.ID > 0 {
		_, err := s.DB.ExecContext(ctx, `UPDATE webhooks SET name=?,url=?,events=?,active=? WHERE id=?`, wh.Name, wh.URL, wh.Events, act, wh.ID)
		if err == nil && wh.Secret != "" {
			_, err = s.DB.ExecContext(ctx, `UPDATE webhooks SET secret=? WHERE id=?`, wh.Secret, wh.ID)
		}
		return wh.ID, err
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO webhooks(name,url,secret,events,active) VALUES(?,?,?,?,?)`, wh.Name, wh.URL, wh.Secret, wh.Events, act)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}
func (s *Store) ListWebhooks(ctx context.Context) ([]Webhook, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,name,url,events,active,created_at FROM webhooks ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Webhook
	for rows.Next() {
		var wh Webhook
		var act int
		if err := rows.Scan(&wh.ID, &wh.Name, &wh.URL, &wh.Events, &act, &wh.CreatedAt); err != nil {
			return nil, err
		}
		wh.Active = act == 1
		out = append(out, wh)
	}
	return out, rows.Err()
}
func (s *Store) SetWebhookActive(ctx context.Context, id int64, active bool) error {
	act := 0
	if active {
		act = 1
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE webhooks SET active=? WHERE id=?`, act, id)
	if err == nil && !active {
		// Matikan seketika: antrean pending dibatalkan.
		_, _ = s.DB.ExecContext(ctx, `UPDATE webhook_deliveries SET status='failed',last_error='webhook dimatikan' WHERE webhook_id=? AND status='pending'`, id)
	}
	return err
}
func (s *Store) DeleteWebhook(ctx context.Context, id int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM webhooks WHERE id=?`, id)
	return err
}

// QueueWebhookEvent mengantrekan event ke webhook aktif yang berlangganan.
func (s *Store) QueueWebhookEvent(ctx context.Context, event, payload string) int {
	if s.DB == nil {
		return 0
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id,events FROM webhooks WHERE active=1`)
	if err != nil {
		return 0
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var id int64
		var events string
		if rows.Scan(&id, &events) != nil {
			continue
		}
		for _, e := range strings.Split(events, ",") {
			if strings.TrimSpace(e) == event || strings.TrimSpace(e) == "*" {
				if _, err := s.DB.ExecContext(ctx, `INSERT INTO webhook_deliveries(webhook_id,event,payload,next_attempt_at) VALUES(?,?,?,NOW())`, id, event, payload); err == nil {
					n++
				}
				break
			}
		}
	}
	return n
}
func (s *Store) DueDeliveries(ctx context.Context, now time.Time) ([]WebhookDelivery, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT d.id,d.webhook_id,d.event,d.payload,d.status,d.attempts,d.last_error,d.created_at,w.url,w.secret,w.active
		FROM webhook_deliveries d JOIN webhooks w ON w.id=d.webhook_id
		WHERE d.status='pending' AND (d.next_attempt_at IS NULL OR d.next_attempt_at<=?) AND w.active=1
		ORDER BY d.created_at LIMIT 20`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WebhookDelivery
	for rows.Next() {
		var d WebhookDelivery
		var act int
		if err := rows.Scan(&d.ID, &d.WebhookID, &d.Event, &d.Payload, &d.Status, &d.Attempts, &d.LastError, &d.CreatedAt, &d.WebhookURL, &d.Secret, &act); err != nil {
			return nil, err
		}
		d.Active = act == 1
		out = append(out, d)
	}
	return out, rows.Err()
}
func (s *Store) MarkDelivery(ctx context.Context, id int64, sent bool, lastErr string) {
	if sent {
		_, _ = s.DB.ExecContext(ctx, `UPDATE webhook_deliveries SET status='sent',sent_at=NOW(),attempts=attempts+1,last_error='' WHERE id=?`, id)
		return
	}
	// Retry maks 5x dengan jeda bertingkat; sesudah itu failed.
	_, _ = s.DB.ExecContext(ctx, `UPDATE webhook_deliveries SET attempts=attempts+1,last_error=?,
		status=IF(attempts+1>=5,'failed','pending'),
		next_attempt_at=DATE_ADD(NOW(),INTERVAL (attempts+1)*5 MINUTE) WHERE id=?`, lastErr, id)
}
func (s *Store) ListDeliveries(ctx context.Context) ([]WebhookDelivery, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT d.id,d.webhook_id,d.event,d.status,d.attempts,d.last_error,d.created_at,w.url
		FROM webhook_deliveries d JOIN webhooks w ON w.id=d.webhook_id ORDER BY d.created_at DESC LIMIT 50`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WebhookDelivery
	for rows.Next() {
		var d WebhookDelivery
		if err := rows.Scan(&d.ID, &d.WebhookID, &d.Event, &d.Status, &d.Attempts, &d.LastError, &d.CreatedAt, &d.WebhookURL); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
