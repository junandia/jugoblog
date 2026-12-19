package models

// Operasi sistem untuk halaman admin Sistem: refresh seed idempotent,
// backup dump SQL murni Go (tanpa mysqldump di container), dan
// pengosongan tabel untuk reinstall bersih.

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/junandia/jugoblog/internal/backup"
)

var seedCategories = [][2]string{
	{"Umum", "umum"},
}

// EnsureSeed memastikan kategori + settings dasar ada tanpa menimpa
// data yang sudah diubah admin (INSERT IGNORE). Aman diulang:
// dipakai refresh instalasi di admin.
func (s *Store) EnsureSeed(ctx context.Context) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	for _, c := range seedCategories {
		if _, err := s.DB.ExecContext(ctx,
			"INSERT IGNORE INTO categories (name, slug) VALUES (?,?)", c[0], c[1]); err != nil {
			return err
		}
	}
	defaults := map[string]string{
		"site_title":       "JuGoBlog",
		"site_description": "Blog yang berjalan di JuGoBlog",
		"timezone":         "Asia/Jakarta",
	}
	for k, v := range defaults {
		if _, err := s.DB.ExecContext(ctx,
			"INSERT IGNORE INTO settings (setting_key, setting_value) VALUES (?,?)", k, v); err != nil {
			return err
		}
	}
	return nil
}

// TableNames daftar tabel database saat ini, urut nama.
func (s *Store) TableNames(ctx context.Context) ([]string, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT TABLE_NAME FROM information_schema.TABLES
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_TYPE='BASE TABLE' ORDER BY TABLE_NAME`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// DumpDatabase menulis dump SQL lengkap (struktur + data) ke w.
// Murni Go supaya backup sebelum reinstall tidak tergantung mysqldump
// yang belum tentu ada di container aplikasi.
func (s *Store) DumpDatabase(ctx context.Context, w io.Writer) error {
	tables, err := s.TableNames(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "-- Backup JuGoBlog %s\n-- Database dump sebelum reinstall bersih. Simpan file ini baik-baik.\nSET FOREIGN_KEY_CHECKS=0;\n\n",
		time.Now().In(Jakarta).Format("2006-01-02 15:04:05 WIB"))
	for _, table := range tables {
		var name, createSQL string
		if err := s.DB.QueryRowContext(ctx, "SHOW CREATE TABLE `"+table+"`").Scan(&name, &createSQL); err != nil {
			return fmt.Errorf("struktur tabel %s: %w", table, err)
		}
		fmt.Fprintf(w, "DROP TABLE IF EXISTS `%s`;\n%s;\n\n", table, createSQL)
		if err := s.dumpTableRows(ctx, w, table); err != nil {
			return err
		}
	}
	fmt.Fprintln(w, "SET FOREIGN_KEY_CHECKS=1;")
	return nil
}

func (s *Store) dumpTableRows(ctx context.Context, w io.Writer, table string) error {
	rows, err := s.DB.QueryContext(ctx, "SELECT * FROM `"+table+"`")
	if err != nil {
		return err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return err
	}
	colTypes, err := rows.ColumnTypes()
	if err != nil {
		return err
	}
	quotedCols := make([]string, len(cols))
	for i, c := range cols {
		quotedCols[i] = "`" + c + "`"
	}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		literals := make([]string, len(cols))
		for i, v := range vals {
			literals[i] = sqlLiteral(v, colTypes[i].DatabaseTypeName())
		}
		fmt.Fprintf(w, "INSERT INTO `%s` (%s) VALUES (%s);\n",
			table, strings.Join(quotedCols, ","), strings.Join(literals, ","))
	}
	if err := rows.Err(); err != nil {
		return err
	}
	fmt.Fprintln(w)
	return nil
}

// sqlLiteral mengubah nilai hasil Scan jadi literal SQL aman.
func sqlLiteral(v any, dbType string) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case []byte:
		if isNumericType(dbType) {
			if _, err := strconv.ParseFloat(string(x), 64); err == nil {
				return string(x)
			}
		}
		return quoteSQL(string(x))
	case string:
		return quoteSQL(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "1"
		}
		return "0"
	case time.Time:
		return quoteSQL(x.Format("2006-01-02 15:04:05"))
	default:
		return quoteSQL(fmt.Sprint(x))
	}
}

func isNumericType(t string) bool {
	switch strings.ToUpper(t) {
	case "INT", "BIGINT", "SMALLINT", "TINYINT", "MEDIUMINT", "DECIMAL", "FLOAT", "DOUBLE", "YEAR":
		return true
	}
	return false
}

func quoteSQL(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `'`, `\'`, "\n", `\n`, "\r", `\r`, "\x00", `\0`)
	return "'" + r.Replace(s) + "'"
}

// DropAllTables mengosongkan database (semua tabel di-drop).
// Hanya untuk reinstall bersih setelah backup berhasil.
func (s *Store) DropAllTables(ctx context.Context) error {
	tables, err := s.TableNames(ctx)
	if err != nil {
		return err
	}
	sort.Sort(sort.Reverse(sort.StringSlice(tables)))
	if _, err := s.DB.ExecContext(ctx, "SET FOREIGN_KEY_CHECKS=0"); err != nil {
		return err
	}
	defer s.DB.ExecContext(ctx, "SET FOREIGN_KEY_CHECKS=1")
	for _, table := range tables {
		if _, err := s.DB.ExecContext(ctx, "DROP TABLE IF EXISTS `"+table+"`"); err != nil {
			return fmt.Errorf("drop tabel %s: %w", table, err)
		}
	}
	return nil
}

// RestoreSQL menerapkan dump hasil DumpDatabase (restore 1 klik kartu
// #35). Statement dijalankan satu per satu dalam satu koneksi khusus
// supaya SET FOREIGN_KEY_CHECKS berlaku untuk seluruh restore.
// Mengembalikan jumlah statement + jumlah tabel sesudahnya untuk
// verifikasi pemanggil. Kegagalan di tengah dilaporkan apa adanya;
// pemanggil wajib membuat backup lokal dulu sebelum memanggil ini.
func (s *Store) RestoreSQL(ctx context.Context, dump string) (int, int, error) {
	if err := s.requireDB(); err != nil {
		return 0, 0, err
	}
	stmts := backup.SplitSQL(dump)
	if len(stmts) == 0 {
		return 0, 0, fmt.Errorf("dump backup kosong")
	}
	conn, err := s.DB.Conn(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer conn.Close()
	for i, stmt := range stmts {
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			return i, 0, fmt.Errorf("statement restore ke-%d gagal: %w", i+1, err)
		}
	}
	var tables int
	err = conn.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM information_schema.TABLES
		 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_TYPE='BASE TABLE'`).Scan(&tables)
	if err != nil && err != sql.ErrNoRows {
		return len(stmts), 0, err
	}
	return len(stmts), tables, nil
}
