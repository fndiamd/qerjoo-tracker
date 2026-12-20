//go:build hapus

package main

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows/registry"
)

const toastGUID = "{6D0F2C8E-5B1A-4E57-9C43-7A1E0B94D2F6}" // sama dengan win.go

func main() {
	dir, err := installDir()
	if err != nil {
		fail(err)
	}
	// Program tidak bisa menghapus dirinya sendiri, jadi pekerjaan diteruskan oleh salinan di folder sementara.
	if os.Getenv("QERJOO_LANJUT") == "" {
		if !quiet && ask("Hapus Qerjoo?", "Aplikasi dihapus dari komputer ini. Catatan jam kerja Anda tetap disimpan dan muncul lagi bila Qerjoo dipasang kembali.", "Hapus", "Batal") != 0 {
			return
		}
		if !waitClosed(filepath.Join(dir, appExe)) {
			os.Exit(1)
		}
		if err := handOver(); err != nil {
			fail(err)
		}
		return
	}
	if err := remove(dir); err != nil {
		fail(err)
	}
	ask("Qerjoo sudah dihapus", "Catatan jam kerja Anda tetap tersimpan di komputer ini.", "Tutup")
}

func handOver() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	b, err := os.ReadFile(self)
	if err != nil {
		return err
	}
	tmp := filepath.Join(os.TempDir(), "hapus-qerjoo.exe")
	if err := os.WriteFile(tmp, b, 0o700); err != nil {
		return err
	}
	c := exec.Command(tmp, os.Args[1:]...)
	c.Dir = os.TempDir()
	c.Env = append(os.Environ(), "QERJOO_LANJUT=1")
	return c.Start()
}

// remove hanya menghapus berkas yang dipasang. Folder dihapus bila sudah kosong.
func remove(dir string) error {
	link, err := shortcut()
	if err != nil {
		return err
	}
	for _, p := range []string{filepath.Join(dir, appExe), filepath.Join(dir, removeExe), link} {
		for range 50 { // penghapus di folder aplikasi mungkin belum selesai menutup
			if err = os.Remove(p); err == nil || errors.Is(err, fs.ErrNotExist) {
				err = nil
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if err != nil {
			return err
		}
	}
	os.Remove(dir)
	for _, k := range []string{uninstKey, `Software\Classes\AppUserModelId\` + name, `Software\Classes\CLSID\` + toastGUID + `\LocalServer32`, `Software\Classes\CLSID\` + toastGUID} {
		if err := registry.DeleteKey(registry.CURRENT_USER, k); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}
