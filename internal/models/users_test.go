package models

import "testing"

func TestValidDanNormalizeRole(t *testing.T) {
	for _, role := range []string{RoleAdmin, RoleEditor, RoleAuthor} {
		if !ValidRole(role) {
			t.Errorf("ValidRole(%q) = false, mau true", role)
		}
		if got := NormalizeRole(role); got != role {
			t.Errorf("NormalizeRole(%q) = %q", role, got)
		}
	}
	for _, role := range []string{"", "superadmin", "ADMIN", "contributor"} {
		if ValidRole(role) {
			t.Errorf("ValidRole(%q) = true, mau false", role)
		}
		if got := NormalizeRole(role); got != RoleAuthor {
			t.Errorf("NormalizeRole(%q) = %q, mau author (paling rendah)", role, got)
		}
	}
}

func TestUserRoleLabel(t *testing.T) {
	cases := map[string]string{
		RoleAdmin:  "Admin",
		RoleEditor: "Editor",
		RoleAuthor: "Author",
		"asing":    "Author",
	}
	for role, want := range cases {
		if got := (User{Role: role}).RoleLabel(); got != want {
			t.Errorf("RoleLabel(%q) = %q, mau %q", role, got, want)
		}
	}
}
