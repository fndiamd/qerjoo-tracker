#!/usr/bin/env bash
# Pembantu Git Bash: menjalankan skrip project di WSL.
W=$(MSYS_NO_PATHCONV=1 wsl.exe -- wslpath -a "$(cd "$(dirname "$0")" && pwd -W)" | tr -d '\r')
MSYS_NO_PATHCONV=1 exec wsl.exe -- bash "$W/$1" "${@:2}"
