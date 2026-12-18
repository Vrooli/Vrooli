#!/usr/bin/env bash
# Qualify a disposable signed deployment. An optional verified client
# archive extends the same fixture through the LPBS sandbox and test ledger.
set -euo pipefail
umask 077
tmp="$(mktemp -d /tmp/dc-worker-test-XXXXXXXX)"
trap 'rm -r -- "$tmp"' EXIT
if [[ -n ${2:-} ]]; then
  [[ "$2" == /* ]] || { echo "Use a fresh absolute OUT." >&2; exit 2; }
  mkdir -m 700 -- "$2"
  export VROOLI_VERIFICATION_FIXTURE_OUTPUT="$2/deliveries" VROOLI_VERIFICATION_HOST_EVIDENCE="$2/host.json"
  exec > >(tee "$2/worker.log") 2>&1
fi
if [[ -n ${VROOLI_REVIEWED_CAPACITY_TEST:-} || -n ${VROOLI_X402_SDK_DIR:-} ]]; then
  [[ -n ${1:-} && ${VROOLI_REVIEWED_CAPACITY_TEST:-} == /* && ${VROOLI_X402_SDK_DIR:-} == /* ]] || {
    echo "Reviewed qualification needs CLIENT_DIR, VROOLI_REVIEWED_CAPACITY_TEST and VROOLI_X402_SDK_DIR." >&2
    exit 2
  }
fi
bash verification/worker-package.sh "$tmp/release"
mkdir "$tmp/site"
cp api/internal/verification/fixtures/healthy.html "$tmp/healthy.html"
export VROOLI_DEDICATED_VERIFICATION_FIXTURE="$tmp"
unset VROOLI_QUALIFIED_CLIENT_SHA256 VROOLI_INSTALLED_VERIFICATION_CLIENT VROOLI_DEDICATED_JOURNEY_DIR VROOLI_TLS_RELAY_TEST
if [[ -n ${1:-} ]]; then
  dir="$(cd -- "$1" && pwd -P)"
  mkdir "$tmp"/{plugin,home}
  (
    cd ../..
    go run ./scenarios/device-control/verification/release --rehearsal --dir "$dir/rehearsal" \
      --public-key "$dir/rehearsal-public.pem" --key-id website-verification-ephemeral-rehearsal \
      --sha256 "$(cut -d' ' -f1 "$dir/client.tar.gz.sha256")" --out "$tmp/verified.tar.gz"
  )
  VROOLI_QUALIFIED_CLIENT_SHA256=$(sha256sum "$tmp/verified.tar.gz" |cut -d' ' -f1)
  export VROOLI_QUALIFIED_CLIENT_SHA256
  tar -xzf "$tmp/verified.tar.gz" -C "$tmp/plugin"
  env -i HOME="$tmp/home" PATH=/usr/bin:/bin sh "$tmp/plugin/verification/install.sh"
  export VROOLI_INSTALLED_VERIFICATION_CLIENT="$tmp/home/.local/bin/device-control-verification"
  VROOLI_DEDICATED_JOURNEY_DIR="$(cd ../landing-page-business-suite/api/journeytest && pwd -P)"
  export VROOLI_DEDICATED_JOURNEY_DIR
  (
    cd "$VROOLI_DEDICATED_JOURNEY_DIR"
    GOWORK=off go test -c -tags lpbs_qualification -o "$tmp/orders.test" .
    env -i HOME="$tmp/home" PATH=/usr/bin:/bin VROOLI_INSTALLED_VERIFICATION_CLIENT="$VROOLI_INSTALLED_VERIFICATION_CLIENT" \
      "$tmp/orders.test" -test.v -test.run '^TestInstalledVerificationPluginDiscovery$'
  )
fi
cd api
CGO_ENABLED=0 go test -count=1 -v -timeout=7m -run '^TestIsolatedCheckout$' ./cmd/verification-worker
