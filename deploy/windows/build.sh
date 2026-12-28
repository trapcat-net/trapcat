#!/bin/sh
# Builds the setup for Windows. Needs NSIS 3.
# Usage: build.sh BUILD trapcat.exe trapcat-gui.exe trapcat-setup.exe
set -eu
[ $# -eq 4 ] || { echo "usage: $0 BUILD trapcat.exe trapcat-gui.exe setup.exe" >&2; exit 2; }
makensis -V2 -WX "-DBUILD=$1" "-DAGENT=$(realpath "$2")" "-DWINDOW=$(realpath "$3")" \
	"-DOUT=$(realpath -m "$4")" "$(dirname "$0")/setup.nsi"
