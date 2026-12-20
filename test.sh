#!/usr/bin/env bash
# Memeriksa dan menguji aturan aplikasi (dijalankan dari WSL).
set -euo pipefail
cd "$(dirname "$0")"
export PATH="$HOME/.local/go/bin:$PATH"
gofmt -l .
go vet ./core
go test ./core "$@"
