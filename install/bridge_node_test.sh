#!/usr/bin/env bash
# Contract tests for the machine-side Bridge node join wrapper. The wrapper is
# intentionally thin: it runs the signed installer, then delegates setup,
# pairing, service, and online verification to `vrooli node join`.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "${TMP}"' EXIT

FAKE_INSTALL="${TMP}/install.sh"
cat > "${FAKE_INSTALL}" <<'FAKE'
#!/bin/sh
set -eu
printf 'install-argv=%s\n' "$*" >> "$FAKE_INSTALL_LOG"
printf 'install-version=%s\n' "${VROOLI_VERSION:-}" >> "$FAKE_INSTALL_LOG"
install_dir="${VROOLI_INSTALL_DIR:-${HOME}/.vrooli/bin}"
mkdir -p "$install_dir"
cat > "${install_dir}/vrooli" <<'CLI'
#!/usr/bin/env bash
set -euo pipefail
printf 'join-argv=%s\n' "$*" >> "$FAKE_JOIN_LOG"
exit "${FAKE_JOIN_EXIT:-0}"
CLI
chmod 755 "${install_dir}/vrooli"
FAKE
chmod 755 "${FAKE_INSTALL}"

run_bridge() {
    local home="$1"; shift
    env HOME="$home" VROOLI_INSTALL_DIR="${home}/custom-bin" \
        VROOLI_INSTALL_SCRIPT_URL="file://${FAKE_INSTALL}" \
        FAKE_INSTALL_LOG="${TMP}/install.log" FAKE_JOIN_LOG="${TMP}/join.log" \
        sh "${ROOT}/install/bridge-node.sh" "$@"
}

home="${TMP}/home"
mkdir -p "$home"
run_bridge "$home" --control-plane-url=http://cp:18767 --profile=minimal --node-name='my node' >/dev/null
grep -Fq 'install-argv=--profile minimal' "${TMP}/install.log"
grep -Fq 'install-version=edge' "${TMP}/install.log"
grep -Fq 'join-argv=node join --control-plane-url http://cp:18767 --setup-profile minimal --node-name my node' "${TMP}/join.log"

rm -f "${TMP}/join.log" "${TMP}/install.log"
set +e
run_bridge "$home" --control-plane-url http://cp:18767 --node-name plain >/dev/null
RC=$?
set -e
[ "$RC" -eq 0 ]
grep -Fq 'install-argv=--profile production' "${TMP}/install.log"
grep -Fq 'join-argv=node join --control-plane-url http://cp:18767 --setup-profile production --node-name plain' "${TMP}/join.log"

# The chosen profile scopes both the installer footprint and setup.
rm -f "${TMP}/join.log" "${TMP}/install.log"
run_bridge "$home" --control-plane-url http://cp:18767 --profile development >/dev/null
grep -Fq 'install-argv=--profile development' "${TMP}/install.log"
grep -Fq 'join-argv=node join --control-plane-url http://cp:18767 --setup-profile development' "${TMP}/join.log"

# Unknown join options may appear anywhere and are preserved for node join.
rm -f "${TMP}/join.log" "${TMP}/install.log"
run_bridge "$home" --force-setup --control-plane-url http://cp:18767 --node-name=box >/dev/null
grep -Fq 'join-argv=node join --control-plane-url http://cp:18767 --setup-profile production --force-setup --node-name box' "${TMP}/join.log"

# --no-resources forces the managed-service artifact skip at the installer
# without being forwarded as an unknown flag to node join.
rm -f "${TMP}/join.log" "${TMP}/install.log"
run_bridge "$home" --control-plane-url http://cp:18767 --profile development --no-resources >/dev/null
grep -Fq 'install-argv=--profile development --no-resources' "${TMP}/install.log"
grep -Fq 'join-argv=node join --control-plane-url http://cp:18767 --setup-profile development' "${TMP}/join.log"
if grep -Fq -- '--no-resources' "${TMP}/join.log"; then
    printf '%s\n' '--no-resources leaked into node join argv' >&2
    exit 1
fi

set +e
run_bridge "$home" --node-name missing-url >/dev/null 2>&1
RC=$?
set -e
[ "$RC" -eq 2 ]

set +e
run_bridge "$home" --control-plane-url http://cp:18767 --profile '' >/dev/null 2>&1
RC=$?
set -e
[ "$RC" -eq 2 ]

# Missing curl fails before any installer download or node mutation.
set +e
env HOME="$home" PATH="/nonexistent" /bin/sh "${ROOT}/install/bridge-node.sh" \
    --control-plane-url http://cp:18767 >"${TMP}/no-curl.out" 2>"${TMP}/no-curl.err"
RC=$?
set -e
[ "$RC" -eq 1 ]
grep -Fq 'curl is required' "${TMP}/no-curl.err"

printf '%s\n' 'bridge-node wrapper tests passed'
