#!/usr/bin/env bash
set -euo pipefail

# Governed phone microphone -> Audio Tools live transcript session (Track 0).
#
# One-time setup for a development device:
#   device-control auth create --device <id> --method pin \
#     --credential-identity device-control/dev-default/unlock --credential-field pin
#   read -rs PIN && printf %s "$PIN" | device-control auth provision <profile-id>
#
# The flow auto-unlocks through the device's active profile, opens the Audio
# Tools capture page over a lease-owned reverse TCP tunnel, and holds it for the
# flow window. The PIN is resolved from the credential authority and is never
# read or printed here.
set -euo pipefail

DEVICE_ID="${1:-android-6affcac615a281a2}"
UI_PORT="${UI_PORT:-23345}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
FLOW="${FLOW:-$ROOT/fixtures/device-capture.json}"

if ! device-control auth list --json | python3 -c '
import json, sys
device_id = sys.argv[1]
profiles = json.load(sys.stdin).get("profiles", [])
sys.exit(0 if any(p.get("device_id") == device_id and p.get("status") == "active" for p in profiles) else 1)
' "$DEVICE_ID"; then
  echo "No active auth profile for $DEVICE_ID; create one and provision its PIN first." >&2
  exit 1
fi

echo "Live transcript (on the phone): http://localhost:${UI_PORT}/device-capture"
echo "Press Ctrl+C to stop the session early."
# Refresh Device Control's observation so the effect route is current.
device-control device list --json > /dev/null
exec device-control flow run --file "$FLOW" --device "$DEVICE_ID" --actor operator --json
