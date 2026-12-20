// Qerjoo mencatat jam kerja per workspace, project, to-do, dan pekerjaan adhoc.
package main

import (
	"log"
	"os"
	"path/filepath"
	"time"

	"qerjoo/core"

	"gioui.org/app"
	"gioui.org/op"
	"golang.org/x/sys/windows"
)

const appName = "Qerjoo"

const minW, minH = 1024, 680

func dataDir() (string, error) {
	// QERJOO_DIR dipakai untuk mencoba aplikasi tanpa menyentuh data asli.
	if d := os.Getenv("QERJOO_DIR"); d != "" {
		return d, nil
	}
	d, err := os.UserConfigDir()
	return filepath.Join(d, "Qerjoo"), err
}

// logFile menulis catatan masalah ke folder data. Berkasnya baru dibuat saat ada masalah.
type logFile string

func (l logFile) Write(b []byte) (int, error) {
	f, err := os.OpenFile(string(l), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	return f.Write(b)
}

// watch memeriksa jam selesai setiap detik, termasuk setelah komputer bangun dari tidur.
func watch(svc *core.Service, win *window, tell func(core.Signal)) {
	rem, locked := core.NewReminder(svc), false
	for {
		sig, s, err := rem.Check()
		if err != nil {
			log.Printf("pengingat: %v", err)
		}
		if err == nil && locked && (s == nil || time.Now().Unix() < s.PlannedEnd) {
			locked = false
			win.Lock(false)
		}
		switch sig {
		case core.Warn:
			win.Notify("Sesi hampir berakhir", "Selesai jam "+clock(s.PlannedEnd)+". Simpan pekerjaan Anda atau tambah jam.")
			tell(sig)
		case core.Expired:
			locked = true
			win.Lock(true)
			win.Notify("Jam kerja habis", "Pilih clock-out atau tambah jam untuk melanjutkan.")
			tell(sig)
		}
		time.Sleep(time.Second)
	}
}

func loop(svc *core.Service, again windows.Handle) error {
	w := new(app.Window)
	w.Option(app.Title(appName), app.Size(1280, 840), app.MinSize(minW, minH))
	win := newWindow(w)
	u, err := newUI(svc, win, time.Now)
	if err != nil {
		return err
	}
	signals := make(chan core.Signal, 16)
	var ops op.Ops
	started := false
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			return e.Err
		case app.Win32ViewEvent:
			if e.HWND == 0 || started {
				continue
			}
			started = true
			win.attach(e.HWND)
			go watch(svc, win, func(s core.Signal) { signals <- s; w.Invalidate() })
			go func() {
				for {
					if _, err := windows.WaitForSingleObject(again, windows.INFINITE); err != nil {
						return
					}
					win.Show()
				}
			}()
		case *app.ClosingEvent:
			if !win.quit.Load() && u.closing() {
				e.Abort()
				win.Show()
				w.Invalidate()
			}
		case app.FrameEvent:
			for len(signals) > 0 {
				u.signal(<-signals)
			}
			gtx := app.NewContext(&ops, e)
			u.frame(gtx)
			e.Frame(gtx.Ops)
			if u.todo != nil {
				u.run()
				w.Invalidate()
			}
		}
	}
}

func main() {
	dir, err := dataDir()
	if err != nil {
		fail(err)
	}
	log.SetOutput(logFile(filepath.Join(dir, "qerjoo.log")))
	again, first, err := onlyOne(dir)
	if err != nil {
		fail(err)
	}
	if !first {
		return
	}
	svc, err := core.Open(filepath.Join(dir, "data.db"), time.Now)
	if err != nil {
		fail(err)
	}
	go func() {
		err := loop(svc, again)
		core.Close(svc)
		if err != nil {
			fail(err)
		}
		os.Exit(0)
	}()
	app.Main()
}
