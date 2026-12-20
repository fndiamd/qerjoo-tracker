#!/usr/bin/env bash
# Membuat Qerjoo.exe versi native untuk Windows (dijalankan dari WSL).
# Pakai: build.sh [nama berkas hasil, bawaan build/bin/Qerjoo.exe]
set -euo pipefail
cd "$(dirname "$0")"
OUT="${1:-../build/bin/Qerjoo.exe}"
export PATH="$HOME/.local/go/bin:$PATH" CGO_ENABLED=0
go run ikon.go
GOOS=windows go build -trimpath -ldflags "-s -w -H windowsgui" -o "$OUT" .
ls -l "$OUT"
