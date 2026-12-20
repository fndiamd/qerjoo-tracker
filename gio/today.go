package main

import (
	"fmt"
	"image"
	"sort"

	"qerjoo/core"

	"gioui.org/layout"
	"gioui.org/op"
)

type seg struct {
	from, to int64
	kind     string // "" tercatat, "plan" rencana, "late" belum dikonfirmasi
}

func (u *ui) activeSegs() []seg {
	a, t := u.st.Active, min(u.t, u.st.Active.PlannedEnd)
	var out []seg
	for _, s := range u.st.TodaySpans {
		if s.End <= a.Start {
			out = append(out, seg{s.Start, s.End, ""})
		}
	}
	return append(out, seg{t, a.PlannedEnd, "plan"}, seg{a.Start, t, ""})
}

func (u *ui) todaySegs() []seg {
	var out []seg
	for _, s := range u.st.TodaySpans {
		out = append(out, seg{s.Start, s.End, ""})
	}
	return out
}

// ticks memilih jam yang ditulis di bawah garis hari.
func ticks(lo, hi int) []int {
	step := 2
	if hi-lo > 14 {
		step = 4
	}
	var out []int
	for v := lo; v < hi; v += step {
		if v == lo || hi-v >= step/2 {
			out = append(out, v)
		}
	}
	return append(out, hi)
}

// at menulis teks dengan titik tengah di x, tetap di dalam lebar w.
func (u *ui) at(gtx C, x, y, w int, t W) {
	gtx.Constraints = layout.Constraints{Max: gtx.Constraints.Max}
	m := op.Record(gtx.Ops)
	d := t(gtx)
	call := m.Stop()
	defer op.Offset(image.Pt(min(max(0, x-d.Size.X/2), w-d.Size.X), y)).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
}

// ruler adalah garis hari dari jam 08 sampai 18, melebar bila ada sesi di luar itu.
func (u *ui) ruler(segs []seg, mark int64, labels, onGreen bool) W {
	return func(gtx C) D {
		track, solid, tip, small := cSunken, cPrimary, cText, cMuted
		if onGreen {
			track, solid, tip, small = cHover, cMint, cWhite, cOnPrimary
		}
		base := day(u.st.Today).Unix()
		h := func(t int64) float64 { return min(24, max(0, float64(t-base)/3600)) }
		lo, hi := min(8, int(h(mark))), max(18, int(h(mark)+.9999))
		for _, s := range segs {
			lo, hi = min(lo, int(h(s.from))), max(hi, int(h(s.to)+.9999))
		}
		w := gtx.Constraints.Max.X
		x := func(v float64) int { return int((v - float64(lo)) / float64(hi-lo) * float64(w)) }
		y0 := gtx.Dp(4)
		if labels {
			y0 = gtx.Dp(22)
		}
		y1, r := y0+gtx.Dp(12), gtx.Dp(3)
		fill(gtx, track, 0, y0, w, y1, r)
		for _, s := range segs {
			a, b := x(h(s.from)), x(h(s.to))
			switch s.kind {
			case "plan":
				dashes(gtx, solid, image.Rect(a, y0, b, y1))
			case "late":
				fill(gtx, cWarn, a, y0, b, y1, r)
			default:
				fill(gtx, solid, a, y0, b, y1, r)
			}
		}
		m := min(max(gtx.Dp(1), x(h(mark))), w-gtx.Dp(1))
		fill(gtx, tip, m-gtx.Dp(1), y0-gtx.Dp(4), m+gtx.Dp(1), y1+gtx.Dp(4), 0)
		if !labels {
			return D{Size: image.Pt(w, y1+gtx.Dp(4))}
		}
		u.at(gtx, m, 0, w, u.text(tSmall, tip, clock(mark)))
		for _, v := range ticks(lo, hi) {
			u.at(gtx, x(float64(v)), y1+gtx.Dp(4), w, u.text(tSmall, small, fmt.Sprintf("%02d.00", v)))
		}
		return D{Size: image.Pt(w, y1+gtx.Dp(20))}
	}
}

// ---- Hari ini ----

func (u *ui) today() []W {
	d := day(u.st.Today)
	title := fmt.Sprintf("%s, %d %s", days[d.Weekday()], d.Day(), months[d.Month()-1])
	switch {
	case len(u.openWs()) == 0:
		return []W{u.head(title, ""), u.empty("Mulai dari satu workspace", "Workspace adalah instansi, klien, atau tim tempat Anda bekerja. Jam kerja, project, dan tugas dicatat terpisah untuk tiap workspace.", u.btn("firstWs", "Tambah workspace pertama", bPrimary, u.newWs))}
	case u.st.Active != nil:
		return u.activeView(title)
	case u.st.Last != nil && !u.again:
		return u.doneView(title)
	}
	return u.idleView(title)
}

// big menaruh angka besar di samping keterangannya.
func (u *ui) big(value, info string, onGreen bool) W {
	a, b := cText, cMuted
	if onGreen {
		a, b = cWhite, cOnPrimary
	}
	return hs(8, layout.Baseline, fix(u.text(tDisplay, a, value)), grow(u.text(tBody, b, info)))
}

func (u *ui) activeView(title string) []W {
	a := u.st.Active
	seen := map[int64]bool{}
	var list []core.Task
	for _, x := range u.st.ActiveTime {
		if t := u.task(x.TaskID); t != nil {
			seen[t.ID] = true
			list = append(list, *t)
		}
	}
	for _, t := range u.st.Tasks {
		if t.WsID == a.WsID && u.dueNow(t) && !seen[t.ID] {
			list = append(list, t)
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].ID == a.TaskID && list[j].ID != a.TaskID })
	var rows []W
	if a.TaskID == 0 {
		rows = append(rows, pad(inset(8, 0, 8, 0), u.text(tBody, cMuted, "Timer berjalan tanpa tugas. Tekan Mulai pada tugas yang sedang Anda kerjakan.")))
	}
	for _, t := range list {
		n := u.inSession(t.ID)
		v := dur(n)
		if t.ID == a.TaskID {
			v = u.running(n)
		}
		rows = append(rows, u.taskRow(t, rowOpt{time: v, start: true}))
	}
	if len(list) == 0 {
		rows = append(rows, u.text(tBody, cMuted, "Belum ada tugas untuk hari ini di workspace ini."))
	}
	if n := u.inSession(0); n >= 60 {
		rows = append(rows, u.noTask(dur(n)))
	}
	add := func() error {
		err := u.svc.StartAdhoc(u.val("t/adhoc"), "")
		if err == nil {
			u.set("t/adhoc", "")
		}
		return err
	}
	mini := func() error { u.setMini(true); return nil }
	worked := min(u.t, a.PlannedEnd) - a.Start
	side := 336
	return []W{
		u.head(title, "", u.text(tBody, cMuted, "Clock-in "+clock(a.Start)+", tercatat "+u.running(worked))),
		hero(vs(16, line(8,
			grow(vs(0, u.text(tBold, cWhite, u.ws(a.WsID).Name), u.big(u.left(), "tersisa sampai "+clock(a.PlannedEnd), true))),
			fix(u.btn("mini", "Timer mini", bLight, mini)), fix(u.btn("extend", "Tambah jam", bLight, u.extendDialog)), fix(u.btn("out", "Clock-out", bLight, u.summary))),
			u.ruler(u.activeSegs(), min(u.t, a.PlannedEnd), true, true))),
		func(gtx C) D {
			if gtx.Constraints.Max.X < gtx.Dp(880) {
				side = 280
			}
			return hs(32, layout.Start, grow(u.section("Tugas sesi ini", "Waktu di sesi ini", rows...)),
				fix(wide(dp(side), vs(16, u.text(tHead, cText, "Ada permintaan mendadak?"),
					u.input(field{key: "t/adhoc", label: "Yang dikerjakan", hint: "Contoh: perbaiki banner promo", enter: add}),
					hug(u.btn("t/adhocBtn", "Catat adhoc", bAlt, add)),
					u.text(tSmall, cMuted, "Timer pindah ke tugas ini. Tugas sebelumnya dijeda.")))))(gtx)
		},
	}
}

var durations = []opt{{60, "1 jam"}, {120, "2 jam"}, {180, "3 jam"}, {240, "4 jam"}}

func (u *ui) idleView(title string) []W {
	var list []core.Task
	for _, t := range u.st.Tasks {
		if u.dueNow(t) {
			list = append(list, t)
		}
	}
	choose := func(w core.Workspace) { u.ci.ws, u.ci.min, u.ci.task = w.ID, int64(w.DefaultMin), 0 }
	if w := u.ws(u.ci.ws); w.ID == 0 || w.Archived {
		choose(u.openWs()[0])
		if l := u.st.Last; l != nil && !u.ws(l.WsID).Archived {
			choose(u.ws(l.WsID))
		}
	}
	left := []W{u.text(tHead, cText, "Bekerja di workspace mana?")}
	for _, w := range u.openWs() {
		n := 0
		for _, t := range list {
			if t.WsID == w.ID {
				n++
			}
		}
		info := "Belum ada tugas hari ini"
		if n > 0 {
			info = fmt.Sprintf("%d tugas untuk hari ini", n)
		}
		left = append(left, u.choice("ci/ws/"+itoa(w.ID), w.Name, info, w.ID == u.ci.ws, func() error { choose(w); return nil }))
	}
	tasks := []opt{{0, "Pilih nanti"}}
	for _, t := range u.st.Tasks {
		if t.WsID == u.ci.ws && t.Stage != "done" && u.visible(t) {
			tasks = append(tasks, opt{t.ID, t.Title + " (" + kinds[t.Kind] + ")"})
		}
	}
	end, pick := u.t+u.ci.min*60, u.ci.min
	var bad W
	if v := u.val("ci/end"); v != "" {
		pick = 0
		if e, err := endFrom(v, u.t); err != nil {
			bad, end = u.text(tBold, cWarn, errText(err)), u.t
		} else {
			end = e
		}
	}
	label := "Clock-in sampai " + clock(end) + when(dateOf(end) != u.st.Today, " besok")
	in := func() error {
		e, err := end, error(nil)
		if v := u.val("ci/end"); v != "" {
			e, err = endFrom(v, u.now().Unix())
		} else {
			e = u.now().Unix() + u.ci.min*60
		}
		if err != nil {
			return err
		}
		if err := u.svc.ClockIn(u.ci.ws, e, u.ci.task); err != nil {
			return err
		}
		u.again, u.ci.ws = false, 0
		u.set("ci/end", "")
		return nil
	}
	button := u.btn("clockin", label, bPrimary, in)
	if bad != nil {
		button = u.btn("clockin", "Clock-in", bPrimary, nil)
	}
	var rows []W
	for _, t := range list {
		rows = append(rows, u.taskRow(t, rowOpt{time: when(t.EstMin > 0, hours(t.EstMin)), meta: u.ws(t.WsID).Name + ", " + u.meta(t)}))
	}
	if len(rows) == 0 {
		rows = []W{u.text(tBody, cMuted, "Belum ada tugas dengan tenggat hari ini. Tambahkan di To-do atau Kanban.")}
	}
	return []W{
		u.head(title, "", u.text(tBody, cMuted, clock(u.t))),
		panel(hs(32, layout.Start, flex(.4, vs(8, left...)), flex(.6, vs(16, u.text(tHead, cText, "Berapa lama?"),
			u.chips("ci/min", "Durasi", durations, pick, func(v int64) { u.ci.min = v; u.set("ci/end", "") }),
			hs(16, layout.Start, fix(wide(170, u.input(field{key: "ci/end", label: "Atau tentukan jam selesai", hint: "Contoh: 16.30", only: "0123456789.:", enter: in}))),
				grow(u.pick("ci/task", "Mulai dengan tugas (opsional)", tasks, u.ci.task, func(v int64) { u.ci.task = v }))),
			u.ruler(append(u.todaySegs(), seg{u.t, end, "plan"}), u.t, true, false), bad, hug(button))))),
		u.section("Direncanakan hari ini", "Estimasi", rows...),
	}
}

func (u *ui) doneView(title string) []W {
	l := u.st.Last
	seen := map[int64]bool{}
	var rows, rest []W
	for _, x := range l.Tasks {
		if t := u.task(x.TaskID); t != nil {
			seen[t.ID] = true
			rows = append(rows, u.taskRow(*t, rowOpt{time: dur(x.Sec)}))
		} else {
			rows = append(rows, u.noTask(dur(x.Sec)))
		}
	}
	for _, t := range u.st.Tasks {
		if u.dueNow(t) && !seen[t.ID] {
			rest = append(rest, u.taskRow(t, rowOpt{time: when(t.EstMin > 0, hours(t.EstMin)), meta: u.ws(t.WsID).Name + ", " + u.meta(t)}))
		}
	}
	var note W
	if l.Note != "" {
		note = u.text(tBody, cText, "Catatan: "+l.Note)
	}
	out := []W{
		u.head(title, "", u.btn("again", "Clock-in lagi", bPrimary, func() error { u.again = true; return nil })),
		panel(vs(16, u.big(dur(l.End-l.Start), "tercatat di "+u.ws(l.WsID).Name+", "+clock(l.Start)+" sampai "+clock(l.End), false),
			u.ruler(u.todaySegs(), l.End, true, false), note)),
		u.section("Yang dikerjakan", "", rows...),
	}
	if len(rest) > 0 {
		out = append(out, u.section("Belum dikerjakan", "", rest...))
	}
	return out
}
