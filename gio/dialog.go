package main

import (
	"fmt"
	"image"
	"slices"
	"strings"

	"qerjoo/core"

	"gioui.org/io/event"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
)

func dp(n int) unit.Dp { return unit.Dp(n) }

type dialog struct {
	locked bool // tidak bisa ditutup dengan Escape
	band   func() W
	body   func() []W
	err    string
}

// show membuka dialog dan memindahkan fokus ke elemen bernama focus.
func (u *ui) show(d *dialog, focus string) {
	u.dlg, u.pop, u.want, u.ready = d, "", focus, ""
	u.list("dlg").Position = layout.Position{}
}

// closeDialog menutup dialog dan membuang isian di dalamnya.
func (u *ui) closeDialog() {
	u.dlg, u.lock, u.pop, u.done = nil, "", "", nil
	for k := range u.eds {
		if strings.HasPrefix(k, "d/") {
			delete(u.eds, k)
			delete(u.areas, k)
		}
	}
	// Tombol baru untuk dialog berikutnya, supaya klik lama tidak terbawa.
	for k := range u.clicks {
		if strings.HasPrefix(k, "d/") {
			u.clicks[k] = new(widget.Clickable)
		}
	}
}

func (u *ui) close() error { u.closeDialog(); return nil }

// thenClose menutup dialog hanya bila aksinya berhasil.
func (u *ui) thenClose(f func() error) func() error {
	return func() error {
		if err := f(); err != nil {
			return err
		}
		return u.close()
	}
}

func (u *ui) drawDialog(gtx C) {
	d := u.dlg
	full0 := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	paint.Fill(gtx.Ops, cScrim)
	event.Op(gtx.Ops, d) // menahan klik ke halaman di belakang
	full0.Pop()
	items := d.body()
	if d.err != "" {
		n := len(items) - 1
		items = append(items[:n:n], u.text(tBold, cWarn, d.err), items[n])
	}
	layout.Center.Layout(gtx, func(gtx C) D {
		w := min(gtx.Dp(560), gtx.Constraints.Max.X-gtx.Dp(48))
		gtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, gtx.Constraints.Max.Y-gtx.Dp(48))}
		var band W
		if d.band != nil {
			band = d.band()
		}
		return box(skin{bg: cSurface, r: 10}, layout.Inset{}, vs(0, band, func(gtx C) D {
			return u.scroll(gtx, "dlg", len(items), func(gtx C, i int) D {
				in := inset(0, 24, 24, 24)
				if i == 0 {
					in.Top = 24
				}
				return in.Layout(gtx, full(items[i]))
			})
		}))(gtx)
	})
}

func (u *ui) dlgHead(title, info string) W {
	var t W
	if info != "" {
		t = u.text(tBody, cMuted, info)
	}
	return vs(8, u.text(tTitle, cText, title), t)
}

func (u *ui) bandOf(a, b string) W {
	return func(gtx C) D {
		h := gtx.Dp(48)
		rr := clip.RRect{Rect: image.Rect(0, 0, gtx.Constraints.Max.X, h), NW: gtx.Dp(10), NE: gtx.Dp(10)}
		paint.FillShape(gtx.Ops, cWarnSoft, rr.Op(gtx.Ops))
		gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, h)
		return layout.W.Layout(gtx, hug(pad(inset(0, 24, 0, 24), hs(12, layout.Baseline, fix(u.text(tLeft, cWarn, a)), fix(u.text(tBold, cWarn, b))))))
	}
}

var extras = []opt{{30, "30 menit"}, {60, "1 jam"}, {120, "2 jam"}}

func extName(v int64) string {
	for _, o := range extras {
		if o.id == v {
			return o.label
		}
	}
	return ""
}

// ---- Jam selesai habis ----

// showLock membuka dialog yang tidak bisa ditutup sampai pengguna memilih.
func (u *ui) showLock(force bool) {
	a := u.st.Active
	kind := "fresh"
	if u.t-a.PlannedEnd >= late {
		kind = "late"
	} else {
		u.within(a.PlannedEnd + late - u.t)
	}
	if u.lock == "summary" || u.lock == kind && !force {
		return
	}
	if u.mini {
		u.setMini(false)
	}
	u.closeDialog()
	u.lock, u.warn, u.ext, u.gap = kind, false, 60, false
	u.byKey = true
	name, end := u.ws(a.WsID).Name, clock(a.PlannedEnd)
	setExt := func(v int64) { u.ext = v }
	if kind == "fresh" {
		u.show(&dialog{locked: true, band: func() W { return u.bandOf(end, "Jam kerja habis") }, body: func() []W {
			return []W{
				u.dlgHead("Clock-out sekarang atau tambah jam?", "Sesi "+dur(a.PlannedEnd-a.Start)+" di "+name+" sudah selesai. Aplikasi terkunci sampai Anda memilih."),
				u.btn("d/out", "Clock-out jam "+end, bPrimary, u.summary), rule,
				vs(12, u.text(tHead, cText, "Masih ada yang harus diselesaikan?"), u.chips("d/ext", "Tambah", extras, u.ext, setExt),
					hug(u.btn("d/add", "Tambah "+extName(u.ext)+", sampai "+clock(a.PlannedEnd+u.ext*60), bAlt, u.thenClose(func() error { return u.svc.Extend(a.PlannedEnd+u.ext*60, true) })))),
				u.text(tSmall, cMuted, "Waktu sesudah "+end+" belum dihitung sampai Anda memilih."),
			}
		}}, "d/out")
		return
	}
	u.show(&dialog{locked: true, band: func() W { return u.bandOf(clock(u.t), "Lewat "+dur(u.t-a.PlannedEnd)+" dari jam selesai") }, body: func() []W {
		pick := func(v bool) func() error { return func() error { u.gap = v; return nil } }
		return []W{
			u.dlgHead("Waktu "+end+" sampai "+clock(u.t)+" dihitung kerja?", "Sesi di "+name+" berakhir jam "+end+" dan belum ada pilihan. Aplikasi terkunci sampai Anda memilih."),
			u.ruler([]seg{{a.Start, a.PlannedEnd, ""}, {a.PlannedEnd, u.t, "late"}}, u.t, true, false),
			vs(8, u.choice("d/gapNo", "Tidak, selesai jam "+end, "Tercatat "+dur(a.PlannedEnd-a.Start), !u.gap, pick(false)),
				u.choice("d/gapYes", "Ya, saya bekerja sampai "+clock(u.t), "Tercatat "+dur(u.t-a.Start), u.gap, pick(true))),
			hug(u.btn("d/out", "Lanjut clock-out", bPrimary, u.summary)), rule,
			vs(12, u.text(tHead, cText, "Masih bekerja?"), u.chips("d/ext", "Tambah dari sekarang", extras, u.ext, setExt),
				hug(u.btn("d/add", "Tambah "+extName(u.ext)+", sampai "+clock(u.t+u.ext*60), bAlt, u.thenClose(func() error { return u.svc.Extend(u.now().Unix()+u.ext*60, u.gap) })))),
		}
	}}, "d/gapNo")
}

// summary adalah ringkasan sebelum clock-out.
func (u *ui) summary() error {
	a := u.st.Active
	if a == nil {
		return nil
	}
	over := u.expired()
	gap := over && u.lock != "" && u.gap
	u.closeDialog()
	if over {
		u.lock = "summary"
	}
	u.done = map[int64]bool{}
	save := u.thenClose(func() error {
		var ids []int64
		for id, ok := range u.done {
			if ok {
				ids = append(ids, id)
			}
		}
		u.again = false
		return u.svc.ClockOut(gap, strings.TrimSpace(u.val("d/note")), ids)
	})
	back, backTo := "Kembali", u.close
	if over {
		backTo = func() error { u.lock = ""; u.showLock(true); u.gap = gap; return nil }
	}
	u.show(&dialog{locked: over, body: func() []W {
		end, extra := min(u.t, a.PlannedEnd), int64(0)
		if gap {
			end, extra = u.t, u.t-a.PlannedEnd
		}
		early := a.PlannedEnd - u.t
		var rows []W
		for _, x := range u.st.ActiveTime {
			sec := u.inSession(x.TaskID)
			if x.TaskID == a.TaskID {
				sec += extra
			}
			t := u.task(x.TaskID)
			if t == nil {
				rows = append(rows, u.noTask(dur(sec)))
				continue
			}
			on, flip := u.done[t.ID], func() error { u.done[t.ID] = !u.done[t.ID]; return nil }
			if t.Stage == "done" {
				on, flip = true, nil
			}
			rows = append(rows, u.row(skin{}, inset(8, 12, 8, 5), line(5, fix(u.check("d/done/"+itoa(t.ID), "Tandai "+t.Title+" selesai", on, flip)),
				grow(vs(2, u.text(tBody, cText, t.Title), u.text(tSmall, cMuted, u.meta(*t)))), fix(u.text(tBold, cMuted, dur(sec))))))
		}
		return []W{
			hs(16, layout.Start, grow(u.dlgHead("Ringkasan sesi", u.ws(a.WsID).Name+", "+clock(a.Start)+" sampai "+clock(end)+when(early >= 60, ", lebih awal "+dur(early)))), fix(u.text(tTitle, cPrimary, dur(end-a.Start)))),
			u.short("d/tasks", rows),
			u.text(tSmall, cMuted, "Centang tugas yang sudah selesai. Sisanya tetap ada di daftar Anda."),
			u.input(field{key: "d/note", label: "Catatan (opsional)", hint: "Contoh: menunggu masukan klien", rows: 2}),
			hug(line(8, fix(u.btn("d/save", "Simpan dan clock-out", bPrimary, save)), fix(u.btn("d/back", back, bText, backTo)))),
		}
	}}, "d/save")
	return nil
}

func (u *ui) extendDialog() error {
	a := u.st.Active
	if a == nil {
		return nil
	}
	u.closeDialog()
	u.ext = 60
	u.show(&dialog{body: func() []W {
		end, pick, err := a.PlannedEnd+u.ext*60, u.ext, error(nil)
		label := "Tambah " + extName(u.ext) + ", sampai " + clock(end)
		if v := u.val("d/end"); v != "" {
			pick = 0
			end, err = endFrom(v, a.PlannedEnd)
			label = "Tambah sampai " + clock(end)
		}
		add := u.thenClose(func() error {
			if err != nil {
				return err
			}
			if err := u.svc.Extend(end, true); err != nil {
				return err
			}
			u.warn = false
			return nil
		})
		if err != nil {
			label = "Tambah jam"
		}
		return []W{
			u.dlgHead("Tambah jam kerja", "Sesi "+u.ws(a.WsID).Name+" saat ini selesai jam "+clock(a.PlannedEnd)+"."),
			u.chips("d/ext", "Tambah", extras, pick, func(v int64) { u.ext = v; u.set("d/end", "") }),
			wide(200, u.input(field{key: "d/end", label: "Atau tentukan jam selesai", hint: "Contoh: 16.30", only: "0123456789.:", enter: add})),
			hug(line(8, fix(u.btn("d/add", label, bPrimary, add)), fix(u.btn("d/close", "Batal", bText, u.close)))),
		}
	}}, "d/add")
	return nil
}

func (u *ui) closingDialog() {
	a := u.st.Active
	u.closeDialog()
	quit := func() error { u.win.Quit(); return nil }
	u.show(&dialog{body: func() []W {
		return []W{
			u.dlgHead("Sesi masih berjalan", "Jika aplikasi ditutup, sesi "+u.ws(a.WsID).Name+" tetap tersimpan sampai jam "+clock(a.PlannedEnd)+", tetapi pengingatnya tidak muncul."),
			hug(line(8, fix(u.btn("d/out", "Clock-out dulu", bPrimary, u.summary)), fix(u.btn("d/quit", "Tutup aplikasi", bAlt, quit)), fix(u.btn("d/close", "Batal", bText, u.close)))),
		}
	}}, "d/out")
}

// ---- Konfirmasi dan workspace ----

func (u *ui) confirm(title, info, label string, do func() error, extra ...W) error {
	u.closeDialog()
	u.show(&dialog{body: func() []W {
		return append(append([]W{u.dlgHead(title, info)}, extra...),
			hug(line(8, fix(u.btn("d/yes", label, bPrimary, u.thenClose(do))), fix(u.btn("d/close", "Batal", bText, u.close)))))
	}}, "d/yes")
	return nil
}

func (u *ui) wsDialog(w core.Workspace) {
	u.closeDialog()
	title, info, def := "Tambah workspace", "Jam kerja, project, dan tugas dicatat terpisah untuk tiap workspace.", int64(w.DefaultMin)
	var archive W
	if w.ID != 0 {
		title, info = "Ubah workspace", ""
		archive = u.btn("d/archive", "Arsipkan", bDanger, func() error {
			return u.confirm("Arsipkan "+w.Name+"?", "Workspace, project, dan tugasnya hilang dari daftar. Jam yang sudah tercatat tetap muncul di rekap. Ini belum bisa dibatalkan dari aplikasi.", "Arsipkan",
				func() error { return u.svc.ArchiveWorkspace(w.ID) })
		})
	} else {
		def = 180
	}
	u.set("d/name", w.Name)
	u.set("d/target", hoursText(w.TargetMin))
	save := u.thenClose(func() error {
		target, err := parseHours(u.val("d/target"), "target jam")
		if err != nil {
			return err
		}
		_, err = u.svc.SaveWorkspace(core.Workspace{ID: w.ID, Name: u.val("d/name"), TargetMin: target, DefaultMin: int(def)})
		return err
	})
	u.show(&dialog{body: func() []W {
		return []W{
			u.dlgHead(title, info),
			u.input(field{key: "d/name", label: "Nama workspace", hint: "Contoh: nama instansi atau klien", enter: save}),
			u.input(field{key: "d/target", label: "Target jam per minggu (opsional)", hint: "Contoh: 16", only: "0123456789,.", enter: save}),
			u.chips("d/def", "Durasi sesi bawaan", durations, def, func(v int64) { def = v }),
			line(8, fix(u.btn("d/save", "Simpan workspace", bPrimary, save)), fix(u.btn("d/close", "Batal", bText, u.close)), grow(blank), fix(archive)),
		}
	}}, "d/name")
}

// ---- Tugas ----

type stage struct{ key, label string }

var stages = []stage{{"plan", "Rencana"}, {"doing", "Dikerjakan"}, {"review", "Ditinjau"}, {"done", "Selesai"}}
var simple = []stage{{"plan", "Belum mulai"}, {"doing", "Dikerjakan"}, {"done", "Selesai"}}

// labels adalah jenis kartu Kanban, urut seperti core.Labels, dengan "tanpa jenis" di depan.
var labels = []stage{{"", "Tanpa jenis"}, {"feature", "Fitur"}, {"bug", "Bug"}, {"improve", "Peningkatan"}, {"other", "Lainnya"}}

func labelName(key string) string {
	if key == "" {
		return ""
	}
	for _, l := range labels {
		if l.key == key {
			return l.label
		}
	}
	return ""
}

func labelOpts() []opt {
	out := make([]opt, len(labels))
	for i, l := range labels {
		out[i] = opt{int64(i), l.label}
	}
	return out
}

func labelAt(key string) int64 {
	return int64(max(0, slices.IndexFunc(labels, func(l stage) bool { return l.key == key })))
}

func (u *ui) msOpts(project int64) []opt {
	out := []opt{{0, "Tanpa milestone"}}
	if p := u.project(project); p != nil {
		for i, m := range p.Milestones {
			out = append(out, opt{m.ID, fmt.Sprintf("%d. %s", i+1, m.Name)})
		}
	}
	return out
}

// taskDialog dipakai untuk kartu baru, ubah kartu, ubah to-do, dan ubah adhoc.
// Kartu baru dengan WsID terisi hanya boleh masuk project di workspace itu.
func (u *ui) taskDialog(t core.Task, isNew bool) error {
	var log []core.Span
	if !isNew {
		var err error
		if log, err = u.svc.TaskLog(t.ID); err != nil {
			return err
		}
	}
	u.closeDialog()
	card := t.Kind == "card"
	list := simple
	title := map[string]string{"card": "Detail kartu", "todo": "Ubah to-do", "adhoc": "Ubah adhoc"}[t.Kind]
	if card {
		list = stages
	}
	var projects, stageOpts []opt
	for _, p := range u.st.Projects {
		if t.WsID == 0 || p.WsID == t.WsID {
			projects = append(projects, opt{p.ID, p.Name})
		}
	}
	at, was := int64(0), int64(0)
	for i, s := range list {
		stageOpts = append(stageOpts, opt{int64(i), s.label})
		if s.key == t.Stage {
			at, was = int64(i), int64(i)
		}
	}
	project, ms, due, label := t.ProjectID, t.MilestoneID, t.Due, labelAt(t.Label)
	if isNew {
		title = "Tambah kartu"
		if p := u.project(project); p != nil {
			for _, m := range p.Milestones {
				if m.DoneAt == 0 {
					ms = m.ID
					break
				}
			}
		}
	}
	u.set("d/title", t.Title)
	u.set("d/est", hoursText(t.EstMin))
	u.set("d/req", t.Requester)
	save := u.thenClose(func() error {
		est, err := parseHours(u.val("d/est"), "estimasi")
		if err != nil {
			return err
		}
		id, err := u.svc.SaveTask(core.Task{ID: t.ID, WsID: t.WsID, Kind: t.Kind, ProjectID: project, MilestoneID: ms, Title: u.val("d/title"), Label: labels[label].key, EstMin: est, Due: due, Requester: u.val("d/req")})
		if err != nil {
			return err
		}
		if card {
			u.board = project
		}
		if !isNew && at != was {
			return u.svc.SetStage(id, list[at].key)
		}
		return nil
	})
	step := func() error {
		err := u.svc.AddStep(t.ID, u.val("d/step"))
		if err == nil {
			u.set("d/step", "")
			u.dlg.err, u.want = "", "d/step"
		}
		return err
	}
	focus := "d/save"
	if isNew {
		focus = "d/title"
	}
	u.show(&dialog{body: func() []W {
		out := []W{u.dlgHead(title, ""), u.input(field{key: "d/title", label: "Judul", hint: "Apa yang perlu dikerjakan?", enter: save})}
		if card {
			cells := []cell{grow(u.pick("d/project", "Project", projects, project, func(v int64) {
				if v != project {
					project, ms = v, 0
				}
			}))}
			// Project berjalan tidak punya milestone.
			if p := u.project(project); p == nil || !p.Ongoing {
				cells = append(cells, grow(u.pick("d/ms", "Milestone", u.msOpts(project), ms, func(v int64) { ms = v })))
			}
			cells = append(cells, grow(u.pick("d/label", "Jenis", labelOpts(), label, func(v int64) { label = v })))
			out = append(out, hs(8, layout.Start, cells...))
		}
		cells := []cell{grow(u.input(field{key: "d/est", label: "Estimasi (jam)", hint: "Contoh: 2", only: "0123456789,.", enter: save})),
			grow(u.date("d/due", "Tenggat", due, false, func(v string) { due = v }))}
		if !isNew {
			cells = append(cells, grow(u.pick("d/stage", "Tahap", stageOpts, at, func(v int64) { at = v })))
		}
		out = append(out, hs(8, layout.Start, cells...))
		if t.Kind == "adhoc" {
			out = append(out, u.input(field{key: "d/req", label: "Diminta oleh", hint: "Nama orang atau tim", enter: save}))
		}
		if card && !isNew {
			out = append(out, u.steps(t.ID, step))
		}
		if len(log) > 0 {
			var rows []W
			for i := len(log) - 1; i >= 0; i-- {
				x := log[i]
				d, end := dmy(dateOf(x.Start)), clock(x.End)
				if dateOf(x.Start) == u.st.Today {
					d = "Hari ini"
				}
				if i == len(log)-1 && u.onTask(t.ID) && !u.expired() {
					end = "sekarang"
				}
				rows = append(rows, u.row(skin{}, inset(8, 12, 8, 0), line(0, fix(wide(120, u.text(tBody, cText, d))), grow(u.text(tBody, cMuted, clock(x.Start)+" sampai "+end)), fix(u.text(tBold, cText, dur(x.End-x.Start))))))
			}
			out = append(out, u.section("Waktu per sesi", "", u.short("d/log", rows)))
		}
		name, shut := "Simpan perubahan", "Tutup"
		var run, del W
		if isNew {
			name, shut = "Simpan kartu", "Batal"
		} else {
			if a := u.st.Active; a != nil && !u.expired() && a.WsID == t.WsID && t.Stage != "done" {
				run = u.btn("d/start", "Mulai timer", bAlt, u.thenClose(func() error { return u.svc.StartTask(t.ID) }))
				if a.TaskID == t.ID {
					run = u.btn("d/pause", "Jeda timer", bAlt, u.thenClose(func() error { return u.svc.StartTask(0) }))
				}
			}
			del = u.btn("d/del", "Hapus", bDanger, func() error {
				return u.confirm("Hapus "+t.Title+"?", "Tugas ini dihapus permanen. Jam yang sudah tercatat tetap ada di rekap sebagai tanpa tugas.", "Hapus tugas", func() error { return u.svc.DeleteTask(t.ID) })
			})
		}
		return append(out, line(8, fix(u.btn("d/save", name, bPrimary, save)), fix(run), fix(u.btn("d/close", shut, bText, u.close)), grow(blank), fix(del)))
	}}, focus)
	return nil
}

func (u *ui) steps(id int64, add func() error) W {
	var rows []W
	if t := u.task(id); t != nil {
		for _, s := range t.Steps {
			fg := cText
			if s.Done {
				fg = cMuted
			}
			k := itoa(s.ID)
			rows = append(rows, line(4, fix(u.check("d/step/"+k, s.Title, s.Done, func() error { return u.svc.SetStep(s.ID, !s.Done) })),
				grow(u.text(tBody, fg, s.Title)), fix(u.cross("d/stepDel/"+k, "Hapus langkah "+s.Title, func() error { return u.svc.DeleteStep(s.ID) }))))
		}
	}
	return vs(8, u.text(tHead, cText, "Langkah"), u.short("d/steps", rows),
		line(8, grow(u.input(field{key: "d/step", hint: "Tambah langkah", enter: add})), fix(u.btn("d/stepAdd", "Tambah", bAlt, add))))
}
