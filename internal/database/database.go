// Package database membuka koneksi MySQL/MariaDB dan menjalankan
// migration berversi dari folder migrations/.
package database

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/migrations"
)

// Open membuka pool koneksi dan membuktikan dengan Ping.
// Zona waktu Asia/Jakarta supaya published_at (DATETIME wall-clock
// Jakarta) terbaca benar untuk penjadwalan.
func Open(ctx context.Context, cfg config.Config) (*sql.DB, error) {
	dsn := DSN(cfg, true)
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return db, nil
}

// Migrate menjalankan migration yang belum tercatat di schema_migrations,
// urut nama file. Aman dipanggil tiap aplikasi start.
func Migrate(ctx context.Context, db *sql.DB) ([]string, error) {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version VARCHAR(100) PRIMARY KEY,
		applied_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
	) ENGINE=InnoDB`); err != nil {
		return nil, err
	}
	entries, err := migrations.FS.ReadDir(".")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	var applied []string
	for _, name := range names {
		var count int
		if err := db.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM schema_migrations WHERE version = ?", name).Scan(&count); err != nil {
			return applied, err
		}
		if count > 0 {
			continue
		}
		raw, err := migrations.FS.ReadFile(name)
		if err != nil {
			return applied, err
		}
		for _, stmt := range splitStatements(string(raw)) {
			if _, err := db.ExecContext(ctx, stmt); err != nil {
				return applied, fmt.Errorf("migration %s: %w", name, err)
			}
		}
		if _, err := db.ExecContext(ctx,
			"INSERT INTO schema_migrations (version) VALUES (?)", name); err != nil {
			return applied, err
		}
		applied = append(applied, name)
	}
	return applied, nil
}

// splitStatements memecah file SQL per statement. Migration JuGoBlog
// tidak memakai stored procedure/trigger, jadi pemisah ";\n" cukup;
// baris komentar -- dibuang.
func splitStatements(sqlText string) []string {
	var lines []string
	for _, line := range strings.Split(sqlText, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "--") {
			continue
		}
		lines = append(lines, line)
	}
	var out []string
	for _, part := range strings.Split(strings.Join(lines, "\n"), ";\n") {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// DSN membangun DSN MySQL dengan escaping password yang benar
// (password boleh mengandung karakter khusus).
func DSN(cfg config.Config, withDB bool) string {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	mc := mysql.NewConfig()
	mc.User = cfg.DBUser
	mc.Passwd = cfg.DBPass
	mc.Net = "tcp"
	mc.Addr = cfg.DBHost + ":" + cfg.DBPort
	if withDB {
		mc.DBName = cfg.DBName
	}
	mc.ParseTime = true
	mc.Loc = loc
	mc.Params = map[string]string{"charset": "utf8mb4", "collation": "utf8mb4_unicode_ci"}
	mc.Timeout = 5 * time.Second
	return mc.FormatDSN()
}

// OpenRaw membuka koneksi tanpa memilih database (untuk installer:
// tes koneksi server + buat database bila diizinkan).
func OpenRaw(ctx context.Context, cfg config.Config) (*sql.DB, error) {
	db, err := sql.Open("mysql", DSN(cfg, false))
	if err != nil {
		return nil, err
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}
