#!/usr/bin/env bash
# Apply the shared coding-agent permission policy to every installed harness.
#
# The desired state lives in .vrooli/agent-permissions.json, a portable
# PermissionDocument (packages/agentharness/permission_document.go). Each
# resource CLI translates it to its native config, so one document governs
# Claude Code, Codex, OpenCode, Grok and Antigravity.
#
# This script never passes --i-was-explicitly-authorized. A human operator runs
# it; an agent caller is refused by the shared agent gate, because an agent
# editing its own permission file is disarming itself.
#
#   scripts/agent-permissions.sh plan        # read-only: show drift per harness
#   scripts/agent-permissions.sh reconcile   # apply the document (operator only)
set -eu

root="$(cd "$(dirname "$0")/.." && pwd)"
doc="$root/.vrooli/agent-permissions.json"
mode="${1:-plan}"

if [ ! -f "$doc" ]; then
  echo "missing permission document: $doc" >&2
  exit 1
fi

harnesses="claude-code codex opencode grok antigravity"

case "$mode" in
  plan)
    for r in $harnesses; do
      cmd="resource-$r"
      command -v "$cmd" >/dev/null 2>&1 || { echo "skip $r: not installed"; continue; }
      echo "== $r =="
      "$cmd" permissions plan --document "$doc" --json || echo "  ($r has no document plan)"
    done
    ;;
  reconcile)
    for r in $harnesses; do
      cmd="resource-$r"
      command -v "$cmd" >/dev/null 2>&1 || { echo "skip $r: not installed"; continue; }
      echo "== $r =="
      "$cmd" permissions reconcile --document "$doc" --json || echo "  ($r has no document reconcile)"
    done
    ;;
  *)
    echo "usage: $0 [plan|reconcile]" >&2
    exit 2
    ;;
esac
