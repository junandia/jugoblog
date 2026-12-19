package models

import (
	"context"
	"time"
)

type Product struct {
	ID          int64
	Name        string
	Description string
	Price       int64
	ImageURL    string
	BuyURL      string
	Active      bool
	Clicks      int
	CreatedAt   time.Time
}

func (s *Store) ListProducts(ctx context.Context, onlyActive bool) ([]Product, error) {
	q := `SELECT id,name,COALESCE(description,''),price,image_url,buy_url,active,clicks,created_at FROM products`
	if onlyActive {
		q += ` WHERE active=1`
	}
	q += ` ORDER BY created_at DESC`
	rows, err := s.DB.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Product
	for rows.Next() {
		var p Product
		var act int
		if err := rows.Scan(&p.ID, &p.Name, &p.Description, &p.Price, &p.ImageURL, &p.BuyURL, &act, &p.Clicks, &p.CreatedAt); err != nil {
			return nil, err
		}
		p.Active = act == 1
		out = append(out, p)
	}
	return out, rows.Err()
}
func (s *Store) SaveProduct(ctx context.Context, p Product) (int64, error) {
	act := 0
	if p.Active {
		act = 1
	}
	if p.ID > 0 {
		_, err := s.DB.ExecContext(ctx, `UPDATE products SET name=?,description=?,price=?,image_url=?,buy_url=?,active=? WHERE id=?`,
			p.Name, p.Description, p.Price, p.ImageURL, p.BuyURL, act, p.ID)
		return p.ID, err
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO products(name,description,price,image_url,buy_url,active) VALUES(?,?,?,?,?,?)`,
		p.Name, p.Description, p.Price, p.ImageURL, p.BuyURL, act)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}
func (s *Store) DeleteProduct(ctx context.Context, id int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM products WHERE id=?`, id)
	return err
}
func (s *Store) ProductByID(ctx context.Context, id int64) (Product, error) {
	var p Product
	var act int
	err := s.DB.QueryRowContext(ctx, `SELECT id,name,COALESCE(description,''),price,image_url,buy_url,active,clicks,created_at
		FROM products WHERE id=?`, id).Scan(&p.ID, &p.Name, &p.Description, &p.Price, &p.ImageURL, &p.BuyURL, &act, &p.Clicks, &p.CreatedAt)
	p.Active = act == 1
	return p, err
}
func (s *Store) RecordProductClick(ctx context.Context, id int64, visitorHash string) {
	_, _ = s.DB.ExecContext(ctx, `UPDATE products SET clicks=clicks+1 WHERE id=?`, id)
	_, _ = s.DB.ExecContext(ctx, `INSERT INTO product_clicks(product_id,visitor_hash) VALUES(?,?)`, id, visitorHash)
}
