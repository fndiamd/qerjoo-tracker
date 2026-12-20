package main

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	gotext "github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype"
)

type (
	C = layout.Context
	D = layout.Dimensions
	W = layout.Widget
)

func hex(v uint32) color.NRGBA {
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 255}
}

var (
	cApp, cSurface, cSunken  = hex(0xf6f3ec), hex(0xfffdf8), hex(0xece7db)
	cBorder, cStrong         = hex(0xdad3c3), hex(0x858a7f)
	cText, cMuted            = hex(0x1f2a24), hex(0x565e55)
	cPrimary, cHover         = hex(0x1f4d3a), hex(0x163a2c)
	cSoft, cMint, cOnPrimary = hex(0xdbe7dd), hex(0xbfd8c6), hex(0xcbdcd0)
	cWarn, cWarnSoft, cWhite = hex(0xad430c), hex(0xfbe5d2), hex(0xffffff)
	cScrim                   = color.NRGBA{R: 0x17, G: 0x20, B: 0x1b, A: 153}
	cShade                   = color.NRGBA{R: 0x17, G: 0x20, B: 0x1b, A: 40}
	cNone                    color.NRGBA
)

// ---- Huruf ----

//go:embed Figtree.ttf
var figtree []byte

// face memberi ketebalan tetap pada font variabel, karena Gio tidak mengaturnya sendiri.
type face struct {
	f *gotext.Font
	w float32
}

func (x face) Face() *gotext.Face {
	f := gotext.NewFace(x.f)
	f.SetVariations([]gotext.Variation{{Tag: opentype.MustNewTag("wght"), Value: x.w}})
	return f
}

func newTheme() (*material.Theme, error) {
	var all []font.FontFace
	// Sedikit lebih tebal dari 400, 500, 600 karena Gio menggambar huruf gelap lebih tipis daripada browser.
	for w, v := range map[font.Weight]float32{font.Normal: 440, font.Medium: 540, font.SemiBold: 630} {
		// Gio mengenali font dari objeknya, jadi tiap ketebalan perlu objek sendiri.
		ld, err := opentype.NewLoader(bytes.NewReader(figtree))
		if err != nil {
			return nil, err
		}
		f, err := gotext.NewFont(ld)
		if err != nil {
			return nil, err
		}
		all = append(all, font.FontFace{Font: font.Font{Typeface: "Figtree", Weight: w}, Face: face{f, v}})
	}
	th := material.NewTheme()
	th.Face = "Figtree"
	th.Shaper = text.NewShaper(text.NoSystemFonts(), text.WithCollection(all))
	th.Palette = material.Palette{Bg: cApp, Fg: cText, ContrastBg: cPrimary, ContrastFg: cWhite}
	return th, nil
}

type style struct {
	size, line unit.Sp
	weight     font.Weight
}

var (
	tDisplay = style{64, 72, font.SemiBold}
	tMini    = style{32, 38, font.SemiBold}
	tTitle   = style{24, 30, font.SemiBold}
	tLeft    = style{20, 24, font.SemiBold}
	tHead    = style{16, 22, font.SemiBold}
	tBody    = style{14, 20, font.Normal}
	tBold    = style{14, 20, font.SemiBold}
	tSmall   = style{12, 16, font.Medium}
)

func (u *ui) label(s style, c color.NRGBA, v string, lines int, al text.Alignment) W {
	return func(gtx C) D {
		gtx.Constraints.Min.Y = 0
		l := material.Label(u.th, s.size, v)
		l.LineHeightScale = 1
		l.Font.Weight, l.LineHeight, l.Color, l.MaxLines, l.Alignment = s.weight, s.line, c, lines, al
		return l.Layout(gtx)
	}
}

func (u *ui) text(s style, c color.NRGBA, v string) W { return u.label(s, c, v, 0, text.Start) }

// cut memotong teks yang terlalu panjang menjadi satu baris.
func (u *ui) cut(s style, c color.NRGBA, v string) W { return u.label(s, c, v, 1, text.Start) }

func (u *ui) right(s style, c color.NRGBA, v string) W { return u.label(s, c, v, 1, text.End) }

// ---- Susunan ----

type cell struct {
	w    W
	flex float32
}

func fix(w W) cell             { return cell{w, 0} }
func grow(w W) cell            { return cell{w, 1} }
func flex(n float32, w W) cell { return cell{w, n} }
func gap(n unit.Dp) W          { return layout.Spacer{Width: n, Height: n}.Layout }
func blank(gtx C) D            { return D{Size: gtx.Constraints.Min} }

func inset(t, r, b, l unit.Dp) layout.Inset {
	return layout.Inset{Top: t, Right: r, Bottom: b, Left: l}
}

func pad(in layout.Inset, w W) W { return func(gtx C) D { return in.Layout(gtx, w) } }

func hug(w W) W {
	return func(gtx C) D { gtx.Constraints.Min = image.Point{}; return w(gtx) }
}

func full(w W) W {
	return func(gtx C) D { gtx.Constraints.Min.X = gtx.Constraints.Max.X; return w(gtx) }
}

func wide(n unit.Dp, w W) W {
	return func(gtx C) D {
		x := min(gtx.Dp(n), gtx.Constraints.Max.X)
		gtx.Constraints.Min.X, gtx.Constraints.Max.X = x, x
		return w(gtx)
	}
}

func hs(space unit.Dp, al layout.Alignment, cells ...cell) W {
	return func(gtx C) D {
		var ch []layout.FlexChild
		for _, c := range cells {
			if c.w == nil {
				continue
			}
			if len(ch) > 0 && space > 0 {
				ch = append(ch, layout.Rigid(layout.Spacer{Width: space}.Layout))
			}
			if c.flex > 0 {
				ch = append(ch, layout.Flexed(c.flex, c.w))
			} else {
				ch = append(ch, layout.Rigid(c.w))
			}
		}
		return layout.Flex{Alignment: al}.Layout(gtx, ch...)
	}
}

func line(space unit.Dp, cells ...cell) W { return hs(space, layout.Middle, cells...) }

func vs(space unit.Dp, ws ...W) W {
	return func(gtx C) D {
		var ch []layout.FlexChild
		for _, w := range ws {
			if w == nil {
				continue
			}
			if len(ch) > 0 && space > 0 {
				ch = append(ch, layout.Rigid(layout.Spacer{Height: space}.Layout))
			}
			ch = append(ch, layout.Rigid(w))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, ch...)
	}
}

type skin struct {
	bg, border color.NRGBA
	width, r   unit.Dp
}

// box menggambar latar dan garis tepi di belakang isi.
func box(s skin, in layout.Inset, w W) W {
	return func(gtx C) D {
		m := op.Record(gtx.Ops)
		d := in.Layout(gtx, w)
		c := m.Stop()
		rr := clip.UniformRRect(image.Rectangle{Max: d.Size}, gtx.Dp(s.r))
		if s.bg.A > 0 {
			paint.FillShape(gtx.Ops, s.bg, rr.Op(gtx.Ops))
		}
		if s.width > 0 {
			outline(gtx, rr, s.border, s.width)
		}
		c.Add(gtx.Ops)
		return d
	}
}

func panel(w W) W {
	return box(skin{cSurface, cBorder, 1, 10}, layout.UniformInset(24), full(w))
}

func hero(w W) W { return box(skin{bg: cPrimary, r: 10}, layout.UniformInset(24), full(w)) }

func outline(gtx C, rr clip.RRect, c color.NRGBA, width unit.Dp) {
	defer rr.Push(gtx.Ops).Pop()
	paint.FillShape(gtx.Ops, c, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 2 * float32(gtx.Dp(width))}.Op())
}

func fill(gtx C, c color.NRGBA, x0, y0, x1, y1, r int) {
	if x1 > x0 && y1 > y0 {
		paint.FillShape(gtx.Ops, c, clip.UniformRRect(image.Rect(x0, y0, x1, y1), min(r, (x1-x0)/2)).Op(gtx.Ops))
	}
}

func rule(gtx C) D {
	h := gtx.Dp(1)
	fill(gtx, cBorder, 0, 0, gtx.Constraints.Max.X, h, 0)
	return D{Size: image.Pt(gtx.Constraints.Max.X, h)}
}

func dashes(gtx C, c color.NRGBA, r image.Rectangle) {
	on, off, t := gtx.Dp(4), gtx.Dp(3), max(1, gtx.Dp(1))
	for x := r.Min.X; x < r.Max.X; x += on + off {
		e := min(x+on, r.Max.X)
		fill(gtx, c, x, r.Min.Y, e, r.Min.Y+t, 0)
		fill(gtx, c, x, r.Max.Y-t, e, r.Max.Y, 0)
	}
	if r.Dx() > 0 {
		fill(gtx, c, r.Min.X, r.Min.Y, r.Min.X+t, r.Max.Y, 0)
		fill(gtx, c, r.Max.X-t, r.Min.Y, r.Max.X, r.Max.Y, 0)
	}
}

// stroke menggambar garis dari titik ke titik, dalam dp.
func stroke(gtx C, c color.NRGBA, width float32, pts ...f32.Point) {
	s := gtx.Metric.PxPerDp
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(pts[0].Mul(s))
	for _, x := range pts[1:] {
		p.LineTo(x.Mul(s))
	}
	paint.FillShape(gtx.Ops, c, clip.Stroke{Path: p.End(), Width: width * s}.Op())
}

// ---- Tombol ----

type look struct {
	bg, hover, fg, border color.NRGBA
	width                 unit.Dp
	height, pad           unit.Dp
}

var (
	bPrimary = look{bg: cPrimary, hover: cHover, fg: cWhite, height: 40, pad: 16}
	bAlt     = look{bg: cSurface, hover: cSunken, fg: cPrimary, border: cStrong, width: 1, height: 40, pad: 16}
	bText    = look{hover: cSunken, fg: cPrimary, height: 40, pad: 16}
	bDanger  = look{hover: cWarnSoft, fg: cWarn, height: 40, pad: 16}
	bLight   = look{bg: cWhite, hover: cSoft, fg: cPrimary, height: 40, pad: 16}
	bChip    = look{bg: cSurface, hover: cSunken, fg: cText, border: cStrong, width: 1, height: 40, pad: 16}
	bChipOn  = look{bg: cSoft, hover: cSoft, fg: cPrimary, border: cPrimary, width: 2, height: 40, pad: 16}
	bDay     = look{hover: cSunken, fg: cText, height: 36}
	bDayOn   = look{bg: cPrimary, hover: cHover, fg: cWhite, height: 36}
)

func (l look) slim() look { l.height, l.pad = 32, 12; return l }

func (u *ui) click(key string) *widget.Clickable {
	c := u.clicks[key]
	if c == nil {
		c = new(widget.Clickable)
		u.clicks[key] = c
	}
	return c
}

// press memasang aksi pada isi: klik, Enter, atau Spasi. Aksi dijalankan setelah layar selesai disusun.
func (u *ui) press(id, label string, do func() error, w func(hover bool) W) W {
	return func(gtx C) D {
		c := u.click(id)
		if c.Clicked(gtx) {
			u.todo = do
		}
		return c.Layout(gtx, func(gtx C) D {
			semantic.Button.Add(gtx.Ops)
			semantic.LabelOp(label).Add(gtx.Ops)
			pointer.CursorPointer.Add(gtx.Ops)
			d := w(c.Hovered())(gtx)
			// Tanda fokus hanya untuk keyboard, bukan setelah klik mouse.
			on := gtx.Focused(c)
			if c.Pressed() {
				u.byKey, u.focus = false, c
				if !on {
					gtx.Execute(key.FocusCmd{Tag: c})
				}
			} else if on && u.focus != c {
				u.byKey, u.focus = true, c // berpindah dengan Tab
			}
			if on && u.byKey {
				outline(gtx, clip.UniformRRect(image.Rectangle{Max: d.Size}, gtx.Dp(6)), cWarn, 2)
			}
			return d
		})
	}
}

func (l look) draw(u *ui, label string, hover bool) W {
	bg := l.bg
	if hover {
		bg = l.hover
	}
	return func(gtx C) D {
		least := gtx.Constraints.Min.X
		return box(skin{bg, l.border, l.width, 6}, inset(0, l.pad, 0, l.pad), func(gtx C) D {
			gtx.Constraints.Min = image.Pt(min(gtx.Constraints.Max.X, max(0, least-gtx.Dp(2*l.pad))), gtx.Dp(l.height))
			return layout.Center.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min = image.Point{}
				return u.cut(tBold, l.fg, label)(gtx)
			})
		})(gtx)
	}
}

// btn menggambar tombol. Tanpa aksi, tombol tampil nonaktif.
func (u *ui) btn(key, label string, l look, do func() error) W {
	if do == nil {
		l.bg, l.fg, l.width = cSunken, cMuted, 0
		return l.draw(u, label, false)
	}
	return u.press(key, label, do, func(h bool) W { return l.draw(u, label, h) })
}

// cross adalah tombol hapus kecil bertanda silang.
func (u *ui) cross(key, label string, do func() error) W {
	return u.press(key, label, do, func(h bool) W {
		return func(gtx C) D {
			s := gtx.Dp(32)
			if h {
				fill(gtx, cSunken, 0, 0, s, s, gtx.Dp(6))
			}
			stroke(gtx, cPrimary, 1.5, f32.Pt(11, 11), f32.Pt(21, 21))
			stroke(gtx, cPrimary, 1.5, f32.Pt(21, 11), f32.Pt(11, 21))
			return D{Size: image.Pt(s, s)}
		}
	})
}

// check adalah kotak centang 18 piksel dengan area klik 32 piksel.
func (u *ui) check(key, label string, on bool, do func() error) W {
	mark := func(bool) W {
		return func(gtx C) D {
			semantic.CheckBox.Add(gtx.Ops)
			semantic.SelectedOp(on).Add(gtx.Ops)
			a, z := gtx.Dp(7), gtx.Dp(25)
			rr := clip.UniformRRect(image.Rect(a, a, z, z), gtx.Dp(3))
			if on {
				c := cPrimary
				if do == nil {
					c = cStrong
				}
				paint.FillShape(gtx.Ops, c, rr.Op(gtx.Ops))
				stroke(gtx, cWhite, 2, f32.Pt(11, 16.5), f32.Pt(14.5, 20), f32.Pt(21, 12.5))
			} else {
				paint.FillShape(gtx.Ops, cSurface, rr.Op(gtx.Ops))
				outline(gtx, rr, cStrong, 1)
			}
			return D{Size: image.Pt(gtx.Dp(32), gtx.Dp(32))}
		}
	}
	if do == nil {
		return mark(false)
	}
	return u.press(key, label, do, mark)
}

type opt struct {
	id    int64
	label string
}

func (u *ui) chips(key, legend string, list []opt, val int64, set func(int64)) W {
	var cells []cell
	for _, o := range list {
		l := bChip
		if o.id == val {
			l = bChipOn
		}
		cells = append(cells, fix(u.btn(key+"/"+o.label, o.label, l, func() error { set(o.id); return nil })))
	}
	return u.labeled(legend, hug(line(8, cells...)))
}

// choice adalah pilihan tunggal berbentuk kotak dengan judul dan keterangan.
func (u *ui) choice(key, title, info string, on bool, do func() error) W {
	return u.press(key, title, do, func(h bool) W {
		s := skin{cSurface, cBorder, 1, 6}
		if h {
			s.bg = cSunken
		}
		if on {
			s = skin{cSoft, cPrimary, 2, 6}
		}
		dot := func(gtx C) D {
			n := gtx.Dp(18)
			ring := func(in int, c color.NRGBA) {
				paint.FillShape(gtx.Ops, c, clip.Ellipse{Min: image.Pt(in, in), Max: image.Pt(n-in, n-in)}.Op(gtx.Ops))
			}
			if on {
				ring(0, cPrimary)
				ring(gtx.Dp(2), cSurface)
				ring(gtx.Dp(5), cPrimary)
			} else {
				ring(0, cStrong)
				ring(gtx.Dp(1), cSurface)
			}
			return D{Size: image.Pt(n, n)}
		}
		return box(s, layout.UniformInset(12), full(line(12, fix(dot), grow(vs(2, u.text(tBold, cText, title), u.text(tSmall, cMuted, info))))))
	})
}

// ---- Daftar gulir ----

func (u *ui) list(key string) *widget.List {
	l := u.lists[key]
	if l == nil {
		l = new(widget.List)
		l.Axis = layout.Vertical
		u.lists[key] = l
	}
	return l
}

func (u *ui) scroll(gtx C, key string, n int, w layout.ListElement) D {
	s := material.List(u.th, u.list(key))
	s.AnchorStrategy = material.Overlay
	return s.Layout(gtx, n, w)
}

// short membatasi tinggi daftar di dalam dialog; sisanya digulir.
func (u *ui) short(key string, ws []W) W {
	return func(gtx C) D {
		gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(240))
		gtx.Constraints.Min.Y = 0
		return u.scroll(gtx, key, len(ws), func(gtx C, i int) D { return full(ws[i])(gtx) })
	}
}
