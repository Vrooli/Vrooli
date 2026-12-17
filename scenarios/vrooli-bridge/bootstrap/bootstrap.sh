#!/usr/bin/env bash
#
# Vrooli Bridge node bootstrap — POSIX launcher.
#
# The orchestration state machine lives in the cross-platform Go command
# `vrooli node join` (internal/nodebootstrap). This script only:
#   1. finds an explicit prebuilt CLI (`--vrooli-bin`) or the release-installed
#      CLI at `$VROOLI_INSTALL_DIR/vrooli` (default `~/.vrooli/bin/vrooli`); or
#   2. installs just that CLI from the authenticated signed release when absent
#      (via install/install.sh --cli-only), then
#   3. execs `vrooli node join` with the untouched original arguments.
#
# It never clones, builds a CLI, installs Go, or duplicates node orchestration.
#
# Contract (shared with the Go engine and PowerShell launcher):
#   * stdout is the machine marker stream; VBOOTSTRAP v=1 markers are emitted
#     by `vrooli node join`. Early acquisition failures emit one complete
#     run-start / step-start / step-fail / run-fail envelope themselves.
#   * diagnostics go to stderr.
#   * exit codes: 0 success · 2 usage/config · 3 unsupported platform ·
#     4 pairing failed · 1 other failure.
#   * BRIDGE_PAIRING_CODE is read only from the environment (never argv).

set -uo pipefail

readonly MARKER_VERSION=1
ORIGINAL_ARGS=("$@")

marker() {
  local event="$1" step="${2:-}" detail="${3:-}" safe
  safe="${detail//\"/\'}"
  safe="${safe//$'\r'/ }"
  safe="${safe//$'\n'/ }"
  local line="VBOOTSTRAP v=${MARKER_VERSION} event=${event}"
  [ -n "$step" ] && line="${line} step=${step}"
  [ -n "$safe" ] && line="${line} detail=\"${safe}\""
  printf '%s\n' "$line"
}

acquisition_fail() {
  local step="$1" code="$2" detail="$3"
  marker run-start "" "vrooli-bridge node bootstrap"
  if [ -n "$step" ]; then
    marker step-start "$step" ""
    marker step-fail "$step" "$detail"
  fi
  marker run-fail "" "$detail"
  printf '    FAIL: %s: %s\n' "${step:-bootstrap}" "$detail" >&2
  exit "$code"
}

usage() {
  cat <<'USAGE'
Usage: bootstrap.sh --control-plane-url URL [options]

Thin launcher for `vrooli node join`. It uses an explicit --vrooli-bin or the
signed release CLI at ~/.vrooli/bin/vrooli, installing that CLI from the
authenticated release when absent, then delegates every setup, pairing, service,
and verification step to the shared Go engine.

Run `vrooli node join --help` for the complete flag surface.
USAGE
}

main() {
  local control_plane_url="${BRIDGE_CONTROL_PLANE_URL:-}"
  local vrooli_bin_arg="${BRIDGE_VROOLI_BIN:-}"
  local help=0
  local i=0 arg

  while [ "$i" -lt "${#ORIGINAL_ARGS[@]}" ]; do
    arg="${ORIGINAL_ARGS[$i]}"
    case "$arg" in
      -h|--help) help=1 ;;
      --control-plane-url)
        if [ $((i + 1)) -lt "${#ORIGINAL_ARGS[@]}" ]; then
          i=$((i + 1))
          control_plane_url="${ORIGINAL_ARGS[$i]}"
        fi ;;
      --control-plane-url=*) control_plane_url="${arg#*=}" ;;
      --vrooli-bin)
        if [ $((i + 1)) -lt "${#ORIGINAL_ARGS[@]}" ]; then
          i=$((i + 1))
          vrooli_bin_arg="${ORIGINAL_ARGS[$i]}"
        fi ;;
      --vrooli-bin=*) vrooli_bin_arg="${arg#*=}" ;;
    esac
    i=$((i + 1))
  done

  local install_dir="${VROOLI_INSTALL_DIR:-${HOME}/.vrooli/bin}"
  local release_bin="${install_dir}/vrooli"
  local candidate=""

  if [ "$help" -eq 1 ]; then
    if [ -n "$vrooli_bin_arg" ] && [ -x "$vrooli_bin_arg" ]; then
      exec "$vrooli_bin_arg" node join --help
    fi
    if [ -z "$vrooli_bin_arg" ] && [ -x "$release_bin" ]; then
      exec "$release_bin" node join --help
    fi
    usage
    exit 0
  fi

  if [ -z "$control_plane_url" ]; then
    printf "error: --control-plane-url (or \$BRIDGE_CONTROL_PLANE_URL) is required\n" >&2
    usage >&2
    exit 2
  fi

  if [ -n "$vrooli_bin_arg" ]; then
    if [ ! -x "$vrooli_bin_arg" ]; then
      acquisition_fail prebuilt-artifacts 1 "received prebuilt binary is not executable: ${vrooli_bin_arg}"
    fi
    candidate="$vrooli_bin_arg"
  else
    if [ ! -x "$release_bin" ]; then
      local repository="${VROOLI_GITHUB_REPOSITORY:-Vrooli/Vrooli}"
      local install_url="${VROOLI_INSTALL_SCRIPT_URL:-https://raw.githubusercontent.com/${repository}/main/install/install.sh}"
      printf '    Vrooli CLI not found at %s; installing from the signed release\n' "$release_bin" >&2
      if ! ( export VROOLI_VERSION="${VROOLI_VERSION:-edge}"; curl -fsSL "$install_url" | sh -s -- --cli-only ) >&2; then
        acquisition_fail prebuilt-artifacts 1 "could not install the signed Vrooli CLI (set VROOLI_INSTALL_SCRIPT_URL or install it manually, then re-run)"
      fi
      if [ ! -x "$release_bin" ]; then
        acquisition_fail prebuilt-artifacts 1 "installer completed but the Vrooli CLI is missing at ${release_bin}"
      fi
    fi
    candidate="$release_bin"
  fi

  exec "$candidate" node join "${ORIGINAL_ARGS[@]}"
}

main "$@"
