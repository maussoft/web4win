#!/bin/bash
#
# go install github.com/tc-hib/go-winres@latest
# sudo apt install wine
#
# Cross compiles web4win.exe for Windows and runs it with Wine:
#
#   ./run.sh [url]
#   ./run.sh --demo     # the start page, keeps no history, for screenshots
set -e
cd "$(dirname "$0")"

missing=
command -v go >/dev/null || missing="$missing go"
command -v wine >/dev/null || missing="$missing wine"
winres=$(command -v go-winres || echo ~/go/bin/go-winres)
[ -x "$winres" ] || missing="$missing go-winres"
if [ -n "$missing" ]; then
	echo "missing:$missing" >&2
	echo "install with: sudo apt install golang wine" >&2
	echo "              go install github.com/tc-hib/go-winres@latest" >&2
	exit 1
fi

"$winres" make --arch amd64 --out cmd/web4win/rsrc
GOOS=windows GOARCH=amd64 go build -ldflags="-H windowsgui" -o web4win.exe ./cmd/web4win

exec wine web4win.exe "$@"
