package controllers

// Menu admin Pengguna & Role: daftar user, tambah, edit nama/email/
// role/status aktif, reset password, hapus dengan pengaman.
// Hanya role admin (route adminOnly + pemeriksaan eksplisit di sini).
// Password tidak pernah ditampilkan; hash bcrypt; semua aksi audit.

import (
	"errors"
	"net/http"
	"net/mail"
	"strconv"
	"strings"

	"github.com/junandia/jugoblog/internal/models"
)

type usersData struct {
	Page
	Users []models.User
	// Form tambah user dipertahankan saat validasi gagal.
	Form models.User
	// ProfileForm partial profil author kaya (kartu #64) untuk
	// form tambah user: isian form + pilihan avatar media library.
	ProfileForm authorProfileFormData
}

func (a *App) renderUsers(w http.ResponseWriter, r *http.Request, form models.User, errMsg string, status int) {
	users, err := a.Store.UsersAdmin(r.Context())
	if err != nil {
		a.serverError(w, "daftar pengguna", err)
		return
	}
	actor, _ := a.currentUser(r)
	p := a.page(w, r, "Pengguna & Role — JuGoBlog")
	p.Active = "users"
	p.Error = errMsg
	a.render(w, "admin_users", usersData{Page: p, Users: users, Form: form,
		ProfileForm: authorProfileFormData{User: form,
			Media: a.avatarMediaOptions(r, actor, form)}}, status)
}

// Users halaman daftar pengguna + form tambah user.
func (a *App) Users(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	a.renderUsers(w, r, models.User{Role: models.RoleAuthor, IsActive: true}, "", http.StatusOK)
}

func validateUserFields(username, display, email, role string, needUsername bool) string {
	switch {
	case needUsername && !usernameRe.MatchString(username):
		return "Username 3–32 karakter: huruf kecil, angka, titik, strip, underscore."
	case display == "" || len(display) > 100:
		return "Nama tampil wajib diisi (maks 100 karakter)."
	case !models.ValidRole(role):
		return "Role tidak dikenal. Pilih admin, editor, atau author."
	}
	if _, err := mail.ParseAddress(email); err != nil {
		return "Alamat email tidak valid."
	}
	return ""
}

func duplicateUserMsg(err error) string {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "username"):
		return "Username sudah dipakai user lain."
	case strings.Contains(msg, "email"):
		return "Email sudah dipakai user lain."
	case strings.Contains(msg, "slug"):
		return "Slug author sudah dipakai user lain, ganti username."
	case strings.Contains(msg, "Duplicate"):
		return "Username, email, atau slug sudah dipakai user lain."
	}
	return "Gagal simpan: " + msg
}

// CreateUser menambah user baru dari menu Pengguna & Role.
func (a *App) CreateUser(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	actor, _ := a.currentUser(r)
	form := models.User{
		Username:    strings.ToLower(strings.TrimSpace(r.FormValue("username"))),
		DisplayName: strings.TrimSpace(r.FormValue("display_name")),
		Email:       strings.TrimSpace(r.FormValue("email")),
		Role:        strings.ToLower(strings.TrimSpace(r.FormValue("role"))),
		IsActive:    r.FormValue("is_active") != "",
	}
	var profileMsg string
	form, profileMsg = parseAuthorProfileForm(r, form)
	if profileMsg == "" {
		profileMsg = a.validateAvatarChoice(r, actor, form, form.AvatarMediaID)
	}
	if profileMsg != "" {
		a.renderUsers(w, r, form, profileMsg, http.StatusUnprocessableEntity)
		return
	}
	password := r.FormValue("password")
	if msg := validateUserFields(form.Username, form.DisplayName, form.Email, form.Role, true); msg != "" {
		a.renderUsers(w, r, form, msg, http.StatusUnprocessableEntity)
		return
	}
	if len(password) < 10 {
		a.renderUsers(w, r, form, "Password minimal 10 karakter.", http.StatusUnprocessableEntity)
		return
	}
	if password != r.FormValue("password_confirm") {
		a.renderUsers(w, r, form, "Konfirmasi password tidak sama.", http.StatusUnprocessableEntity)
		return
	}
	hash, err := hashPassword(password)
	if err != nil {
		a.serverError(w, "hash password user", err)
		return
	}
	form.PasswordHash = hash
	id, err := a.Store.CreateUser(r.Context(), form)
	if err != nil {
		a.renderUsers(w, r, form, duplicateUserMsg(err), http.StatusUnprocessableEntity)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "user.create", "user", id, form.Username,
		"role: "+form.Role+", email: "+form.Email)
	http.Redirect(w, r, "/admin/users?flash=Pengguna+ditambah", http.StatusSeeOther)
}

type userFormData struct {
	Page
	Target models.User
	Others []models.User // kandidat penerima pengalihan artikel
	// ProfileForm partial profil author kaya (kartu #64).
	ProfileForm authorProfileFormData
}

func (a *App) renderUserForm(w http.ResponseWriter, r *http.Request, target models.User, errMsg string, status int) {
	users, _ := a.Store.UsersAdmin(r.Context())
	var others []models.User
	for _, u := range users {
		if u.ID != target.ID {
			others = append(others, u)
		}
	}
	actor, _ := a.currentUser(r)
	p := a.page(w, r, "Edit Pengguna — JuGoBlog")
	p.Active = "users"
	p.Error = errMsg
	a.render(w, "admin_user_form", userFormData{Page: p, Target: target, Others: others,
		ProfileForm: authorProfileFormData{User: target,
			Media: a.avatarMediaOptions(r, actor, target)}}, status)
}

func (a *App) loadTargetUser(w http.ResponseWriter, r *http.Request) (models.User, bool) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	target, err := a.Store.UserByID(r.Context(), id)
	if errors.Is(err, models.ErrPostNotFound) {
		a.NotFound(w, r)
		return target, false
	}
	if err != nil {
		a.serverError(w, "muat pengguna", err)
		return target, false
	}
	// Jumlah artikel untuk peringatan hapus.
	if users, err := a.Store.UsersAdmin(r.Context()); err == nil {
		for _, u := range users {
			if u.ID == target.ID {
				target.PostCount = u.PostCount
			}
		}
	}
	return target, true
}

// EditUserForm halaman edit satu user: profil/role/status, reset
// password, dan hapus user.
func (a *App) EditUserForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	target, ok := a.loadTargetUser(w, r)
	if !ok {
		return
	}
	a.renderUserForm(w, r, target, "", http.StatusOK)
}

// guardLastAdmin menolak perubahan yang membuat tidak ada admin aktif
// tersisa: menurunkan role admin aktif terakhir atau menonaktifkannya.
func (a *App) guardLastAdmin(w http.ResponseWriter, r *http.Request, target models.User, newRole string, newActive bool) bool {
	if target.Role != models.RoleAdmin || !target.IsActive {
		return true
	}
	if newRole == models.RoleAdmin && newActive {
		return true
	}
	admins, err := a.Store.CountActiveAdmins(r.Context())
	if err == nil && admins <= 1 {
		a.renderUserForm(w, r, target,
			"Ini admin aktif terakhir. Angkat admin lain dulu sebelum menurunkan role atau menonaktifkan user ini.",
			http.StatusUnprocessableEntity)
		return false
	}
	return true
}

// UpdateUser menyimpan edit nama/email/bio/role/status aktif.
func (a *App) UpdateUser(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	target, ok := a.loadTargetUser(w, r)
	if !ok {
		return
	}
	updated := target
	updated.DisplayName = strings.TrimSpace(r.FormValue("display_name"))
	updated.Email = strings.TrimSpace(r.FormValue("email"))
	updated.Role = strings.ToLower(strings.TrimSpace(r.FormValue("role")))
	updated.IsActive = r.FormValue("is_active") != ""
	var profileMsg string
	updated, profileMsg = parseAuthorProfileForm(r, updated)
	if profileMsg == "" {
		profileMsg = a.validateAvatarChoice(r, actor, target, updated.AvatarMediaID)
	}
	if profileMsg != "" {
		a.renderUserForm(w, r, updated, profileMsg, http.StatusUnprocessableEntity)
		return
	}
	if msg := validateUserFields("", updated.DisplayName, updated.Email, updated.Role, false); msg != "" {
		a.renderUserForm(w, r, updated, msg, http.StatusUnprocessableEntity)
		return
	}
	if target.ID == actor.ID && (!updated.IsActive || updated.Role != models.RoleAdmin) {
		a.renderUserForm(w, r, target,
			"Tidak bisa menurunkan role atau menonaktifkan akun sendiri. Minta admin lain melakukannya.",
			http.StatusUnprocessableEntity)
		return
	}
	if !a.guardLastAdmin(w, r, target, updated.Role, updated.IsActive) {
		return
	}
	if err := a.Store.UpdateUserAdmin(r.Context(), updated); err != nil {
		a.renderUserForm(w, r, updated, duplicateUserMsg(err), http.StatusUnprocessableEntity)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "user.update", "user", target.ID, target.Username,
		"role: "+target.Role+" -> "+updated.Role+
			", aktif: "+boolLabel(target.IsActive)+" -> "+boolLabel(updated.IsActive)+
			", email: "+updated.Email)
	http.Redirect(w, r, "/admin/users?flash=Pengguna+tersimpan", http.StatusSeeOther)
}

func boolLabel(b bool) string {
	if b {
		return "ya"
	}
	return "tidak"
}

// ResetUserPassword mengganti password user oleh admin; semua sesi
// user itu dihapus store.
func (a *App) ResetUserPassword(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	target, ok := a.loadTargetUser(w, r)
	if !ok {
		return
	}
	password := r.FormValue("password")
	if len(password) < 10 {
		a.renderUserForm(w, r, target, "Password baru minimal 10 karakter.", http.StatusUnprocessableEntity)
		return
	}
	if password != r.FormValue("password_confirm") {
		a.renderUserForm(w, r, target, "Konfirmasi password tidak sama.", http.StatusUnprocessableEntity)
		return
	}
	hash, err := hashPassword(password)
	if err != nil {
		a.serverError(w, "hash password user", err)
		return
	}
	if err := a.Store.SetUserPassword(r.Context(), target.ID, hash); err != nil {
		a.serverError(w, "reset password user", err)
		return
	}
	a.auditCurrent(r, "user.password_reset", "user", target.ID, target.Username,
		"password direset admin, semua sesi user dihapus")
	http.Redirect(w, r, "/admin/users?flash=Password+pengguna+direset", http.StatusSeeOther)
}

// DeleteUser menghapus user dengan pengaman: bukan diri sendiri,
// bukan admin aktif terakhir, artikel dialihkan ke user pilihan.
func (a *App) DeleteUser(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	target, ok := a.loadTargetUser(w, r)
	if !ok {
		return
	}
	if target.ID == actor.ID {
		a.renderUserForm(w, r, target,
			"Tidak bisa menghapus akun sendiri.", http.StatusUnprocessableEntity)
		return
	}
	if !a.guardLastAdmin(w, r, target, models.RoleAuthor, false) {
		return
	}
	reassignTo, _ := strconv.ParseInt(r.FormValue("reassign_to"), 10, 64)
	if target.PostCount > 0 && reassignTo <= 0 {
		a.renderUserForm(w, r, target,
			"User ini masih punya artikel. Pilih user penerima pengalihan artikel dulu.",
			http.StatusUnprocessableEntity)
		return
	}
	moved, err := a.Store.DeleteUser(r.Context(), target.ID, reassignTo)
	if errors.Is(err, models.ErrUserHasPosts) {
		a.renderUserForm(w, r, target,
			"User ini masih punya artikel. Pilih user penerima pengalihan artikel dulu.",
			http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		a.renderUserForm(w, r, target, "Gagal hapus: "+err.Error(), http.StatusUnprocessableEntity)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "user.delete", "user", target.ID, target.Username,
		"role: "+target.Role+", artikel dialihkan: "+strconv.Itoa(moved))
	http.Redirect(w, r, "/admin/users?flash=Pengguna+dihapus", http.StatusSeeOther)
}
