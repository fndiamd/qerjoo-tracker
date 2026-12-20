#!/usr/bin/env bash
# Bagian test.sh yang berjalan di WSL.
set -euo pipefail
cd "$(dirname "$0")"
export PATH="$HOME/.local/go/bin:$PATH" CGO_ENABLED=0 GOOS=windows
gofmt -l .
go vet .
go test -c -o uji.exe .
