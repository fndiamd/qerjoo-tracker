//go:build ignore

// Membuat rsrc_windows_amd64.syso: ikon, manifes, dan keterangan versi Qerjoo.exe.
package main

import (
	"image/png"
	"log"
	"os"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

func main() {
	f, err := os.Open("../build/appicon.png")
	check(err)
	img, err := png.Decode(f)
	check(err)
	icon, err := winres.NewIconFromResizedImage(img, nil)
	check(err)
	var rs winres.ResourceSet
	check(rs.SetIcon(winres.ID(1), icon))
	rs.SetManifest(winres.AppManifest{DPIAwareness: winres.DPIPerMonitorV2, ExecutionLevel: winres.AsInvoker, UseCommonControlsV6: true})
	var v version.Info
	v.SetFileVersion("2.0.0.0")
	v.SetProductVersion("2.0.0.0")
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
