#!/usr/bin/env bash
# Membuat versi lama (WebView2), build/bin/Qerjoo-web.exe (dijalankan dari WSL).
set -euo pipefail
cd "$(dirname "$0")"
export PATH="$HOME/.local/go/bin:$PATH" CGO_ENABLED=0
go run github.com/wailsapp/wails/v2/cmd/wails@v2.17.4 build -platform windows/amd64 -s -skipbindings -m -nosyncgomod -trimpath
ls -l build/bin
