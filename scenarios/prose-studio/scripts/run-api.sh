#!/usr/bin/env bash
set -euo pipefail
case "$(uname -s):$(uname -m)" in
  Linux:x86_64) target=x86_64-unknown-linux-musl ;;
  Linux:aarch64|Linux:arm64) target=aarch64-unknown-linux-musl ;;
  Darwin:x86_64) target=x86_64-apple-darwin ;;
  Darwin:arm64) target=aarch64-apple-darwin ;;
  *) target=unsupported ;;
esac
harper_dir="${XDG_DATA_HOME:-$HOME/.local/share}/prose-studio/harper/3.4.0/$target"
if [[ -x "$harper_dir/harper-cli" ]]; then
  export PATH="$harper_dir:$PATH"
fi
exec "$@"
