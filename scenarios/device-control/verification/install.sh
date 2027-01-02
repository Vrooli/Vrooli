#!/bin/sh
# The extracted package is offline. Verify the archive against your own
# trusted digest before running this installer.
set -eu
umask 077
root=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd -P)
name=device-control-verification
dest=${XDG_BIN_HOME:-"$HOME/.local/bin"}
( cd "$root" && sha256sum --check SHA256SUMS )
mkdir -p -- "$dest"
if [ -e "$dest/$name" ] || [ -L "$dest/$name" ]; then
  if [ ! -L "$dest/$name" ] && [ -x "$dest/$name" ] && cmp -s "$root/bin/$name" "$dest/$name"; then
    exit 0
  fi
  echo "Choose another XDG_BIN_HOME or move the existing client first." >&2
  exit 1
fi
temp=$(mktemp "$dest/.verification.XXXXXXXX")
trap 'rm -f "$temp"' EXIT
cp "$root/bin/$name" "$temp"
chmod 700 "$temp"
ln -T -- "$temp" "$dest/$name"
