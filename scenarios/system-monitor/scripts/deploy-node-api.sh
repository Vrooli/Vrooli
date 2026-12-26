#!/usr/bin/env bash
# Build and deploy the Vega node API to a remote machine.
#
# Usage:
#   scripts/deploy-node-api.sh --host user@machine [--ssh-key PATH] \
#     [--remote-root ~/vrooli] [--build-root /tmp/vega-src] [--go-bin PATH]
#
# The source is synced as a self-contained build tree, compiled on the remote
# host with CGO enabled (required for macOS Mach/IOKit collectors), installed
# atomically, and supervised with a LaunchAgent on macOS or systemd/nohup on
# Linux. The service keeps the previous process environment so the scenario
# port and runtime identity stay consistent.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../../.." && pwd)"

HOST="${VEGA_NODE_HOST:-}"
SSH_KEY="${VEGA_NODE_SSH_KEY:-}"
REMOTE_ROOT="${VEGA_NODE_ROOT:-}"
BUILD_ROOT="${VEGA_NODE_BUILD_ROOT:-/tmp/vega-src}"
GO_BIN="${VEGA_NODE_GO_BIN:-}"
NO_SERVICE=0

usage() {
  sed -n '2,15p' "$0"
  exit "${1:-1}"
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --host) HOST="${2:?--host requires user@machine}"; shift 2 ;;
    --ssh-key) SSH_KEY="${2:?--ssh-key requires a path}"; shift 2 ;;
    --remote-root) REMOTE_ROOT="${2:?--remote-root requires a path}"; shift 2 ;;
    --build-root) BUILD_ROOT="${2:?--build-root requires a path}"; shift 2 ;;
    --go-bin) GO_BIN="${2:?--go-bin requires a path}"; shift 2 ;;
    --no-service) NO_SERVICE=1; shift ;;
    -h|--help) usage 0 ;;
    *) echo "Unknown option: $1" >&2; usage 1 ;;
  esac
done

if [ -z "$HOST" ]; then
  echo "Set --host user@machine or VEGA_NODE_HOST." >&2
  usage 1
fi

SSH_ARGS=(-o BatchMode=yes -o ConnectTimeout=10)
SCP_ARGS=(-q -o BatchMode=yes -o ConnectTimeout=10)
if [ -n "$SSH_KEY" ]; then
  SSH_ARGS+=(-i "$SSH_KEY")
  SCP_ARGS+=(-i "$SSH_KEY")
fi
ssh_cmd() { ssh "${SSH_ARGS[@]}" "$HOST" "$@"; }

if [ -z "$REMOTE_ROOT" ]; then
  REMOTE_ROOT="$(ssh_cmd 'printf "%s" "$HOME"')/vrooli"
fi
if [ -z "$GO_BIN" ]; then
  GO_BIN="$(ssh_cmd 'if [ -x "$HOME/.vrooli/opt/go/go/bin/go" ]; then printf "%s" "$HOME/.vrooli/opt/go/go/bin/go"; else command -v go || true; fi')"
fi
if [ -z "$GO_BIN" ]; then
  echo "No Go toolchain found on $HOST. Set --go-bin." >&2
  exit 1
fi

echo "Building source snapshot for $HOST..."
# Resolve the exact local package directories needed by the node API so the
# snapshot stays small and follows future imports automatically.
mapfile -t LOCAL_DIRS < <(
  cd "$REPO_ROOT/scenarios/system-monitor/api" && \
  GOWORK=off go list -deps -f '{{.Dir}}' ./cmd/server | \
  python3 -c 'import os,sys
root=os.path.realpath(sys.argv[1]) + os.sep
dirs=[]
seen=set()
for line in sys.stdin:
    path=os.path.realpath(line.strip())
    if path.startswith(root):
        rel=os.path.relpath(path, root)
        if rel not in seen and rel != "." and not rel.startswith("scenarios/system-monitor/api"):
            seen.add(rel)
            dirs.append(rel)
chosen=[]
for rel in sorted(dirs, key=lambda value: (value.count("/"), value)):
    if not any(rel == parent or rel.startswith(parent + "/") for parent in chosen):
        chosen.append(rel)
for rel in chosen:
    print(rel)
for module in ["packages/api-core","packages/cli-core","packages/cliresolve","packages/binaryfetch","packages/envkit-go","packages/platform-go","packages/repo-contract-go","packages/proto"]:
    for name in ["go.mod","go.sum"]:
        rel=module + "/" + name
        if os.path.isfile(os.path.join(sys.argv[1], rel)) and not any(rel == parent or rel.startswith(parent + "/") for parent in chosen):
            print(rel)
' "$REPO_ROOT"
)
LOCAL_FILES=(
  go.mod go.sum
  scenarios/system-monitor/api
  "${LOCAL_DIRS[@]}"
)
tar -czf - -C "$REPO_ROOT" \
  --exclude='*/bin' --exclude='*.freshness.json' --exclude='coverage.out' --exclude='system-monitor-api' \
  "${LOCAL_FILES[@]}" | ssh_cmd "rm -rf '$BUILD_ROOT' && mkdir -p '$BUILD_ROOT' && tar -xzf - -C '$BUILD_ROOT'"

echo "Compiling node API with CGO on $HOST..."
ssh_cmd "cd '$BUILD_ROOT/scenarios/system-monitor/api' && CGO_ENABLED=1 GOWORK=off '$GO_BIN' build -mod=mod -buildvcs=false -o '$BUILD_ROOT/system-monitor-api-new' ./cmd/server"

echo "Installing and restarting node service..."
ssh_cmd "cat > /tmp/vega-node-api-service.py" < "$SCRIPT_DIR/node_api_service.py"
SERVICE_ARGS="--repo-root '$REMOTE_ROOT' --binary '$BUILD_ROOT/system-monitor-api-new'"
if [ "$NO_SERVICE" -eq 1 ]; then SERVICE_ARGS="$SERVICE_ARGS --no-service"; fi
ssh_cmd "python3 /tmp/vega-node-api-service.py $SERVICE_ARGS"
