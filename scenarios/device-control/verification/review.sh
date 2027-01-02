#!/usr/bin/env bash
# Explicit operator check on a trusted build machine. The worker itself never
# downloads releases, sends a package list or contacts an advisory service.
set -euo pipefail
umask 077
[[ ${1:-} == /* && ${2:-} == /* && ${3:-} == /* && $# == 3 ]] || {
  echo 'Supply a fresh absolute OUT and trusted absolute CLIENT_DIR and WORKER_DIR.' >&2
  exit 2
}
out=$1
client=$2
worker=$3
mkdir -m 700 -- "$out"
tmp=$(mktemp -d /tmp/verification-review.XXXXXXXX)
trap 'rm -r -- "$tmp"' EXIT
cd "$(dirname "$0")/../../.."
base=./scenarios/device-control/verification
go run "$base/assets/stage" --variant dedicated --out "$worker" --verify-only >"$out/runtime.log"
go run "$base/release" --prepare --dir "$client" >"$out/client-manifest.json"
tar -xOf "$client/client.tar.gz" verification/bin/device-control-verification > "$tmp/client"
cp -- "$worker/verification-worker" "$tmp/worker"
hash() { sha256sum -- "$1" | cut -d' ' -f1; }
[[ $(hash "$tmp/worker") == "$(hash "$worker/verification-worker")" &&
   $(hash "$client/client.tar.gz") == "$(jq -er '.artifacts[0].sha256' "$out/client-manifest.json")" &&
   $(jq -er '.artifacts[0].upstream_provenance' "$out/client-manifest.json") == *"sha256:$(hash "$tmp/client")" ]]

# Use only fixed public feeds and local Security Health records. A private
# file: database keeps package and symbol queries off the network.
fetch() {
  curl -q --fail --silent --show-error --max-time 60 --max-filesize 16777216 \
    --proto '=https' -H 'Cache-Control: no-cache' -o "$out/$1" "$2"
}
fetch chrome.json 'https://versionhistory.googleapis.com/v1/chrome/platforms/linux/channels/stable/versions?pageSize=2'
fetch testing.json https://googlechromelabs.github.io/chrome-for-testing/last-known-good-versions-with-downloads.json
fetch node.json https://nodejs.org/dist/index.json
fetch go.json 'https://go.dev/dl/?mode=json'
fetch vulndb.zip https://vuln.go.dev/vulndb.zip
unzip -qq "$out/vulndb.zip" -d "$tmp/db"
for name in worker client; do
  go version -m "$tmp/$name" | sed '1s/.*: //' > "$out/$name.build"
  [[ $(head -n 1 "$out/$name.build") == "$GOTOOLCHAIN" ]] || { echo "Unexpected compiler for $name" >&2; exit 1; }
  govulncheck -db "file://$tmp/db" -mode=binary "$tmp/$name" >"$out/$name.scan" || {
    echo "Review $out/$name.scan before promotion." >&2
    exit 1
  }
done
pkg() {
  local version
  version=$(jq -er '.version' "$2/package.json")
  security-health deps search --name-glob "$1" --mode text --ecosystem npm --json --limit 500 |
    jq -e --arg name "$1" --arg version "$version" --arg file "$3" '
      [.results[].record | select(.scenario=="device-control" and .name==$name and .version==$version and .source_file==$file)]
      | select(length==1) | .[0]
      | select((.vuln_ids | length)==0 and (now-(.last_seen|fromdateiso8601)| . >= 0 and . < 86400))
    ' > "$out/$1.json" || {
      echo "Missing, stale or vulnerable Security Health record for $1 $version." >&2
      exit 1
    }
}
pkg playwright-core "$worker/verification/runtime/dedicated/playwright" tools/verification-browser/pnpm-lock.yaml
pkg axe-core scenarios/device-control/ui/node_modules/axe-core ui/pnpm-lock.yaml
cmp "$worker/verification/runtime/dedicated/axe.min.js" scenarios/device-control/ui/node_modules/axe-core/axe.min.js
(
  cd "$out"
  sha256sum -- *.json *.log *.scan *.build vulndb.zip > evidence.sha256
)
jq -en \
  --arg worker "$(hash "$tmp/worker")" --arg client "$(hash "$client/client.tar.gz")" \
  --arg evidence "$(hash "$out/evidence.sha256")" --arg checked "$(date -u +%FT%TZ)" \
  --arg pin "$(cut -d' ' -f2 "$out/runtime.log")" --arg go "$GOTOOLCHAIN" \
  --slurpfile testing "$out/testing.json" --slurpfile chrome "$out/chrome.json" \
  --slurpfile goList "$out/go.json" --slurpfile node "$out/node.json" --slurpfile db "$tmp/db/index/db.json" \
  --slurpfile driver "$out/playwright-core.json" --slurpfile axe "$out/axe-core.json" '
    select(any($goList[0][]; .version==$go and .stable==true))
    | {checked_at:$checked,vulndb_at:$db[0].modified,evidence_sha256:$evidence,
       worker_sha256:$worker,client_sha256:$client,runtime_sha256:$pin,
       chrome:$chrome[0].versions[0].version,chrome_for_testing:$testing[0].channels.Stable.version,
       node:([$node[0][] | select(.lts and (.version|startswith("v24.")))][0].version),go:$go,
       playwright:$driver[0].version,axe:$axe[0].version}
  ' > "$tmp/security.json"
"$worker/verification-worker" --check-security "$tmp/security.json"
cp "$tmp/security.json" "$out/security.json"
echo "Reviewed worker, client, official releases and advisories. Evidence in $out"
