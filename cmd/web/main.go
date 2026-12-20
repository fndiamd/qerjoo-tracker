// Server uji: menjalankan tampilan dan aturan yang sama di browser, dengan jam yang bisa dimajukan.
// Tidak ikut ke dalam aplikasi. Hanya melayani localhost.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"time"

	"qerjoo/core"
)

const bridge = `
const call = (m, a) => fetch("/api/" + m, {method: "POST", body: JSON.stringify(a)}).then(async r => r.ok ? r.json() : Promise.reject(await r.text()));
window.go = {core: {Service: new Proxy({}, {get: (_, m) => (...a) => call(m, a)})}, main: {App: {Mini: async () => {}, Quit: async () => {}}}};
const on = {};
window.runtime = {EventsOn: (n, f) => { on[n] = f; }};
setInterval(async () => { const s = await (await fetch("/signal")).json(); if (s && on.signal) on.signal(s); }, 500);
window.emit = (n, v) => on[n] && on[n](v);
`

func main() {
	addr := flag.String("addr", "127.0.0.1:8765", "alamat")
	db := flag.String("db", filepath.Join(os.TempDir(), "qerjoo-uji.db"), "file data uji")
	start := flag.String("start", "", "jam awal, misalnya 2026-12-23T09:00")
	flag.Parse()
	var offset atomic.Int64
	if *start != "" {
		t, err := time.ParseInLocation("2006-01-02T15:04", *start, time.Local)
		if err != nil {
			log.Fatal(err)
		}
		offset.Store(int64(time.Until(t)))
	}
	svc, err := core.Open(*db, func() time.Time { return time.Now().Add(time.Duration(offset.Load())) })
	if err != nil {
		log.Fatal(err)
	}
	rem := core.NewReminder(svc)
	http.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { api(svc, w, r) })
	http.HandleFunc("/signal", func(w http.ResponseWriter, r *http.Request) {
		sig, _, _ := rem.Check()
		json.NewEncoder(w).Encode(map[core.Signal]string{core.Warn: "warn", core.Expired: "expired"}[sig])
	})
	http.HandleFunc("/maju", func(w http.ResponseWriter, r *http.Request) {
		d, err := time.ParseDuration(r.URL.Query().Get("d"))
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		fmt.Fprint(w, time.Now().Add(time.Duration(offset.Add(int64(d)))).Format(time.DateTime))
	})
	http.HandleFunc("/bridge.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		fmt.Fprint(w, bridge)
	})
	files := http.FileServer(http.Dir("frontend/dist"))
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path != "/" {
			files.ServeHTTP(w, r)
			return
		}
		b, err := os.ReadFile("frontend/dist/index.html")
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, strings.Replace(string(b), `<script src="app.js"`, `<script src="/bridge.js"></script><script src="app.js"`, 1))
	})
	log.Println("http://" + *addr)
	log.Fatal(http.ListenAndServe(*addr, nil))
}

// api memanggil method Service dengan argumen JSON, sama seperti yang dilakukan Wails.
func api(svc *core.Service, w http.ResponseWriter, r *http.Request) {
	m := reflect.ValueOf(svc).MethodByName(strings.TrimPrefix(r.URL.Path, "/api/"))
	var raw []json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil || !m.IsValid() || len(raw) != m.Type().NumIn() {
		http.Error(w, "panggilan tidak valid", 400)
		return
	}
	in := make([]reflect.Value, len(raw))
	for i := range raw {
		v := reflect.New(m.Type().In(i))
		if err := json.Unmarshal(raw[i], v.Interface()); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		in[i] = v.Elem()
	}
	out := m.Call(in)
	if err, _ := out[len(out)-1].Interface().(error); err != nil {
		http.Error(w, err.Error(), 422)
		return
	}
	var v any
	if len(out) > 1 {
		v = out[0].Interface()
	}
	json.NewEncoder(w).Encode(v)
}
