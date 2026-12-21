package main

import (
	"errors"
	"fmt"
	"image"
	"strconv"
	"strings"
	"time"
	"unicode"

	"qerjoo/core"

	"gioui.org/gesture"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// shell mengurus jendela Windows. Dipisah supaya layar bisa diuji tanpa jendela.
type shell interface {
	Mini(on bool)
	Quit()
}

type page struct {
	name string
	id   int64
}

type ui struct {
	th    *material.Theme
	svc   *core.Service
	win   shell
	now   func() time.Time
	st    *core.State
	fatal string
	t     int64 // waktu saat layar ini digambar
	wake  int64 // detik sampai ada angka yang berubah

	clicks map[string]*widget.Clickable
	eds    map[string]*widget.Editor
	areas  map[string]*gesture.Click
	lists  map[string]*widget.List
	drags  map[int64]*gesture.Drag

	todo  func() error
	want  string            // tombol atau isian yang akan menerima fokus
	ready string            // fokus yang sudah menunggu satu gambar
	focus *widget.Clickable // tombol yang terakhir menerima fokus
	byKey bool              // fokus itu datang dari keyboard

	pop     string // pilihan atau kalender yang terbuka
	popIn   int
	popAt   int
	popMove func(dx, dy int)
	cal     time.Time

	view   page
	again  bool
	mini   bool
	warn   bool
	msg    string
	msgEnd int64
	pageH  int
	scale  float32

	ci     struct{ ws, min, task int64 }
	todoWs int64
	todoAt string
	board  int64 // project yang tampil di Kanban
	drag   struct {
		id   int64
		x, y float32
		over int
		at   image.Point
	}
	form  *core.Project
	fErr  string
	recap recapState

	dlg  *dialog
	lock string // jenis dialog terkunci yang sedang tampil
	gap  bool
	ext  int64
	done map[int64]bool
}

const late = 5 * 60 // lewat dari ini, pengguna ditanya soal waktu yang lewat

func newUI(svc *core.Service, win shell, now func() time.Time) (*ui, error) {
	th, err := newTheme()
	if err != nil {
		return nil, err
	}
	u := &ui{
		th: th, svc: svc, win: win, now: now, view: page{name: "today"}, ext: 60,
		clicks: map[string]*widget.Clickable{}, eds: map[string]*widget.Editor{}, areas: map[string]*gesture.Click{},
		lists: map[string]*widget.List{}, drags: map[int64]*gesture.Drag{},
	}
	u.retry()
	return u, nil
}

func (u *ui) retry() error {
	u.fatal = ""
	if err := u.reload(); err != nil {
		u.fatal = errText(err)
		return nil
	}
	u.todoAt = u.st.Today
	return nil
}

func (u *ui) reload() error {
	st, err := u.svc.State()
	if err != nil {
		return err
	}
	u.st, u.t = st, u.now().Unix()
	if st.Active == nil {
		u.warn = false
		if u.mini {
			u.setMini(false)
		}
	}
	if u.usesRecap() {
		u.loadRecap()
	}
	return nil
}

func (u *ui) usesRecap() bool { return u.view.name == "recap" || u.view.name == "adhoc" }

func (u *ui) run() {
	do := u.todo
	u.todo = nil
	err := do()
	if err == nil && u.fatal == "" {
		err = u.reload()
	}
	if err == nil {
		return
	}
	if u.dlg != nil {
		u.dlg.err = errText(err)
	} else {
		u.say(errText(err))
	}
}

func (u *ui) say(v string) { u.msg, u.msgEnd = v, u.now().Unix()+5 }

func errText(err error) string {
	r := []rune(strings.TrimSpace(err.Error()))
	if len(r) == 0 {
		return "Terjadi kesalahan"
	}
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

func (u *ui) setMini(on bool) {
	u.mini = on
	u.win.Mini(on)
}

func (u *ui) open(name string, id int64) {
	u.view = page{name, id}
	u.pop, u.want = "", ""
	u.list("main").Position = layout.Position{}
	if u.usesRecap() {
		u.recap = recapState{kind: "week", anchor: u.st.Today}
	}
}

func (u *ui) goTo(name string) func() error {
	return func() error { u.open(name, 0); return nil }
}

// ---- Waktu dan teks ----

var days = []string{"Minggu", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"}
var months = []string{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}

func itoa(n int64) string    { return strconv.FormatInt(n, 10) }
func clock(t int64) string   { return time.Unix(t, 0).Format("15.04") }
func ymd(t time.Time) string { return t.Format(time.DateOnly) }
func dateOf(t int64) string  { return ymd(time.Unix(t, 0)) }

func day(v string) time.Time {
	t, _ := time.ParseInLocation(time.DateOnly, v, time.Local)
	return t
}

func addDays(v string, n int) string { return ymd(day(v).AddDate(0, 0, n)) }

func dmy(v string) string {
	t := day(v)
	return fmt.Sprintf("%d %s", t.Day(), months[t.Month()-1])
}

func dur(sec int64) string {
	m := (max(0, sec) + 30) / 60
	switch h := m / 60; {
	case h == 0:
		return fmt.Sprintf("%dm", m)
	case m%60 == 0:
		return fmt.Sprintf("%dj", h)
	default:
		return fmt.Sprintf("%dj %dm", h, m%60)
	}
}

func hours(min int) string { return dur(int64(min) * 60) }

func (u *ui) within(sec int64) {
	if sec > 0 {
		u.wake = min(u.wake, sec)
	}
}

// running menulis durasi yang sedang bertambah dan mencatat kapan angkanya berubah.
func (u *ui) running(sec int64) string {
	u.within(60 - (max(0, sec)+30)%60)
	return dur(sec)
}

// left menulis sisa waktu, dibulatkan ke atas.
func (u *ui) left() string {
	n := max(0, u.st.Active.PlannedEnd-u.t)
	if n > 0 {
		u.within((n-1)%60 + 1)
	}
	return dur((n + 59) / 60 * 60)
}

var errHour = errors.New("tulis jam seperti 16.30")

// parseHM membaca jam seperti 16.30, 16:30, atau 16.
func parseHM(v string) (h, m int, err error) {
	a, b, two := strings.Cut(strings.ReplaceAll(strings.TrimSpace(v), ":", "."), ".")
	if h, err = strconv.Atoi(a); err != nil || h < 0 || h > 23 {
		return 0, 0, errHour
	}
	if two {
		if m, err = strconv.Atoi(b); err != nil || len(b) != 2 || m < 0 || m > 59 {
			return 0, 0, errHour
		}
	}
	return h, m, nil
}

// endFrom mengubah jam menjadi waktu. Jam yang sudah lewat berarti besok.
func endFrom(v string, after int64) (int64, error) {
	h, m, err := parseHM(v)
	if err != nil {
		return 0, err
	}
	a := time.Unix(after, 0)
	t := time.Date(a.Year(), a.Month(), a.Day(), h, m, 0, 0, time.Local)
	if t.Unix() <= after {
		t = time.Date(a.Year(), a.Month(), a.Day()+1, h, m, 0, 0, time.Local)
	}
	return t.Unix(), nil
}

// parseHours membaca jam desimal dan mengembalikan menit. Kosong berarti 0.
func parseHours(v, label string) (int, error) {
	v = strings.ReplaceAll(strings.TrimSpace(v), ",", ".")
	if v == "" {
		return 0, nil
	}
	n, err := strconv.ParseFloat(v, 64)
	if err != nil || n < 0 || n > 10000 {
		return 0, fmt.Errorf("%s harus berupa angka, misalnya 1,5", label)
	}
	return int(n*60 + .5), nil
}

func hoursText(min int) string {
	if min == 0 {
		return ""
	}
	return strings.ReplaceAll(strconv.FormatFloat(float64(min)/60, 'f', -1, 64), ".", ",")
}

// ---- Data turunan ----

func (u *ui) ws(id int64) core.Workspace {
	for _, w := range u.st.Workspaces {
		if w.ID == id {
			return w
		}
	}
	return core.Workspace{}
}

func (u *ui) task(id int64) *core.Task {
	for i := range u.st.Tasks {
		if u.st.Tasks[i].ID == id {
			return &u.st.Tasks[i]
		}
	}
	return nil
}

func (u *ui) project(id int64) *core.Project {
	for i := range u.st.Projects {
		if u.st.Projects[i].ID == id {
			return &u.st.Projects[i]
		}
	}
	return nil
}

func (u *ui) openWs() []core.Workspace {
	var out []core.Workspace
	for _, w := range u.st.Workspaces {
		if !w.Archived {
			out = append(out, w)
		}
	}
	return out
}

func (u *ui) wsOpts() []opt {
	var out []opt
	for _, w := range u.openWs() {
		out = append(out, opt{w.ID, w.Name})
	}
	return out
}

func (u *ui) taskName(id int64) string {
	if t := u.task(id); t != nil {
		return t.Title
	}
	return "Tanpa tugas"
}

func (u *ui) visible(t core.Task) bool {
	return !u.ws(t.WsID).Archived && (t.Kind != "card" || u.project(t.ProjectID) != nil)
}

func (u *ui) dueNow(t core.Task) bool {
	due := t.Due != "" && t.Due <= u.st.Today
	return t.Stage != "done" && u.visible(t) && (due || t.Kind == "card" && t.Stage == "doing" || t.Kind == "adhoc")
}

func (u *ui) onTask(id int64) bool { return u.st.Active != nil && u.st.Active.TaskID == id }

// ticked adalah detik yang bertambah sejak keadaan terakhir dibaca, berhenti di jam selesai.
func (u *ui) ticked() int64 {
	a := u.st.Active
	if a == nil {
		return 0
	}
	return max(0, min(u.t, a.PlannedEnd)-min(u.st.Now, a.PlannedEnd))
}

func (u *ui) spent(t core.Task) string {
	if u.onTask(t.ID) {
		return u.running(t.Sec + u.ticked())
	}
	return dur(t.Sec)
}

func (u *ui) inSession(id int64) int64 {
	n := int64(0)
	for _, x := range u.st.ActiveTime {
		if x.TaskID == id {
			n = x.Sec
		}
	}
	if u.onTask(id) {
		n += u.ticked()
	}
	return n
}

func (u *ui) expired() bool { return u.st.Active != nil && u.t >= u.st.Active.PlannedEnd }

func join(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, ", ")
}

func when(ok bool, v string) string {
	if ok {
		return v
	}
	return ""
}

// ---- Kerangka ----

var nav = [][2]string{{"today", "Hari ini"}, {"projects", "Project"}, {"kanban", "Kanban"}, {"todo", "To-do"}, {"adhoc", "Adhoc"}, {"recap", "Rekap waktu"}}

// signal menerima pengingat dari pengawas waktu.
func (u *ui) signal(s core.Signal) {
	if u.fatal != "" {
		return
	}
	if err := u.reload(); err != nil {
		u.say(errText(err))
		return
	}
	if s == core.Warn {
		u.warn = u.st.Active != nil
	} else if u.mini {
		u.setMini(false)
	}
}

// closing dipanggil saat jendela akan ditutup. Hasil true berarti jendela tetap terbuka.
func (u *ui) closing() bool {
	if u.st == nil || u.st.Active == nil {
		return false
	}
	if u.mini {
		u.setMini(false)
	}
	u.t = u.now().Unix()
	if !u.expired() {
		u.closingDialog()
	}
	return true
}

func (u *ui) px(n int) int { return int(float32(n) * u.scale) }

func (u *ui) frame(gtx C) {
	u.scale = gtx.Metric.PxPerDp
	paint.Fill(gtx.Ops, cApp)
	if u.fatal != "" {
		u.pageH = gtx.Constraints.Max.Y
		layout.UniformInset(32).Layout(gtx, u.empty("Data tidak bisa dibuka", u.fatal, u.btn("retry", "Coba lagi", bPrimary, u.retry)))
		u.after(gtx)
		return
	}
	now := u.now()
	u.t, u.wake = now.Unix(), 60-now.Unix()%60
	if ymd(now) != u.st.Today || u.usesRecap() && u.recap.at/60 != u.t/60 {
		if err := u.reload(); err != nil {
			u.say(errText(err))
		}
	}
	if u.expired() {
		u.showLock(false)
	} else if u.st.Active != nil {
		u.within(u.st.Active.PlannedEnd - u.t)
	}
	u.keys(gtx)
	if u.mini && u.dlg == nil {
		u.miniView(gtx)
	} else {
		back := gtx
		if u.dlg != nil {
			back = gtx.Disabled()
		}
		layout.Flex{}.Layout(back, layout.Rigid(u.side), layout.Flexed(1, u.body))
		if u.warn && u.st.Active != nil && u.dlg == nil {
			u.corner(gtx, layout.SE, u.warnCard())
		}
		if u.dlg != nil {
			u.drawDialog(gtx)
		}
		if u.t < u.msgEnd {
			u.within(u.msgEnd - u.t)
			u.corner(gtx, layout.S, box(skin{bg: cText, r: 6}, inset(12, 16, 12, 16), u.text(tBody, cWhite, u.msg)))
		}
	}
	u.after(gtx)
	// Layar digambar ulang hanya saat ada angka yang berubah.
	gtx.Execute(op.InvalidateCmd{At: time.Unix(u.t+max(1, u.wake), 0)})
}

// after memindahkan fokus ke elemen yang diminta, satu gambar setelah elemen itu ada.
func (u *ui) after(gtx C) {
	if u.want == "" {
		return
	}
	if u.ready != u.want {
		u.ready = u.want
		gtx.Execute(op.InvalidateCmd{})
		return
	}
	if e := u.eds[u.want]; e != nil {
		gtx.Execute(key.FocusCmd{Tag: e})
		e.SetCaret(e.Len(), e.Len())
	} else if c := u.clicks[u.want]; c != nil {
		gtx.Execute(key.FocusCmd{Tag: c})
		u.focus = c
	}
	u.want, u.ready = "", ""
}

func (u *ui) keys(gtx C) {
	filters := []key.Filter{{Name: key.NameEscape}}
	if u.pop != "" {
		for _, n := range []key.Name{key.NameUpArrow, key.NameDownArrow, key.NameLeftArrow, key.NameRightArrow} {
			filters = append(filters, key.Filter{Name: n})
		}
	}
	if u.dlg == nil && !u.mini {
		for i := range nav {
			filters = append(filters, key.Filter{Name: key.Name(itoa(int64(i + 1))), Required: key.ModCtrl})
		}
	}
	for _, f := range filters {
		for {
			ev, ok := gtx.Event(f)
			if !ok {
				break
			}
			if k, ok := ev.(key.Event); ok && k.State == key.Press {
				u.key(k.Name)
			}
		}
	}
}

func (u *ui) key(n key.Name) {
	u.byKey = true
	switch n {
	case key.NameEscape:
		if u.pop != "" {
			u.closePop()
		} else if u.dlg != nil && !u.dlg.locked {
			u.closeDialog()
		}
	case key.NameUpArrow:
		u.popMove(0, -1)
	case key.NameDownArrow:
		u.popMove(0, 1)
	case key.NameLeftArrow:
		u.popMove(-1, 0)
	case key.NameRightArrow:
		u.popMove(1, 0)
	default:
		i, _ := strconv.Atoi(string(n))
		u.todo = u.goTo(nav[i-1][0])
	}
}

func (u *ui) corner(gtx C, dir layout.Direction, w W) {
	layout.UniformInset(24).Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min = gtx.Constraints.Max
		return dir.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Min = image.Point{}
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(480))
			return w(gtx)
		})
	})
}

func (u *ui) side(gtx C) D {
	gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(208), gtx.Constraints.Max.Y))
	paint.FillShape(gtx.Ops, cSunken, clip.Rect{Max: gtx.Constraints.Max}.Op())
	cur := u.view.name
	if cur == "project" || cur == "projectForm" {
		cur = "projects"
	}
	var items []W
	for i, n := range nav {
		items = append(items, u.press("nav/"+n[0], n[1], u.goTo(n[0]), func(h bool) W {
			s, st, fg, hint := skin{r: 6}, tBody, cText, cMuted
			if h {
				s.bg, hint = cBorder, cText
			}
			if n[0] == cur {
				s.bg, st, fg, hint = cPrimary, tBold, cWhite, cOnPrimary
			}
			return box(s, inset(8, 12, 8, 12), full(line(8, grow(u.text(st, fg, n[1])), fix(u.text(tSmall, hint, "Ctrl "+itoa(int64(i+1)))))))
		}))
	}
	items = append(items, pad(inset(20, 12, 0, 12), u.text(tSmall, cMuted, "Workspace hari ini")))
	for _, w := range u.openWs() {
		v := dur(w.TodaySec)
		if u.st.Active != nil && u.st.Active.WsID == w.ID {
			v = u.running(w.TodaySec + u.ticked())
		}
		items = append(items, u.press("editWs/"+itoa(w.ID), "Ubah "+w.Name, func() error { u.wsDialog(w); return nil }, func(h bool) W {
			s := skin{r: 6}
			if h {
				s.bg = cBorder
			}
			return box(s, inset(8, 12, 8, 12), full(line(8, grow(u.cut(tBody, cText, w.Name)), fix(u.text(tBold, cText, v)))))
		}))
	}
	add := bText
	add.pad, add.hover = 12, cBorder
	items = append(items, hug(u.btn("newWs", "Tambah workspace", add, u.newWs)))
	inset(24, 12, 12, 12).Layout(gtx, func(gtx C) D {
		return u.scroll(gtx, "side", len(items), func(gtx C, i int) D {
			return layout.Inset{Bottom: 4}.Layout(gtx, full(items[i]))
		})
	})
	return D{Size: gtx.Constraints.Max}
}

func (u *ui) newWs() error { u.wsDialog(core.Workspace{}); return nil }

func (u *ui) body(gtx C) D {
	var strip W
	if u.view.name != "today" {
		strip = u.strip()
	}
	return vs(0, strip, func(gtx C) D {
		u.pageH = gtx.Constraints.Max.Y
		gtx.Constraints.Min = gtx.Constraints.Max
		items := map[string]func() []W{
			"today": u.today, "projects": u.projects, "project": u.projectPage, "projectForm": u.projectForm,
			"kanban": u.kanban, "todo": u.todoPage, "adhoc": u.adhocPage, "recap": u.recapPage,
		}[u.view.name]()
		return u.scroll(gtx, "main", len(items), func(gtx C, i int) D {
			in := inset(24, 32, 0, 32)
			if i == 0 {
				in.Top = 32
			}
			if i == len(items)-1 {
				in.Bottom = 32
			}
			return in.Layout(gtx, full(items[i]))
		})
	})(gtx)
}

func (u *ui) strip() W {
	a := u.st.Active
	var w W
	if a == nil {
		w = line(24, grow(u.text(tBody, cMuted, "Belum clock-in. Waktu tidak sedang dicatat.")), fix(u.btn("strip/in", "Clock-in", bPrimary, u.goTo("today"))))
	} else {
		w = line(24,
			fix(wide(180, vs(0, u.cut(tBold, cText, u.ws(a.WsID).Name), u.cut(tSmall, cMuted, u.taskName(a.TaskID))))),
			grow(u.ruler(u.activeSegs(), min(u.t, a.PlannedEnd), false, false)),
			fix(hs(8, layout.Baseline, fix(u.text(tLeft, cText, u.left())), fix(u.text(tSmall, cMuted, "sampai "+clock(a.PlannedEnd))))),
			fix(u.btn("strip/out", "Clock-out", bAlt, u.summary)))
	}
	return func(gtx C) D {
		d := box(skin{bg: cSurface}, inset(12, 32, 12, 32), full(w))(gtx)
		fill(gtx, cBorder, 0, d.Size.Y-gtx.Dp(1), d.Size.X, d.Size.Y, 0)
		return d
	}
}

func (u *ui) miniView(gtx C) {
	a := u.st.Active
	if a == nil {
		return
	}
	paint.Fill(gtx.Ops, cPrimary)
	out := func() error { u.setMini(false); return u.summary() }
	layout.UniformInset(16).Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min = gtx.Constraints.Max
		return layout.W.Layout(gtx, hug(vs(8, u.cut(tBold, cWhite, u.ws(a.WsID).Name),
			hs(8, layout.Baseline, fix(u.text(tMini, cWhite, u.left())), fix(u.text(tBody, cOnPrimary, "tersisa sampai "+clock(a.PlannedEnd)))),
			u.cut(tSmall, cOnPrimary, u.taskName(a.TaskID)),
			line(8, fix(u.btn("mini/full", "Buka aplikasi", bLight.slim(), func() error { u.setMini(false); return nil })), fix(u.btn("mini/out", "Clock-out", bLight.slim(), out))))))
	})
}

func (u *ui) warnCard() W {
	a := u.st.Active
	off := func() error { u.warn = false; return nil }
	return box(skin{cSurface, cWarn, 2, 10}, layout.UniformInset(16), wide(368, vs(16,
		vs(2, u.text(tHead, cWarn, "Sesi berakhir "+u.left()+" lagi"), u.text(tBody, cText, u.ws(a.WsID).Name+" selesai jam "+clock(a.PlannedEnd)+". Simpan pekerjaan Anda, atau tambah jam sekarang.")),
		hug(line(8, fix(u.btn("warn/add", "Tambah jam", bPrimary, u.extendDialog)), fix(u.btn("warn/ok", "Selesai jam "+clock(a.PlannedEnd), bAlt, off)))))))
}

// ---- Potongan bersama ----

func (u *ui) head(title, sub string, right ...W) W {
	var s W
	if sub != "" {
		s = u.text(tSmall, cMuted, sub)
	}
	cells := []cell{grow(vs(0, u.text(tTitle, cText, title), s))}
	for _, r := range right {
		cells = append(cells, fix(r))
	}
	return line(8, cells...)
}

func (u *ui) empty(title, info string, action W) W {
	return func(gtx C) D {
		h := max(gtx.Dp(280), u.pageH-gtx.Dp(32+40+24+32))
		return box(skin{cSurface, cBorder, 1, 10}, layout.UniformInset(24), func(gtx C) D {
			gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, h-gtx.Dp(48))
			return layout.Center.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min = image.Point{}
				ch := []layout.FlexChild{layout.Rigid(u.text(tTitle, cText, title)), layout.Rigid(gap(16)), layout.Rigid(func(gtx C) D {
					gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(420))
					return u.label(tBody, cMuted, info, 0, text.Middle)(gtx)
				})}
				if action != nil {
					ch = append(ch, layout.Rigid(gap(16)), layout.Rigid(action))
				}
				return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx, ch...)
			})
		})(gtx)
	}
}

var kinds = map[string]string{"card": "Kanban", "todo": "To-do", "adhoc": "Adhoc"}

func (u *ui) meta(t core.Task) string {
	p := ""
	if x := u.project(t.ProjectID); x != nil {
		p = x.Name
	}
	return join(kinds[t.Kind], p, labelName(t.Label), when(t.Requester != "", "diminta "+t.Requester))
}

type rowOpt struct {
	time  string
	meta  string
	start bool
	extra W
}

func (u *ui) taskRow(t core.Task, o rowOpt) W {
	on, done := u.onTask(t.ID), t.Stage == "done"
	id := itoa(t.ID)
	s, name, fg, tm := skin{}, tBody, cText, cMuted
	if o.meta == "" {
		o.meta = u.meta(t)
	}
	if on {
		s.bg, name, tm = cSoft, tBold, cText
		o.meta += ", sedang berjalan"
	}
	stage := "done"
	if done {
		fg, stage = cMuted, "plan"
	}
	var act W
	if o.start && !done && u.st.Active != nil && u.st.Active.WsID == t.WsID {
		if on {
			act = u.btn("pause/"+id, "Jeda", bAlt.slim(), func() error { return u.svc.StartTask(0) })
		} else {
			act = u.btn("start/"+id, "Mulai", bAlt.slim(), func() error { return u.svc.StartTask(t.ID) })
		}
	}
	return u.row(s, inset(8, 12, 8, 5), line(5,
		fix(u.check("toggle/"+id, "Tandai "+t.Title+" selesai", done, func() error { return u.svc.SetStage(t.ID, stage) })),
		grow(line(12,
			grow(u.press("edit/"+id, t.Title, func() error { return u.taskDialog(t, false) }, func(h bool) W {
				sk := skin{r: 6}
				if h {
					sk.bg = cSunken
				}
				return box(sk, inset(4, 6, 4, 6), full(vs(0, u.text(name, fg, t.Title), u.text(tSmall, cMuted, o.meta))))
			})),
			fix(u.text(tBold, tm, o.time)), fix(act), fix(o.extra)))))
}

// row adalah satu baris daftar dengan garis pemisah di bawahnya.
func (u *ui) row(s skin, in layout.Inset, w W) W {
	return func(gtx C) D {
		d := box(s, in, full(w))(gtx)
		fill(gtx, cBorder, 0, d.Size.Y-gtx.Dp(1), d.Size.X, d.Size.Y, 0)
		return d
	}
}

func (u *ui) noTask(time string) W {
	return u.row(skin{}, inset(14, 12, 14, 12), line(12, grow(u.text(tBody, cMuted, "Tanpa tugas")), fix(u.text(tBold, cMuted, time))))
}

// section adalah judul kecil diikuti daftar.
func (u *ui) section(title, info string, ws ...W) W {
	h := line(8, grow(u.text(tHead, cText, title)), fix(u.text(tSmall, cMuted, info)))
	return vs(0, append([]W{pad(inset(0, 0, 8, 0), h)}, ws...)...)
}
