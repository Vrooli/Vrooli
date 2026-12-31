#!/usr/bin/env bash
# Stripe live cutover for the landing-page business suite.
#
# Given the three live credentials are already present in the credential
# authority (identity vrooli/landing-page-business-suite, fields
# stripe-live-publishable-key / stripe-live-secret-key / stripe-live-webhook-secret),
# this is the single command that points the catalog at production, imports or
# creates the matching live prices, flips STRIPE_MODE to live, and verifies the
# rail. It is idempotent: re-running makes no change once cut over.
#
# Usage:
#   scripts/stripe-cutover.sh --dry-run   # show exactly what would change (no Stripe contact, no live mode)
#   scripts/stripe-cutover.sh --apply     # perform the cutover and verify
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
api_dir="$here/../api"

if [[ $# -eq 0 ]]; then
  set -- --dry-run
fi

cd "$api_dir"
exec go run ./cmd/stripe-cutover "$@"
