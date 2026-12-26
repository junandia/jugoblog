package models

// Form kontak + form builder ringan (kartu #59). Form bawaan
// slug "kontak" (is_system) tampil di /kontak/; form buatan admin
// tampil di /form/{slug}/. Kiriman tersimpan di form_submissions
// sebagai salinan admin; IP pengirim hanya hash SHA-256.

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// ContactFormSlug slug form kontak bawaan (migration 0020).
const ContactFormSlug = "kontak"

// FormFieldTypes tipe field yang didukung builder.
var FormFieldTypes = []string{
	"text", "email", "tel", "url", "number", "date",
	"textarea", "select", "radio", "checkbox",
}

// NormalizeFormFieldType mengembalikan tipe valid atau "text".
func NormalizeFormFieldType(t string) string {
	t = strings.ToLower(strings.TrimSpace(t))
	for _, v := range FormFieldTypes {
		if t == v {
			return t
		}
	}
	return "text"
}

// Form satu formulir publik.
type Form struct {
	ID             int64
	Slug           string
	Title          string
	Description    string
	NotifyEmail    string
	SuccessMessage string
	IsActive       bool
	IsSystem       bool
	FieldCount     int
	SubmissionNew  int
	SubmissionAll  int
	CreatedAt      time.Time
	UpdatedAt      time.Time
	Fields         []FormField
}

// FormField satu field formulir. Options satu opsi per baris
// (untuk select/radio); Value diisi controller saat render ulang
// setelah validasi gagal.
type FormField struct {
	ID          int64
	FormID      int64
	Name        string
	Label       string
	FieldType   string
	Placeholder string
	HelpText    string
	Options     string
	Required    bool
	SortOrder   int
	Value       string
}

// OptionList memecah Options menjadi daftar opsi bersih.
func (f FormField) OptionList() []string {
	var out []string
	for _, line := range strings.Split(f.Options, "\n") {
		if v := strings.TrimSpace(line); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// FormSubmission satu kiriman formulir. Data JSON terurut
// [{"label":..,"name":..,"value":..}, ...] sesuai urutan field
// saat kiriman masuk, jadi perubahan field sesudahnya tidak
// mengacaukan kiriman lama.
type FormSubmission struct {
	ID             int64
	FormID         int64
	FormTitle      string
	FormSlug       string
	Data           string
	SubmitterName  string
	SubmitterEmail string
	Status         string // new / read
	IPHash         string
	UserAgent      string
	EmailSent      bool
	EmailError     string
	CreatedAt      time.Time
}

const formColumns = `id, slug, title, COALESCE(description,''), notify_email,
	success_message, is_active, is_system, created_at, updated_at`

func scanForm(row interface{ Scan(...any) error }) (Form, error) {
	var f Form
	err := row.Scan(&f.ID, &f.Slug, &f.Title, &f.Description, &f.NotifyEmail,
		&f.SuccessMessage, &f.IsActive, &f.IsSystem, &f.CreatedAt, &f.UpdatedAt)
	return f, err
}

// FormBySlug mengambil form + field-nya terurut.
func (s *Store) FormBySlug(ctx context.Context, slug string) (Form, error) {
	if err := s.requireDB(); err != nil {
		return Form{}, err
	}
	f, err := scanForm(s.DB.QueryRowContext(ctx,
		`SELECT `+formColumns+` FROM forms WHERE slug = ?`, slug))
	if err != nil {
		return Form{}, err
	}
	f.Fields, err = s.FormFields(ctx, f.ID)
	return f, err
}

// FormByID mengambil form + field-nya terurut.
func (s *Store) FormByID(ctx context.Context, id int64) (Form, error) {
	if err := s.requireDB(); err != nil {
		return Form{}, err
	}
	f, err := scanForm(s.DB.QueryRowContext(ctx,
		`SELECT `+formColumns+` FROM forms WHERE id = ?`, id))
	if err != nil {
		return Form{}, err
	}
	f.Fields, err = s.FormFields(ctx, f.ID)
	return f, err
}

// ListForms semua form + hitungan field/kiriman untuk admin.
func (s *Store) ListForms(ctx context.Context) ([]Form, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+formColumns+`,
		(SELECT COUNT(*) FROM form_fields ff WHERE ff.form_id = forms.id),
		(SELECT COUNT(*) FROM form_submissions fs WHERE fs.form_id = forms.id AND fs.status = 'new'),
		(SELECT COUNT(*) FROM form_submissions fs WHERE fs.form_id = forms.id)
		FROM forms ORDER BY is_system DESC, title`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Form
	for rows.Next() {
		var f Form
		if err := rows.Scan(&f.ID, &f.Slug, &f.Title, &f.Description, &f.NotifyEmail,
			&f.SuccessMessage, &f.IsActive, &f.IsSystem, &f.CreatedAt, &f.UpdatedAt,
			&f.FieldCount, &f.SubmissionNew, &f.SubmissionAll); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// SaveForm membuat (ID 0) atau mengubah form. Slug form sistem
// tidak boleh berubah (route /kontak/ menempel padanya).
func (s *Store) SaveForm(ctx context.Context, f Form) (int64, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	if f.ID == 0 {
		res, err := s.DB.ExecContext(ctx, `INSERT INTO forms
			(slug, title, description, notify_email, success_message, is_active)
			VALUES (?, ?, ?, ?, ?, ?)`,
			f.Slug, f.Title, f.Description, f.NotifyEmail, f.SuccessMessage, f.IsActive)
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE forms SET
		slug = IF(is_system = 1, slug, ?), title = ?, description = ?,
		notify_email = ?, success_message = ?, is_active = ?
		WHERE id = ?`,
		f.Slug, f.Title, f.Description, f.NotifyEmail, f.SuccessMessage, f.IsActive, f.ID)
	return f.ID, err
}

// DeleteForm menghapus form beserta field + kirimannya (FK cascade).
// Form sistem tidak bisa dihapus, hanya dinonaktifkan.
func (s *Store) DeleteForm(ctx context.Context, id int64) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx,
		`DELETE FROM forms WHERE id = ? AND is_system = 0`, id)
	return err
}

// FormFields field satu form terurut sort_order lalu id.
func (s *Store) FormFields(ctx context.Context, formID int64) ([]FormField, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, form_id, name, label, field_type,
		placeholder, help_text, COALESCE(options,''), required, sort_order
		FROM form_fields WHERE form_id = ? ORDER BY sort_order, id`, formID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FormField
	for rows.Next() {
		var f FormField
		if err := rows.Scan(&f.ID, &f.FormID, &f.Name, &f.Label, &f.FieldType,
			&f.Placeholder, &f.HelpText, &f.Options, &f.Required, &f.SortOrder); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// SaveFormField membuat (ID 0) atau mengubah satu field.
func (s *Store) SaveFormField(ctx context.Context, f FormField) (int64, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	f.FieldType = NormalizeFormFieldType(f.FieldType)
	if f.ID == 0 {
		res, err := s.DB.ExecContext(ctx, `INSERT INTO form_fields
			(form_id, name, label, field_type, placeholder, help_text, options, required, sort_order)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			f.FormID, f.Name, f.Label, f.FieldType, f.Placeholder, f.HelpText,
			f.Options, f.Required, f.SortOrder)
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE form_fields SET
		name = ?, label = ?, field_type = ?, placeholder = ?, help_text = ?,
		options = ?, required = ?, sort_order = ?
		WHERE id = ? AND form_id = ?`,
		f.Name, f.Label, f.FieldType, f.Placeholder, f.HelpText,
		f.Options, f.Required, f.SortOrder, f.ID, f.FormID)
	return f.ID, err
}

// DeleteFormField menghapus satu field dari form-nya.
func (s *Store) DeleteFormField(ctx context.Context, formID, fieldID int64) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx,
		`DELETE FROM form_fields WHERE id = ? AND form_id = ?`, fieldID, formID)
	return err
}

// CreateFormSubmission menyimpan satu kiriman (salinan admin).
func (s *Store) CreateFormSubmission(ctx context.Context, sub FormSubmission) (int64, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO form_submissions
		(form_id, data, submitter_name, submitter_email, status, ip_hash, user_agent)
		VALUES (?, ?, ?, ?, 'new', ?, ?)`,
		sub.FormID, sub.Data, sub.SubmitterName, sub.SubmitterEmail,
		sub.IPHash, sub.UserAgent)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// MarkFormSubmissionEmail mencatat hasil pengiriman email notifikasi
// dengan jujur (terkirim atau alasan gagalnya).
func (s *Store) MarkFormSubmissionEmail(ctx context.Context, id int64, sent bool, errText string) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	if len(errText) > 500 {
		errText = errText[:500]
	}
	_, err := s.DB.ExecContext(ctx,
		`UPDATE form_submissions SET email_sent = ?, email_error = ? WHERE id = ?`,
		sent, errText, id)
	return err
}

// RecentFormSubmissionsByIP hitungan kiriman satu hash IP dalam
// jendela menit terakhir (rate-limit anti-spam, semua form).
// Jendela dihitung dengan jam database (NOW()) yang sama dengan
// created_at, bukan parameter waktu Go: zona waktu aplikasi
// (Asia/Jakarta) dan server database bisa berbeda.
func (s *Store) RecentFormSubmissionsByIP(ctx context.Context, ipHash string, windowMinutes int) int {
	if s.DB == nil || ipHash == "" || windowMinutes <= 0 {
		return 0
	}
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM form_submissions
		WHERE ip_hash = ? AND created_at >= NOW() - INTERVAL ? MINUTE`,
		ipHash, windowMinutes).Scan(&n)
	if err != nil {
		return 0
	}
	return n
}

// ListFormSubmissions kiriman terbaru untuk inbox admin; formID 0 =
// semua form, status "" = semua status.
func (s *Store) ListFormSubmissions(ctx context.Context, formID int64, status string, limit int) ([]FormSubmission, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	q := `SELECT fs.id, fs.form_id, f.title, f.slug, fs.data, fs.submitter_name,
		fs.submitter_email, fs.status, fs.ip_hash, fs.user_agent,
		fs.email_sent, fs.email_error, fs.created_at
		FROM form_submissions fs JOIN forms f ON f.id = fs.form_id WHERE 1 = 1`
	var args []any
	if formID > 0 {
		q += ` AND fs.form_id = ?`
		args = append(args, formID)
	}
	if status == "new" || status == "read" {
		q += ` AND fs.status = ?`
		args = append(args, status)
	}
	q += ` ORDER BY fs.created_at DESC, fs.id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FormSubmission
	for rows.Next() {
		var sub FormSubmission
		if err := rows.Scan(&sub.ID, &sub.FormID, &sub.FormTitle, &sub.FormSlug,
			&sub.Data, &sub.SubmitterName, &sub.SubmitterEmail, &sub.Status,
			&sub.IPHash, &sub.UserAgent, &sub.EmailSent, &sub.EmailError,
			&sub.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

// FormSubmissionByID satu kiriman untuk halaman detail admin.
func (s *Store) FormSubmissionByID(ctx context.Context, id int64) (FormSubmission, error) {
	if err := s.requireDB(); err != nil {
		return FormSubmission{}, err
	}
	var sub FormSubmission
	err := s.DB.QueryRowContext(ctx, `SELECT fs.id, fs.form_id, f.title, f.slug,
		fs.data, fs.submitter_name, fs.submitter_email, fs.status, fs.ip_hash,
		fs.user_agent, fs.email_sent, fs.email_error, fs.created_at
		FROM form_submissions fs JOIN forms f ON f.id = fs.form_id
		WHERE fs.id = ?`, id).Scan(&sub.ID, &sub.FormID, &sub.FormTitle,
		&sub.FormSlug, &sub.Data, &sub.SubmitterName, &sub.SubmitterEmail,
		&sub.Status, &sub.IPHash, &sub.UserAgent, &sub.EmailSent,
		&sub.EmailError, &sub.CreatedAt)
	if err != nil && err != sql.ErrNoRows {
		return FormSubmission{}, err
	}
	return sub, err
}

// SetFormSubmissionStatus menandai kiriman new/read.
func (s *Store) SetFormSubmissionStatus(ctx context.Context, id int64, status string) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	if status != "new" && status != "read" {
		status = "read"
	}
	_, err := s.DB.ExecContext(ctx,
		`UPDATE form_submissions SET status = ? WHERE id = ?`, status, id)
	return err
}

// DeleteFormSubmission menghapus satu kiriman (data pribadi).
func (s *Store) DeleteFormSubmission(ctx context.Context, id int64) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `DELETE FROM form_submissions WHERE id = ?`, id)
	return err
}

// PurgeFormSubmissions menghapus kiriman lebih tua dari retensi
// (hari). Mengembalikan jumlah baris terhapus; days <= 0 = tidak
// menghapus apa pun.
func (s *Store) PurgeFormSubmissions(ctx context.Context, days int) (int64, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	if days <= 0 {
		return 0, nil
	}
	res, err := s.DB.ExecContext(ctx, `DELETE FROM form_submissions
		WHERE created_at < NOW() - INTERVAL ? DAY`, days)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}
