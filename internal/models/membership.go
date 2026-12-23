package models

import (
	"context"
	"fmt"
	"time"
)

type Member struct {
	ID           int64
	Email        string
	Name         string
	PasswordHash string
	Plan         string
	ActiveUntil  time.Time
	CreatedAt    time.Time
}

func (m Member) Active(now time.Time) bool {
	return !m.ActiveUntil.IsZero() && m.ActiveUntil.After(now)
}

type Plan struct {
	ID          int64
	Slug        string
	Name        string
	Price       int64
	Days        int
	Description string
	Active      bool
}
type Coupon struct {
	ID        int64
	Code      string
	Percent   int
	MaxUses   int
	Used      int
	ExpiresAt time.Time
	Active    bool
}
type MemberOrder struct {
	ID         int64
	MemberID   int64
	Email      string
	PlanSlug   string
	CouponCode string
	Amount     int64
	Status     string
	CreatedAt  time.Time
	PaidAt     time.Time
}

// DiscountedPrice harga setelah kupon persen (0-100).
func DiscountedPrice(price int64, percent int) int64 {
	if percent <= 0 {
		return price
	}
	if percent > 100 {
		percent = 100
	}
	return price - price*int64(percent)/100
}

func (s *Store) CreateMember(ctx context.Context, email, name, hash string) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO members(email,name,password_hash) VALUES(?,?,?)`, email, name, hash)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}
func scanMember(row interface{ Scan(...any) error }) (Member, error) {
	var m Member
	var until *time.Time
	err := row.Scan(&m.ID, &m.Email, &m.Name, &m.PasswordHash, &m.Plan, &until, &m.CreatedAt)
	if until != nil {
		m.ActiveUntil = *until
	}
	return m, err
}

const memberCols = `id,email,name,password_hash,plan,active_until,created_at`

func (s *Store) MemberByEmail(ctx context.Context, email string) (Member, error) {
	return scanMember(s.DB.QueryRowContext(ctx, `SELECT `+memberCols+` FROM members WHERE email=?`, email))
}
func (s *Store) CreateMemberSession(ctx context.Context, id string, memberID int64, expires time.Time) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO member_sessions(id,member_id,expires_at) VALUES(?,?,?)`, id, memberID, expires)
	return err
}
func (s *Store) MemberBySession(ctx context.Context, id string) (Member, bool) {
	if s.DB == nil || id == "" {
		return Member{}, false
	}
	m, err := scanMember(s.DB.QueryRowContext(ctx, `SELECT m.id,m.email,m.name,m.password_hash,m.plan,m.active_until,m.created_at
		FROM member_sessions ms JOIN members m ON m.id=ms.member_id WHERE ms.id=? AND ms.expires_at>NOW()`, id))
	return m, err == nil
}
func (s *Store) DeleteMemberSession(ctx context.Context, id string) {
	if s.DB != nil {
		_, _ = s.DB.ExecContext(ctx, `DELETE FROM member_sessions WHERE id=?`, id)
	}
}
func (s *Store) ListPlans(ctx context.Context, onlyActive bool) ([]Plan, error) {
	q := `SELECT id,slug,name,price,days,COALESCE(description,''),active FROM membership_plans`
	if onlyActive {
		q += ` WHERE active=1`
	}
	q += ` ORDER BY price`
	rows, err := s.DB.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Plan
	for rows.Next() {
		var p Plan
		var act int
		if err := rows.Scan(&p.ID, &p.Slug, &p.Name, &p.Price, &p.Days, &p.Description, &act); err != nil {
			return nil, err
		}
		p.Active = act == 1
		out = append(out, p)
	}
	return out, rows.Err()
}
func (s *Store) SavePlan(ctx context.Context, p Plan) error {
	act := 0
	if p.Active {
		act = 1
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO membership_plans(slug,name,price,days,description,active) VALUES(?,?,?,?,?,?)
		ON DUPLICATE KEY UPDATE name=VALUES(name),price=VALUES(price),days=VALUES(days),description=VALUES(description),active=VALUES(active)`,
		p.Slug, p.Name, p.Price, p.Days, p.Description, act)
	return err
}
func (s *Store) PlanBySlug(ctx context.Context, slug string) (Plan, error) {
	var p Plan
	var act int
	err := s.DB.QueryRowContext(ctx, `SELECT id,slug,name,price,days,COALESCE(description,''),active FROM membership_plans WHERE slug=? AND active=1`, slug).
		Scan(&p.ID, &p.Slug, &p.Name, &p.Price, &p.Days, &p.Description, &act)
	p.Active = act == 1
	return p, err
}
func (s *Store) SaveCoupon(ctx context.Context, c Coupon) error {
	act := 0
	if c.Active {
		act = 1
	}
	var exp any
	if !c.ExpiresAt.IsZero() {
		exp = c.ExpiresAt
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO coupons(code,percent,max_uses,expires_at,active) VALUES(?,?,?,?,?)
		ON DUPLICATE KEY UPDATE percent=VALUES(percent),max_uses=VALUES(max_uses),expires_at=VALUES(expires_at),active=VALUES(active)`,
		c.Code, c.Percent, c.MaxUses, exp, act)
	return err
}
func (s *Store) ListCoupons(ctx context.Context) ([]Coupon, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,code,percent,max_uses,used,expires_at,active FROM coupons ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Coupon
	for rows.Next() {
		var c Coupon
		var exp *time.Time
		var act int
		if err := rows.Scan(&c.ID, &c.Code, &c.Percent, &c.MaxUses, &c.Used, &exp, &act); err != nil {
			return nil, err
		}
		if exp != nil {
			c.ExpiresAt = *exp
		}
		c.Active = act == 1
		out = append(out, c)
	}
	return out, rows.Err()
}
func (s *Store) ValidCoupon(ctx context.Context, code string) (Coupon, bool) {
	if code == "" || s.DB == nil {
		return Coupon{}, false
	}
	var c Coupon
	var exp *time.Time
	var act int
	err := s.DB.QueryRowContext(ctx, `SELECT id,code,percent,max_uses,used,expires_at,active FROM coupons WHERE code=?`, code).
		Scan(&c.ID, &c.Code, &c.Percent, &c.MaxUses, &c.Used, &exp, &act)
	if err != nil || act != 1 {
		return Coupon{}, false
	}
	if exp != nil {
		c.ExpiresAt = *exp
		if exp.Before(time.Now()) {
			return Coupon{}, false
		}
	}
	if c.MaxUses > 0 && c.Used >= c.MaxUses {
		return Coupon{}, false
	}
	c.Active = true
	return c, true
}
func (s *Store) CreateOrder(ctx context.Context, o MemberOrder) (int64, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if o.CouponCode != "" {
		// Atomik dalam transaksi yang sama: kupon berbatas tidak bisa
		// terlampaui checkout bersamaan, dan order gagal tidak
		// menghanguskan kupon.
		cres, err := tx.ExecContext(ctx, `UPDATE coupons SET used=used+1
			WHERE code=? AND active=1 AND (max_uses=0 OR used<max_uses)
			AND (expires_at IS NULL OR expires_at>NOW())`, o.CouponCode)
		if err != nil {
			return 0, err
		}
		if n, _ := cres.RowsAffected(); n == 0 {
			return 0, fmt.Errorf("kupon tidak valid/kedaluwarsa/habis")
		}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO membership_orders(member_id,plan_slug,coupon_code,amount) VALUES(?,?,?,?)`,
		o.MemberID, o.PlanSlug, o.CouponCode, o.Amount)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}
func (s *Store) ListOrders(ctx context.Context) ([]MemberOrder, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT o.id,o.member_id,m.email,o.plan_slug,o.coupon_code,o.amount,o.status,o.created_at,o.paid_at
		FROM membership_orders o JOIN members m ON m.id=o.member_id ORDER BY o.created_at DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MemberOrder
	for rows.Next() {
		var o MemberOrder
		var paid *time.Time
		if err := rows.Scan(&o.ID, &o.MemberID, &o.Email, &o.PlanSlug, &o.CouponCode, &o.Amount, &o.Status, &o.CreatedAt, &paid); err != nil {
			return nil, err
		}
		if paid != nil {
			o.PaidAt = *paid
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// MarkOrderPaid menandai lunas + memperpanjang membership sesuai plan.
// Satu transaksi dengan klaim atomik status<>'paid': webhook ganda/
// bersamaan tidak memperpanjang dua kali, dan kegagalan di tengah
// tidak meninggalkan order "paid" tanpa perpanjangan.
func (s *Store) MarkOrderPaid(ctx context.Context, orderID int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var memberID int64
	var planSlug, status string
	if err := tx.QueryRowContext(ctx, `SELECT member_id,plan_slug,status FROM membership_orders WHERE id=? FOR UPDATE`, orderID).
		Scan(&memberID, &planSlug, &status); err != nil {
		return err
	}
	if status == "paid" {
		return nil
	}
	var days int
	if err := tx.QueryRowContext(ctx, `SELECT days FROM membership_plans WHERE slug=?`, planSlug).Scan(&days); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE membership_orders SET status='paid',paid_at=NOW() WHERE id=? AND status<>'paid'`, orderID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil // sudah diklaim transaksi lain
	}
	if _, err := tx.ExecContext(ctx, `UPDATE members SET plan=?,
		active_until=DATE_ADD(GREATEST(COALESCE(active_until,NOW()),NOW()),INTERVAL ? DAY) WHERE id=?`,
		planSlug, days, memberID); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) ListMembers(ctx context.Context) ([]Member, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+memberCols+` FROM members ORDER BY created_at DESC LIMIT 500`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Member
	for rows.Next() {
		m, err := scanMember(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
func (s *Store) SetPaywall(ctx context.Context, postID int64, freeParagraphs int, enabled bool) error {
	if !enabled {
		_, err := s.DB.ExecContext(ctx, `DELETE FROM post_paywall WHERE post_id=?`, postID)
		return err
	}
	if freeParagraphs < 0 {
		freeParagraphs = 0
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO post_paywall(post_id,free_paragraphs) VALUES(?,?)
		ON DUPLICATE KEY UPDATE free_paragraphs=VALUES(free_paragraphs)`, postID, freeParagraphs)
	return err
}
func (s *Store) PaywallFor(ctx context.Context, postID int64) (int, bool) {
	if s.DB == nil {
		return 0, false
	}
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT free_paragraphs FROM post_paywall WHERE post_id=?`, postID).Scan(&n)
	return n, err == nil
}
