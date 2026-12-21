// Pemasang Qerjoo. Dengan tag "hapus", kode yang sama menjadi penghapusnya.
package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	name      = "Qerjoo"
	version   = "2.1.0"
	appExe    = "Qerjoo.exe"
	removeExe = "Hapus Qerjoo.exe"
	uninstKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\Qerjoo`
)

// quiet (argumen /S) memasang atau menghapus tanpa bertanya.
var quiet = slices.Contains(os.Args[1:], "/S")

// folder mengembalikan folder Windows milik akun ini. Variabel lingkungan dipakai saat pengujian.
func folder(env string, id *windows.KNOWNFOLDERID) (string, error) {
	if d := os.Getenv(env); d != "" {
		return d, nil
	}
	return windows.KnownFolderPath(id, windows.KF_FLAG_CREATE)
}

func installDir() (string, error) {
	d, err := folder("QERJOO_INSTAL_DIR", windows.FOLDERID_UserProgramFiles)
	return filepath.Join(d, name), err
}

func shortcut() (string, error) {
	d, err := folder("QERJOO_MENU_DIR", windows.FOLDERID_Programs)
	return filepath.Join(d, name+".lnk"), err
}

// busy mengembalikan galat bila program sedang berjalan. Windows menolak menulis ke exe yang sedang dipakai.
func busy(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if os.IsNotExist(err) {
		return nil
	}
	if err == nil {
		f.Close()
	}
	return err
}

// retry mengulang selama 3 detik, karena antivirus bisa memegang berkas baru sesaat.
func retry(do func() error) error {
	err := do()
	for range 30 {
		if err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
		err = do()
	}
	return err
}

// waitClosed meminta pengguna menutup Qerjoo. Hasil false berarti dibatalkan.
func waitClosed(path string) bool {
	for retry(func() error { return busy(path) }) != nil {
		if quiet || ask("Tutup Qerjoo dulu", "Qerjoo masih terbuka. Tutup aplikasinya, lalu tekan Coba lagi.", "Coba lagi", "Batal") != 0 {
			return false
		}
	}
	return true
}

func fail(err error) {
	ask("Tidak berhasil", err.Error(), "Tutup")
	os.Exit(1)
}

var taskDialog = windows.NewLazySystemDLL("comctl32.dll").NewProc("TaskDialogIndirect")

// ask menampilkan dialog Windows dan mengembalikan nomor tombol yang dipilih, atau -1 bila ditutup.
func ask(title, text string, buttons ...string) int {
	if quiet {
		return -1
	}
	var keep []*uint16
	str := func(s string) uint64 {
		p, _ := windows.UTF16PtrFromString(s)
		keep = append(keep, p)
		return uint64(uintptr(unsafe.Pointer(p)))
	}
	le := binary.LittleEndian
	var list []byte
	for i, b := range buttons {
		list = le.AppendUint32(list, uint32(100+i))
		list = le.AppendUint64(list, str(b))
	}
	var module windows.Handle
	windows.GetModuleHandleEx(0, nil, &module)
	// TASKDIALOGCONFIG, 160 byte tanpa celah antarkolom.
	c := le.AppendUint32(nil, 160)
	c = le.AppendUint64(c, 0)
	c = le.AppendUint64(c, uint64(module))
	c = le.AppendUint32(c, 0x8|0x2) // bisa ditutup dengan Escape, ikon dari berkas ini
	c = le.AppendUint32(c, 0)
	c = le.AppendUint64(c, str(name))
	icon, _, _ := loadIcon.Call(uintptr(module), 1, 1, 32, 32, 0)
	c = le.AppendUint64(c, uint64(icon))
	c = le.AppendUint64(c, str(title))
	c = le.AppendUint64(c, str(text))
	c = le.AppendUint32(c, uint32(len(buttons)))
	c = le.AppendUint64(c, uint64(uintptr(unsafe.Pointer(&list[0]))))
	c = le.AppendUint32(c, 100)
	c = append(c, make([]byte, 160-len(c))...)
	var picked int32
	hr, _, _ := taskDialog.Call(uintptr(unsafe.Pointer(&c[0])), uintptr(unsafe.Pointer(&picked)), 0, 0)
	runtime.KeepAlive(keep)
	runtime.KeepAlive(list)
	if hr != 0 || picked < 100 {
		return -1
	}
	return int(picked) - 100
}

var loadIcon = windows.NewLazySystemDLL("user32.dll").NewProc("LoadImageW")

var changeNotify = windows.NewLazySystemDLL("shell32.dll").NewProc("SHChangeNotify")

// refreshIcons memberi tahu Windows bahwa berkas ini berubah, supaya ikon lama tidak terus dipakai.
func refreshIcons(paths ...string) {
	const updateItem, assocChanged, idList, pathW, flush = 0x2000, 0x8000000, 0, 5, 0x1000
	for _, s := range paths {
		if p, err := windows.UTF16PtrFromString(s); err == nil {
			changeNotify.Call(updateItem, pathW|flush, uintptr(unsafe.Pointer(p)), 0)
		}
	}
	changeNotify.Call(assocChanged, idList|flush, 0, 0)
}
