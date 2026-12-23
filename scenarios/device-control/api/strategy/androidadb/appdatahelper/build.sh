#!/usr/bin/env bash
# Rebuild the pinned Android SQLite helper dex from SqliteHelper.java.
#
# Requires a JDK javac and Android SDK build-tools d8 (ANDROID_HOME or the
# managed ~/.vrooli/resources/android-sdk installation). The resulting
# classes.dex is embedded and digest-pinned by the Go adapter; run the
# appdatahelper Go tests after replacing it.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
sdk="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-$HOME/.vrooli/resources/android-sdk}}"
android_jar="$(ls -1 "$sdk"/platforms/*/android.jar 2>/dev/null | sort -V | tail -1)"
d8="$(ls -1 "$sdk"/build-tools/*/d8 2>/dev/null | sort -V | tail -1)"
[ -n "$android_jar" ] || { echo "android.jar not found under $sdk/platforms" >&2; exit 1; }
[ -n "$d8" ] || { echo "d8 not found under $sdk/build-tools" >&2; exit 1; }
javac="${JAVAC:-$(command -v javac || true)}"
[ -n "$javac" ] || { echo "javac not found (set JAVAC)" >&2; exit 1; }
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
"$javac" -source 8 -target 8 -Xlint:-options -classpath "$android_jar" -d "$work/classes" "$here/SqliteHelper.java"
"$d8" --release --lib "$android_jar" --output "$work" $(find "$work/classes" -name '*.class')
cp "$work/classes.dex" "$here/classes.dex"
sha256sum "$here/classes.dex"
