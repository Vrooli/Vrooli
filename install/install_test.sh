#!/usr/bin/env bash
# Contract tests for the POSIX release installer shim.
#
# The shim owns the trust boundary (manifest signature, helper checksum, CLI
# checksum) and hands the verified files to `vrooli node install-release`.
# Go tests in internal/releaseinstall cover the shared cross-platform install
# behavior itself; this script proves the shim authenticates before executing
# the CLI and forwards the documented flags/environment/exit codes.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "${TMP}"' EXIT
RELEASE="${TMP}/release"
TOOLS="${TMP}/tools"
mkdir -p "${RELEASE}" "${TOOLS}"

cp "${ROOT}/packages/cli-core/install/platform.sh" "${RELEASE}/vrooli-install-lib.sh"
cat > "${RELEASE}/vrooli_linux_amd64" <<'FIXTURE_BINARY'
#!/bin/sh
if [ -n "${FAKE_CLI_RECORD:-}" ]; then
    {
        printf 'argv=%s\n' "$*"
        printf 'version=%s\n' "${VROOLI_VERSION:-}"
        printf 'install_dir=%s\n' "${VROOLI_INSTALL_DIR:-}"
    } > "${FAKE_CLI_RECORD}"
fi
exit "${FAKE_CLI_EXIT:-0}"
FIXTURE_BINARY
chmod 0755 "${RELEASE}/vrooli_linux_amd64"
printf '%s\n' 'fixture-fingerprint' > "${RELEASE}/vrooli_linux_amd64.fp"

openssl genpkey -quiet -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out "${TMP}/private.pem"
openssl pkey -in "${TMP}/private.pem" -pubout -out "${TMP}/public.pem"
cp "${TMP}/public.pem" "${RELEASE}/vrooli-release.pub"

sign_release() {
    (
        cd "${RELEASE}"
        sha256sum vrooli-install-lib.sh vrooli_linux_amd64 vrooli_linux_amd64.fp vrooli-release.pub > SHA256SUMS
        openssl dgst -sha256 -sign "${TMP}/private.pem" SHA256SUMS | openssl base64 -A > SHA256SUMS.sig
    )
}
sign_release

for tool in uname curl openssl mktemp rm sed sha256sum mkdir chmod mv cat cp tr dirname ln; do
    ln -s "$(command -v "${tool}")" "${TOOLS}/${tool}"
done

run_install() {
    local home="$1"
    shift
    local -a extra_env=()
    while [ "$#" -gt 0 ] && [[ "$1" == *=* && "$1" != --* ]]; do
        extra_env+=("$1")
        shift
    done
    env \
        PATH="${TOOLS}" \
        HOME="${home}" \
        VROOLI_RELEASE_BASE_URL="file://${RELEASE}" \
        VROOLI_RELEASE_PUBLIC_KEY_FILE="${TMP}/public.pem" \
        FAKE_CLI_RECORD="${TMP}/cli.record" \
        "${extra_env[@]}" \
        /bin/sh "${ROOT}/install/install.sh" "$@"
}

# --- default handoff ----------------------------------------------------------
rm -f "${TMP}/cli.record"
run_install "${TMP}/home-default" >/dev/null
RECORD=$(cat "${TMP}/cli.record")
grep -q '^argv=node install-release ' <<<"${RECORD}"
grep -q ' --release-base-url file://' <<<"${RECORD}"
grep -q ' --manifest ' <<<"${RECORD}"
grep -q ' --signature ' <<<"${RECORD}"
grep -q ' --public-key ' <<<"${RECORD}"
grep -q ' --binary ' <<<"${RECORD}"
grep -q ' --sidecar ' <<<"${RECORD}"
if grep -q -- '--no-source\|--no-resources\|--cli-only\|--run-setup\|--profile' <<<"${RECORD}"; then
    printf 'default invocation forwarded unexpected flags: %s\n' "${RECORD}" >&2
    exit 1
fi

# --- documented flags ---------------------------------------------------------
rm -f "${TMP}/cli.record"
run_install "${TMP}/home-flags" --run-setup --profile minimal >/dev/null
RECORD=$(cat "${TMP}/cli.record")
grep -q -- '--run-setup' <<<"${RECORD}"
grep -q -- '--profile minimal' <<<"${RECORD}"

rm -f "${TMP}/cli.record"
run_install "${TMP}/home-profile" --profile minimal >/dev/null
grep -q -- '--profile minimal' "${TMP}/cli.record"

rm -f "${TMP}/cli.record"
run_install "${TMP}/home-noresources" --no-resources >/dev/null
grep -q -- '--no-resources' "${TMP}/cli.record"

rm -f "${TMP}/cli.record"
run_install "${TMP}/home-nosource" --no-source >/dev/null
grep -q -- '--no-source' "${TMP}/cli.record"

rm -f "${TMP}/cli.record"
run_install "${TMP}/home-clionly" --cli-only >/dev/null
grep -q -- '--cli-only' "${TMP}/cli.record"

rm -f "${TMP}/cli.record"
run_install "${TMP}/home-env-nosource" VROOLI_INSTALL_SOURCE=0 >/dev/null
grep -q -- '--no-source' "${TMP}/cli.record"

# --- exit code propagation ----------------------------------------------------
set +e
run_install "${TMP}/home-exit" FAKE_CLI_EXIT=4 >/dev/null
RC=$?
set -e
[ "${RC}" -eq 4 ]

# --- external release base still forwards install dir env ---------------------
rm -f "${TMP}/cli.record"
run_install "${TMP}/home-installdir" VROOLI_INSTALL_DIR="${TMP}/custom-bin" >/dev/null
grep -q "^install_dir=${TMP}/custom-bin$" "${TMP}/cli.record"

# --- fresh-host contract: missing OpenSSL is installed via package manager ----
rm -f "${TOOLS}/openssl" "${TMP}/cli.record"
cat > "${TOOLS}/id" <<'FIXTURE_ID'
#!/bin/sh
printf '%s\n' 0
FIXTURE_ID
REAL_OPENSSL=$(command -v openssl)
cat > "${TOOLS}/apt-get" <<FIXTURE_APT
#!/bin/sh
if [ "\${1:-}" = update ]; then
    exit 0
fi
"$(command -v ln)" -sf "${REAL_OPENSSL}" "${TOOLS}/openssl"
FIXTURE_APT
chmod 0755 "${TOOLS}/id" "${TOOLS}/apt-get"
BOOTSTRAP_OUT="${TMP}/bootstrap.out"
run_install "${TMP}/home-bootstrap" >"${BOOTSTRAP_OUT}"
grep -q 'Installing required release verification tools: openssl' "${BOOTSTRAP_OUT}"
[ -f "${TMP}/cli.record" ]
rm -f "${TOOLS}/id" "${TOOLS}/apt-get"
ln -sf "${REAL_OPENSSL}" "${TOOLS}/openssl"

# --- unattended installs use passwordless sudo without prompting --------------
rm -f "${TOOLS}/openssl" "${TMP}/cli.record" "${TMP}/sudo.log"
cat > "${TOOLS}/id" <<'FIXTURE_ID'
#!/bin/sh
printf '%s\n' 1000
FIXTURE_ID
cat > "${TOOLS}/sudo" <<FIXTURE_SUDO
#!/bin/sh
printf 'sudo-argv=%s\n' "\$*" >> "${TMP}/sudo.log"
if [ "\${1:-}" = "-n" ]; then
    shift
fi
exec "\$@"
FIXTURE_SUDO
cat > "${TOOLS}/apt-get" <<FIXTURE_APT
#!/bin/sh
if [ "\${1:-}" = update ]; then
    exit 0
fi
"$(command -v ln)" -sf "${REAL_OPENSSL}" "${TOOLS}/openssl"
FIXTURE_APT
chmod 0755 "${TOOLS}/id" "${TOOLS}/sudo" "${TOOLS}/apt-get"
run_install "${TMP}/home-noninteractive" VROOLI_NONINTERACTIVE=1 >/dev/null
grep -q '^sudo-argv=-n apt-get update$' "${TMP}/sudo.log"
grep -q '^sudo-argv=-n apt-get install -y --no-install-recommends openssl$' "${TMP}/sudo.log"
[ -f "${TMP}/cli.record" ]
rm -f "${TOOLS}/id" "${TOOLS}/sudo" "${TOOLS}/apt-get"
ln -sf "${REAL_OPENSSL}" "${TOOLS}/openssl"

# --- tampered CLI is rejected before execution --------------------------------
printf '%s\n' 'tampered' >> "${RELEASE}/vrooli_linux_amd64"
rm -f "${TMP}/cli.record"
set +e
run_install "${TMP}/home-tamper" >"${TMP}/tamper.out" 2>&1
RC=$?
set -e
[ "${RC}" -ne 0 ]
[ ! -e "${TMP}/cli.record" ]
grep -q 'checksum mismatch' "${TMP}/tamper.out"

# Restore the authenticated release, then prove a bad signature is rejected.
sign_release
printf '%s\n' 'not-a-valid-signature' > "${RELEASE}/SHA256SUMS.sig"
rm -f "${TMP}/cli.record"
set +e
run_install "${TMP}/home-signature" >"${TMP}/signature.out" 2>&1
RC=$?
set -e
[ "${RC}" -ne 0 ]
[ ! -e "${TMP}/cli.record" ]
grep -q 'signature verification failed' "${TMP}/signature.out"

# --- incompatible flags fail before executing anything ------------------------
sign_release
rm -f "${TMP}/cli.record"
set +e
run_install "${TMP}/home-conflict" --run-setup --no-source >"${TMP}/conflict.out" 2>&1
RC=$?
set -e
[ "${RC}" -eq 1 ]
[ ! -e "${TMP}/cli.record" ]
grep -q 'requires source installation' "${TMP}/conflict.out"

# --- missing curl fails with an actionable message ----------------------------
NO_CURL="${TMP}/tools-no-curl"
mkdir -p "${NO_CURL}"
for tool in uname openssl mktemp rm sed sha256sum mkdir chmod mv cat cp tr dirname ln; do
    ln -s "$(command -v "${tool}")" "${NO_CURL}/${tool}"
done
set +e
env \
    PATH="${NO_CURL}" \
    HOME="${TMP}/home-nocurl" \
    VROOLI_RELEASE_BASE_URL="file://${RELEASE}" \
    /bin/sh "${ROOT}/install/install.sh" >"${TMP}/nocurl.out" 2>&1
RC=$?
set -e
[ "${RC}" -eq 1 ]
grep -q 'curl is required' "${TMP}/nocurl.out"

# --- empty profile is rejected before executing anything ----------------------
rm -f "${TMP}/cli.record"
set +e
run_install "${TMP}/home-empty-profile" --profile '' >"${TMP}/empty-profile.out" 2>&1
RC=$?
set -e
[ "${RC}" -eq 2 ]
[ ! -e "${TMP}/cli.record" ]
grep -q 'must not be empty' "${TMP}/empty-profile.out"

# --- help is offline ----------------------------------------------------------
env PATH="/usr/bin:/bin" /bin/sh "${ROOT}/install/install.sh" --help >"${TMP}/help.out"
grep -q 'Usage: install.sh' "${TMP}/help.out"

printf '%s\n' 'installer tests passed'
