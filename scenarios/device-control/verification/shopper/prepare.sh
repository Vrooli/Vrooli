#!/usr/bin/env bash
# Ubuntu Noble amd64. Downloads packages into a private directory without
# installing anything on the host or executing package maintainer scripts.
set -euo pipefail
umask 077
out=${1:?new staging directory}
previous=$(realpath "${2:?local Aquila 0.0.1 AppImage}")
successor=$(realpath "${3:?local Aquila 0.0.3 AppImage}")
browser=$(realpath "${4:?Playwright chrome-linux distribution}")
test -x "$browser/chrome"
test -f "$(dirname "$successor")/stable-linux.yml"
bash "$(dirname "$0")/prepare-base.sh" "$out"
cd "$out"
umask 022
cp -a "$browser" root/opt/chromium
cp "$previous" root/opt/shop/Aquila-0.0.1.AppImage
cp "$successor" root/opt/shop/Aquila-0.0.3.AppImage
cp "$(dirname "$successor")/stable-linux.yml" root/opt/shop/
(cd root/opt/shop && sha256sum -- *.AppImage >SHA256SUMS)
