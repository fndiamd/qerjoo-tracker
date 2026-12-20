#!/usr/bin/env bash
# Membuat build/bin/Qerjoo-Setup.exe, berisi aplikasi dan penghapusnya (dijalankan dari WSL).
set -euo pipefail
cd "$(dirname "$0")"
bash ../build.sh
export PATH="$HOME/.local/go/bin:$PATH" CGO_ENABLED=0
cp ../rsrc_windows_amd64.syso .
trap 'rm -rf isi rsrc_windows_amd64.syso' EXIT
mkdir -p isi
export GOOS=windows
F=(-trimpath -ldflags "-s -w -H windowsgui")
go vet -tags hapus .
go build -tags hapus "${F[@]}" -o isi/hapus.exe .
gzip -9 -n -c ../../build/bin/Qerjoo.exe > isi/app.gz
gzip -9 -n -c isi/hapus.exe > isi/hapus.gz
go vet .
go build "${F[@]}" -o ../../build/bin/Qerjoo-Setup.exe .
gofmt -l .
ls -l ../../build/bin
