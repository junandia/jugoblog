package models

import (
	"context"
	"database/sql"
	"errors"
)

// HasAdmin melaporkan apakah sudah ada user berperan admin.
// Ini penanda utama "sudah terinstall": installer terkunci begitu
// admin pertama ada, dari jalur mana pun (wizard, seed CLI, impor).
func (s *Store) HasAdmin(ctx context.Context) (bool, error) {
	if s.DB == nil {
		return false, nil
	}
	var n int
	err := s.DB.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM users WHERE role='admin'").Scan(&n)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// GetSetting membaca satu nilai settings ("" bila tidak ada).
func (s *Store) GetSetting(ctx context.Context, key string) (string, error) {
	if err := s.requireDB(); err != nil {
		return "", err
	}
	var v string
	err := s.DB.QueryRowContext(ctx,
		"SELECT setting_value FROM settings WHERE setting_key=?", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// SetSettings menulis beberapa settings sekaligus (upsert).
func (s *Store) SetSettings(ctx context.Context, vals map[string]string) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	for k, v := range vals {
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO settings (setting_key, setting_value)
			VALUES (?,?) ON DUPLICATE KEY UPDATE setting_value=VALUES(setting_value)`, k, v); err != nil {
			return err
		}
	}
	return nil
}
