package main

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qerjoo/core"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

// rig menjalankan seluruh aplikasi tanpa jendela: klik, ketikan, dan jam buatan.
type rig struct {
	*testing.T
	u    *ui
	svc  *core.Service
	r    input.Router
	ops  op.Ops
	size image.Point
	gpu  *headless.Window
	now  time.Time
	out  string
	mini bool
	quit bool
}

func (r *rig) Mini(on bool) { r.mini = on }
func (r *rig) Quit()        { r.quit = true }

func newRig(t *testing.T, w, h int) *rig {
	r := &rig{T: t, size: image.Pt(w, h), now: time.Date(2026, 12, 21, 9, 0, 0, 0, time.Local), out: os.Getenv("QERJOO_OUT")}
	clock := func() time.Time { return r.now }
	svc, err := core.Open(filepath.Join(t.TempDir(), "data.db"), clock)
	r.must(err)
	t.Cleanup(func() { core.Close(svc) })
	r.svc = svc
	r.u, err = newUI(svc, r, clock)
	r.must(err)
	if r.out != "" {
		r.gpu, err = headless.NewWindow(w, h)
		r.must(err)
		t.Cleanup(r.gpu.Release)
	}
	r.settle()
	return r
}

func (r *rig) must(err error) {
	r.Helper()
	if err != nil {
		r.Fatal(err)
	}
}

func (r *rig) settle() {
	for range 5 {
		r.ops.Reset()
		r.u.frame(layout.Context{Constraints: layout.Exact(r.size), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Now: r.now, Source: r.r.Source(), Ops: &r.ops})
		r.r.Frame(&r.ops)
		if r.u.todo != nil {
			r.u.run()
		}
	}
}

func (r *rig) pass(d time.Duration) { r.now = r.now.Add(d); r.settle() }

func (r *rig) shot(name string) {
	r.Helper()
	if r.gpu == nil {
		return
	}
	r.must(r.gpu.Frame(&r.ops))
	img := image.NewRGBA(image.Rectangle{Max: r.size})
	r.must(r.gpu.Screenshot(img))
	f, err := os.Create(filepath.Join(r.out, name+".png"))
	r.must(err)
	r.must(png.Encode(f, img))
	r.must(f.Close())
}

// find mencari elemen bernama name; yang digambar terakhir berada paling atas.
func (r *rig) find(name string) (image.Rectangle, bool) {
	var at image.Rectangle
	ok := false
	for _, n := range r.r.AppendSemantics(nil) {
		// Teks biasa tidak punya batas yang jelas, jadi hanya elemen di dalam layar yang dihitung.
		if n.Desc.Label == name && n.Desc.Bounds.In(image.Rectangle{Max: r.size}) {
			at, ok = n.Desc.Bounds, true
		}
	}
	return at, ok
}

func (r *rig) at(name string) f32.Point {
	r.Helper()
	b, ok := r.find(name)
	if !ok {
		var all []string
		for _, n := range r.r.AppendSemantics(nil) {
			all = append(all, n.Desc.Label)
		}
		r.Fatalf("%q tidak ada di layar. Yang ada: %s. Dialog: %v", name, strings.Join(all, " | "), r.u.dlg != nil)
	}
	return layout.FPt(b.Min.Add(b.Max).Div(2))
}

func (r *rig) mouse(k pointer.Kind, p f32.Point, b pointer.Buttons) {
	r.r.Queue(pointer.Event{Kind: k, Position: p, Buttons: b, Source: pointer.Mouse, Time: time.Duration(r.now.UnixNano())})
	r.settle()
}

func (r *rig) tap(p f32.Point) {
	r.mouse(pointer.Press, p, pointer.ButtonPrimary)
	r.mouse(pointer.Release, p, 0)
}

func (r *rig) click(names ...string) {
	r.Helper()
	for _, n := range names {
		r.tap(r.at(n))
	}
}

func (r *rig) key(n key.Name, m key.Modifiers) {
	if n == key.NameTab {
		r.r.MoveFocus(key.FocusForward) // di aplikasi, jendela Gio yang menangani Tab
		r.settle()
		return
	}
	r.r.Queue(key.Event{Name: n, Modifiers: m, State: key.Press}, key.Event{Name: n, Modifiers: m, State: key.Release})
	r.settle()
}

// type mengisi isian: klik, pilih semua, lalu ketik.
func (r *rig) fill(name, v string) {
	r.Helper()
	r.click(name)
	r.key("A", key.ModShortcut)
	r.r.Queue(key.EditEvent{Range: key.Range{Start: 0, End: len([]rune(r.u.val(name)))}, Text: v})
	r.settle()
	if got := r.u.val(name); got != v {
		r.Fatalf("isian %s berisi %q, seharusnya %q", name, got, v)
	}
}

func (r *rig) want(ok bool, f string, a ...any) {
	r.Helper()
	if !ok {
		r.Errorf(f, a...)
	}
}

func (r *rig) taskBy(title string) core.Task {
	r.Helper()
	for _, t := range r.u.st.Tasks {
		if t.Title == title {
			return t
		}
	}
	r.Fatalf("tugas %q tidak ada", title)
	return core.Task{}
}

func TestAlurLengkap(t *testing.T) {
	r := newRig(t, 1280, 840)
	u := r.u
	r.shot("01-kosong")
	for i, n := range nav {
		r.key(key.Name(fmt.Sprint(i+1)), key.ModCtrl)
		r.want(u.view.name == n[0], "Ctrl+%d membuka %s", i+1, u.view.name)
		r.shot("02-kosong-" + n[0])
	}

	// Workspace: pesan salah, lalu simpan dengan Enter.
	r.key("1", key.ModCtrl)
	r.click("Tambah workspace pertama", "Simpan workspace")
	r.want(u.dlg != nil && u.dlg.err != "", "nama kosong harus ditolak")
	r.shot("03-workspace-salah")
	r.fill("d/name", "Instansi A")
	r.fill("d/target", "16")
	r.key(key.NameReturn, 0)
	r.want(u.dlg == nil && len(u.st.Workspaces) == 1 && u.st.Workspaces[0].TargetMin == 960, "workspace tidak tersimpan: %+v", u.st.Workspaces)
	r.click("Tambah workspace")
	r.fill("d/name", "Klien B")
	r.click("1 jam", "Simpan workspace")
	r.want(len(u.st.Workspaces) == 2 && u.st.Workspaces[1].DefaultMin == 60, "workspace kedua: %+v", u.st.Workspaces)
	r.click("Tambah workspace")
	r.key(key.NameEscape, 0)
	r.want(u.dlg == nil, "Escape harus menutup dialog biasa")
	r.shot("04-clockin")

	// Project dengan 10 milestone.
	r.click("Project", "Buat project pertama")
	r.fill("pf/name", "Project A")
	for i := range 10 {
		r.fill(msKey("n", i), fmt.Sprintf("Tahap %d", i+1))
		if i == 5 {
			r.shot("05-project-form")
		}
	}
	r.fill(msKey("w", 0), "15")
	r.click("Simpan project")
	r.want(u.view.name == "projectForm" && u.fErr != "", "bobot 105%% harus ditolak")
	r.shot("06-bobot-salah")
	r.click("Bagi rata bobot", msKey("d", 0))
	r.want(u.pop == msKey("d", 0), "kalender tidak terbuka")
	r.shot("07-kalender")
	r.key(key.NameRightArrow, 0)
	r.key(key.NameReturn, 0)
	r.want(u.form.Milestones[0].Due == "2026-12-22" && u.pop == "", "tanggal %q, pilihan %q", u.form.Milestones[0].Due, u.pop)
	r.click("Simpan project")
	r.want(u.view.name == "project" && len(u.st.Projects) == 1 && u.st.Projects[0].Progress == 0, "project tidak tersimpan: %s", u.fErr)
	pid := u.st.Projects[0].ID

	// Kanban: kartu baru, pindah dengan menggeser.
	r.click("Buka Kanban", "Tambah kartu pertama")
	r.fill("d/title", "Rancang halaman depan")
	r.fill("d/est", "1,5")
	r.shot("08-kartu-baru")
	r.click("Simpan kartu")
	card := r.taskBy("Rancang halaman depan")
	r.want(card.Stage == "plan" && card.EstMin == 90 && card.MilestoneID == u.st.Projects[0].Milestones[0].ID, "kartu: %+v", card)
	from := r.at(card.Title)
	r.mouse(pointer.Press, from, pointer.ButtonPrimary)
	for i := 1; i <= 8; i++ {
		r.mouse(pointer.Move, from.Add(f32.Pt(float32(i*32), float32(i*8))), pointer.ButtonPrimary)
	}
	r.shot("09-kartu-digeser")
	r.mouse(pointer.Release, from.Add(f32.Pt(256, 64)), 0)
	r.want(r.taskBy(card.Title).Stage == "doing" && u.dlg == nil, "tahap %s, dialog %v", r.taskBy(card.Title).Stage, u.dlg != nil)
	r.click(card.Title)
	r.want(u.dlg != nil, "klik kartu harus membuka detail")
	for _, s := range []string{"Sketsa", "Bahan"} {
		r.fill("d/step", s)
		r.key(key.NameReturn, 0)
	}
	r.click("Sketsa")
	r.want(len(r.taskBy(card.Title).Steps) == 2 && r.taskBy(card.Title).Steps[0].Done, "langkah: %+v", r.taskBy(card.Title).Steps)
	r.shot("10-detail-kartu")
	r.click("d/stage")
	r.shot("11-pilihan")
	r.key(key.NameEscape, 0)
	r.want(u.pop == "" && u.dlg != nil, "Escape pertama hanya menutup pilihan")
	r.click("Tutup")

	// To-do.
	r.key("4", key.ModCtrl)
	r.fill("todo/title", "Kirim laporan")
	r.key(key.NameReturn, 0)
	r.want(r.taskBy("Kirim laporan").Due == "2026-12-21", "tenggat bawaan harus hari ini")
	r.click("todo/ws")
	r.key(key.NameDownArrow, 0)
	r.key(key.NameReturn, 0)
	r.want(u.todoWs == u.st.Workspaces[1].ID, "panah dan Enter harus memilih workspace kedua")
	r.fill("todo/title", "Telepon klien")
	r.click("Tambah to-do", "Tandai Telepon klien selesai")
	r.want(r.taskBy("Telepon klien").Stage == "done", "to-do harus selesai")
	r.shot("12-todo")

	// Clock-in.
	r.key("1", key.ModCtrl)
	r.fill("ci/end", "99")
	r.shot("13-jam-salah")
	r.want(strings.Contains(fmt.Sprint(r.find("Clock-in")), "false"), "jam salah harus mematikan tombol")
	r.fill("ci/end", "12.00")
	r.click("Clock-in sampai 12.00")
	r.want(u.st.Active != nil && u.st.Active.PlannedEnd-u.st.Active.Start == 3*3600, "sesi: %+v", u.st.Active)
	r.pass(20 * time.Minute)
	r.click("Mulai")
	r.want(u.st.Active.TaskID != 0, "Mulai harus menjalankan timer")
	r.pass(40 * time.Minute)
	r.fill("t/adhoc", "Perbaiki banner")
	r.key(key.NameReturn, 0)
	r.want(u.onTask(r.taskBy("Perbaiki banner").ID), "adhoc harus langsung berjalan")
	r.pass(30 * time.Minute)
	r.shot("14-berjalan")
	for _, n := range []string{"2", "3", "4", "5", "6"} {
		r.key(key.Name(n), key.ModCtrl)
		r.shot("15-isi-" + u.view.name)
	}
	r.click("Bulan")
	r.shot("16-rekap-bulan")
	r.click("Sebelumnya")
	r.want(u.recap.data.Total == 0, "bulan lalu harus kosong")
	r.shot("17-rekap-kosong")

	// Timer mini.
	r.key("1", key.ModCtrl)
	r.click("Timer mini")
	r.want(r.mini && u.mini, "timer mini")
	was := r.size
	r.size = image.Pt(344, 181)
	r.settle()
	if r.gpu != nil {
		big := r.gpu
		r.gpu, _ = headless.NewWindow(344, 181)
		r.shot("18-mini")
		r.gpu.Release()
		r.gpu = big
	}
	r.click("Buka aplikasi")
	r.size = was
	r.settle()
	r.want(!r.mini, "timer mini harus kembali")

	// Peringatan, tambah jam.
	r.now = time.Date(2026, 12, 21, 11, 50, 0, 0, time.Local)
	u.signal(core.Warn)
	r.settle()
	r.shot("19-peringatan")
	r.click("Tambah jam", "30 menit")
	r.shot("20-tambah-jam")
	r.click("Tambah 30 menit, sampai 12.30")
	r.want(clock(u.st.Active.PlannedEnd) == "12.30" && !u.warn, "selesai %s, peringatan %v", clock(u.st.Active.PlannedEnd), u.warn)

	// Tutup jendela saat sesi berjalan.
	r.want(u.closing(), "sesi berjalan harus menahan penutupan")
	r.settle()
	r.shot("21-tutup")
	r.click("Batal")

	// Jam habis: terkunci.
	r.now = time.Date(2026, 12, 21, 12, 30, 1, 0, time.Local)
	r.settle()
	r.want(u.lock == "fresh", "kunci %q", u.lock)
	r.shot("22-terkunci")
	r.key(key.NameEscape, 0)
	r.key("3", key.ModCtrl)
	b, _ := r.find("Kanban")
	r.tap(layout.FPt(b.Min.Add(b.Max).Div(2)))
	r.want(u.dlg != nil && u.view.name == "today", "kunci tidak boleh bisa dilewati")
	r.want(u.closing() && u.lock == "fresh", "menutup jendela tidak boleh melewati kunci")
	r.click("Clock-out jam 12.30")
	r.want(u.lock == "summary", "ringkasan %q", u.lock)
	r.key(key.NameEscape, 0)
	r.want(u.dlg != nil, "ringkasan saat jam habis tidak bisa ditutup")
	r.click("Kembali")
	r.want(u.lock == "fresh", "kembali ke kunci, dapat %q", u.lock)
	r.click("Tambah 1 jam, sampai 13.30")
	r.want(u.dlg == nil && clock(u.st.Active.PlannedEnd) == "13.30", "tambah jam dari kunci")

	// Lewat dari jam selesai.
	r.now = time.Date(2026, 12, 21, 13, 50, 0, 0, time.Local)
	r.settle()
	r.want(u.lock == "late", "kunci %q", u.lock)
	r.shot("23-lewat")
	r.click("Ya, saya bekerja sampai 13.50", "Lanjut clock-out")
	r.fill("d/note", "Menunggu masukan")
	r.click("Tandai Perbaiki banner selesai")
	r.shot("24-ringkasan")
	r.click("Simpan dan clock-out")
	r.want(u.st.Active == nil && u.dlg == nil && u.st.Last != nil, "clock-out")
	r.want(u.st.Last.End-u.st.Last.Start == 4*3600+50*60 && u.st.Last.Note == "Menunggu masukan", "sesi terakhir: %+v", u.st.Last)
	r.want(r.taskBy("Perbaiki banner").Stage == "done", "tugas yang dicentang harus selesai")
	r.shot("25-selesai")
	r.click("Clock-in lagi")
	r.shot("26-lagi")

	// Milestone menaikkan persentase hanya saat selesai.
	u.open("project", pid)
	r.settle()
	r.click("Tandai milestone 1 selesai")
	r.want(u.st.Projects[0].Progress == 0, "belum boleh naik sebelum dikonfirmasi")
	r.shot("27-milestone")
	r.click("Tandai selesai")
	r.want(u.st.Projects[0].Progress == 10, "progres %d", u.st.Projects[0].Progress)
	r.shot("28-project")
	r.click("Ubah project")
	r.shot("29-ubah-project")
	r.click("Hapus milestone 10", "Simpan perubahan")
	r.want(len(u.st.Projects[0].Milestones) == 9, "jumlah milestone %d", len(u.st.Projects[0].Milestones))

	// Adhoc menjadi kartu, hapus, arsip.
	r.key("5", key.ModCtrl)
	r.shot("30-adhoc")
	r.click("Jadikan kartu", "Simpan kartu")
	r.key("3", key.ModCtrl)
	r.shot("31-kanban")
	r.click("Rancang halaman depan", "Hapus")
	r.shot("32-hapus")
	r.click("Hapus tugas")
	r.want(len(u.st.Tasks) == 4, "jumlah tugas %d", len(u.st.Tasks))
	r.click("Ubah Klien B", "Arsipkan", "Arsipkan")
	r.want(len(u.openWs()) == 1, "workspace harus terarsip")
	r.key("6", key.ModCtrl)
	r.shot("33-rekap")
}

// Project berjalan: tanpa milestone, kartu dengan jenis, dan project milestone yang diubah menjadi berjalan.
func TestProjectBerjalan(t *testing.T) {
	r := newRig(t, 1280, 840)
	u := r.u
	ws, err := r.svc.SaveWorkspace(core.Workspace{Name: "Klien A", DefaultMin: 180})
	r.must(err)
	r.must(u.reload())
	u.open("projects", 0)
	r.settle()
	r.click("Buat project pertama")
	r.fill("pf/name", "Maintenance Web")
	r.click("Project berjalan")
	r.want(u.form.Ongoing, "pilihan project berjalan tidak aktif")
	r.shot("60-form-berjalan")
	r.click("Simpan project")
	r.want(u.view.name == "project" && len(u.st.Projects) == 1 && u.st.Projects[0].Ongoing && len(u.st.Projects[0].Milestones) == 0, "project berjalan tidak tersimpan: %s", u.fErr)
	r.shot("61-project-berjalan-kosong")

	r.click("Tambah kartu pertama")
	_, hasMs := r.find("d/ms")
	r.want(!hasMs, "project berjalan tidak boleh menampilkan pilihan milestone")
	r.fill("d/title", "Perbaiki login gagal")
	r.click("d/label", "Bug")
	r.shot("62-kartu-bug")
	r.click("Simpan kartu")
	card := r.taskBy("Perbaiki login gagal")
	r.want(card.Label == "bug" && card.MilestoneID == 0 && card.WsID == ws, "kartu: %+v", card)
	r.click("Tambah kartu")
	r.fill("d/title", "Ekspor laporan ke Excel")
	r.click("d/label", "Fitur", "Simpan kartu")
	r.want(r.taskBy("Ekspor laporan ke Excel").Label == "feature", "jenis fitur tidak tersimpan")
	r.must(r.svc.SetStage(card.ID, "done"))
	r.must(u.reload())
	r.settle()
	r.shot("63-project-berjalan")
	r.click("Buka Kanban")
	r.shot("64-kanban-berjalan")
	u.open("projects", 0)
	r.settle()
	r.shot("65-daftar-project")

	// Project dengan milestone diubah menjadi berjalan: milestone hilang setelah dikonfirmasi, kartu tetap.
	p := core.Project{WsID: ws, Name: "Aplikasi Lama"}
	for range 5 {
		p.Milestones = append(p.Milestones, core.Milestone{Name: "Tahap", Weight: 20})
	}
	pid, err := r.svc.SaveProject(p)
	r.must(err)
	r.must(u.reload())
	_, err = r.svc.SaveTask(core.Task{Kind: "card", ProjectID: pid, MilestoneID: u.project(pid).Milestones[0].ID, Title: "Kartu lama"})
	r.must(err)
	r.must(u.reload())
	u.open("project", pid)
	r.settle()
	r.click("Ubah project", "Project berjalan")
	r.shot("66-ubah-jadi-berjalan")
	r.click("Simpan perubahan")
	r.want(u.dlg != nil && len(u.project(pid).Milestones) == 5, "harus minta konfirmasi dulu")
	r.click("Hapus milestone")
	q := u.project(pid)
	r.want(q != nil && q.Ongoing && len(q.Milestones) == 0 && u.view.name == "project", "project: %+v", q)
	r.want(r.taskBy("Kartu lama").MilestoneID == 0, "kartu lama harus tetap ada tanpa milestone")
	// Kembali ke milestone: form menyiapkan 10 milestone.
	r.click("Ubah project", "Dengan milestone")
	r.want(!u.form.Ongoing && len(u.form.Milestones) == 10, "form milestone: %+v", u.form)
}

// Semua tombol harus bisa dicapai dengan Tab dan dijalankan dengan keyboard.
func TestKeyboard(t *testing.T) {
	r := newRig(t, 1024, 680)
	seen := false
	for range 12 {
		r.key(key.NameTab, 0)
		if c := r.u.clicks["firstWs"]; c != nil && r.r.Source().Focused(c) {
			seen = true
			break
		}
	}
	r.want(seen, "Tab harus mencapai tombol utama")
	r.shot("40-fokus")
	r.key(key.NameReturn, 0)
	r.want(r.u.dlg != nil, "Enter harus menjalankan tombol")
	r.want(r.r.Source().Focused(r.u.editor("d/name")), "fokus harus pindah ke isian pertama")
	for range 12 {
		r.key(key.NameTab, 0)
		for k, c := range r.u.clicks {
			if r.r.Source().Focused(c) && !strings.HasPrefix(k, "d/") {
				t.Errorf("fokus keluar dari dialog ke %s", k)
			}
		}
	}
}

// Jendela terkecil dengan teks panjang.
func TestSempit(t *testing.T) {
	r := newRig(t, 1024, 680)
	long := "Penyusunan dokumen kebutuhan sistem informasi kepegawaian tahap kedua"
	ws, err := r.svc.SaveWorkspace(core.Workspace{Name: "Dinas Komunikasi dan Informatika Kabupaten", TargetMin: 2400, DefaultMin: 180})
	r.must(err)
	p := core.Project{WsID: ws, Name: long, Due: "2027-03-31"}
	for range 10 {
		p.Milestones = append(p.Milestones, core.Milestone{Name: long, Weight: 10, Due: "2027-01-15"})
	}
	pid, err := r.svc.SaveProject(p)
	r.must(err)
	st, err := r.svc.State()
	r.must(err)
	for i, s := range []string{"plan", "doing", "review", "done"} {
		for range i + 1 {
			id, err := r.svc.SaveTask(core.Task{WsID: ws, Kind: "card", ProjectID: pid, MilestoneID: st.Projects[0].Milestones[0].ID, Title: long, EstMin: 750, Due: "2026-12-18"})
			r.must(err)
			r.must(r.svc.SetStage(id, s))
		}
	}
	r.must(r.svc.ClockIn(ws, r.now.Unix()+3*3600, 0))
	r.must(r.svc.StartAdhoc(long, "Kepala bidang"))
	r.pass(time.Hour)
	r.must(r.u.reload())
	r.settle()
	r.shot("50-today")
	for i, n := range nav[1:] {
		r.key(key.Name(fmt.Sprint(i+2)), key.ModCtrl)
		r.shot("50-" + n[0])
	}
	r.u.open("project", pid)
	r.settle()
	r.shot("50-project")
	r.click("Ubah project")
	r.shot("50-form")
	r.key("3", key.ModCtrl)
	r.click(long)
	r.shot("50-dialog")
	r.key(key.NameEscape, 0)
	r.pass(3 * time.Hour)
	r.shot("50-kunci")
}
