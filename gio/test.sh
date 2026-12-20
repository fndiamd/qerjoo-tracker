#!/usr/bin/env bash
# Menguji semua layar tanpa membuka jendela (dijalankan dari Git Bash).
# Pakai: bash gio/test.sh [folder untuk gambar layar]
set -euo pipefail
cd "$(dirname "$0")/.."
bash w.sh gio/build-test.sh
[ $# -gt 0 ] && { mkdir -p "$1"; export QERJOO_OUT="$(cd "$1" && pwd -W)"; }
cd gio && trap 'rm -f uji.exe' EXIT
./uji.exe -test.v
