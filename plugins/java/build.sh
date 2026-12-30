#!/bin/sh
# Makes trapcat.jar from src. Needs JDK 17, so that everybody gets the same file.
set -eu
cd "$(dirname "$0")"
export LC_ALL=C
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
mkdir "$out/api" "$out/jar"
# The stand-in for the server has the same names as the real one, which is all that the compiler needs.
find test/org -name '*.java' > "$out/api.txt"
javac -nowarn -Xlint:-options --release 8 -encoding UTF-8 -d "$out/api" "@$out/api.txt"
javac -Werror -Xlint:all,-options,-deprecation --release 8 -encoding UTF-8 -cp "$out/api" -d "$out/jar" src/net/trapcat/*.java
cp src/plugin.yml src/config.yml "$out/jar"
to=$(pwd)
cd "$out/jar"
jar --create --file "$to/trapcat.jar" --no-manifest --no-compress --date=2026-01-01T00:00:00Z plugin.yml config.yml net/trapcat/*.class
