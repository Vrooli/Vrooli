const { existsSync, readFileSync, rmSync, writeFileSync } = require('node:fs')
const { join } = require('node:path')
const windows = require('./post-build-windows.js')

// AppImage's generated AppRun can silently add --no-sandbox on machines
// with restricted user namespaces. Own the entry point for bundles that
// manage a browser. Electron must either start sandboxed or refuse launch.
exports.default = async function afterPack(context) {
  if (context.electronPlatformName !== 'linux') return windows.default(context)
  const root = context.appOutDir
  const descriptor = join(root, 'resources/bundle/bundle.json')
  if (!existsSync(descriptor)) return
  const manifest = JSON.parse(readFileSync(descriptor, 'utf8'))
  if (!manifest.services.some(service => service.env?.PLAYWRIGHT_BROWSERS_PATH)) return
  const binary = context.packager.executableName
  if (!/^[a-zA-Z0-9][a-zA-Z0-9._-]*$/.test(binary) || !existsSync(join(root, binary))) {
    throw new Error('Missing Linux application executable')
  }
  if (context.packager.config.appImage?.license) {
    throw new Error('Custom AppImage agreements need an explicit sandboxed entry point')
  }

  // electron-builder copies the app into a fresh SquashFS staging tree
  // after this hook. With a shared build umask (0002), those directories
  // would be group-writable and fail the browser payload integrity check
  // on a FUSE mount. Restrict only the managed browser builder process.
  process.umask(0o077)

  // An unprivileged copy beside Electron takes priority over the trusted
  // host helper. It cannot acquire the required ownership inside AppImage.
  rmSync(join(root, 'chrome-sandbox'), { force: true })
  const launcher = `#!/bin/sh
set -eu
[ -z "${'$'}{APPIMAGE_EXIT_AFTER_INSTALL:-}" ] || exit 0
APPDIR=$(dirname "$(readlink -f "$0")")
export APPDIR
case "$(uname -m)" in
  x86_64) arch=x64 ;;
  aarch64) arch=arm64 ;;
  *) echo "Unsupported AppImage architecture" >&2; exit 1 ;;
esac
for arg in "$@"; do
  case "$arg" in
    --no-sandbox*|--disable-*-sandbox*|--renderer-cmd-prefix*) echo "Sandbox override refused" >&2; exit 1 ;;
  esac
done
unset CHROME_DEVEL_SANDBOX ELECTRON_DISABLE_SANDBOX ELECTRON_RUN_AS_NODE NODE_OPTIONS NODE_PATH
helper=$("$APPDIR/resources/bundle/runtime/linux-$arch/runtime" --browser-sandbox-helper)
if [ -n "$helper" ]; then export CHROME_DEVEL_SANDBOX="$helper"; fi
export XDG_DATA_DIRS="$APPDIR/usr/share:${'$'}{XDG_DATA_DIRS:-/usr/local/share:/usr/share}"
export LD_LIBRARY_PATH="$APPDIR/usr/lib${'$'}{LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
exec "$APPDIR/${binary}" "$@"
`
  writeFileSync(join(root, 'AppRun'), launcher, { flag: 'wx', mode: 0o755 })
}
