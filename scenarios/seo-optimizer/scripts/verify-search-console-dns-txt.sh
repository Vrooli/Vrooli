#!/usr/bin/env bash
set -euo pipefail

# Prepare Search Console and Bing Webmaster DNS verification records for
# vrooli.com through Tunnel Manager. Default is a dry run. The caller must
# have explicit operator approval before using --apply.

mode="dry-run"
case "${1:-}" in
  "") ;;
  --dry-run) ;;
  --apply) mode="apply" ;;
  *) echo "usage: $0 [--dry-run|--apply]" >&2; exit 2 ;;
esac

provider_profile="${DNS_PROVIDER_PROFILE:-cloudflare-production}"
hostname="vrooli.com"
owner="search-and-web-presence"

if [[ -z "${GOOGLE_SEARCH_CONSOLE_VERIFICATION:-}" ]]; then
  read -r -s -p "Google Search Console verification token: " GOOGLE_SEARCH_CONSOLE_VERIFICATION
  echo
fi
if [[ -z "${BING_WEBMASTER_VERIFICATION:-}" ]]; then
  read -r -s -p "Bing Webmaster verification token: " BING_WEBMASTER_VERIFICATION
  echo
fi

if [[ -z "$provider_profile" || -z "$GOOGLE_SEARCH_CONSOLE_VERIFICATION" || -z "$BING_WEBMASTER_VERIFICATION" ]]; then
  echo "provider profile and both verification tokens are required" >&2
  exit 2
fi

args=(--provider-profile "$provider_profile" --hostname "$hostname" --type TXT --owner "$owner" --ttl 300)
if [[ "$mode" == "dry-run" ]]; then
  echo "Review only: no DNS records will be written."
  tunnel-manager config dns-update "${args[@]}" --content "google-site-verification=${GOOGLE_SEARCH_CONSOLE_VERIFICATION}" --dry-run
  tunnel-manager config dns-update "${args[@]}" --content "msvalidate.01=${BING_WEBMASTER_VERIFICATION}" --dry-run
  exit 0
fi

echo "LIVE DNS WRITE: this will add TXT verification values to ${hostname}."
echo "Run --apply only after the operator approves the SP1 connection decision."
tunnel-manager config dns-update "${args[@]}" --content "google-site-verification=${GOOGLE_SEARCH_CONSOLE_VERIFICATION}" --confirm
tunnel-manager config dns-update "${args[@]}" --content "msvalidate.01=${BING_WEBMASTER_VERIFICATION}" --confirm
