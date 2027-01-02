#!/usr/bin/env bash
# Ubuntu Noble amd64. Downloads packages into a private directory without
# installing anything on the host or executing package maintainer scripts.
set -euo pipefail
umask 077
out=${1:?new staging directory}
mkdir -m700 "$out"
cd "$out"
umask 022
mkdir -p debs/partial root/opt/shop
touch status
apt-get -o Dir::State::status="$PWD/status" -o Dir::Cache::archives="$PWD/debs" \
  -o Debug::NoLocking=1 --download-only -y --no-install-recommends install \
  linux-image-6.8.0-31-generic xvfb xdotool x11-apps libfuse2t64 libgtk-3-0t64 \
  libnss3 libasound2t64 libgbm1 libxss1 libxtst6 libdrm2 libnspr4 libxkbcommon0 \
  fonts-dejavu-core python3-websocket python3 xkb-data libgl1-mesa-dri dbus-x11 \
  bash coreutils passwd util-linux unzip ca-certificates fuse python3-pil libnss3-tools libc-bin "${@:2}"
for package in debs/*.deb; do dpkg-deb -x "$package" root; done
# dpkg-deb extraction omits the merged-/usr setup performed by installation.
for dir in bin sbin lib; do
  if [[ ! -L "root/$dir" ]]; then
    cp -a "root/$dir/." "root/usr/$dir/"
    mv "root/$dir" "unmerged-$dir"
    ln -s "usr/$dir" "root/$dir"
  fi
done
cp /usr/bin/busybox root/usr/bin/
ln -sfn bash root/usr/bin/sh
