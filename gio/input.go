package main

import (
	"image"
	"time"

	"gioui.org/gesture"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// ---- Isian teks ----

type field struct {
	key, label, hint string
	only             string // karakter yang boleh diketik
	rows             int
	enter            func() error
	change           func()
}

func (u *ui) editor(key string) *widget.Editor {
	e := u.eds[key]
	if e == nil {
		e = &widget.Editor{SingleLine: true, Submit: true}
		u.eds[key] = e
	}
	return e
}

func (u *ui) val(key string) string { return u.editor(key).Text() }

func (u *ui) set(key, v string) {
	if e := u.editor(key); e.Text() != v {
		e.SetText(v)
	}
}

func (u *ui) labeled(label string, w W) W {
	if label == "" {
		return w
	}
	return vs(4, u.text(tSmall, cText, label), w)
}

func (u *ui) input(f field) W {
	return u.labeled(f.label, func(gtx C) D {
		e := u.editor(f.key)
		e.Filter = f.only
		if f.rows > 1 {
			e.SingleLine, e.Submit = false, false
		}
		for {
			ev, ok := e.Update(gtx)
			if !ok {
				break
			}
			switch ev.(type) {
			case widget.SubmitEvent:
				if f.enter != nil {
					u.todo = f.enter
				}
			case widget.ChangeEvent:
				if f.change != nil {
					f.change()
				}
			}
		}
		g := u.areas[f.key]
		if g == nil {
			g = new(gesture.Click)
			u.areas[f.key] = g
		}
		for {
			ev, ok := g.Update(gtx.Source)
			if !ok {
				break
			}
			if ev.Kind == gesture.KindPress {
				gtx.Execute(key.FocusCmd{Tag: e})
			}
		}
		s := skin{cSurface, cStrong, 1, 6}
		if gtx.Focused(e) {
			s.border, s.width = cWarn, 2
		}
		m := op.Record(gtx.Ops)
		d := box(s, inset(10, 12, 10, 12), func(gtx C) D {
			gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, 0)
			if f.rows > 1 {
				gtx.Constraints.Min.Y = gtx.Sp(tBody.line) * f.rows
				gtx.Constraints.Max.Y = gtx.Constraints.Min.Y
			}
			st := material.Editor(u.th, e, f.hint)
			st.LineHeightScale = 1
			st.TextSize, st.LineHeight, st.Color, st.HintColor, st.SelectionColor = tBody.size, tBody.line, cText, cMuted, cMint
			return st.Layout(gtx)
		})(gtx)
		call := m.Stop()
		// Seluruh kotak, termasuk bantalannya, memindahkan fokus ke isian.
		defer clip.Rect{Max: d.Size}.Push(gtx.Ops).Pop()
		semantic.LabelOp(f.key).Add(gtx.Ops)
		pointer.CursorText.Add(gtx.Ops)
		g.Add(gtx.Ops)
		call.Add(gtx.Ops)
		return d
	})
}

// ---- Pilihan dan kalender ----

// opener adalah kotak isian yang membuka pilihan. Segitiga kecil menandai bahwa ia bisa dibuka.
func (u *ui) opener(key, value string, empty bool, toggle func() error) W {
	return u.press(key, key, toggle, func(h bool) W {
		s := skin{cSurface, cStrong, 1, 6}
		if h {
			s.bg = cSunken
		}
		fg := cText
		if empty {
			fg = cMuted
		}
		mark := func(gtx C) D {
			d := func(v float32) float32 { return gtx.Metric.PxPerDp * v }
			var p clip.Path
			p.Begin(gtx.Ops)
			p.LineTo(layout.FPt(image.Pt(int(d(8)), 0)))
			p.LineTo(layout.FPt(image.Pt(int(d(4)), int(d(5)))))
			p.Close()
			paint.FillShape(gtx.Ops, cMuted, clip.Outline{Path: p.End()}.Op())
			return D{Size: image.Pt(gtx.Dp(8), gtx.Dp(5))}
		}
		return box(s, inset(10, 12, 10, 12), full(line(8, grow(u.cut(tBody, fg, value)), fix(mark))))
	})
}

// popup menggambar isi di atas segalanya, di bawah atau di atas isian pemiliknya.
func (u *ui) popup(gtx C, owner D, up bool, width int, w W) {
	m := op.Record(gtx.Ops)
	const far = 8000
	area := clip.Rect{Min: image.Pt(-far, -far), Max: image.Pt(far, far)}.Push(gtx.Ops)
	event.Op(gtx.Ops, &u.pop)
	area.Pop()
	for {
		if _, ok := gtx.Event(pointer.Filter{Target: &u.pop, Kinds: pointer.Press}); !ok {
			break
		}
		u.todo = u.closePop // klik di luar menutup pilihan
	}
	g := gtx
	g.Constraints = layout.Constraints{Min: image.Pt(width, 0), Max: image.Pt(width, gtx.Dp(400))}
	r := op.Record(gtx.Ops)
	d := box(skin{cSurface, cStrong, 1, 6}, layout.UniformInset(4), w)(g)
	call := r.Stop()
	y := owner.Size.Y + gtx.Dp(4)
	if up {
		y = -d.Size.Y - gtx.Dp(4)
	}
	off := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
	shade := clip.UniformRRect(image.Rectangle{Min: image.Pt(-1, 2), Max: d.Size.Add(image.Pt(1, 4))}, gtx.Dp(7))
	paint.FillShape(gtx.Ops, cShade, shade.Op(gtx.Ops))
	in := clip.Rect{Max: d.Size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &u.popIn) // klik di sela pilihan tidak menutup
	for {
		if _, ok := gtx.Event(pointer.Filter{Target: &u.popIn, Kinds: pointer.Press}); !ok {
			break
		}
	}
	in.Pop()
	call.Add(gtx.Ops)
	off.Pop()
	op.Defer(gtx.Ops, m.Stop())
}

func (u *ui) closePop() error {
	if u.pop != "" {
		u.want = u.pop
	}
	u.pop = ""
	return nil
}

// pick adalah daftar pilihan. Panah atas dan bawah berpindah, Escape menutup.
func (u *ui) pick(key, label string, list []opt, val int64, set func(int64)) W {
	return u.labeled(label, full(func(gtx C) D {
		now, at := "", 0
		for i, o := range list {
			if o.id == val {
				now, at = o.label, i
			}
		}
		if now == "" && len(list) > 0 {
			now = list[0].label
		}
		toggle := func() error {
			if u.pop == key {
				return u.closePop()
			}
			u.pop, u.popAt = key, at
			u.popMove = func(_, dy int) {
				u.popAt = max(0, min(len(list)-1, u.popAt+dy))
				u.list("pop").ScrollTo(max(0, u.popAt-2))
				u.want = "pop/" + itoa(int64(u.popAt))
			}
			u.popMove(0, 0)
			return nil
		}
		d := u.opener(key, now, false, toggle)(gtx)
		if u.pop == key {
			u.popup(gtx, d, false, d.Size.X, func(gtx C) D {
				gtx.Constraints.Max.Y = gtx.Dp(240)
				return u.scroll(gtx, "pop", len(list), func(gtx C, i int) D {
					o := list[i]
					return u.press("pop/"+itoa(int64(i)), o.label, func() error { set(o.id); return u.closePop() }, func(h bool) W {
						s, st := skin{r: 4}, tBody
						if h {
							s.bg = cSunken
						}
						if o.id == val {
							s.bg, st = cSoft, tBold
						}
						return box(s, layout.UniformInset(8), full(u.cut(st, cText, o.label)))
					})(gtx)
				})
			})
		}
		return d
	}))
}

// date adalah isian tanggal dengan kalender. Tombol panah berpindah hari.
func (u *ui) date(key, label, val string, up bool, set func(string)) W {
	return u.labeled(label, full(func(gtx C) D {
		shown := "Pilih tanggal"
		if val != "" {
			shown = day(val).Format("02/01/2006")
		}
		toggle := func() error {
			if u.pop == key {
				return u.closePop()
			}
			u.pop, u.cal = key, day(u.st.Today)
			if val != "" {
				u.cal = day(val)
			}
			u.popMove = func(dx, dy int) {
				u.cal = u.cal.AddDate(0, 0, dx+7*dy)
				u.want = "pop/" + ymd(u.cal)
			}
			u.popMove(0, 0)
			return nil
		}
		d := u.opener(key, shown, val == "", toggle)(gtx)
		if u.pop == key {
			u.popup(gtx, d, up, gtx.Dp(7*36+8), u.calendar(val, set))
		}
		return d
	}))
}

func (u *ui) calendar(val string, set func(string)) W {
	choose := func(v string) func() error { return func() error { set(v); return u.closePop() } }
	month := func(n int) func() error {
		return func() error {
			u.cal = time.Date(u.cal.Year(), u.cal.Month()+time.Month(n), 1, 0, 0, 0, 0, time.Local)
			return nil
		}
	}
	slim := bText.slim()
	rows := []W{line(0, fix(u.btn("pop/prev", "‹", slim, month(-1))),
		grow(u.label(tBold, cText, months[u.cal.Month()-1]+" "+itoa(int64(u.cal.Year())), 1, text.Middle)),
		fix(u.btn("pop/next", "›", slim, month(1))))}
	var names []cell
	for _, n := range []string{"Sen", "Sel", "Rab", "Kam", "Jum", "Sab", "Min"} {
		names = append(names, fix(wide(36, u.label(tSmall, cMuted, n, 1, text.Middle))))
	}
	rows = append(rows, line(0, names...))
	first := time.Date(u.cal.Year(), u.cal.Month(), 1, 0, 0, 0, 0, time.Local)
	d := first.AddDate(0, 0, -(int(first.Weekday())+6)%7)
	for d.Before(first.AddDate(0, 1, 0)) {
		var week []cell
		for range 7 {
			v := ymd(d)
			if d.Month() != first.Month() {
				week = append(week, fix(wide(36, blank)))
			} else {
				l := bDay
				if v == u.st.Today {
					l.border, l.width = cPrimary, 1
				}
				if v == val {
					l = bDayOn
				}
				week = append(week, fix(wide(36, u.btn("pop/"+v, itoa(int64(d.Day())), l, choose(v)))))
			}
			d = d.AddDate(0, 0, 1)
		}
		rows = append(rows, line(0, week...))
	}
	var none W
	if val != "" {
		none = u.btn("pop/none", "Kosongkan", slim, choose(""))
	}
	rows = append(rows, hug(line(0, fix(u.btn("pop/today", "Hari ini", slim, choose(u.st.Today))), fix(none))))
	return vs(0, rows...)
}
