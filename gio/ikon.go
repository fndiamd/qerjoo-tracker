//go:build ignore

// Membuat rsrc_windows_amd64.syso: ikon, manifes, dan keterangan versi Qerjoo.exe.
// Ikon yang sama disimpan ke build/windows/icon.ico untuk versi lama.
package main

import (
	"image"
	"image/png"
	"log"
	"os"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
	"golang.org/x/image/draw"
)

func main() {
	var sizes []image.Image
	add := func(path string, px ...int) {
		f, err := os.Open(path)
		check(err)
		defer f.Close()
		img, err := png.Decode(f)
		check(err)
		for _, n := range px {
			m := image.NewNRGBA(image.Rect(0, 0, n, n))
			draw.CatmullRom.Scale(m, m.Bounds(), img, img.Bounds(), draw.Src, nil)
			sizes = append(sizes, m)
		}
	}
	add("../build/appicon.png", 256, 128, 64, 48, 40, 32)
	add("../build/appicon-kecil.png", 24, 20, 16) // gambar utuh tidak terbaca di ukuran ini
	icon, err := winres.NewIconFromImages(sizes)
	check(err)
	ico, err := os.Create("../build/windows/icon.ico")
	check(err)
	check(icon.SaveICO(ico))
	check(ico.Close())
	var rs winres.ResourceSet
	check(rs.SetIcon(winres.ID(1), icon))
	rs.SetManifest(winres.AppManifest{DPIAwareness: winres.DPIPerMonitorV2, ExecutionLevel: winres.AsInvoker, UseCommonControlsV6: true})
	var v version.Info
	v.SetFileVersion("2.1.0.0")
	v.SetProductVersion("2.1.0.0")
	for k, s := range map[string]string{"ProductName": "Qerjoo", "FileDescription": "Qerjoo", "OriginalFilename": "Qerjoo.exe"} {
		check(v.Set(version.LangDefault, k, s))
	}
	rs.SetVersionInfo(v)
	out, err := os.Create("rsrc_windows_amd64.syso")
	check(err)
	check(rs.WriteObject(out, winres.ArchAMD64))
	check(out.Close())
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
