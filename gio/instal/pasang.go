//go:build !hapus

package main

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/go-ole/go-ole"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

//go:embed isi/app.gz
var appGz []byte

//go:embed isi/hapus.gz
var removeGz []byte

func main() {
	runtime.LockOSThread()
	dir, err := installDir()
	if err != nil {
		fail(err)
	}
	app := filepath.Join(dir, appExe)
	title, button := "Instal Qerjoo?", "Instal"
	text := "Qerjoo dipasang untuk akun Windows Anda dan bisa dibuka dari menu Start. Tidak perlu izin admin."
	if _, err := os.Stat(app); err == nil {
		title, button = "Perbarui Qerjoo?", "Perbarui"
		text = "Qerjoo sudah terpasang. Versi yang ada akan diganti dengan versi " + version + ". Catatan jam kerja Anda tidak berubah."
	}
	if !quiet && ask(title, text, button, "Batal") != 0 {
		return
	}
	if !waitClosed(app) {
		os.Exit(1)
	}
	if err := install(dir, app); err != nil {
		fail(fmt.Errorf("Qerjoo belum terpasang: %w", err))
	}
	if ask("Qerjoo sudah terpasang", "Buka kapan saja dari menu Start dengan mengetik Qerjoo.", "Buka Qerjoo", "Tutup") == 0 {
		if err := exec.Command(app).Start(); err != nil {
			fail(err)
		}
	}
}

func install(dir, app string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	remove := filepath.Join(dir, removeExe)
	size := int64(0)
	for path, gz := range map[string][]byte{app: appGz, remove: removeGz} {
		n, err := unpack(path, gz)
		if err != nil {
			return err
		}
		size += n
	}
	link, err := shortcut()
	if err != nil {
		return err
	}
	if err := makeLink(link, app, dir); err != nil {
		return fmt.Errorf("pintasan menu Start: %w", err)
	}
	refreshIcons(app, link)
	k, _, err := registry.CreateKey(registry.CURRENT_USER, uninstKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	for n, v := range map[string]string{"DisplayName": name, "DisplayVersion": version, "DisplayIcon": app, "InstallLocation": dir,
		"UninstallString": `"` + remove + `"`, "QuietUninstallString": `"` + remove + `" /S`} {
		err = errors.Join(err, k.SetStringValue(n, v))
	}
	for n, v := range map[string]uint32{"EstimatedSize": uint32(size / 1024), "NoModify": 1, "NoRepair": 1} {
		err = errors.Join(err, k.SetDWordValue(n, v))
	}
	return err
}

// unpack menulis berkas sementara dulu, supaya versi lama tetap utuh bila gagal di tengah jalan.
func unpack(path string, gz []byte) (int64, error) {
	r, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return 0, err
	}
	tmp := path + ".baru"
	f, err := os.Create(tmp)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(f, r)
	if err = errors.Join(err, f.Close()); err == nil {
		err = retry(func() error { return os.Rename(tmp, path) })
	}
	if err != nil {
		os.Remove(tmp)
	}
	return n, err
}

var (
	clsidShellLink  = ole.NewGUID("{00021401-0000-0000-C000-000000000046}")
	iidShellLink    = ole.NewGUID("{000214F9-0000-0000-C000-000000000046}")
	iidPersistFile  = ole.NewGUID("{0000010B-0000-0000-C000-000000000046}")
	errNoShellLinks = errors.New("layanan pintasan Windows tidak tersedia")
)

// call memanggil fungsi ke-i dari sebuah objek COM.
func call(obj unsafe.Pointer, i int, args ...uintptr) error {
	table := *(*unsafe.Pointer)(obj)
	fn := *(*uintptr)(unsafe.Add(table, uintptr(i)*unsafe.Sizeof(uintptr(0))))
	if hr, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(obj)}, args...)...); int32(hr) < 0 {
		return ole.NewError(hr)
	}
	return nil
}

func makeLink(link, target, dir string) error {
	if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); err != nil {
		return err
	}
	defer ole.CoUninitialize()
	unk, err := ole.CreateInstance(clsidShellLink, iidShellLink)
	if err != nil {
		return err
	}
	if unk == nil {
		return errNoShellLinks
	}
	defer unk.Release()
	obj := unsafe.Pointer(unk)
	for i, s := range map[int]string{20: target, 9: dir, 7: "Catat jam kerja, project, dan to-do"} {
		p, err := windows.UTF16PtrFromString(s)
		if err != nil {
			return err
		}
		if err := call(obj, i, uintptr(unsafe.Pointer(p))); err != nil {
			return err
		}
	}
	var file unsafe.Pointer
	if err := call(obj, 0, uintptr(unsafe.Pointer(iidPersistFile)), uintptr(unsafe.Pointer(&file))); err != nil {
		return err
	}
	defer call(file, 2)
	p, err := windows.UTF16PtrFromString(link)
	if err != nil {
		return err
	}
	return call(file, 6, uintptr(unsafe.Pointer(p)), 1)
}
