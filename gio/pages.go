package main

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"qerjoo/core"

	"gioui.org/gesture"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/text"
	"gioui.org/unit"
)

// ---- Project ----

func doneCount(p *core.Project) int {
	n := 0
	for _, m := range p.Milestones {
		if m.DoneAt != 0 {
			n++
		}
	}
	return n
}

func dueOf(v string) string {
	if v == "" {
		return "Tanpa target tanggal"
	}
	return "Target " + dmy(v)
}

// segBar adalah deretan milestone; lebarnya mengikuti bobot.
func (u *ui) segBar(ms []core.Milestone, numbers, onGreen bool) W {
	return func(gtx C) D {
		track, solid, small := cSunken, cPrimary, cMuted
		if onGreen {
			track, solid, small = cHover, cMint, cOnPrimary
		}
		total, w, space, h := 0, gtx.Constraints.Max.X, gtx.Dp(4), gtx.Dp(12)
		for _, m := range ms {
			total += max(1, m.Weight)
		}
		if space*len(ms) > w/2 {
			space = 1
		}
		room, sum, cur := w-space*(len(ms)-1), 0, true
		for i, m := range ms {
			a := room*sum/total + i*space
			sum += max(1, m.Weight)
			b := room*sum/total + i*space
			switch {
			case m.DoneAt != 0:
				fill(gtx, solid, a, 0, b, h, gtx.Dp(3))
			case cur:
				cur = false
				dashes(gtx, solid, image.Rect(a, 0, b, h))
			default:
				fill(gtx, track, a, 0, b, h, gtx.Dp(3))
			}
			if numbers {
				u.at(gtx, (a+b)/2, h+gtx.Dp(4), w, u.text(tSmall, small, strconv.Itoa(i+1)))
			}
		}
		if numbers {
			h += gtx.Dp(20)
		}
		return D{Size: image.Pt(w, h)}
	}
}

func (u *ui) newProject() error { u.openForm(nil); return nil }

func (u *ui) projects() []W {
	list := u.st.Projects
	if len(list) == 0 {
		if len(u.openWs()) == 0 {
			return []W{u.head("Project", ""), u.empty("Belum ada project", "Tambah workspace dulu, lalu buat project di dalamnya.", u.btn("firstWs", "Tambah workspace pertama", bPrimary, u.newWs))}
		}
		return []W{u.head("Project", ""), u.empty("Belum ada project", "Buat project, lalu pecah menjadi milestone. Persentasenya naik setiap satu milestone selesai. Untuk maintenance rutin, pilih project berjalan tanpa milestone.", u.btn("newProject", "Buat project pertama", bPrimary, u.newProject))}
	}
	var rows []W
	for i := range list {
		p := &list[i]
		open := func() error { u.open("project", p.ID); return nil }
		big, mid := fmt.Sprintf("%d%%", p.Progress), vs(8, u.segBar(p.Milestones, false, false), u.text(tSmall, cMuted, fmt.Sprintf("%d dari %d milestone selesai", doneCount(p), len(p.Milestones))))
		if p.Ongoing {
			n, done := u.cardCount(p.ID)
			big = strconv.Itoa(n)
			mid = vs(2, u.text(tBold, cText, "Project berjalan"), u.text(tSmall, cMuted, fmt.Sprintf("%d kartu belum selesai, %d selesai", n, done)))
		}
		rows = append(rows, u.press("project/"+itoa(p.ID), p.Name, open, func(h bool) W {
			s := skin{cSurface, cBorder, 1, 10}
			if h {
				s.border = cPrimary
			}
			return box(s, layout.UniformInset(16), full(line(24,
				flex(.28, vs(2, u.text(tHead, cText, p.Name), u.cut(tSmall, cMuted, u.ws(p.WsID).Name))),
				fix(wide(72, u.right(tTitle, cPrimary, big))),
				flex(.52, mid),
				fix(wide(150, vs(2, u.text(tBold, cText, dur(p.Sec)+" tercatat"), u.text(tSmall, cMuted, dueOf(p.Due))))))))
		}))
	}
	return []W{u.head("Project", "", u.btn("newProject", "Buat project", bPrimary, u.newProject)), vs(8, rows...),
		u.text(tSmall, cMuted, "Persentase dihitung dari bobot milestone yang sudah selesai. Project berjalan menampilkan jumlah kartu yang belum selesai.")}
}

// cardCount menghitung kartu Kanban satu project: yang belum dan yang sudah selesai.
func (u *ui) cardCount(project int64) (open, done int) {
	for _, t := range u.st.Tasks {
		if t.Kind == "card" && t.ProjectID == project {
			if t.Stage == "done" {
				done++
			} else {
				open++
			}
		}
	}
	return
}

// ongoingPage adalah halaman project berjalan: kartu yang belum selesai dan yang baru selesai.
func (u *ui) ongoingPage(p *core.Project, head W) []W {
	var open, done []core.Task
	for _, t := range u.st.Tasks {
		if t.Kind != "card" || t.ProjectID != p.ID {
			continue
		}
		if t.Stage == "done" {
			done = append(done, t)
		} else {
			open = append(open, t)
		}
	}
	at := func(t core.Task) int { return slices.IndexFunc(stages, func(s stage) bool { return s.key == t.Stage }) }
	sort.SliceStable(open, func(i, j int) bool { return at(open[i]) > at(open[j]) })
	sort.SliceStable(done, func(i, j int) bool { return done[i].DoneAt > done[j].DoneAt })
	done = done[:min(len(done), 10)]
	add := func() error { return u.taskDialog(core.Task{Kind: "card", ProjectID: p.ID}, true) }
	out := []W{head, hero(line(16,
		grow(u.big(strconv.Itoa(len(open)), "kartu belum selesai. Fitur, perbaikan bug, dan permintaan lain dicatat sebagai kartu.", true)),
		fix(vs(0, u.text(tBold, cWhite, dueOf(p.Due)), u.text(tBody, cOnPrimary, dur(p.Sec)+" tercatat")))))}
	if len(open)+len(done) == 0 {
		return append(out, u.empty("Belum ada kartu", "Tambahkan pekerjaan yang masuk sebagai kartu. Timer mencatat waktu ke kartu yang sedang Anda kerjakan.", u.btn("pFirstCard", "Tambah kartu pertama", bPrimary, add)))
	}
	rows := func(list []core.Task, when string) []W {
		var ws []W
		for _, t := range list {
			ws = append(ws, u.taskRow(t, rowOpt{time: u.spent(t), start: true, meta: join(stages[at(t)].label, labelName(t.Label), dueText(t.Due))}))
		}
		if len(ws) == 0 {
			ws = []W{u.text(tBody, cMuted, when)}
		}
		return ws
	}
	return append(out, hs(32, layout.Start,
		grow(u.section("Belum selesai", strconv.Itoa(len(open)), rows(open, "Semua kartu sudah selesai.")...)),
		grow(u.section("Baru selesai", "", rows(done, "Belum ada kartu yang selesai.")...))))
}

func dueText(v string) string {
	if v == "" {
		return ""
	}
	return "tenggat " + dmy(v)
}

func (u *ui) openCards(ms int64) int {
	n := 0
	for _, t := range u.st.Tasks {
		if t.MilestoneID == ms && t.Stage != "done" {
			n++
		}
	}
	return n
}

func (u *ui) projectPage() []W {
	p := u.project(u.view.id)
	if p == nil {
		return []W{u.head("Project", ""), u.empty("Project tidak ditemukan", "Project ini mungkin sudah diarsipkan.", u.btn("allProjects", "Semua project", bPrimary, u.goTo("projects")))}
	}
	edit := func() error { u.openForm(p); return nil }
	board := func() error { u.board = p.ID; u.open("kanban", 0); return nil }
	if p.Ongoing {
		add := func() error { return u.taskDialog(core.Task{Kind: "card", ProjectID: p.ID}, true) }
		return u.ongoingPage(p, u.head(p.Name, u.ws(p.WsID).Name+", project berjalan", u.btn("allProjects", "Semua project", bText, u.goTo("projects")),
			u.btn("editProject", "Ubah project", bAlt, edit), u.btn("openKanban", "Buka Kanban", bAlt, board), u.btn("pCard", "Tambah kartu", bPrimary, add)))
	}
	var rows []W
	cur := true
	for i, m := range p.Milestones {
		s, st := skin{}, tBody
		var info string
		if m.DoneAt != 0 {
			info = "Selesai " + dmy(dateOf(m.DoneAt))
		} else {
			n := u.openCards(m.ID)
			if info = join(when(m.Due != "", dueOf(m.Due)), when(n > 0, fmt.Sprintf("%d kartu belum selesai", n))); info == "" {
				info = "Belum ada kartu"
			}
			if cur {
				cur, s.bg, st = false, cSoft, tBold
			}
		}
		rows = append(rows, u.row(s, inset(10, 12, 10, 5), line(5,
			fix(u.check("ms/"+itoa(m.ID), fmt.Sprintf("Tandai milestone %d selesai", i+1), m.DoneAt != 0, func() error { return u.askMilestone(p.ID, i) })),
			grow(vs(0, u.text(st, cText, fmt.Sprintf("%d. %s", i+1, m.Name)), u.text(tSmall, cMuted, fmt.Sprintf("%s. Bobot %d%%", info, m.Weight)))),
			fix(u.text(tBold, cMuted, dur(m.Sec))))))
	}
	half := (len(rows) + 1) / 2
	return []W{
		u.head(p.Name, u.ws(p.WsID).Name, u.btn("allProjects", "Semua project", bText, u.goTo("projects")), u.btn("editProject", "Ubah project", bAlt, edit), u.btn("openKanban", "Buka Kanban", bAlt, board)),
		hero(vs(16, line(16, grow(u.big(fmt.Sprintf("%d%%", p.Progress), fmt.Sprintf("%d dari %d milestone selesai", doneCount(p), len(p.Milestones)), true)),
			fix(vs(0, u.text(tBold, cWhite, dueOf(p.Due)), u.text(tBody, cOnPrimary, dur(p.Sec)+" tercatat")))),
			u.segBar(p.Milestones, true, true))),
		hs(32, layout.Start, grow(vs(0, rows[:half]...)), grow(vs(0, rows[half:]...))),
	}
}

// askMilestone meminta konfirmasi sebelum persentase berubah.
func (u *ui) askMilestone(project int64, i int) error {
	p := u.project(project)
	m := p.Milestones[i]
	done := m.DoneAt == 0
	after := slices.Clone(p.Milestones)
	title, label := fmt.Sprintf("Batalkan milestone %d?", i+1), "Batalkan selesai"
	after[i].DoneAt = 0
	if done {
		title, label = fmt.Sprintf("Tandai milestone %d selesai?", i+1), "Tandai selesai"
		after[i].DoneAt = 1
	}
	extra := []W{vs(8, hs(8, layout.Baseline, fix(u.text(tBold, cMuted, fmt.Sprintf("%d%%", p.Progress))), fix(u.text(tBody, cMuted, "menjadi")),
		fix(u.text(tTitle, cPrimary, fmt.Sprintf("%d%%", core.Progress(after))))), u.segBar(after, false, false))}
	if n := u.openCards(m.ID); done && n > 0 {
		extra = append(extra, u.text(tBold, cWarn, fmt.Sprintf("%d kartu di milestone ini belum selesai. Kartu tetap ada di Kanban.", n)))
	}
	return u.confirm(title, m.Name+", "+dur(m.Sec)+" tercatat.", label, func() error { return u.svc.SetMilestoneDone(m.ID, done) }, extra...)
}

// ---- Formulir project ----

func msKey(part string, i int) string { return "pf/" + part + "/" + strconv.Itoa(i) }

func (u *ui) openForm(p *core.Project) {
	u.fErr = ""
	if p != nil {
		c := *p
		c.Milestones = slices.Clone(p.Milestones)
		u.form = &c
	} else {
		u.form = &core.Project{WsID: u.openWs()[0].ID}
		if a := u.st.Active; a != nil {
			u.form.WsID = a.WsID
		}
		u.resize(10)
	}
	u.writeForm()
	u.open("projectForm", 0)
	u.want, u.ready = "pf/name", ""
}

func (u *ui) writeForm() {
	u.set("pf/name", u.form.Name)
	for i, m := range u.form.Milestones {
		u.set(msKey("n", i), m.Name)
		u.set(msKey("w", i), strconv.Itoa(m.Weight))
	}
}

func (u *ui) readForm() {
	u.form.Name = u.val("pf/name")
	for i := range u.form.Milestones {
		m := &u.form.Milestones[i]
		m.Name = u.val(msKey("n", i))
		m.Weight, _ = strconv.Atoi(u.val(msKey("w", i)))
	}
}

// resize mengubah jumlah milestone dan membagi bobotnya rata.
func (u *ui) resize(n int) {
	f := u.form
	for len(f.Milestones) < n {
		f.Milestones = append(f.Milestones, core.Milestone{})
	}
	f.Milestones = f.Milestones[:n]
	for i := range f.Milestones {
		f.Milestones[i].Weight = 100 / n
		if i < 100%n {
			f.Milestones[i].Weight++
		}
	}
}

// reshape menyimpan ketikan, mengubah daftar milestone, lalu menulisnya kembali.
func (u *ui) reshape(f func()) func() error {
	return func() error { u.readForm(); f(); u.writeForm(); return nil }
}

func (u *ui) projectForm() []W {
	f := u.form
	n := len(f.Milestones)
	// Milestone yang sudah tersimpan akan hilang bila project diubah menjadi berjalan.
	lost := 0
	if old := u.project(f.ID); old != nil && f.Ongoing {
		lost = len(old.Milestones)
	}
	store := func() error {
		id, err := u.svc.SaveProject(*f)
		if err != nil {
			u.fErr = errText(err)
			u.list("main").Position = layout.Position{}
			return nil
		}
		u.open("project", id)
		return nil
	}
	save := func() error {
		u.readForm()
		if lost > 0 {
			return u.confirm("Jadikan project berjalan?", fmt.Sprintf("%d milestone dan status selesainya akan dihapus. Kartu tetap ada di Kanban tanpa milestone, dan jam yang tercatat tidak berubah.", lost), "Hapus milestone", store)
		}
		return store()
	}
	cancel := func() error {
		if f.ID != 0 {
			u.open("project", f.ID)
		} else {
			u.open("projects", 0)
		}
		return nil
	}
	title, name := "Buat project", "Simpan project"
	var archive, bad W
	wsPick := u.pick("pf/ws", "Workspace", u.wsOpts(), f.WsID, func(v int64) { f.WsID = v })
	if f.ID != 0 {
		title, name = "Ubah project", "Simpan perubahan"
		wsPick = u.labeled("Workspace", box(skin{bg: cSunken, r: 6}, inset(10, 12, 10, 12), full(u.cut(tBody, cMuted, u.ws(f.WsID).Name))))
		archive = hug(u.btn("pf/archive", "Arsipkan project", bDanger, func() error {
			return u.confirm("Arsipkan project ini?", "Project dan papan Kanban-nya hilang dari daftar. Jam yang sudah tercatat tetap muncul di rekap. Ini belum bisa dibatalkan dari aplikasi.", "Arsipkan", func() error {
				if err := u.svc.ArchiveProject(f.ID); err != nil {
					return err
				}
				u.open("projects", 0)
				return nil
			})
		}))
	}
	if u.fErr != "" {
		bad = u.text(tBold, cWarn, u.fErr)
	}
	h := func(v string) W { return u.text(tSmall, cMuted, v) }
	rows := []W{line(8, fix(wide(24, blank)), grow(h("Milestone")), fix(wide(148, h("Target"))), fix(wide(72, h("Bobot (%)"))), fix(wide(32, blank)))}
	sum := 0
	for i := range f.Milestones {
		w, _ := strconv.Atoi(u.val(msKey("w", i)))
		sum += w
		hint := "Nama milestone"
		if i == n-1 {
			hint = "Contoh: Selesai dan serah terima"
		}
		drop := W(blank)
		if n > 1 {
			drop = u.cross(msKey("x", i), fmt.Sprintf("Hapus milestone %d", i+1), u.reshape(func() {
				f.Milestones = slices.Delete(f.Milestones, i, i+1)
				u.resize(n - 1)
			}))
		}
		rows = append(rows, line(8, fix(wide(24, u.right(tBold, cMuted, strconv.Itoa(i+1)))),
			grow(u.input(field{key: msKey("n", i), hint: hint, enter: save})),
			fix(wide(148, u.date(msKey("d", i), "", f.Milestones[i].Due, i >= 3, func(v string) { f.Milestones[i].Due = v }))),
			fix(wide(72, u.input(field{key: msKey("w", i), only: "0123456789", enter: save}))), fix(wide(32, drop))))
	}
	total := cPrimary
	if sum != 100 {
		total = cWarn
	}
	add := u.reshape(func() { u.resize(n + 1); u.want = msKey("n", n) })
	even := u.reshape(func() { u.resize(n) })
	rows = append(rows, line(8, fix(u.btn("pf/add", "Tambah milestone", bText, add)), fix(u.btn("pf/even", "Bagi rata bobot", bText, even)), grow(blank),
		fix(u.text(tBold, cText, "Total bobot")), fix(u.text(tBold, total, fmt.Sprintf("%d%%", sum)))))
	withMs := u.reshape(func() {
		f.Ongoing = false
		if len(f.Milestones) == 0 {
			u.resize(10)
		}
	})
	kind := u.labeled("Jenis project", vs(8,
		u.choice("pf/kind/ms", "Dengan milestone", "Persentase naik setiap milestone selesai.", !f.Ongoing, withMs),
		u.choice("pf/kind/run", "Project berjalan", "Tanpa milestone, untuk maintenance rutin. Fitur dan bug masuk ke Kanban.", f.Ongoing, u.reshape(func() { f.Ongoing = true }))))
	left := vs(16, u.input(field{key: "pf/name", label: "Nama project", hint: "Contoh: Project A", enter: save}), wsPick, kind,
		u.date("pf/due", "Target selesai (opsional)", f.Due, false, func(v string) { f.Due = v }))
	if f.Ongoing {
		info := "Project berjalan tidak punya milestone dan persentase. Setiap fitur baru, perbaikan bug, atau permintaan lain dicatat sebagai kartu di Kanban, dengan jenisnya masing-masing."
		rows = []W{panel(vs(8, u.text(tHead, cText, "Tanpa milestone"), u.text(tBody, cMuted, info)))}
		if lost > 0 {
			rows = append(rows, u.text(tBold, cWarn, fmt.Sprintf("%d milestone project ini akan dihapus saat disimpan. Kartunya tetap ada.", lost)))
		}
		left = vs(16, left, archive)
	} else {
		left = vs(16, left,
			u.chips("pf/count", "Jumlah milestone", []opt{{3, "3"}, {5, "5"}, {8, "8"}, {10, "10"}}, int64(n), func(v int64) { u.reshape(func() { u.resize(int(v)) })() }),
			u.text(tSmall, cMuted, "Mengganti jumlah akan membagi bobot rata. Besarkan bobot untuk milestone yang lebih berat."), archive)
	}
	return []W{
		vs(16, u.head(title, "", u.btn("pf/cancel", "Batal", bText, cancel), u.btn("pf/save", name, bPrimary, save)), bad),
		func(gtx C) D {
			side := unit.Dp(320)
			if gtx.Constraints.Max.X < gtx.Dp(880) {
				side = 240
			}
			return hs(32, layout.Start, fix(wide(side, left)), grow(vs(8, rows...)))(gtx)
		},
	}
}

// ---- Kanban ----

func (u *ui) kanban() []W {
	if len(u.st.Projects) == 0 {
		return []W{u.head("Kanban", ""), u.empty("Belum ada project", "Kartu Kanban selalu milik satu project. Buat project dulu.", u.btn("allProjects", "Buka Project", bPrimary, u.goTo("projects")))}
	}
	if u.project(u.board) == nil {
		u.board = u.st.Projects[0].ID
		for _, p := range u.st.Projects {
			if a := u.st.Active; a != nil && p.WsID == a.WsID {
				u.board = p.ID
				break
			}
		}
	}
	p := u.project(u.board)
	var list []opt
	for _, x := range u.st.Projects {
		list = append(list, opt{x.ID, x.Name + " (" + u.ws(x.WsID).Name + ")"})
	}
	add := func() error { return u.taskDialog(core.Task{Kind: "card", ProjectID: p.ID}, true) }
	head := u.head("Kanban", "", u.text(tSmall, cText, "Project"), wide(260, u.pick("board", "", list, p.ID, func(v int64) { u.board = v })), u.btn("newCard", "Tambah kartu", bPrimary, add))
	cols := make([][]core.Task, len(stages))
	total := 0
	for _, t := range u.st.Tasks {
		if t.Kind == "card" && t.ProjectID == p.ID {
			i := slices.IndexFunc(stages, func(s stage) bool { return s.key == t.Stage })
			cols[i] = append(cols[i], t)
			total++
		}
	}
	if total == 0 {
		return []W{head, u.empty("Belum ada kartu di project ini", "Pecah pekerjaan menjadi kartu. Timer mencatat waktu ke kartu yang sedang Anda kerjakan.", u.btn("firstCard", "Tambah kartu pertama", bPrimary, add))}
	}
	return []W{head, func(gtx C) D { return u.drawBoard(gtx, p, cols) }}
}

func (u *ui) drawBoard(gtx C, p *core.Project, cols [][]core.Task) D {
	space, n := gtx.Dp(16), len(cols)
	w := (gtx.Constraints.Max.X - space*(n-1)) / n
	h := max(gtx.Dp(320), u.pageH-gtx.Dp(32+40+24+32))
	calls := make([]op.CallOp, n)
	for i, list := range cols {
		ws := []W{pad(layout.UniformInset(4), line(8, grow(u.text(tBold, cText, stages[i].label)), fix(u.text(tBody, cMuted, strconv.Itoa(len(list))))))}
		for _, t := range list {
			ws = append(ws, u.card(p, t, i, w+space))
		}
		g := gtx
		g.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, math.MaxInt32/4)}
		m := op.Record(gtx.Ops)
		d := layout.UniformInset(8).Layout(g, full(vs(8, ws...)))
		calls[i] = m.Stop()
		h = max(h, d.Size.Y)
	}
	for i, c := range calls {
		off := op.Offset(image.Pt(i*(w+space), 0)).Push(gtx.Ops)
		fill(gtx, cSunken, 0, 0, w, h, gtx.Dp(10))
		if u.drag.id != 0 && u.drag.over == i {
			outline(gtx, clip.UniformRRect(image.Rect(0, 0, w, h), gtx.Dp(10)), cPrimary, 2)
		}
		c.Add(gtx.Ops)
		off.Pop()
	}
	return D{Size: image.Pt(gtx.Constraints.Max.X, h)}
}

// card bisa digeser dengan mouse. Dengan keyboard, tahap diubah dari detail kartu.
func (u *ui) card(p *core.Project, t core.Task, col, stride int) W {
	late := t.Due != "" && t.Due < u.st.Today && t.Stage != "done"
	due, dueFg := "", cMuted
	switch {
	case late:
		due, dueFg = "Lewat "+dmy(t.Due), cWarn
	case t.Due == u.st.Today:
		due = "Hari ini"
	case t.Due != "":
		due = dmy(t.Due)
	}
	var ms W
	if i := slices.IndexFunc(p.Milestones, func(m core.Milestone) bool { return m.ID == t.MilestoneID }); i >= 0 {
		ms = u.cut(tSmall, cMuted, fmt.Sprintf("Milestone %d: %s", i+1, p.Milestones[i].Name))
	}
	if name := labelName(t.Label); name != "" {
		fg := map[string]color.NRGBA{"feature": cPrimary, "bug": cWarn}[t.Label]
		if fg == (color.NRGBA{}) {
			fg = cText
		}
		tag := box(skin{bg: cSunken, r: 4}, inset(2, 6, 2, 6), u.cut(tSmall, fg, name))
		if ms == nil {
			ms = hug(tag)
		} else {
			ms = line(8, fix(tag), grow(ms))
		}
	}
	look := func(h bool) W {
		s := skin{cSurface, cBorder, 1, 6}
		if h {
			s.border = cStrong
		}
		if u.onTask(t.ID) {
			s.border, s.width = cPrimary, 2
		}
		spent := u.text(tSmall, cMuted, u.spent(t)+when(t.EstMin > 0, " dari "+hours(t.EstMin)))
		foot := line(8, grow(u.cut(tSmall, dueFg, due)), fix(spent))
		if due != "" && stride < u.px(210) {
			foot = vs(2, u.text(tSmall, dueFg, due), spent)
		}
		return box(s, layout.UniformInset(12), full(vs(12, u.text(tBold, cText, t.Title), ms, foot)))
	}
	return func(gtx C) D {
		g := u.drags[t.ID]
		if g == nil {
			g = new(gesture.Drag)
			u.drags[t.ID] = g
		}
		for {
			e, ok := g.Update(gtx.Metric, gtx.Source, gesture.Both)
			if !ok {
				break
			}
			switch e.Kind {
			case pointer.Press:
				u.drag.x, u.drag.y = e.Position.X, e.Position.Y
			case pointer.Drag:
				dx, dy := e.Position.X-u.drag.x, e.Position.Y-u.drag.y
				if u.drag.id == 0 && dx*dx+dy*dy < 64 {
					continue
				}
				u.drag.id = t.ID
				at := float32(col*stride+gtx.Dp(8)) + e.Position.X
				u.drag.over = max(0, min(len(stages)-1, int(at)/stride))

				u.drag.at = image.Pt(int(dx), int(dy))
			case pointer.Release:
				if u.drag.id == t.ID && u.drag.over != col {
					to := stages[u.drag.over].key
					u.todo = func() error { return u.svc.SetStage(t.ID, to) }
				}
				u.drag.id = 0
			case pointer.Cancel:
				u.drag.id = 0
			}
		}
		m := op.Record(gtx.Ops)
		d := u.press("card/"+itoa(t.ID), t.Title, func() error { return u.taskDialog(t, false) }, look)(gtx)
		call := m.Stop()
		defer clip.Rect{Max: d.Size}.Push(gtx.Ops).Pop()
		g.Add(gtx.Ops)
		call.Add(gtx.Ops)
		if u.drag.id == t.ID {
			r := op.Record(gtx.Ops)
			off := op.Offset(u.drag.at).Push(gtx.Ops)
			look(true)(gtx.Disabled())
			off.Pop()
			op.Defer(gtx.Ops, r.Stop())
		}
		return d
	}
}

// ---- To-do ----

func (u *ui) todoPage() []W {
	if len(u.openWs()) == 0 {
		return []W{u.head("To-do", ""), u.empty("Belum ada workspace", "To-do selalu milik satu workspace.", u.btn("firstWs", "Tambah workspace pertama", bPrimary, u.newWs))}
	}
	if w := u.ws(u.todoWs); w.ID == 0 || w.Archived {
		u.todoWs = u.openWs()[0].ID
		if a := u.st.Active; a != nil {
			u.todoWs = a.WsID
		}
	}
	today, tom := u.st.Today, addDays(u.st.Today, 1)
	names := []string{"Terlambat", "Hari ini", "Besok", "Nanti", "Tanpa tanggal"}
	groups := make([][]W, len(names))
	var done []core.Task
	for _, t := range u.st.Tasks {
		if t.Kind != "todo" || !u.visible(t) {
			continue
		}
		if t.Stage == "done" {
			if dateOf(t.DoneAt) >= addDays(today, -6) {
				done = append(done, t)
			}
			continue
		}
		g := 3
		switch {
		case t.Due == "":
			g = 4
		case t.Due < today:
			g = 0
		case t.Due == today:
			g = 1
		case t.Due == tom:
			g = 2
		}
		groups[g] = append(groups[g], u.taskRow(t, rowOpt{time: u.spent(t), meta: join(u.ws(t.WsID).Name, when(g == 0 || g == 3, dmy(t.Due))), start: true}))
	}
	var left []W
	for i, g := range groups {
		if len(g) > 0 {
			left = append(left, u.section(names[i], "", g...))
		}
	}
	if len(left) == 0 {
		left = []W{u.text(tBody, cMuted, "Tidak ada to-do yang menunggu. Tulis yang baru di atas.")}
	}
	sort.SliceStable(done, func(i, j int) bool { return done[i].DoneAt > done[j].DoneAt })
	var right []W
	for _, t := range done {
		right = append(right, u.taskRow(t, rowOpt{time: dur(t.Sec), meta: u.ws(t.WsID).Name}))
	}
	if len(right) == 0 {
		right = []W{u.text(tBody, cMuted, "Belum ada.")}
	}
	add := func() error {
		if _, err := u.svc.SaveTask(core.Task{WsID: u.todoWs, Kind: "todo", Title: u.val("todo/title"), Due: u.todoAt}); err != nil {
			return err
		}
		u.set("todo/title", "")
		u.want, u.ready = "todo/title", ""
		return nil
	}
	return []W{
		u.head("To-do", ""),
		hs(8, layout.End, grow(u.input(field{key: "todo/title", label: "To-do baru", hint: "Tulis tugas, lalu tekan Enter", enter: add})),
			fix(wide(180, u.pick("todo/ws", "Workspace", u.wsOpts(), u.todoWs, func(v int64) { u.todoWs = v }))),
			fix(wide(150, u.date("todo/due", "Tenggat", u.todoAt, false, func(v string) { u.todoAt = v }))),
			fix(u.btn("todo/add", "Tambah to-do", bPrimary, add))),
		hs(32, layout.Start, flex(.66, vs(24, left...)), flex(.34, u.section("Selesai 7 hari terakhir", "", right...))),
	}
}

// ---- Adhoc ----

func (u *ui) adhocPage() []W {
	var list []core.Task
	for _, t := range u.st.Tasks {
		if t.Kind == "adhoc" && u.visible(t) {
			list = append(list, t)
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].CreatedAt > list[j].CreatedAt })
	list = list[:min(50, len(list))]
	var rows []W
	for _, t := range list {
		var to func() error
		for _, p := range u.st.Projects {
			if p.WsID == t.WsID {
				to = func() error {
					return u.taskDialog(core.Task{Kind: "card", Title: t.Title, ProjectID: p.ID, WsID: t.WsID}, true)
				}
				break
			}
		}
		rows = append(rows, u.taskRow(t, rowOpt{time: u.spent(t), start: true, extra: u.btn("toCard/"+itoa(t.ID), "Jadikan kartu", bText.slim(), to),
			meta: join(u.ws(t.WsID).Name, dmy(dateOf(t.CreatedAt)), when(t.Requester != "", "diminta "+t.Requester))}))
	}
	if len(rows) == 0 {
		rows = []W{u.text(tBody, cMuted, "Belum ada pekerjaan adhoc yang tercatat.")}
	}
	add := func() error {
		if err := u.svc.StartAdhoc(u.val("adhoc/title"), strings.TrimSpace(u.val("adhoc/req"))); err != nil {
			return err
		}
		u.set("adhoc/title", "")
		u.set("adhoc/req", "")
		return nil
	}
	form := box(skin{cSurface, cBorder, 1, 10}, layout.UniformInset(24), full(line(8, grow(u.text(tBody, cText, "Clock-in dulu untuk mencatat pekerjaan adhoc.")), fix(u.btn("adhoc/in", "Clock-in", bPrimary, u.goTo("today"))))))
	if u.st.Active != nil {
		form = hs(8, layout.End, grow(u.input(field{key: "adhoc/title", label: "Yang dikerjakan", hint: "Contoh: kirim ulang logo ke percetakan", enter: add})),
			fix(wide(220, u.input(field{key: "adhoc/req", label: "Diminta oleh (opsional)", hint: "Nama orang atau tim", enter: add}))),
			fix(u.btn("adhoc/add", "Mulai sekarang", bPrimary, add)))
	}
	out := []W{u.head("Adhoc", "Pekerjaan mendadak di luar project dan to-do."), form}
	if r := u.recap.data; r != nil {
		sum := int64(0)
		for _, x := range r.Rows {
			sum += x.Adhoc
		}
		out = append(out, hs(8, layout.Baseline, fix(u.text(tTitle, cText, dur(sum))), grow(u.text(tBody, cMuted, "dari "+dur(r.Total)+" jam kerja minggu ini"))))
	}
	return append(out, vs(0, rows...))
}

// ---- Rekap ----

type recapState struct {
	kind, anchor string
	data         *core.Recap
	err          string
	at           int64
}

func (u *ui) loadRecap() {
	r := &u.recap
	if r.kind == "" {
		r.kind, r.anchor = "week", u.st.Today
	}
	kind, anchor := r.kind, r.anchor
	if u.view.name == "adhoc" {
		kind, anchor = "week", u.st.Today
	}
	data, err := u.svc.Recap(kind, anchor)
	r.data, r.err, r.at = data, "", u.t
	if err != nil {
		r.err = errText(err)
	}
}

var wsColors = []color.NRGBA{hex(0x1f4d3a), hex(0x7fa58c), hex(0xcdbb8c), hex(0x8a5a3c), hex(0x5f7f95), hex(0xb98a7a)}

func (u *ui) color(ws int64) color.NRGBA {
	i := slices.IndexFunc(u.st.Workspaces, func(w core.Workspace) bool { return w.ID == ws })
	return wsColors[max(0, i)%len(wsColors)]
}

func (u *ui) recapPage() []W {
	r, week := u.recap.data, u.recap.kind == "week"
	label := ""
	if r != nil {
		a, b := day(r.From), day(r.To)
		label = fmt.Sprintf("%s %d", months[a.Month()-1], a.Year())
		if week {
			label = fmt.Sprintf("%d%s sampai %s %d", a.Day(), when(a.Month() != b.Month(), " "+months[a.Month()-1]), dmy(r.To), b.Year())
		}
	}
	step := func(n int) func() error {
		return func() error {
			d := day(u.recap.anchor)
			if week {
				u.recap.anchor = ymd(d.AddDate(0, 0, 7*n))
			} else {
				u.recap.anchor = ymd(d.AddDate(0, n, 1-d.Day()))
			}
			return nil
		}
	}
	kind, next := int64(0), step(1)
	if !week {
		kind = 1
	}
	if r == nil || r.To >= u.st.Today {
		next = nil
	}
	setKind := func(v int64) { u.recap.kind, u.recap.anchor = []string{"week", "month"}[v], u.st.Today }
	head := u.head("Rekap waktu", "", u.chips("kind", "", []opt{{0, "Minggu"}, {1, "Bulan"}}, kind, setKind),
		u.btn("recap/prev", "Sebelumnya", bText, step(-1)), u.text(tBold, cText, label), u.btn("recap/next", "Berikutnya", bText, next))
	if u.recap.err != "" || r == nil {
		return []W{head, u.empty("Rekap tidak bisa dimuat", u.recap.err+". Sesi yang sedang berjalan tetap dihitung.", u.btn("recap/again", "Muat ulang", bPrimary, func() error { return nil }))}
	}
	if r.Total == 0 {
		var in W
		if u.st.Active == nil {
			in = u.btn("recap/in", "Clock-in", bPrimary, u.goTo("today"))
		}
		return []W{head, u.empty("Belum ada jam kerja pada "+label, "Jam kerja muncul di sini setelah Anda clock-in.", in)}
	}
	target := int64(0)
	for _, w := range u.openWs() {
		target += int64(w.TargetMin) * 60
	}
	that := " ini"
	if r.To < u.st.Today {
		that = " itu"
	}
	info := "tercatat bulan" + that + when(target > 0, ". Garis tegak menandai target "+dur(target)+" per minggu")
	if week {
		info = "tercatat minggu" + that
		if target > 0 {
			info = "dari target " + dur(target) + " minggu" + that
		}
	}
	bars := u.weekBars(r)
	if !week {
		bars = u.monthBars(r, target)
	}
	return []W{head, panel(vs(16, hs(8, layout.Baseline, fix(u.text(tTitle, cText, dur(r.Total))), grow(u.text(tBody, cMuted, info))), bars)), u.recapTable(r, week, target)}
}

func (u *ui) barRow(name string, total int64, bar W) W {
	st, fg := tBody, cMuted
	if total > 0 {
		st, fg = tBold, cText
	}
	return line(16, fix(wide(96, u.text(tBody, cText, name))), grow(bar), fix(wide(64, u.right(st, fg, dur(total)))))
}

func (u *ui) weekBars(r *core.Recap) W {
	lo, hi := 8, 18
	for _, b := range r.Buckets {
		for _, s := range b.Segs {
			lo, hi = min(lo, s.From/60), max(hi, (s.To+59)/60)
		}
	}
	x := func(m, w int) int { return (m - lo*60) * w / ((hi - lo) * 60) }
	axis := func(gtx C) D {
		w := gtx.Constraints.Max.X
		for _, v := range ticks(lo, hi) {
			u.at(gtx, x(v*60, w), 0, w, u.text(tSmall, cMuted, fmt.Sprintf("%02d.00", v)))
		}
		return D{Size: image.Pt(w, gtx.Dp(16))}
	}
	rows := []W{line(16, fix(wide(96, u.text(tSmall, cMuted, "Hari"))), grow(axis), fix(wide(64, u.right(tSmall, cMuted, "Total"))))}
	for _, b := range r.Buckets {
		rows = append(rows, u.barRow(days[day(b.From).Weekday()], b.Total, func(gtx C) D {
			w, h := gtx.Constraints.Max.X, gtx.Dp(14)
			fill(gtx, cSunken, 0, 0, w, h, gtx.Dp(3))
			for _, s := range b.Segs {
				fill(gtx, u.color(s.WsID), x(s.From, w), 0, max(x(s.From, w)+1, x(s.To, w)-1), h, gtx.Dp(3))
			}
			return D{Size: image.Pt(w, h)}
		}))
	}
	return vs(12, rows...)
}

func (u *ui) monthBars(r *core.Recap, target int64) W {
	top := max(1, target)
	for _, b := range r.Buckets {
		top = max(top, b.Total)
	}
	var rows []W
	for _, b := range r.Buckets {
		rows = append(rows, u.barRow(fmt.Sprintf("%d sampai %d", day(b.From).Day(), day(b.To).Day()), b.Total, func(gtx C) D {
			w, h, lift := gtx.Constraints.Max.X, gtx.Dp(14), gtx.Dp(4)
			fill(gtx, cSunken, 0, lift, w, lift+h, gtx.Dp(3))
			sum := int64(0)
			for _, x := range b.PerWs {
				a := int(sum * int64(w) / top)
				sum += x.Sec
				fill(gtx, u.color(x.WsID), a, lift, max(a+1, int(sum*int64(w)/top)-1), lift+h, gtx.Dp(3))
			}
			if target > 0 {
				e := int(target * int64(w) / top)
				fill(gtx, cText, e-gtx.Dp(2), 0, e, h+2*lift, 0)
			}
			return D{Size: image.Pt(w, h+2*lift)}
		}))
	}
	return vs(8, rows...)
}

func (u *ui) recapTable(r *core.Recap, week bool, target int64) W {
	rowOf := func(st style, head bool, sw W, vals ...string) W {
		c := cText
		if head {
			c = cMuted
		}
		cells := []cell{flex(2, line(12, fix(sw), grow(u.label(st, c, vals[0], 1, text.Start))))}
		for i, v := range vals[1:] {
			s := st
			if i == 4 && !head {
				s = tBold
			}
			cells = append(cells, grow(u.right(s, c, v)))
		}
		return u.row(skin{}, inset(8, 6, 8, 0), line(0, cells...))
	}
	names := []string{"Workspace", "Project", "To-do", "Adhoc", "Tanpa tugas", "Total"}
	if week {
		names = append(names, "Target")
	}
	rows := []W{rowOf(tSmall, true, nil, names...)}
	all, seen := core.RecapRow{}, map[int64]bool{}
	list := slices.Clone(r.Rows)
	for _, x := range r.Rows {
		seen[x.WsID] = true
		all.Project, all.Todo, all.Adhoc, all.None, all.Total = all.Project+x.Project, all.Todo+x.Todo, all.Adhoc+x.Adhoc, all.None+x.None, all.Total+x.Total
	}
	for _, w := range u.openWs() {
		if !seen[w.ID] {
			list = append(list, core.RecapRow{WsID: w.ID})
		}
	}
	vals := func(name string, x core.RecapRow, target int64) []string {
		out := []string{name, dur(x.Project), dur(x.Todo), dur(x.Adhoc), dur(x.None), dur(x.Total)}
		if week {
			out = append(out, when(target > 0, dur(target)))
		}
		return out
	}
	for _, x := range list {
		w := u.ws(x.WsID)
		sw := func(gtx C) D {
			n := gtx.Dp(14)
			fill(gtx, u.color(x.WsID), 0, 0, n, n, gtx.Dp(3))
			return D{Size: image.Pt(n, n)}
		}
		rows = append(rows, rowOf(tBody, false, sw, vals(w.Name, x, int64(w.TargetMin)*60)...))
	}
	return vs(0, append(rows, rowOf(tBold, false, nil, vals("Semua workspace", all, target)...))...)
}
