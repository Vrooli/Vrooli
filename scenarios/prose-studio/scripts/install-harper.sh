#!/usr/bin/env bash
# Pinned upstream release; the archive hash is verified before execution.
set -euo pipefail
version=3.4.0
case "$(uname -s):$(uname -m)" in
  Linux:x86_64) target=x86_64-unknown-linux-musl; hash=efb4c3c532fd974bd7332f148eea0dabd7ff2239b7bfc9d6d65d20740cfbb605 ;;
  Linux:aarch64|Linux:arm64) target=aarch64-unknown-linux-musl; hash=a9737811534bcc8630b6817db1703e69d86ed1801e853f30e7621d7f179ca4fc ;;
  Darwin:x86_64) target=x86_64-apple-darwin; hash=454a1c95a45c1c7421051d1c224568670282b0418bda128f32118b507ea7c4c1 ;;
  Darwin:arm64) target=aarch64-apple-darwin; hash=e69d900b99db2af761f640e0a5dc5c4fa7c40e0c69846c76e95e40b5ac454800 ;;
  *) echo "Harper: unsupported host $(uname -s) $(uname -m); install harper-cli on the API PATH." >&2; exit 1 ;;
esac
dest="${XDG_DATA_HOME:-$HOME/.local/share}/prose-studio/harper/$version/$target"
if [[ -x "$dest/harper-cli" ]] && [[ $("$dest/harper-cli" --version 2>/dev/null) == "harper-cli $version" ]]; then
  echo "Harper $version already installed at $dest/harper-cli"
  exit 0
fi
mkdir -p "$dest"
tmp=$(mktemp -d "$dest/.install.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
archive="$tmp/harper.tar.gz"
url="https://github.com/Automattic/harper/releases/download/v$version/harper-cli-$target.tar.gz"
curl -fLsS --retry 2 --connect-timeout 15 --max-time 150 -o "$archive" "$url"
if command -v sha256sum >/dev/null 2>&1; then
  actual=$(sha256sum "$archive"); actual=${actual%% *}
else
  actual=$(shasum -a 256 "$archive"); actual=${actual%% *}
fi
[[ "$actual" == "$hash" ]] || { echo "Harper archive checksum mismatch" >&2; exit 1; }
tar -xzf "$archive" -C "$tmp" harper-cli
chmod 755 "$tmp/harper-cli"
[[ $("$tmp/harper-cli" --version) == "harper-cli $version" ]] || { echo "Harper binary cannot run on this host" >&2; exit 1; }
mv -f "$tmp/harper-cli" "$dest/harper-cli"
echo "Installed offline Harper $version at $dest/harper-cli"
