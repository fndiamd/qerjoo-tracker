package main

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"unsafe"

	"gioui.org/app"
	"git.sr.ht/~jackmordaunt/go-toast/v2"
	"git.sr.ht/~jackmordaunt/go-toast/v2/tmpl"
	"git.sr.ht/~jackmordaunt/go-toast/v2/wintoast"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	dwmapi = windows.NewLazySystemDLL("dwmapi.dll")

	pSetWindowPos       = user32.NewProc("SetWindowPos")
	pGetPlacement       = user32.NewProc("GetWindowPlacement")
	pSetPlacement       = user32.NewProc("SetWindowPlacement")
	pShowWindow         = user32.NewProc("ShowWindow")
	pIsIconic           = user32.NewProc("IsIconic")
	pSetForeground      = user32.NewProc("SetForegroundWindow")
	pAllowForeground    = user32.NewProc("AllowSetForegroundWindow")
	pMonitorFromWindow  = user32.NewProc("MonitorFromWindow")
	pGetMonitorInfo     = user32.NewProc("GetMonitorInfoW")
	pGetDpiForWindow    = user32.NewProc("GetDpiForWindow")
	pSetThreadDpi       = user32.NewProc("SetThreadDpiAwarenessContext")
	pPostMessage        = user32.NewProc("PostMessageW")
	pSetWindowAttribute = dwmapi.NewProc("DwmSetWindowAttribute")
)

const (
	swRestore     = 9
	swpNoSize     = 0x1
	swpNoMove     = 0x2
	swpNoActivate = 0x10
	wmClose       = 0x10
)

type placement struct {
	length, flags, show uint32
	minPos, maxPos      [2]int32
	normal              windows.Rect
}

type monitorInfo struct {
	size          uint32
	monitor, work windows.Rect
	flags         uint32
}

// window menjalankan perintah jendela satu per satu di thread sendiri,
// karena menunggu thread jendela dari penggambar layar bisa saling mengunci.
type window struct {
	app    *app.Window
	hwnd   uintptr
	jobs   chan func()
	quit   atomic.Bool
	mini   bool
	locked bool
	toasts bool
	before placement
}

func newWindow(w *app.Window) *window {
	x := &window{app: w, jobs: make(chan func(), 64)}
	ready := make(chan struct{})
	go func() {
		runtime.LockOSThread() // notifikasi Windows terikat pada satu thread
		pSetThreadDpi.Call(^uintptr(3))
		close(ready)
		for f := range x.jobs {
			f()
		}
	}()
	<-ready
	return x
}

func (w *window) do(f func()) { w.jobs <- f }

// attach dipanggil sekali saat jendela Windows sudah ada.
func (w *window) attach(hwnd uintptr) {
	w.do(func() {
		w.hwnd = hwnd
		// Warna bilah judul mengikuti tema: latar, teks, garis tepi (format BGR).
		for attr, c := range map[uintptr]uint32{35: 0xdbe7ec, 36: 0x242a1f, 34: 0xc3d3da} {
			pSetWindowAttribute.Call(hwnd, attr, uintptr(unsafe.Pointer(&c)), 4)
		}
	})
}

func (w *window) pos(after uintptr, x, y, cx, cy int32, flags uintptr) {
	if ok, _, err := pSetWindowPos.Call(w.hwnd, after, uintptr(x), uintptr(y), uintptr(cx), uintptr(cy), flags); ok == 0 {
		log.Printf("posisi jendela: %v", err)
	}
}

// onTop menjaga jendela tetap di atas selama timer mini tampil atau layar terkunci.
func (w *window) onTop() {
	after := ^uintptr(1) // HWND_NOTOPMOST
	if w.mini || w.locked {
		after = ^uintptr(0) // HWND_TOPMOST
	}
	w.pos(after, 0, 0, 0, 0, swpNoSize|swpNoMove|swpNoActivate)
}

func (w *window) front() {
	if v, _, _ := pIsIconic.Call(w.hwnd); v != 0 {
		pShowWindow.Call(w.hwnd, swRestore)
	}
	pSetForeground.Call(w.hwnd)
}

func (w *window) Show() { w.do(w.front) }

// Lock menahan jendela di depan sampai pengguna memilih.
func (w *window) Lock(on bool) {
	w.do(func() {
		w.locked = on
		if on {
			w.front() // dulu: ukuran jendela yang diminimalkan tidak bisa diubah
		}
		w.onTop()
	})
}

// Mini mengecilkan jendela menjadi timer kecil di sudut layar, atau mengembalikannya.
func (w *window) Mini(on bool) {
	w.do(func() {
		if w.mini == on {
			return
		}
		w.mini = on
		if !on {
			pSetPlacement.Call(w.hwnd, uintptr(unsafe.Pointer(&w.before)))
			w.app.Option(app.MinSize(minW, minH))
			w.onTop()
			return
		}
		w.before = placement{length: uint32(unsafe.Sizeof(w.before))}
		pGetPlacement.Call(w.hwnd, uintptr(unsafe.Pointer(&w.before)))
		pShowWindow.Call(w.hwnd, swRestore)
		w.app.Option(app.MinSize(300, 140))
		mon, _, _ := pMonitorFromWindow.Call(w.hwnd, 2)
		mi := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
		pGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
		dpi, _, _ := pGetDpiForWindow.Call(w.hwnd)
		px := func(n int32) int32 { return n * int32(dpi) / 96 }
		cx, cy := px(360), px(220)
		w.pos(^uintptr(0), mi.work.Right-cx-px(24), mi.work.Bottom-cy-px(24), cx, cy, 0)
	})
}

// Quit menutup aplikasi walau sesi masih berjalan. Sesi tetap tersimpan.
func (w *window) Quit() {
	w.quit.Store(true)
	w.do(func() { pPostMessage.Call(w.hwnd, wmClose, 0, 0) })
}

// ---- Notifikasi ----

const toastGUID = "{6D0F2C8E-5B1A-4E57-9C43-7A1E0B94D2F6}"

func (w *window) setupToasts() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Classes\CLSID\`+toastGUID+`\LocalServer32`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.SetStringValue("", `"`+exe+`"`); err != nil {
		return err
	}
	toast.SetActivationCallback(func(string, []toast.UserData) { w.Show() })
	return toast.SetAppData(toast.AppData{AppID: appName, GUID: toastGUID, ActivationExe: exe})
}

func (w *window) Notify(title, body string) {
	w.do(func() {
		if !w.toasts {
			if err := w.setupToasts(); err != nil {
				log.Printf("notifikasi tidak tersedia: %v", err)
				return
			}
			w.toasts = true
		}
		n := toast.Notification{AppID: appName, Title: title, Body: body, ActivationType: toast.Foreground, ActivationArguments: "buka", Duration: toast.Short, Audio: toast.Default}
		var xml bytes.Buffer
		err := tmpl.XMLTemplate.Execute(&xml, &n)
		if err == nil {
			err = wintoast.Push(n.AppID, xml.String())
		}
		if err != nil {
			log.Printf("notifikasi gagal: %v", err)
		}
	})
}

// ---- Satu aplikasi untuk satu folder data ----

// onlyOne mengembalikan false bila aplikasi sudah terbuka, setelah memintanya tampil.
func onlyOne(dir string) (windows.Handle, bool, error) {
	name, err := windows.UTF16PtrFromString(`Local\Qerjoo-` + strings.NewReplacer(`\`, "-", ":", "-", "/", "-").Replace(strings.ToLower(dir)))
	if err != nil {
		return 0, false, err
	}
	h, err := windows.CreateEvent(nil, 0, 0, name)
	if err == windows.ERROR_ALREADY_EXISTS {
		pAllowForeground.Call(^uintptr(0))
		return h, false, windows.SetEvent(h)
	}
	return h, true, err
}

func fail(err error) {
	text, _ := windows.UTF16PtrFromString(fmt.Sprintf("Qerjoo tidak bisa dibuka.\n\n%s.", errText(err)))
	title, _ := windows.UTF16PtrFromString(appName)
	windows.MessageBox(0, text, title, windows.MB_ICONERROR)
	os.Exit(1)
}
