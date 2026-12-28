#!/usr/bin/env bash
#
# Contract tests for the POSIX bootstrap launcher. Real orchestration behavior
# is covered by Go tests in internal/nodebootstrap; this script proves the
# launcher delegates to `vrooli node join`, preserves arguments/env/exit codes,
# emits one marker envelope on early acquisition failure, and obtains the CLI
# from the signed release installer (cli-only) when no prebuilt CLI exists.

set -euo pipefail

SCRIPT_DIR="$(cd "${BASH_SOURCE[0]%/*}" && pwd)"
readonly SCRIPT="${SCRIPT_DIR}/bootstrap.sh"
WORKROOT="$(mktemp -d)"
trap 'rm -rf "$WORKROOT"' EXIT

PASS=0
FAIL=0
check() {
  if [ "$2" -eq 0 ]; then PASS=$((PASS + 1)); printf 'ok   %s\n' "$1"
  else FAIL=$((FAIL + 1)); printf 'FAIL %s\n' "$1"; fi
}

new_home() {
  HOME_DIR="${WORKROOT}/home-${1:-$RANDOM}"
  rm -rf "$HOME_DIR"
  mkdir -p "$HOME_DIR"
}

make_fake_vrooli() {
  local path="$1"
  mkdir -p "$(dirname "$path")"
  cat >"$path" <<'FAKE'
#!/usr/bin/env bash
set -euo pipefail
[ -n "${FAKE_VROOLI_LOG:-}" ] && printf 'argv=%s\n' "$*" >>"$FAKE_VROOLI_LOG"
[ -n "${FAKE_VROOLI_LOG:-}" ] && printf 'source=%s\n' "${VROOLI_SOURCE_ROOT:-}" >>"$FAKE_VROOLI_LOG"
[ -n "${FAKE_VROOLI_LOG:-}" ] && printf 'code=%s\n' "${BRIDGE_PAIRING_CODE:-}" >>"$FAKE_VROOLI_LOG"
[ -n "${FAKE_VROOLI_LOG:-}" ] && printf 'refresh=%s\n' "${VROOLI_LOCAL_REFRESH:-}" >>"$FAKE_VROOLI_LOG"
printf 'VBOOTSTRAP v=1 event=run-start detail="vrooli-bridge node bootstrap"\n'
printf 'VBOOTSTRAP v=1 event=run-ok detail="node test-node paired and online"\n'
exit "${FAKE_VROOLI_EXIT:-0}"
FAKE
  chmod 755 "$path"
}

make_fake_installer() {
  local path="$1"
  mkdir -p "$(dirname "$path")"
  cat >"$path" <<'FAKE'
#!/bin/sh
set -eu
[ -n "${FAKE_INSTALL_LOG:-}" ] && {
  printf 'argv=%s\n' "$*" >>"$FAKE_INSTALL_LOG"
  printf 'version=%s\n' "${VROOLI_VERSION:-}" >>"$FAKE_INSTALL_LOG"
}
if [ "${FAKE_INSTALL_EXIT:-0}" != 0 ]; then
  printf 'fake installer failed\n' >&2
  exit "${FAKE_INSTALL_EXIT}"
fi
install_dir="${VROOLI_INSTALL_DIR:-${HOME}/.vrooli/bin}"
mkdir -p "$install_dir"
cat >"${install_dir}/vrooli" <<'CLI'
#!/usr/bin/env bash
set -euo pipefail
[ -n "${FAKE_VROOLI_LOG:-}" ] && printf 'argv=%s\n' "$*" >>"$FAKE_VROOLI_LOG"
printf 'VBOOTSTRAP v=1 event=run-start detail="vrooli-bridge node bootstrap"\n'
printf 'VBOOTSTRAP v=1 event=run-ok detail="node installed paired and online"\n'
exit 0
CLI
chmod 755 "${install_dir}/vrooli"
FAKE
  chmod 755 "$path"
}

# --- prebuilt release CLI delegation -----------------------------------------
new_home release
RELEASE_LOG="${WORKROOT}/release-vrooli.log"
make_fake_vrooli "${HOME_DIR}/.vrooli/bin/vrooli"
OUT="${WORKROOT}/release.out"
ERR="${WORKROOT}/release.err"
set +e
HOME="$HOME_DIR" PATH="/usr/bin:/bin:/usr/local/bin" \
  FAKE_VROOLI_LOG="$RELEASE_LOG" BRIDGE_PAIRING_CODE="env-secret" \
  sh "$SCRIPT" --control-plane-url http://cp:18767 --setup-profile minimal --node-name my-node >"$OUT" 2>"$ERR"
RC=$?
set -e
check "release CLI delegation exits 0" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "delegates to node join with original argv" "$(grep -Fq 'argv=node join --control-plane-url http://cp:18767 --setup-profile minimal --node-name my-node' "$RELEASE_LOG" && echo 0 || echo 1)"
check "passes through VBOOTSTRAP markers" "$(grep -q 'event=run-ok' "$OUT" && echo 0 || echo 1)"
check "keeps pairing code in the environment" "$(grep -Fq 'code=env-secret' "$RELEASE_LOG" && echo 0 || echo 1)"
check "leaves vrooli's check of itself switched on" "$(grep -Fxq 'refresh=' "$RELEASE_LOG" && echo 0 || echo 1)"
check "pairing code never appears in argv" "$(grep -Fq 'argv=node join' "$RELEASE_LOG" && ! grep -Fq 'env-secret' <(grep '^argv=' "$RELEASE_LOG") && echo 0 || echo 1)"

make_fake_vrooli "${HOME_DIR}/.vrooli/bin/vrooli"
set +e
HOME="$HOME_DIR" PATH="/usr/bin:/bin:/usr/local/bin" FAKE_VROOLI_LOG="$RELEASE_LOG" FAKE_VROOLI_EXIT=4 \
  sh "$SCRIPT" --control-plane-url http://cp:18767 >/dev/null 2>&1
RC=$?
set -e
check "delegated exit code propagates" "$([ "$RC" -eq 4 ] && echo 0 || echo 1)"

# --- explicit --vrooli-bin wins ----------------------------------------------
new_home explicit
EXPLICIT_LOG="${WORKROOT}/explicit-vrooli.log"
make_fake_vrooli "${HOME_DIR}/vrooli-bin/custom"
make_fake_vrooli "${HOME_DIR}/.vrooli/bin/vrooli"
set +e
HOME="$HOME_DIR" PATH="/usr/bin:/bin:/usr/local/bin" FAKE_VROOLI_LOG="$EXPLICIT_LOG" \
  sh "$SCRIPT" --control-plane-url http://cp:18767 --vrooli-bin "${HOME_DIR}/vrooli-bin/custom" >/dev/null 2>&1
RC=$?
set -e
check "explicit --vrooli-bin is used" "$([ "$RC" -eq 0 ] && grep -Fq 'argv=node join' "$EXPLICIT_LOG" && echo 0 || echo 1)"

for src_form in "--source-dir" "--source-dir="; do
  root="${HOME_DIR}/paired tree"
  src_args=("$src_form" "$root")
  if [[ "$src_form" == *= ]]; then src_args=("$src_form$root"); fi
  : > "$EXPLICIT_LOG"
  HOME="$HOME_DIR" FAKE_VROOLI_LOG="$EXPLICIT_LOG" VROOLI_SOURCE_ROOT=/other \
    sh "$SCRIPT" --control-plane-url http://cp:18767 --vrooli-bin "${HOME_DIR}/vrooli-bin/custom" "${src_args[@]}" >/dev/null
  check "uses shipped source before CLI startup ($src_form)" "$(grep -Fxq "source=$root" "$EXPLICIT_LOG" && echo 0 || echo 1)"
done

# --- missing prebuilt CLI fails with one marker envelope ---------------------
new_home missing
OUT="${WORKROOT}/missing.out"
ERR="${WORKROOT}/missing.err"
set +e
HOME="$HOME_DIR" PATH="/usr/bin:/bin:/usr/local/bin" \
  sh "$SCRIPT" --control-plane-url http://cp:18767 --vrooli-bin "${HOME_DIR}/does-not-exist" >"$OUT" 2>"$ERR"
RC=$?
set -e
check "missing explicit CLI exits 1" "$([ "$RC" -eq 1 ] && echo 0 || echo 1)"
check "acquisition failure emits run-start" "$(grep -q 'event=run-start' "$OUT" && echo 0 || echo 1)"
check "acquisition failure emits prebuilt-artifacts step-fail" "$(grep -q 'event=step-fail step=prebuilt-artifacts' "$OUT" && echo 0 || echo 1)"
check "acquisition failure preserves the step detail" "$(grep -Fq 'event=step-fail step=prebuilt-artifacts detail="received prebuilt binary is not executable' "$OUT" && echo 0 || echo 1)"
check "acquisition failure emits run-fail" "$(grep -q 'event=run-fail' "$OUT" && echo 0 || echo 1)"

# --- help without a release CLI stays offline and succeeds -------------------
new_home help
OUT="${WORKROOT}/help.out"
set +e
HOME="$HOME_DIR" PATH="/usr/bin:/bin:/usr/local/bin" VROOLI_INSTALL_SCRIPT_URL="file:///does-not-exist" \
  sh "$SCRIPT" --help >"$OUT" 2>&1
RC=$?
set -e
check "help exits 0 without a release CLI" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "help explains vrooli node join" "$(grep -q 'vrooli node join' "$OUT" && echo 0 || echo 1)"

# --- missing control-plane URL is usage error --------------------------------
new_home usage
set +e
HOME="$HOME_DIR" PATH="/usr/bin:/bin:/usr/local/bin" \
  sh "$SCRIPT" --node-name no-url >"${WORKROOT}/usage.out" 2>"${WORKROOT}/usage.err"
RC=$?
set -e
check "missing control-plane URL exits 2" "$([ "$RC" -eq 2 ] && echo 0 || echo 1)"
check "missing control-plane URL explains requirement" "$(grep -q 'control-plane-url' "${WORKROOT}/usage.err" && echo 0 || echo 1)"

new_home missing-value
set +e
HOME="$HOME_DIR" PATH="/usr/bin:/bin:/usr/local/bin" \
  sh "$SCRIPT" --control-plane-url >"${WORKROOT}/missing-value.out" 2>"${WORKROOT}/missing-value.err"
RC=$?
set -e
check "flag without a value exits 2" "$([ "$RC" -eq 2 ] && echo 0 || echo 1)"
check "flag without a value names the flag" "$(grep -q -- '--control-plane-url requires a value' "${WORKROOT}/missing-value.err" && echo 0 || echo 1)"
check "usage errors keep stdout free of prose" "$([ ! -s "${WORKROOT}/missing-value.out" ] && echo 0 || echo 1)"

# --- missing curl fails before attempting a download --------------------------
new_home no-curl
TOOLS_NO_CURL="${WORKROOT}/tools-no-curl"
mkdir -p "$TOOLS_NO_CURL"
for tool in uname sed tr mktemp rm; do
  ln -sf "$(command -v "$tool")" "${TOOLS_NO_CURL}/${tool}"
done
OUT="${WORKROOT}/no-curl.out"
ERR="${WORKROOT}/no-curl.err"
set +e
HOME="$HOME_DIR" PATH="$TOOLS_NO_CURL" \
  /bin/sh "$SCRIPT" --control-plane-url http://cp:18767 >"$OUT" 2>"$ERR"
RC=$?
set -e
check "missing curl exits 1" "$([ "$RC" -eq 1 ] && echo 0 || echo 1)"
check "missing curl fails prebuilt-artifacts step" "$(grep -q 'event=step-fail step=prebuilt-artifacts' "$OUT" && echo 0 || echo 1)"
check "missing curl explains prerequisite" "$(grep -q 'curl is required' "$ERR" && echo 0 || echo 1)"

# --- no release CLI installs only the signed CLI then delegates ---------------
new_home install
INSTALL_LOG="${WORKROOT}/install.log"
INSTALLED_LOG="${WORKROOT}/installed-vrooli.log"
FAKE_INSTALLER="${WORKROOT}/fake-install.sh"
make_fake_installer "$FAKE_INSTALLER"
OUT="${WORKROOT}/install.out"
ERR="${WORKROOT}/install.err"
set +e
HOME="$HOME_DIR" PATH="/usr/bin:/bin:/usr/local/bin" \
  VROOLI_INSTALL_SCRIPT_URL="file://${FAKE_INSTALLER}" \
  FAKE_INSTALL_LOG="$INSTALL_LOG" FAKE_VROOLI_LOG="$INSTALLED_LOG" \
  sh "$SCRIPT" --control-plane-url http://cp:18767 --setup-profile minimal --node-name fresh-node >"$OUT" 2>"$ERR"
RC=$?
set -e
check "missing CLI installs release CLI and exits 0" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "installer is invoked cli-only" "$(grep -Fq -- 'argv=--cli-only' "$INSTALL_LOG" && echo 0 || echo 1)"
check "installer defaults to the rolling edge release" "$(grep -Fq 'version=edge' "$INSTALL_LOG" && echo 0 || echo 1)"
check "installed CLI delegates original flags" "$(grep -Fq 'argv=node join --control-plane-url http://cp:18767 --setup-profile minimal --node-name fresh-node' "$INSTALLED_LOG" && echo 0 || echo 1)"
check "installed CLI marker stream is forwarded" "$(grep -q 'event=run-ok' "$OUT" && echo 0 || echo 1)"
check "installer output stays on diagnostics stream" "$(grep -q 'VBOOTSTRAP' "$OUT" && ! grep -q 'fake installer' "$OUT" && echo 0 || echo 1)"

# --- VROOLI_INSTALL_DIR is respected ------------------------------------------
new_home custom-dir
CUSTOM_DIR="${WORKROOT}/custom-install-dir"
make_fake_installer "$FAKE_INSTALLER"
set +e
HOME="$HOME_DIR" PATH="/usr/bin:/bin:/usr/local/bin" \
  VROOLI_INSTALL_DIR="$CUSTOM_DIR" VROOLI_INSTALL_SCRIPT_URL="file://${FAKE_INSTALLER}" \
  FAKE_INSTALL_LOG="${WORKROOT}/custom-install.log" FAKE_VROOLI_LOG="${WORKROOT}/custom-vrooli.log" \
  sh "$SCRIPT" --control-plane-url http://cp:18767 >/dev/null 2>&1
RC=$?
set -e
check "custom VROOLI_INSTALL_DIR CLI is installed and used" "$([ "$RC" -eq 0 ] && [ -x "${CUSTOM_DIR}/vrooli" ] && grep -Fq 'argv=node join' "${WORKROOT}/custom-vrooli.log" && echo 0 || echo 1)"

# --- installer failure emits one marker envelope ------------------------------
new_home install-fail
OUT="${WORKROOT}/install-fail.out"
set +e
HOME="$HOME_DIR" PATH="/usr/bin:/bin:/usr/local/bin" \
  VROOLI_INSTALL_SCRIPT_URL="file://${FAKE_INSTALLER}" FAKE_INSTALL_EXIT=1 \
  sh "$SCRIPT" --control-plane-url http://cp:18767 >"$OUT" 2>"${OUT}.err"
RC=$?
set -e
check "installer failure exits 1" "$([ "$RC" -eq 1 ] && echo 0 || echo 1)"
check "installer failure fails prebuilt-artifacts step" "$(grep -q 'event=step-fail step=prebuilt-artifacts' "$OUT" && echo 0 || echo 1)"
check "installer failure emits run-fail" "$(grep -q 'event=run-fail' "$OUT" && echo 0 || echo 1)"

printf 'PASS=%d FAIL=%d\n' "$PASS" "$FAIL"
[ "$FAIL" -eq 0 ]
