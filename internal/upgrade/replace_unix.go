//go:build !windows

package upgrade

import (
	"os"
	"syscall"
)

// renameOver di Unix: rename temp menimpa executable yang sedang
// berjalan secara atomik; proses lama tetap memakai inode lama
// sampai exec berikutnya.
func renameOver(tmpName, exePath string) error {
	return os.Rename(tmpName, exePath)
}

// Restart mengeksekusi ulang binary di exePath menggantikan proses
// ini (PID sama, argumen dan environment sama). Hanya kembali bila
// exec gagal.
func Restart(exePath string) error {
	argv := append([]string{exePath}, os.Args[1:]...)
	return syscall.Exec(exePath, argv, os.Environ())
}
