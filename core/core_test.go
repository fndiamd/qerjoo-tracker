package core

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func (c *clock) set(v string) {
	t, err := time.ParseInLocation("2006-01-02 15:04", v, time.Local)
	if err != nil {
		panic(err)
	}
	c.t = t
}

func at(v string) int64 {
	var c clock
	c.set(v)
	return c.t.Unix()
}

// hari dan jam memudahkan membaca skenario tanggal 23 Desember 2026, hari Rabu.
func jam(v string) int64 { return at("2026-12-23 " + v) }

func setup(t *testing.T) (*Service, *clock, int64) {
	t.Helper()
	c := &clock{}
	c.set("2026-12-23 09:00")
	s, err := Open(filepath.Join(t.TempDir(), "x.db"), c.now)
	ok(t, err)
	t.Cleanup(func() { Close(s) })
	ws, err := s.SaveWorkspace(Workspace{Name: "Instansi A", TargetMin: 960})
	ok(t, err)
	return s, c, ws
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func fails(t *testing.T, err error, part string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), part) {
		t.Fatalf("ingin galat %q, dapat %v", part, err)
	}
}

func state(t *testing.T, s *Service) *State {
	t.Helper()
	st, err := s.State()
	ok(t, err)
	return st
}

func wantMinutes(t *testing.T, s *Service, want int64) {
	t.Helper()
	r, err := s.Recap("week", "2026-12-23")
	ok(t, err)
	if r.Total != want*60 {
		t.Fatalf("tercatat %d menit, ingin %d", r.Total/60, want)
	}
}

func TestSatuSesiAktif(t *testing.T) {
	s, _, ws := setup(t)
	ok(t, s.ClockIn(ws, jam("12:00"), 0))
	fails(t, s.ClockIn(ws, jam("13:00"), 0), "masih ada sesi")
	fails(t, s.ArchiveWorkspace(ws), "clock-out dulu")
}

func TestJamSelesaiTidakValid(t *testing.T) {
	s, _, ws := setup(t)
	fails(t, s.ClockIn(ws, jam("09:00"), 0), "sesudah sekarang")
	fails(t, s.ClockIn(ws, at("2026-12-24 02:00"), 0), "16 jam")
	fails(t, s.ClockIn(99, jam("12:00"), 0), "workspace")
}

func TestWaktuLewatBelumDihitung(t *testing.T) {
	s, c, ws := setup(t)
	ok(t, s.ClockIn(ws, jam("12:00"), 0))
	c.set("2026-12-23 12:25")
	wantMinutes(t, s, 180)
	fails(t, s.StartTask(0), "sudah habis")
	fails(t, s.StartAdhoc("x", ""), "sudah habis")
	ok(t, s.ClockOut(false, "", nil))
	wantMinutes(t, s, 180)
}

func TestWaktuLewatDikonfirmasi(t *testing.T) {
	s, c, ws := setup(t)
	ok(t, s.ClockIn(ws, jam("12:00"), 0))
	c.set("2026-12-23 12:25")
	ok(t, s.ClockOut(true, "", nil))
	wantMinutes(t, s, 205)
}

func TestClockOutLebihAwal(t *testing.T) {
	s, c, ws := setup(t)
	id, err := s.SaveTask(Task{WsID: ws, Kind: "todo", Title: "A"})
	ok(t, err)
	ok(t, s.ClockIn(ws, jam("12:00"), id))
	c.set("2026-12-23 10:24")
	ok(t, s.ClockOut(false, "catatan", []int64{id}))
	wantMinutes(t, s, 84)
	st := state(t, s)
	if st.Active != nil || st.Last == nil || st.Last.Note != "catatan" || st.Tasks[0].Stage != "done" {
		t.Fatalf("%+v", st)
	}
}

func TestTambahJam(t *testing.T) {
	s, c, ws := setup(t)
	fails(t, s.Extend(jam("13:00"), true), "belum ada sesi")
	ok(t, s.ClockIn(ws, jam("12:00"), 0))
	fails(t, s.Extend(jam("11:00"), true), "lebih lama")
	ok(t, s.Extend(jam("13:00"), true))
	c.set("2026-12-23 12:30")
	ok(t, s.ClockOut(false, "", nil))
	wantMinutes(t, s, 210)
}

func TestTambahJamTanpaJeda(t *testing.T) {
	s, c, ws := setup(t)
	id, err := s.SaveTask(Task{WsID: ws, Kind: "todo", Title: "A"})
	ok(t, err)
	ok(t, s.ClockIn(ws, jam("12:00"), id))
	c.set("2026-12-23 12:25")
	ok(t, s.Extend(jam("13:25"), false))
	if a := state(t, s).Active; a.Start != jam("12:25") || a.TaskID != id {
		t.Fatalf("sesi lanjutan salah: %+v", a)
	}
	c.set("2026-12-23 13:25")
	ok(t, s.ClockOut(false, "", nil))
	wantMinutes(t, s, 240)
}

func TestTambahJamDenganJeda(t *testing.T) {
	s, c, ws := setup(t)
	ok(t, s.ClockIn(ws, jam("12:00"), 0))
	c.set("2026-12-23 12:25")
	ok(t, s.Extend(jam("13:25"), true))
	c.set("2026-12-23 13:25")
	ok(t, s.ClockOut(false, "", nil))
	wantMinutes(t, s, 265)
}

func TestAdhocMenjedaTugas(t *testing.T) {
	s, c, ws := setup(t)
	id, err := s.SaveTask(Task{WsID: ws, Kind: "todo", Title: "A"})
	ok(t, err)
	ok(t, s.ClockIn(ws, jam("12:00"), id))
	c.set("2026-12-23 10:00")
	ok(t, s.StartAdhoc("Banner", "Tim promo"))
	c.set("2026-12-23 10:30")
	ok(t, s.SetStage(state(t, s).Active.TaskID, "done"))
	c.set("2026-12-23 11:00")
	r, err := s.Recap("week", "2026-12-23")
	ok(t, err)
	if w := r.Rows[0]; w.Todo != 3600 || w.Adhoc != 1800 || w.None != 1800 || w.Total != 7200 {
		t.Fatalf("%+v", w)
	}
}

func TestTugasWorkspaceLainDitolak(t *testing.T) {
	s, _, ws := setup(t)
	b, err := s.SaveWorkspace(Workspace{Name: "B"})
	ok(t, err)
	id, err := s.SaveTask(Task{WsID: b, Kind: "todo", Title: "A"})
	ok(t, err)
	fails(t, s.ClockIn(ws, jam("12:00"), id), "workspace lain")
	if state(t, s).Active != nil {
		t.Fatal("sesi tidak boleh tersimpan saat gagal")
	}
}

func ten(ws int64) Project {
	p := Project{WsID: ws, Name: "Project A"}
	for range 10 {
		p.Milestones = append(p.Milestones, Milestone{Name: "M", Weight: 10})
	}
	return p
}

func TestProgresNaikSaatMilestoneSelesai(t *testing.T) {
	s, c, ws := setup(t)
	pid, err := s.SaveProject(ten(ws))
	ok(t, err)
	p := state(t, s).Projects[0]
	card, err := s.SaveTask(Task{Kind: "card", ProjectID: pid, MilestoneID: p.Milestones[0].ID, Title: "K"})
	ok(t, err)
	ok(t, s.ClockIn(ws, jam("12:00"), card))
	c.set("2026-12-23 10:00")
	ok(t, s.SetStage(card, "done"))
	if p = state(t, s).Projects[0]; p.Progress != 0 || p.Milestones[0].Sec != 3600 {
		t.Fatalf("kartu selesai tidak boleh menaikkan progres: %+v", p)
	}
	for i := range 4 {
		ok(t, s.SetMilestoneDone(p.Milestones[i].ID, true))
	}
	if p = state(t, s).Projects[0]; p.Progress != 40 {
		t.Fatalf("progres %d", p.Progress)
	}
	ok(t, s.SetMilestoneDone(p.Milestones[0].ID, false))
	if p = state(t, s).Projects[0]; p.Progress != 30 {
		t.Fatalf("batal selesai: %d", p.Progress)
	}
}

func TestBobotHarusSeratus(t *testing.T) {
	s, _, ws := setup(t)
	p := ten(ws)
	p.Milestones[0].Weight = 20
	_, err := s.SaveProject(p)
	fails(t, err, "sekarang 110%")
}

func TestUbahProjectMenjagaMilestone(t *testing.T) {
	s, _, ws := setup(t)
	pid, err := s.SaveProject(ten(ws))
	ok(t, err)
	p := state(t, s).Projects[0]
	ok(t, s.SetMilestoneDone(p.Milestones[0].ID, true))
	_, err = s.SaveTask(Task{Kind: "card", ProjectID: pid, MilestoneID: p.Milestones[9].ID, Title: "K"})
	ok(t, err)
	p.Milestones = p.Milestones[:2]
	p.Milestones[0].Weight, p.Milestones[1].Weight = 70, 30
	_, err = s.SaveProject(p)
	ok(t, err)
	st := state(t, s)
	if q := st.Projects[0]; len(q.Milestones) != 2 || q.Progress != 70 {
		t.Fatalf("%+v", q)
	}
	if len(st.Tasks) != 1 || st.Tasks[0].MilestoneID != 0 {
		t.Fatalf("kartu harus tetap ada tanpa milestone: %+v", st.Tasks)
	}
}

func TestProjectBerjalanTanpaMilestone(t *testing.T) {
	s, _, ws := setup(t)
	pid, err := s.SaveProject(Project{WsID: ws, Name: "Maintenance", Ongoing: true, Milestones: []Milestone{{Name: "abaikan", Weight: 5}}})
	ok(t, err)
	card, err := s.SaveTask(Task{Kind: "card", ProjectID: pid, Title: "Perbaiki login", Label: "bug"})
	ok(t, err)
	_, err = s.SaveTask(Task{Kind: "card", ProjectID: pid, Title: "X", Label: "aneh"})
	fails(t, err, "jenis kartu")
	st := state(t, s)
	if p := st.Projects[0]; !p.Ongoing || len(p.Milestones) != 0 || p.Progress != 0 {
		t.Fatalf("%+v", p)
	}
	if k := st.Tasks[0]; k.ID != card || k.Label != "bug" || k.WsID != ws {
		t.Fatalf("%+v", k)
	}
	// Jenis kartu hanya untuk Kanban.
	id, err := s.SaveTask(Task{WsID: ws, Kind: "todo", Title: "T", Label: "bug"})
	ok(t, err)
	if k := state(t, s).Tasks[1]; k.ID != id || k.Label != "" {
		t.Fatalf("%+v", k)
	}
}

func TestProjectMilestoneMenjadiBerjalan(t *testing.T) {
	s, _, ws := setup(t)
	pid, err := s.SaveProject(ten(ws))
	ok(t, err)
	p := state(t, s).Projects[0]
	_, err = s.SaveTask(Task{Kind: "card", ProjectID: pid, MilestoneID: p.Milestones[0].ID, Title: "K"})
	ok(t, err)
	p.Ongoing = true
	_, err = s.SaveProject(p)
	ok(t, err)
	st := state(t, s)
	if q := st.Projects[0]; !q.Ongoing || len(q.Milestones) != 0 {
		t.Fatalf("%+v", q)
	}
	if len(st.Tasks) != 1 || st.Tasks[0].MilestoneID != 0 {
		t.Fatalf("kartu harus tetap ada tanpa milestone: %+v", st.Tasks)
	}
	// Kembali memakai milestone.
	p = ten(ws)
	p.ID = pid
	_, err = s.SaveProject(p)
	ok(t, err)
	if q := state(t, s).Projects[0]; q.Ongoing || len(q.Milestones) != 10 {
		t.Fatalf("%+v", q)
	}
}

func TestDataLamaDitambahKolom(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lama.db")
	c := &clock{}
	c.set("2026-12-23 09:00")
	s, err := Open(path, c.now)
	ok(t, err)
	// Tiru data sebelum project berjalan dan jenis kartu ada.
	_, err = s.db.Exec(`ALTER TABLE projects DROP COLUMN ongoing; ALTER TABLE tasks DROP COLUMN label;`)
	ok(t, err)
	ok(t, Close(s))
	s, err = Open(path, c.now)
	ok(t, err)
	defer Close(s)
	ws, err := s.SaveWorkspace(Workspace{Name: "A"})
	ok(t, err)
	_, err = s.SaveProject(Project{WsID: ws, Name: "M", Ongoing: true})
	ok(t, err)
	if p := state(t, s).Projects[0]; !p.Ongoing {
		t.Fatalf("%+v", p)
	}
}

func TestHapusTugasMenjagaJam(t *testing.T) {
	s, c, ws := setup(t)
	id, err := s.SaveTask(Task{WsID: ws, Kind: "todo", Title: "A"})
	ok(t, err)
	ok(t, s.ClockIn(ws, jam("12:00"), id))
	c.set("2026-12-23 10:00")
	ok(t, s.DeleteTask(id))
	wantMinutes(t, s, 60)
}

func TestSesiLewatTengahMalamDipecah(t *testing.T) {
	s, c, ws := setup(t)
	c.set("2026-12-23 22:00")
	ok(t, s.ClockIn(ws, at("2026-12-24 01:00"), 0))
	c.set("2026-12-24 01:00")
	ok(t, s.ClockOut(false, "", nil))
	r, err := s.Recap("week", "2026-12-23")
	ok(t, err)
	if r.Buckets[2].Total != 7200 || r.Buckets[3].Total != 3600 {
		t.Fatalf("Rabu %d, Kamis %d", r.Buckets[2].Total, r.Buckets[3].Total)
	}
}

func TestRekapBulan(t *testing.T) {
	s, c, ws := setup(t)
	for _, d := range []string{"01", "06", "07", "23", "31"} {
		c.set("2026-12-" + d + " 09:00")
		ok(t, s.ClockIn(ws, at("2026-12-"+d+" 11:00"), 0))
		c.set("2026-12-" + d + " 11:00")
		ok(t, s.ClockOut(false, "", nil))
	}
	r, err := s.Recap("month", "2026-12-23")
	ok(t, err)
	want := []int64{4, 2, 0, 2, 2}
	if len(r.Buckets) != 5 || r.Buckets[0].To != "2026-12-06" || r.Buckets[4].To != "2026-12-31" {
		t.Fatalf("%+v", r.Buckets)
	}
	for i, b := range r.Buckets {
		if b.Total != want[i]*3600 {
			t.Fatalf("minggu %d: %d detik", i+1, b.Total)
		}
	}
	if r.Total != 36000 || r.Rows[0].Total != 36000 {
		t.Fatalf("total %d", r.Total)
	}
}

func TestPengingat(t *testing.T) {
	s, c, ws := setup(t)
	r := NewReminder(s)
	want := func(v Signal) {
		t.Helper()
		got, _, err := r.Check()
		ok(t, err)
		if got != v {
			t.Fatalf("%s: dapat %d, ingin %d", c.t.Format("15:04"), got, v)
		}
	}
	want(Nothing)
	ok(t, s.ClockIn(ws, jam("12:00"), 0))
	want(Nothing)
	c.set("2026-12-23 11:50")
	want(Warn)
	want(Nothing)
	c.set("2026-12-23 12:00")
	want(Expired)
	want(Nothing)
	ok(t, s.Extend(jam("13:00"), true))
	want(Nothing)
	c.set("2026-12-23 12:55")
	want(Warn)
	c.set("2026-12-23 15:00") // komputer tidur melewati jam selesai
	want(Expired)
}

func TestSesiPendekTanpaPeringatanAwal(t *testing.T) {
	s, c, ws := setup(t)
	r := NewReminder(s)
	ok(t, s.ClockIn(ws, jam("09:05"), 0))
	if sig, _, err := r.Check(); err != nil || sig != Nothing {
		t.Fatal(sig, err)
	}
	c.set("2026-12-23 09:05")
	if sig, _, err := r.Check(); err != nil || sig != Expired {
		t.Fatal(sig, err)
	}
}

func TestSesiBertahanSetelahDibukaUlang(t *testing.T) {
	c := &clock{}
	c.set("2026-12-23 09:00")
	path := filepath.Join(t.TempDir(), "x.db")
	s, err := Open(path, c.now)
	ok(t, err)
	ws, err := s.SaveWorkspace(Workspace{Name: "A"})
	ok(t, err)
	ok(t, s.ClockIn(ws, jam("12:00"), 0))
	ok(t, Close(s))
	c.set("2026-12-23 13:00")
	s, err = Open(path, c.now)
	ok(t, err)
	defer Close(s)
	if sig, _, err := NewReminder(s).Check(); err != nil || sig != Expired {
		t.Fatalf("sesi lama harus langsung meminta pilihan: %v %v", sig, err)
	}
}
