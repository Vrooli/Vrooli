#!/usr/bin/env bash
set -euo pipefail

repo_root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
evidence_dir=${1:?Usage: test-math-research-clean-host.sh EVIDENCE_DIR}
mkdir -p -- "$evidence_dir"
evidence_dir=$(cd -- "$evidence_dir" && pwd)
sandbox=$(mktemp -d "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/vrooli-mathlib-clean.XXXXXXXX")
trap 'rm -rf -- "$sandbox"' EXIT
mkdir -p "$sandbox/bin" "$sandbox/user"

go_root=$(go env GOROOT)
go_module_cache=$(go env GOMODCACHE)

clean_run() {
  env -i \
    HOME="$sandbox/user" \
    XDG_CACHE_HOME="$sandbox/user/.cache" \
    XDG_CONFIG_HOME="$sandbox/user/.config" \
    XDG_DATA_HOME="$sandbox/user/.local/share" \
    XDG_STATE_HOME="$sandbox/user/.local/state" \
    ELAN_HOME="$sandbox/elan" \
    VROOLI_MATHLIB_CACHE_DIR="$sandbox/mathlib" \
    VROOLI_ROOT="$repo_root" \
    VROOLI_CLI_BIN="$sandbox/bin/vrooli" \
    VROOLI_LOCAL_REFRESH=0 \
    GOROOT="$go_root" GOFLAGS="${GOFLAGS:-}" GOMAXPROCS="${GOMAXPROCS:-}" \
    GOCACHE="$sandbox/go-build" GOMODCACHE="$go_module_cache" GOWORK=off \
    PATH="$sandbox/bin:$go_root/bin:/usr/local/bin:/usr/bin:/bin" \
    HTTPS_PROXY="${HTTPS_PROXY:-}" HTTP_PROXY="${HTTP_PROXY:-}" NO_PROXY="${NO_PROXY:-}" \
    https_proxy="${https_proxy:-}" http_proxy="${http_proxy:-}" no_proxy="${no_proxy:-}" \
    "$@"
}

cd "$repo_root"
clean_run bwrap --unshare-all --ro-bind /usr /usr --ro-bind-try /lib /lib \
  --ro-bind-try /lib64 /lib64 --proc /proc --dev /dev -- /usr/bin/true \
  2>&1 | tee "$evidence_dir/bubblewrap.log"
clean_run go build -o "$sandbox/bin/vrooli" ./cmd/vrooli
clean_run vrooli resource install mathlib 2>&1 | tee "$evidence_dir/install.log"

resource="$sandbox/user/.vrooli/bin/resource-mathlib"
clean_run "$resource" profile inspect --json | tee "$evidence_dir/profile.json"
jq -e '.ready == true and (.lean_path | length > 0)' "$evidence_dir/profile.json" >/dev/null

clean_run env PATH="$(dirname "$resource"):$sandbox/bin:$go_root/bin:/usr/local/bin:/usr/bin:/bin" \
  python3 scenarios/math-research/prover-workspace/test_premises.py -v \
  2>&1 | tee "$evidence_dir/premise-tests.log"

cd scenarios/math-research/api
clean_run env MATH_RESEARCH_TEST_RESOURCE="$resource" \
  go test -count=1 -json ./internal/verify -run '^(TestOfflineVerifier|TestResearchExamples)$' \
  | tee "$evidence_dir/verifier-tests.jsonl"
jq -e -s '
  all(.[]; .Action != "skip") and
  ([.[] | select(.Action == "pass") | .Test] as $passed |
    ["TestOfflineVerifier/valid", "TestOfflineVerifier/unfinished",
     "TestOfflineVerifier/wrong,_weaker_statement", "TestOfflineVerifier/new_top-level_command",
     "TestOfflineVerifier/custom_axiom", "TestOfflineVerifier/host_environment_is_cleared",
     "TestResearchExamples/euclid", "TestResearchExamples/wowii-268"] - $passed | length == 0)
' "$evidence_dir/verifier-tests.jsonl" >/dev/null
