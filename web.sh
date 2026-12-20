#!/usr/bin/env bash
# Menjalankan server uji di http://127.0.0.1:8765 dengan data sementara (dari WSL).
set -euo pipefail
cd "$(dirname "$0")"
export PATH="$HOME/.local/go/bin:$PATH"
exec go run ./cmd/web "$@"
