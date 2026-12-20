package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"qerjoo/core"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/logger"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// Nama ini juga tertulis di wails.json dan frontend/dist/index.html.
const appName = "Qerjoo"

//go:embed all:frontend/dist
var assets embed.FS

// App mengurus jendela, notifikasi, dan pengingat. Aturan data ada di core.Service.
type App struct {
	ctx        context.Context
	svc        *core.Service
	quit       atomic.Bool
	mini       atomic.Bool
	w, h, x, y int
}

func dataDir() (string, error) {
	// QERJOO_DIR dipakai untuk mencoba aplikasi tanpa menyentuh data asli.
	if d := os.Getenv("QERJOO_DIR"); d != "" {
		return d, nil
	}
	d, err := os.UserConfigDir()
	return filepath.Join(d, "Qerjoo"), err
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	if err := runtime.InitializeNotifications(ctx); err != nil {
		runtime.LogWarningf(ctx, "notifikasi tidak tersedia: %v", err)
	}
	runtime.OnNotificationResponse(ctx, func(runtime.NotificationResult) { a.show() })
	go a.watch(ctx)
}

func (a *App) show() {
	runtime.WindowUnminimise(a.ctx)
	runtime.WindowShow(a.ctx)
}

// watch memeriksa jam selesai setiap detik, termasuk setelah komputer bangun dari tidur.
func (a *App) watch(ctx context.Context) {
	rem := core.NewReminder(a.svc)
	locked := false
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		sig, s, err := rem.Check()
		if err != nil {
			runtime.LogErrorf(ctx, "pengingat: %v", err)
		}
		if locked && (s == nil || time.Now().Unix() < s.PlannedEnd) {
			locked = false
			runtime.WindowSetAlwaysOnTop(ctx, a.mini.Load())
		}
		switch sig {
		case core.Warn:
			a.notify("Sesi hampir berakhir", "Selesai jam "+clock(s.PlannedEnd)+". Simpan pekerjaan Anda atau tambah jam.")
			runtime.EventsEmit(ctx, "signal", "warn")
		case core.Expired:
			locked = true
			a.show() // dulu: ukuran jendela yang diminimalkan tidak bisa diubah
			a.Mini(false)
			runtime.WindowSetAlwaysOnTop(ctx, true)
			a.notify("Jam kerja habis", "Pilih clock-out atau tambah jam untuk melanjutkan.")
			runtime.EventsEmit(ctx, "signal", "expired")
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func clock(t int64) string { return time.Unix(t, 0).Format("15.04") }

func (a *App) notify(title, body string) {
	if err := runtime.SendNotification(a.ctx, runtime.NotificationOptions{ID: "sesi", Title: title, Body: body}); err != nil {
		runtime.LogWarningf(a.ctx, "notifikasi gagal: %v", err)
	}
}

// Mini mengecilkan jendela menjadi timer kecil yang selalu di atas, atau mengembalikannya.
func (a *App) Mini(on bool) {
	if a.mini.Swap(on) == on {
		return
	}
	if !on {
		runtime.WindowSetAlwaysOnTop(a.ctx, false)
		runtime.WindowSetMinSize(a.ctx, minW, minH)
		runtime.WindowSetSize(a.ctx, a.w, a.h)
		runtime.WindowSetPosition(a.ctx, a.x, a.y)
		return
	}
	const w, h = 360, 220
	runtime.WindowUnmaximise(a.ctx)
	a.w, a.h = runtime.WindowGetSize(a.ctx)
	a.x, a.y = runtime.WindowGetPosition(a.ctx)
	runtime.WindowSetMinSize(a.ctx, w, h)
	runtime.WindowSetSize(a.ctx, w, h)
	runtime.WindowSetAlwaysOnTop(a.ctx, true)
	screens, err := runtime.ScreenGetAll(a.ctx)
	if err != nil {
		return
	}
	for _, s := range screens {
		if s.IsCurrent {
			runtime.WindowSetPosition(a.ctx, s.Size.Width-w-24, s.Size.Height-h-72)
		}
	}
}

// Quit menutup aplikasi walau sesi masih berjalan. Sesi tetap tersimpan.
func (a *App) Quit() {
	a.quit.Store(true)
	runtime.Quit(a.ctx)
}

func (a *App) beforeClose(ctx context.Context) bool {
	if a.quit.Load() {
		return false
	}
	st, err := a.svc.State()
	if err != nil || st.Active == nil {
		return false
	}
	a.show()
	a.Mini(false)
	runtime.EventsEmit(ctx, "closing")
	return true
}

const minW, minH = 1024, 680

func main() {
	dir, err := dataDir()
	if err != nil {
		log.Fatal(err)
	}
	svc, err := core.Open(filepath.Join(dir, "data.db"), time.Now)
	if err != nil {
		log.Fatal(err)
	}
	defer core.Close(svc)
	dist, err := fs.Sub(assets, "frontend/dist")
	if err != nil {
		log.Fatal(err)
	}
	app := &App{svc: svc}
	err = wails.Run(&options.App{
		Title: appName, Width: 1280, Height: 840, MinWidth: minW, MinHeight: minH,
		BackgroundColour:   &options.RGBA{R: 246, G: 243, B: 236, A: 255},
		AssetServer:        &assetserver.Options{Assets: dist},
		LogLevelProduction: logger.WARNING,
		OnStartup:          app.startup,
		OnBeforeClose:      app.beforeClose,
		OnShutdown:         func(ctx context.Context) { runtime.CleanupNotifications(ctx) },
		Bind:               []any{app, svc},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               "qerjoo-" + strings.NewReplacer("\\", "-", ":", "-").Replace(dir), // nama mutex tidak boleh memuat "\\"
			OnSecondInstanceLaunch: func(options.SecondInstanceData) { app.show() },
		},
		Windows: &windows.Options{
			Theme:               windows.Light,
			WebviewUserDataPath: filepath.Join(dir, "webview"),
			CustomTheme: &windows.ThemeSettings{
				LightModeTitleBar: windows.RGB(236, 231, 219), LightModeTitleText: windows.RGB(31, 42, 36), LightModeBorder: windows.RGB(218, 211, 195),
				LightModeTitleBarInactive: windows.RGB(236, 231, 219), LightModeTitleTextInactive: windows.RGB(86, 94, 85), LightModeBorderInactive: windows.RGB(218, 211, 195),
			},
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}
