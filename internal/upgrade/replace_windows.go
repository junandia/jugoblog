//go:build windows

package upgrade

import (
	"fmt"
	"os"
	"os/exec"
)

// renameOver di Windows: executable yang sedang berjalan tidak bisa
// ditimpa, jadi binary lama di-rename ke <exe>.old dulu, lalu binary
// baru dipindah ke tempatnya. Bila langkah kedua gagal, binary lama
// dikembalikan. File .old dibersihkan pada start berikutnya yang
// sehat (atau manual oleh operator; lihat dokumentasi).
func renameOver(tmpName, exePath string) error {
	oldPath := exePath + ".old"
	_ = os.Remove(oldPath) // sisa upgrade sebelumnya, mungkin masih terkunci
	if err := os.Rename(exePath, oldPath); err != nil {
		return fmt.Errorf("rename binary lama ke .old: %w", err)
	}
	if err := os.Rename(tmpName, exePath); err != nil {
		// Kembalikan binary lama agar situs tidak kehilangan executable.
		_ = os.Rename(oldPath, exePath)
		return fmt.Errorf("pasang binary baru: %w", err)
	}
	return nil
}

// Restart di Windows tidak punya exec: spawn proses baru dengan
// argumen/environment sama, lalu proses lama keluar. Catatan: bila
// JuGoBlog jalan di bawah service manager (NSSM/Task Scheduler),
// proses baru adalah anak proses lama, bukan service itu sendiri —
// service manager bisa menganggap service berhenti. Lihat
// dokumentasi instalasi bagian keterbatasan Windows.
func Restart(exePath string) error {
	cmd := exec.Command(exePath, os.Args[1:]...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	cmd.Env = os.Environ()
	if err := cmd.Start(); err != nil {
		return err
	}
	os.Exit(0)
	return nil
}
