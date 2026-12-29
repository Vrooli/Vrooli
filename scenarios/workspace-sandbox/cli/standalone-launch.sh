#!/usr/bin/env sh
set -eu

bin_dir=$(CDPATH="" cd -- "$(dirname -- "$0")" && pwd)
port=${WORKSPACE_SANDBOX_STANDALONE_PORT:-18765}
api_base="http://127.0.0.1:${port}"
state_dir=${XDG_STATE_HOME:-"$HOME/.local/state"}/workspace-sandbox
mkdir -p "$state_dir"
pid_file="$state_dir/api.pid"

case "$port" in
	*[!0-9]*|0) echo "Invalid standalone port" >&2; exit 1 ;;
esac

if ! command -v curl >/dev/null 2>&1; then
	echo "Install curl to check the standalone API before running commands." >&2
	exit 1
fi

pid=$(cat "$pid_file" 2>/dev/null || true)
case "$pid" in
	*[!0-9]*|0) pid= ;;
esac
if [ -z "$pid" ] || ! kill -0 "$pid" 2>/dev/null; then
	API_PORT="$port" \
	WORKSPACE_SANDBOX_STANDALONE=1 \
	PROJECT_ROOT="${WORKSPACE_SANDBOX_PROJECT_ROOT:-$PWD}" \
	"$bin_dir/workspace-sandbox-api" >"$state_dir/api.log" 2>&1 &
	pid=$!
	printf '%s\n' "$pid" >"$pid_file"
fi

# Wait for the database and control socket before dispatching the command.
# A second invocation can arrive while the first one is still starting up.
attempt=0
while [ "$attempt" -lt 50 ]; do
	if ! kill -0 "$pid" 2>/dev/null; then
		echo "The standalone API exited before becoming ready. Check $state_dir/api.log" >&2
		exit 1
	fi
	if [ "$(curl -q --noproxy '*' --max-time 1 -s -o /dev/null -w '%{http_code}' "$api_base/health")" = 200 ]; then
		WORKSPACE_SANDBOX_API_BASE="$api_base" exec "$bin_dir/workspace-sandbox-cli" "$@"
	fi
	attempt=$((attempt + 1))
	sleep 0.2
done
echo "The standalone API did not become ready. Check $state_dir/api.log" >&2
exit 1
