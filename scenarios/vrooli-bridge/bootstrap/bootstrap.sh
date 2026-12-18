#!/bin/sh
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

set -u

readonly MARKER_VERSION=1

INSTALLER_FILE=
trap 'rm -f "${INSTALLER_FILE:-}"' 0 1 2 15

control_plane_url=
vrooli_bin_arg=
source_dir=
help=0

marker() {
  marker_event="$1"
  marker_step="${2:-}"
  marker_detail="${3:-}"
  marker_safe=$(printf '%s' "$marker_detail" | tr '\r\n' '  ' | sed "s/\"/'/g")
  marker_line="VBOOTSTRAP v=${MARKER_VERSION} event=${marker_event}"
  [ -n "$marker_step" ] && marker_line="${marker_line} step=${marker_step}"
  [ -n "$marker_safe" ] && marker_line="${marker_line} detail=\"${marker_safe}\""
  printf '%s\n' "$marker_line"
}

acquisition_fail() {
  fail_step="$1"
  fail_code="$2"
  fail_detail="$3"
  marker run-start "" "vrooli-bridge node bootstrap"
  if [ -n "$fail_step" ]; then
    marker step-start "$fail_step" ""
    marker step-fail "$fail_step" "$fail_detail"
  fi
  marker run-fail "" "$fail_detail"
  printf '    FAIL: %s: %s\n' "${fail_step:-bootstrap}" "$fail_detail" >&2
  exit "$fail_code"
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

usage_error() {
  printf 'error: %s\n' "$1" >&2
  usage >&2
  exit 2
}

parse_args() {
  control_plane_url="${BRIDGE_CONTROL_PLANE_URL:-}"
  vrooli_bin_arg="${BRIDGE_VROOLI_BIN:-}"
  source_dir=""
  help=0
  remaining=$#
  while [ "$remaining" -gt 0 ]; do
    arg="$1"
    shift
    remaining=$((remaining - 1))
    case "$arg" in
      -h|--help) help=1 ;;
      --control-plane-url)
        [ "$remaining" -gt 0 ] || usage_error "--control-plane-url requires a value"
        control_plane_url="$1"
        shift
        remaining=$((remaining - 1)) ;;
      --control-plane-url=*) control_plane_url="${arg#*=}" ;;
      --source-dir)
        [ "$remaining" -gt 0 ] || usage_error "--source-dir requires a value"
        source_dir="$1"
        shift
        remaining=$((remaining - 1)) ;;
      --source-dir=*) source_dir="${arg#*=}" ;;
      --vrooli-bin)
        [ "$remaining" -gt 0 ] || usage_error "--vrooli-bin requires a value"
        vrooli_bin_arg="$1"
        shift
        remaining=$((remaining - 1)) ;;
      --vrooli-bin=*) vrooli_bin_arg="${arg#*=}" ;;
    esac
  done
}

main() {
  parse_args "$@"

  # The prebuilt CLI lives outside the shipped source. Its runtime-home
  # recovery and compiler checks run before node join parses arguments.
  if [ -n "$source_dir" ]; then
    export VROOLI_SOURCE_ROOT="$source_dir"
  fi
  if [ "$(uname -s)" = Darwin ]; then
    export PATH="$PATH:/usr/local/go/bin:/opt/homebrew/bin:/usr/local/bin"
  fi

  INSTALL_DIR="${VROOLI_INSTALL_DIR:-${HOME}/.vrooli/bin}"
  RELEASE_BIN="${INSTALL_DIR}/vrooli"
  CANDIDATE=""

  if [ "$help" -eq 1 ]; then
    if [ -n "$vrooli_bin_arg" ] && [ -x "$vrooli_bin_arg" ]; then
      exec "$vrooli_bin_arg" node join --help
    fi
    if [ -z "$vrooli_bin_arg" ] && [ -x "$RELEASE_BIN" ]; then
      exec "$RELEASE_BIN" node join --help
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
    CANDIDATE="$vrooli_bin_arg"
  else
    if [ ! -x "$RELEASE_BIN" ]; then
      if ! command -v curl >/dev/null 2>&1; then
        acquisition_fail prebuilt-artifacts 1 "curl is required to install the signed Vrooli CLI (install curl or pass --vrooli-bin)"
      fi
      REPOSITORY="${VROOLI_GITHUB_REPOSITORY:-Vrooli/Vrooli}"
      INSTALL_URL="${VROOLI_INSTALL_SCRIPT_URL:-https://raw.githubusercontent.com/${REPOSITORY}/main/install/install.sh}"
      printf '    Vrooli CLI not found at %s; installing from the signed release\n' "$RELEASE_BIN" >&2
      INSTALLER_FILE=$(mktemp "${TMPDIR:-/tmp}/vrooli-bootstrap-install.XXXXXX") || \
        acquisition_fail prebuilt-artifacts 1 "could not create a temporary installer file"
      if ! curl -fsSL --retry 3 --retry-delay 1 --connect-timeout 15 "$INSTALL_URL" -o "$INSTALLER_FILE"; then
        rm -f "$INSTALLER_FILE"
        INSTALLER_FILE=
        acquisition_fail prebuilt-artifacts 1 "could not download the signed Vrooli CLI installer (set VROOLI_INSTALL_SCRIPT_URL or install it manually, then re-run)"
      fi
      if ! env VROOLI_VERSION="${VROOLI_VERSION:-edge}" sh "$INSTALLER_FILE" --cli-only >&2; then
        rm -f "$INSTALLER_FILE"
        INSTALLER_FILE=
        acquisition_fail prebuilt-artifacts 1 "could not install the signed Vrooli CLI (set VROOLI_INSTALL_SCRIPT_URL or install it manually, then re-run)"
      fi
      rm -f "$INSTALLER_FILE"
      INSTALLER_FILE=
      if [ ! -x "$RELEASE_BIN" ]; then
        acquisition_fail prebuilt-artifacts 1 "installer completed but the Vrooli CLI is missing at ${RELEASE_BIN}"
      fi
    fi
    CANDIDATE="$RELEASE_BIN"
  fi

  exec "$CANDIDATE" node join "$@"
}

main "$@"
