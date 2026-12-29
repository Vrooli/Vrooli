#!/bin/sh
# One-command machine-side Bridge node join.
#
# Thin POSIX wrapper: runs the signed installer (CLI, matching source, Bridge
# CLI, and node agent), then delegates setup, no-code pairing, native auto-start
# service install, and ONLINE verification to the shared `vrooli node join`
# engine. No pre-shared pairing code is required; the agent requests approval
# and prints the confirmation words and exact owner approval command.
set -eu

profile="${BRIDGE_SETUP_PROFILE:-production}"
control_plane_url="${BRIDGE_CONTROL_PLANE_URL:-}"
node_name="${BRIDGE_NODE_NAME:-}"
no_resources=0
repository="${VROOLI_GITHUB_REPOSITORY:-Vrooli/Vrooli}"
install_url="${VROOLI_INSTALL_SCRIPT_URL:-https://raw.githubusercontent.com/${repository}/main/install/install.sh}"
# Default to the signed rolling edge release built from the latest main commit.
# Set VROOLI_VERSION to a tag or "latest" for a fixed/latest published release.
release_version="${VROOLI_VERSION:-edge}"

# Preserve unknown arguments for `vrooli node join` while parsing our own flags
# anywhere on the command line. Unknown arguments rotate to the back of the
# positional queue and are inspected only once.
remaining=$#
while [ "$remaining" -gt 0 ]; do
  arg=$1
  shift
  remaining=$((remaining - 1))
  case "$arg" in
    --profile|--setup-profile)
      [ "$remaining" -gt 0 ] || { printf '%s\n' "$arg requires a value" >&2; exit 2; }
      profile=$1
      shift
      remaining=$((remaining - 1))
      ;;
    --profile=*|--setup-profile=*)
      profile=${arg#*=}
      ;;
    --control-plane-url)
      [ "$remaining" -gt 0 ] || { printf '%s\n' "$arg requires a value" >&2; exit 2; }
      control_plane_url=$1
      shift
      remaining=$((remaining - 1))
      ;;
    --control-plane-url=*)
      control_plane_url=${arg#*=}
      ;;
    --node-name)
      [ "$remaining" -gt 0 ] || { printf '%s\n' "$arg requires a value" >&2; exit 2; }
      node_name=$1
      shift
      remaining=$((remaining - 1))
      ;;
    --node-name=*)
      node_name=${arg#*=}
      ;;
    --no-resources)
      no_resources=1
      ;;
    -h|--help)
      cat <<'USAGE'
Usage: bridge-node.sh --control-plane-url URL [--node-name NAME] [--profile NAME] [--no-resources] [join options...]

Runs the signed installer with the selected profile (production by default;
minimal only connects the machine and skips managed-service resource artifacts;
--no-resources forces that skip for any profile), then `vrooli node join` with
the same profile. Without a
BRIDGE_PAIRING_CODE the node submits a pairing request, prints its request id
and confirmation words, and waits for owner approval on the control plane.
USAGE
      exit 0
      ;;
    *)
      set -- "$@" "$arg"
      ;;
  esac
done

[ -n "$control_plane_url" ] || { printf '%s\n' '--control-plane-url (or BRIDGE_CONTROL_PLANE_URL) is required' >&2; exit 2; }
[ -n "$profile" ] || { printf '%s\n' '--profile (or BRIDGE_SETUP_PROFILE) must not be empty' >&2; exit 2; }

# Pass the setup profile to the installer so its release footprint matches the
# node posture (minimal skips managed-service resource artifacts), then pass it
# again to node join for setup itself. Download first so a curl failure is never
# masked by the pipeline exit status.
if ! command -v curl >/dev/null 2>&1; then
  printf '%s\n' 'curl is required to install Vrooli; install curl and re-run.' >&2
  exit 1
fi
installer_file=$(mktemp "${TMPDIR:-/tmp}/vrooli-bridge-node.XXXXXX") || {
  printf '%s\n' 'could not create a temporary file for the Vrooli installer' >&2
  exit 1
}
trap 'rm -f "$installer_file"' EXIT HUP INT TERM
if ! curl -fsSL --retry 3 --retry-delay 1 --connect-timeout 15 "$install_url" -o "$installer_file"; then
  rm -f "$installer_file"
  printf '%s\n' 'could not download the Vrooli installer; the node was not started.' >&2
  exit 1
fi
run_installer() {
  if [ "$no_resources" = 1 ]; then
    env VROOLI_VERSION="$release_version" sh "$installer_file" --profile "$profile" --no-resources
  else
    env VROOLI_VERSION="$release_version" sh "$installer_file" --profile "$profile"
  fi
}
if ! run_installer; then
  rm -f "$installer_file"
  printf '%s\n' 'Vrooli installer failed; the node was not started.' >&2
  exit 1
fi
rm -f "$installer_file"

vrooli_bin="${VROOLI_INSTALL_DIR:-${HOME}/.vrooli/bin}/vrooli"
[ -x "$vrooli_bin" ] || { printf '%s\n' "Installed Vrooli CLI is missing at ${vrooli_bin}; rerun the installer." >&2; exit 1; }

set -- "$vrooli_bin" node join --control-plane-url "$control_plane_url" --setup-profile "$profile" "$@"
if [ -n "$node_name" ]; then
  set -- "$@" --node-name "$node_name"
fi
exec "$@"
