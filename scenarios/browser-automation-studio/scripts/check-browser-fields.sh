#!/usr/bin/env bash
# Exercise a disposable owner, browser and synthetic authority with the real CLI.
set -euo pipefail
cd "$(dirname "$0")/.."
work="$(mktemp -d)"
driver=""
cleanup() {
  if [[ -n "$driver" ]]; then
    kill "$driver" 2>/dev/null || true
    wait "$driver" || true
  fi
  rm -rf -- "$work"
}
trap cleanup EXIT
(cd cli && go build -o "$work/bas" .)
(cd playwright-driver && node scripts/build.mjs --output-dir "$work/dist")
port=$(python3 -c "import socket;s=socket.socket();s.bind(('127.0.0.1',0));print(s.getsockname()[1])")
export BAS_BROWSER_TARGET_TEST_DRIVER_URL="http://127.0.0.1:$port" BAS_WORKSPACE_AGENT_TEST_CLI="$work/bas"
(
  cd playwright-driver
  exec env NODE_PATH="$PWD/node_modules" PLAYWRIGHT_DRIVER_HOST=127.0.0.1 PLAYWRIGHT_DRIVER_PORT="$port" \
    METRICS_ENABLED=false node "$work/dist/server.js"
) >"$work/driver.log" 2>&1 &
driver=$!
for _ in {1..60}; do
  if ! kill -0 "$driver" 2>/dev/null; then break; fi
  if curl -fs --max-time 1 "$BAS_BROWSER_TARGET_TEST_DRIVER_URL/health" >/dev/null; then
    (cd api && go test -count=1 -v ./automation/agentaccess -run '^TestWorkspaceAgentUsesOrdinaryBrowserCLI$')
    exit 0
  fi
  sleep 0.5
done
tail -20 "$work/driver.log" >&2
exit 1
