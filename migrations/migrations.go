// Package migrations menampung file migration SQL berversi yang
// di-embed ke binary. Perubahan skema berikutnya WAJIB lewat file
// migration baru (0004_..., dst), bukan edit file lama.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
