#!/usr/bin/env bash
# Build and run disposable Linux AppImages using the installed template tools.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
template=$here/../../templates/vanilla
runtime=${APPIMAGE_RUNTIME:-$(find "${XDG_CACHE_HOME:-$HOME/.cache}/electron-builder/appimage@1.0.3" -path '*/runtimes/runtime-x64' -print -quit)}
test -s "$runtime"
root=${1:?new fixture directory}
mkdir "$root"
mkdir "$root"/{profile,home,tmp}
cp -a "$template/node_modules/electron/dist" "$root/app"
mv "$root/app/electron" "$root/app/Trial"
rm "$root/app/resources/default_app.asar"
mkdir "$root/app/resources/app"
NODE_PATH="$template/node_modules" "$template/node_modules/.bin/esbuild" "$here/main.cjs" --bundle --platform=node --external:electron --outfile="$root/app/resources/app/main.js"
cat >"$root/app/AppRun" <<'APP'
#!/bin/sh
exec "$APPDIR/Trial" --disable-gpu "$@"
APP
chmod +x "$root/app/AppRun"
for version in 1.0.0 1.1.0 1.1.1; do
    printf '{"name":"trial","version":"%s","main":"main.js"}\n' "$version" >"$root/app/resources/app/package.json"
    image="$root/$version.AppImage"
    mksquashfs "$root/app" "$root/body" -noappend -processors 2 -quiet -no-progress -comp zstd -Xcompression-level 1
    cat "$runtime" "$root/body" >"$image"
    chmod +x "$image"
done
mv "$root/1.0.0.AppImage" "$root/My app.AppImage"
cat >"$root/run" <<'RUN'
#!/bin/bash
set -eu
cd "$TRIAL_ROOT"
ulimit -c 0
export PATH=/usr/lib/postgresql/16/bin:$PATH
initdb --auth-local=peer --auth-host=reject --no-locale -E UTF8 -D pgdata >/dev/null
pg_ctl -D pgdata -o "-k $TMPDIR -c listen_addresses='' -c jit=off" -w start
trap 'pg_ctl -D pgdata -m fast -w stop' EXIT
./site.test -test.run '^TestPackagedGuest$' -test.v -test.timeout 170s
cmp 'My app.AppImage' '1.1.1.AppImage'
test ! -f profile/update-trial.json

RUN
chmod +x "$root/run"
rm -r -- "$root/app" "$root/body"
